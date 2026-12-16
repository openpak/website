package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/openpak/website/internal/store"
)

// catalogDo sends a catalog write as the key holder (auth "key"), a signed-in admin with the
// CSRF header ("admin"), or with whatever Authorization header is given.
func catalogDo(t *testing.T, s *Server, method, target, auth string, body any) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	s.RegisterRoutes(mux)
	b, _ := json.Marshal(body)
	req := httptest.NewRequest(method, target, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	switch auth {
	case "admin", "admin-no-csrf", "player":
		sid := "sess-" + auth
		acct := map[string]string{"admin": "acct-admin", "admin-no-csrf": "acct-admin", "player": "acct-player"}[auth]
		_ = s.DB.PutWebSession(context.Background(), store.WebSession{CoreSessionID: sid, AccountID: acct})
		req.AddCookie(&http.Cookie{Name: "opak_session", Value: sid})
		if auth != "admin-no-csrf" {
			req.Header.Set("X-CSRF-Token", s.Sessions.CSRFToken(sid))
		}
	case "":
	default:
		req.Header.Set("Authorization", auth)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

type entry struct {
	ID          int64  `json:"id"`
	Status      string `json:"status"`
	Notes       string `json:"notes"`
	Sort        int    `json:"sort"`
	DateAdded   string `json:"date_added"`
	LastUpdated string `json:"last_updated"`
}

func TestCatalogWrites(t *testing.T) {
	t.Setenv("WEBSITE_CATALOG_KEY", "k3y")
	s, _, db := newTestAPI(t)
	s.AdminIDs = []string{"acct-admin"}
	const key = "Bearer k3y"

	// Create through the key.
	rec := catalogDo(t, s, "POST", "/api/v1/admin/titles", key, map[string]any{
		"kind": "title", "name": "Kirby's Dream Buffet", "console": "Switch", "status": "beta"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	var e entry
	_ = json.Unmarshal(rec.Body.Bytes(), &e)
	if e.DateAdded == "" || e.DateAdded != e.LastUpdated {
		t.Fatalf("create dates: %+v", e)
	}
	id := strconv.FormatInt(e.ID, 10)
	if ch := db.RequestChanges(e.ID); len(ch) != 1 || ch[0].Action != "create" || ch[0].Actor != "api-key" ||
		ch[0].Changes["status"].New != "beta" || ch[0].Changes["status"].Old != nil {
		t.Fatalf("create log: %+v", ch)
	}
	// The same (kind, name, console) again is a conflict.
	if rec := catalogDo(t, s, "POST", "/api/v1/admin/titles", key, map[string]any{
		"kind": "title", "name": "Kirby's Dream Buffet", "console": "Switch", "status": "live"}); rec.Code != http.StatusConflict {
		t.Fatalf("duplicate create: %d", rec.Code)
	}

	// Update through an admin session: status and notes change, the date moves, the log says
	// what each field was.
	time.Sleep(10 * time.Millisecond)
	before, _ := db.ListRequests(context.Background(), "", "")
	rec = catalogDo(t, s, "PATCH", "/api/v1/admin/titles/"+id, "admin", map[string]any{"status": "live", "notes": "played online"})
	if rec.Code != http.StatusOK {
		t.Fatalf("patch: %d %s", rec.Code, rec.Body)
	}
	after, _ := db.ListRequests(context.Background(), "", "")
	if !after[0].LastUpdated.After(before[0].LastUpdated) || !after[0].DateAdded.Equal(before[0].DateAdded) {
		t.Fatalf("last_updated must move and date_added stay: %v -> %v", before[0], after[0])
	}
	ch := db.RequestChanges(e.ID)
	if len(ch) != 2 || ch[1].Actor != "acct-admin" || ch[1].Changes["status"] != (store.FieldChange{Old: "beta", New: "live"}) ||
		len(ch[1].Changes) != 2 {
		t.Fatalf("update log: %+v", ch)
	}
	// A patch that changes nothing logs nothing.
	catalogDo(t, s, "PATCH", "/api/v1/admin/titles/"+id, key, map[string]any{"status": "live"})
	if n := len(db.RequestChanges(e.ID)); n != 2 {
		t.Fatalf("no-op patch logged: %d rows", n)
	}

	// Validation: an unknown status, a misspelt field, kind changes.
	for _, body := range []map[string]any{{"status": "shipped"}, {"stauts": "live"}, {"kind": "feature"}} {
		if rec := catalogDo(t, s, "PATCH", "/api/v1/admin/titles/"+id, key, body); rec.Code != http.StatusBadRequest {
			t.Errorf("patch %v: %d, want 400", body, rec.Code)
		}
	}
	if rec := catalogDo(t, s, "POST", "/api/v1/admin/titles", key, map[string]any{
		"kind": "title", "name": "X", "status": "done"}); rec.Code != http.StatusBadRequest {
		t.Errorf("create with a bad status: %d", rec.Code)
	}

	// A title with votes cannot be deleted; one without can, and the delete is logged.
	voted, _ := db.CreateRequest(context.Background(), store.Request{Kind: "title", Name: "Tetris 99", Status: "requestable"}, "t")
	if _, err := db.ToggleVote(context.Background(), voted.ID, "acct-a"); err != nil {
		t.Fatal(err)
	}
	if rec := catalogDo(t, s, "DELETE", "/api/v1/admin/titles/"+strconv.FormatInt(voted.ID, 10), key, nil); rec.Code != http.StatusConflict {
		t.Fatalf("delete voted: %d", rec.Code)
	}
	if rec := catalogDo(t, s, "DELETE", "/api/v1/admin/titles/"+id, key, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if ch := db.RequestChanges(e.ID); ch[len(ch)-1].Action != "delete" || ch[len(ch)-1].Changes["name"].New != nil {
		t.Fatalf("delete log: %+v", ch)
	}
	if rec := catalogDo(t, s, "DELETE", "/api/v1/admin/titles/"+id, key, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("delete twice: %d", rec.Code)
	}
}

func TestCatalogWriteAuth(t *testing.T) {
	s, _, db := newTestAPI(t)
	s.AdminIDs = []string{"acct-admin"}
	r, _ := db.CreateRequest(context.Background(), store.Request{Kind: "title", Name: "Splatoon 3", Console: "Switch", Status: "beta"}, "t")
	path := "/api/v1/admin/titles/" + strconv.FormatInt(r.ID, 10)
	patch := map[string]any{"status": "live"}

	// Without WEBSITE_CATALOG_KEY there is no bearer path, not even for an empty key.
	for _, auth := range []string{"Bearer ", "Bearer anything"} {
		if rec := catalogDo(t, s, "PATCH", path, auth, patch); rec.Code != http.StatusUnauthorized {
			t.Errorf("no key set, %q: %d", auth, rec.Code)
		}
	}
	t.Setenv("WEBSITE_CATALOG_KEY", "k3y")
	for auth, want := range map[string]int{
		"":              http.StatusUnauthorized, // nobody
		"Bearer wrong":  http.StatusUnauthorized,
		"player":        http.StatusForbidden, // signed in, not an admin
		"admin-no-csrf": http.StatusForbidden, // an admin's cookie sent by another site
	} {
		if rec := catalogDo(t, s, "PATCH", path, auth, patch); rec.Code != want {
			t.Errorf("%q: %d, want %d", auth, rec.Code, want)
		}
	}
	if n := len(db.RequestChanges(r.ID)); n != 1 { // the create above
		t.Fatalf("refused writes were logged: %d", n)
	}
	if rec := catalogDo(t, s, "PATCH", path, "admin", patch); rec.Code != http.StatusOK {
		t.Fatalf("admin session: %d %s", rec.Code, rec.Body)
	}
	if rec := catalogDo(t, s, "PATCH", path, "Bearer k3y", map[string]any{"status": "beta"}); rec.Code != http.StatusOK {
		t.Fatalf("key: %d %s", rec.Code, rec.Body)
	}
}

// title_id is upper-cased, must be 16 hex digits, and names one title only.
func TestCatalogTitleID(t *testing.T) {
	t.Setenv("WEBSITE_CATALOG_KEY", "k3y")
	s, _, db := newTestAPI(t)
	const key = "Bearer k3y"
	rec := catalogDo(t, s, "POST", "/api/v1/admin/titles", key, map[string]any{
		"kind": "title", "name": "Splatoon 3", "console": "Switch", "status": "beta", "title_id": "0100c2500fc20000"})
	var e struct {
		ID      int64  `json:"id"`
		TitleID string `json:"title_id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &e)
	if rec.Code != http.StatusCreated || e.TitleID != "0100C2500FC20000" {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	other, _ := db.CreateRequest(context.Background(), store.Request{Kind: "title", Name: "ARMS", Console: "Switch", Status: "beta"}, "t")
	path := "/api/v1/admin/titles/" + strconv.FormatInt(other.ID, 10)
	if rec := catalogDo(t, s, "PATCH", path, key, map[string]any{"title_id": "0100C2500FC20000"}); rec.Code != http.StatusConflict {
		t.Errorf("a second title with the same id: %d", rec.Code)
	}
	if rec := catalogDo(t, s, "PATCH", path, key, map[string]any{"title_id": "ARMS"}); rec.Code != http.StatusBadRequest {
		t.Errorf("a malformed id: %d", rec.Code)
	}
	if rec := catalogDo(t, s, "PATCH", path, key, map[string]any{"title_id": "01009B500007C000"}); rec.Code != http.StatusOK {
		t.Fatalf("set id: %d %s", rec.Code, rec.Body)
	}
	if ch := db.RequestChanges(other.ID); ch[len(ch)-1].Changes["title_id"] != (store.FieldChange{Old: "", New: "01009B500007C000"}) {
		t.Errorf("title_id change not logged: %+v", ch)
	}
}

// The export is the old catalog.json: a bare array without ids, plus the two dates.
func TestCatalogExport(t *testing.T) {
	s, _, db := newTestAPI(t)
	_, _ = db.CreateRequest(context.Background(), store.Request{Kind: "feature", Name: "Cloud saves", Status: "working", Sort: -1}, "t")
	rec := do(t, s, "GET", "/api/v1/catalog.json", "", nil)
	var got []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK || len(got) != 1 {
		t.Fatalf("export: %d %s", rec.Code, rec.Body)
	}
	for _, k := range []string{"kind", "name", "console", "category", "backend", "status", "notes", "title_id", "date_added", "last_updated"} {
		if _, ok := got[0][k]; !ok {
			t.Errorf("export lacks %q", k)
		}
	}
	if _, ok := got[0]["id"]; ok {
		t.Error("export carries ids; catalog.json never had them")
	}
}

// title_ids carries every region's id, primary first; the export shows both fields.
func TestCatalogTitleIDs(t *testing.T) {
	t.Setenv("WEBSITE_CATALOG_KEY", "k3y")
	s, _, db := newTestAPI(t)
	r, _ := db.CreateRequest(context.Background(), store.Request{Kind: "title", Name: "Splatoon", Console: "Wii U", Status: "beta"}, "t")
	path := "/api/v1/admin/titles/" + strconv.FormatInt(r.ID, 10)
	rec := catalogDo(t, s, "PATCH", path, "Bearer k3y", map[string]any{
		"title_ids": []string{"0005000010176900", "0005000010176a00", "0005000010162B00"}})
	var e struct {
		TitleID  string   `json:"title_id"`
		TitleIDs []string `json:"title_ids"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &e)
	if rec.Code != http.StatusOK || e.TitleID != "0005000010176900" || len(e.TitleIDs) != 3 || e.TitleIDs[1] != "0005000010176A00" {
		t.Fatalf("patch: %d %s", rec.Code, rec.Body)
	}
	var got []map[string]any
	_ = json.Unmarshal(do(t, s, "GET", "/api/v1/catalog.json", "", nil).Body.Bytes(), &got)
	if len(got) != 1 || len(got[0]["title_ids"].([]any)) != 3 || got[0]["title_id"] != "0005000010176900" {
		t.Errorf("export: %+v", got)
	}
}

// Playability rides the same PATCH as the other title edits and shows up on every catalogue
// read: always an object, {} when nothing is known, and a bad word is a 400 that writes nothing.
func TestCatalogPlayability(t *testing.T) {
	t.Setenv("WEBSITE_CATALOG_KEY", "k3y")
	s, _, db := newTestAPI(t)
	const key = "Bearer k3y"
	rec := catalogDo(t, s, "POST", "/api/v1/admin/titles", key, map[string]any{
		"kind": "title", "name": "Outbound", "console": "Switch", "status": "live", "title_id": "0100ED9024EB8000"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	var e entry
	_ = json.Unmarshal(rec.Body.Bytes(), &e)
	id := strconv.FormatInt(e.ID, 10)

	// Nothing known yet: the field is there and empty.
	if got := catalogPlayability(t, s); len(got) != 1 || got[0] == nil || len(got[0]) != 0 {
		t.Fatalf("an unknown title must export {}: %v", got)
	}
	// Two clients, then a merge that deletes one and leaves the other alone.
	if rec := catalogDo(t, s, "PATCH", "/api/v1/admin/titles/"+id, key,
		map[string]any{"playability": map[string]string{"Ryujinx": "playable", "Citron": "ingame"}}); rec.Code != http.StatusOK {
		t.Fatalf("patch: %d %s", rec.Code, rec.Body)
	}
	if rec := catalogDo(t, s, "PATCH", "/api/v1/admin/titles/"+id, key,
		map[string]any{"playability": map[string]string{"Citron": ""}}); rec.Code != http.StatusOK {
		t.Fatalf("delete patch: %d %s", rec.Code, rec.Body)
	}
	want := map[string]string{"Ryujinx": "playable"}
	if got := catalogPlayability(t, s); len(got) != 1 || got[0]["Ryujinx"] != want["Ryujinx"] || len(got[0]) != 1 {
		t.Fatalf("catalog.json: %v, want %v", got, want)
	}
	// The same object on GET /api/v1/titles.
	var titles struct {
		Titles []struct {
			Playability map[string]string `json:"playability"`
		} `json:"titles"`
	}
	rec = catalogDo(t, s, "GET", "/api/v1/titles", "", nil)
	if err := json.Unmarshal(rec.Body.Bytes(), &titles); err != nil || len(titles.Titles) != 1 ||
		titles.Titles[0].Playability["Ryujinx"] != "playable" {
		t.Fatalf("/api/v1/titles: %s %v", rec.Body, err)
	}
	// A word outside the five is a 400 and changes nothing.
	for _, bad := range []map[string]string{{"Ryujinx": "perfect"}, {"Ryujinx": "Playable"}, {"Rujinx": "playable"}} {
		if rec := catalogDo(t, s, "PATCH", "/api/v1/admin/titles/"+id, key, map[string]any{"playability": bad}); rec.Code != http.StatusBadRequest {
			t.Errorf("patch %v: %d, want 400", bad, rec.Code)
		}
	}
	rows, _ := db.ListPlayability(context.Background())
	if len(rows) != 1 || rows[0].Status != "playable" {
		t.Fatalf("a refused patch wrote something: %+v", rows)
	}
	// Creation does not take it: a client that sends it there must hear so, not lose it.
	if rec := catalogDo(t, s, "POST", "/api/v1/admin/titles", key, map[string]any{
		"kind": "title", "name": "Risk of Rain", "playability": map[string]string{"Ryujinx": "playable"}}); rec.Code != http.StatusBadRequest {
		t.Errorf("create with playability: %d, want 400", rec.Code)
	}
}

// catalogPlayability is every catalog.json row's playability object, in export order.
func catalogPlayability(t *testing.T, s *Server) []map[string]string {
	t.Helper()
	rec := catalogDo(t, s, "GET", "/api/v1/catalog.json", "", nil)
	var out []struct {
		Playability map[string]string `json:"playability"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("catalog.json: %s %v", rec.Body, err)
	}
	got := make([]map[string]string, len(out))
	for i, r := range out {
		got[i] = r.Playability
	}
	return got
}

func TestCatalogTitleFeatures(t *testing.T) {
	t.Setenv("WEBSITE_CATALOG_KEY", "k3y")
	s, _, _ := newTestAPI(t)
	const key = "Bearer k3y"

	rec := catalogDo(t, s, "POST", "/api/v1/admin/titles", key, map[string]any{
		"kind": "title", "name": "Mario Kart 8 Deluxe", "console": "Switch", "backend": "NEX", "status": "live", "title_id": "0100152000022000",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	var e entry
	_ = json.Unmarshal(rec.Body.Bytes(), &e)
	id := strconv.FormatInt(e.ID, 10)

	// Update per-title features via PATCH.
	rec = catalogDo(t, s, "PATCH", "/api/v1/admin/titles/"+id, key, map[string]any{
		"features": []map[string]any{
			{"label": "Online Play", "supported": true},
			{"label": "Matchmaking", "supported": true},
			{"label": "Tournaments", "supported": false},
		},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("patch features: %d %s", rec.Code, rec.Body)
	}
	var patched struct {
		Features []store.TitleFeature `json:"features"`
		Done     int                  `json:"features_done"`
		Total    int                  `json:"features_total"`
		Progress int                  `json:"progress"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &patched); err != nil {
		t.Fatal(err)
	}
	if patched.Done != 2 || patched.Total != 3 || patched.Progress != 67 || len(patched.Features) != 3 {
		t.Fatalf("patch response: %+v", patched)
	}

	// Exposed on both /api/v1/titles and /api/v1/requests?kind=title.
	for _, endpoint := range []string{"/api/v1/titles", "/api/v1/requests?kind=title"} {
		rec = catalogDo(t, s, "GET", endpoint, "", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s: %d", endpoint, rec.Code)
		}
		if !bytes.Contains(rec.Body.Bytes(), []byte(`"features_done":2`)) ||
			!bytes.Contains(rec.Body.Bytes(), []byte(`"features_total":3`)) ||
			!bytes.Contains(rec.Body.Bytes(), []byte(`"progress":67`)) ||
			!bytes.Contains(rec.Body.Bytes(), []byte(`"Online Play"`)) {
			t.Fatalf("%s missing features payload: %s", endpoint, rec.Body.String())
		}
	}

	// Invalid features payload is rejected with 400 and writes nothing.
	bad := make([]map[string]any, 51)
	for i := range bad {
		bad[i] = map[string]any{"label": "Item " + strconv.Itoa(i), "supported": false}
	}
	if rec := catalogDo(t, s, "PATCH", "/api/v1/admin/titles/"+id, key, map[string]any{"features": bad}); rec.Code != http.StatusBadRequest {
		t.Fatalf("oversized features: %d, want 400", rec.Code)
	}
}
