package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/openpak/website/internal/chat"
)

func TestVerseDataForwardsOpenEnrollmentHeader(t *testing.T) {
	s, _, _ := newTestAPI(t)
	token := signIn(t, s)
	var seenEnroll atomic.Value
	seenEnroll.Store("")
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/community/verse" {
			w.Write([]byte(`{"channels":[{"name":"english","history":true,"private":false,"write":true}]}`))
			return
		}
		seenEnroll.Store(r.Header.Get("X-Community-Enroll"))
		w.Write([]byte(`{"community":"123","posts":[],"bindings":{}}`))
	}))
	defer mock.Close()
	t.Setenv("COMMUNITY_VERSE_ROOMS", `{"english":"123"}`)
	t.Setenv("COMMUNITY_VERSE_URL", mock.URL)
	t.Setenv("COMMUNITY_VERSE_KEY", "test")
	s.Chat = chat.New(mock.URL, "test")
	s.Chat.CommunityEligible = func(context.Context, string) bool { return true }

	t.Setenv("COMMUNITY_OPEN_ENROLLMENT", "")
	res := do(t, s, http.MethodPost, "/api/v1/me/community/verse", token, map[string]any{"action": "fresh", "channel": "english"})
	if res.Code != 200 {
		t.Fatalf("closed enrollment status = %d, want 200: %s", res.Code, res.Body.String())
	}
	if got := seenEnroll.Load().(string); got != "" {
		t.Fatalf("closed enrollment X-Community-Enroll = %q, want empty", got)
	}

	t.Setenv("COMMUNITY_OPEN_ENROLLMENT", "1")
	res = do(t, s, http.MethodPost, "/api/v1/me/community/verse", token, map[string]any{"action": "fresh", "channel": "english"})
	if res.Code != 200 {
		t.Fatalf("open enrollment status = %d, want 200: %s", res.Code, res.Body.String())
	}
	if got := seenEnroll.Load().(string); got != "member" {
		t.Fatalf("open enrollment X-Community-Enroll = %q, want %q", got, "member")
	}
}
