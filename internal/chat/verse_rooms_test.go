package chat

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRoomProjection(t *testing.T) {
	t.Setenv("COMMUNITY_VERSE_ROOMS", `{"english":"123","staff":"9","help":"42","rules":"43","welcome":"5","bugs":"http://x"}`)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"channels":[{"name":"english","history":true,"private":false,"write":true},{"name":"help","history":true,"private":true},{"name":"welcome","history":false,"private":false},{"name":"rules","history":true,"private":false,"write":true}],"posts":[{"id":999999999999999999}]}`)
	}))
	defer srv.Close()
	c := New(srv.URL, "test")
	c.CommunityEligible = func(context.Context, string) bool { return true }
	for _, tc := range []struct {
		name, id string
		write    bool
	}{{"english", "123", true}, {"rules", "43", false}, {"help", "", false}, {"staff", "", false}, {"bugs", "", false}, {"welcome", "", false}} {
		if id, write := c.VerseRoom(context.Background(), "member", tc.name); id != tc.id || write != tc.write {
			t.Fatal(tc.name, id, write)
		}
	}
	w := httptest.NewRecorder()
	c.ForwardCommunity(w, context.Background(), "member", `{"channel":"english","action":"list"}`)
	b := w.Body.String()
	if strings.Count(b, "verse_url") != 2 || !strings.Contains(b, "999999999999999999") || strings.Contains(b, `"write":true`) {
		t.Fatal(b)
	}
	w = httptest.NewRecorder()
	c.ForwardCommunity(w, context.Background(), "member", `{"channel":"english","action":"send"}`)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
}
