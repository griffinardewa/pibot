package control

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"

	"pibot/shared/core/bot"
	"pibot/shared/core/bus"
	"pibot/shared/core/communication"
	"pibot/shared/core/settings"
	"pibot/shared/core/tenant"
)

// ErrBotNotLinked is returned when a bot lifecycle action is requested before WhatsApp pairing.
var ErrBotNotLinked = errors.New("perangkat belum ditautkan ke WhatsApp")

// ErrInvalidBotLabel is returned when a bot profile name is empty or exceeds the length limit.
var ErrInvalidBotLabel = errors.New("nama profil bot harus diisi dan maksimal 50 karakter")

// Service implements centralized bot control operations shared by Website API, Telegram, and WA Owner commands.
var ErrBotCreationDisabled = errors.New("pembuatan bot baru sedang ditutup oleh Owner")
var ErrPairingDisabled = errors.New("pairing baru sedang ditutup oleh Owner")

type Service struct {
	settings      *settings.Manager
	communication *communication.Store
	repo          tenant.Repository
	bus           bus.EventBus
}

// NewService creates a control Service.
func NewService(repo tenant.Repository, eventBus bus.EventBus) *Service {
	return &Service{repo: repo, bus: eventBus}
}

func (s *Service) SetCommunication(store *communication.Store) { s.communication = store }
func (s *Service) Communication() *communication.Store         { return s.communication }

func (s *Service) SetGlobalSettings(m *settings.Manager) { s.settings = m }

// CreateBotRequest defines inputs to register a new bot slot for a tenant.
type CreateBotRequest struct {
	TenantID         string
	Label            string
	BotMode          string
	OwnerWAJIDs      []string
	OwnerTelegramIDs []int64
	PublicFeatures   bool
	GroupEnabled     bool
}

// CreateBot creates a new bot slot and its initial access policy for a tenant.
func (s *Service) CreateBot(ctx context.Context, actor tenant.Actor, req CreateBotRequest) (tenant.Bot, tenant.AccessPolicy, error) {
	if actor.TenantID == "" || actor.TenantID != req.TenantID {
		return tenant.Bot{}, tenant.AccessPolicy{}, tenant.ErrTenantMismatch
	}
	if s.settings.Snapshot().Access.DisableBotCreation {
		return tenant.Bot{}, tenant.AccessPolicy{}, ErrBotCreationDisabled
	}
	if req.Label == "" {
		req.Label = "WhatsApp Bot"
	}

	t, err := s.repo.GetTenant(ctx, req.TenantID)
	if err != nil {
		return tenant.Bot{}, tenant.AccessPolicy{}, err
	}

	botID := s.allocateBotID(ctx, req.TenantID)
	now := time.Now().UTC()
	botMode := tenant.NormalizeBotMode(req.BotMode)
	b := tenant.Bot{
		ID:         botID,
		TenantID:   req.TenantID,
		Label:      req.Label,
		Status:     bot.StatusPending,
		PowerLevel: bot.PowerActive,
		Pool:       string(t.Plan),
		BotMode:    botMode,
		CreatedAt:  now,
		UpdatedAt:  now,
	}

	var defaultDisabled []string
	if botMode == tenant.BotModeBusiness {
		// Hide entertainment commands by default for a professional business profile.
		defaultDisabled = []string{
			"sticker", "stickeraudio", "addaudio", "toimg", "tovid", "toaudio",
			"meme", "smeme", "brat", "bratvid", "qc", "mix",
			"twitter", "tiktok", "youtube", "threads", "facebook", "instagram", "spotify", "mediafire",
		}
	}

	normOwners := make([]string, 0, len(req.OwnerWAJIDs))
	for _, raw := range req.OwnerWAJIDs {
		if jid := tenant.NormalizeWAJID(raw); jid != "" && !slices.Contains(normOwners, jid) {
			normOwners = append(normOwners, jid)
		}
	}

	policy := tenant.AccessPolicy{
		BotID:            botID,
		TenantID:         req.TenantID,
		PublicFeatures:   req.PublicFeatures,
		GroupEnabled:     req.GroupEnabled,
		DisabledFeatures: defaultDisabled,
		OwnerWAJIDs:      normOwners,
		AllowedWAJIDs:    []string{},
		OwnerTelegramIDs: slices.Clone(req.OwnerTelegramIDs),
		UpdatedAt:        now,
	}

	var createErr error
	if limited, ok := s.repo.(interface {
		CreateBotWithQuota(context.Context, tenant.Bot, tenant.AccessPolicy) error
	}); ok {
		createErr = limited.CreateBotWithQuota(ctx, b, policy)
	} else {
		createErr = s.repo.CreateBot(ctx, b, policy)
	}
	if createErr != nil {
		return tenant.Bot{}, tenant.AccessPolicy{}, createErr
	}
	if stored, readErr := s.repo.GetBot(ctx, req.TenantID, botID); readErr == nil {
		b = stored
	}

	go func() {
		auditCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.repo.AppendAuditLog(auditCtx, tenant.AuditLog{
			TenantID:  req.TenantID,
			BotID:     botID,
			ActorType: string(actor.Channel),
			ActorID:   actorID(actor),
			Action:    "bot.create",
			Detail:    map[string]any{"label": req.Label},
		})
	}()
	return b, policy, nil
}

// ListBots returns a paginated list of bots belonging to actor.TenantID.
func (s *Service) ListBots(ctx context.Context, actor tenant.Actor, limit, offset int) ([]tenant.Bot, error) {
	if actor.TenantID == "" {
		return nil, tenant.ErrTenantMismatch
	}
	return s.repo.ListBots(ctx, tenant.ListBotsFilter{
		TenantID: actor.TenantID,
		Limit:    limit,
		Offset:   offset,
	})
}

// GetBotWithPolicy returns bot and access policy after verifying ownership/authorization.
func (s *Service) GetBotWithPolicy(ctx context.Context, actor tenant.Actor, botID string) (tenant.Bot, tenant.AccessPolicy, error) {
	b, policy, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return tenant.Bot{}, tenant.AccessPolicy{}, err
	}
	return b, policy, nil
}

// StartPairing transitions a bot to pairing and asks whatsapp/ to start QR pairing.
func (s *Service) StartPairing(ctx context.Context, actor tenant.Actor, botID string) error {
	return s.StartPairingWithPhone(ctx, actor, botID, "")
}

// StartPairingWithPhone transitions a bot to pairing; when phone is non-empty, whatsapp/ generates a pairing code instead of QR.
func (s *Service) StartPairingWithPhone(ctx context.Context, actor tenant.Actor, botID, phone string) error {
	if s.settings.Snapshot().Access.DisablePairing {
		return ErrPairingDisabled
	}
	b, _, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return err
	}
	next, err := bot.Transition(b.Status, bot.StatusPairing)
	if err != nil {
		return err
	}
	// Commit the transition before publishing. A fast worker can otherwise
	// have its final status overwritten by a delayed "pairing" write.
	if err := s.repo.UpdateBotStatus(ctx, b.TenantID, b.ID, next, "", ""); err != nil {
		return err
	}
	if err := s.publishPairCommand(ctx, b, strings.TrimSpace(phone)); err != nil {
		return err
	}
	go func() {
		auditCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		method := "qr"
		detail := map[string]any{"method": method}
		if p := strings.TrimSpace(phone); p != "" {
			method = "pairing"
			detail["method"] = method
			detail["phone"] = p
		}
		_ = s.repo.AppendAuditLog(auditCtx, tenant.AuditLog{
			TenantID:  b.TenantID,
			BotID:     b.ID,
			ActorType: string(actor.Channel),
			ActorID:   actorID(actor),
			Action:    "bot.pair",
			Detail:    detail,
		})
	}()
	return nil
}

// StartBot resumes a paired WhatsApp session.
func (s *Service) StartBot(ctx context.Context, actor tenant.Actor, botID string) error {
	b, _, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return err
	}
	if strings.TrimSpace(b.WAJID) == "" {
		return ErrBotNotLinked
	}
	if b.Status != bot.StatusConnected {
		next, err := bot.Transition(b.Status, bot.StatusReconnecting)
		if err != nil {
			return err
		}
		if err := s.repo.UpdateBotStatus(ctx, b.TenantID, b.ID, next, "", ""); err != nil {
			return err
		}
	}
	if err := s.publishCommand(ctx, b, "start"); err != nil {
		return err
	}
	_ = s.repo.AppendAuditLog(ctx, tenant.AuditLog{
		TenantID:  b.TenantID,
		BotID:     b.ID,
		ActorType: string(actor.Channel),
		ActorID:   actorID(actor),
		Action:    "bot.start",
	})
	return nil
}

// PauseBot suspends a running WhatsApp session without logging out.
func (s *Service) PauseBot(ctx context.Context, actor tenant.Actor, botID string) error {
	b, _, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return err
	}
	if strings.TrimSpace(b.WAJID) == "" {
		return ErrBotNotLinked
	}
	next, err := bot.Transition(b.Status, bot.StatusSuspended)
	if err != nil {
		return err
	}
	if err := s.repo.UpdateBotStatus(ctx, b.TenantID, b.ID, next, "", ""); err != nil {
		return err
	}
	if err := s.publishCommand(ctx, b, "pause"); err != nil {
		return err
	}
	_ = s.repo.AppendAuditLog(ctx, tenant.AuditLog{
		TenantID:  b.TenantID,
		BotID:     b.ID,
		ActorType: string(actor.Channel),
		ActorID:   actorID(actor),
		Action:    "bot.pause",
	})
	return nil
}

// RestartBot restarts a paired WhatsApp session cleanly.
func (s *Service) RestartBot(ctx context.Context, actor tenant.Actor, botID string) error {
	b, _, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return err
	}
	if strings.TrimSpace(b.WAJID) == "" {
		return ErrBotNotLinked
	}
	if b.Status != bot.StatusReconnecting {
		next, err := bot.Transition(b.Status, bot.StatusReconnecting)
		if err != nil {
			return err
		}
		if err := s.repo.UpdateBotStatus(ctx, b.TenantID, b.ID, next, "", ""); err != nil {
			return err
		}
	}
	if err := s.publishCommand(ctx, b, "restart"); err != nil {
		return err
	}
	_ = s.repo.AppendAuditLog(ctx, tenant.AuditLog{
		TenantID:  b.TenantID,
		BotID:     b.ID,
		ActorType: string(actor.Channel),
		ActorID:   actorID(actor),
		Action:    "bot.restart",
	})
	return nil
}

// LogoutBot disconnects the WhatsApp login session for botID while keeping the bot profile intact.
func (s *Service) LogoutBot(ctx context.Context, actor tenant.Actor, botID string) error {
	return s.logoutBot(ctx, actor, botID, false)
}

// LogoutBotPermanent disconnects and permanently clears the WhatsApp session data (WAJID, phone, device keys)
// from the database while keeping the bot profile intact.
func (s *Service) LogoutBotPermanent(ctx context.Context, actor tenant.Actor, botID string) error {
	return s.logoutBot(ctx, actor, botID, true)
}

func (s *Service) logoutBot(ctx context.Context, actor tenant.Actor, botID string, permanent bool) error {
	b, _, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return err
	}
	prevWAJID := b.WAJID
	if err := s.repo.ClearBotSession(ctx, b.TenantID, b.ID); err != nil {
		return err
	}
	if s.bus != nil {
		if err := s.bus.PublishCommand(ctx, bot.Event{
			Version:   1,
			Type:      bot.EventControlCmd,
			TenantID:  b.TenantID,
			BotID:     b.ID,
			Command:   "logout",
			WAJID:     prevWAJID,
			DeviceJID: b.DeviceJID,
			Timestamp: time.Now().UTC(),
		}); err != nil {
			return err
		}
	}
	actionName := "bot.logout"
	if permanent {
		actionName = "bot.logout_permanent"
	}
	go func() {
		auditCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.repo.AppendAuditLog(auditCtx, tenant.AuditLog{
			TenantID:  b.TenantID,
			BotID:     b.ID,
			ActorType: string(actor.Channel),
			ActorID:   actorID(actor),
			Action:    actionName,
		})
	}()
	return nil
}

// DeleteBot stops/logs out and deletes the bot record for actor's tenant.
func (s *Service) DeleteBot(ctx context.Context, actor tenant.Actor, botID string) error {
	b, _, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return err
	}
	if err := s.repo.DeleteBot(ctx, b.TenantID, b.ID); err != nil {
		return err
	}
	if err := s.publishCommand(ctx, b, "delete"); err != nil {
		return err
	}
	_ = s.repo.AppendAuditLog(ctx, tenant.AuditLog{
		TenantID:  b.TenantID,
		BotID:     b.ID,
		ActorType: string(actor.Channel),
		ActorID:   actorID(actor),
		Action:    "bot.delete",
	})
	return nil
}

// UpdateBotLabel renames a bot profile for actor's tenant.
func (s *Service) UpdateBotLabel(ctx context.Context, actor tenant.Actor, botID, label string) (tenant.Bot, error) {
	b, _, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return tenant.Bot{}, err
	}
	trimmed := strings.TrimSpace(label)
	if n := len([]rune(trimmed)); n == 0 || n > 50 {
		return tenant.Bot{}, ErrInvalidBotLabel
	}
	oldLabel := b.Label
	if err := s.repo.UpdateBotLabel(ctx, b.TenantID, b.ID, trimmed); err != nil {
		return tenant.Bot{}, err
	}
	b.Label = trimmed
	b.UpdatedAt = time.Now().UTC()
	go func() {
		auditCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.repo.AppendAuditLog(auditCtx, tenant.AuditLog{
			TenantID:  b.TenantID,
			BotID:     b.ID,
			ActorType: string(actor.Channel),
			ActorID:   actorID(actor),
			Action:    "bot.rename",
			Detail:    map[string]any{"old_label": oldLabel, "label": trimmed},
		})
	}()
	return b, nil
}

// AddAllowedWA grants sensitive control permission to another WhatsApp number for botID.
func (s *Service) AddAllowedWA(ctx context.Context, actor tenant.Actor, botID, phoneOrJID string, asOwner bool) (tenant.AccessPolicy, error) {
	b, policy, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return tenant.AccessPolicy{}, err
	}
	jid := tenant.NormalizeWAJID(phoneOrJID)
	if jid == "" {
		return tenant.AccessPolicy{}, fmt.Errorf("invalid WhatsApp number or JID")
	}

	if asOwner {
		if !slices.Contains(policy.OwnerWAJIDs, jid) {
			policy.OwnerWAJIDs = append(policy.OwnerWAJIDs, jid)
		}
	} else {
		if !slices.Contains(policy.AllowedWAJIDs, jid) {
			policy.AllowedWAJIDs = append(policy.AllowedWAJIDs, jid)
		}
	}
	policy.UpdatedAt = time.Now().UTC()

	if err := s.repo.SaveAccessPolicy(ctx, policy); err != nil {
		return tenant.AccessPolicy{}, err
	}
	_ = s.publishCommand(ctx, b, "reload_policy")
	_ = s.publishPolicyUpdated(ctx, b)
	_ = s.repo.AppendAuditLog(ctx, tenant.AuditLog{
		TenantID:  b.TenantID,
		BotID:     b.ID,
		ActorType: string(actor.Channel),
		ActorID:   actorID(actor),
		Action:    "bot.access.add_wa",
		Detail:    map[string]any{"jid": jid, "as_owner": asOwner},
	})
	return policy, nil
}

// RemoveAllowedWA revokes WhatsApp control permission from a number/JID.
func (s *Service) RemoveAllowedWA(ctx context.Context, actor tenant.Actor, botID, phoneOrJID string) (tenant.AccessPolicy, error) {
	b, policy, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return tenant.AccessPolicy{}, err
	}
	jid := tenant.NormalizeWAJID(phoneOrJID)
	if jid == "" {
		return tenant.AccessPolicy{}, fmt.Errorf("invalid WhatsApp number or JID")
	}

	policy.AllowedWAJIDs = slices.DeleteFunc(policy.AllowedWAJIDs, func(s string) bool {
		return tenant.NormalizeWAJID(s) == jid
	})
	policy.OwnerWAJIDs = slices.DeleteFunc(policy.OwnerWAJIDs, func(s string) bool {
		return tenant.NormalizeWAJID(s) == jid
	})
	policy.UpdatedAt = time.Now().UTC()

	if err := s.repo.SaveAccessPolicy(ctx, policy); err != nil {
		return tenant.AccessPolicy{}, err
	}
	_ = s.publishCommand(ctx, b, "reload_policy")
	_ = s.publishPolicyUpdated(ctx, b)
	_ = s.repo.AppendAuditLog(ctx, tenant.AuditLog{
		TenantID:  b.TenantID,
		BotID:     b.ID,
		ActorType: string(actor.Channel),
		ActorID:   actorID(actor),
		Action:    "bot.access.remove_wa",
		Detail:    map[string]any{"jid": jid},
	})
	return policy, nil
}

// UpdatePolicyFlags updates public_features and group_enabled flags on a bot.
func (s *Service) UpdatePolicyFlags(ctx context.Context, actor tenant.Actor, botID string, publicFeatures, groupEnabled bool) (tenant.AccessPolicy, error) {
	b, policy, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return tenant.AccessPolicy{}, err
	}
	policy.PublicFeatures = publicFeatures
	policy.GroupEnabled = groupEnabled
	policy.UpdatedAt = time.Now().UTC()

	if err := s.repo.SaveAccessPolicy(ctx, policy); err != nil {
		return tenant.AccessPolicy{}, err
	}
	_ = s.publishCommand(ctx, b, "reload_policy")
	_ = s.publishPolicyUpdated(ctx, b)
	_ = s.repo.AppendAuditLog(ctx, tenant.AuditLog{
		TenantID:  b.TenantID,
		BotID:     b.ID,
		ActorType: string(actor.Channel),
		ActorID:   actorID(actor),
		Action:    "bot.access.flags",
		Detail:    map[string]any{"public_features": publicFeatures, "group_enabled": groupEnabled},
	})
	return policy, nil
}

func (s *Service) loadAuthorized(ctx context.Context, actor tenant.Actor, botID string) (tenant.Bot, tenant.AccessPolicy, error) {
	b, err := s.repo.GetBotByID(ctx, botID)
	if err != nil {
		return tenant.Bot{}, tenant.AccessPolicy{}, err
	}
	policy, err := s.repo.GetAccessPolicy(ctx, b.TenantID, b.ID)
	if err != nil {
		return tenant.Bot{}, tenant.AccessPolicy{}, err
	}
	if err := tenant.CanRunSensitiveCommand(b, policy, actor); err != nil {
		return tenant.Bot{}, tenant.AccessPolicy{}, err
	}
	return b, policy, nil
}

func (s *Service) publishCommand(ctx context.Context, b tenant.Bot, cmd string) error {
	return s.publishCommandWithPhone(ctx, b, cmd, "")
}

func (s *Service) publishPairCommand(ctx context.Context, b tenant.Bot, phone string) error {
	return s.publishCommandWithPhone(ctx, b, "pair", phone)
}

func (s *Service) publishCommandWithPhone(ctx context.Context, b tenant.Bot, cmd, phone string) error {
	if s.bus == nil {
		return nil
	}
	return s.bus.PublishCommand(ctx, bot.Event{
		Version:   1,
		Type:      bot.EventControlCmd,
		TenantID:  b.TenantID,
		BotID:     b.ID,
		Command:   cmd,
		WAJID:     b.WAJID,
		DeviceJID: b.DeviceJID,
		Phone:     phone,
		Timestamp: time.Now().UTC(),
	})
}

// publishPolicyUpdated notifies subscribers (such as dashboard SSE) that a bot's policy changed.
func (s *Service) publishPolicyUpdated(ctx context.Context, b tenant.Bot) error {
	if s == nil || s.bus == nil || b.TenantID == "" || b.ID == "" {
		return nil
	}
	return s.bus.PublishEvent(ctx, bot.Event{
		Version:   1,
		Type:      bot.EventPolicyUpdated,
		TenantID:  b.TenantID,
		BotID:     b.ID,
		Timestamp: time.Now().UTC(),
	})
}

// PublishGroupsUpdated notifies subscribers (such as dashboard SSE) that a bot's group list changed.
func (s *Service) PublishGroupsUpdated(ctx context.Context, tenantID, botID string) error {
	if s == nil || s.bus == nil || tenantID == "" || botID == "" {
		return nil
	}
	return s.bus.PublishEvent(ctx, bot.Event{
		Version:   1,
		Type:      bot.EventGroupsUpdated,
		TenantID:  tenantID,
		BotID:     botID,
		Timestamp: time.Now().UTC(),
	})
}

// RecordBotMetrics persists buffered message/command/user telemetry if the repository supports it.
func (s *Service) RecordBotMetrics(ctx context.Context, tenantID, botID string, inboundDelta, outboundDelta int64, cmdDeltas map[string]int64, userDeltas []tenant.BotUserStatDelta) error {
	if s == nil || s.repo == nil {
		return nil
	}
	mr, ok := s.repo.(tenant.MetricsRepository)
	if !ok {
		return nil
	}
	return mr.RecordBotMetrics(ctx, tenantID, botID, inboundDelta, outboundDelta, cmdDeltas, userDeltas)
}

// RecordBotActivityDetails records group and feature activity for a bot.
func (s *Service) RecordBotActivityDetails(ctx context.Context, tenantID, botID string, groups map[string]int64, features map[string]tenant.BotFeatureDelta) error {
	if repo, ok := s.repo.(tenant.ActivityRepository); ok {
		return repo.RecordBotActivityDetails(ctx, tenantID, botID, groups, features)
	}
	return nil
}

func (s *Service) RecordBotMetricsBatch(ctx context.Context, deltas []tenant.BotMetricsDelta) error {
	if repo, ok := s.repo.(tenant.BatchMetricsRepository); ok {
		return repo.RecordBotMetricsBatch(ctx, deltas)
	}
	for _, d := range deltas {
		if err := s.RecordBotMetrics(ctx, d.TenantID, d.BotID, d.Inbound, d.Outbound, d.Commands, d.Users); err != nil {
			return err
		}
		if err := s.RecordBotActivityDetails(ctx, d.TenantID, d.BotID, d.Groups, d.Features); err != nil {
			return err
		}
	}
	return nil
}

// GetBotActivityChart loads the selected bot's message chart.
func (s *Service) GetBotActivityChart(ctx context.Context, actor tenant.Actor, botID string, days int) (tenant.BotActivityChart, error) {
	b, _, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return tenant.BotActivityChart{}, err
	}
	if repo, ok := s.repo.(tenant.ActivityChartRepository); ok {
		return repo.GetBotActivityChart(ctx, b.TenantID, b.ID, days)
	}
	return tenant.BotActivityChart{}, nil
}

// GetBotActivityReport returns the selected bot’s daily activity.
func (s *Service) GetBotActivityReport(ctx context.Context, actor tenant.Actor, botID string, days int) (tenant.BotActivityReport, error) {
	b, _, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return tenant.BotActivityReport{}, err
	}
	if repo, ok := s.repo.(tenant.ActivityRepository); ok {
		return repo.GetBotActivityReport(ctx, b.TenantID, b.ID, days)
	}
	return tenant.BotActivityReport{}, nil
}

// GetBotMetrics loads aggregated message and command counters for botID.
func (s *Service) GetBotMetrics(ctx context.Context, actor tenant.Actor, botID string) (tenant.BotMetrics, error) {
	b, _, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return tenant.BotMetrics{}, err
	}
	mr, ok := s.repo.(tenant.MetricsRepository)
	if !ok {
		return tenant.BotMetrics{BotID: b.ID, TenantID: b.TenantID, CommandCounts: map[string]int64{}}, nil
	}
	return mr.GetBotMetrics(ctx, b.TenantID, b.ID)
}

// ListTopBotUsers returns the most active users for botID.
func (s *Service) ListTopBotUsers(ctx context.Context, actor tenant.Actor, botID string, limit int) ([]tenant.BotUserStat, error) {
	b, _, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return nil, err
	}
	mr, ok := s.repo.(tenant.MetricsRepository)
	if !ok {
		return nil, nil
	}
	return mr.ListTopBotUsers(ctx, b.TenantID, b.ID, limit)
}

func actorID(a tenant.Actor) string {
	switch a.Channel {
	case tenant.ChannelOwner:
		return a.OwnerID
	case tenant.ChannelWebsite:
		return a.TenantID
	case tenant.ChannelWhatsApp:
		return a.WAJID
	case tenant.ChannelTelegram:
		return fmt.Sprintf("%d", a.TelegramID)
	default:
		return "unknown"
	}
}

func (s *Service) allocateBotID(ctx context.Context, tenantID string) string {
	for range 5 {
		id := newBotID()
		if _, err := s.repo.GetBot(ctx, tenantID, id); err != nil {
			return id
		}
	}
	return newBotID()
}

func newBotID() string {
	n, err := rand.Int(rand.Reader, big.NewInt(90_000_000))
	if err != nil {
		return fmt.Sprintf("%08d", 10_000_000+(time.Now().UnixNano()%90_000_000))
	}
	return fmt.Sprintf("%08d", 10_000_000+n.Int64())
}
