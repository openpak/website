package push

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/store"
)

type fakeEvents struct {
	events []core.Event // in version order, like the core's stream
}

// Poll is faithful to the core's PollEvents: oldest first, at most limit, and
// max_version is the last one returned (or since, if none) — not the stream's head.
func (f *fakeEvents) Poll(_ context.Context, since uint64, limit int32) ([]core.Event, uint64, error) {
	var out []core.Event
	max := since
	for _, e := range f.events {
		if e.Version > since && len(out) < int(limit) {
			out = append(out, e)
			max = e.Version
		}
	}
	return out, max, nil
}

type fakeIdentity struct{}

func (fakeIdentity) GetAccount(_ context.Context, id string) (core.Account, error) {
	return core.Account{ID: id, DisplayName: "Leia"}, nil
}
func (fakeIdentity) VerifyPasswordByID(_ context.Context, _, _ string) (bool, error) {
	return false, nil
}
func (fakeIdentity) VerifySecondFactor(_ context.Context, _, _, _ string) error { return nil }
func (fakeIdentity) RequestDeletion(_ context.Context, _ string) error          { return nil }

type fakeInvites struct {
	pending        []core.PendingInvitation
	players        []core.TitlePlayers
	networkPlayers map[string]int
	totalPlayers   int
}

func (f *fakeInvites) ListPending(_ context.Context, _ string) ([]core.PendingInvitation, error) {
	return f.pending, nil
}
func (f *fakeInvites) Decline(_ context.Context, _, _ string) (bool, error) { return true, nil }
func (f *fakeInvites) PlayerCounts(_ context.Context) ([]core.TitlePlayers, map[string]int, int, error) {
	return f.players, f.networkPlayers, f.totalPlayers, nil
}
func (f *fakeInvites) Presence(_ context.Context, _ []string) (map[string]core.Presence, error) {
	return nil, nil
}

type sent struct{ token, title, body string }

type fakeSender struct {
	sent []sent
	gone map[string]bool
}

func (f *fakeSender) Send(_ context.Context, token, title, body string, _ map[string]string) error {
	if f.gone[token] {
		return ErrGone
	}
	f.sent = append(f.sent, sent{token, title, body})
	return nil
}

func newNotifier(t *testing.T, ev *fakeEvents, inv *fakeInvites, s Sender) (*Notifier, store.Store) {
	t.Helper()
	db := store.NewMemory()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	return NewNotifier(ev, fakeIdentity{}, inv, db, s, log), db
}

// The first run of a deployment must not treat the whole event history as
// unread: every friend request ever made would arrive at once on someone's
// lock screen.
func TestFirstRunDoesNotReplayHistory(t *testing.T) {
	// A history more than one page deep: the head is 42, not the first page's end.
	ev := &fakeEvents{events: []core.Event{
		{Version: 7, Type: "friend_requested", AccountID: "a", SubjectID: "b"},
		{Version: 42, Type: "friend_requested", AccountID: "a", SubjectID: "c"},
	}}
	s := &fakeSender{}
	n, db := newNotifier(t, ev, &fakeInvites{}, s)
	if err := db.SavePushToken(context.Background(), "a", "tok-a", "fcm"); err != nil {
		t.Fatal(err)
	}
	if err := n.start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := n.tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(s.sent) != 0 {
		t.Fatalf("history was replayed as notifications: %+v", s.sent)
	}
	if v, _ := db.PushCursor(context.Background()); v != 42 {
		t.Fatalf("cursor = %d, want the present (42)", v)
	}
}

func TestNotifiesOnFriendRequestAndInvitation(t *testing.T) {
	ctx := context.Background()
	ev := &fakeEvents{}
	inv := &fakeInvites{pending: []core.PendingInvitation{
		{ID: "inv-9", FromName: "Han", TitleID: "0100E65002BB8000", ExpiresAt: time.Now().Add(time.Minute)},
	}}
	s := &fakeSender{}
	n, db := newNotifier(t, ev, inv, s)
	_ = db.SavePushToken(ctx, "a", "tok-a", "fcm")
	_ = db.SetPushCursor(ctx, 100) // already caught up; only new events count

	ev.events = []core.Event{
		{Version: 101, Type: "friend_requested", AccountID: "a", SubjectID: "b"},
		{Version: 102, Type: "invitation_sent", AccountID: "a", SubjectID: "inv-9"},
		{Version: 103, Type: "account_banned", AccountID: "a"}, // not notifiable
	}
	if err := n.tick(ctx); err != nil {
		t.Fatal(err)
	}
	if len(s.sent) != 2 {
		t.Fatalf("want two notifications, got %+v", s.sent)
	}
	if s.sent[0].title != "Friend request" || s.sent[0].body != "Leia wants to be friends" {
		t.Errorf("friend request text: %+v", s.sent[0])
	}
	if s.sent[1].title != "Invitation" || s.sent[1].body != "Han invited you to play" {
		t.Errorf("invitation text: %+v", s.sent[1])
	}
	if v, _ := db.PushCursor(ctx); v != 103 {
		t.Errorf("cursor = %d, want 103", v)
	}
	// A second tick with nothing new sends nothing again.
	if err := n.tick(ctx); err != nil {
		t.Fatal(err)
	}
	if len(s.sent) != 2 {
		t.Errorf("events were re-notified: %+v", s.sent)
	}
}

// A token the transport says is dead is forgotten, or every future
// notification retries an uninstalled app forever.
func TestDeadTokenIsForgotten(t *testing.T) {
	ctx := context.Background()
	ev := &fakeEvents{events: []core.Event{
		{Version: 5, Type: "friend_requested", AccountID: "a", SubjectID: "b"},
	}}
	s := &fakeSender{gone: map[string]bool{"dead": true}}
	n, db := newNotifier(t, ev, &fakeInvites{}, s)
	_ = db.SavePushToken(ctx, "a", "dead", "fcm")
	_ = db.SavePushToken(ctx, "a", "live", "fcm")
	_ = db.SetPushCursor(ctx, 4)

	if err := n.tick(ctx); err != nil {
		t.Fatal(err)
	}
	if len(s.sent) != 1 || s.sent[0].token != "live" {
		t.Fatalf("the live install should still be notified: %+v", s.sent)
	}
	toks, _ := db.PushTokensForAccount(ctx, "a")
	if len(toks) != 1 || toks[0].Token != "live" {
		t.Fatalf("dead token was kept: %+v", toks)
	}
}

// One failing send must not stall the cursor, or a single bad token freezes
// notifications for everyone.
func TestOneFailureDoesNotStallTheCursor(t *testing.T) {
	ctx := context.Background()
	ev := &fakeEvents{events: []core.Event{
		{Version: 9, Type: "friend_requested", AccountID: "a", SubjectID: "b"},
	}}
	n, db := newNotifier(t, ev, &fakeInvites{}, senderFunc(func() error {
		return errors.New("transport is down")
	}))
	_ = db.SavePushToken(ctx, "a", "tok", "fcm")
	_ = db.SetPushCursor(ctx, 8)
	if err := n.tick(ctx); err != nil {
		t.Fatal(err)
	}
	if v, _ := db.PushCursor(ctx); v != 9 {
		t.Errorf("cursor = %d, want it to advance past a failed send", v)
	}
}

type senderFunc func() error

func (f senderFunc) Send(context.Context, string, string, string, map[string]string) error {
	return f()
}

func TestChatAlertOnlyReachesRecipient(t *testing.T) {
	ctx := context.Background()
	sender := &fakeSender{}
	n, db := newNotifier(t, &fakeEvents{}, &fakeInvites{}, sender)
	for _, user := range []string{"recipient", "other"} {
		if err := db.SavePushToken(ctx, user, "device-"+user, "fcm"); err != nil {
			t.Fatal(err)
		}
	}
	if err := n.Chat(ctx, "recipient"); err != nil {
		t.Fatal(err)
	}
	if len(sender.sent) != 1 || sender.sent[0] != (sent{"device-recipient", "OpenPak", "You have a new message"}) {
		t.Fatalf("unexpected alerts: %+v", sender.sent)
	}
}

type callCapture struct {
	t     *testing.T
	count int
}

func (s *callCapture) Send(_ context.Context, token, title, body string, data map[string]string) error {
	s.count++
	if token != "tok" || title != "OpenPak" || body != "Incoming voice call" || len(data) != 1 || data["type"] != "call" {
		s.t.Fatal("unexpected notification")
	}
	raw, _ := json.Marshal(messagePayload(token, title, body, data))
	for _, part := range []string{`"ttl":"0s"`, `"apns-expiration":"0"`, `"priority":"high"`} {
		if !strings.Contains(string(raw), part) {
			s.t.Fatal(string(raw))
		}
	}
	return nil
}
func TestPrivateCallNotification(t *testing.T) {
	c := &callCapture{t: t}
	n, db := newNotifier(t, &fakeEvents{}, &fakeInvites{}, c)
	ctx := context.Background()
	if err := db.SavePushToken(ctx, "recipient", "tok", "fcm"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"unknown", "recipient"} {
		if err := n.Call(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	if c.count != 1 {
		t.Fatal("unexpected audience")
	}
	if len(messagePayload("token", "title", "body", map[string]string{"type": "message"})["message"].(map[string]any)) != 3 {
		t.Fatal("chat delivery changed")
	}
}

type communityCapture struct {
	t     *testing.T
	count int
}

func (s *communityCapture) Send(_ context.Context, token, title, body string, data map[string]string) error {
	s.count++
	if token != "device-recipient" || title != "OpenPak Community" || body != "You have a new message" || len(data) != 1 || data["type"] != "community_dm" {
		s.t.Fatal("incorrect Community recipient or payload")
	}
	return nil
}
func TestCommunityDM(t *testing.T) {
	ctx := context.Background()
	sender := &communityCapture{t: t}
	n, db := newNotifier(t, &fakeEvents{}, &fakeInvites{}, sender)
	for _, user := range []string{"recipient", "other"} {
		if err := db.SavePushToken(ctx, user, "device-"+user, "fcm"); err != nil {
			t.Fatal(err)
		}
	}
	if err := n.CommunityDM(ctx, "recipient"); err != nil || sender.count != 1 {
		t.Fatal("DM alert missing")
	}
}

type reassignDuringSend struct{ db store.Store }

func (s reassignDuringSend) Send(ctx context.Context, token, title, body string, data map[string]string) error {
	if err := s.db.SavePushToken(ctx, "second", token, "fcm"); err != nil {
		return err
	}
	return ErrGone
}

func TestCommunityDMDelayedGone(t *testing.T) {
	ctx := context.Background()
	n, db := newNotifier(t, &fakeEvents{}, &fakeInvites{}, nil)
	n.Sender = reassignDuringSend{db}
	if err := db.SavePushToken(ctx, "first", "device-recipient", "fcm"); err != nil {
		t.Fatal(err)
	}
	if err := n.CommunityDM(ctx, "first"); err != nil {
		t.Fatal(err)
	}
	sender := &communityCapture{t: t}
	n.Sender = sender
	if err := n.CommunityDM(ctx, "first"); err != nil || sender.count != 0 {
		t.Fatal("old owner still receives alerts")
	}
	if err := n.CommunityDM(ctx, "second"); err != nil || sender.count != 1 {
		t.Fatal("new owner lost alerts after previous delivery failed")
	}
}
