package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"pibot/owner/api/internal/actions"
	"pibot/owner/api/internal/auth"
)

type fakeActions struct {
	lastBan   string
	lastPlan  string
	lastPower string
}

func (f *fakeActions) UpsertBan(_ context.Context, _ auth.Identity, subject, _ string, _ *time.Time) error {
	if strings.TrimSpace(subject) == "" {
		return actions.ErrInvalidInput
	}
	f.lastBan = subject
	return nil
}

func (f *fakeActions) RemoveBan(_ context.Context, _ auth.Identity, subject string) error {
	if subject == "missing" {
		return actions.ErrNotFound
	}
	f.lastBan = ""
	return nil
}

func (f *fakeActions) UpdateUserPlan(_ context.Context, _ auth.Identity, tenantID, plan string, _ *time.Time) error {
	if _, err := actions.ValidatePlan(plan); err != nil {
		return err
	}
	if tenantID == "missing" {
		return actions.ErrNotFound
	}
	f.lastPlan = plan
	return nil
}

func (f *fakeActions) SetBotPowerLevel(_ context.Context, _ auth.Identity, botID, powerLevel string) (string, error) {
	if _, err := actions.ValidatePowerLevel(powerLevel); err != nil {
		return "", err
	}
	if botID == "missing" {
		return "", actions.ErrNotFound
	}
	f.lastPower = powerLevel
	return "t1", nil
}

func (f *fakeActions) RevokeUserSessions(_ context.Context, _ auth.Identity, tenantID string) (int64, error) {
	if tenantID == "" {
		return 0, actions.ErrInvalidInput
	}
	return 2, nil
}

func (f *fakeActions) ReleaseBotLease(_ context.Context, _ auth.Identity, botID string) error {
	if botID == "missing" {
		return actions.ErrNotFound
	}
	return nil
}

func (f *fakeActions) ResetQuota(_ context.Context, _ auth.Identity, _, subject string) error {
	if subject == "" {
		return actions.ErrInvalidInput
	}
	return nil
}

func (f *fakeActions) ResetGroupWarnings(_ context.Context, _ auth.Identity, botID, groupJID, _ string) (int64, error) {
	if botID == "" || groupJID == "" {
		return 0, actions.ErrInvalidInput
	}
	return 3, nil
}

func (f *fakeActions) UpdateUserProfile(context.Context, auth.Identity, string, actions.UserProfileInput) error {
	return nil
}

func (f *fakeActions) SetUserPassword(context.Context, auth.Identity, string, string) error {
	return nil
}

func (f *fakeActions) DeleteUser(context.Context, auth.Identity, string) error {
	return nil
}

func (f *fakeActions) RevokeAllSessions(context.Context, auth.Identity) (int64, error) {
	return 1, nil
}

func (f *fakeActions) UpdateBotConfig(context.Context, auth.Identity, string, actions.BotConfigInput) error {
	return nil
}

func (f *fakeActions) DeleteBot(context.Context, auth.Identity, string) error {
	return nil
}

func (f *fakeActions) UpdateGroupConfig(context.Context, auth.Identity, actions.GroupConfigInput) error {
	return nil
}

func (f *fakeActions) UpsertGroupAutoReply(context.Context, auth.Identity, actions.AutoReplyInput) error {
	return nil
}

func (f *fakeActions) DeleteGroupAutoReply(context.Context, auth.Identity, int64) error {
	return nil
}

func (f *fakeActions) ExecuteSQL(_ context.Context, _ auth.Identity, q string) (actions.SQLResult, error) {
	return actions.SQLResult{Query: q, Columns: []string{"ok"}, Rows: [][]string{{"1"}}, RowsAffected: 1}, nil
}

func TestControlActionEndpoints(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("ownerpass"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("bcrypt: %v", err)
	}
	authMgr := auth.NewManager(auth.Options{
		EnvEmail:   "owner@pibot.id",
		EnvHash:    string(hash),
		SessionTTL: time.Hour,
	})
	store := &fakeActions{}
	router := NewRouter(Options{Auth: authMgr, Actions: store})

	// Unauthenticated ban must fail with 401.
	unauth := httptest.NewRecorder()
	router.ServeHTTP(unauth, httptest.NewRequest(http.MethodPost, "/api/owner/moderation/bans", strings.NewReader(`{"subject":"628123"}`)))
	if unauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", unauth.Code)
	}

	// Authenticate.
	loginReq := httptest.NewRequest(http.MethodPost, "/api/owner/auth/login", strings.NewReader(`{"email":"owner@pibot.id","password":"ownerpass"}`))
	loginReq.Header.Set("Content-Type", "application/json")
	loginRec := httptest.NewRecorder()
	router.ServeHTTP(loginRec, loginReq)
	cookie := loginRec.Result().Cookies()[0]

	do := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	if rec := do(http.MethodPost, "/api/owner/moderation/bans", `{"subject":"628111","reason":"spam","expires_hours":24}`); rec.Code != http.StatusOK || store.lastBan != "628111" {
		t.Fatalf("ban failed: code=%d lastBan=%q body=%s", rec.Code, store.lastBan, rec.Body.String())
	}
	if rec := do(http.MethodDelete, "/api/owner/moderation/bans?subject=628111", ""); rec.Code != http.StatusOK || store.lastBan != "" {
		t.Fatalf("unban failed: code=%d lastBan=%q", rec.Code, store.lastBan)
	}
	if rec := do(http.MethodPost, "/api/owner/users/t1/plan", `{"plan":"paid"}`); rec.Code != http.StatusOK || store.lastPlan != "paid" {
		t.Fatalf("plan update failed: code=%d lastPlan=%q", rec.Code, store.lastPlan)
	}
	if rec := do(http.MethodPost, "/api/owner/users/t1/plan", `{"plan":"invalid"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid plan, got %d", rec.Code)
	}
	if rec := do(http.MethodPost, "/api/owner/bots/b1/power", `{"power_level":"paused"}`); rec.Code != http.StatusOK || store.lastPower != "paused" {
		t.Fatalf("bot power update failed: code=%d lastPower=%q", rec.Code, store.lastPower)
	}
	if rec := do(http.MethodPost, "/api/owner/bots/b1/power", `{"power_level":"bogus"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid power level, got %d", rec.Code)
	}
	if rec := do(http.MethodPost, "/api/owner/users/t1/sessions/revoke", `{}`); rec.Code != http.StatusOK {
		t.Fatalf("revoke sessions failed: code=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec := do(http.MethodPost, "/api/owner/bots/b1/lease/release", `{}`); rec.Code != http.StatusOK {
		t.Fatalf("release lease failed: code=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec := do(http.MethodPost, "/api/owner/moderation/quota/reset", `{"subject":"628111"}`); rec.Code != http.StatusOK {
		t.Fatalf("reset quota failed: code=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec := do(http.MethodPost, "/api/owner/groups/warnings/reset", `{"bot_id":"b1","group_jid":"123@g.us"}`); rec.Code != http.StatusOK {
		t.Fatalf("reset group warnings failed: code=%d body=%s", rec.Code, rec.Body.String())
	}
}
