package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/openpak/website/internal/chat"
)

func TestSharkordGrant(t *testing.T) {
	s, f, _ := newTestAPI(t)
	f.sessions["browser"] = "a@x.test"
	f.sessions["other"] = "b@x.test"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "acct-a@x.test") {
			t.Error("wrong principal")
		}
		w.Write([]byte(`{"events":[{"title":"Test Cup","private":"PRIVATE"}],"channels":[{"category":"staff","name":"hidden"},{"category":"platforms","name":"wii-u","group_write":true}],"posts":[{"body":"PRIVATE"}],"lobbies":[{"body":"Race","id":9,"channel":"wii-u","private_data":"PRIVATE"}]}`))
	}))
	defer upstream.Close()
	allowed := true
	s.Chat = chat.New(upstream.URL, "test")
	s.Chat.CommunityEligible = func(context.Context, string) bool { return allowed }
	key := strings.Repeat("x", 32)
	t.Setenv("COMMUNITY_SHARKORD_KEY", "")
	mux := http.NewServeMux()
	s.RegisterRoutes(mux)
	call := func(user int, device, path string, payload any, secret string, want int) string {
		t.Helper()
		raw, _ := json.Marshal(map[string]any{"user": user, "device": device, "path": path, "payload": payload})
		req := httptest.NewRequest("POST", "/internal/community/sharkord", bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+secret)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s: got %d want %d", path, w.Code, want)
		}
		return w.Body.String()
	}
	call(1, "", "start", nil, key, 404)
	t.Setenv("COMMUNITY_SHARKORD_KEY", key)
	mux = http.NewServeMux()
	s.RegisterRoutes(mux)
	call(1, "", "start", nil, "wrong", 401)
	start := func() (string, string) {
		var out struct{ Code, Device string }
		if json.Unmarshal([]byte(call(1, "", "start", nil, key, 200)), &out) != nil || len(out.Code) != 8 || out.Device == "" {
			t.Fatal("missing challenge")
		}
		return out.Code, out.Device
	}
	post := func(sid, code, action, csrf string, want int) string {
		t.Helper()
		form := url.Values{"action": {action}, "code": {code}, "csrf": {csrf}}
		req := httptest.NewRequest("POST", linkPage, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(&http.Cookie{Name: s.Sessions.CookieName, Value: sid})
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("approval got %d want %d", w.Code, want)
		}
		return w.Body.String()
	}
	approve := func(code string) {
		if !strings.Contains(post("browser", code, "allow", s.Sessions.CSRFToken("browser"), 200), "Community is connected") {
			t.Fatal("approval failed")
		}
	}
	code, device := start()
	call(2, device, "viewer", nil, key, 401)
	call(1, device, "/me/community/lobbies", nil, key, 403)
	post("", code, "allow", "", 303)
	post("browser", code, "allow", "invalid", 403)
	if !strings.Contains(call(1, device, "viewer", nil, key, 200), code) {
		t.Fatal("expected pending code")
	}
	approve(code)
	if !strings.Contains(post("other", code, "allow", s.Sessions.CSRFToken("other"), 200), "invalid or expired") {
		t.Fatal("code accepted twice")
	}
	if got := call(1, device, "viewer", nil, key, 200); !strings.Contains(got, "acct-a@x.test") || strings.Contains(got, "browser") {
		t.Fatal("wrong identity")
	}
	call(2, device, "viewer", nil, key, 401)
	call(1, device, "/me", nil, key, 400)
	call(2, device, "/me/community/calendar", nil, key, 401)
	if schedule := call(1, device, "/me/community/calendar", nil, key, 200); !strings.Contains(schedule, "Test Cup") || strings.Contains(schedule, "PRIVATE") || strings.Contains(schedule, "channels") {
		t.Fatal("wrong schedule projection")
	}
	call(1, device, "/me/community/verse", map[string]any{"action": "post", "channel": "staff"}, key, 400)
	call(1, device, "/me/community", map[string]string{"action": "send"}, key, 400)
	got := call(1, device, "/me/community", map[string]string{"action": "lobbies"}, key, 200)
	if strings.Contains(got, "hidden") || strings.Contains(got, "PRIVATE") || !strings.Contains(got, "Race") || !strings.Contains(got, "wii-u") {
		t.Fatal("wrong projection")
	}
	call(1, device, "/me/community", map[string]any{"action": "host_lobby", "channel": "staff"}, key, 403)
	call(1, device, "/me/community", map[string]any{"action": "join", "channel": "wii-u", "post": 10}, key, 403)
	call(1, device, "/me/community", map[string]any{"action": "join", "channel": "wii-u", "post": 9}, key, 200)
	call(1, device, "disconnect", nil, key, 200)
	call(1, device, "viewer", nil, key, 401)
	code, device = start()
	approve(code)
	post("browser", "", "revoke", s.Sessions.CSRFToken("browser"), 200)
	call(1, device, "viewer", nil, key, 401)
	code, device = start()
	approve(code)
	allowed = false
	call(1, device, "viewer", nil, key, 401)
	allowed = true
	code, device = start()
	approve(code)
	delete(f.sessions, "browser")
	call(1, device, "viewer", nil, key, 401)
}

func TestSharkordExpiry(t *testing.T) {
	l := communityLinks{grants: map[string]communityGrant{"expired": {until: time.Now().Add(-time.Minute)}, "active": {until: time.Now().Add(time.Hour)}}}
	l.clean()
	if len(l.grants) != 1 || l.grants["active"].until.IsZero() {
		t.Fatal("expiry failed")
	}
}

func TestSharkordAutomaticIdentity(t *testing.T) {
	s, _, _ := newTestAPI(t)
	allowed := true
	s.Chat = chat.New("http://127.0.0.1:1", "demo")
	s.Chat.CommunityEligible = func(_ context.Context, id string) bool { return allowed && id == "real" }
	s.SharkordIdentity = func(_ context.Context, sub string) string {
		if sub == "verified" {
			return "real"
		}
		return ""
	}
	key := strings.Repeat("x", 40)
	t.Setenv("COMMUNITY_SHARKORD_KEY", key)
	mux := http.NewServeMux()
	s.RegisterRoutes(mux)
	call := func(subject, path, secret string, want int) {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"user": 12, "subject": subject, "path": path, "payload": map[string]string{"account_id": "fake"}})
		req := httptest.NewRequest("POST", "/internal/community/sharkord", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+secret)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != want || want == 200 && !strings.Contains(w.Body.String(), `"account_id":"real"`) {
			t.Fatalf("invalid result %d", w.Code)
		}
	}
	call("verified", "viewer", "wrong", 401)
	call("verified", "start", key, 403)
	call("foreign", "viewer", key, 403)
	call("verified", "viewer", key, 200)
	allowed = false
	call("verified", "viewer", key, 403)
}
