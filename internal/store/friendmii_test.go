package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestMemoryFriendMiiStore(t *testing.T) {
	ctx := context.Background()
	m := NewMemory()

	l1 := FriendMiiLink{
		AccountID:   "acct-1",
		PairwiseSub: "sub-1",
		PartnerSub:  "fm_op_aaaaaaaaaaaaaaaa",
		Username:    "alice",
		ShareAvatar: false,
	}
	if err := m.LinkFriendMii(ctx, l1); err != nil {
		t.Fatalf("LinkFriendMii: %v", err)
	}
	got, err := m.FriendMiiLinkByAccount(ctx, "acct-1")
	if err != nil || got.Username != "alice" || got.ShareAvatar {
		t.Fatalf("unexpected stored link: %+v %v", got, err)
	}
	origLinkedAt := got.LinkedAt

	// Idempotent relink of same pair updates username & share_avatar and keeps linked_at.
	l1.Username = "alice2"
	l1.ShareAvatar = true
	if err := m.LinkFriendMii(ctx, l1); err != nil {
		t.Fatalf("idempotent relink: %v", err)
	}
	got, _ = m.FriendMiiLinkBySub(ctx, "sub-1")
	if got.Username != "alice2" || !got.ShareAvatar || !got.LinkedAt.Equal(origLinkedAt) {
		t.Fatalf("unexpected relinked row: %+v", got)
	}

	// Conflict: another OpenPak account tries same partner_sub.
	err = m.LinkFriendMii(ctx, FriendMiiLink{
		AccountID:   "acct-2",
		PairwiseSub: "sub-2",
		PartnerSub:  "fm_op_aaaaaaaaaaaaaaaa",
		Username:    "mallory",
	})
	if !errors.Is(err, ErrFriendMiiPartnerTaken) {
		t.Fatalf("expected ErrFriendMiiPartnerTaken, got %v", err)
	}

	// Conflict: same OpenPak account tries different partner_sub.
	err = m.LinkFriendMii(ctx, FriendMiiLink{
		AccountID:   "acct-1",
		PairwiseSub: "sub-1",
		PartnerSub:  "fm_op_bbbbbbbbbbbbbbbb",
		Username:    "alice-alt",
	})
	if !errors.Is(err, ErrFriendMiiAccountTaken) {
		t.Fatalf("expected ErrFriendMiiAccountTaken, got %v", err)
	}

	// Patch username checks partner_sub match.
	if err := m.UpdateFriendMiiUsername(ctx, "sub-1", "fm_op_wrongwrongwrong1", "x"); !errors.Is(err, ErrFriendMiiMismatch) {
		t.Fatalf("expected ErrFriendMiiMismatch, got %v", err)
	}
	if err := m.UpdateFriendMiiUsername(ctx, "sub-1", "fm_op_aaaaaaaaaaaaaaaa", "alice3"); err != nil {
		t.Fatalf("UpdateFriendMiiUsername: %v", err)
	}

	// Unlink by sub enforces partner_sub match.
	if _, err := m.UnlinkFriendMiiBySub(ctx, "sub-1", "fm_op_wrongwrongwrong1"); !errors.Is(err, ErrFriendMiiMismatch) {
		t.Fatalf("expected ErrFriendMiiMismatch on unlink, got %v", err)
	}
	removed, err := m.UnlinkFriendMiiBySub(ctx, "sub-1", "fm_op_aaaaaaaaaaaaaaaa")
	if err != nil || removed.Username != "alice3" {
		t.Fatalf("UnlinkFriendMiiBySub: %+v %v", removed, err)
	}

	// Re-link then EraseAccount clears it.
	_ = m.LinkFriendMii(ctx, l1)
	if err := m.EraseAccount(ctx, "acct-1"); err != nil {
		t.Fatalf("EraseAccount: %v", err)
	}
	if _, err := m.FriendMiiLinkByAccount(ctx, "acct-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected link erased, got %v", err)
	}

	// Outbox enqueue deduplicates event_id and respects next_attempt_at.
	now := time.Now().UTC()
	wh := PartnerWebhook{EventID: "evt-1", Partner: "friendmii", EventType: "link.revoked", Payload: []byte(`{}`), NextAttemptAt: now}
	_ = m.EnqueuePartnerWebhook(ctx, wh)
	_ = m.EnqueuePartnerWebhook(ctx, wh)
	due, _ := m.DuePartnerWebhooks(ctx, "friendmii", now, 10)
	if len(due) != 1 {
		t.Fatalf("expected 1 deduplicated webhook, got %d", len(due))
	}
	id := due[0].ID
	_ = m.RetryPartnerWebhook(ctx, id, 1, now.Add(time.Minute), "boom")
	due, _ = m.DuePartnerWebhooks(ctx, "friendmii", now, 10)
	if len(due) != 0 {
		t.Fatalf("expected 0 due before retry time, got %d", len(due))
	}
	_ = m.DeletePartnerWebhook(ctx, id)
	due, _ = m.DuePartnerWebhooks(ctx, "friendmii", now.Add(2*time.Minute), 10)
	if len(due) != 0 {
		t.Fatalf("expected 0 webhooks after delete, got %d", len(due))
	}
}
