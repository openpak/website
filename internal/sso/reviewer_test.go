package sso

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReviewerSocket(t *testing.T) {
	path := filepath.Join(t.TempDir(), "r")
	if err := os.Chmod(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	p := &Provider{client: Client{ID: "fluxer"}, subjectKey: []byte(strings.Repeat("x", 32))}
	subject := p.claims(Profile{ID: "account"})["sub"].(string)
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/review" || r.Method != "POST" || string(b) != subject || r.ContentLength != 43 {
			w.WriteHeader(403)
			return
		}
		w.WriteHeader(204)
	})}
	defer srv.Close()
	go srv.Serve(ln)
	eligible := true
	check := p.Reviewer(path, func(context.Context, string) (string, error) {
		if eligible {
			return "player", nil
		}
		return "", nil
	})
	ctx := context.Background()
	if !check(ctx, "account") || check(ctx, "different") {
		t.Fatal("wrong subject")
	}
	if err := os.Chmod(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if check(ctx, "account") {
		t.Fatal("insecure directory")
	}
	if err := os.Chmod(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	eligible = false
	if check(ctx, "account") {
		t.Fatal("lost eligibility")
	}
	eligible = true
	srv.Close()
	if check(ctx, "account") {
		t.Fatal("offline grant")
	}
}
