package pages

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestLandingRegisteredAccounts(t *testing.T) {
	s, _, _ := newTestServer(t)

	// Unconfigured: omitted from the hero.
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "Registered accounts") {
		t.Fatalf("unexpected registered accounts when unconfigured: %d", rec.Code)
	}

	// Configured: rendered with thousands separators and cached across hits.
	var calls atomic.Int32
	s.AccountCount = func(context.Context) (int, error) {
		calls.Add(1)
		return 12345, nil
	}
	for range 3 {
		rec = httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		body := rec.Body.String()
		if rec.Code != http.StatusOK || !strings.Contains(body, "<b>12,345</b> Registered accounts") {
			t.Fatalf("expected formatted registered accounts count, got status %d", rec.Code)
		}
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("expected cached account count (1 call), got %d", got)
	}

	// Expired cache with transient error keeps the last known count.
	s.accountCount.mu.Lock()
	s.accountCount.at = time.Now().Add(-accountCountTTL - time.Second)
	s.accountCount.mu.Unlock()
	s.AccountCount = func(context.Context) (int, error) {
		return 0, errors.New("core unavailable")
	}
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<b>12,345</b> Registered accounts") {
		t.Fatalf("expected stale count fallback on transient error, got status %d", rec.Code)
	}
}

func TestFormatInt(t *testing.T) {
	cases := []struct {
		in   int
		want string
	}{
		{0, "0"},
		{7, "7"},
		{999, "999"},
		{1000, "1,000"},
		{12345, "12,345"},
		{1234567, "1,234,567"},
	}
	for _, tc := range cases {
		if got := formatInt(tc.in); got != tc.want {
			t.Errorf("formatInt(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
