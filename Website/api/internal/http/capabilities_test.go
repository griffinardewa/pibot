package httpapi

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func TestDashboardCapabilitiesMatchImplementedActions(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "auth.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	actual := map[string]bool{}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "handleLegacyBotAction" {
			continue
		}
		for _, stmt := range fn.Body.List {
			sw, ok := stmt.(*ast.SwitchStmt)
			if !ok {
				continue
			}
			for _, clause := range sw.Body.List {
				for _, expr := range clause.(*ast.CaseClause).List {
					lit, ok := expr.(*ast.BasicLit)
					if ok && lit.Kind == token.STRING {
						action, err := strconv.Unquote(lit.Value)
						if err != nil {
							t.Fatal(err)
						}
						actual[action] = true
					}
				}
			}
		}
	}
	// list_backups is currently an authenticated empty placeholder.
	delete(actual, "list_backups")
	for _, action := range dashboardCapabilities().Actions {
		if !actual[action] {
			t.Errorf("advertised action missing handler or duplicate: %s", action)
		}
		delete(actual, action)
	}
	for action := range actual {
		t.Errorf("implemented action missing capability: %s", action)
	}
}

func TestDashboardCapabilityResponses(t *testing.T) {
	api, _ := dashboardFixture(t)
	for _, tc := range []struct {
		path, body string
		code       int
	}{
		{"/api/dashboard/bootstrap", "", 200},
		{"/api/bot/action", `{"action":"status","sessionId":"alpha"}`, 200},
		{"/api/bot/action", `{"action":"status","sessionId":"private"}`, 403},
		{"/api/bot/action", `{"action":"unknown_fixture_action","sessionId":"alpha"}`, 501},
		{"/api/bot/action", `{"action":"sendmedia","sessionId":"alpha"}`, 503},
	} {
		method := http.MethodGet
		if tc.body != "" {
			method = http.MethodPost
		}
		r := httptest.NewRequest(method, tc.path, strings.NewReader(tc.body))
		r.Header.Set("Content-Type", "application/json")
		r.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "browser-test"})
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != tc.code {
			t.Fatalf("%s: got %d want %d: %s", tc.body, w.Code, tc.code, w.Body.String())
		}
		if tc.code == 200 {
			var res struct{ Capabilities DashboardCapabilities }
			if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
				t.Fatal(err)
			}
			if res.Capabilities.Version != 1 || len(res.Capabilities.Actions) == 0 || len(res.Capabilities.Features) == 0 {
				t.Fatalf("capability metadata missing: %+v", res)
			}
		} else if strings.Contains(w.Body.String(), `"capabilities"`) {
			t.Fatalf("unexpected capabilities in error: %s", w.Body.String())
		}
	}
}
