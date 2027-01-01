package sso

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/openpak/website/internal/core"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

type playingLinks struct{ core.Links }

func (playingLinks) ActiveLinkByAccount(_ context.Context, ns, account string) (core.Link, error) {
	if ns != "switch" || account != "privateA" {
		return core.Link{}, fmt.Errorf("unknown player")
	}
	return core.Link{LinkID: "link-a", SubjectID: "000000000000002a"}, nil
}

func TestNativeBridge(t *testing.T) {
	home := syntheticDirectory{}
	denied := ""
	p := &Provider{client: Client{ID: "fluxer"}, subjectKey: []byte(strings.Repeat("x", 32))}
	b := &NativeBridge{Provider: p, Home: home, Eligible: func(_ context.Context, id string) (string, error) {
		if id == denied {
			return "", nil
		}
		return "tester" + id[7:], nil
	}}
	call := func(path, body string, local bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		if local {
			r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, &net.UnixAddr{Net: "unix"}))
		}
		rec := httptest.NewRecorder()
		b.ServeHTTP(rec, r)
		return rec
	}
	if call("/directory", "{}", false).Code != 403 || call("/directory", "{}{}", true).Code != 400 {
		t.Fatal("transport boundary")
	}
	rec := call("/directory", "{}", true)
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "private") {
		t.Fatal("directory")
	}
	a := p.claims(Profile{ID: "privateA"})["sub"].(string)
	peer := p.claims(Profile{ID: "privateB"})["sub"].(string)
	b.Lobbies = func(ctx context.Context, id string, subject func(string) string) (any, error) {
		if id != "privateA" || subject("privateB") != peer {
			t.Fatal("wrong lobby actor")
		}
		return []string{}, nil
	}
	if call("/lobbies", `{"actor":"`+a+`"}`, true).Code != 200 || call("/lobbies", `{"actor":"`+a+`","peer":"other"}`, true).Code != 403 || call("/lobbies", `{"actor":"invalid"}`, true).Code != 403 {
		t.Fatal("lobby access")
	}
	feed := fstest.MapFS{}
	b.Calendar = feed
	const path = "/squad-calendar"
	if call(path, "{}", false).Code != 403 || call(path, `{"action":"other"}`, true).Code != 403 || call(path, "{}", true).Code != 503 {
		t.Fatal("schedule access")
	}
	for _, data := range []string{"{", strings.Repeat(" ", 2<<20) + "{}"} {
		feed["calendar.json"] = &fstest.MapFile{Data: []byte(data)}
		if call(path, "{}", true).Code != 503 {
			t.Fatal("invalid schedule")
		}
	}
	feed["calendar.json"] = &fstest.MapFile{Data: []byte(`{"complete":true}`)}
	if call(path, "{}", true).Body.String() != `{"complete":true}` {
		t.Fatal("schedule")
	}
	pair := func(x, y string, local bool) *httptest.ResponseRecorder {
		return call("/squad-pair", `{"actor":"`+x+`","peer":"`+y+`"}`, local)
	}
	if pair(a, peer, false).Code != 403 || pair(a, a, true).Code != 403 ||
		pair(a, "privateB", true).Code != 403 || strings.TrimSpace(pair(a, peer, true).Body.String()) != `{"value":"allow"}` {
		t.Fatal("squad policy boundary")
	}
	denied = "privateB"
	if pair(a, peer, true).Code != 403 || pair(peer, a, true).Code != 403 {
		t.Fatal("revoked squad member")
	}
	denied = ""
	b.Home = syntheticDirectory{blocked: true}
	if strings.TrimSpace(pair(peer, a, true).Body.String()) != `{"value":"deny"}` {
		t.Fatal("blocked squad")
	}
	b.Home = home
	alert := func(sub string, local bool) int {
		return call("/companion-alert", `{"actor":"`+sub+`"}`, local).Code
	}
	if alert(a, true) != 403 {
		t.Fatal("missing sender")
	}
	count := 0
	b.CompanionAlert = func(_ context.Context, id string) error {
		if id != "privateA" {
			t.Fatal("wrong account")
		}
		count++
		return nil
	}
	if alert(a, false) != 403 || alert("privateA", true) != 403 || alert(a, true) != 200 ||
		call("/companion-alert", `{"actor":"`+a+`","action":"text"}`, true).Code != 403 {
		t.Fatal("companion alert boundary")
	}
	denied = "privateA"
	if alert(a, true) != 403 || count != 1 {
		t.Fatal("revoked member")
	}
	denied = ""
	picture := func() *httptest.ResponseRecorder {
		return call("/picture", `{"actor":"`+a+`"}`, true)
	}
	if picture().Code != 403 {
		t.Fatal("disabled picture provider")
	}
	p.AvatarPNG = func(_ context.Context, id string) ([]byte, error) {
		if id != "privateA" {
			t.Fatal("wrong owner")
		}
		return []byte("\x89PNG\r\n\x1a\nexample"), nil
	}
	if got := picture(); got.Code != 200 || !strings.Contains(got.Body.String(), "data:image/png;base64,") || strings.Contains(got.Body.String(), "privateA") {
		t.Fatal("default picture")
	}
	if call("/picture", `{"actor":"`+a+`","peer":"other"}`, true).Code != 403 {
		t.Fatal("caller-supplied owner")
	}
	preset := func() int { return call("/picture", `{"actor":"`+a+`","action":"preset"}`, true).Code }
	if preset() != 403 {
		t.Fatal("missing preset provider")
	}
	b.PresetPNG = func(id string) ([]byte, error) {
		if id != "privateA" {
			t.Fatal("wrong preset owner")
		}
		return []byte("\x89PNG\r\n\x1a\npreset"), nil
	}
	if preset() != 200 || call("/picture", `{"actor":"`+a+`","action":"other"}`, true).Code != 403 {
		t.Fatal("preset action")
	}
	writes := 0
	b.SetPicture = func(_ context.Context, id, action string) error {
		if id != "privateA" || action != "reset" {
			t.Fatal("wrong picture target")
		}
		writes++
		return nil
	}
	save := func(extra string) int {
		return call("/set-picture", `{"actor":"`+a+`","action":"reset"`+extra+`}`, true).Code
	}
	if save("") != 200 || save(`,"peer":"privateB"`) != 403 || writes != 1 {
		t.Fatal("picture ownership")
	}
	denied = "privateA"
	if save("") != 403 || writes != 1 {
		t.Fatal("denied write")
	}
	if picture().Code != 403 || preset() != 403 {
		t.Fatal("ineligible member")
	}
	denied = ""
	link := "current"
	b.SwitchProfile = func(ctx context.Context, proof string) (string, string) {
		if proof == strings.Repeat("x", 2048) {
			return "privateA", link
		}
		return "", ""
	}
	resolve := func(actor string, local bool) *httptest.ResponseRecorder {
		return call("/switch-profile", `{"actor":"`+actor+`","peer":"`+strings.Repeat("x", 2048)+`"}`, local)
	}
	login := func() *httptest.ResponseRecorder {
		return call("/switch-login", `{"peer":"`+strings.Repeat("x", 2048)+`"}`, true)
	}
	wantLoginLink := fmt.Sprintf("%x", sha256.Sum256([]byte("switch-alert-link-v1\x00"+link)))
	if got := login(); got.Code != 200 || !strings.Contains(got.Body.String(), a) || !strings.Contains(got.Body.String(), wantLoginLink) || strings.Contains(got.Body.String(), "privateA") || strings.Contains(got.Body.String(), link) ||
		call("/switch-login", `{"peer":"invalid"}`, true).Code != 403 ||
		call("/switch-login", `{"actor":"`+peer+`","peer":"`+strings.Repeat("x", 2048)+`"}`, true).Code != 403 {
		t.Fatal("Switch login must derive its own subject and alert link digest")
	}
	until := b.until
	b.until = time.Time{}
	if out := login(); out.Code != 403 || out.Body.Len() != 0 {
		t.Fatal("stale enrollment must refuse without disclosing the stage")
	}
	b.until = until
	delete(b.index, a)
	checked := false
	b.SwitchEligibility = func(context.Context, string) (string, string, error) {
		checked = true
		return "eligible", "", nil
	}
	if out := login(); !checked || out.Code != 403 || out.Body.Len() != 0 {
		t.Fatal("live eligibility cannot replace directory enrollment")
	}
	b.SwitchEligibility = nil
	b.index[a] = "privateA"
	binding := func(actor string) *httptest.ResponseRecorder {
		return call("/switch-profile", `{"action":"home-alerts","actor":"`+actor+`","peer":"`+strings.Repeat("x", 2048)+`"}`, true)
	}
	if got := binding(a); got.Code != 200 || !strings.Contains(got.Body.String(), fmt.Sprintf("%x", sha256.Sum256([]byte("switch-alert-link-v1\x00current")))) || binding(peer).Code != 403 {
		t.Fatal("wrong HOME alert binding")
	}
	first := resolve(a, true)
	if first.Code != 200 || strings.Contains(first.Body.String(), "privateA") || strings.Contains(first.Body.String(), link) || resolve(peer, true).Code != 403 || resolve(a, false).Code != 403 {
		t.Fatal("Switch profile binding")
	}
	link = "new"
	if next := resolve(a, true); next.Code != 200 || next.Body.String() == first.Body.String() {
		t.Fatal("relinked profile reused prior binding")
	}
	denied = "privateA"
	if resolve(a, true).Code != 403 || login().Code != 403 {
		t.Fatal("denied member")
	}
	denied = ""
	member := func() int {
		return call("/relationship", `{"actor":"`+a+`","action":"member"}`, true).Code
	}
	if member() != 200 || call("/relationship", `{"actor":"`+a+`","peer":"`+peer+`","action":"request"}`, true).Code != 403 || !strings.Contains(rec.Body.String(), `"edges":[]`) {
		t.Fatal("unexpected member or friendship access")
	}
	b.SwitchLinks = playingLinks{}
	playing := func(id string, unix bool) int {
		digest := sha256.Sum256([]byte("switch-alert-link-v1\x00" + id))
		return call("/switch-playing", fmt.Sprintf(`{"peer":"privateA","action":"%x"}`, digest), unix).Code
	}
	if playing("link-a", true) != 200 || playing("link-b", true) != 403 || playing("link-a", false) != 403 {
		t.Fatal("playing link")
	}
	match := func(account string, unix bool) int {
		return call("/switch-match", `{"actor":"`+a+`","peer":"`+account+`"}`, unix).Code
	}
	if match("privateA", true) != 200 || match("privateA", false) != 403 || match("privateB", true) != 403 || match("", true) != 403 {
		t.Fatal("Switch account binding")
	}
	denied = "privateA"
	if playing("link-a", true) != 403 || member() != 403 || match("privateA", true) != 403 {
		t.Fatal("stale eligibility accepted")
	}
	denied = ""
	b.until = time.Now().Add(-time.Second)
	if playing("link-a", true) != 403 || member() != 403 || match("privateA", true) != 403 {
		t.Fatal("stale snapshot accepted")
	}
}

func TestAccessRecheck(t *testing.T) {
	ctx := context.Background()
	b := NativeBridge{Home: syntheticDirectory{}, Provider: &Provider{client: Client{ID: "fluxer"}, subjectKey: []byte(strings.Repeat("x", 32))}, Eligible: func(context.Context, string) (string, error) { return "tester", nil }}
	d, err := b.directory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	m := d.Members[0]
	b.index = nil
	refs := map[string]string{m.Subject: m.Reference, "wrong": m.Reference}
	if a, d, u := b.AuditReferences(ctx, refs); a != 1 || d != 0 || u != 1 {
		t.Fatal(a, d, u)
	}
	if v, e := b.access(ctx, m.Subject, m.Reference); e != nil || v != "allow" {
		t.Fatal(v, e)
	}
	b.Eligible = func(context.Context, string) (string, error) { return "", nil }
	if a, d, u := b.AuditReferences(ctx, refs); a != 0 || d != 1 || u != 1 {
		t.Fatal(a, d, u)
	}
	if v, e := b.access(ctx, m.Subject, m.Reference); e != nil || v != "deny" {
		t.Fatal(v, e)
	}
	for _, x := range []Member{{Subject: "someone else", Reference: m.Reference}, {Subject: m.Subject, Reference: "bad"}} {
		if v, e := b.access(ctx, x.Subject, x.Reference); e == nil || v != "" {
			t.Fatal("unbound reference")
		}
	}
	b.Eligible = func(context.Context, string) (string, error) { return "", context.Canceled }
	if v, e := b.access(ctx, m.Subject, m.Reference); e == nil || v != "" {
		t.Fatal("failure is not denial")
	}
}

func TestStagingAudience(t *testing.T) {
	p := &Provider{client: Client{ID: "fluxer"}, subjectKey: []byte(strings.Repeat("x", 32))}
	for _, bad := range []string{"", "test:", "test:privateA,", "test:*", "test:privateA,privateA", "ALL", " all", "test:private A"} {
		if p.configureAudience(bad) == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	ctx := context.Background()
	b := NativeBridge{Home: syntheticDirectory{}, Provider: p, Eligible: func(_ context.Context, id string) (string, error) { return "tester" + id, nil }}
	full, err := b.directory(ctx)
	if err != nil || len(full.Members) != 4 {
		t.Fatal("missing full directory", err)
	}
	if err = p.configureAudience("test:privateA,privateC"); err != nil {
		t.Fatal(err)
	}
	selected, err := b.directory(ctx)
	if err != nil || len(selected.Members) != 2 {
		t.Fatal("wrong staging audience", err)
	}
	for _, m := range full.Members {
		want := "excluded"
		if m.Handle == "testerprivateA" || m.Handle == "testerprivateC" {
			want = "allow"
		}
		if got, err := b.access(ctx, m.Subject, m.Reference); err != nil || got != want {
			t.Fatal(got, err)
		}
		_, err := b.apply(ctx, nativeRequest{Actor: m.Subject, Action: "member"})
		if (err == nil) != (want == "allow") {
			t.Fatal("member recheck failed")
		}
	}
	if p.configureAudience("all") != nil || !p.included("privateD") || p.included("") {
		t.Fatal("bad full audience")
	}
}

func TestWarmDirectoryBeforeFirstSync(t *testing.T) {
	p := &Provider{client: Client{ID: "fluxer"}, subjectKey: []byte(strings.Repeat("x", 32))}
	calls := 0
	b := &NativeBridge{Provider: p, Home: syntheticDirectory{}, Eligible: func(_ context.Context, id string) (string, error) {
		calls++
		if id == "privateB" {
			return "", nil
		}
		return "player" + id[7:], nil
	}, SwitchProfile: func(_ context.Context, proof string) (string, string) { return proof, "link" }}
	login := func(id string) int {
		req := httptest.NewRequest("POST", "/switch-login", strings.NewReader(`{"peer":"`+id+`"}`))
		req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, &net.UnixAddr{Net: "unix"}))
		w := httptest.NewRecorder()
		b.ServeHTTP(w, req)
		return w.Code
	}
	ctx := context.Background()
	if login("privateA") != 403 {
		t.Fatal("cold directory accepted login")
	}
	b.Home = syntheticDirectory{loop: true}
	if b.WarmDirectory(ctx) == nil || login("privateA") != 403 {
		t.Fatal("partial directory accepted")
	}
	b.Home = syntheticDirectory{}
	if err := b.WarmDirectory(ctx); err != nil {
		t.Fatal(err)
	}
	before := calls
	if b.WarmDirectory(ctx) != nil || calls != before {
		t.Fatal("repeated startup read")
	}
	if login("privateA") != 200 || login("privateB") != 403 {
		t.Fatal("startup policy")
	}
	b.SwitchTheme = func(_ context.Context, accountID string) any {
		if accountID == "privateA" {
			return map[string]any{"id": "theme-test", "light": map[string]string{"paper": "#fafafa"}, "dark": map[string]string{"paper": "#101010"}}
		}
		return nil
	}
	req := httptest.NewRequest("POST", "/switch-login", strings.NewReader(`{"peer":"privateA"}`))
	req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, &net.UnixAddr{Net: "unix"}))
	w := httptest.NewRecorder()
	b.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("theme login status %d", w.Code)
	}
	var themed struct {
		Value string `json:"value"`
		Theme struct {
			ID string `json:"id"`
		} `json:"theme"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &themed); err != nil || themed.Theme.ID != "theme-test" {
		t.Fatalf("theme not returned: %q", w.Body.String())
	}
	b.Eligible = func(context.Context, string) (string, error) { return "", nil }
	if login("privateA") != 403 {
		t.Fatal("live denial ignored")
	}
	if _, err := b.directory(ctx); err != nil || len(b.index) != 0 {
		t.Fatal("regular sync must replace startup snapshot")
	}
}

func TestRecentPictureSubjects(t *testing.T) {
	p := &Provider{client: Client{ID: "fluxer"}, subjectKey: []byte(strings.Repeat("x", 32))}
	b := &NativeBridge{Provider: p, RecentPictures: func(context.Context) []string { return []string{"privateB", "privateA", "privateA"} }}
	a := p.claims(Profile{ID: "privateA"})["sub"].(string)
	d := &Directory{Members: []Member{{Subject: a}}}
	if got := b.recentSubjects(context.Background(), d); len(got) != 0 {
		t.Fatal("picture sync disabled")
	}
	p.AvatarPNG = func(context.Context, string) ([]byte, error) { t.Fatal("unexpected picture read"); return nil, nil }
	if got := b.recentSubjects(context.Background(), d); len(got) != 1 || got[0] != a {
		t.Fatal("expected only eligible subject once")
	}
}
