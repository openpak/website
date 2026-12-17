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
