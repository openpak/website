package chat

import (
	"context"
	"encoding/json"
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

func TestRoomBindingsLanguageHelpSlugs(t *testing.T) {
	newSlugs := []string{
		"global", "nederlands", "polski", "русский", "日本語", "한국어",
		"aide", "hilfe", "aiuto", "hulp", "pomoc", "помощь", "ヘルプ", "도움말",
		"switch-2",
	}
	raw := map[string]string{"staff": "9999", "tickets": "9998", "development": "9997"}
	var chs []map[string]any
	for i, slug := range newSlugs {
		raw[slug] = "100000000000000000" + string(rune('0'+i/10)) + string(rune('0'+i%10))
		chs = append(chs, map[string]any{"name": slug, "history": true, "private": false, "write": true})
	}
	envBytes, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMUNITY_VERSE_ROOMS", string(envBytes))

	got := roomBindings()
	for _, blocked := range []string{"staff", "tickets", "development"} {
		if got[blocked] != "" {
			t.Fatalf("unexpected non-public slug allowed: %q", blocked)
		}
	}
	chBytes, err := json.Marshal(map[string]any{"channels": chs})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(chBytes)
	}))
	defer srv.Close()
	c := New(srv.URL, "test")
	c.CommunityEligible = func(context.Context, string) bool { return true }

	for _, slug := range newSlugs {
		id, write := c.VerseRoom(context.Background(), "member", slug)
		if id != raw[slug] || !write {
			t.Fatalf("%s: got id=%q write=%v, want id=%q write=true", slug, id, write, raw[slug])
		}
	}
}
