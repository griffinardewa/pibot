package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"pibot/owner/api/internal/auth"
	"pibot/owner/api/internal/queries"
)

type fakeStore struct{}

func (f fakeStore) GetOverview(context.Context) (queries.Overview, error) {
	return queries.Overview{TotalUsers: 12, TotalBots: 8, ConnectedBots: 6}, nil
}

func (f fakeStore) ListUsers(_ context.Context, filter queries.UserFilter) (queries.UserList, error) {
	return queries.UserList{
		Total:  1,
		Limit:  filter.Limit,
		Offset: filter.Offset,
		Items:  []queries.UserSummary{{ID: "t1", Name: "Budi", Email: "budi@example.com", Plan: "paid", PersonalWAPhone: "628111"}},
	}, nil
}

func (f fakeStore) GetUserDetail(_ context.Context, tenantID string) (queries.UserDetail, error) {
	if tenantID == "missing" {
		return queries.UserDetail{}, queries.ErrNotFound
	}
	return queries.UserDetail{
		User: queries.UserSummary{ID: tenantID, Name: "Budi"},
		Bots: []queries.BotInfo{{ID: "b1", Label: "Bot Budi", PhoneNumber: "628222"}},
	}, nil
}

func (f fakeStore) ListBots(_ context.Context, filter queries.BotFilter) (queries.BotList, error) {
	return queries.BotList{
		Total:  1,
		Limit:  filter.Limit,
		Offset: filter.Offset,
		Items:  []queries.BotInfo{{ID: "b1", Label: "Bot Budi", Status: filter.Status}},
	}, nil
}

func (f fakeStore) GetBotDetail(_ context.Context, botID string) (queries.BotDetail, error) {
	if botID == "missing" {
		return queries.BotDetail{}, queries.ErrNotFound
	}
	return queries.BotDetail{
		Bot:         queries.BotInfo{ID: botID, Label: "Bot Budi", PhoneNumber: "628222"},
		OwnerWAJIDs: []string{"628111@s.whatsapp.net"},
	}, nil
}

func (f fakeStore) GetAnalytics(_ context.Context, days int) (queries.AnalyticsReport, error) {
	return queries.AnalyticsReport{Days: days}, nil
}

func (f fakeStore) GetUserGrowth(_ context.Context, days int) (queries.UserGrowthReport, error) {
	return queries.UserGrowthReport{Days: days}, nil
}

func (f fakeStore) GetModeration(_ context.Context, limit, offset int) (queries.ModerationReport, error) {
	return queries.ModerationReport{Limit: limit, Offset: offset}, nil
}

func (f fakeStore) ListGroups(_ context.Context, filter queries.GroupFilter) (queries.GroupList, error) {
	return queries.GroupList{
		Total:  1,
		Limit:  filter.Limit,
		Offset: filter.Offset,
		Items:  []queries.GroupSummary{{BotID: "b1", GroupJID: "123@g.us", Subject: "Grup Test"}},
	}, nil
}

func (f fakeStore) GetGroupDetail(_ context.Context, botID, groupJID string) (queries.GroupDetail, error) {
	if botID == "missing" {
		return queries.GroupDetail{}, queries.ErrNotFound
	}
	return queries.GroupDetail{
		Group: queries.GroupSummary{BotID: botID, GroupJID: groupJID, Subject: "Grup Test"},
	}, nil
}

func (f fakeStore) ListActiveSessions(context.Context, int) ([]queries.WebSessionInfo, error) {
	return []queries.WebSessionInfo{{TenantID: "t1", TenantName: "Budi", Email: "budi@example.com", Role: "user"}}, nil
}

func (f fakeStore) ListAuditLogs(_ context.Context, filter queries.LogFilter) (queries.AuditLogList, error) {
	return queries.AuditLogList{Total: 0, Limit: filter.Limit, Offset: filter.Offset, Items: []queries.AuditLogEntry{}}, nil
}

func (f fakeStore) GetDBHealth(context.Context) (queries.DBHealthReport, error) {
	return queries.DBHealthReport{DatabaseSize: "12 MB", CacheHitRatioPct: 99.5, TotalConnections: 4}, nil
}

func (f fakeStore) ListErrorEvents(context.Context, string, int) ([]queries.ErrorEvent, error) {
	return []queries.ErrorEvent{}, nil
}

func (f fakeStore) SetErrorEventStatus(context.Context, int64, string) error {
	return nil
}

func (f fakeStore) GetOnboardingFunnel(context.Context) ([]queries.FunnelStep, error) {
	return []queries.FunnelStep{{Stage: "1. Daftar Akun", Count: 10, Pct: 100}}, nil
}

func (f fakeStore) GetBotReliability(context.Context) ([]queries.BotReliability, error) {
	return []queries.BotReliability{{BotID: "b1", Label: "Bot 1", Score: 95}}, nil
}

func (f fakeStore) ExportUserGDPR(_ context.Context, tenantID string) (map[string]any, error) {
	return map[string]any{"tenant_id": tenantID}, nil
}

func TestReadOnlyEndpoints(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("ownerpass"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("bcrypt: %v", err)
	}
	authMgr := auth.NewManager(auth.Options{
		EnvEmail:   "owner@pibot.id",
		EnvHash:    string(hash),
		SessionTTL: time.Hour,
	})
	router := NewRouter(Options{Auth: authMgr, Queries: fakeStore{}})

	// Unauthenticated requests must be rejected.
	for _, path := range []string{
		"/api/owner/overview",
		"/api/owner/users",
		"/api/owner/users/t1",
		"/api/owner/bots",
		"/api/owner/analytics",
		"/api/owner/analytics/users",
		"/api/owner/moderation",
		"/api/owner/logs",
	} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 for unauthenticated %s, got %d", path, rec.Code)
		}
	}

	// Authenticate once.
	loginReq := httptest.NewRequest(http.MethodPost, "/api/owner/auth/login", strings.NewReader(`{"email":"owner@pibot.id","password":"ownerpass"}`))
	loginReq.Header.Set("Content-Type", "application/json")
	loginRec := httptest.NewRecorder()
	router.ServeHTTP(loginRec, loginReq)
	cookie := loginRec.Result().Cookies()[0]

	get := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	ovRec := get("/api/owner/overview")
	if ovRec.Code != http.StatusOK {
		t.Fatalf("overview status=%d body=%s", ovRec.Code, ovRec.Body.String())
	}
	var ov queries.Overview
	if err := json.Unmarshal(ovRec.Body.Bytes(), &ov); err != nil || ov.TotalUsers != 12 {
		t.Fatalf("unexpected overview: %+v err=%v", ov, err)
	}

	if rec := get("/api/owner/users?q=budi&plan=paid&limit=20"); rec.Code != http.StatusOK {
		t.Fatalf("users status=%d", rec.Code)
	}
	if rec := get("/api/owner/users/t1"); rec.Code != http.StatusOK {
		t.Fatalf("user detail status=%d", rec.Code)
	}
	if rec := get("/api/owner/users/missing"); rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing user, got %d", rec.Code)
	}
	if rec := get("/api/owner/bots?status=connected&limit=25"); rec.Code != http.StatusOK {
		t.Fatalf("bots status=%d", rec.Code)
	}
	if rec := get("/api/owner/bots/b1"); rec.Code != http.StatusOK {
		t.Fatalf("bot detail status=%d", rec.Code)
	}
	if rec := get("/api/owner/bots/missing"); rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing bot, got %d", rec.Code)
	}
	if rec := get("/api/owner/analytics?days=14"); rec.Code != http.StatusOK {
		t.Fatalf("analytics status=%d", rec.Code)
	}
	if rec := get("/api/owner/analytics/users?days=30"); rec.Code != http.StatusOK {
		t.Fatalf("user growth status=%d", rec.Code)
	}
	if rec := get("/api/owner/moderation?limit=10"); rec.Code != http.StatusOK {
		t.Fatalf("moderation status=%d", rec.Code)
	}
	if rec := get("/api/owner/groups?q=test&limit=10"); rec.Code != http.StatusOK {
		t.Fatalf("groups status=%d", rec.Code)
	}
	if rec := get("/api/owner/groups/detail?bot_id=b1&group_jid=123@g.us"); rec.Code != http.StatusOK {
		t.Fatalf("group detail status=%d", rec.Code)
	}
	if rec := get("/api/owner/groups/detail?bot_id=missing&group_jid=123@g.us"); rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing group, got %d", rec.Code)
	}
	if rec := get("/api/owner/settings"); rec.Code != http.StatusOK {
		t.Fatalf("settings status=%d", rec.Code)
	}
	if rec := get("/api/owner/logs?action=ban&limit=10"); rec.Code != http.StatusOK {
		t.Fatalf("logs status=%d", rec.Code)
	}
}
