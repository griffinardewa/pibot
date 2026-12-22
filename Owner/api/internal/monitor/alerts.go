package monitor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Alerts dispatches configured Owner notifications through the Telegram Bot API.
type Alerts struct {
	pool    *pgxpool.Pool
	token   string
	client  *http.Client
	changes chan []StateChange
}

type alertConfig struct {
	Enabled  bool   `json:"enabled"`
	ChatID   string `json:"telegram_chat_id"`
	Down     bool   `json:"notify_on_down"`
	Recover  bool   `json:"notify_on_recover"`
	Register bool   `json:"notify_on_register"`
	Invoice  bool   `json:"notify_on_invoice"`
}

func NewAlerts(pool *pgxpool.Pool, token string) *Alerts {
	return &Alerts{pool: pool, token: strings.TrimSpace(token), client: &http.Client{Timeout: 8 * time.Second}, changes: make(chan []StateChange, 16)}
}
func (a *Alerts) Observe(snap SystemSnapshot) {
	if a == nil || a.pool == nil || a.token == "" || len(snap.Changes) == 0 {
		return
	}
	select {
	case a.changes <- snap.Changes:
	default:
	}
}
func (a *Alerts) Start(ctx context.Context) {
	if a == nil || a.pool == nil || a.token == "" {
		return
	}
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	from := time.Now().UTC()
	for {
		select {
		case <-ctx.Done():
			return
		case changes := <-a.changes:
			cfg, ok := a.config(ctx)
			if !ok {
				continue
			}
			for _, c := range changes {
				if (cfg.Down && c.To == StatusDown) || (cfg.Recover && c.From == StatusDown && c.To == StatusOK) {
					a.send(ctx, cfg.ChatID, fmt.Sprintf("Pibot.id · %s: %s → %s", c.Service, c.From, c.To))
				}
			}
		case <-ticker.C:
			until := time.Now().UTC()
			cfg, ok := a.config(ctx)
			if !ok {
				from = until
				continue
			}
			// Send aggregate changes since the last poll, without replaying historical accounts or invoices.
			var registrations, paid int
			if err := a.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM tenants WHERE created_at>$1 AND created_at<=$2), (SELECT count(*) FROM invoices WHERE paid_at>$1 AND paid_at<=$2 AND status='paid')`, from, until).Scan(&registrations, &paid); err != nil {
				continue
			}
			if cfg.Register && registrations > 0 {
				a.send(ctx, cfg.ChatID, fmt.Sprintf("Pibot.id · %d akun baru terdaftar.", registrations))
			}
			if cfg.Invoice && paid > 0 {
				a.send(ctx, cfg.ChatID, fmt.Sprintf("Pibot.id · %d invoice dibayar.", paid))
			}
			from = until
		}
	}
}
func (a *Alerts) config(ctx context.Context) (alertConfig, bool) {
	var cfg alertConfig
	var raw []byte
	if err := a.pool.QueryRow(ctx, `SELECT value FROM system_settings WHERE key='alerts'`).Scan(&raw); err != nil {
		return cfg, false
	}
	if json.Unmarshal(raw, &cfg) != nil || !cfg.Enabled {
		return cfg, false
	}
	id, err := strconv.ParseInt(strings.TrimSpace(cfg.ChatID), 10, 64)
	return cfg, err == nil && id != 0
}
func (a *Alerts) send(ctx context.Context, chatID, text string) {
	data, _ := json.Marshal(map[string]string{"chat_id": chatID, "text": text})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.telegram.org/bot"+a.token+"/sendMessage", bytes.NewReader(data))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.client.Do(req)
	if err != nil {
		return
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
	}()
}
