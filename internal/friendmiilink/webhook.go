package friendmiilink

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/openpak/website/internal/store"
)

const (
	EventLinkRevoked = "link.revoked"

	ReasonUserUnlinked       = "user_unlinked"
	ReasonAccountBanned      = "account_banned"
	ReasonAccountDeleted     = "account_deleted"
	ReasonEligibilityChanged = "eligibility_changed"
)

var retryBackoffs = []time.Duration{
	30 * time.Second,
	2 * time.Minute,
	10 * time.Minute,
	30 * time.Minute,
	1 * time.Hour,
	2 * time.Hour,
	4 * time.Hour,
	8 * time.Hour,
}

type revokedWebhookPayload struct {
	EventID    string `json:"event_id"`
	Event      string `json:"event"`
	OccurredAt string `json:"occurred_at"`
	Sub        string `json:"sub"`
	PartnerSub string `json:"partner_sub"`
	Reason     string `json:"reason"`
}

// RevokeAccount removes any active FriendMii link for accountID and enqueues a
// signed link.revoked webhook for FriendMii. Returns (link, true, nil) when a
// link existed and was removed, or (zero, false, nil) when none was linked.
func (s *Service) RevokeAccount(ctx context.Context, db store.FriendMiiStore, accountID, reason string) (store.FriendMiiLink, bool, error) {
	if db == nil || accountID == "" {
		return store.FriendMiiLink{}, false, nil
	}
	l, err := db.UnlinkFriendMiiByAccount(ctx, accountID)
	if errors.Is(err, store.ErrNotFound) {
		return store.FriendMiiLink{}, false, nil
	}
	if err != nil {
		return store.FriendMiiLink{}, false, err
	}
	if s != nil {
		if err := s.EnqueueRevoked(ctx, db, l.PairwiseSub, l.PartnerSub, reason); err != nil {
			return l, true, err
		}
	}
	return l, true, nil
}

// EnqueueRevoked writes a link.revoked event to the durable partner webhook outbox.
func (s *Service) EnqueueRevoked(ctx context.Context, db store.FriendMiiStore, sub, partnerSub, reason string) error {
	if s == nil || db == nil || s.webhookURL == "" {
		return nil
	}
	eventID := newUUIDv4()
	now := s.now().UTC()
	raw, err := json.Marshal(revokedWebhookPayload{
		EventID:    eventID,
		Event:      EventLinkRevoked,
		OccurredAt: now.Format(time.RFC3339),
		Sub:        sub,
		PartnerSub: partnerSub,
		Reason:     reason,
	})
	if err != nil {
		return err
	}
	return db.EnqueuePartnerWebhook(ctx, store.PartnerWebhook{
		EventID:       eventID,
		Partner:       PartnerName,
		EventType:     EventLinkRevoked,
		Payload:       raw,
		NextAttemptAt: now,
		CreatedAt:     now,
	})
}

// RunOutbox periodically drains due FriendMii webhooks until ctx is cancelled.
func (s *Service) RunOutbox(ctx context.Context, db store.FriendMiiStore, log *slog.Logger) {
	if s == nil || db == nil || s.webhookURL == "" {
		return
	}
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		s.DeliverPending(ctx, db, log)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// DeliverPending attempts delivery of currently due webhooks in the outbox.
func (s *Service) DeliverPending(ctx context.Context, db store.FriendMiiStore, log *slog.Logger) {
	if s == nil || db == nil || s.webhookURL == "" {
		return
	}
	now := s.now().UTC()
	items, err := db.DuePartnerWebhooks(ctx, PartnerName, now, WebhookBatchSize)
	if err != nil {
		if log != nil {
			log.Error("friendmii: outbox query", "err", err)
		}
		return
	}
	for _, item := range items {
		if err := s.deliverOne(ctx, item); err == nil {
			_ = db.DeletePartnerWebhook(ctx, item.ID)
			continue
		} else {
			attempts := item.Attempts + 1
			if !item.CreatedAt.IsZero() && now.Sub(item.CreatedAt) >= WebhookMaxAge {
				if log != nil {
					log.Warn("friendmii: dropping expired webhook", "event_id", item.EventID, "attempts", attempts, "err", err)
				}
				_ = db.DeletePartnerWebhook(ctx, item.ID)
				continue
			}
			delay := retryBackoffs[min(attempts-1, len(retryBackoffs)-1)]
			_ = db.RetryPartnerWebhook(ctx, item.ID, attempts, now.Add(delay), err.Error())
			if log != nil {
				log.Warn("friendmii: webhook delivery failed; will retry", "event_id", item.EventID, "attempts", attempts, "next_in", delay.String(), "err", err)
			}
		}
	}
}

func (s *Service) deliverOne(ctx context.Context, item store.PartnerWebhook) error {
	u, err := url.Parse(s.webhookURL)
	if err != nil {
		return err
	}
	reqCtx, cancel := context.WithTimeout(ctx, WebhookTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, s.webhookURL, bytes.NewReader(item.Payload))
	if err != nil {
		return err
	}
	ts, sig := Sign(s.webhookSecret, s.now(), http.MethodPost, u.Path, item.Payload)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(HeaderEventID, item.EventID)
	req.Header.Set(HeaderKeyID, s.webhookKeyID)
	req.Header.Set(HeaderTimestamp, ts)
	req.Header.Set(HeaderSignature, sig)

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	return nil
}

func newUUIDv4() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
