package sso

import (
	"context"
	"encoding/base64"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/openpak/website/internal/core"
)

type bridgeCore struct {
	syntheticDirectory
	state core.Relationship
	calls []string
}

func (c *bridgeCore) Relationship(context.Context, string, string) (core.Relationship, error) {
	return c.state, nil
}
func (c *bridgeCore) RequestFriend(context.Context, string, string) error {
	c.calls = append(c.calls, "request")
	return nil
}
func (c *bridgeCore) AcceptFriend(context.Context, string, string) error {
	c.calls = append(c.calls, "accept")
	return nil
}
func (c *bridgeCore) RemoveFriend(context.Context, string, string) error {
	c.calls = append(c.calls, "remove")
	return nil
}
func (c *bridgeCore) DeclineFriend(context.Context, string, string) error {
	c.calls = append(c.calls, "pending-only")
	return nil
}

func TestNativeBridge(t *testing.T) {
	home := new(bridgeCore)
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
	profileBody := `{"actor":"` + a + `","peer":"` + peer + `"}`
	b.FriendProfile = func(_ context.Context, id, target string) (string, bool) {
		return "Trial Kart", id == "privateA" && target == "privateB"
	}
	profile := func(want bool) {
		t.Helper()
		result := call("/friend-profile", profileBody, true)
		if strings.Contains(result.Body.String(), "Trial Kart") != want {
			t.Fatal(result.Body.String())
		}
	}
	profile(false)
	home.state = core.RelFriends
	profile(true)
	denied = "privateB"
	profile(false)
	denied = ""
	b.FriendProfile = func(_ context.Context, id, target string) (string, bool) {
		home.state = core.RelBlockedByOther
		return "Trial Kart", true
	}
	profile(false)
	home.state = core.RelNone
	b.VerseMedia = func(_ context.Context, id, action string, data []byte) (string, bool) {
		return "preview", id == "privateA" && action == "!verse 7 draft Hi" && string(data) == "data"
	}
	media := func(actor string, size int64) int {
		r := httptest.NewRequest("POST", "/verse-media", strings.NewReader("data"))
		r.ContentLength = size
		r.Header.Set("Content-Type", "application/octet-stream")
		r.Header.Set("X-OpenPak-Command", base64.StdEncoding.EncodeToString([]byte(`{"actor":"`+actor+`","action":"!verse 7 draft Hi"}`)))
		rec := httptest.NewRecorder()
		b.ServeHTTP(rec, r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, &net.UnixAddr{Net: "unix"})))
		return rec.Code
	}
	if media(a, 4) != 200 || media(a, 9) != 403 || media(a, 0) != 400 || media(a, 16<<20+1) != 400 || media(peer, 4) != 403 {
		t.Fatal("media socket limits or attribution")
	}
	denied = "privateA"
	if media(a, 4) != 403 {
		t.Fatal("revoked media access")
	}
	denied = ""
	b.GameReport = func(ctx context.Context, id, action string) (string, bool) {
		return "Games", id == "privateA" && action == "!games"
	}
	game := `{"actor":"` + a + `","action":"!games"}`
	if call("/game-report", game, true).Code != 200 || call("/game-report", game, false).Code != 403 || call("/game-report", strings.Replace(game, a, peer, 1), true).Code != 403 || call("/game-report", strings.Replace(game, "}", `,"peer":"other"}`, 1), true).Code != 403 {
		t.Fatal("report attribution")
	}
	denied = "privateA"
	if call("/game-report", game, true).Code != 403 {
		t.Fatal("report after revocation")
	}
	denied = ""
	b.GameReport = func(ctx context.Context, id, action string) (string, bool) {
		if action != "!game 12" || id != "privateA" {
			t.Fatal("unexpected report lookup")
		}
		return "**Game**\nCounts\n\nSend command", true
	}
	b.GameExcerpt = func(ctx context.Context, id string, n int64) string {
		if id != "privateA" || n != 12 {
			t.Fatal("wrong reader")
		}
		return "Example excerpt"
	}
	card := strings.Replace(game, "!games", "12", 1)
	if res := call("/game", card, true); res.Code != 200 || !strings.Contains(res.Body.String(), "Example excerpt") || strings.Contains(res.Body.String(), "Send command") {
		t.Fatal("game card")
	}
	for _, bad := range []string{"012", "-12", "0", "12 !result", "99999999999999999999"} {
		if call("/game", strings.Replace(game, "!games", bad, 1), true).Code != 403 {
			t.Fatal(bad)
		}
	}
	denied = "privateA"
	if call("/game", card, true).Code != 403 {
		t.Fatal("game after revocation")
	}
	denied = ""
	b.Lobby = func(_ context.Context, id, action string) (string, bool) {
		return "groups", id == "privateA" && action == "!lobbies"
	}
	list := strings.Replace(game, "!games", "!lobbies", 1)
	if call("/lobby", list, true).Code != 200 || call("/lobby", list, false).Code != 403 || call("/lobby", strings.Replace(list, "}", `,"peer":"privateB"}`, 1), true).Code != 403 {
		t.Fatal("group attribution")
	}
	denied = "privateA"
	if call("/lobby", list, true).Code != 403 {
		t.Fatal("group after revocation")
	}
	denied = ""
	b.Visibility = func(_ context.Context, id, action string) (string, bool) {
		return "visibility", id == "privateA" && action == "!visibility"
	}
	visQuery := strings.Replace(game, "!games", "!visibility", 1)
	if call("/visibility", visQuery, true).Code != 200 || call("/visibility", visQuery, false).Code != 403 || call("/visibility", strings.Replace(visQuery, "}", `,"peer":"privateB"}`, 1), true).Code != 403 {
		t.Fatal("visibility attribution")
	}
	denied = "privateA"
	if call("/visibility", visQuery, true).Code != 403 {
		t.Fatal("visibility after revocation")
	}
	denied = ""
	b.Account = func(_ context.Context, id, action string) (string, bool) {
		return "account", id == "privateA" && action == "!account"
	}
	accountQuery := strings.Replace(game, "!games", "!account", 1)
	if call("/account", accountQuery, true).Code != 200 || call("/account", accountQuery, false).Code != 403 || call("/account", strings.Replace(accountQuery, "}", `,"peer":"privateB"}`, 1), true).Code != 403 {
		t.Fatal("account attribution")
	}
	denied = "privateA"
	if call("/account", accountQuery, true).Code != 403 {
		t.Fatal("account after revocation")
	}
	denied = ""
	avatarQuery := strings.Replace(game, "!games", "menu !account avatar", 1)
	if call("/account", avatarQuery, true).Code != 403 {
		t.Fatal("disabled avatar read")
	}
	b.AvatarRefresh = true
	p.AvatarPNG = func(_ context.Context, id string) ([]byte, error) {
		if id != "privateA" {
			t.Fatal("wrong owner")
		}
		return []byte("\x89PNG\r\n\x1a\nexample"), nil
	}
	if rec := call("/account", avatarQuery, true); rec.Code != 200 || !strings.Contains(rec.Body.String(), "digest") || strings.Contains(rec.Body.String(), "privateA") {
		t.Fatal("preview")
	}
	if call("/account", strings.Replace(avatarQuery, "}", `,"peer":"privateB"}`, 1), true).Code != 403 || call("/account", avatarQuery, false).Code != 403 {
		t.Fatal("avatar audience")
	}
	p.AvatarPNG = func(context.Context, string) ([]byte, error) {
		denied = "privateA"
		return []byte("\x89PNG\r\n\x1a\nexample"), nil
	}
	if call("/account", avatarQuery, true).Code != 403 {
		t.Fatal("avatar after revocation")
	}
	denied = ""
	p.AvatarPNG = nil
	b.Calendar = func(_ context.Context, id, action string) (CalendarReply, bool) {
		return CalendarReply{Value: "Saved", Token: "123456789abc", State: "pending"}, id == "privateA" && action == "!events"
	}
	calendar := strings.Replace(game, "!games", "!events", 1)
	if result := call("/calendar", calendar, true); result.Code != 200 || !strings.Contains(result.Body.String(), "pending") || call("/calendar", calendar, false).Code != 403 || call("/calendar", strings.Replace(calendar, "}", `,"peer":"privateB"}`, 1), true).Code != 403 {
		t.Fatal("calendar attribution")
	}
	denied = "privateA"
	if call("/calendar", calendar, true).Code != 403 {
		t.Fatal("calendar after revocation")
	}
	denied = ""
	b.StaffRoles = func(context.Context) (map[string][]string, error) {
		return map[string][]string{"privateA": {"developer", "owner"}}, nil
	}
	staff := call("/staff-roles", "{}", true)
	if staff.Code != 200 || strings.TrimSpace(staff.Body.String()) != `{"grants":{"`+a+`":["developer"]}}` || call("/staff-roles", `{"actor":"A"}`, true).Code != 403 || call("/staff-roles", "{}", false).Code != 403 {
		t.Fatalf("bad staff projection %s", staff.Body.String())
	}
	b.Activity = func(ctx context.Context, id, view string) (string, bool) {
		return "approved", id == "privateA" && view == "logs"
	}
	activity := func(sub, view string, local bool) int {
		return call("/activity", `{"actor":"`+sub+`","action":"`+view+`"}`, local).Code
	}
	if activity(a, "logs", true) != 200 || activity(peer, "logs", true) != 403 || activity(a, "logs", false) != 403 || activity("privateA", "logs", true) != 403 || activity(a, "admin-log", true) != 403 {
		t.Fatal("activity permission check")
	}
	denied = "privateA"
	if activity(a, "logs", true) != 403 {
		t.Fatal("lost access")
	}
	denied = ""
	check := func(action string, ok bool) {
		t.Helper()
		r := call("/relationship", `{"actor":"`+a+`","peer":"`+peer+`","action":"`+action+`"}`, true)
		if (r.Code == 200) != ok {
			t.Fatalf("%s status %d", action, r.Code)
		}
	}
	check("request", true)
	home.state = core.RelPendingOutgoing
	check("accept", false)
	check("cancel", true)
	home.state = core.RelPendingIncoming
	check("request", false)
	check("accept", true)
	check("decline", true)
	home.state = core.RelFriends
	check("decline", false)
	check("remove", true)
	home.state = core.RelBlockedByOther
	check("request", false)
	check("accept", false)
	home.state = core.RelNone
	denied = "privateB"
	check("request", false)
	denied = ""
	b.until = time.Now().Add(-1 * time.Second)
	check("request", false)
	if strings.Join(home.calls, ",") != "request,pending-only,accept,pending-only,remove" {
		t.Fatal("unexpected mutations")
	}
}

func TestAccessRecheck(t *testing.T) {
	ctx := context.Background()
	b := NativeBridge{Home: new(bridgeCore), Provider: &Provider{client: Client{ID: "fluxer"}, subjectKey: []byte(strings.Repeat("x", 32))}, Eligible: func(context.Context, string) (string, error) { return "tester", nil }}
	d, err := b.directory(ctx)
	if err != nil {
		t.Fatal(err)
	}
	m := d.Members[0]
	b.index = nil
	if v, e := b.access(ctx, m.Subject, m.Reference); e != nil || v != "allow" {
		t.Fatal(v, e)
	}
	b.Eligible = func(context.Context, string) (string, error) { return "", nil }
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
