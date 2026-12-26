package httpapi

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"pibot/shared/core/control"
	"pibot/shared/core/messaging"
	"pibot/shared/core/tenant"
)

const (
	sessionCookieName = "pibot_session"
	csrfCookieName    = "pibot_csrf"
	sessionTTL        = 7 * 24 * time.Hour
)

func (h *apiHandler) handleCSRF(w http.ResponseWriter, r *http.Request) {
	tok := randomHex(16)
	http.SetCookie(w, &http.Cookie{
		Name:     csrfCookieName,
		Value:    tok,
		Path:     "/",
		SameSite: http.SameSiteLaxMode,
		MaxAge:   3600 * 24,
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "csrfToken": tok})
}

func (h *apiHandler) handleRegister(w http.ResponseWriter, r *http.Request) {
	if h.repo == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "error": "Database belum aktif. Pastikan PostgreSQL & Redis jalan serta Website/api/.env sudah diisi."})
		return
	}
	var body struct {
		Name     string `json:"name"`
		Email    string `json:"email"`
		Password string `json:"password"`
		PlanCode string `json:"planCode"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "body JSON tidak valid")
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	body.Email = strings.TrimSpace(strings.ToLower(body.Email))
	if body.Email == "" || len(body.Password) < 6 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "Email dan kata sandi (min 6 karakter) wajib diisi."})
		return
	}
	if body.Name == "" {
		if local, _, ok := strings.Cut(body.Email, "@"); ok && strings.TrimSpace(local) != "" {
			body.Name = strings.TrimSpace(local)
		} else {
			body.Name = "Pengguna Pibot"
		}
	}

	if _, err := h.repo.GetTenantByIdentifier(r.Context(), body.Email); err == nil {
		writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "error": "Email sudah terdaftar."})
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(body.Password), bcrypt.DefaultCost)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "hash_error", "gagal memproses kata sandi")
		return
	}

	plan := tenant.PlanFree

	t, err := h.repo.EnsureTenant(r.Context(), tenant.Tenant{
		ID:           "ten_" + randomHex(8),
		Name:         body.Name,
		Email:        body.Email,
		PasswordHash: string(hash),
		Role:         "user",
		Plan:         plan,
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "Gagal membuat akun."})
		return
	}

	if err := h.issueSessionCookie(w, r, t.ID); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "Gagal membuat sesi."})
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "user": serializeUser(t)})
}

func (h *apiHandler) handleLogin(w http.ResponseWriter, r *http.Request) {
	if h.repo == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "error": "Database belum aktif. Pastikan PostgreSQL & Redis jalan serta Website/api/.env sudah diisi."})
		return
	}
	var body struct {
		Identifier string `json:"identifier"`
		Password   string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "body JSON tidak valid")
		return
	}

	t, err := h.repo.GetTenantByIdentifier(r.Context(), strings.TrimSpace(body.Identifier))
	if err != nil || t.PasswordHash == "" || bcrypt.CompareHashAndPassword([]byte(t.PasswordHash), []byte(body.Password)) != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "Nama pengguna/email atau kata sandi tidak sesuai."})
		return
	}

	if banned, _, _ := h.bans.IsBanned(t.ID); banned {
		message := h.settings.Snapshot().Templates.BannedMessage
		if message == "" {
			message = "Akun dibatasi oleh Owner."
		}
		writeError(w, http.StatusForbidden, "account_banned", message)
		return
	}
	if err := h.issueSessionCookie(w, r, t.ID); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": "Gagal membuat sesi."})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "user": serializeUser(t)})
}

func (h *apiHandler) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookieName); err == nil && c.Value != "" && h.repo != nil {
		th := hashToken(c.Value)
		_ = h.repo.DeleteWebSession(r.Context(), th)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (h *apiHandler) handleMe(w http.ResponseWriter, r *http.Request) {
	actor, t, ok := h.requireAuthTenant(w, r)
	if !ok {
		return
	}
	if t.ID == "" {
		var err error
		t, err = h.repo.GetTenant(r.Context(), actor.TenantID)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "unauthorized", "sesi tidak valid")
			return
		}
	}
	services := h.getServiceHealth(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"user":     serializeUser(t),
		"plans":    h.plansCatalog(r.Context()),
		"services": services,
		"bridge":   map[string]any{"connected": services.WhatsApp},
	})
}

func (h *apiHandler) handleUpdateProfile(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	var body struct {
		Name             string   `json:"name"`
		PersonalWAPhone  string   `json:"personalWaPhone"`
		PersonalWAPhones []string `json:"personalWaPhones"`
		Action           string   `json:"action"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "body JSON tidak valid")
		return
	}

	normalizePhone := func(raw string) (string, bool) {
		jid := tenant.NormalizeWAJID(raw)
		if jid == "" {
			return "", false
		}
		p, _, _ := strings.Cut(jid, "@")
		return p, p != ""
	}

	var normPhoneField string
	action := strings.ToLower(strings.TrimSpace(body.Action))

	if len(body.PersonalWAPhones) > 0 {
		var merged []string
		seen := map[string]struct{}{}
		for _, item := range body.PersonalWAPhones {
			if strings.TrimSpace(item) == "" {
				continue
			}
			p, valid := normalizePhone(item)
			if !valid {
				writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "Format nomor WhatsApp tidak valid."})
				return
			}
			if _, exists := seen[p]; !exists {
				seen[p] = struct{}{}
				merged = append(merged, p)
			}
		}
		normPhoneField = strings.Join(merged, ",")
	} else if action == "add" || action == "remove" {
		if strings.TrimSpace(body.PersonalWAPhone) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "Masukkan nomor WhatsApp terlebih dahulu."})
			return
		}
		targetPhone, valid := normalizePhone(body.PersonalWAPhone)
		if !valid {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "Format nomor WhatsApp tidak valid."})
			return
		}
		cur, err := h.repo.GetTenant(r.Context(), actor.TenantID)
		if err != nil {
			handleControlError(w, err)
			return
		}
		existing := parsePersonalWAPhones(cur.PersonalWAPhone)
		if action == "add" {
			found := false
			for _, p := range existing {
				if p == targetPhone {
					found = true
					break
				}
			}
			if !found {
				existing = append(existing, targetPhone)
			}
			normPhoneField = strings.Join(existing, ",")
		} else {
			var remaining []string
			for _, p := range existing {
				if p != targetPhone {
					remaining = append(remaining, p)
				}
			}
			if len(remaining) == 0 {
				writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "Minimal satu nomor WA pengelola harus tersimpan."})
				return
			}
			normPhoneField = strings.Join(remaining, ",")
		}
	} else if strings.TrimSpace(body.PersonalWAPhone) != "" {
		p, valid := normalizePhone(body.PersonalWAPhone)
		if !valid {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "Format nomor WhatsApp tidak valid."})
			return
		}
		normPhoneField = p
	}

	t, err := h.repo.UpdateTenantProfile(r.Context(), actor.TenantID, strings.TrimSpace(body.Name), normPhoneField)
	if err != nil {
		handleControlError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":   true,
		"user": serializeUser(t),
	})
}

func (h *apiHandler) handleTelegramLinkToken(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	token := randomHex(16)
	if err := h.repo.CreateTelegramLinkToken(r.Context(), token, actor.TenantID, time.Now().UTC().Add(10*time.Minute)); err != nil {
		writeError(w, http.StatusInternalServerError, "link_error", "gagal membuat token tautan Telegram")
		return
	}
	botUser := strings.TrimPrefix(h.tgBotUsername, "@")
	if botUser == "" {
		botUser = "ID_Pibot"
	}
	deepLink := fmt.Sprintf("https://t.me/%s?start=%s", botUser, token)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":               true,
		"deepLink":         deepLink,
		"token":            token,
		"expiresInSeconds": 600,
	})
}

func (h *apiHandler) handleTelegramUnlink(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	if err := h.repo.UnlinkTelegram(r.Context(), actor.TenantID); err != nil {
		writeError(w, http.StatusInternalServerError, "unlink_error", "gagal memutuskan tautan Telegram")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (h *apiHandler) handleLegacyBotAction(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAuth(w, r)
	if !ok {
		return
	}
	var body struct {
		Action    string         `json:"action"`
		SessionID string         `json:"sessionId"`
		Params    map[string]any `json:"params"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "body JSON tidak valid")
		return
	}

	switch body.Action {
	case "schedule", "schedules", "delschedule", "broadcast", "broadcast_preview", "broadcast_history":
		h.handleScheduledAction(w, r, actor, body.SessionID, body.Action, body.Params)
	case "send", "sendgroup", "sendmedia", "queue", "antiban", "antiban_toggle", "safemode", "typing_toggle", "setdelay", "ratelimit", "pausequeue", "resumequeue", "clearqueue":
		h.handleMessagingAction(w, r, actor, body.SessionID, body.Action, body.Params)
	case "start_session":
		if err := h.ctrl.StartBot(r.Context(), actor, body.SessionID); err != nil {
			handleControlError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Sesi bot dijalankan."})
	case "stop_session":
		if err := h.ctrl.PauseBot(r.Context(), actor, body.SessionID); err != nil {
			handleControlError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Sesi bot dijeda."})
	case "restart_session":
		if err := h.ctrl.RestartBot(r.Context(), actor, body.SessionID); err != nil {
			handleControlError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Sesi bot dimulai ulang."})
	case "logout", "remove_number":
		permanent, _ := body.Params["permanent"].(bool)
		if permanent {
			if err := h.ctrl.LogoutBotPermanent(r.Context(), actor, body.SessionID); err != nil {
				handleControlError(w, err)
				return
			}
			h.invalidateBotsCache(actor.TenantID)
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Sesi login WhatsApp berhasil dihapus permanen. Profil bot tetap tersimpan."})
			return
		}
		if err := h.ctrl.LogoutBot(r.Context(), actor, body.SessionID); err != nil {
			handleControlError(w, err)
			return
		}
		h.invalidateBotsCache(actor.TenantID)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Sesi login WhatsApp berhasil dihapus. Profil bot tetap tersimpan."})
	case "status":
		b, pol, err := h.ctrl.GetBotWithPolicy(r.Context(), actor, body.SessionID)
		if err != nil {
			handleControlError(w, err)
			return
		}
		planCode := b.Pool
		if planCode == "" {
			planCode = "free"
		}
		maxGroups := h.ctrl.MaxGroupsForPlan(planCode)
		linked := strings.TrimSpace(b.WAJID) != ""
		status := string(b.Status)
		phone := ""
		if linked {
			phone = extractBotPhone(b.PhoneNumber, b.WAJID)
		} else if status == "connected" || status == "online" {
			status = "disconnected"
		}
		uptimeSec := 0
		if linked && status == "connected" && !b.UpdatedAt.IsZero() {
			if sec := int(time.Since(b.UpdatedAt).Seconds()); sec > 0 {
				uptimeSec = sec
			}
		}
		scope := pol.EffectiveScope()
		activeGroupsCount := 0
		var activeUsersCount int64
		if linked {
			if _, gList, _, _, gErr := h.ctrl.ListGroups(r.Context(), actor, body.SessionID); gErr == nil {
				for _, g := range gList {
					if g.Active {
						activeGroupsCount++
					}
				}
			}
			if m, mErr := h.ctrl.GetBotMetrics(r.Context(), actor, body.SessionID); mErr == nil {
				activeUsersCount = m.ActiveUsers
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":               true,
			"status":           status,
			"phone":            phone,
			"waJid":            b.WAJID,
			"avatarUrl":        botAvatarURL(b.ID, b.WAJID),
			"label":            b.Label,
			"planCode":         planCode,
			"maxGroups":        maxGroups,
			"activeGroups":     activeGroupsCount,
			"activeUsers":      activeUsersCount,
			"uptimeSec":        uptimeSec,
			"prefix":           pol.EffectivePrefix(),
			"scope":            scope,
			"publicFeatures":   pol.PublicFeatures,
			"disabledFeatures": pol.DisabledFeatures,
			"maintenance":      b.Status == "suspended",
			"policy":           pol,
			"capabilities":     dashboardCapabilities(),
		})
	case "activity_chart":
		days := intParam(body.Params, "days", 0)
		chart, err := h.ctrl.GetBotActivityChart(r.Context(), actor, body.SessionID, days)
		if err != nil {
			handleControlError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "chart": chart})
	case "activity_report":
		days := intParam(body.Params, "days", 7)
		report, err := h.ctrl.GetBotActivityReport(r.Context(), actor, body.SessionID, days)
		if err != nil {
			handleControlError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "report": report})
	case "stats":
		b, _, err := h.ctrl.GetBotWithPolicy(r.Context(), actor, body.SessionID)
		if err != nil {
			handleControlError(w, err)
			return
		}
		planCode := b.Pool
		if planCode == "" {
			planCode = "free"
		}
		linked := strings.TrimSpace(b.WAJID) != ""
		connStatus := string(b.Status)
		if !linked && (connStatus == "connected" || connStatus == "online") {
			connStatus = "disconnected"
		}
		uptimeSec := 0
		activeGroupsCount := 0
		var activeUsersCount, inboundCount, outboundCount int64
		if linked {
			if connStatus == "connected" && !b.UpdatedAt.IsZero() {
				if sec := int(time.Since(b.UpdatedAt).Seconds()); sec > 0 {
					uptimeSec = sec
				}
			}
			if _, gList, _, _, gErr := h.ctrl.ListGroups(r.Context(), actor, body.SessionID); gErr == nil {
				for _, g := range gList {
					if g.Active {
						activeGroupsCount++
					}
				}
			}
			if m, mErr := h.ctrl.GetBotMetrics(r.Context(), actor, body.SessionID); mErr == nil {
				activeUsersCount = m.ActiveUsers
				inboundCount = m.InboundCount
				outboundCount = m.OutboundCount
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":               true,
			"planCode":         planCode,
			"connectionStatus": connStatus,
			"uptimeSec":        uptimeSec,
			"access": map[string]any{
				"activeUsers":  activeUsersCount,
				"activeGroups": activeGroupsCount,
			},
			"metrics": map[string]any{
				"totalInbound":  inboundCount,
				"totalOutbound": outboundCount,
			},
			"autoReport": "off",
		})
	case "topcommands":
		b, _, err := h.ctrl.GetBotWithPolicy(r.Context(), actor, body.SessionID)
		if err != nil {
			handleControlError(w, err)
			return
		}
		if strings.TrimSpace(b.WAJID) == "" {
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": []any{}})
			return
		}
		m, err := h.ctrl.GetBotMetrics(r.Context(), actor, body.SessionID)
		if err != nil {
			handleControlError(w, err)
			return
		}
		limit := intParam(body.Params, "limit", 10)
		if limit <= 0 || limit > 50 {
			limit = 10
		}
		type cmdEntry struct {
			Command string `json:"command"`
			Count   int64  `json:"count"`
		}
		items := make([]cmdEntry, 0, len(m.CommandCounts))
		for k, v := range m.CommandCounts {
			items = append(items, cmdEntry{Command: k, Count: v})
		}
		sort.Slice(items, func(i, j int) bool {
			if items[i].Count == items[j].Count {
				return items[i].Command < items[j].Command
			}
			return items[i].Count > items[j].Count
		})
		if len(items) > limit {
			items = items[:limit]
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": items})
	case "users", "user_info", "adduser", "deluser", "setlevel", "setlimit", "resetlimit", "ban", "unban", "listban":
		h.handleContactActions(w, r, actor, body.SessionID, body.Action, body.Params)
	case "topusers":
		b, _, err := h.ctrl.GetBotWithPolicy(r.Context(), actor, body.SessionID)
		if err != nil {
			handleControlError(w, err)
			return
		}
		if strings.TrimSpace(b.WAJID) == "" {
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": []any{}})
			return
		}
		limit := intParam(body.Params, "limit", 10)
		users, err := h.ctrl.ListTopBotUsers(r.Context(), actor, body.SessionID, limit)
		if err != nil {
			handleControlError(w, err)
			return
		}
		if users == nil {
			users = []tenant.BotUserStat{}
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": users})
	case "list_backups":
		if _, _, err := h.ctrl.GetBotWithPolicy(r.Context(), actor, body.SessionID); err != nil {
			handleControlError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": []any{}})
	case "allow_wa":
		phone, _ := body.Params["phone"].(string)
		asOwner, _ := body.Params["asOwner"].(bool)
		pol, err := h.ctrl.AddAllowedWA(r.Context(), actor, body.SessionID, phone, asOwner)
		if err != nil {
			handleControlError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "policy": pol})
	case "groups":
		b, allGroups, maxGroups, enforced, err := h.ctrl.ListGroups(r.Context(), actor, body.SessionID)
		if err != nil {
			handleControlError(w, err)
			return
		}
		if strings.TrimSpace(b.WAJID) == "" {
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":                true,
				"items":             []any{},
				"total":             0,
				"active":            0,
				"activeGroupsCount": 0,
				"maxGroups":         maxGroups,
				"enforced":          enforced,
				"page":              1,
				"totalPages":        1,
			})
			return
		}
		if syncReq, _ := body.Params["sync"].(bool); syncReq {
			_ = h.ctrl.RequestSyncGroups(r.Context(), actor, body.SessionID)
			if _, refreshed, mg, enf, rErr := h.ctrl.ListGroups(r.Context(), actor, body.SessionID); rErr == nil {
				allGroups, maxGroups, enforced = refreshed, mg, enf
			}
		}
		query := strings.ToLower(strings.TrimSpace(strParam(body.Params, "query")))
		activeCount := 0
		filtered := make([]map[string]any, 0, len(allGroups))
		for _, g := range allGroups {
			if g.Active {
				activeCount++
			}
			if query != "" && !strings.Contains(strings.ToLower(g.Subject+" "+g.GroupJID), query) {
				continue
			}
			filtered = append(filtered, serializeBotGroup(g))
		}
		page := intParam(body.Params, "page", 1)
		pageSize := intParam(body.Params, "pageSize", 20)
		if page < 1 {
			page = 1
		}
		if pageSize < 1 {
			pageSize = 20
		}
		total := len(filtered)
		totalPages := max(1, (total+pageSize-1)/pageSize)
		if page > totalPages {
			page = totalPages
		}
		start := (page - 1) * pageSize
		end := min(total, start+pageSize)
		paged := filtered[start:end]
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":                true,
			"items":             paged,
			"page":              page,
			"totalPages":        totalPages,
			"total":             total,
			"activeGroupsCount": activeCount,
			"maxGroups":         maxGroups,
			"quotaEnforced":     enforced,
		})
	case "addgroup":
		groupJID := strParam(body.Params, "groupJid")
		subject := strParam(body.Params, "subject")
		days := parseDurationDays(strParam(body.Params, "duration"), 0)
		g, err := h.ctrl.ActivateGroup(r.Context(), actor, body.SessionID, groupJID, subject, days)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "subject": g.Subject, "group": serializeBotGroup(g)})
	case "delgroup":
		groupJID := strParam(body.Params, "groupJid")
		if err := h.ctrl.DeactivateGroup(r.Context(), actor, body.SessionID, groupJID); err != nil {
			handleControlError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	case "groupinfo":
		groupJID := strParam(body.Params, "groupJid")
		g, err := h.ctrl.GetGroup(r.Context(), actor, body.SessionID, groupJID)
		if err != nil {
			handleControlError(w, err)
			return
		}
		item := serializeBotGroup(g)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":               true,
			"jid":              g.GroupJID,
			"subject":          g.Subject,
			"participantCount": g.ParticipantCount,
			"active":           g.Active,
			"remaining":        item["remaining"],
			"admins":           []string{},
			"settings": map[string]any{
				"mode":            g.Mode,
				"requireMention":  g.RequireMention,
				"welcome":         g.Welcome,
				"goodbye":         g.Goodbye,
				"antiLink":        g.AntiLink,
				"antiSpam":        g.AntiSpam,
				"antiToxic":       g.AntiToxic,
				"antiVirtex":      g.AntiVirtex,
				"antiStickerSpam": g.AntiStickerSpam,
				"autoKick":        g.AutoKick,
				"welcomeText":     g.WelcomeText,
				"goodbyeText":     g.GoodbyeText,
				"modConfig":       g.ModConfig,
			},
		})
	case "groupon":
		g, err := h.ctrl.SetGroupActive(r.Context(), actor, body.SessionID, strParam(body.Params, "groupJid"), true)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "group": serializeBotGroup(g)})
	case "groupoff":
		g, err := h.ctrl.SetGroupActive(r.Context(), actor, body.SessionID, strParam(body.Params, "groupJid"), false)
		if err != nil {
			handleControlError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "group": serializeBotGroup(g)})
	case "leavegroup":
		if err := h.ctrl.LeaveGroup(r.Context(), actor, body.SessionID, strParam(body.Params, "groupJid")); err != nil {
			handleControlError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	case "groupmessages":
		groupJID := strParam(body.Params, "groupJid")
		welcomeText := strParam(body.Params, "welcomeText")
		goodbyeText := strParam(body.Params, "goodbyeText")
		g, err := h.ctrl.SaveGroupMessages(r.Context(), actor, body.SessionID, groupJID, welcomeText, goodbyeText)
		if err != nil {
			handleControlError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":          true,
			"welcomeText": g.WelcomeText,
			"goodbyeText": g.GoodbyeText,
			"group":       serializeBotGroup(g),
		})
	case "grouprules":
		groupJID := strParam(body.Params, "groupJid")
		if _, hasSet := body.Params["rulesText"]; hasSet || body.Params["maxWarnings"] != nil {
			maxW := 0
			if f, ok := body.Params["maxWarnings"].(float64); ok {
				maxW = int(f)
			}
			rules, maxOut, err := h.ctrl.SetGroupRules(r.Context(), actor, body.SessionID, groupJID, strParam(body.Params, "rulesText"), maxW)
			if err != nil {
				handleControlError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "rulesText": rules, "maxWarnings": maxOut})
			return
		}
		rules, maxOut, err := h.ctrl.GetGroupRules(r.Context(), actor, body.SessionID, groupJID)
		if err != nil {
			handleControlError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "rulesText": rules, "maxWarnings": maxOut})
	case "groupwarns":
		items, err := h.ctrl.ListGroupWarnings(r.Context(), actor, body.SessionID, strParam(body.Params, "groupJid"), strParam(body.Params, "userJid"))
		if err != nil {
			handleControlError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "warnings": items})
	case "groupwarns_clear":
		if err := h.ctrl.ClearGroupWarnings(r.Context(), actor, body.SessionID, strParam(body.Params, "groupJid"), strParam(body.Params, "userJid")); err != nil {
			handleControlError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	case "groupmodconfig":
		groupJID := strParam(body.Params, "groupJid")
		var cfg tenant.GroupModConfig
		if rawCfg, ok := body.Params["modConfig"]; ok && rawCfg != nil {
			b, mErr := json.Marshal(rawCfg)
			if mErr != nil || json.Unmarshal(b, &cfg) != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "Konfigurasi moderasi tidak valid."})
				return
			}
		}
		g, err := h.ctrl.SaveGroupModConfig(r.Context(), actor, body.SessionID, groupJID, cfg)
		if err != nil {
			handleControlError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "modConfig": g.ModConfig, "group": serializeBotGroup(g)})
	case "groupnotes_list":
		items, err := h.ctrl.ListGroupAutoReplies(r.Context(), actor, body.SessionID, strParam(body.Params, "groupJid"))
		if err != nil {
			handleControlError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": items})
	case "groupnotes_save":
		var input tenant.GroupNoteInput
		raw, _ := json.Marshal(body.Params)
		if json.Unmarshal(raw, &input) != nil {
			writeMessagingError(w, messaging.ErrInvalid)
			return
		}
		item, err := h.ctrl.SaveGroupNote(r.Context(), actor, body.SessionID, strParam(body.Params, "groupJid"), input)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "item": item})
	case "groupnotes_delete":
		if err := h.ctrl.DeleteGroupAutoReply(r.Context(), actor, body.SessionID, strParam(body.Params, "groupJid"), strParam(body.Params, "keyword")); err != nil {
			handleControlError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	case "groupclone":
		g, err := h.ctrl.CloneGroupSettings(r.Context(), actor, body.SessionID, strParam(body.Params, "sourceJid"), strParam(body.Params, "targetJid"))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "group": serializeBotGroup(g)})
	case "groupmodlogs":
		items, err := h.ctrl.ListGroupModLogs(r.Context(), actor, body.SessionID, strParam(body.Params, "groupJid"))
		if err != nil {
			handleControlError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "logs": items})
	case "grouplockdown":
		g, err := h.ctrl.LockdownGroup(r.Context(), actor, body.SessionID, strParam(body.Params, "groupJid"))
		if err != nil {
			handleControlError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "group": serializeBotGroup(g)})
	case "groupannounce":
		closed, _ := body.Params["closed"].(bool)
		action := "open"
		if closed {
			action = "close"
		}
		h.createGroupAction(w, r, actor, body.SessionID, strParam(body.Params, "groupJid"), messaging.GroupActionInput{Action: action})
	case "groupmode":
		mode := strParam(body.Params, "mode")
		g, err := h.ctrl.SetGroupMode(r.Context(), actor, body.SessionID, strParam(body.Params, "groupJid"), mode)
		if err != nil {
			handleControlError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "mode": g.Mode, "label": g.Mode, "group": serializeBotGroup(g)})
	case "groupguard":
		setting := strParam(body.Params, "setting")
		enabled, valid := body.Params["enabled"].(bool)
		changes := map[string]bool{setting: enabled}
		if extra, present := body.Params["additional"]; present {
			values, ok := extra.(map[string]any)
			valid = valid && ok && len(values) <= 7
			for key, value := range values {
				flag, ok := value.(bool)
				valid = valid && ok && key != setting
				changes[key] = flag
			}
		}
		if !valid {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "Pengaturan moderasi tidak valid."})
			return
		}
		g, err := h.ctrl.SetGroupGuards(r.Context(), actor, body.SessionID, strParam(body.Params, "groupJid"), changes)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "batch": true, "group": serializeBotGroup(g)})
	case "commands":
		items, rules, err := h.ctrl.GetCommandRules(r.Context(), actor, body.SessionID)
		if err != nil {
			handleControlError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": items, "revision": rules.Revision, "appliedRevision": rules.AppliedRevision, "overrides": rules.Overrides})
	case "command_toggle", "command_role":
		var enabled *bool
		role := ""
		if body.Action == "command_toggle" {
			value, ok := body.Params["enabled"].(bool)
			if !ok {
				writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "Status perintah tidak valid."})
				return
			}
			enabled = &value
		} else {
			role = strParam(body.Params, "minRole")
			if role == "" {
				writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "Hak akses tidak valid."})
				return
			}
		}
		rules, err := h.ctrl.SetCommandRule(r.Context(), actor, body.SessionID, strParam(body.Params, "name"), enabled, role)
		if err != nil {
			handleControlError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "revision": rules.Revision, "appliedRevision": rules.AppliedRevision})
	case "feat_group", "feat_user":
		enabled, ok := body.Params["enabled"].(bool)
		if !ok {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "Status fitur tidak valid."})
			return
		}
		scope, target := "group", strParam(body.Params, "groupJid")
		if body.Action == "feat_user" {
			scope, target = "user", strParam(body.Params, "user")
		}
		rules, err := h.ctrl.SetFeatureOverride(r.Context(), actor, body.SessionID, tenant.FeatureOverride{Scope: scope, Target: target, Feature: strParam(body.Params, "feature"), Enabled: enabled})
		if err != nil {
			handleControlError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "revision": rules.Revision, "appliedRevision": rules.AppliedRevision, "overrides": rules.Overrides})
	case "features":
		b, pol, err := h.ctrl.GetBotWithPolicy(r.Context(), actor, body.SessionID)
		if err != nil {
			handleControlError(w, err)
			return
		}
		catalog := control.CatalogFeatures()
		items := make([]map[string]any, 0, len(catalog))
		for _, item := range catalog {
			items = append(items, map[string]any{
				"key":         item.Key,
				"label":       item.Label,
				"command":     pol.EffectivePrefix() + strings.TrimPrefix(item.Command, "."),
				"category":    item.Category,
				"description": item.Description,
				"enabled":     pol.IsFeatureEnabled(item.Key),
			})
		}
		response := map[string]any{
			"ok":             true,
			"prefix":         pol.EffectivePrefix(),
			"scope":          pol.EffectiveScope(),
			"publicFeatures": pol.PublicFeatures,
			"maintenance":    b.Status == "suspended",
			"features":       items,
		}
		if store, ok := h.repo.(tenant.RuntimeRulesStore); ok {
			if rules, err := store.GetRuntimeRules(r.Context(), b.TenantID, b.ID); err == nil {
				response["runtimePolicy"] = map[string]any{"revision": rules.Revision, "appliedRevision": rules.AppliedRevision, "overrides": rules.Overrides}
			}
		}
		writeJSON(w, http.StatusOK, response)
	case "feat_global", "toggle_feature":
		featureKey := strParam(body.Params, "feature")
		enabled, hasEnabled := body.Params["enabled"].(bool)
		if !hasEnabled {
			enabled = true
		}
		changes := map[string]bool{featureKey: enabled}
		if extra, present := body.Params["additional"]; present {
			values, ok := extra.(map[string]any)
			if !ok || len(values) >= len(control.CatalogFeatures()) || !hasEnabled {
				writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "Pilihan fitur tidak valid."})
				return
			}
			for name, value := range values {
				flag, ok := value.(bool)
				if !ok || name == featureKey {
					writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "Pilihan fitur tidak valid."})
					return
				}
				changes[name] = flag
			}
		}
		pol, err := h.ctrl.SetFeaturesEnabled(r.Context(), actor, body.SessionID, changes)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "batch": true, "policy": pol, "disabledFeatures": pol.DisabledFeatures})
	case "setprefix":
		pol, err := h.ctrl.SetCommandPrefix(r.Context(), actor, body.SessionID, strParam(body.Params, "prefix"))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "prefix": pol.EffectivePrefix(), "policy": pol})
	case "scope":
		pol, err := h.ctrl.SetBotScope(r.Context(), actor, body.SessionID, strParam(body.Params, "scope"))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "scope": pol.EffectiveScope(), "policy": pol})
	case "public":
		enabled, _ := body.Params["enabled"].(bool)
		_, curPol, err := h.ctrl.GetBotWithPolicy(r.Context(), actor, body.SessionID)
		if err != nil {
			handleControlError(w, err)
			return
		}
		pol, err := h.ctrl.UpdatePolicyFlags(r.Context(), actor, body.SessionID, enabled, curPol.GroupEnabled)
		if err != nil {
			handleControlError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "publicFeatures": pol.PublicFeatures, "policy": pol})
	case "maintenance":
		enabled, _ := body.Params["enabled"].(bool)
		b, err := h.ctrl.SetMaintenance(r.Context(), actor, body.SessionID, enabled)
		if err != nil {
			handleControlError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": b.Status, "maintenance": b.Status == "suspended"})
	case "unallow_wa":
		phone, _ := body.Params["phone"].(string)
		pol, err := h.ctrl.RemoveAllowedWA(r.Context(), actor, body.SessionID, phone)
		if err != nil {
			handleControlError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "policy": pol})
	default:
		writeJSON(w, http.StatusNotImplemented, map[string]any{"ok": false, "error": "aksi belum didukung"})
	}
}

func (h *apiHandler) issueSessionCookie(w http.ResponseWriter, r *http.Request, tenantID string) error {
	raw := randomHex(24)
	if err := h.repo.CreateWebSession(r.Context(), hashToken(raw), tenantID, time.Now().UTC().Add(sessionTTL)); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    raw,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(sessionTTL.Seconds()),
	})
	return nil
}

func (h *apiHandler) tenantFromCookieTenant(r *http.Request) (tenant.Actor, tenant.Tenant, bool) {
	if h.repo == nil {
		return tenant.Actor{}, tenant.Tenant{}, false
	}
	c, err := r.Cookie(sessionCookieName)
	if err != nil || c.Value == "" {
		return tenant.Actor{}, tenant.Tenant{}, false
	}
	th := hashToken(c.Value)
	t, err := h.repo.GetTenantBySessionHash(r.Context(), th)
	if err != nil {
		return tenant.Actor{}, tenant.Tenant{}, false
	}
	if banned, _, _ := h.bans.IsBanned(t.ID); banned {
		return tenant.Actor{}, tenant.Tenant{}, false
	}
	return tenant.Actor{
		Channel:  tenant.ChannelWebsite,
		TenantID: t.ID,
	}, t, true
}

func (h *apiHandler) tenantFromCookie(r *http.Request) (tenant.Actor, bool) {
	actor, _, ok := h.tenantFromCookieTenant(r)
	return actor, ok
}

func parsePersonalWAPhones(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return []string{}
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed == "" {
			continue
		}
		jid := tenant.NormalizeWAJID(trimmed)
		if jid == "" {
			continue
		}
		p, _, _ := strings.Cut(jid, "@")
		if p == "" {
			continue
		}
		if _, exists := seen[p]; !exists {
			seen[p] = struct{}{}
			out = append(out, p)
		}
	}
	return out
}

func serializeUser(t tenant.Tenant) map[string]any {
	phones := parsePersonalWAPhones(t.PersonalWAPhone)
	primary := ""
	if len(phones) > 0 {
		primary = phones[0]
	}
	return map[string]any{
		"id":               t.ID,
		"name":             t.Name,
		"email":            t.Email,
		"role":             t.Role,
		"plan":             t.Plan,
		"telegramId":       t.TelegramID,
		"telegramUsername": t.TelegramUsername,
		"personalWaPhone":  primary,
		"personalWaPhones": phones,
	}
}

func defaultPlans() []map[string]any {
	return []map[string]any{
		{"code": "free", "name": "Free", "maxGroups": 2, "price": 0},
		{"code": "pro30", "name": "Pro (30 Hari)", "maxGroups": 20, "price": 25000},
		{"code": "max30", "name": "Max (30 Hari)", "maxGroups": 100, "price": 75000},
	}
}

func serializeBotGroup(g tenant.BotGroup) map[string]any {
	rem := "Selamanya"
	if !g.Registered {
		rem = "Belum aktif"
	} else if g.ExpiresAt != nil {
		days := int(time.Until(*g.ExpiresAt).Hours() / 24)
		if days <= 0 {
			rem = "Kedaluwarsa"
		} else {
			rem = fmt.Sprintf("%d hari", days)
		}
	}
	return map[string]any{
		"jid":              g.GroupJID,
		"subject":          g.Subject,
		"participantCount": g.ParticipantCount,
		"registered":       g.Registered,
		"active":           g.Active,
		"mode":             g.Mode,
		"requireMention":   g.RequireMention,
		"remaining":        rem,
	}
}

func strParam(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, _ := m[key].(string)
	return v
}

func intParam(m map[string]any, key string, fallback int) int {
	if m == nil {
		return fallback
	}
	switch v := m[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	default:
		return fallback
	}
}

func parseDurationDays(raw string, fallback int) int {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.TrimSuffix(s, "d")
	s = strings.TrimSuffix(s, "h")
	if s == "" {
		return fallback
	}
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return fallback
		}
		n = n*10 + int(r-'0')
	}
	if n <= 0 {
		return fallback
	}
	return n
}

func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
