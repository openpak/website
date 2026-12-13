package pages

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/openpak/website/internal/accounts"
	"github.com/openpak/website/internal/saves"
)

// The saves page against a stub of the service: the list renders with the allowance, a
// storage form submission reaches the service as JSON for the signed-in account, and the
// service's refusal comes back to the player in its own words.
func TestSavesPage(t *testing.T) {
	s, fc, _ := newTestServer(t)
	emailA, _ := seedTwoAccounts(fc)
	var gotPut string
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Internal-Key") != "k" {
			w.WriteHeader(401)
			return
		}
		switch {
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/saves"):
			w.Write([]byte(`{"saves":[{"platform":"citron","title_id":"0100abcd","versions":[{"id":7,"number":2,"conflict":true,"size":2048,"backend":"local","parts":1,"created_at":"2026-09-10T10:00:00Z"}]}],"usage":{"allowance_used":2048,"allowance":268435456,"total":2048}}`))
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/storage"):
			w.Write([]byte(`{"connected":false,"usage":{"allowance_used":2048,"allowance":268435456,"total":2048}}`))
		case r.Method == "PUT" && strings.HasSuffix(r.URL.Path, "/storage"):
			gotPut = r.URL.Path
			w.WriteHeader(422)
			w.Write([]byte(`{"error":"storage_test_failed","detail":"write: access denied"}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer stub.Close()
	s.Saves = saves.New(stub.URL, "k")

	rec := login(t, s, emailA, "password-A-1")
	page := authedRequest(s, rec, http.MethodGet, "/account/saves", nil)
	if page.Code != 200 {
		t.Fatalf("saves page: %d", page.Code)
	}
	body := page.Body.String()
	for _, want := range []string{"0100abcd", "Version 2", "Conflict", "2 kB", "256.0 MB", `value="7"`, `formaction="/account/saves/download"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("saves page lacks %q", want)
		}
	}

	form := url.Values{"endpoint": {"https://s3.example"}, "bucket": {"b"}, "access_key": {"a"}, "secret_key": {"s"}, "path_style": {"on"}}
	post := authedRequest(s, rec, http.MethodPost, "/account/saves/storage", &form)
	if post.Code != http.StatusSeeOther || !strings.Contains(post.Header().Get("Location"), "storage-failed") || !strings.Contains(post.Header().Get("Location"), "access+denied") {
		t.Fatalf("storage failure not relayed: %d %s", post.Code, post.Header().Get("Location"))
	}
	if !strings.HasSuffix(gotPut, "/internal/accounts/acct-a@x.test/storage") {
		t.Fatalf("storage settings went to %q, not the signed-in account", gotPut)
	}
}

// Managing backups: the page lists date, size and console without a device id, deleting is
// two steps (a confirmation page, then a POST that says confirm=yes), and a delete for the
// whole title goes to the service for the signed-in account only.
func TestSavesManageAndDelete(t *testing.T) {
	s, fc, _ := newTestServer(t)
	emailA, _ := seedTwoAccounts(fc)
	var calls []string
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/saves"):
			w.Write([]byte(`{"saves":[{"platform":"switch","title_id":"0100abcd","versions":[{"id":7,"number":2,"size":2048,"console":"Harbor","backend":"local","parts":2,"created_at":"2026-09-10T10:00:00Z"},{"id":6,"number":1,"size":1024,"console":"Switch","backend":"local","parts":2,"created_at":"2026-09-09T10:00:00Z"}]}],"usage":{"allowance_used":3072,"allowance":268435456,"total":3072}}`))
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/storage"):
			w.Write([]byte(`{"connected":false,"usage":{}}`))
		case r.Method == "DELETE":
			calls = append(calls, r.Method+" "+r.URL.Path)
			if strings.Contains(r.URL.Path, "/saves/") {
				w.Write([]byte(`{"deleted":2}`))
				return
			}
			w.WriteHeader(204)
		default:
			w.WriteHeader(404)
		}
	}))
	defer stub.Close()
	s.Saves = saves.New(stub.URL, "k")
	rec := login(t, s, emailA, "password-A-1")

	page := authedRequest(s, rec, http.MethodGet, "/account/saves/manage?platform=switch&title=0100abcd", nil)
	body := page.Body.String()
	if page.Code != 200 {
		t.Fatalf("manage: %d", page.Code)
	}
	for _, want := range []string{"2026-09-10", "2 kB", "Harbor", "1 kB", "Switch", "/account/saves/delete?version=7", "Delete all backups"} {
		if !strings.Contains(body, want) {
			t.Fatalf("manage page lacks %q", want)
		}
	}

	// A delete POST without confirm=yes deletes nothing and sends the player to the question.
	form := url.Values{"version": {"7"}}
	post := authedRequest(s, rec, http.MethodPost, "/account/saves/delete", &form)
	if post.Code != http.StatusSeeOther || post.Header().Get("Location") != "/account/saves/delete?version=7" || len(calls) != 0 {
		t.Fatalf("unconfirmed delete: %d %s %v", post.Code, post.Header().Get("Location"), calls)
	}
	q := authedRequest(s, rec, http.MethodGet, "/account/saves/delete?version=7", nil)
	if q.Code != 200 || !strings.Contains(q.Body.String(), "Delete this backup?") || !strings.Contains(q.Body.String(), `name="confirm" value="yes"`) {
		t.Fatalf("confirmation page: %d", q.Code)
	}
	form = url.Values{"version": {"7"}, "confirm": {"yes"}}
	post = authedRequest(s, rec, http.MethodPost, "/account/saves/delete", &form)
	if post.Code != http.StatusSeeOther || len(calls) != 1 || !strings.HasSuffix(calls[0], "/internal/accounts/acct-a@x.test/versions/7") {
		t.Fatalf("confirmed delete: %d %v", post.Code, calls)
	}

	// Every backup of a title: same two steps.
	form = url.Values{"platform": {"switch"}, "title": {"0100abcd"}}
	post = authedRequest(s, rec, http.MethodPost, "/account/saves/delete-title", &form)
	if post.Code != http.StatusSeeOther || len(calls) != 1 || !strings.HasPrefix(post.Header().Get("Location"), "/account/saves/delete?platform=switch") {
		t.Fatalf("unconfirmed title delete: %d %s %v", post.Code, post.Header().Get("Location"), calls)
	}
	q = authedRequest(s, rec, http.MethodGet, "/account/saves/delete?platform=switch&title=0100abcd", nil)
	if q.Code != 200 || !strings.Contains(q.Body.String(), "Delete all backups of this game?") {
		t.Fatalf("title confirmation page: %d", q.Code)
	}
	form = url.Values{"platform": {"switch"}, "title": {"0100abcd"}, "confirm": {"yes"}}
	post = authedRequest(s, rec, http.MethodPost, "/account/saves/delete-title", &form)
	if post.Code != http.StatusSeeOther || len(calls) != 2 || !strings.HasSuffix(calls[1], "/internal/accounts/acct-a@x.test/saves/switch/0100abcd") {
		t.Fatalf("confirmed title delete: %d %v", post.Code, calls)
	}

	// No session, no deletion; a POST without the CSRF token is refused.
	anon := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/account/saves/delete-title", strings.NewReader("platform=switch&title=0100abcd&confirm=yes"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	s.Handler().ServeHTTP(anon, req)
	if anon.Code == http.StatusSeeOther && !strings.Contains(anon.Header().Get("Location"), "login") || len(calls) != 2 {
		t.Fatalf("anonymous delete: %d %s %v", anon.Code, anon.Header().Get("Location"), calls)
	}
	noCSRF := httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/account/saves/delete-title", strings.NewReader("platform=switch&title=0100abcd&confirm=yes"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range rec.Result().Cookies() {
		req.AddCookie(c)
	}
	s.Handler().ServeHTTP(noCSRF, req)
	if noCSRF.Code != http.StatusForbidden || len(calls) != 2 {
		t.Fatalf("delete without CSRF: %d %v", noCSRF.Code, calls)
	}
}

// A PS3 save reads as its game, from the catalogue entry of the product code its directory starts
// with, and as the PS3 console; an unknown code shows the directory, not "ps3:".
func TestPS3SaveTitle(t *testing.T) {
	SaveCatalogue = func(context.Context) map[string]string { return map[string]string{"BLUS30443": "Demon's Souls"} }
	catData = nil
	defer func() { SaveCatalogue, catData = nil, nil }()
	if n, icon := SaveTitle(context.Background(), "ps3", "ps3:BLUS30443-AUTOSAVE"); n != "Demon's Souls" || icon {
		t.Fatalf("catalogue: %q %v", n, icon)
	}
	if n, _ := SaveTitle(context.Background(), "ps3", "ps3:BLES99999DATA00"); n != "BLES99999DATA00" {
		t.Fatalf("unknown: %q", n)
	}
	if c := platformConsole("ps3"); c != "PS3" || consoleSlug(c) != "ps3" {
		t.Fatalf("console %q", c)
	}
}

// TestWritePreviewSaves renders the saves page with a Switch, a known PS3 and an unknown PS3 save,
// for looking at: only when PREVIEW_DIR is set.
//
//	PREVIEW_DIR=$PWD/.preview GOWORK=off go test ./internal/pages -run PreviewSaves
func TestWritePreviewSaves(t *testing.T) {
	dir := os.Getenv("PREVIEW_DIR")
	if dir == "" {
		t.Skip("set PREVIEW_DIR to write the page previews")
	}
	SaveCatalogue = func(context.Context) map[string]string { return map[string]string{"BLUS30443": "Demon's Souls"} }
	catData = nil
	defer func() { SaveCatalogue, catData = nil, nil }()
	s, fc, _ := newTestServer(t)
	emailA, _ := seedTwoAccounts(fc)
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/saves"):
			v := `"versions":[{"id":7,"number":1,"size":2048000,"backend":"local","parts":1,"console":"PS3","created_at":"2026-11-01T10:00:00Z"}]`
			w.Write([]byte(`{"saves":[{"platform":"ps3","title_id":"ps3:BLUS30443-AUTOSAVE",` + v + `},{"platform":"ps3","title_id":"ps3:BLES99999DATA00",` + v + `},{"platform":"wii","title_id":"RMCP01",` + v + `}],"usage":{"allowance_used":6144000,"allowance":268435456,"total":6144000}}`))
		case strings.HasSuffix(r.URL.Path, "/storage"):
			w.Write([]byte(`{"connected":false}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer stub.Close()
	s.Saves = saves.New(stub.URL, "k")
	rec := login(t, s, emailA, "password-A-1")
	page := authedRequest(s, rec, http.MethodGet, "/account/saves", nil)
	if page.Code != 200 {
		t.Fatalf("saves page: %d", page.Code)
	}
	WritePreviewFile(t, dir, "saves", page.Body.String())
}

// When only Google Drive is offered, S3/WebDAV forms and presets stay hidden, /account prompts
// unconnected users about the 25 MB limit, /verify sends new accounts to /account/saves on sign-in,
// and an OAuth connect that starts moving existing saves redirects with storage-saved-moving.
func TestSavesGoogleDriveOnboardingAndAutoMove(t *testing.T) {
	s, fc, _ := newTestServer(t)
	emailA, _ := seedTwoAccounts(fc)
	connected := false
	moveState := ""
	var lastOAuthBody string
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "GET" && r.URL.Path == "/internal/storage/kinds":
			w.Write([]byte(`{"gdrive":true,"onedrive":true,"dropbox":true,"pcloud":true,"nextcloud":true,"s3":false,"webdav":false}`))
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/saves"):
			w.Write([]byte(`{"saves":[],"usage":{"allowance_used":2048,"allowance":26214400,"total":2048}}`))
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/storage"):
			if connected {
				w.Write([]byte(`{"connected":true,"kind":"pcloud","account":"p@example.com","move_state":"` + moveState + `","usage":{"allowance_used":2048,"allowance":26214400}}`))
				return
			}
			w.Write([]byte(`{"connected":false,"usage":{"allowance_used":2048,"allowance":26214400}}`))
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/storage/oauth"):
			raw, _ := io.ReadAll(r.Body)
			lastOAuthBody = string(raw)
			connected = true
			moveState = "moving"
			w.Write([]byte(`{"storage":{"connected":true,"kind":"pcloud","account":"p@example.com","move_state":"moving"}}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer stub.Close()
	s.Saves = saves.New(stub.URL, "k")

	// /account prompts unconnected accounts with the 25.0 MB limit and automated drive CTAs.
	rec := login(t, s, emailA, "password-A-1")
	acctPage := authedRequest(s, rec, http.MethodGet, "/account", nil)
	if acctPage.Code != 200 {
		t.Fatalf("account page: %d", acctPage.Code)
	}
	for _, want := range []string{"25.0 MB", "/account/saves/storage/oauth/gdrive/start", "/account/saves/storage/oauth/onedrive/start", "/account/saves/storage/oauth/dropbox/start", "/account/saves/storage/oauth/pcloud/start", "/account/saves#nextcloud"} {
		if !strings.Contains(acctPage.Body.String(), want) {
			t.Fatalf("account page missing %q", want)
		}
	}

	// /account/saves shows all automated drives and hides S3/WebDAV forms and presets.
	savesPage := authedRequest(s, rec, http.MethodGet, "/account/saves", nil)
	if savesPage.Code != 200 {
		t.Fatalf("saves page: %d", savesPage.Code)
	}
	body := savesPage.Body.String()
	for _, want := range []string{"Use Google Drive", "Use OneDrive", "Use Dropbox", "Use pCloud", "Use Nextcloud", "25.0 MB"} {
		if !strings.Contains(body, want) {
			t.Fatalf("saves page missing %q", want)
		}
	}
	for _, hidden := range []string{"Cloudflare R2", "S3-compatible bucket", "WebDAV (Nextcloud"} {
		if strings.Contains(body, hidden) {
			t.Fatalf("saves page should hide %q when s3/webdav are disabled", hidden)
		}
	}

	// OAuth callback forwards pCloud locationid and redirects to storage-saved-moving when moving.
	state := accounts.StorageOAuthState(s.Sessions, "acct-a@x.test")
	cb := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/account/saves/storage/oauth/pcloud/callback?code=abc&locationid=2&state="+url.QueryEscape(state), nil)
	s.Handler().ServeHTTP(cb, req)
	if cb.Code != http.StatusSeeOther || cb.Header().Get("Location") != "/account/saves?m=storage-saved-moving" {
		t.Fatalf("oauth callback: %d %q", cb.Code, cb.Header().Get("Location"))
	}
	if !strings.Contains(lastOAuthBody, `"location":"2"`) {
		t.Fatalf("oauth callback did not forward pcloud locationid: %s", lastOAuthBody)
	}

	// Once connected, /account hides the prompt and /account/saves marks the active move for auto-refresh.
	acctAfter := authedRequest(s, rec, http.MethodGet, "/account", nil)
	if strings.Contains(acctAfter.Body.String(), "saves-setup-h") {
		t.Fatalf("account page should hide saves setup prompt once connected")
	}
	savesAfter := authedRequest(s, rec, http.MethodGet, "/account/saves", nil)
	if !strings.Contains(savesAfter.Body.String(), `data-moving="1"`) {
		t.Fatalf("saves page missing data-moving attribute while move is active")
	}

	// Once the move finishes, /account/saves hides the currently connected drive (pcloud) and only offers switching to other drives.
	moveState = "done: 2 versions"
	savesIdle := authedRequest(s, rec, http.MethodGet, "/account/saves", nil)
	idleBody := savesIdle.Body.String()
	if strings.Contains(idleBody, "/account/saves/storage/oauth/pcloud/start") {
		t.Fatalf("saves page should not offer reconnecting the already-connected pcloud drive")
	}
	for _, want := range []string{"/account/saves/storage/oauth/gdrive/start", "/account/saves/storage/oauth/dropbox/start", "data-nc-toggle"} {
		if !strings.Contains(idleBody, want) {
			t.Fatalf("saves page should still offer switching to %q", want)
		}
	}

	// /verify sends newly verified accounts through /login?next=%2Faccount%2Fsaves, and linkNext admits it.
	if got := linkNext("/account/saves"); got != "/account/saves" {
		t.Fatalf("linkNext(/account/saves) = %q", got)
	}
	ver := httptest.NewRecorder()
	s.Handler().ServeHTTP(ver, httptest.NewRequest(http.MethodGet, "/verify?token=ok", nil))
	if ver.Code != 200 || !strings.Contains(ver.Body.String(), "/login?next=%2Faccount%2Fsaves") {
		t.Fatalf("verify page: %d %s", ver.Code, ver.Body.String())
	}
}

func TestSavesNextcloudLoginFlow(t *testing.T) {
	s, fc, _ := newTestServer(t)
	emailA, _ := seedTwoAccounts(fc)
	ready := false
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/storage/nextcloud/start"):
			w.Write([]byte(`{"login_url":"https://cloud.example.org/index.php/login/v2/flow/xyz","flow_token":"tok123"}`))
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/storage/nextcloud/poll"):
			if !ready {
				w.WriteHeader(http.StatusAccepted)
				w.Write([]byte(`{"status":"pending"}`))
				return
			}
			w.Write([]byte(`{"storage":{"connected":true,"kind":"nextcloud","url":"https://cloud.example.org/remote.php/dav/files/alice/OpenPak","username":"alice","move_state":"moving"}}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer stub.Close()
	s.Saves = saves.New(stub.URL, "k")

	rec := login(t, s, emailA, "password-A-1")
	startForm := url.Values{"server": {"https://cloud.example.org"}}
	start := authedRequest(s, rec, http.MethodPost, "/account/saves/storage/nextcloud/start", &startForm)
	if start.Code != 200 || !strings.Contains(start.Body.String(), "https://cloud.example.org/index.php/login/v2/flow/xyz") || !strings.Contains(start.Body.String(), `data-nc-poll="1"`) {
		t.Fatalf("nextcloud start: %d %s", start.Code, start.Body.String())
	}

	pollForm := url.Values{"flow_token": {"tok123"}}
	pending := authedRequest(s, rec, http.MethodPost, "/account/saves/storage/nextcloud/poll", &pollForm)
	if pending.Code != 200 || !strings.Contains(pending.Body.String(), `"pending"`) {
		t.Fatalf("nextcloud pending poll: %d %s", pending.Code, pending.Body.String())
	}

	ready = true
	done := authedRequest(s, rec, http.MethodPost, "/account/saves/storage/nextcloud/poll", &pollForm)
	if done.Code != 200 || !strings.Contains(done.Body.String(), `"done"`) || !strings.Contains(done.Body.String(), "storage-saved-moving") {
		t.Fatalf("nextcloud done poll: %d %s", done.Code, done.Body.String())
	}
}
