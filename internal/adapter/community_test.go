package adapter

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCommunityProfile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.RequestURI() != "/internal/switch/community-profile" || r.Header.Get("X-Internal-Key") != "fixture" {
			t.Error("unexpected request")
			return
		}
		b, _ := io.ReadAll(r.Body)
		if string(b) == "redirect" {
			http.Redirect(w, r, "/other", 307)
			return
		}
		if string(b) != "proof" {
			t.Error("wrong body")
		}
		io.WriteString(w, `{"account":"a","link":"b"}`)
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client(), BaseURL: srv.URL, Key: "fixture"}
	if a, b := c.CommunityProfile(context.Background(), "proof"); a != "a" || b != "b" {
		t.Fatal("valid response rejected")
	}
	if a, b := c.CommunityProfile(context.Background(), "redirect"); a != "" || b != "" {
		t.Fatal("redirect accepted")
	}
}
