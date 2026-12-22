package chat

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCommunityPrincipal(t *testing.T) {
	t.Setenv("COMMUNITY_OPEN_ENROLLMENT", "1")
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("X-Community-Enroll") != "member" {
			t.Error("missing enrolment")
		}
		if r.URL.Path != "/internal/accounts/member/community" || r.Header.Get("X-Internal-Key") != "secret" {
			t.Error("wrong principal or key")
		}
		w.Write([]byte("{}"))
	}))
	defer server.Close()
	c := New("http://unused.invalid", "friend-key")
	c.CommunityBackend = New(server.URL, "secret")
	for _, ok := range []bool{false, true} {
		c.CommunityEligible = func(context.Context, string) bool { return ok }
		rec := httptest.NewRecorder()
		c.ForwardCommunity(rec, context.Background(), "member", "{}")
		if (rec.Code == 200) != ok {
			t.Fatal(rec.Code)
		}
	}
	if calls != 1 {
		t.Fatal(calls)
	}
}

func TestLegacyRoomArchive(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("{}"))
	}))
	defer server.Close()
	c := New(server.URL, "mock")
	c.CommunityEligible = func(context.Context, string) bool { return true }
	check := func(action string, code int) {
		t.Helper()
		w := httptest.NewRecorder()
		c.ForwardCommunity(w, context.Background(), "player", `{"action":"`+action+`"}`)
		if w.Code != code {
			t.Fatalf("%s got %d want %d", action, w.Code, code)
		}
	}
	t.Setenv("WEBSITE_COMMUNITY_ROOMS_READ_ONLY", "true")
	for _, a := range []string{"send", "like", "pin", "join", "host_lobby"} {
		check(a, 403)
	}
	for _, a := range []string{"list", "download", "report", "appeal", "remove", "leave"} {
		check(a, 200)
	}
	t.Setenv("WEBSITE_COMMUNITY_ROOMS_READ_ONLY", "false")
	check("send", 200)
}
