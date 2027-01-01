package pages

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/openpak/website/internal/i18n"
	"github.com/openpak/website/internal/store"
)

func TestSitesDirectory(t *testing.T) {
	s, _, db := newTestServer(t)
	_ = db.SeedRequests(context.Background(), []store.Request{
		{Kind: "title", Name: "Splatoon", Console: "Wii U", Status: "beta"},
		{Kind: "title", Name: "Splatoon 3", Console: "Switch", Status: "beta"},
		{Kind: "title", Name: "Super Mario Maker 2", Console: "Switch", Status: "beta"},
		{Kind: "title", Name: "Super Smash Bros. Ultimate", Console: "Switch", Status: "beta"},
		{Kind: "title", Name: "Animal Crossing: New Horizons", Console: "Switch", Status: "beta"},
		{Kind: "title", Name: "DOOM + DOOM II", Console: "Switch", Status: "live"},
	})
	get := func(path string) string {
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d", path, w.Code)
		}
		return w.Body.String()
	}
	page := get("/sites")
	for _, want := range []string{"https://splat.openpak.org", "https://kart.openpak.org", "https://maker.openpak.org", "https://smash.openpak.org", "https://crossing.openpak.org", "https://doom.openpak.org", "https://verse.openpak.org",
		"/static/sites/opensplat.webp", "/static/sites/opensmash.webp", "/static/sites/opencrossing.webp", "/static/sites/opendoom.webp", `href="/sites"`} {
		if !strings.Contains(page, want) {
			t.Errorf("/sites lacks %q", want)
		}
	}
	for _, bad := range []string{"sites.", "opensplat.openpak", "openkart.openpak", "openmaker.openpak", "openverse.openpak", "pretendo"} {
		if strings.Contains(strings.ToLower(page), bad) {
			t.Errorf("/sites contains %q", bad)
		}
	}
	titles := get("/titles")
	if got := strings.Count(titles, "Open OpenSplat"); got != 2 {
		t.Errorf("Splatoon (Wii U) and Splatoon 3 (Switch) should have two OpenSplat buttons, got %d", got)
	}
	if got := strings.Count(titles, "Open OpenMaker"); got != 1 {
		t.Errorf("Super Mario Maker 2 should have one OpenMaker button, got %d", got)
	}
	if got := strings.Count(titles, "Open OpenSmash"); got != 1 {
		t.Errorf("Super Smash Bros. Ultimate should have one OpenSmash button, got %d", got)
	}
	if got := strings.Count(titles, "Open OpenCrossing"); got != 1 {
		t.Errorf("Animal Crossing: New Horizons should have one OpenCrossing button, got %d", got)
	}
	if got := strings.Count(titles, "Open OpenDoom"); got != 1 {
		t.Errorf("DOOM + DOOM II should have one OpenDoom button, got %d", got)
	}
}

func TestCommunityDirectoryAndFeature(t *testing.T) {
	s, _, db := newTestServer(t)
	if _, err := db.CreateRequest(context.Background(), store.Request{
		Kind: "feature", Name: "OpenPak Community", Category: "Core service",
		Console: "Website", Backend: "fluxer", Status: "alpha",
	}, "test"); err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	page := func(path, lang string) string {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.Header.Set("Accept-Language", lang)
		h.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("%s (%s) returned %d", path, lang, w.Code)
		}
		return w.Body.String()
	}
	for _, lang := range i18n.Supported() {
		body := page("/sites", lang)
		for _, want := range []string{
			`href="https://docs.openpak.org/players/account/#sign-in-to-openpak-community" rel="noopener" aria-label="OpenPak Community"`,
			`/static/sites/community.webp`, `href="https://discord.gg/`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("/sites (%s) missing %q", lang, want)
			}
		}
		if strings.Contains(body, "Fluxer") {
			t.Errorf("/sites (%s) must not mention retired Fluxer name", lang)
		}
		if strings.Contains(body, "sites.community.") {
			t.Errorf("/sites (%s) has untranslated Community copy", lang)
		}
	}
	features := page("/features", "en")
	if !strings.Contains(features, `data-name="OpenPak Community" data-console="Core services" data-status="alpha"`) ||
		!strings.Contains(features, `href="#i-chat"`) {
		t.Error("Community should appear under Core services with alpha status and a chat icon")
	}
}

func TestSiteFor(t *testing.T) {
	for _, c := range []struct{ name, console, want string }{
		{"Splatoon", "Wii U", "opensplat"}, {"Mario Kart 8", "Wii U", "openkart"},
		{"Super Mario Maker", "Wii U", "openmaker"}, {"Super Mario Maker", "3DS", "openmaker"},
		{"Super Mario Maker 2", "Switch", "openmaker"}, {"Super Smash Bros. Ultimate", "Switch", "opensmash"}, {"Animal Crossing: New Horizons", "Switch", "opencrossing"}, {"DOOM + DOOM II", "Switch", "opendoom"}, {"Splatoon 2", "Switch", "opensplat"}, {"Splatoon 3", "Switch", "opensplat"}, {"Mario Kart 8 Deluxe", "Switch", "openkart"},
		{"Mario Kart 7", "3DS", "openkart"}, {"Mario Kart Wii", "Wii", "openkart"}, {"Mario Kart DS", "DS", ""},
	} {
		got := ""
		if o := siteFor(c.name, c.console); o != nil {
			got = o.Key
		}
		if got != c.want {
			t.Errorf("siteFor(%q, %q) = %q, want %q", c.name, c.console, got, c.want)
		}
	}
}

func TestSitesPartnerIntegrations(t *testing.T) {
	s, _, _ := newTestServer(t)
	get := func(lang string) string {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sites", nil)
		r.Header.Set("Accept-Language", lang)
		s.Handler().ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("/sites (%s): %d", lang, w.Code)
		}
		return w.Body.String()
	}

	// Hidden when FriendMii integration is not configured.
	unconfigured := get("en")
	if strings.Contains(unconfigured, "friendmii.cc") || strings.Contains(unconfigured, `id="partners-h"`) {
		t.Fatalf("/sites should hide Integrations when no partners are configured")
	}

	// Shown with clear separation and localized copy across all locales when configured.
	s.FriendMii = newTestFriendMii(t)
	for _, lang := range i18n.Supported() {
		body := get(lang)
		for _, want := range []string{
			`id="partners-h"`,
			`href="https://friendmii.cc" rel="noopener"`,
			`href="/account#friendmii"`,
			`/static/sites/friendmii.webp`,
			`friendmii.cc`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("/sites (%s) missing %q", lang, want)
			}
		}
		if strings.Contains(body, "sites.partners.") {
			t.Errorf("/sites (%s) has untranslated partner copy", lang)
		}
	}
}
