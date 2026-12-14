package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestVerseBinding(t *testing.T) {
	s := Server{Links: &fakeCore{subjectToAc: map[string]string{"42": "current"}}}
	for _, tc := range []struct {
		b    verseBinding
		want string
	}{
		{verseBinding{Console: "42", Account: "stale"}, "current"},
		{verseBinding{Console: "43", Account: "stale"}, ""},
		{verseBinding{Console: "1800000001"}, ""},
		{verseBinding{Account: "web"}, "web"},
	} {
		if got := s.versePeer(context.Background(), tc.b); got != tc.want {
			t.Fatal(got)
		}
	}
}
func TestAdditionalGameFeed(t *testing.T) {
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Internal-Key") != "test" || r.URL.Path != "/internal/community/lobbies" {
			w.WriteHeader(401)
			return
		}
		w.Write([]byte(`{"new-title":[]}`))
	}))
	defer h.Close()
	for _, tc := range []struct {
		slug, key string
		ok        bool
	}{{"new-title", "test", true}, {"other", "test", false}, {"new-title", "wrong", false}} {
		if _, ok := fetchGame(context.Background(), tc.slug, h.URL, tc.key); ok != tc.ok {
			t.Fatal(tc)
		}
	}
}
