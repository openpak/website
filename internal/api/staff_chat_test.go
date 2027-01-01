package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestStaffChatFluxerBridge(t *testing.T) {
	s, fc, _, _, normalTok, _, _ := setupStaffProfileHarness(t)
	s.StaffPilot = true
	fc.twoFactor["admin@x.test"] = true
	rec := do(t, s, "POST", "/api/v1/staff/token/2fa", "", map[string]string{"challenge": "ch-admin@x.test", "code": fakeTOTP})
	var staff struct{ Token string }
	_ = json.Unmarshal(rec.Body.Bytes(), &staff)

	// 1. Regular bearer rejected.
	if r := do(t, s, "POST", "/api/v1/staff/chat", normalTok, map[string]any{"action": "history"}); r.Code != 403 {
		t.Fatalf("normal token: got %d want 403", r.Code)
	}

	// 2. Unconfigured channel fails closed (never falls back to public channel).
	if r := do(t, s, "POST", "/api/v1/staff/chat", staff.Token, map[string]any{"action": "history"}); r.Code != 503 || !strings.Contains(r.Body.String(), "staff_chat_unconfigured") {
		t.Fatalf("unconfigured: got %d %s", r.Code, r.Body.String())
	}

	// 3. Mock authoritative Fluxer server with 64-bit string snowflakes & private overwrites.
	const (
		guildID   = CanonicalFluxerGuildID
		channelID = "1582520607717720999"
		msgID1    = "1589000000000000101" // exceeds JS Number.MAX_SAFE_INTEGER
		msgID2    = "1589000000000000102"
	)
	var mu sync.Mutex
	isPrivate := true
	msgs := []map[string]any{
		{
			"id":         msgID1,
			"channel_id": channelID,
			"content":    "Initial staff note",
			"timestamp":  "2027-01-01T10:00:00Z",
			"pinned":     false,
			"author":     map[string]any{"id": "900719925474099311", "username": "tobagin"},
		},
	}
	fluxer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bot secret-fluxer-token" {
			w.WriteHeader(401)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/v1/channels/"+channelID:
			deny := "1024"
			if !isPrivate {
				deny = "0"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":       channelID,
				"guild_id": guildID,
				"name":     "staff-ops",
				"type":     0,
				"permission_overwrites": []map[string]string{
					{"id": guildID, "deny": deny, "allow": "0"},
				},
			})
		case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/api/v1/channels/"+channelID+"/messages"):
			_ = json.NewEncoder(w).Encode(msgs)
		case r.Method == "POST" && r.URL.Path == "/api/v1/channels/"+channelID+"/messages":
			var in map[string]any
			_ = json.NewDecoder(r.Body).Decode(&in)
			if _, hasExtra := in["openpak_author"]; hasExtra {
				w.WriteHeader(400)
				return
			}
			if n, ok := in["nonce"].(string); ok && len(n) > 25 {
				w.WriteHeader(400)
				return
			}
			created := map[string]any{
				"id":         msgID2,
				"channel_id": channelID,
				"content":    in["content"],
				"timestamp":  "2027-01-01T10:05:00Z",
				"pinned":     false,
				"nonce":      in["nonce"],
				"author":     map[string]any{"id": "900719925474099311", "username": "tobagin"},
			}
			if ref, ok := in["message_reference"].(map[string]any); ok {
				created["message_reference"] = ref
			}
			msgs = append(msgs, created)
			_ = json.NewEncoder(w).Encode(created)
		case r.Method == "PATCH" && r.URL.Path == "/api/v1/channels/"+channelID+"/messages/"+msgID2:
			var in map[string]any
			_ = json.NewDecoder(r.Body).Decode(&in)
			msgs[len(msgs)-1]["content"] = in["content"]
			msgs[len(msgs)-1]["edited_timestamp"] = "2027-01-01T10:06:00Z"
			_ = json.NewEncoder(w).Encode(msgs[len(msgs)-1])
		case r.Method == "PUT" && r.URL.Path == "/api/v1/channels/"+channelID+"/pins/"+msgID2:
			msgs[len(msgs)-1]["pinned"] = true
			w.WriteHeader(204)
		case r.Method == "DELETE" && r.URL.Path == "/api/v1/channels/"+channelID+"/pins/"+msgID2:
			msgs[len(msgs)-1]["pinned"] = false
			w.WriteHeader(204)
		case r.Method == "DELETE" && r.URL.Path == "/api/v1/channels/"+channelID+"/messages/"+msgID2:
			msgs = msgs[:1]
			w.WriteHeader(204)
		default:
			w.WriteHeader(404)
		}
	}))
	defer fluxer.Close()

	allowed := true
	s.SetFluxerStaffConfig(FluxerStaffConfig{
		Origin:    fluxer.URL,
		GuildID:   guildID,
		ChannelID: channelID,
		Token:     "secret-fluxer-token",
		HTTP:      fluxer.Client(),
		CheckAccess: func(ctx context.Context, accountID, g, c string) (bool, bool, bool) {
			return true, true, allowed
		},
	})

	// 4. History preserves string snowflakes and verifies private channel.
	hist := do(t, s, "POST", "/api/v1/staff/chat", staff.Token, map[string]any{"action": "history"})
	if hist.Code != 200 || !strings.Contains(hist.Body.String(), `"`+msgID1+`"`) {
		t.Fatalf("history: %d %s", hist.Code, hist.Body.String())
	}

	// 5. Refuse public channel (missing @everyone deny VIEW_CHANNEL).
	mu.Lock()
	isPrivate = false
	mu.Unlock()
	if r := do(t, s, "POST", "/api/v1/staff/chat", staff.Token, map[string]any{"action": "history"}); r.Code != 403 {
		t.Fatalf("non-private channel must be rejected, got %d %s", r.Code, r.Body.String())
	}
	mu.Lock()
	isPrivate = true
	mu.Unlock()

	// 6. Send with 36-char UUID nonce (must be hashed <=25 chars for Fluxer) + reply_to + dedupe, edit, pin/unpin, delete.
	uuidNonce := "550e8400-e29b-41d4-a716-446655440000"
	send1 := do(t, s, "POST", "/api/v1/staff/chat", staff.Token, map[string]any{
		"action": "send", "body": "Checking ticket 412", "reply_to": msgID1, "nonce": uuidNonce,
	})
	if send1.Code != 200 || !strings.Contains(send1.Body.String(), `"`+msgID2+`"`) || !strings.Contains(send1.Body.String(), `"reply_to":"`+msgID1+`"`) {
		t.Fatalf("send: %d %s", send1.Code, send1.Body.String())
	}
	// Duplicate nonce returns existing message without posting twice.
	sendDup := do(t, s, "POST", "/api/v1/staff/chat", staff.Token, map[string]any{
		"action": "send", "body": "Checking ticket 412", "reply_to": msgID1, "nonce": uuidNonce,
	})
	if sendDup.Code != 200 || !strings.Contains(sendDup.Body.String(), `"duplicate":true`) {
		t.Fatalf("dedupe: %d %s", sendDup.Code, sendDup.Body.String())
	}
	if r := do(t, s, "POST", "/api/v1/staff/chat", staff.Token, map[string]any{"action": "edit", "message_id": msgID2, "body": "Edited note"}); r.Code != 200 || !strings.Contains(r.Body.String(), "Edited note") {
		t.Fatalf("edit: %d %s", r.Code, r.Body.String())
	}
	if r := do(t, s, "POST", "/api/v1/staff/chat", staff.Token, map[string]any{"action": "pin", "message_id": msgID2}); r.Code != 200 {
		t.Fatalf("pin: %d %s", r.Code, r.Body.String())
	}
	if r := do(t, s, "POST", "/api/v1/staff/chat", staff.Token, map[string]any{"action": "unpin", "message_id": msgID2}); r.Code != 200 {
		t.Fatalf("unpin: %d %s", r.Code, r.Body.String())
	}
	if r := do(t, s, "POST", "/api/v1/staff/chat", staff.Token, map[string]any{"action": "delete", "message_id": msgID2}); r.Code != 200 {
		t.Fatalf("delete: %d %s", r.Code, r.Body.String())
	}

	// 6b. Live Fluxer watcher pushes external Community messages to subscribed SSE clients.
	s.staffChat.mu.Lock()
	s.staffChat.pollInterval = 25 * time.Millisecond
	s.staffChat.mu.Unlock()
	subCh, unsub := s.staffChat.subscribe("admin-1", s.fluxerStaffCfg())
	defer unsub()
	time.Sleep(60 * time.Millisecond)
	mu.Lock()
	msgs = append(msgs, map[string]any{
		"id":         "1589000000000000109",
		"channel_id": channelID,
		"content":    "Hello from Community app",
		"timestamp":  "2027-01-01T10:08:00Z",
		"pinned":     false,
		"author":     map[string]any{"id": "900719925474099311", "username": "tobagin"},
	})
	mu.Unlock()
	select {
	case ev := <-subCh:
		if ev.Type != "message_create" || ev.Message == nil || ev.Message.ID != "1589000000000000109" || ev.Message.Body != "Hello from Community app" {
			t.Fatalf("unexpected live event: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for live external Community message")
	}

	// 7. Fail closed on permission revocation.
	allowed = false
	if r := do(t, s, "POST", "/api/v1/staff/chat", staff.Token, map[string]any{"action": "history"}); r.Code != 403 {
		t.Fatalf("revoked access must return 403, got %d %s", r.Code, r.Body.String())
	}
}
