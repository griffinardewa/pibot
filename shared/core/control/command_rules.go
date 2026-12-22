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

func (s *Service) PublishRuntimeApplied(ctx context.Context, tenantID, botID string, revision int64) {
	if s.bus != nil {
		_ = s.bus.PublishEvent(ctx, bot.Event{Version: 1, Type: bot.EventPolicyUpdated, TenantID: tenantID, BotID: botID, ResourceID: botID, ResourceStatus: "applied", Revision: revision, Timestamp: time.Now().UTC()})
	}
}

var ErrInvalidRuntimeRule = errors.New("aturan runtime tidak valid")

type CommandInfo struct {
	Name             string `json:"name"`
	Feature          string `json:"feature"`
	Description      string `json:"description"`
	Scope            string `json:"scope"`
	MinRole          string `json:"minRole"`
	Enabled          bool   `json:"enabled"`
	MinRoleFloor     string `json:"minRoleFloor"`
	EffectiveEnabled bool   `json:"effectiveEnabled"`
}

func CommandCatalog() []CommandInfo {
	admin := map[string]bool{"kick": true, "hidetag": true, "tagall": true, "open": true, "close": true, "promote": true, "demote": true, "delete": true, "warn": true, "unwarn": true, "linkgroup": true, "resetlink": true, "joinrequests": true, "joinapproval": true, "approve": true, "reject": true, "members": true, "groupschedule": true, "topmember": true, "inactive": true, "memberinfo": true, "mute": true, "unmute": true, "noteadd": true, "notedel": true}
	var commands []CommandInfo
	for _, feature := range CatalogFeatures() {
		item := CommandInfo{Name: feature.Command, Feature: feature.Key, Description: feature.Description, Scope: "all", MinRole: "all", Enabled: true}
		if feature.Category == "Grup" {
			item.Scope = "group"
		}
		if feature.Key == "reminder" || feature.Key == "broadcast_subscription" {
			item.Scope = "private"
		}
		if admin[feature.Key] {
			item.MinRole = "admin"
		}
		commands = append(commands, item)
	}
	commands = append(commands,
		CommandInfo{Name: ".reminders", Feature: "reminder", Description: "Lihat pengingat pribadi", Scope: "private", MinRole: "all", Enabled: true},
		CommandInfo{Name: ".remindcancel", Feature: "reminder", Description: "Batalkan pengingat pribadi", Scope: "private", MinRole: "all", Enabled: true},
		CommandInfo{Name: ".unsubscribe", Feature: "broadcast_subscription", Description: "Berhenti menerima pengumuman", Scope: "private", MinRole: "all", Enabled: true},
		CommandInfo{Name: ".menu", Feature: "menu", Description: "Daftar perintah", Scope: "all", MinRole: "all", Enabled: true},
		CommandInfo{Name: ".status", Feature: "ping", Description: "Status runtime", Scope: "all", MinRole: "all", Enabled: true},
		CommandInfo{Name: ".quota", Feature: "ping", Description: "Sisa kuota", Scope: "all", MinRole: "all", Enabled: true},
		CommandInfo{Name: ".ban", Feature: "ping", Description: "Blokir pengguna atau grup", Scope: "all", MinRole: "owner", Enabled: true},
		CommandInfo{Name: ".unban", Feature: "ping", Description: "Buka blokir pengguna atau grup", Scope: "all", MinRole: "owner", Enabled: true},
		CommandInfo{Name: ".batal", Feature: "addaudio", Description: "Batalkan tambah audio", Scope: "all", MinRole: "all", Enabled: true},
		CommandInfo{Name: ".vn", Feature: "toaudio", Description: "Ubah media menjadi voice note", Scope: "all", MinRole: "all", Enabled: true},
		CommandInfo{Name: ".kurir", Feature: "resi", Description: "Daftar ekspedisi", Scope: "all", MinRole: "all", Enabled: true},
		CommandInfo{Name: ".setrules", Feature: "rules", Description: "Atur peraturan grup", Scope: "group", MinRole: "admin", Enabled: true},
	)
	return commands
}

func CommandByName(raw string) (CommandInfo, bool) {
	name := "." + strings.TrimLeft(strings.ToLower(strings.TrimSpace(raw)), "./")
	for _, item := range CommandCatalog() {
		if item.Name == name {
			return item, true
		}
	}
	return CommandInfo{}, false
}

func RoleRank(role string) int {
	switch role {
	case "all":
		return 1
	case "admin":
		return 2
	case "owner":
		return 3
	default:
		return 0
	}
}

func (s *Service) GetCommandRules(ctx context.Context, actor tenant.Actor, botID string) ([]CommandInfo, tenant.RuntimeRules, error) {
	b, pol, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return nil, tenant.RuntimeRules{}, err
	}
	store, ok := s.repo.(tenant.RuntimeRulesStore)
	if !ok {
		return nil, tenant.RuntimeRules{}, fmt.Errorf("penyimpanan aturan perintah belum tersedia")
	}
	rules, err := store.GetRuntimeRules(ctx, b.TenantID, b.ID)
	if err != nil {
		return nil, tenant.RuntimeRules{}, err
	}
	items := CommandCatalog()
	for i := range items {
		item := &items[i]
		item.MinRoleFloor = item.MinRole
		rule := rules.Commands[item.Name]
		if RoleRank(rule.MinRole) > RoleRank(item.MinRole) {
			item.MinRole = rule.MinRole
		}
		item.Enabled = rule.Enabled == nil || *rule.Enabled
		item.EffectiveEnabled = item.Enabled && RuntimeFeatureRestriction(b, pol, s.settings, item.Feature, "") == ""
	}
	return items, rules, nil
}

func (s *Service) SetCommandRule(ctx context.Context, actor tenant.Actor, botID, name string, enabled *bool, role string) (tenant.RuntimeRules, error) {
	b, _, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return tenant.RuntimeRules{}, err
	}
	item, ok := CommandByName(name)
	if !ok || (enabled == nil && role == "") {
		return tenant.RuntimeRules{}, fmt.Errorf("%w: perintah atau konfigurasi", ErrInvalidRuntimeRule)
	}
	if role != "" && (RoleRank(role) < RoleRank(item.MinRole) || RoleRank(role) == 0) {
		return tenant.RuntimeRules{}, fmt.Errorf("%w: hak akses minimum perintah adalah %s", ErrInvalidRuntimeRule, item.MinRole)
	}
	store, ok := s.repo.(tenant.RuntimeRulesStore)
	if !ok {
		return tenant.RuntimeRules{}, fmt.Errorf("penyimpanan aturan perintah belum tersedia")
	}
	rules, err := store.SetCommandRule(ctx, b.TenantID, b.ID, item.Name, enabled, role)
	if err != nil {
		return rules, err
	}
	_ = s.publishCommand(ctx, b, "reload_policy")
	s.auditAsync(tenant.AuditLog{TenantID: b.TenantID, BotID: b.ID, ActorType: string(actor.Channel), ActorID: actorID(actor), Action: "bot.command.policy", Detail: map[string]any{"name": item.Name, "enabled": enabled, "minRole": role, "revision": rules.Revision}})
	return rules, nil
}

func (s *Service) SetFeatureOverride(ctx context.Context, actor tenant.Actor, botID string, override tenant.FeatureOverride) (tenant.RuntimeRules, error) {
	b, _, err := s.loadAuthorized(ctx, actor, botID)
	if err != nil {
		return tenant.RuntimeRules{}, err
	}
	key, ok := NormalizeFeatureKey(override.Feature)
	if !ok {
		return tenant.RuntimeRules{}, fmt.Errorf("%w: fitur", ErrInvalidRuntimeRule)
	}
	override.Feature = key
	switch override.Scope {
	case "group":
		override.Target = strings.TrimSpace(override.Target)
		if _, err = s.repo.GetBotGroup(ctx, b.TenantID, b.ID, override.Target); err != nil {
			return tenant.RuntimeRules{}, err
		}
	case "user":
		override.Target = tenant.NormalizeWAJID(override.Target)
		user, server, found := strings.Cut(override.Target, "@")
		if !found || user == "" || (server != "s.whatsapp.net" && server != "lid") || strings.IndexFunc(user, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
			return tenant.RuntimeRules{}, fmt.Errorf("%w: nomor member", ErrInvalidRuntimeRule)
		}
	default:
		return tenant.RuntimeRules{}, fmt.Errorf("%w: scope fitur", ErrInvalidRuntimeRule)
	}
	store, ok := s.repo.(tenant.RuntimeRulesStore)
	if !ok {
		return tenant.RuntimeRules{}, fmt.Errorf("penyimpanan aturan perintah belum tersedia")
	}
	rules, err := store.SetFeatureOverride(ctx, b.TenantID, b.ID, override)
	if err != nil {
		return rules, err
	}
	_ = s.publishCommand(ctx, b, "reload_policy")
	s.auditAsync(tenant.AuditLog{TenantID: b.TenantID, BotID: b.ID, ActorType: string(actor.Channel), ActorID: actorID(actor), Action: "bot.feature.override", Detail: map[string]any{"scope": override.Scope, "target": override.Target, "feature": override.Feature, "enabled": override.Enabled, "revision": rules.Revision}})
	return rules, nil
}
