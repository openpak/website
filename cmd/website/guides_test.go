package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestGuidesHandler(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "videos", "en"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(`{"count":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "videos", "en", "01.mp4"), []byte("0123456789abcdef"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "secret.env"), []byte("NOPE=1"), 0o644); err != nil {
		t.Fatal(err)
	}

	h := newGuidesHandler(dir)

	t.Run("serves manifest with short cache and cors", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/media/guides/manifest.json", nil)
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("got %d, want 200", rec.Code)
		}
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
			t.Fatalf("cors=%q", got)
		}
		if got := rec.Header().Get("Cache-Control"); got != "public, max-age=300" {
			t.Fatalf("cache=%q", got)
		}
		if got := rec.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
			t.Fatalf("ct=%q", got)
		}
	})

	t.Run("serves mp4 range request", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/media/guides/videos/en/01.mp4", nil)
		req.Header.Set("Range", "bytes=4-7")
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusPartialContent {
			t.Fatalf("got %d, want 206", rec.Code)
		}
		if rec.Body.String() != "4567" {
			t.Fatalf("body=%q", rec.Body.String())
		}
	})

	for _, bad := range []string{
		"/media/guides/",
		"/media/guides/videos/",
		"/media/guides/videos/en",
		"/media/guides/secret.env",
		"/media/guides/../manifest.json",
		"/media/guides/videos/../../etc/passwd",
		"/media/guides/missing.mp4",
	} {
		t.Run("rejects "+bad, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, bad, nil)
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusNotFound {
				t.Fatalf("path %s: got %d, want 404", bad, rec.Code)
			}
		})
	}
}
