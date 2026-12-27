package main

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func TestCommunityPreview(t *testing.T) {
	const ip = "203.0.113.12"
	expiry := time.Now().Add(time.Hour).Format(time.RFC3339)
	socket := filepath.Join(t.TempDir(), "p")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	backend := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "community.openpak.org" || r.Header.Get("X-Forwarded-Proto") != "https" || r.Header.Get("X-Forwarded-For") != ip || r.Header.Get("CF-Connecting-IP") != "" {
			t.Error("wrong upstream routing")
		}
		if r.URL.Path == "/gateway" {
			conn, rw, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			defer conn.Close()
			fmt.Fprint(rw, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
			rw.Flush()
			io.CopyN(conn, rw, 4)
			return
		}
		w.Header().Set("Cache-Control", "public")
		io.Copy(w, r.Body)
	})}
	go backend.Serve(ln)
	defer backend.Close()
	h := communityPreview(ip, expiry, socket)
	req := func() *http.Request {
		r := httptest.NewRequest("GET", "/api/v1/instance", nil)
		r.Host = "community.openpak.org"
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("X-Forwarded-For", ip)
		r.Header.Set("CF-Connecting-IP", ip)
		return r
	}
	check := func(handler http.Handler, r *http.Request, code int) {
		t.Helper()
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("got %d want %d", w.Code, code)
		}
		if code == 200 && (w.Header().Get("Cache-Control") != "private, no-store" || w.Header().Get("Cloudflare-CDN-Cache-Control") != "no-store") {
			t.Fatal("cacheable")
		}
	}
	check(h, req(), 200)
	for _, bad := range []string{"", "10.0.0.1", "0.0.0.0/0", "::1"} {
		check(communityPreview(bad, expiry, socket), req(), 410)
	}
	for _, bad := range []string{"", time.Now().Add(-time.Minute).Format(time.RFC3339), time.Now().Add(3 * time.Hour).Format(time.RFC3339)} {
		check(communityPreview(ip, bad, socket), req(), 410)
	}
	r := req()
	r.RemoteAddr = "203.0.113.15:8080"
	check(h, r, 410)
	r = req()
	r.Header.Add("X-Forwarded-For", "203.0.113.15")
	check(h, r, 410)
	r = req()
	r.Header.Del("CF-Connecting-IP")
	check(h, r, 410)
	r = req()
	r.Host = "openpak.org"
	check(h, r, 410)
	check(communityPreview(ip, expiry, socket+"missing"), req(), 503)
	front := httptest.NewServer(h)
	defer front.Close()
	conn, err := net.Dial("tcp", front.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(4 * time.Second))
	r = req()
	r.URL.Path = "/gateway"
	r.Header.Set("Connection", "Upgrade")
	r.Header.Set("Upgrade", "websocket")
	if err = r.Write(conn); err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(conn)
	response, err := http.ReadResponse(br, r)
	if err != nil || response.StatusCode != 101 {
		t.Fatalf("upgrade failed %v %v", response, err)
	}
	fmt.Fprint(conn, "ping")
	b := make([]byte, 4)
	if _, err = io.ReadFull(br, b); err != nil || string(b) != "ping" {
		t.Fatal("gateway traffic failed", err)
	}
}
