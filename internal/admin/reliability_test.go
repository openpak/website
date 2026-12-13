package admin

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/logstore"
	"github.com/openpak/website/internal/rewards"
	"github.com/openpak/website/internal/store"
)

type testPlays struct{ *fakeEvents }

func (testPlays) Playtime(context.Context) ([]core.PlayTally, error) {
	return []core.PlayTally{{Namespace: "switch", TitleID: "01009B500007C000", Client: "switch", Total: 20 * time.Minute, Longest: 20 * time.Minute}}, nil
}

type testSignals struct{ LogSource }

func (testSignals) Reliability(context.Context) ([]logstore.Signal, error) {
	return []logstore.Signal{{Name: "Upload", Recent: 10, RecentIssues: 1}, {Name: "Close · super-mario-3d-world-bowsers-fury", Recent: 200, RecentIssues: 3}}, nil
}

func TestReliability(t *testing.T) {
	s, db, mux := adminMux(t)
	const path = "/admin/reliability"
	rec := get(mux, path)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Room activity unavailable") || !strings.Contains(rec.Body.String(), "Save logs unavailable") {
		t.Fatalf("missing source status %d", rec.Code)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/v1/admin/shared-rooms" || r.Header.Get("X-Admin-Actor") != "acct-admin" || r.Header.Get("X-Admin-Key") != "secret" {
			t.Error("wrong admin request")
		}
		fmt.Fprint(w, `{"rooms":[{"title":"ARMS online sessions","recent":4,"previous":2}]}`)
	}))
	defer srv.Close()
	s.Rewards = rewards.New(srv.URL, "", "secret")
	s.Logs = testSignals{}
	s.Core = testPlays{&fakeEvents{}}
	ctx := context.Background()
	if err := db.SeedRequests(ctx, []store.Request{{Kind: "title", Console: "Switch", Status: "live", Name: "ARMS", TitleID: "01009B500007C000"}}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		db.SeedCrash(ctx, store.CrashReport{Source: "harbor", Version: "v1.2.3", Message: "private text"})
	}
	db.SeedCrash(ctx, store.CrashReport{Source: "harbor", Version: "private text", CreatedAt: time.Now().Add(-8 * 24 * time.Hour)})
	rec = get(mux, path)
	body := rec.Body.String()
	for _, want := range []string{"Verified online", "ARMS online sessions", "Harbor · 1.2.3", "Review</span>", "9/10 (90.0%)", "3/200 (1.5%)", "Harbor · Other"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s status %d", want, rec.Code)
		}
	}
	if strings.Contains(body, "private text") || rec.Header().Get("Cache-Control") != "private, no-store" {
		t.Error("privacy")
	}
	if dir := os.Getenv("RELIABILITY_PREVIEW_DIR"); dir != "" {
		if err := os.WriteFile(dir+"/dashboard.html", rec.Body.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if strings.Contains(get(mux, path+"?q=missing").Body.String(), "Verified online") {
		t.Error("filter ignored")
	}
	s.AdminIDs = nil
	if get(mux, path).Code != http.StatusForbidden {
		t.Error("non-admin allowed")
	}
	s.Sessions = &fakeSessions{}
	if get(mux, path).Code != http.StatusSeeOther {
		t.Error("signed-out visitor allowed")
	}
}
