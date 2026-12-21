package api

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/openpak/website/internal/attachments"
	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/store"
	"github.com/openpak/website/internal/support"
)

type spyTicketBridge struct {
	mu     sync.Mutex
	events []support.TicketEvent
}

func (b *spyTicketBridge) SendTicketEvent(_ context.Context, ev support.TicketEvent) error {
	b.mu.Lock()
	b.events = append(b.events, ev)
	b.mu.Unlock()
	return nil
}

func (b *spyTicketBridge) all() []support.TicketEvent {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]support.TicketEvent(nil), b.events...)
}

type ticketStubIdentity struct {
	core.Identity
	accts map[string]core.Account
}

func (f *ticketStubIdentity) GetAccount(_ context.Context, id string) (core.Account, error) {
	if a, ok := f.accts[id]; ok {
		return a, nil
	}
	return core.Account{}, core.ErrNotFound
}

func TestInternalTicketsUnlinkedAndLinked(t *testing.T) {
	t.Setenv("WEBSITE_INTERNAL_KEY", "test-internal-secret")
	db := store.NewMemory()
	files := attachments.NewMemory()
	bridge := &spyTicketBridge{}
	svc := &support.Service{DB: db, Files: files, Bridge: bridge, SyncBridge: true}
	idFake := &ticketStubIdentity{accts: map[string]core.Account{
		"acct-linked": {ID: "acct-linked", DisplayName: "Samus", Status: "active"},
	}}
	srv := &Server{DB: db, Identity: idFake, Support: svc}
	mux := http.NewServeMux()
	srv.registerInternalTickets(mux)

	do := func(method, path string, body any, auth string) *httptest.ResponseRecorder {
		var r *bytes.Reader
		if body != nil {
			raw, _ := json.Marshal(body)
			r = bytes.NewReader(raw)
		} else {
			r = bytes.NewReader(nil)
		}
		req := httptest.NewRequest(method, path, r)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	// Auth required.
	if rec := do(http.MethodPost, "/internal/tickets", map[string]any{}, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("missing auth: want 401, got %d", rec.Code)
	}

	// 1. Unlinked Discord user opens a ticket (no OpenPak account linking required).
	rec := do(http.MethodPost, "/internal/tickets", map[string]any{
		"discord_user_id":  "111222333444555666",
		"discord_username": "mario_fan",
		"subject":          "Switch error 2123-0011",
		"category":         "switch",
		"message":          "Cannot connect on emuMMC",
	}, "Bearer test-internal-secret")
	if rec.Code != http.StatusCreated {
		t.Fatalf("open unlinked: got %d %s", rec.Code, rec.Body.String())
	}
	var opened struct {
		Ticket        support.TicketEventTicket `json:"ticket"`
		Linked        bool                      `json:"linked"`
		NotifyDiscord string                    `json:"notify_discord_user_id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &opened); err != nil {
		t.Fatal(err)
	}
	if opened.Linked {
		t.Fatal("expected unlinked Discord user to have linked=false")
	}
	if opened.Ticket.AccountID != "discord:111222333444555666" || opened.Ticket.DiscordUserID != "111222333444555666" {
		t.Fatalf("unexpected unlinked identity: %+v", opened.Ticket)
	}
	if opened.NotifyDiscord != "111222333444555666" {
		t.Fatalf("expected notify_discord_user_id, got %q", opened.NotifyDiscord)
	}
	// Discord-origin mutations must not echo back to Pakka.
	if evs := bridge.all(); len(evs) != 0 {
		t.Fatalf("discord-origin open echoed %d events", len(evs))
	}

	// Bind forum thread and resolve by thread ID.
	rec = do(http.MethodPost, "/internal/tickets/1/discord", map[string]string{
		"discord_thread_id":         "999888777666555444",
		"discord_header_message_id": "999888777666555444",
	}, "Bearer test-internal-secret")
	if rec.Code != http.StatusOK {
		t.Fatalf("bind discord: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(http.MethodGet, "/internal/tickets/by-thread/999888777666555444", nil, "Bearer test-internal-secret")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Switch error 2123-0011") {
		t.Fatalf("by-thread: %d %s", rec.Code, rec.Body.String())
	}

	// Stranger Discord user cannot reply to ticket #1.
	rec = do(http.MethodPost, "/internal/tickets/1/reply", map[string]string{
		"discord_user_id": "777777777777777777",
		"message":         "hijack",
	}, "Bearer test-internal-secret")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("stranger reply: want 404, got %d", rec.Code)
	}

	// Owner Discord user replies with a multipart attachment.
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("discord_user_id", "111222333444555666")
	_ = mw.WriteField("message", "Here is my log")
	fw, _ := mw.CreateFormFile("attachment", "log.txt")
	_, _ = fw.Write([]byte("error 2123-0011"))
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/internal/tickets/1/reply", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer test-internal-secret")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("owner multipart reply: %d %s", rec.Code, rec.Body.String())
	}
	var replyOut struct {
		Message support.TicketEventMessage `json:"message"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &replyOut)
	if replyOut.Message.AttachmentName != "log.txt" {
		t.Fatalf("expected attachment log.txt, got %+v", replyOut.Message)
	}
	rec = do(http.MethodGet, "/internal/tickets/1/attachments/2", nil, "Bearer test-internal-secret")
	if rec.Code != http.StatusOK || rec.Body.String() != "error 2123-0011" {
		t.Fatalf("fetch attachment: %d %q", rec.Code, rec.Body.String())
	}
	rec = do(http.MethodGet, "/internal/tickets/999/attachments/2", nil, "Bearer test-internal-secret")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("mismatched ticket id fetch attachment: want 404, got %d", rec.Code)
	}

	// Staff internal note keeps status=open and omits notify_discord_user_id.
	rec = do(http.MethodPost, "/internal/tickets/1/staff-reply", map[string]any{
		"actor":    "mod (discord:12345)",
		"message":  "Checking prodinfo setting",
		"internal": true,
	}, "Bearer test-internal-secret")
	if rec.Code != http.StatusCreated {
		t.Fatalf("staff note: %d %s", rec.Code, rec.Body.String())
	}
	var staffOut struct {
		Ticket        support.TicketEventTicket `json:"ticket"`
		NotifyDiscord string                    `json:"notify_discord_user_id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &staffOut)
	if staffOut.Ticket.Status != store.TicketOpen || staffOut.NotifyDiscord != "" {
		t.Fatalf("unexpected note result: %+v", staffOut)
	}

	// Staff public reply moves to waiting and returns notify_discord_user_id.
	rec = do(http.MethodPost, "/internal/tickets/1/staff-reply", map[string]any{
		"actor":   "mod (discord:12345)",
		"message": "Re-apply OpenPak in Switch Patcher and reboot.",
	}, "Bearer test-internal-secret")
	if rec.Code != http.StatusCreated {
		t.Fatalf("staff reply: %d %s", rec.Code, rec.Body.String())
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &staffOut)
	if staffOut.Ticket.Status != store.TicketWaiting || staffOut.NotifyDiscord != "111222333444555666" {
		t.Fatalf("unexpected staff reply result: %+v", staffOut)
	}

	// 2. Linked Discord user gets their real OpenPak account ID automatically.
	_ = db.LinkDiscord(context.Background(), store.DiscordLink{
		AccountID: "acct-linked",
		DiscordID: "222333444555666777",
		Username:  "samus_discord",
	})
	rec = do(http.MethodPost, "/internal/tickets", map[string]any{
		"discord_user_id":  "222333444555666777",
		"discord_username": "samus_discord",
		"subject":          "Cloud save question",
		"category":         "saves",
		"message":          "How do I restore?",
	}, "Bearer test-internal-secret")
	if rec.Code != http.StatusCreated {
		t.Fatalf("open linked: %d %s", rec.Code, rec.Body.String())
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &opened)
	if !opened.Linked || opened.Ticket.AccountID != "acct-linked" || opened.Ticket.DisplayName != "Samus" {
		t.Fatalf("unexpected linked ticket: linked=%v ticket=%+v", opened.Linked, opened.Ticket)
	}

	// 3. Web-opened ticket for the linked user fires outbound event to Pakka and
	// appears in ListForDiscord too.
	webTk, err := svc.Open(context.Background(), store.Ticket{
		AccountID:   "acct-linked",
		DisplayName: "Samus",
		Subject:     "Web opened issue",
		Category:    "network",
	}, "Opened from openpak.org/help", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StaffReply(context.Background(), webTk.ID, "acct-admin", "Answer from admin UI", false, nil, ""); err != nil {
		t.Fatal(err)
	}
	evs := bridge.all()
	if len(evs) != 2 || evs[0].Type != "opened" || evs[0].Source != "web" || evs[1].Type != "staff_reply" || evs[1].NotifyDiscord != "222333444555666777" {
		t.Fatalf("unexpected outbound bridge events: %+v", evs)
	}

	// Listing active tickets for linked Discord user returns both #2 and #3.
	rec = do(http.MethodGet, "/internal/tickets?discord_user_id=222333444555666777&status=active", nil, "Bearer test-internal-secret")
	if rec.Code != http.StatusOK {
		t.Fatalf("list for discord: %d %s", rec.Code, rec.Body.String())
	}
	var listRes struct {
		Tickets []support.TicketEventTicket `json:"tickets"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &listRes)
	if len(listRes.Tickets) != 2 {
		t.Fatalf("want 2 active tickets for linked user, got %d", len(listRes.Tickets))
	}

	// PATCH closes ticket #1 and writes audit.
	closed := store.TicketClosed
	assignee := "mod (discord:12345)"
	rec = do(http.MethodPatch, "/internal/tickets/1", map[string]any{
		"actor":    assignee,
		"status":   closed,
		"assignee": assignee,
	}, "Bearer test-internal-secret")
	if rec.Code != http.StatusOK {
		t.Fatalf("patch ticket: %d %s", rec.Code, rec.Body.String())
	}
	if got, _ := db.GetTicket(context.Background(), 1); got.Status != store.TicketClosed || got.Assignee != assignee {
		t.Fatalf("after patch: %+v", got)
	}
}

func TestResolveOpening(t *testing.T) {
	t.Setenv("WEBSITE_INTERNAL_KEY", "test-key")
	for _, scenario := range []string{"resolve", "followup", "claimed", "note", "attachment", "account", "discord"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := context.Background()
			db := store.NewMemory()
			svc := &support.Service{DB: db}
			srv := &Server{DB: db, Support: svc}
			mux := http.NewServeMux()
			srv.registerInternalTickets(mux)
			cat := "switch"
			if scenario == "account" {
				cat = "account"
			}
			first := store.TicketMessage{Body: "How do I update my game?"}
			if scenario == "attachment" {
				first.Attachment.Key = "file"
			}
			input := store.Ticket{Subject: "Update", Category: cat, AccountID: "player"}
			if scenario == "discord" {
				input.DiscordUserID = "123456789012345678"
			}
			ticket, err := db.CreateTicket(ctx, input, first)
			if err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "followup":
				_, err = svc.Reply(ctx, ticket.ID, "player", "still stuck", nil)
			case "claimed":
				name := "staff"
				_, err = db.UpdateTicket(ctx, ticket.ID, nil, &name)
			case "note":
				_, err = svc.StaffReply(ctx, ticket.ID, "staff", "checking", true, nil, "")
			}
			if err != nil {
				t.Fatal(err)
			}
			call := func() int {
				req := httptest.NewRequest("POST", "/internal/tickets/1/resolve-opening", strings.NewReader(`{"opening_id":1,"message":"Here is the guide."}`))
				req.Header.Set("Authorization", "Bearer test-key")
				rec := httptest.NewRecorder()
				mux.ServeHTTP(rec, req)
				return rec.Code
			}
			if scenario == "resolve" {
				if code := call(); code != 201 {
					t.Fatal(code)
				}
				got, _ := db.GetTicket(ctx, ticket.ID)
				if got.Status != "closed" || got.Messages != 2 {
					t.Fatal(got)
				}
				if _, err = svc.Reply(ctx, ticket.ID, "player", "still stuck", nil); err != nil {
					t.Fatal(err)
				}
			}
			if code := call(); code != 409 {
				t.Fatal(code)
			}
			got, _ := db.GetTicket(ctx, ticket.ID)
			if got.Status != "open" {
				t.Fatal(got)
			}
		})
	}
}
