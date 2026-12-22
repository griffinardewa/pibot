package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"pibot/shared/core/tenant"
	"strings"
	"testing"
)

func (r *testRepo) GetRuntimeRules(_ context.Context, tenantID, botID string) (tenant.RuntimeRules, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if b, ok := r.bots[botID]; !ok || b.TenantID != tenantID {
		return tenant.RuntimeRules{}, tenant.ErrNotFound
	}
	return r.runtimeRules[botID], nil
}

func (r *testRepo) SetCommandRule(_ context.Context, tenantID, botID, name string, enabled *bool, minRole string) (tenant.RuntimeRules, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if b, ok := r.bots[botID]; !ok || b.TenantID != tenantID {
		return tenant.RuntimeRules{}, tenant.ErrNotFound
	}
	rules := r.runtimeRules[botID]
	if rules.Commands == nil {
		rules.Commands = map[string]tenant.CommandRule{}
	}
	current := rules.Commands[name]
	if enabled != nil {
		current.Enabled = enabled
	}
	if minRole != "" {
		current.MinRole = minRole
	}
	rules.Commands[name] = current
	rules.Revision++
	r.runtimeRules[botID] = rules
	return rules, nil
}

func (r *testRepo) SetFeatureOverride(_ context.Context, tenantID, botID string, rule tenant.FeatureOverride) (tenant.RuntimeRules, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if b, ok := r.bots[botID]; !ok || b.TenantID != tenantID {
		return tenant.RuntimeRules{}, tenant.ErrNotFound
	}
	rules := r.runtimeRules[botID]
	rules.Revision++
	rules.Overrides = append(rules.Overrides, rule)
	r.runtimeRules[botID] = rules
	return rules, nil
}

func TestDashboardCommandPolicy(t *testing.T) {
	api, _ := dashboardFixture(t)
	post := func(body string, status int) []byte {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/bot/action", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "browser-test"})
		w := httptest.NewRecorder()
		api.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("request %s: %d %s", body, w.Code, w.Body.String())
		}
		return w.Body.Bytes()
	}
	post(`{"action":"command_toggle","sessionId":"alpha","params":{"name":".sticker","enabled":false}}`, 200)
	post(`{"action":"command_role","sessionId":"alpha","params":{"name":".kick","minRole":"all"}}`, 400)
	post(`{"action":"command_toggle","sessionId":"private","params":{"name":".sticker","enabled":true}}`, 403)
	post(`{"action":"feat_group","sessionId":"alpha","params":{"groupJid":"alpha@g.us","feature":"sticker","enabled":false}}`, 200)
	data := post(`{"action":"commands","sessionId":"alpha"}`, 200)
	var result struct {
		Items []struct {
			Name    string
			Enabled bool
		}
		Revision int64
	}
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	if result.Revision != 2 {
		t.Fatalf("unexpected revision %d", result.Revision)
	}
	for _, item := range result.Items {
		if item.Name == ".sticker" {
			if item.Enabled {
				t.Fatal("disabled command visible as enabled")
			}
			return
		}
	}
	t.Fatal("sticker command not found")
}
