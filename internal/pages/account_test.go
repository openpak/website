package pages

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/media"
	"github.com/openpak/website/internal/rewards/rewardstest"
	"github.com/openpak/website/internal/store"
)

// Deleting the account asks for the tick box and the password; with both, the account goes,
// the browser is signed out and the website forgets the session.
func TestDeleteAccount(t *testing.T) {
	s, fc, db := newTestServer(t)
	emailA, _ := seedTwoAccounts(fc)
	a := login(t, s, emailA, "password-A-1")

	rec := authedRequest(s, a, http.MethodPost, "/account/delete", &url.Values{"password": {"password-A-1"}})
	if rec.Code != http.StatusSeeOther || !strings.Contains(rec.Header().Get("Location"), "delete-unconfirmed") {
		t.Fatalf("unconfirmed: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	rec = authedRequest(s, a, http.MethodPost, "/account/delete", &url.Values{"password": {"wrong"}, "confirm": {"yes"}})
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "not deleted") {
		t.Fatalf("wrong password: %d", rec.Code)
	}
	if len(fc.deleted) != 0 {
		t.Fatal("deletion started without the password")
	}
	rec = authedRequest(s, a, http.MethodPost, "/account/delete", &url.Values{"password": {"password-A-1"}, "confirm": {"yes"}})
	if rec.Code != http.StatusOK || len(fc.deleted) != 1 || fc.deleted[0] != "acct-"+emailA {
		t.Fatalf("delete: %d, deleted %v", rec.Code, fc.deleted)
	}
	cleared := false
	for _, c := range rec.Result().Cookies() {
		cleared = cleared || (c.Name == "opak_session" && c.MaxAge < 0)
	}
	if !cleared {
		t.Fatal("the session cookie was not cleared")
	}
	if _, err := db.GetWebSession(t.Context(), "sess-"+emailA); err == nil {
		t.Fatal("the web session row outlived the account")
	}
}

// The display name is edited on the profile form and the header shows the new one straight
// away; a form sent with the name left empty keeps the name rather than erasing it.
func TestDisplayNameCanBeChanged(t *testing.T) {
	s, fc, _ := newTestServer(t)
	emailA, _ := seedTwoAccounts(fc)
	fc.names["acct-"+emailA] = "Alice"
	a := login(t, s, emailA, "password-A-1")
	if body := authedRequest(s, a, http.MethodGet, "/account", nil).Body.String(); !strings.Contains(body, `value="Alice"`) {
		t.Fatal("the form does not start with the current name")
	}

	rec := authedRequest(s, a, http.MethodPost, "/account/profile", &url.Values{"display_name": {"Leia"}})
	if !strings.Contains(rec.Header().Get("Location"), "profile-saved") {
		t.Fatalf("save: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if body := authedRequest(s, a, http.MethodGet, "/account", nil).Body.String(); !strings.Contains(body, "<h1>Leia</h1>") {
		t.Fatal("the header still shows the old name")
	}
	authedRequest(s, a, http.MethodPost, "/account/profile", &url.Values{"display_name": {""}})
	if fc.names["acct-"+emailA] != "Leia" {
		t.Fatalf("an empty name field erased the name: %q", fc.names["acct-"+emailA])
	}
}

// The friends list says who is online and what they are playing, from the same presence the
// API reads; a friend with no live session shows nothing.
func TestFriendsShowPresence(t *testing.T) {
	s, fc, _ := newTestServer(t)
	emailA, emailB := seedTwoAccounts(fc)
	fc.accounts["c@x.test"], fc.verified["c@x.test"] = "password-C-1", true
	fc.friends = []friendRow{
		{requester: "acct-" + emailA, addressee: "acct-" + emailB, accepted: true},
		{requester: "acct-" + emailA, addressee: "acct-c@x.test", accepted: true},
	}
	fc.presence = map[string]core.Presence{"acct-" + emailB: {Namespace: "switch", TitleID: "0100E65002BB8000", Since: time.Now()}}
	a := login(t, s, emailA, "password-A-1")

	body := authedRequest(s, a, http.MethodGet, "/account", nil).Body.String()
	if strings.Count(body, ">Connected<") != 1 || !strings.Contains(body, "Stardew Valley") {
		t.Fatalf("presence is not shown for exactly the online friend:\n%s", body)
	}
}

// An invitation can be declined from the account page, as from the phone.
func TestDeclineInvitation(t *testing.T) {
	s, fc, _ := newTestServer(t)
	emailA, _ := seedTwoAccounts(fc)
	fc.invitations = []core.PendingInvitation{
		{ID: "inv-1", FromName: "Leia", TitleID: "0100E65002BB8000", ExpiresAt: time.Now().Add(time.Minute)},
		{ID: "inv-2", FromName: "Luke", TitleID: "0100DEADBEEF0000", ExpiresAt: time.Now().Add(time.Minute)},
	}
	a := login(t, s, emailA, "password-A-1")
	body := authedRequest(s, a, http.MethodGet, "/account", nil).Body.String()
	if !strings.Contains(body, `name="invitation_id" value="inv-1"`) {
		t.Fatal("the invitation has no Decline button")
	}
	if !strings.Contains(body, "Stardew Valley") || !strings.Contains(body, "A game") {
		t.Fatal("invitations should show resolved game name or friendly fallback")
	}
	if strings.Contains(body, "0100E65002BB8000") || strings.Contains(body, "0100DEADBEEF0000") {
		t.Fatal("invitations must not expose raw hex title IDs")
	}
	rec := authedRequest(s, a, http.MethodPost, "/account/invitations/decline", &url.Values{"invitation_id": {"inv-1"}})
	if rec.Code != http.StatusSeeOther || len(fc.invitations) != 1 {
		t.Fatalf("decline: %d, %d left", rec.Code, len(fc.invitations))
	}
}

// A block stops a chat message before it reaches the chat service, which only checks
// friendship and would otherwise deliver it: blocking does not end a friendship.
func TestChatSendRefusedWhenBlocked(t *testing.T) {
	s, fc, _ := newTestServer(t)
	sent := 0
	svc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent++
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"message":{"id":1,"body":"hi"}}`))
	}))
	defer svc.Close()
	s.Chat = chat.New(svc.URL, "k")
	emailA, emailB := seedTwoAccounts(fc)
	idA, idB := "acct-"+emailA, "acct-"+emailB
	fc.friends = []friendRow{{requester: idA, addressee: idB, accepted: true}}
	fc.blocks = [][2]string{{idB, idA}}
	a := login(t, s, emailA, "password-A-1")

	rec := authedRequest(s, a, http.MethodPost, "/account/chat/send", &url.Values{"peer": {idB}, "body": {"hi"}})
	if rec.Code != http.StatusSeeOther || !strings.Contains(rec.Header().Get("Location"), "m=chat-blocked") || sent != 0 {
		t.Fatalf("blocked: %d %s, %d sent", rec.Code, rec.Header().Get("Location"), sent)
	}
	if !strings.Contains(flashText("en", "chat-blocked"), "blocked") {
		t.Fatal("the refusal has no words")
	}
	fc.blocks = nil
	rec = authedRequest(s, a, http.MethodPost, "/account/chat/send", &url.Values{"peer": {idB}, "body": {"hi"}})
	if rec.Code != http.StatusSeeOther || strings.Contains(rec.Header().Get("Location"), "m=") || sent != 1 {
		t.Fatalf("unblocked: %d %s, %d sent", rec.Code, rec.Header().Get("Location"), sent)
	}
}

type fakeMii struct{ ver3 []byte }

func (f fakeMii) PrimaryMii(context.Context, string) ([]byte, error) {
	if f.ver3 == nil {
		return nil, core.ErrNotFound
	}
	return f.ver3, nil
}

// The profile shows the account's Mii as a Mii Studio image, and only then lets the page's CSP
// reach Studio; an account with no Mii shows nothing and keeps the strict policy.
func TestProfileShowsTheAccountMii(t *testing.T) {
	s, fc, _ := newTestServer(t)
	emailA, _ := seedTwoAccounts(fc)
	a := login(t, s, emailA, "password-A-1")

	rec := authedRequest(s, a, http.MethodGet, "/account", nil)
	if strings.Contains(rec.Body.String(), "studio.mii.nintendo.com") || strings.Contains(rec.Header().Get("Content-Security-Policy"), "studio.mii") {
		t.Fatal("no Mii configured, but Studio is referenced")
	}

	raw, _ := base64.StdEncoding.DecodeString("AwAAQOlVognnx0GC2/uogAOzuI0n2QAAAEBEAGUAZgBhAHUAbAB0AAAAAAAAAEBAAAAhAQJoRBgmNEYUgRIXaA0AACkAUkhQAAAAAAAAAAAAAAAAAAAAAAAAAAAAAGm9")
	s.Mii = fakeMii{raw}
	rec = authedRequest(s, a, http.MethodGet, "/account", nil)
	if !strings.Contains(rec.Body.String(), "https://studio.mii.nintendo.com/miis/image.png?") ||
		!strings.Contains(rec.Header().Get("Content-Security-Policy"), "img-src 'self' data: https://studio.mii.nintendo.com;") {
		t.Fatalf("Mii not shown: csp %q", rec.Header().Get("Content-Security-Policy"))
	}

	s.Mii = fakeMii{}
	rec = authedRequest(s, a, http.MethodGet, "/account", nil)
	if strings.Contains(rec.Body.String(), "studio.mii.nintendo.com") {
		t.Fatal("account without a Mii shows one")
	}
}

func TestChatActionsPage(t *testing.T) {
	s, fc, _ := newTestServer(t)
	a, b := seedTwoAccounts(fc)
	me, peer := "acct-"+a, "acct-"+b
	fc.friends = []friendRow{{requester: me, addressee: peer, accepted: true}}
	loginA := login(t, s, a, "password-A-1")
	requests := 0
	svc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "POST" {
			if !strings.HasSuffix(r.URL.Path, "/messages/"+peer+"/3") {
				t.Error("wrong peer")
			}
			requests++
			w.Write([]byte(`{"id":3,"revision":7,"edited":true}`))
			return
		}
		if strings.HasSuffix(r.URL.Path, "/conversations") {
			w.Write([]byte(`{"conversations":[]}`))
			return
		}
		w.Write([]byte(`{"messages":[{"id":3,"from_account":"` + me + `","kind":"text","body":"</textarea><script>alert(1)</script>","edited":true,"pinned":true,"sender_reactions":["👩🏽‍💻","🎮"],"recipient_reactions":["🔥"]},{"id":4,"reply_to":3,"recipient_reactions":["🦊"],"from_account":"` + peer + `","kind":"text","body":"other"},{"id":5,"from_account":"` + me + `","kind":"text","deleted":true}]}`))
	}))
	defer svc.Close()
	s.Chat = chat.New(svc.URL, "k")
	rec := authedRequest(s, loginA, "GET", "/account/chat?with="+url.QueryEscape(peer), nil)
	html := rec.Body.String()
	if !strings.Contains(html, "Pinned on this page (1)") || strings.Count(html, `href="#dm-3"`) != 2 {
		t.Fatal("missing pin or reply link")
	}
	for _, glyph := range []string{"🎮", "👩🏽‍💻", "🦊"} {
		if !strings.Contains(html, "Remove "+glyph) {
			t.Fatal("missing own reaction", glyph)
		}
	}
	if strings.Contains(html, "Remove 🔥") || !strings.Contains(html, "🔥") {
		t.Fatal("other participant reaction misattributed")
	}
	if rec.Code != 200 || strings.Count(html, "Message actions") != 2 || strings.Count(html, "Save edit") != 1 || strings.Contains(html, "<script>alert(1)") || !strings.Contains(html, "Message deleted") {
		t.Fatalf("invalid DM actions (%d), actions=%d", rec.Code, strings.Count(html, "Message actions"))
	}
	rec = authedRequest(s, loginA, "POST", "/account/chat/send", &url.Values{"peer": {peer}, "action": {"edit"}, "body": {"updated"}, "id": {"3"}})
	if rec.Code != 303 || requests != 1 {
		t.Fatal(rec.Code, requests)
	}
}

func TestGroupInbox(t *testing.T) {
	s, fc, _ := newTestServer(t)
	a, b := seedTwoAccounts(fc)
	me, peer := "acct-"+a, "acct-"+b
	fc.friends = []friendRow{{requester: me, addressee: peer, accepted: true}}
	loginA := login(t, s, a, "password-A-1")
	svc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"groups":[{"id":"one","joined":true,"title":"Our group"},{"id":"two","title":"New invite"}],"members":["first","second"],"messages":[{"id":44,"body":"<script>test</script>"}]}`))
	}))
	defer svc.Close()
	s.Chat = chat.New(svc.URL, "k")
	rec := authedRequest(s, loginA, "GET", "/account/chat/groups?room=one", nil)
	html := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(html, "New invite") || !strings.Contains(html, "Mark as read") || strings.Contains(html, "<script>test</script>") {
		t.Fatal("group inbox invalid", rec.Code)
	}
	if strings.Contains(html, "Manage group") {
		t.Fatal("owner controls visible to member")
	}
	ownerSvc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var cmd chat.GroupCommand
		if err := json.NewDecoder(r.Body).Decode(&cmd); err != nil {
			t.Error(err)
		}
		if cmd.Action == "send" {
			if cmd.Filename != "test.txt" || len(cmd.Attachment) != 1<<20 {
				t.Error("missing file")
			}
			w.Write([]byte(`{"room":"one"}`))
			return
		}
		if cmd.Action == "download" {
			if cmd.Message != 44 || cmd.Room != "one" {
				t.Error("wrong file request")
			}
			w.Write([]byte(`{"filename":"race.txt","attachment":"b2s="}`))
			return
		}
		if cmd.Action == "transfer" {
			if cmd.Target != peer || cmd.Room != "one" {
				t.Error("wrong group target")
			}
			w.Write([]byte(`{"room":"one"}`))
			return
		}
		if cmd.Action == "history" && cmd.Pins && cmd.Query != "night" {
			t.Error("missing search term")
		}
		w.Write([]byte(`{"groups":[{"id":"one","mine":true,"joined":true,"title":"Our group"}],"owner":"` + me + `","title":"Our group","members":["` + me + `","` + peer + `"],"messages":[{"id":44,"author":"` + me + `","body":"night","filename":"race.txt","reply_to":3,"preview":"<script>original</script>","reactions":{"👍":2},"mine":["👍"],"pinned":true},{"id":3,"author":"` + peer + `","body":"hello"}]}`))
	}))
	defer ownerSvc.Close()
	s.Chat = chat.New(ownerSvc.URL, "k")
	for _, valid := range []bool{false, true} {
		var data bytes.Buffer
		writer := multipart.NewWriter(&data)
		writer.WriteField("action", "send")
		writer.WriteField("room", "one")
		var session string
		for _, cookie := range loginA.Result().Cookies() {
			if cookie.Name == "opak_session" {
				session = cookie.Value
			}
		}
		if valid {
			writer.WriteField("csrf", s.Sessions.CSRFToken(session))
		}
		part, e := writer.CreateFormFile("file", "test.txt")
		if e != nil {
			t.Fatal(e)
		}
		part.Write(bytes.Repeat([]byte("x"), 1<<20))
		writer.Close()
		req := httptest.NewRequest("POST", groupPath, &data)
		req.AddCookie(&http.Cookie{Name: "opak_session", Value: session})
		req.Header.Set("Content-Type", writer.FormDataContentType())
		result := httptest.NewRecorder()
		s.Handler().ServeHTTP(result, req)
		if !valid && result.Code != 403 || valid && (result.Code != 303 || result.Header().Get("Location") != groupPath+"?room=one") {
			t.Fatalf("multipart csrf=%v: %v", valid, result.Code)
		}
	}
	rec = authedRequest(s, loginA, "GET", "/account/chat/groups?room=one", nil)
	html = rec.Body.String()
	for _, want := range []string{"Download race.txt", "multipart/form-data", "Remove 👍", "Save changes", "Unpin", "Write a reply", "Manage group", "Confirm transfer", "Remove and delete messages", `value="close"`, `value="rename"`} {
		if !strings.Contains(html, want) {
			t.Fatalf("missing owner control %q", want)
		}
	}
	if strings.Count(html, "Delete for everyone") != 1 || strings.Contains(html, "<script>original</script>") {
		t.Fatal("unsafe message actions")
	}
	rec = authedRequest(s, loginA, "POST", groupPath, &url.Values{"action": {"download"}, "message": {"44"}, "room": {"one"}})
	if rec.Code != 200 || rec.Body.String() != "ok" || rec.Header().Get("Cache-Control") != "private, no-store" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("unsafe download")
	}
	rec = authedRequest(s, loginA, "POST", groupPath+"?room=one&pins=1", &url.Values{"action": {"search"}, "query": {"night"}})
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Pinned messages") || strings.Contains(rec.Body.String(), "Mark as read") {
		t.Fatal("filtered view allowed clearing unread")
	}
	rec = authedRequest(s, loginA, "POST", groupPath, &url.Values{"action": {"transfer"}, "room": {"one"}, "target": {peer}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != groupPath+"?room=one" {
		t.Fatal("owner form did not reach service", rec.Code)
	}

}

func TestAccountAvatarPickerPresetsAndShopIcons(t *testing.T) {
	s, fc, db := newTestServer(t)
	emailA, _ := seedTwoAccounts(fc)
	a := login(t, s, emailA, "password-A-1")

	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, image.NewRGBA(image.Rect(0, 0, 16, 16))); err != nil {
		t.Fatal(err)
	}
	st := rewardstest.NewState()
	st.Owned["icon-tabby"] = true
	st.Owned["badge-founder"] = true
	st.ThemeAssets = map[string]string{"icon-tabby": pngBuf.String()}
	s.Rewards = rewardstest.New(t, st)

	body := authedRequest(s, a, http.MethodGet, "/account", nil).Body.String()
	for _, want := range []string{
		`/media/avatars/preset/aurora.png?v=3`,
		`name="reward_item" value="icon-tabby"`,
		`/account/rewards/preview/icon-tabby`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("/account lacks %q", want)
		}
	}
	for _, notWant := range []string{`value="icon-ember-fox"`, `value="badge-founder"`} {
		if strings.Contains(body, notWant) {
			t.Errorf("/account unexpectedly rendered %q", notWant)
		}
	}

	// Unowned shop icon is rejected with 403.
	rec := authedRequest(s, a, http.MethodPost, "/account/avatar", &url.Values{"reward_item": {"icon-ember-fox"}})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("unowned shop icon: got %d %s", rec.Code, rec.Body.String())
	}

	// Owned shop icon updates avatar, stamps media row, and equips profile_icon.
	rec = authedRequest(s, a, http.MethodPost, "/account/avatar", &url.Values{"reward_item": {"icon-tabby"}})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/account?m=saved" {
		t.Fatalf("owned shop icon: got %d %s", rec.Code, rec.Header().Get("Location"))
	}
	if st.Equipped["profile_icon"] != "icon-tabby" {
		t.Fatalf("profile_icon not equipped: %q", st.Equipped["profile_icon"])
	}
	if _, err := s.Media.Avatar(context.Background(), "acct-"+emailA, media.SizeSmall); err != nil {
		t.Fatalf("avatar not stored: %v", err)
	}
	if _, err := db.GetMedia(context.Background(), "acct-"+emailA, "avatar"); err != nil {
		t.Fatalf("media row not stamped: %v", err)
	}

	// Multipart form with an unselected browser file input still applies preset and reward_item.
	cookie := cookieFrom(t, a)
	csrf := s.Sessions.CSRFToken(cookie.Value)
	for _, field := range [][2]string{{"preset", "aurora"}, {"reward_item", "icon-tabby"}} {
		var mb bytes.Buffer
		mw := multipart.NewWriter(&mb)
		_ = mw.WriteField("csrf", csrf)
		_ = mw.WriteField(field[0], field[1])
		_, _ = mw.CreateFormFile("avatar", "") // empty browser file input
		_ = mw.Close()
		req := httptest.NewRequest(http.MethodPost, "/account/avatar", &mb)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.AddCookie(cookie)
		res := httptest.NewRecorder()
		s.Handler().ServeHTTP(res, req)
		if res.Code != http.StatusSeeOther || res.Header().Get("Location") != "/account?m=saved" {
			t.Fatalf("multipart %s=%s with empty file: %d %s", field[0], field[1], res.Code, res.Body.String())
		}
	}

	// Also verify stamps are populated cleanly on DB updates.
	before := time.Now().Add(-time.Minute).UTC()
	_ = db.UpsertMedia(context.Background(), store.MediaRecord{AccountID: "acct-" + emailA, Kind: "avatar", UpdatedAt: before})
	rec = authedRequest(s, a, http.MethodPost, "/account/avatar", &url.Values{"reward_item": {"icon-tabby"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("re-apply shop icon: %d", rec.Code)
	}
	gotMeta, err := db.GetMedia(context.Background(), "acct-"+emailA, "avatar")
	if err != nil || !gotMeta.UpdatedAt.After(before) {
		t.Fatalf("media row timestamp not updated: %+v err=%v", gotMeta, err)
	}
}

func TestAccountPresenceAudienceSetting(t *testing.T) {
	s, fc, db := newTestServer(t)
	emailA, _ := seedTwoAccounts(fc)
	a := login(t, s, emailA, "password-A-1")

	body := authedRequest(s, a, http.MethodGet, "/account", nil).Body.String()
	if !strings.Contains(body, `id="presence-audience"`) || !strings.Contains(body, `<option value="community" selected>`) {
		t.Fatalf("expected /account privacy form to default to community:\n%s", body)
	}

	for _, audience := range []string{"nobody", "friends", "community"} {
		rec := authedRequest(s, a, http.MethodPost, "/account/presence", &url.Values{"audience": {audience}})
		if rec.Code != http.StatusSeeOther || !strings.Contains(rec.Header().Get("Location"), "presence-saved") {
			t.Fatalf("save audience=%s: code=%d loc=%q", audience, rec.Code, rec.Header().Get("Location"))
		}
		st, err := db.CommunityStatuses(context.Background(), []string{"acct-" + emailA})
		if err != nil || st["acct-"+emailA].EffectiveAudience() != audience || st["acct-"+emailA].Status() != "" {
			t.Fatalf("audience=%s stored=%+v err=%v", audience, st, err)
		}
		page := authedRequest(s, a, http.MethodGet, "/account", nil).Body.String()
		wantSelected := fmt.Sprintf(`<option value="%s" selected>`, audience)
		if !strings.Contains(page, wantSelected) {
			t.Fatalf("expected %s selected after save", wantSelected)
		}
	}

	bad := authedRequest(s, a, http.MethodPost, "/account/presence", &url.Values{"audience": {"strangers"}})
	if bad.Code != http.StatusSeeOther || !strings.Contains(bad.Header().Get("Location"), "presence-failed") {
		t.Fatalf("invalid audience: code=%d loc=%q", bad.Code, bad.Header().Get("Location"))
	}
}

func TestFriendActionsRequireConfirmation(t *testing.T) {
	s, fc, _ := newTestServer(t)
	emailA, emailB := seedTwoAccounts(fc)
	friendID := "acct-" + emailB
	fc.friends = []friendRow{
		{requester: "acct-" + emailA, addressee: friendID, accepted: true},
	}
	a := login(t, s, emailA, "password-A-1")

	body := authedRequest(s, a, http.MethodGet, "/account", nil).Body.String()
	for _, want := range []string{
		fmt.Sprintf(`action="/account/friends/remove" class="inline" data-confirm="Remove %s from your friends list?"`, friendID),
		fmt.Sprintf(`action="/account/friends/block" class="inline" data-confirm="Block %s? They will not be able to send you requests, messages or invitations."`, friendID),
		fmt.Sprintf(`aria-label="Remove %s"`, friendID),
		fmt.Sprintf(`aria-label="Block %s"`, friendID),
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %q in /account body", want)
		}
	}
}
