package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/saves"
)

func TestFluxerSaveBrowser(t *testing.T) {
	s, _, _ := newTestAPI(t)
	ctx := t.Context()
	var revoked, drop, fail atomic.Bool
	s.Chat = &chat.Client{CommunityEligible: func(context.Context, string) bool { return !revoked.Load() }}
	rows := make([]saves.Save, 7)
	for i := range rows {
		rows[i] = saves.Save{TitleID: "hidden-" + string(rune('a'+i)), Platform: "switch"}
		for n := 7; n > 0; n-- {
			rows[i].Versions = append(rows[i].Versions, saves.Version{Number: n, ID: 71819223, Size: 4096, Conflict: n == 6, Pinned: n == 1, CreatedAt: time.Unix(int64(1700000000-i*100+n), 0), Backend: "secret", Console: "secret", SHA256: "secret"})
		}
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/internal/accounts/owner/saves" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(403)
			return
		}
		if fail.Load() {
			w.WriteHeader(502)
			return
		}
		if drop.Load() {
			revoked.Store(true)
		}
		json.NewEncoder(w).Encode(map[string]any{"saves": rows, "usage": saves.Usage{AllowanceUsed: 1024, Allowance: 1 << 30, Total: 2048}})
	}))
	defer server.Close()
	s.Saves = saves.New(server.URL, "secret")
	s.SaveTitle = func(_ context.Context, _, id string) (string, bool) {
		if id == "hidden-a" {
			return "Trial Kart", true
		}
		return id, false
	}
	const prefix = "!account saves "
	read := func(command string, want ...string) []string {
		t.Helper()
		r, ok := s.FluxerAccountMenu(ctx, "owner", prefix+command)
		if !ok || r.Section != "saves" {
			t.Fatal(command)
		}
		for _, v := range want {
			if !strings.Contains(r.Value, v) {
				t.Fatal(v, r.Value)
			}
		}
		data, _ := json.Marshal(r)
		for _, v := range []string{"secret", "hidden", "71819223", "owner"} {
			if strings.Contains(string(data), v) {
				t.Fatal("leaked", v)
			}
		}
		return r.Backups
	}
	t.Setenv("FLUXER_SAVE_BROWSER", "0")
	if _, ok := s.FluxerAccountMenu(ctx, "owner", prefix+"1"); ok {
		t.Fatal("disabled")
	}
	t.Setenv("FLUXER_SAVE_BROWSER", "1")
	keys := read("1", "Trial Kart", "Conflict", "1.0 KiB", "1.0 GiB", "2.0 KiB", "Page 1 of 2")
	if len(keys) != 6 || len(read("2", "Page 2 of 2")) != 1 {
		t.Fatal("pagination")
	}
	read("1 "+keys[0], "v7", "Current", "4.0 KiB", "Conflict")
	read("2 "+keys[0], "Pinned", "Page 2 of 2")
	read("1 "+strings.Repeat("a", 24), "no longer available")
	for _, bad := range []string{"0", "-1", "restore", "1 key", "1 " + keys[0] + " delete"} {
		if _, ok := s.FluxerAccountMenu(ctx, "owner", prefix+bad); ok {
			t.Fatal(bad)
		}
	}
	fail.Store(true)
	read("1", "unavailable")
	fail.Store(false)
	drop.Store(true)
	if _, ok := s.FluxerAccountMenu(ctx, "owner", prefix+"1"); ok {
		t.Fatal("access revoked")
	}
}
