package pages

import (
	"context"
	"github.com/openpak/website/internal/store"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// Downloads read by family and console, oldest first; a console with nothing to download is left
// out, and a client with no published release is not offered.
func TestDownloadsByFamilyAndGeneration(t *testing.T) {
	s, _, _ := newTestServer(t)
	unreleased := []string{"azahar", "melonds", "berth", "wharf", "pier", "ds-patcher", "ps3-patcher"}
	s.ReleaseCheck = func(_ context.Context, url string) bool {
		for _, r := range unreleased {
			if strings.Contains(url, "/"+r+"/") {
				return false
			}
		}
		return true
	}
	body := get(t, s, "/downloads").Body.String()
	order := []string{`id="fam-nintendo"`, ">Wii</h3>", ">Wii U</h3>", ">3DS</h3>", ">Switch</h3>", `id="fam-openpak"`}
	last := -1
	for _, want := range order {
		i := strings.Index(body, want)
		if i < 0 || i < last {
			t.Fatalf("%s missing or out of order (at %d after %d)", want, i, last)
		}
		last = i
	}
	for _, gone := range []string{`id="fam-sony"`, `id="fam-microsoft"`, ">DS</h3>", "Azahar", "melonDS", "Wharf"} {
		if strings.Contains(body, gone) {
			t.Errorf("%q should be left out: nothing to download", gone)
		}
	}
	for _, icon := range []string{
		`/static/clients/patcher-switch.svg`,
		`/static/clients/patcher-wiiu.svg`,
		`/static/clients/patcher-3ds.svg`,
		`/static/clients/patcher-wii.svg`,
		`/static/clients/sd-tool.svg`,
		`/static/clients/companion.svg`,
		`/static/clients/community-app.svg`,
		`/static/clients/staff-app.svg`,
	} {
		if !strings.Contains(body, `src="`+icon+`?v=`) {
			t.Errorf("custom icon %s missing", icon)
		}
	}
	if !strings.Contains(body, "· OpenPak Switch Patcher · Switch") {
		t.Error("expected a distinct accessible download name for patchers")
	}
	for _, want := range []string{"OpenPak Companion", "OpenPak Community", "OpenPak Staff", "Coming soon"} {
		if !strings.Contains(body, want) {
			t.Errorf("app card %q missing", want)
		}
	}
	for _, link := range []string{"OpenPak SD Tool", "openpak/sd-tool/releases/latest\"", "https://docs.openpak.org/players/setup/sd-tool/", "Windows · macOS · Linux", "harbor/releases/latest", "quay/releases/latest", "marina/releases/latest", "switch-patcher/releases/latest", "openpak/app/releases/latest"} {
		if !strings.Contains(body, link) {
			t.Errorf("link %s missing", link)
		}
	}
	if !strings.Contains(body, `id="fam-community"`) {
		t.Error("community downloads section missing")
	}
	for _, want := range []string{
		"LemoNX",
		"https://codeberg.org/ltchipotle/LemoNX.Binaries/releases",
		"https://ltchipotle.codeberg.page/LemoNX.Binaries/",
		"/static/clients/lemonx.png",
		"by ltchipotle",
		"Ryujinx-OpenPak",
		"https://github.com/KKiiya/Ryujinx-OpenPak/releases/latest",
		"https://github.com/KKiiya/Ryujinx-OpenPak",
		"/static/clients/ryujinx-openpak.png",
		"by KKiiya",
		"Eden Harbor",
		"https://github.com/shulinbao/eden-harbor/releases/latest",
		"https://github.com/shulinbao/eden-harbor",
		"/static/clients/eden-harbor.png",
		"by shulinbao",
		"OpenPak HOME",
		"https://github.com/tiderunner/OpenPak-Home/releases/latest",
		"https://github.com/tiderunner/OpenPak-Home",
		"/static/clients/openpak-home.jpg",
		"by tiderunner",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("community download %q missing", want)
		}
	}
}

func TestDownloadsWithoutAReleaseCheckOfferEverything(t *testing.T) {
	s, _, _ := newTestServer(t)
	body := get(t, s, "/downloads").Body.String()
	for _, want := range []string{"Azahar", "melonDS", `id="fam-microsoft"`, `id="fam-sony"`, "Original Xbox"} {
		if !strings.Contains(body, want) {
			t.Errorf("%q missing", want)
		}
	}
}

// TestWriteDownloadsPreview renders /downloads as it stands today (clients without a release left
// out) for a human to look at. Runs only when PREVIEW_DIR is set.
func TestWriteDownloadsPreview(t *testing.T) {
	dir := os.Getenv("PREVIEW_DIR")
	if dir == "" {
		t.Skip("set PREVIEW_DIR")
	}
	t.Chdir("../..")
	s, _, db := newTestServer(t)
	var feats []store.Request
	for c, st := range map[string]string{"Switch": "live", "Wii U": "beta", "3DS": "beta", "Wii": "beta", "DS": "beta", "Xbox 360": "live", "Xbox": "in-development", "PS3": "in-development"} {
		feats = append(feats, store.Request{Kind: "feature", Name: c + " online", Console: c, Status: st})
	}
	_ = db.SeedRequests(context.Background(), feats)
	s.ReleaseCheck = func(_ context.Context, url string) bool {
		for _, r := range []string{"azahar", "melonds", "berth", "wharf", "pier", "ds-patcher", "ps3-patcher"} {
			if strings.Contains(url, "/"+r+"/") {
				return false
			}
		}
		return true
	}
	write(t, dir, "downloads", get(t, s, "/downloads").Body.String())
}

func TestSetupGuideLinks(t *testing.T) {
	s, _, _ := newTestServer(t)
	const base = "https://docs.openpak.org/players/"
	home := get(t, s, "/").Body.String()
	for _, path := range []string{"setup/first-session/", "setup/"} {
		if !strings.Contains(home, `href="`+base+path+`"`) {
			t.Errorf("missing homepage link %s", path)
		}
	}
	s.ReleaseCheck = func(context.Context, string) bool { return true }
	body := get(t, s, "/downloads").Body.String()
	for _, path := range []string{"setup/", "app/", "setup/switch/", "setup/3ds/", "setup/wiiu/", "setup/wii/", "setup/emulators/harbor/", "setup/emulators/quay/", "setup/emulators/marina/"} {
		if !strings.Contains(body, `href="`+base+path+`"`) {
			t.Errorf("missing download link %s", path)
		}
	}
}

type releaseTransport int

func (status releaseTransport) RoundTrip(*http.Request) (*http.Response, error) {
	if status == 0 {
		return nil, context.DeadlineExceeded
	}
	r := httptest.NewRecorder()
	r.WriteHeader(int(status))
	return r.Result(), nil
}

func TestDownloadReleaseFallback(t *testing.T) {
	for _, status := range []releaseTransport{0, 403, 429, 503, 200, 404} {
		check := githubReleaseCheck(&http.Client{Transport: status})
		for _, tc := range []struct {
			repo  string
			known bool
		}{{"harbor", true}, {"ds-patcher", true}, {"app", true}, {"melonds", false}, {"pier", false}, {"wharf", false}, {"azahar", false}, {"berth", false}} {
			url := "https://github.com/openpak/" + tc.repo + "/releases/latest"
			want := status == 200 || status != 404 && tc.known
			if got := check(context.Background(), url); got != want {
				t.Errorf("%s status %d: got %v, want %v", tc.repo, status, got, want)
			}
		}
	}
}
