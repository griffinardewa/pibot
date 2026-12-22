package control

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"pibot/shared/core/bot"
	"pibot/shared/core/tenant"
)

// ListGroups returns all groups known for botID along with plan quota enforcement.
func (s *Service) ListGroups(ctx context.Context, actor tenant.Actor, botID string) (tenant.Bot, []tenant.BotGroup, int, int, error) {
	b, _, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return tenant.Bot{}, nil, 0, 0, err
	}
	return s.listAuthorizedGroups(ctx, b)
}

func (s *Service) listAuthorizedGroups(ctx context.Context, b tenant.Bot) (tenant.Bot, []tenant.BotGroup, int, int, error) {
	maxGroups := s.MaxGroupsForPlan(b.Pool)
	groups, err := s.repo.ListBotGroups(ctx, b.TenantID, b.ID)
	if err != nil {
		return tenant.Bot{}, nil, maxGroups, 0, err
	}

	enforced := 0
	activeSeen := 0
	now := time.Now().UTC()
	for i := range groups {
		if groups[i].ExpiresAt != nil && groups[i].ExpiresAt.Before(now) && groups[i].Active {
			groups[i].Active = false
			_ = s.repo.SaveBotGroup(ctx, groups[i])
		}
		if groups[i].Active {
			activeSeen++
			if activeSeen > maxGroups {
				groups[i].Active = false
				_ = s.repo.SaveBotGroup(ctx, groups[i])
				enforced++
			}
		}
	}
	if enforced > 0 {
		_ = s.publishCommand(ctx, b, "reload_groups")
		_ = s.PublishGroupsUpdated(ctx, b.TenantID, b.ID)
	}
	return b, groups, maxGroups, enforced, nil
}

// RequestSyncGroups asks the WhatsApp session manager to sync joined groups for botID.
func (s *Service) RequestSyncGroups(ctx context.Context, actor tenant.Actor, botID string) error {
	b, _, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return err
	}
	return s.publishCommand(ctx, b, "sync_groups")
}

// GetGroup loads a single group record for botID.
func (s *Service) GetGroup(ctx context.Context, actor tenant.Actor, botID, groupJID string) (tenant.BotGroup, error) {
	b, _, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return tenant.BotGroup{}, err
	}
	return s.repo.GetBotGroup(ctx, b.TenantID, b.ID, strings.TrimSpace(groupJID))
}

func (s *Service) resolveGroupExpiry(ctx context.Context, b tenant.Bot, days int) *time.Time {
	pool := strings.ToLower(strings.TrimSpace(b.Pool))
	if pool == "" || pool == string(tenant.PlanFree) {
		return nil
	}
	if t, err := s.repo.GetTenant(ctx, b.TenantID); err == nil && t.ExpiresAt != nil && t.ExpiresAt.After(time.Now().UTC()) {
		exp := t.ExpiresAt.UTC()
		return &exp
	}
	if days <= 0 {
		days = 30
	}
	exp := time.Now().UTC().Add(time.Duration(days) * 24 * time.Hour)
	return &exp
}

// ActivateGroup registers and enables a group for botID while enforcing the bot's plan quota.
// Group expiry follows the user/bot plan: free plans are active forever (ExpiresAt = nil).
func (s *Service) ActivateGroup(ctx context.Context, actor tenant.Actor, botID, groupJID, subject string, days int) (tenant.BotGroup, error) {
	b, _, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return tenant.BotGroup{}, err
	}
	gjid := strings.TrimSpace(groupJID)
	if gjid == "" {
		return tenant.BotGroup{}, fmt.Errorf("groupJid wajib diisi")
	}

	maxGroups := s.MaxGroupsForPlan(b.Pool)
	groups, err := s.repo.ListBotGroups(ctx, b.TenantID, b.ID)
	if err != nil {
		return tenant.BotGroup{}, err
	}

	var current tenant.BotGroup
	found := false
	activeCount := 0
	for _, g := range groups {
		if g.GroupJID == gjid {
			current = g
			found = true
		} else if g.Active {
			activeCount++
		}
	}
	if (!found || !current.Active) && activeCount >= maxGroups {
		planLabel := strings.ToUpper(b.Pool)
		if planLabel == "" {
			planLabel = "FREE"
		}
		return tenant.BotGroup{}, fmt.Errorf("kuota grup paket %s penuh (%d/%d grup); upgrade paket bot ini untuk menambah grup", planLabel, activeCount, maxGroups)
	}

	if !found {
		current = tenant.BotGroup{
			BotID:    b.ID,
			GroupJID: gjid,
			TenantID: b.TenantID,
			Mode:     "aktif",
		}
	}
	if strings.TrimSpace(subject) != "" {
		current.Subject = strings.TrimSpace(subject)
	}
	if current.Subject == "" {
		current.Subject = gjid
	}
	if current.Mode == "" {
		current.Mode = "aktif"
	}
	current.Registered = true
	current.Active = true
	current.ExpiresAt = s.resolveGroupExpiry(ctx, b, days)
	current.UpdatedAt = time.Now().UTC()

	if err := s.repo.SaveBotGroup(ctx, current); err != nil {
		return tenant.BotGroup{}, err
	}
	_ = s.publishCommand(ctx, b, "reload_groups")
	_ = s.PublishGroupsUpdated(ctx, b.TenantID, b.ID)
	return current, nil
}

// DeactivateGroup revokes group registration/activation for botID.
func (s *Service) DeactivateGroup(ctx context.Context, actor tenant.Actor, botID, groupJID string) error {
	b, _, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return err
	}
	g, err := s.repo.GetBotGroup(ctx, b.TenantID, b.ID, strings.TrimSpace(groupJID))
	if err != nil {
		if errors.Is(err, tenant.ErrNotFound) {
			return nil
		}
		return err
	}
	g.Registered = false
	g.Active = false
	g.UpdatedAt = time.Now().UTC()
	if err := s.repo.SaveBotGroup(ctx, g); err != nil {
		return err
	}
	_ = s.publishCommand(ctx, b, "reload_groups")
	_ = s.PublishGroupsUpdated(ctx, b.TenantID, b.ID)
	return nil
}

// SetGroupActive toggles active state for a registered group while respecting plan quota.
func (s *Service) SetGroupActive(ctx context.Context, actor tenant.Actor, botID, groupJID string, active bool) (tenant.BotGroup, error) {
	b, _, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return tenant.BotGroup{}, err
	}
	gjid := strings.TrimSpace(groupJID)
	g, err := s.repo.GetBotGroup(ctx, b.TenantID, b.ID, gjid)
	if err != nil {
		return tenant.BotGroup{}, err
	}
	if active && !g.Active {
		maxGroups := s.MaxGroupsForPlan(b.Pool)
		groups, listErr := s.repo.ListBotGroups(ctx, b.TenantID, b.ID)
		if listErr != nil {
			return tenant.BotGroup{}, listErr
		}
		activeCount := 0
		for _, item := range groups {
			if item.GroupJID != gjid && item.Active {
				activeCount++
			}
		}
		if activeCount >= maxGroups {
			return tenant.BotGroup{}, fmt.Errorf("kuota grup aktif penuh (%d/%d grup)", activeCount, maxGroups)
		}
	}
	g.Active = active
	if active {
		g.Registered = true
		g.ExpiresAt = s.resolveGroupExpiry(ctx, b, 0)
	}
	g.UpdatedAt = time.Now().UTC()
	if err := s.repo.SaveBotGroup(ctx, g); err != nil {
		return tenant.BotGroup{}, err
	}
	_ = s.publishCommand(ctx, b, "reload_groups")
	_ = s.PublishGroupsUpdated(ctx, b.TenantID, b.ID)
	return g, nil
}

type guardPreset struct {
	Welcome         bool
	Goodbye         bool
	AntiLink        bool
	AntiSpam        bool
	AntiToxic       bool
	AntiVirtex      bool
	AntiStickerSpam bool
	AutoKick        bool
}

var groupModePresets = map[string]guardPreset{
	"aktif": {
		Welcome: true, AntiLink: true, AntiSpam: true, AntiVirtex: true,
	},
	"moderasi": {
		Welcome: true, Goodbye: true, AntiLink: true, AntiSpam: true,
		AntiToxic: true, AntiVirtex: true, AntiStickerSpam: true,
	},
	"hiburan": {
		Welcome: true, AntiVirtex: true,
	},
	"senyap": {},
	"off":    {},
}

func applyGuardPreset(g *tenant.BotGroup, p guardPreset) {
	g.Welcome = p.Welcome
	g.Goodbye = p.Goodbye
	g.AntiLink = p.AntiLink
	g.AntiSpam = p.AntiSpam
	g.AntiToxic = p.AntiToxic
	g.AntiVirtex = p.AntiVirtex
	g.AntiStickerSpam = p.AntiStickerSpam
	g.AutoKick = p.AutoKick
}

func currentGuardPreset(g tenant.BotGroup) guardPreset {
	return guardPreset{
		Welcome:         g.Welcome,
		Goodbye:         g.Goodbye,
		AntiLink:        g.AntiLink,
		AntiSpam:        g.AntiSpam,
		AntiToxic:       g.AntiToxic,
		AntiVirtex:      g.AntiVirtex,
		AntiStickerSpam: g.AntiStickerSpam,
		AutoKick:        g.AutoKick,
	}
}

func detectGroupModeFromGuards(g tenant.BotGroup) string {
	cur := currentGuardPreset(g)
	for _, name := range []string{"moderasi", "aktif", "hiburan", "off"} {
		if cur == groupModePresets[name] {
			return name
		}
	}
	return "kustom"
}

// SetGroupMode updates the group mode ("aktif", "moderasi", "hiburan", "tag", "bebas", "senyap", "admin", "off").
func (s *Service) SetGroupMode(ctx context.Context, actor tenant.Actor, botID, groupJID, mode string) (tenant.BotGroup, error) {
	b, _, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return tenant.BotGroup{}, err
	}
	g, err := s.repo.GetBotGroup(ctx, b.TenantID, b.ID, strings.TrimSpace(groupJID))
	if err != nil {
		return tenant.BotGroup{}, err
	}
	m := strings.ToLower(strings.TrimSpace(mode))
	switch m {
	case "tag", "mention":
		g.Mode = "tag"
		g.RequireMention = true
	case "bebas", "open":
		g.RequireMention = false
		if g.Mode == "" || g.Mode == "tag" {
			g.Mode = "aktif"
		}
	case "aktif":
		g.Mode = "aktif"
		applyGuardPreset(&g, groupModePresets["aktif"])
	case "moderasi":
		g.Mode = "moderasi"
		applyGuardPreset(&g, groupModePresets["moderasi"])
	case "hiburan":
		g.Mode = "hiburan"
		applyGuardPreset(&g, groupModePresets["hiburan"])
	case "senyap", "silent", "hening", "diam":
		g.Mode = "senyap"
		applyGuardPreset(&g, groupModePresets["senyap"])
	case "admin", "adminonly":
		g.Mode = "admin"
	case "off":
		g.Mode = "off"
		applyGuardPreset(&g, groupModePresets["off"])
	default:
		g.Mode = m
	}
	g.UpdatedAt = time.Now().UTC()
	if err := s.repo.SaveBotGroup(ctx, g); err != nil {
		return tenant.BotGroup{}, err
	}
	_ = s.publishCommand(ctx, b, "reload_groups")
	_ = s.PublishGroupsUpdated(ctx, b.TenantID, b.ID)
	return g, nil
}

// SetGroupGuard toggles a moderation guard flag (welcome, goodbye, antilink, antispam, etc.).
func (s *Service) SetGroupGuard(ctx context.Context, actor tenant.Actor, botID, groupJID, setting string, enabled bool) (tenant.BotGroup, error) {
	return s.SetGroupGuards(ctx, actor, botID, groupJID, map[string]bool{setting: enabled})
}

// SetGroupGuards saves one burst of switches and reloads WhatsApp just once.
func (s *Service) SetGroupGuards(ctx context.Context, actor tenant.Actor, botID, groupJID string, changes map[string]bool) (tenant.BotGroup, error) {
	b, _, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return tenant.BotGroup{}, err
	}
	g, err := s.repo.GetBotGroup(ctx, b.TenantID, b.ID, strings.TrimSpace(groupJID))
	if err != nil {
		return tenant.BotGroup{}, err
	}
	for setting, enabled := range changes {
		switch strings.ToLower(strings.TrimSpace(setting)) {
		case "welcome":
			g.Welcome = enabled
		case "goodbye":
			g.Goodbye = enabled
		case "antilink":
			g.AntiLink = enabled
		case "antispam":
			g.AntiSpam = enabled
		case "antitoxic":
			g.AntiToxic = enabled
		case "antivirtex":
			g.AntiVirtex = enabled
		case "antisticker", "antistickerspam":
			g.AntiStickerSpam = enabled
		case "autokick":
			g.AutoKick = enabled
		default:
			return tenant.BotGroup{}, fmt.Errorf("pengaturan moderasi %q tidak dikenal", setting)
		}
	}
	if !strings.EqualFold(g.Mode, "admin") && !strings.EqualFold(g.Mode, "tag") {
		g.Mode = detectGroupModeFromGuards(g)
	}
	g.UpdatedAt = time.Now().UTC()
	if err := s.repo.SaveBotGroup(ctx, g); err != nil {
		return tenant.BotGroup{}, err
	}
	_ = s.publishCommand(ctx, b, "reload_groups")
	_ = s.PublishGroupsUpdated(ctx, b.TenantID, b.ID)
	return g, nil
}

// LeaveGroup instructs the WhatsApp bot to leave groupJID and removes its group record.
func (s *Service) LeaveGroup(ctx context.Context, actor tenant.Actor, botID, groupJID string) error {
	b, _, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return err
	}
	gjid := strings.TrimSpace(groupJID)
	if gjid == "" {
		return fmt.Errorf("groupJid wajib diisi")
	}
	if s.bus != nil {
		_ = s.bus.PublishCommand(ctx, bot.Event{
			Version:   1,
			Type:      bot.EventControlCmd,
			TenantID:  b.TenantID,
			BotID:     b.ID,
			Command:   "leave_group",
			WAJID:     gjid,
			Timestamp: time.Now().UTC(),
		})
	}
	if err := s.repo.DeleteBotGroup(ctx, b.TenantID, b.ID, gjid); err != nil {
		return err
	}
	_ = s.PublishGroupsUpdated(ctx, b.TenantID, b.ID)
	return nil
}

// SaveGroupMessages updates customizable welcome and goodbye templates for a group.
func (s *Service) SaveGroupMessages(ctx context.Context, actor tenant.Actor, botID, groupJID, welcomeText, goodbyeText string) (tenant.BotGroup, error) {
	b, _, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return tenant.BotGroup{}, err
	}
	gjid := strings.TrimSpace(groupJID)
	g, err := s.repo.GetBotGroup(ctx, b.TenantID, b.ID, gjid)
	if err != nil {
		return tenant.BotGroup{}, err
	}
	prevWelcome := strings.TrimSpace(g.WelcomeText)
	prevGoodbye := strings.TrimSpace(g.GoodbyeText)
	g.WelcomeText = strings.TrimSpace(welcomeText)
	g.GoodbyeText = strings.TrimSpace(goodbyeText)
	if g.WelcomeText != "" && g.WelcomeText != prevWelcome {
		g.Welcome = true
	}
	if g.GoodbyeText != "" && g.GoodbyeText != prevGoodbye {
		g.Goodbye = true
	}
	g.UpdatedAt = time.Now().UTC()
	if err := s.repo.SaveBotGroup(ctx, g); err != nil {
		return tenant.BotGroup{}, err
	}
	_ = s.publishCommand(ctx, b, "reload_groups")
	_ = s.PublishGroupsUpdated(ctx, b.TenantID, b.ID)
	return g, nil
}

// GetGroupRules loads rules_text and max_warnings for a group.
func (s *Service) GetGroupRules(ctx context.Context, actor tenant.Actor, botID, groupJID string) (string, int, error) {
	b, _, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return "", 3, err
	}
	store, ok := s.repo.(tenant.GroupModerationStore)
	if !ok {
		return "", 3, fmt.Errorf("penyimpanan aturan grup tidak tersedia")
	}
	return store.GetGroupRules(ctx, b.ID, strings.TrimSpace(groupJID))
}

// SetGroupRules updates rules_text and/or max_warnings for a group.
func (s *Service) SetGroupRules(ctx context.Context, actor tenant.Actor, botID, groupJID, rulesText string, maxWarnings int) (string, int, error) {
	b, _, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return "", 3, err
	}
	store, ok := s.repo.(tenant.GroupModerationStore)
	if !ok {
		return "", 3, fmt.Errorf("penyimpanan aturan grup tidak tersedia")
	}
	gjid := strings.TrimSpace(groupJID)
	if err := store.SetGroupRules(ctx, b.ID, gjid, rulesText); err != nil {
		return "", 3, err
	}
	if maxWarnings > 0 {
		if err := store.SetGroupMaxWarnings(ctx, b.ID, gjid, maxWarnings); err != nil {
			return "", 3, err
		}
	}
	_ = s.publishCommand(ctx, b, "reload_groups")
	return store.GetGroupRules(ctx, b.ID, gjid)
}

// ListGroupWarnings returns recorded warnings for a group (all members when userJID is empty).
func (s *Service) ListGroupWarnings(ctx context.Context, actor tenant.Actor, botID, groupJID, userJID string) ([]tenant.GroupWarning, error) {
	b, _, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return nil, err
	}
	store, ok := s.repo.(tenant.GroupModerationStore)
	if !ok {
		return []tenant.GroupWarning{}, nil
	}
	return store.ListGroupWarnings(ctx, b.ID, strings.TrimSpace(groupJID), strings.TrimSpace(userJID))
}

// ClearGroupWarnings deletes all recorded warnings for a member in a group.
func (s *Service) ClearGroupWarnings(ctx context.Context, actor tenant.Actor, botID, groupJID, userJID string) error {
	b, _, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return err
	}
	store, ok := s.repo.(tenant.GroupModerationStore)
	if !ok {
		return fmt.Errorf("penyimpanan peringatan tidak tersedia")
	}
	if err := store.ClearGroupWarnings(ctx, b.ID, strings.TrimSpace(groupJID), strings.TrimSpace(userJID)); err != nil {
		return err
	}
	return nil
}

// SaveGroupModConfig normalizes and persists per-group customizable moderation rules.
func (s *Service) SaveGroupModConfig(ctx context.Context, actor tenant.Actor, botID, groupJID string, cfg tenant.GroupModConfig) (tenant.BotGroup, error) {
	b, _, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return tenant.BotGroup{}, err
	}
	g, err := s.repo.GetBotGroup(ctx, b.TenantID, b.ID, strings.TrimSpace(groupJID))
	if err != nil {
		return tenant.BotGroup{}, err
	}
	if cfg.LinkMode != "group_only" {
		cfg.LinkMode = "all"
	}
	cleanList := func(items []string, limit int) []string {
		var out []string
		seen := map[string]bool{}
		for _, raw := range items {
			v := strings.ToLower(strings.TrimSpace(raw))
			if v == "" || seen[v] {
				continue
			}
			seen[v] = true
			out = append(out, v)
			if len(out) >= limit {
				break
			}
		}
		return out
	}
	cfg.LinkWhitelist = cleanList(cfg.LinkWhitelist, 50)
	cfg.BadWords = cleanList(cfg.BadWords, 100)
	cfg.ExemptUsers = cleanList(cfg.ExemptUsers, 100)
	var media []string
	for _, kind := range cleanList(cfg.AntiMedia, 10) {
		switch kind {
		case "image", "video", "audio", "document", "sticker", "contact", "location":
			media = append(media, kind)
		}
	}
	cfg.AntiMedia = media
	cfg.WarningExpiryDays = min(365, max(0, cfg.WarningExpiryDays))
	if cfg.SpamMax < 0 {
		cfg.SpamMax = 0
	} else if cfg.SpamMax > 30 {
		cfg.SpamMax = 30
	}
	if cfg.SpamWindowSec < 0 {
		cfg.SpamWindowSec = 0
	} else if cfg.SpamWindowSec > 120 {
		cfg.SpamWindowSec = 120
	}
	if cfg.StickerMax < 0 {
		cfg.StickerMax = 0
	} else if cfg.StickerMax > 30 {
		cfg.StickerMax = 30
	}
	if cfg.VirtexMaxLen < 0 {
		cfg.VirtexMaxLen = 0
	} else if cfg.VirtexMaxLen > 20000 {
		cfg.VirtexMaxLen = 20000
	}
	if len(cfg.Actions) > 0 {
		cleanActions := make(map[string]string, len(cfg.Actions))
		for k, v := range cfg.Actions {
			switch strings.ToLower(strings.TrimSpace(v)) {
			case "delete", "warn", "kick":
				cleanActions[strings.TrimSpace(k)] = strings.ToLower(strings.TrimSpace(v))
			}
		}
		cfg.Actions = cleanActions
	}
	g.ModConfig = cfg
	g.UpdatedAt = time.Now().UTC()
	if err := s.repo.SaveBotGroup(ctx, g); err != nil {
		return tenant.BotGroup{}, err
	}
	_ = s.publishCommand(ctx, b, "reload_groups")
	_ = s.PublishGroupsUpdated(ctx, b.TenantID, b.ID)
	return g, nil
}

// ListGroupAutoReplies returns keyword auto-replies configured for a group.
func (s *Service) ListGroupAutoReplies(ctx context.Context, actor tenant.Actor, botID, groupJID string) ([]tenant.GroupAutoReply, error) {
	b, _, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return nil, err
	}
	store, ok := s.repo.(tenant.GroupAutomationStore)
	if !ok {
		return []tenant.GroupAutoReply{}, nil
	}
	return store.ListGroupAutoReplies(ctx, b.ID, strings.TrimSpace(groupJID))
}

// SaveGroupAutoReply creates or updates a keyword auto-reply for a group.
func (s *Service) SaveGroupAutoReply(ctx context.Context, actor tenant.Actor, botID, groupJID, keyword, replyText, matchType string) (tenant.GroupAutoReply, error) {
	b, _, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return tenant.GroupAutoReply{}, err
	}
	store, ok := s.repo.(tenant.GroupAutomationStore)
	if !ok {
		return tenant.GroupAutoReply{}, fmt.Errorf("penyimpanan balasan otomatis tidak tersedia")
	}
	kw := strings.ToLower(strings.TrimSpace(keyword))
	reply := strings.TrimSpace(replyText)
	if kw == "" || reply == "" {
		return tenant.GroupAutoReply{}, fmt.Errorf("kata kunci dan isi balasan wajib diisi")
	}
	if len(kw) > 64 {
		return tenant.GroupAutoReply{}, fmt.Errorf("kata kunci maksimal 64 karakter")
	}
	out, err := store.UpsertGroupAutoReply(ctx, b.ID, strings.TrimSpace(groupJID), kw, reply, matchType)
	if err != nil {
		return tenant.GroupAutoReply{}, err
	}
	_ = s.publishCommand(ctx, b, "reload_groups")
	return out, nil
}

func (s *Service) SaveGroupNote(ctx context.Context, actor tenant.Actor, botID, groupID string, input tenant.GroupNoteInput) (tenant.GroupAutoReply, error) {
	b, _, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return tenant.GroupAutoReply{}, err
	}
	store, ok := s.repo.(tenant.GroupMediaAutomationStore)
	if !ok {
		if input.MediaID != "" || input.MinRole != "" && input.MinRole != "all" || input.CooldownSec > 0 || input.MatchType == "trigger" {
			return tenant.GroupAutoReply{}, fmt.Errorf("penyimpanan notes lanjutan tidak tersedia")
		}
		return s.SaveGroupAutoReply(ctx, actor, botID, groupID, input.Keyword, input.ReplyText, input.MatchType)
	}
	item, err := store.UpsertGroupNote(ctx, b.TenantID, b.ID, groupID, input)
	if err == nil {
		_ = s.publishCommand(ctx, b, "reload_groups")
	}
	return item, err
}

// DeleteGroupAutoReply removes a keyword auto-reply from a group.
func (s *Service) DeleteGroupAutoReply(ctx context.Context, actor tenant.Actor, botID, groupJID, keyword string) error {
	b, _, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return err
	}
	store, ok := s.repo.(tenant.GroupAutomationStore)
	if !ok {
		return fmt.Errorf("penyimpanan balasan otomatis tidak tersedia")
	}
	if err := store.DeleteGroupAutoReply(ctx, b.ID, strings.TrimSpace(groupJID), keyword); err != nil {
		return err
	}
	_ = s.publishCommand(ctx, b, "reload_groups")
	return nil
}

// CloneGroupSettings copies guards, mention mode, welcome/goodbye templates, and modConfig
// from sourceJID to targetJID.
func (s *Service) CloneGroupSettings(ctx context.Context, actor tenant.Actor, botID, sourceJID, targetJID string) (tenant.BotGroup, error) {
	b, _, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return tenant.BotGroup{}, err
	}
	srcID := strings.TrimSpace(sourceJID)
	dstID := strings.TrimSpace(targetJID)
	if srcID == "" || dstID == "" || srcID == dstID {
		return tenant.BotGroup{}, fmt.Errorf("grup tujuan tidak valid")
	}
	src, err := s.repo.GetBotGroup(ctx, b.TenantID, b.ID, srcID)
	if err != nil {
		return tenant.BotGroup{}, err
	}
	dst, err := s.repo.GetBotGroup(ctx, b.TenantID, b.ID, dstID)
	if err != nil {
		return tenant.BotGroup{}, err
	}
	dst.Mode = src.Mode
	dst.RequireMention = src.RequireMention
	dst.Welcome = src.Welcome
	dst.Goodbye = src.Goodbye
	dst.AntiLink = src.AntiLink
	dst.AntiSpam = src.AntiSpam
	dst.AntiToxic = src.AntiToxic
	dst.AntiVirtex = src.AntiVirtex
	dst.AntiStickerSpam = src.AntiStickerSpam
	dst.AutoKick = src.AutoKick
	dst.WelcomeText = src.WelcomeText
	dst.GoodbyeText = src.GoodbyeText
	dst.ModConfig = src.ModConfig
	dst.UpdatedAt = time.Now().UTC()
	if err := s.repo.SaveBotGroup(ctx, dst); err != nil {
		return tenant.BotGroup{}, err
	}
	_ = s.publishCommand(ctx, b, "reload_groups")
	return dst, nil
}

// ListGroupModLogs returns recent moderation events for a group.
func (s *Service) ListGroupModLogs(ctx context.Context, actor tenant.Actor, botID, groupJID string) ([]tenant.GroupModLog, error) {
	b, _, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return nil, err
	}
	store, ok := s.repo.(tenant.GroupModLogStore)
	if !ok {
		return []tenant.GroupModLog{}, nil
	}
	return store.ListGroupModLogs(ctx, b.ID, strings.TrimSpace(groupJID), 30)
}

// LockdownGroup switches a group to admin-only mode and closes WhatsApp messaging immediately.
func (s *Service) LockdownGroup(ctx context.Context, actor tenant.Actor, botID, groupJID string) (tenant.BotGroup, error) {
	g, err := s.SetGroupMode(ctx, actor, botID, groupJID, "admin")
	if err != nil {
		return tenant.BotGroup{}, err
	}
	_ = s.SetGroupAnnounce(ctx, actor, botID, groupJID, true)
	if store, ok := s.repo.(tenant.GroupModLogStore); ok {
		_ = store.AddGroupModLog(ctx, g.BotID, g.GroupJID, actor.TenantID, "lockdown", "Mode darurat diaktifkan dari dashboard")
	}
	return g, nil
}

// SetGroupAnnounce asks the WhatsApp bot to open or close a group (admin-only messaging).
func (s *Service) SetGroupAnnounce(ctx context.Context, actor tenant.Actor, botID, groupJID string, closed bool) error {
	b, _, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return err
	}
	gjid := strings.TrimSpace(groupJID)
	if gjid == "" {
		return fmt.Errorf("groupJid wajib diisi")
	}
	if s.bus == nil {
		return fmt.Errorf("event bus tidak tersedia")
	}
	cmd := "group_open"
	if closed {
		cmd = "group_close"
	}
	return s.bus.PublishCommand(ctx, bot.Event{
		Version:   1,
		Type:      bot.EventControlCmd,
		TenantID:  b.TenantID,
		BotID:     b.ID,
		Command:   cmd,
		WAJID:     gjid,
		Timestamp: time.Now().UTC(),
	})
}
