package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/logstore"
	"github.com/openpak/website/internal/store"
	"github.com/openpak/website/internal/support"
)

func TestStaffInvestigateUsesVisibleErrorsOnly(t *testing.T) {
	s, _, _ := newTestAPI(t)
	ctx := context.WithValue(t.Context(), staffRoleKey{}, "developer")
	tok := store.APIToken{AccountID: "staff"}
	s.StaffLogs = &testStaffLogs{errors: []logstore.ServiceError{{Service: "test-service", At: time.Now(), Count: 3}}}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"activity_scopes":["services"]}`))
	}))
	defer upstream.Close()
	s.Chat = &chat.Client{BaseURL: upstream.URL, HTTP: upstream.Client(), CommunityEligible: func(context.Context, string) bool { return true }}
	rows, _, ok := s.staffActivityRows(ctx, tok)
	if !ok || len(rows) == 0 || rows[0].InvestigationID == "" {
		t.Fatal(rows)
	}
	id := rows[0].InvestigationID
	pakka := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var cmd threadRequest
		if json.NewDecoder(r.Body).Decode(&cmd) != nil || cmd.ID != id || cmd.Access.Actor != "staff" || cmd.Access.Admin || !cmd.Access.Services || cmd.Access.Tickets || strings.Contains(cmd.Summary, "FORGED") || !strings.Contains(cmd.Summary, "test-service") || r.Header.Get("Authorization") != "Bearer fixture" {
			t.Error("wrong investigation payload")
		}
		w.Write([]byte(`{"threads":[{"id":"` + id + `"}]}`))
	}))
	defer pakka.Close()
	s.Support = &support.Service{Bridge: &support.PakkaBridge{Key: "fixture", BaseURL: pakka.URL}}
	call := func(c context.Context, id string, want int) {
		req := httptest.NewRequest("POST", "/api/v1/staff/threads", strings.NewReader(`{"action":"investigate","id":"`+id+`","summary":"FORGED","access":{"Admin":true}}`)).WithContext(c)
		w := httptest.NewRecorder()
		s.handleStaffThreads(w, req, tok)
		if w.Code != want {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	call(t.Context(), id, 403)
	call(ctx, "absent", 409)
	call(ctx, id, 200)
	s.Chat.CommunityEligible = func(context.Context, string) bool { return false }
	call(ctx, id, 403)
}

func TestStaffThreadBriefExcludesPrivateFields(t *testing.T) {
	row := activityRow{Message: "crash private data", Details: &activityDetails{Source: "crashes", Fields: []activityDetailField{{Label: "Crash ID", Value: "#88"}, {Label: "Summary", Value: "private notes"}}}}
	_, brief, _ := investigationBrief(row)
	if strings.Contains(brief, "private") || !strings.Contains(brief, "#88") {
		t.Fatal(brief)
	}
}
