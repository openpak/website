package main

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCommunityPreview(t *testing.T) {
	for _, mode := range []string{"preview", "private", "public"} {
		t.Run(mode, func(t *testing.T) { checkCommunityTransport(t, mode) })
	}
}

func checkCommunityTransport(t *testing.T, mode string) {
	const ip = "203.0.113.12"
	expiry := time.Now().Add(time.Hour).Format(time.RFC3339)
	socket := filepath.Join(t.TempDir(), "p")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	backend := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "community.openpak.org" || r.Header.Get("X-Forwarded-Proto") != "https" || (r.Header.Get("X-Forwarded-For") != ip && r.Header.Get("X-Forwarded-For") != "2001:db8::1") || r.Header.Get("CF-Connecting-IP") != "" {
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
	if mode != "preview" {
		allowed := ip
		if mode == "public" {
			allowed = ""
		}
		h = communityRoute(mode, allowed, "", "", socket)
	}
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
	for _, path := range []string{"/chat-lite/", "/chat-lite/chat.css", "/chat-lite/chat.js", "/chat-lite/handoff.js"} {
		r := req()
		r.URL.Path = path
		r.Method = "GET"
		check(h, r, 200)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Body.Len() == 0 || w.Body.Len() > 16000 || !strings.Contains(w.Header().Get("Content-Security-Policy"), "frame-ancestors") {
			t.Fatal(path)
		}
		r.Method = "POST"
		check(h, r, 405)
	}
	for _, method := range []string{"GET", "HEAD", "POST"} {
		r := req()
		r.Method = method
		r.URL.Path = "/install"
		r.URL.RawQuery = "next=https://other.invalid"
		if method == "POST" {
			check(h, r, 405)
			continue
		}
		check(h, r, 200)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		body := w.Body.String()
		if method == "HEAD" && body != "" {
			t.Fatal("HEAD returned content")
		}
		if method == "GET" {
			for _, fragment := range []string{`href="/manifest.json"`, `href="/app"`, "apple-touch-icon", "OpenPak Community"} {
				if !strings.Contains(body, fragment) {
					t.Fatalf("missing %s", fragment)
				}
			}
			if strings.Contains(body, "other.invalid") || w.Header().Get("Location") != "" {
				t.Fatal("unexpected install redirect")
			}
		}
		r.Host = "other.invalid"
		check(h, r, 410)
	}

	for _, method := range []string{"GET", "HEAD", "POST"} {
		r := req()
		r.Method = method
		r.URL.Path = "/.well-known/assetlinks.json"
		if method == "POST" {
			check(h, r, 405)
			continue
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		want := ""
		if method == "GET" {
			want = "[]\n"
		}
		if w.Code != 200 || w.Header().Get("Content-Type") != "application/json" || w.Body.String() != want {
			t.Fatal("unexpected Android domain association")
		}
		check(h, r, 200)
		r.Host = "other.invalid"
		check(h, r, 410)
	}
	for _, cfg := range [][4]string{
		{"", "", "", ""}, {"private", "", "", ""}, {"private", "127.0.0.1", "", ""},
		{"public", ip, "", ""}, {"private", ip, ip, expiry}, {"public", "", ip, ""},
		{"public", "", "", expiry}, {"PUBLIC", "", "", ""}, {"", ip, "", ""},
	} {
		check(communityRoute(cfg[0], cfg[1], cfg[2], cfg[3], socket), req(), 410)
	}
	duplicate := req()
	duplicate.Header.Add("CF-Connecting-IP", ip)
	check(h, duplicate, 410)
	direct := req()
	direct.RemoteAddr = ip + ":1234"
	check(h, direct, 410)
	second := req()
	second.Header.Set("CF-Connecting-IP", "2001:db8::1")
	second.Header.Set("X-Forwarded-For", "2001:db8::1")
	if mode == "public" {
		check(h, second, 200)
	} else {
		check(h, second, 410)
	}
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

func TestPersistentCommunityRecovery(t *testing.T) {
	const ip = "203.0.113.12"
	socket := filepath.Join(t.TempDir(), "http.sock")
	route := communityRoute("private", ip, "", "", socket)
	call := func(h http.Handler, want int) {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "/api/v1/test", strings.NewReader("sample"))
		r.RemoteAddr = "127.0.0.1:1234"
		r.Host = "community.openpak.org"
		r.Header.Set("X-Forwarded-For", ip)
		r.Header.Set("CF-Connecting-IP", ip)
		r.Header.Set("Authorization", "Bearer fixture")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
			t.Fatalf("got %d, want non-cacheable %d", w.Code, want)
		}
	}
	call(route, 503)
	for i := 0; i < 2; i++ {
		ln, err := net.Listen("unix", socket)
		if err != nil {
			t.Fatal(err)
		}
		backend := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, err := io.ReadAll(r.Body)
			if err != nil || r.Method != http.MethodPost || string(b) != "sample" || r.Header.Get("Authorization") != "Bearer fixture" {
				t.Error("request changed")
			}
			w.WriteHeader(http.StatusNoContent)
		})}
		go backend.Serve(ln)
		call(route, 204)
		call(communityRoute("", "", "", "", socket), 410)
		backend.Close()
		call(route, 503)
	}
}

func TestCommunitySlowUpload(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "upload")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	backend := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		body, err := io.ReadAll(r.Body)
		if err != nil || string(body) != "ab" {
			w.WriteHeader(400)
			return
		}
		w.WriteHeader(204)
	})}
	go backend.Serve(ln)
	defer backend.Close()
	s := httptest.NewUnstartedServer(communityRoute("public", "", "", "", socket))
	s.Config.ReadTimeout = 250 * time.Millisecond
	s.Config.WriteTimeout = 250 * time.Millisecond
	s.Start()
	defer s.Close()
	reader, writer := io.Pipe()
	defer writer.Close()
	req, err := http.NewRequest(http.MethodPut, s.URL+"/media/v1/relay/upload", reader)
	if err != nil {
		t.Fatal(err)
	}
	req.ContentLength = 2
	req.Host = "community.openpak.org"
	req.Header.Set("CF-Connecting-IP", "203.0.113.12")
	req.Header.Set("X-Forwarded-For", "203.0.113.12")
	go func() {
		defer writer.Close()
		if _, err := io.WriteString(writer, "a"); err != nil {
			return
		}
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			return
		}
		time.Sleep(500 * time.Millisecond)
		io.WriteString(writer, "b")
	}()
	client := s.Client()
	client.Timeout = 4 * time.Second
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 204 {
		t.Fatalf("upload status %d", resp.StatusCode)
	}
}
