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
	s.Activity = func(context.Context) ([]core.TitleActivity, error) {
		return []core.TitleActivity{{TitleID: "01009B500007C000", Closed: 3}}, nil
	}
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
	for _, want := range []string{"Suspected failure", "Verified online", "ARMS online sessions", "Harbor · 1.2.3", "Review</span>", "9/10 (90.0%)", "3/200 (1.5%)", "Harbor · Other"} {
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

func TestTriage(t *testing.T) {
	var req []store.Request
	var activity []core.TitleActivity
	for i, name := range []string{"ARMS", "Minecraft", "Monster Hunter Rise", "Splatoon 2", "Offline", "Active"} {
		id := fmt.Sprint(i)
		req = append(req, store.Request{Name: name, Console: "Switch", TitleID: id, TitleIDs: []string{id}})
		activity = append(activity, core.TitleActivity{TitleID: id, Closed: 3})
	}
	activity[2].Online = 1
	activity[4].Closed = 1
	activity[5].ActiveOnline = 1
	req[3].TitleID = "01003BC0000A0000"
	activity = append(activity, core.TitleActivity{TitleID: "0100f8f0000a2000", Closed: 1, Online: 1})
	q := triage(req, activity, []logstore.Signal{{Name: "CreateUser unavailable · monster-hunter-rise", Recent: 4}, {Name: "Close · minecraft", Recent: 2}, {Name: "Rejected connection · arms", Previous: 1}})
	if len(q) != 4 || q[0].Failures != 4 || q[0].Online != 1 || q[1].State != "Check telemetry" || q[2].State != "Suspected failure" || q[2].Closed != 3 || q[3].State != "Inconclusive" {
		t.Fatal(q)
	}
}
