package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/openpak/website/internal/chat"
)

func TestVerseReportAuthority(t *testing.T) {
	s, fc, _ := newTestAPI(t)
	fc.accounts["b@x.test"], fc.verified["b@x.test"] = "password-B-1", true
	token := signIn(t, s)
	s.Identity = mentionIdentity{&handleIdentity{Identity: s.Identity}}
	var writes atomic.Int32
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/community/verse" {
			w.Write([]byte(`{"channels":[{"name":"updates","history":true,"private":false,"write":false}]}`))
			return
		}
		var in struct {
			Action, Post, Community, Account, Body string
			Reason                                 int
		}
		json.NewDecoder(r.Body).Decode(&in)
		if in.Account != "acct-a@x.test" || in.Community != "123" {
			t.Error("wrong target")
			w.WriteHeader(403)
			return
		}
		if in.Action == "profile" {
			if in.Body != "" {
				t.Error("note leaked to lookup")
			}
			switch in.Post {
			case "mine":
				w.Write([]byte(`{"account":"acct-a@x.test"}`))
			case "official":
				w.Write([]byte(`{"service":"pakka"}`))
			default:
				w.Write([]byte(`{"account":"acct-b@x.test"}`))
			}
			return
		}
		if in.Action != "report" || in.Body != "confidential" || in.Reason != 13 {
			t.Error("wrong action")
		}
		writes.Add(1)
		if in.Post == "stale" {
			w.Write([]byte(`{"reported":"different"}`))
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"reported": in.Post, "body": in.Body, "account": in.Account})
	}))
	defer mock.Close()
	t.Setenv("COMMUNITY_VERSE_ROOMS", `{"updates":"123"}`)
	t.Setenv("COMMUNITY_VERSE_URL", mock.URL)
	t.Setenv("COMMUNITY_VERSE_KEY", "test")
	s.Chat = chat.New(mock.URL, "test")
	s.Chat.CommunityEligible = func(context.Context, string) bool { return true }
	for _, c := range []struct {
		post    string
		blocked bool
		code    int
	}{
		{"mine", false, 404}, {"other", false, 200}, {"other", true, 404}, {"official", false, 200}, {"stale", false, 503},
	} {
		s.Social = mentionSocial{Social: s.Social, blocked: c.blocked}
		res := do(t, s, "POST", "/api/v1/me/community/verse", token, map[string]any{"action": "report", "post": c.post, "channel": "updates", "reason": 13, "body": "confidential"})
		if res.Code != c.code || strings.Contains(res.Body.String(), "confidential") || strings.Contains(res.Body.String(), "acct-") {
			t.Fatal(c, res.Code, res.Body.String())
		}
	}
	if writes.Load() != 3 {
		t.Fatal(writes.Load())
	}
}
