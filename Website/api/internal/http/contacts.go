package httpapi

import (
	"net/http"
	coreguard "pibot/shared/core/guard"
	"pibot/shared/core/messaging"
	"pibot/shared/core/tenant"
	"strconv"
	"strings"
	"time"
)

func (h *apiHandler) handleContactActions(w http.ResponseWriter, r *http.Request, actor tenant.Actor, botID, action string, params map[string]any) {
	b, p, ok := h.authorizeMessages(w, r, actor, botID)
	if !ok {
		return
	}
	store, hasStore := h.repo.(tenant.ContactStore)
	if !hasStore {
		writeError(w, http.StatusServiceUnavailable, "contacts_unavailable", "Direktori kontak belum tersedia.")
		return
	}
	ctx := r.Context()
	if action == "users" {
		page := max(1, intParam(params, "page", 1))
		size := min(100, max(1, intParam(params, "pageSize", 10)))
		items, total, err := store.ListContacts(ctx, b.TenantID, b.ID, strParam(params, "query"), size, (page-1)*size)
		if err != nil {
			handleControlError(w, err)
			return
		}
		subjects := make([]string, 0, len(items))
		for _, c := range items {
			subjects = append(subjects, c.JID)
		}
		usages, _ := h.quota.ScopedUsageBatch(ctx, b.TenantID, b.ID, b.Pool, subjects)
		result := make([]map[string]any, 0, len(items))
		for _, c := range items {
			usage := usages[strings.ToLower(strings.TrimSpace(c.JID))]
			result = append(result, h.serializeContactWithUsage(b, c, usage))
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": result, "page": page, "total": total, "totalPages": max(1, (total+size-1)/size)})
		return
	}
	if action == "listban" {
		result := []map[string]any{}
		prefix := "bot:" + strings.ToLower(botID) + "|"
		for _, entry := range h.bans.ListActive() {
			if !strings.HasPrefix(entry.Subject, prefix) {
				continue
			}
			subject := strings.TrimPrefix(entry.Subject, prefix)
			result = append(result, map[string]any{"jid": subject, "display": subject, "reason": entry.Reason, "bannedAtText": entry.BannedAt.Format("02 Jan 2006 15:04")})
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": result})
		return
	}
	raw := strParam(params, "target")
	if action == "resetlimit" && raw == "all" {
		count, err := h.quota.ResetScopedUserUsage(ctx, b.TenantID, b.ID, raw)
		if err != nil {
			handleControlError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "count": count})
		return
	}
	jid, err := messaging.NormalizeTarget(raw)
	if err != nil || strings.HasSuffix(jid, "@g.us") {
		writeMessagingError(w, messaging.ErrInvalid)
		return
	}
	contact := tenant.BotContact{JID: jid, Display: jid, Tier: "free"}
	switch action {
	case "user_info":
		items, _, err := store.ListContacts(ctx, b.TenantID, b.ID, jid, 20, 0)
		if err != nil {
			handleControlError(w, err)
			return
		}
		for _, c := range items {
			if c.JID == jid {
				contact = c
				break
			}
		}
		result := h.serializeContact(r, b, contact)
		result["ok"] = true
		writeJSON(w, http.StatusOK, result)
		return
	case "adduser", "setlevel":
		contact.Tier = strParam(params, "tier")
		if action == "setlevel" {
			contact.Tier = strParam(params, "level")
		}
		if contact.Tier != "free" && contact.Tier != "pro" && contact.Tier != "max" {
			writeMessagingError(w, messaging.ErrInvalid)
			return
		}
		contact.Note = strParam(params, "note")
		if len(contact.Note) > 2000 {
			writeMessagingError(w, messaging.ErrInvalid)
			return
		}
		if action == "adduser" {
			duration := strParam(params, "duration")
			days, parseErr := strconv.Atoi(strings.TrimSuffix(duration, "d"))
			if parseErr != nil || days < 1 || days > 3650 {
				writeMessagingError(w, messaging.ErrInvalid)
				return
			}
			t := time.Now().AddDate(0, 0, days)
			contact.ExpiresAt = &t
		}
		err = store.SaveContact(ctx, b.TenantID, b.ID, contact, action == "setlevel")
	case "deluser":
		err = store.HideContact(ctx, b.TenantID, b.ID, jid)
	case "setlimit":
		limit := intParam(params, "limit", -1)
		if limit < 0 {
			writeMessagingError(w, messaging.ErrInvalid)
			return
		}
		err = h.quota.SetUserQuota(ctx, b.TenantID, b.ID, jid, &limit)
		if err == nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "limit": limit})
			return
		}
	case "resetlimit":
		_, err = h.quota.ResetScopedUserUsage(ctx, b.TenantID, b.ID, jid)
	case "ban":
		if tenant.IsAuthorizedWA(p, jid) {
			writeError(w, http.StatusForbidden, "protected_member", "Pengelola bot dilindungi.")
			return
		}
		h.bans.BanForBot(b.ID, jid, strParam(params, "reason"), 0)
	case "unban":
		h.bans.UnbanForBot(b.ID, jid)
	default:
		writeError(w, http.StatusBadRequest, "invalid_action", "Aksi tidak valid.")
		return
	}
	if err != nil {
		handleControlError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "display": contact.Display, "tier": contact.Tier})
}

func (h *apiHandler) serializeContact(r *http.Request, b tenant.Bot, c tenant.BotContact) map[string]any {
	usage, _ := h.quota.ScopedUsage(r.Context(), b.TenantID, b.ID, c.JID, b.Pool)
	return h.serializeContactWithUsage(b, c, usage)
}

func (h *apiHandler) serializeContactWithUsage(b tenant.Bot, c tenant.BotContact, usage coreguard.ScopedQuota) map[string]any {
	banned, _, _ := h.bans.IsBannedForBot(b.ID, c.JID)
	remaining := "Tanpa batas"
	active := !banned
	if c.ExpiresAt != nil {
		days := int(time.Until(*c.ExpiresAt).Hours() / 24)
		if days < 0 {
			days = 0
		}
		remaining = strconv.Itoa(days) + " hari"
		active = active && c.ExpiresAt.After(time.Now())
	}
	return map[string]any{"jid": c.JID, "display": c.Display, "tier": c.Tier, "note": c.Note, "remaining": remaining, "active": active, "blacklisted": banned, "used": usage.User.Used, "limit": usage.User.Limit, "messagesCount": c.Messages, "commandsCount": c.Commands, "lastSeen": c.LastSeen}
}
func (h *apiHandler) handleContacts(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	params := map[string]any{"query": r.URL.Query().Get("q")}
	if p, err := strconv.Atoi(r.URL.Query().Get("page")); err == nil {
		params["page"] = float64(p)
	}
	h.handleContactActions(w, r, actor, r.PathValue("id"), "users", params)
}
