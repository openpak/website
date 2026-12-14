package api

import (
	"context"
	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/logstore"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type testStaffLogs struct{}

func (*testStaffLogs) RecentErrors() []logstore.ServiceError {
	return []logstore.ServiceError{{Service: "test-service", At: time.Now(), Count: 3}}
}
func TestStaffLogs(t *testing.T) {
	s, _, db := newTestAPI(t)
	tok := mintFor(t, s, "a@x.test", "password-A-1")
	s.StaffLogs = &testStaffLogs{}
	db.AddAudit(t.Context(), "actor", "service.restart", "prod/server-a")
	db.AddAudit(t.Context(), "actor", "service.stop.failed", "prod/server-b: secret reason")
	scopes := ""
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"activity_scopes":[` + scopes + `],"activity":[{"action":"remove","channel":"help"}]}`))
	}))
	defer upstream.Close()
	s.Chat = &chat.Client{BaseURL: upstream.URL, HTTP: upstream.Client(), CommunityEligible: func(context.Context, string) bool { return true }}
	check := func(code int, services, mods bool) {
		rec := do(t, s, "POST", "/api/v1/me/community/staff/logs", tok, map[string]any{"role": "admin"})
		text := rec.Body.String()
		if rec.Code != code || strings.Contains(text, "secret") || strings.Contains(text, "reported 3 errors") != services || strings.Contains(text, "restarted manually") != services || strings.Contains(text, "#help") != mods || !strings.Contains(rec.Header().Get("Cache-Control"), "no-store") {
			t.Fatalf("%d %s", rec.Code, text)
		}
	}
	check(403, false, false)
	scopes = `"services"`
	check(200, true, false)
	scopes = `"moderation"`
	check(200, false, true)
	scopes = `"admin","moderation"`
	check(200, false, true)
	s.AdminIDs = []string{"acct-a@x.test"}
	check(200, true, true)
	s.Chat.CommunityEligible = func(context.Context, string) bool { return false }
	check(403, false, false)
}
