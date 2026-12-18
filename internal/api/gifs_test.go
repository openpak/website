package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/openpak/website/internal/chat"
)

func TestCommunityGifsUnconfiguredAndSearch(t *testing.T) {
	s, _, _ := newTestAPI(t)
	tok := mintFor(t, s, "a@x.test", "password-A-1")
	s.Chat = &chat.Client{CommunityEligible: func(context.Context, string) bool { return true }}

	t.Setenv("KLIPY_API_KEY", "")
	rec := do(t, s, http.MethodGet, "/api/v1/me/community/gifs", tok, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("unconfigured status: %d %s", rec.Code, rec.Body.String())
	}
	var uncfg struct {
		Configured bool      `json:"configured"`
		Items      []GifItem `json:"items"`
		NextPage   int       `json:"next_page"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &uncfg); err != nil || uncfg.Configured || len(uncfg.Items) != 0 || uncfg.NextPage != 0 {
		t.Fatalf("unexpected unconfigured body: %s err=%v", rec.Body.String(), err)
	}

	var gotPath string
	var gotQuery string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"result": true,
			"data": {
				"has_next": true,
				"data": [{
					"id": 42,
					"slug": "mario-wave",
					"title": "Mario Wave",
					"file": {
						"sm": {
							"webp": {"url": "https://static.klipy.com/sm/wave.webp", "width": 200, "height": 150, "size": 50000},
							"gif": {"url": "https://static.klipy.com/sm/wave.gif", "width": 200, "height": 150, "size": 120000}
						},
						"md": {
							"gif": {"url": "https://static.klipy.com/md/wave.gif", "width": 400, "height": 300, "size": 800000}
						}
					}
				}, {
					"id": 99,
					"slug": "evil-host",
					"title": "Bad",
					"file": {
						"md": {
							"gif": {"url": "https://evil.example/bad.gif", "width": 100, "height": 100, "size": 100}
						}
					}
				}]
			}
		}`))
	}))
	defer upstream.Close()

	// Test allowlist rejection with default base URL semantics by calling with mocked base.
	t.Setenv("KLIPY_API_KEY", "test-klipy-key")
	t.Setenv("KLIPY_API_BASE", upstream.URL)
	gifCacheMu.Lock()
	gifCache = map[string]gifCacheEntry{}
	gifCacheMu.Unlock()

	rec = do(t, s, http.MethodGet, "/api/v1/me/community/gifs?q=mario&page=2", tok, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("search status: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(gotPath, "/api/v1/test-klipy-key/gifs/search") || !strings.Contains(gotQuery, "q=mario") || !strings.Contains(gotQuery, "page=2") {
		t.Fatalf("unexpected upstream request: path=%q query=%q", gotPath, gotQuery)
	}
	var out struct {
		Configured bool      `json:"configured"`
		NextPage   int       `json:"next_page"`
		Items      []GifItem `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !out.Configured || out.NextPage != 3 || len(out.Items) < 1 {
		t.Fatalf("unexpected search response: %+v", out)
	}
	item := out.Items[0]
	if !strings.HasPrefix(item.PreviewURL, "/api/v1/community/gif-media?u=") || !strings.HasPrefix(item.GifURL, "/api/v1/community/gif-media?u=") {
		t.Fatalf("expected signed proxy URLs, got %+v", item)
	}
}

func TestCommunityGifMediaValidation(t *testing.T) {
	s, _, _ := newTestAPI(t)
	t.Setenv("KLIPY_API_KEY", "test-klipy-key")

	// Reject bad signature.
	rec := do(t, s, http.MethodGet, "/api/v1/community/gif-media?u=abc&sig="+strings.Repeat("0", 64), "", nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for bad sig, got %d", rec.Code)
	}

	// Reject valid signature pointing to non-klipy host.
	badEnc := base64.RawURLEncoding.EncodeToString([]byte("https://evil.example/x.gif"))
	mac := hmac.New(sha256.New, s.gifSigningKey())
	mac.Write([]byte(badEnc))
	badSig := hex.EncodeToString(mac.Sum(nil))
	rec = do(t, s, http.MethodGet, "/api/v1/community/gif-media?u="+badEnc+"&sig="+badSig, "", nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for disallowed host, got %d", rec.Code)
	}

	// Check content-type sniffing helper.
	if ct, ok := gifMediaContentType([]byte("GIF89a\x01\x00\x01\x00")); !ok || ct != "image/gif" {
		t.Fatalf("expected image/gif, got %q %v", ct, ok)
	}
	if ct, ok := gifMediaContentType([]byte("RIFF\x12\x34\x56\x78WEBP")); !ok || ct != "image/webp" {
		t.Fatalf("expected image/webp, got %q %v", ct, ok)
	}
	if _, ok := gifMediaContentType([]byte("<html>nope</html>")); ok {
		t.Fatal("expected html to be rejected")
	}
	if !isAllowedKlipyMediaURL("https://static.klipy.com/a/b.gif") || isAllowedKlipyMediaURL("http://static.klipy.com/a/b.gif") || isAllowedKlipyMediaURL("https://klipy.com.evil.test/a.gif") || isAllowedKlipyMediaURL("https://static.klipy.com:8443/a.gif") {
		t.Fatal("isAllowedKlipyMediaURL failed boundary checks")
	}
}
