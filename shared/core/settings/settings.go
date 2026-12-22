package settings

import (
	"context"
	"encoding/json"
	"net"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"pibot/shared/core/bot"
	"pibot/shared/core/bus"
)

// EventConfigReload is published on bus.ChannelBotCommands whenever Owner updates system_settings.
const EventConfigReload = "config.reload"

// MaintenanceConfig defines per-service global maintenance toggles stored in system_settings.
type MaintenanceConfig struct {
	Website  bool   `json:"website"`
	API      bool   `json:"api"`
	WhatsApp bool   `json:"whatsapp"`
	Telegram bool   `json:"telegram"`
	Message  string `json:"message"`
}

// FeatureFlagsConfig defines global kill-switches and rate/media limits stored in system_settings.
type FeatureFlagsConfig struct {
	DisabledFeatures   []string `json:"disabled_features"`
	MaxMediaMB         int      `json:"max_media_mb"`
	CommandCooldownSec int      `json:"command_cooldown_sec"`
	RateLimitPerMin    int      `json:"rate_limit_per_min"`
}

type AccessConfig struct {
	DisableRegistration bool `json:"disable_registration"`
	DisableBotCreation  bool `json:"disable_bot_creation"`
	DisablePairing      bool `json:"disable_pairing"`
}

type TemplatesConfig struct {
	WelcomeTelegram string `json:"welcome_telegram"`
	BannerWebsite   string `json:"banner_website"`
	ExpiredMessage  string `json:"expired_message"`
	BannedMessage   string `json:"banned_message"`
}

type Rule struct{ Pattern, Action string }

type PlanConfig struct {
	DailyQuota      int
	AllowedFeatures []string
	MaxGroups       int
	Disabled        bool
}

type AutoReply struct {
	Keyword, Text, MatchType string
}

// Snapshot holds a consistent immutable view of global platform settings.
type Snapshot struct {
	Maintenance  MaintenanceConfig
	FeatureFlags FeatureFlagsConfig
	Access       AccessConfig
	Templates    TemplatesConfig
	AutoReplies  []AutoReply
	Plans        map[string]PlanConfig
	ExtraQuota   map[string]int
	IPRules      []Rule
	DomainRules  []Rule
	LoadedAt     time.Time
}

// Manager provides low-latency cached access to system_settings with TTL refresh and hot-reload.
type Manager struct {
	pool *pgxpool.Pool
	ttl  time.Duration

	reloadMu sync.Mutex
	mu       sync.RWMutex
	snap     Snapshot
}

// NewManager creates a Manager backed by pool (may be nil for unit tests or offline mode).
func NewManager(pool *pgxpool.Pool) *Manager {
	return &Manager{
		pool: pool,
		ttl:  30 * time.Second,
		snap: Snapshot{
			Maintenance: MaintenanceConfig{
				Message: "Sistem sedang dalam pemeliharaan. Silakan coba beberapa saat lagi.",
			},
			FeatureFlags: FeatureFlagsConfig{
				DisabledFeatures:   []string{},
				MaxMediaMB:         25,
				CommandCooldownSec: 2,
				RateLimitPerMin:    120,
			},
		},
	}
}

// SetSnapshot directly replaces the cached snapshot (useful for unit tests and hot updates).
func (m *Manager) SetSnapshot(snap Snapshot) {
	if snap.LoadedAt.IsZero() {
		snap.LoadedAt = time.Now().UTC()
	}
	if strings.TrimSpace(snap.Maintenance.Message) == "" {
		snap.Maintenance.Message = "Sistem sedang dalam pemeliharaan. Silakan coba beberapa saat lagi."
	}
	m.mu.Lock()
	m.snap = snap
	m.mu.Unlock()
}

// Snapshot returns the currently cached settings snapshot.
func (m *Manager) Snapshot() Snapshot {
	if m == nil {
		return Snapshot{}
	}
	m.mu.RLock()
	s := m.snap
	m.mu.RUnlock()
	return s
}

// MatchReply matches active global rules, preferring exact matches.
func (m *Manager) MatchReply(text string) string {
	text = strings.ToLower(strings.TrimSpace(text))
	if text == "" {
		return ""
	}
	for _, rule := range m.Snapshot().AutoReplies {
		key := strings.ToLower(strings.TrimSpace(rule.Keyword))
		if key != "" && (text == key || (rule.MatchType == "contains" && strings.Contains(text, key))) {
			return rule.Text
		}
	}
	return ""
}

// IsMaintenance reports whether the named service ("website", "api", "whatsapp", "telegram")
// is currently in global maintenance mode.
func (m *Manager) IsMaintenance(service string) (bool, string) {
	if m == nil {
		return false, ""
	}
	s := m.Snapshot()
	msg := s.Maintenance.Message
	if strings.TrimSpace(msg) == "" {
		msg = "Sistem sedang dalam pemeliharaan. Silakan coba beberapa saat lagi."
	}
	switch strings.ToLower(strings.TrimSpace(service)) {
	case "website":
		return s.Maintenance.Website, msg
	case "api":
		return s.Maintenance.API, msg
	case "whatsapp", "wa":
		return s.Maintenance.WhatsApp, msg
	case "telegram", "tg":
		return s.Maintenance.Telegram, msg
	default:
		return false, ""
	}
}

// IsFeatureDisabled reports whether featureKey is globally disabled via feature_flags.
func (m *Manager) IsFeatureDisabled(featureKey string) bool {
	if m == nil {
		return false
	}
	key := strings.ToLower(strings.TrimSpace(featureKey))
	if key == "" || key == "menu" || key == "ping" {
		return false
	}
	s := m.Snapshot()
	for _, item := range s.FeatureFlags.DisabledFeatures {
		if strings.EqualFold(strings.TrimSpace(item), key) {
			return true
		}
	}
	return false
}

var linkURL = regexp.MustCompile(`(?i)https?://[^\s<>"']+|(?:chat\.whatsapp\.com|wa\.me)/\S+`)

// BlockedDomain checks configured domain rules against actual URL hostnames.
func (m *Manager) BlockedDomain(text string) bool {
	rules := m.Snapshot().DomainRules
	if len(rules) == 0 {
		return false
	}
	for _, raw := range linkURL.FindAllString(text, -1) {
		if !strings.Contains(raw, "://") {
			raw = "https://" + raw
		}
		u, err := url.Parse(strings.TrimRight(raw, ".,;!?)]}"))
		if err != nil {
			continue
		}
		host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
		action := ""
		specificity := -1
		for _, rule := range rules {
			pattern := strings.TrimSuffix(strings.TrimPrefix(strings.ToLower(rule.Pattern), "*."), ".")
			if pattern == "" || (host != pattern && !strings.HasSuffix(host, "."+pattern)) {
				continue
			}
			if len(pattern) > specificity || (len(pattern) == specificity && rule.Action == "allow") {
				specificity = len(pattern)
				action = rule.Action
			}
		}
		if action == "block" {
			return true
		}
	}
	return false
}
func (m *Manager) IsIPBlocked(value string) bool {
	ip := net.ParseIP(value)
	if ip == nil || ip.IsLoopback() {
		return false
	}
	blocked := false
	for _, rule := range m.Snapshot().IPRules {
		match := false
		if _, network, err := net.ParseCIDR(rule.Pattern); err == nil {
			match = network.Contains(ip)
		} else if parsed := net.ParseIP(rule.Pattern); parsed != nil {
			match = parsed.Equal(ip)
		}
		if match && rule.Action == "allow" {
			return false
		}
		if match && rule.Action == "block" {
			blocked = true
		}
	}
	return blocked
}

// PlanQuota returns the active plan quota plus any unexpired tenant add-on.
func (m *Manager) PlanQuota(plan, tenantID string) (int, bool) {
	snap := m.Snapshot()
	cfg, ok := snap.Plans[strings.ToLower(strings.TrimSpace(plan))]
	if !ok {
		return 0, false
	}
	if cfg.DailyQuota <= 0 {
		return 0, true
	}
	return cfg.DailyQuota + snap.ExtraQuota[tenantID], true
}
func (m *Manager) PlanFeatureAllowed(plan, feature string) bool {
	cfg, ok := m.Snapshot().Plans[strings.ToLower(strings.TrimSpace(plan))]
	if feature == "menu" || feature == "ping" {
		return true
	}
	if ok && cfg.Disabled {
		return false
	}
	if !ok || len(cfg.AllowedFeatures) == 0 {
		return true
	}
	for _, item := range cfg.AllowedFeatures {
		if strings.EqualFold(item, feature) {
			return true
		}
	}
	return false
}

func (m *Manager) PlanMaxGroups(plan string) (int, bool) {
	cfg, ok := m.Snapshot().Plans[strings.ToLower(strings.TrimSpace(plan))]
	if !ok {
		return 0, false
	}
	if cfg.Disabled {
		return 0, true
	}
	return cfg.MaxGroups, true
}

// Reload fetches maintenance and feature_flags from system_settings.
// Silently keeps the previous snapshot if the table does not exist yet.
func (m *Manager) Reload(ctx context.Context) error {
	if m == nil || m.pool == nil {
		return nil
	}
	m.reloadMu.Lock()
	defer m.reloadMu.Unlock()
	loadCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	rows, err := m.pool.Query(loadCtx, `
		SELECT key, value
		FROM system_settings
		WHERE key IN ('maintenance', 'feature_flags', 'access', 'templates')
	`)
	if err != nil {
		return err
	}
	defer rows.Close()

	next := m.Snapshot()

	for rows.Next() {
		var k string
		var raw []byte
		if err := rows.Scan(&k, &raw); err != nil {
			continue
		}
		switch k {
		case "maintenance":
			var mc MaintenanceConfig
			if json.Unmarshal(raw, &mc) == nil {
				if strings.TrimSpace(mc.Message) == "" {
					mc.Message = "Sistem sedang dalam pemeliharaan. Silakan coba beberapa saat lagi."
				}
				next.Maintenance = mc
			}
		case "feature_flags":
			fc := FeatureFlagsConfig{MaxMediaMB: 25, CommandCooldownSec: 2, RateLimitPerMin: 120}
			if json.Unmarshal(raw, &fc) == nil {
				next.FeatureFlags = fc
			}
		case "access":
			var ac AccessConfig
			if json.Unmarshal(raw, &ac) == nil {
				next.Access = ac
			}
		case "templates":
			var tc TemplatesConfig
			if json.Unmarshal(raw, &tc) == nil {
				next.Templates = tc
			}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	replies, err := m.pool.Query(loadCtx, `SELECT keyword, reply_text, match_type FROM global_auto_replies
		WHERE is_active ORDER BY (match_type = 'exact') DESC, length(keyword) DESC, id ASC`)
	if err != nil {
		return err
	}
	defer replies.Close()
	next.AutoReplies = nil
	for replies.Next() {
		var rule AutoReply
		if err := replies.Scan(&rule.Keyword, &rule.Text, &rule.MatchType); err != nil {
			return err
		}
		next.AutoReplies = append(next.AutoReplies, rule)
	}
	if err := replies.Err(); err != nil {
		return err
	}
	replies.Close()
	plans, err := m.pool.Query(loadCtx, `SELECT id,daily_quota,allowed_features,max_groups,NOT is_active FROM plans`)
	if err != nil {
		return err
	}
	defer plans.Close()
	next.Plans = map[string]PlanConfig{}
	for plans.Next() {
		var id string
		var cfg PlanConfig
		var raw []byte
		if err = plans.Scan(&id, &cfg.DailyQuota, &raw, &cfg.MaxGroups, &cfg.Disabled); err != nil {
			return err
		}
		if err = json.Unmarshal(raw, &cfg.AllowedFeatures); err != nil {
			return err
		}
		next.Plans[id] = cfg
	}
	if err = plans.Err(); err != nil {
		return err
	}
	plans.Close()
	addons, err := m.pool.Query(loadCtx, `SELECT tenant_id,COALESCE(SUM(qty),0)::int FROM tenant_addons WHERE addon_type='extra_quota' AND (expires_at IS NULL OR expires_at>NOW()) GROUP BY tenant_id`)
	if err != nil {
		return err
	}
	defer addons.Close()
	next.ExtraQuota = map[string]int{}
	for addons.Next() {
		var id string
		var qty int
		if err = addons.Scan(&id, &qty); err != nil {
			return err
		}
		next.ExtraQuota[id] = qty
	}
	if err = addons.Err(); err != nil {
		return err
	}
	addons.Close()
	rules, err := m.pool.Query(loadCtx, `SELECT 'ip',cidr,action FROM ip_rules WHERE expires_at IS NULL OR expires_at>NOW() UNION ALL SELECT 'domain',pattern,action FROM global_domain_rules`)
	if err != nil {
		return err
	}
	defer rules.Close()
	next.IPRules = nil
	next.DomainRules = nil
	for rules.Next() {
		var kind string
		var rule Rule
		if err = rules.Scan(&kind, &rule.Pattern, &rule.Action); err != nil {
			return err
		}
		if kind == "ip" {
			next.IPRules = append(next.IPRules, rule)
		} else {
			next.DomainRules = append(next.DomainRules, rule)
		}
	}
	if err = rules.Err(); err != nil {
		return err
	}
	next.LoadedAt = time.Now().UTC()
	m.SetSnapshot(next)
	return nil
}

// Start performs an initial reload, refreshes periodically every ttl, and listens
// for config.reload commands on eventBus when provided.
func (m *Manager) Start(ctx context.Context, eventBus bus.EventBus) {
	if m == nil {
		return
	}
	_ = m.Reload(ctx)

	var (
		cmdCh  <-chan bot.Event
		cancel func()
	)
	subscribe := func() {
		if eventBus == nil {
			return
		}
		if ch, unsub, err := eventBus.SubscribeCommands(ctx); err == nil {
			if cancel != nil {
				cancel()
			}
			cmdCh = ch
			cancel = unsub
		}
	}
	subscribe()
	defer func() {
		if cancel != nil {
			cancel()
		}
	}()

	ticker := time.NewTicker(m.ttl)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_ = m.Reload(ctx)
			if cmdCh == nil && eventBus != nil {
				subscribe()
			}
		case evt, ok := <-cmdCh:
			if !ok {
				cmdCh = nil
				continue
			}
			if evt.Command == EventConfigReload {
				_ = m.Reload(ctx)
			}
		}
	}
}
