package httpapi

import (
	"net/http"
	"strings"
	"sync"
	"time"

	"pibot/shared/core/control"
)

// One authenticated round trip for the account, devices and visible home panel.
// Never trust a sessionId from the URL until it matches the tenant's own list.
func (h *apiHandler) handleDashboardBootstrap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	actor, user, ok := h.requireAuthTenant(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	var userErr error
	var services serviceHealthSnapshot
	var wg sync.WaitGroup
	if user.ID == "" {
		wg.Go(func() { user, userErr = h.repo.GetTenant(ctx, actor.TenantID) })
	}
	wg.Go(func() { services = h.getServiceHealth(ctx) })
	limit, _ := parsePagination(r)
	bots, err := h.ctrl.ListBots(ctx, actor, limit, 0)
	var overview map[string]any
	if err == nil && len(bots) > 0 && r.URL.Query().Get("home") == "1" {
		selected := bots[0].ID
		preferred := r.URL.Query().Get("sessionId")
		for _, b := range bots {
			if b.ID == preferred {
				selected = b.ID
				break
			}
		}
		// If just this read fails the browser can retry via the original endpoints.
		var data control.DashboardOverview
		var readErr error
		var chart any
		var chartErr error
		var ovg sync.WaitGroup
		ovg.Go(func() { data, readErr = h.ctrl.DashboardOverview(ctx, actor, selected) })
		ovg.Go(func() { chart, chartErr = h.ctrl.GetBotActivityChart(ctx, actor, selected, 7) })
		ovg.Wait()
		if readErr == nil {
			overview = serializeOverview(data)
			if chartErr == nil {
				overview["chart"] = chart
			}
		}
	}
	wg.Wait()
	if userErr != nil {
		writeError(w, http.StatusUnauthorized, "unauthorized", "sesi tidak valid")
		return
	}
	if err != nil {
		handleControlError(w, err)
		return
	}
	h.setCachedBots(actor.TenantID, bots)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "user": serializeUser(user), "plans": h.plansCatalog(ctx),
		"bridge": map[string]any{"connected": services.WhatsApp}, "services": services,
		"sessionList": h.sessionsWithSubscriptions(ctx, actor.TenantID, bots, services), "overview": overview,
		"capabilities": dashboardCapabilities(),
	})
}

func serializeOverview(d control.DashboardOverview) map[string]any {
	b := d.Bot
	active := 0
	items := make([]map[string]any, 0, 5)
	for _, group := range d.Groups {
		if group.Active {
			active++
		}
		if len(items) < 5 {
			items = append(items, serializeBotGroup(group))
		}
	}
	status := string(b.Status)
	phone := ""
	uptime := 0
	if strings.TrimSpace(b.WAJID) != "" {
		phone = extractBotPhone(b.PhoneNumber, b.WAJID)
		if status == "connected" && !b.UpdatedAt.IsZero() {
			uptime = max(0, int(time.Since(b.UpdatedAt).Seconds()))
		}
	} else if status == "connected" || status == "online" {
		status = "disconnected"
	}
	// Plan and quota come from sessionList. Only the overview needs these fields.
	return map[string]any{
		"sessionId": b.ID,
		"status": map[string]any{
			"ok": true, "status": status, "phone": phone, "waJid": b.WAJID, "avatarUrl": botAvatarURL(b.ID, b.WAJID),
			"activeGroups": active, "activeUsers": d.Metrics.ActiveUsers, "uptimeSec": uptime,
			"prefix": d.Policy.EffectivePrefix(), "scope": d.Policy.EffectiveScope(),
			"maintenance": b.Status == "suspended", "policy": map[string]any{"owner_wa_jids": d.Policy.OwnerWAJIDs},
		},
		"stats": map[string]any{"ok": true, "metrics": map[string]any{
			"totalInbound": d.Metrics.InboundCount, "totalOutbound": d.Metrics.OutboundCount,
		}},
		"groups": map[string]any{"ok": true, "items": items},
	}
}
