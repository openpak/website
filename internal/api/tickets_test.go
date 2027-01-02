package api

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/openpak/website/internal/attachments"
	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/store"
	"github.com/openpak/website/internal/support"
)

// mintFor signs an account in and returns its bearer.
func mintFor(t *testing.T, s *Server, email, password string) string {
	t.Helper()
	rec := do(t, s, http.MethodPost, "/api/v1/token", "", tokenRequest{Email: email, Password: password})
	var minted struct{ Token string }
	_ = json.Unmarshal(rec.Body.Bytes(), &minted)
	if minted.Token == "" {
		t.Fatalf("mint %s: %d %s", email, rec.Code, rec.Body.String())
	}
	return minted.Token
}

func TestTicketsAPI(t *testing.T) {
	s, fc, db := newTestAPI(t)
	fc.accounts["b@x.test"], fc.verified["b@x.test"] = "password-B-1", true
	tokA := mintFor(t, s, "a@x.test", "password-A-1")
	tokB := mintFor(t, s, "b@x.test", "password-B-1")

	if rec := do(t, s, http.MethodGet, "/api/v1/me/tickets", tokA, nil); rec.Code != http.StatusServiceUnavailable ||
		!strings.Contains(rec.Body.String(), "tickets_unavailable") {
		t.Fatalf("off: %d %s", rec.Code, rec.Body.String())
	}
	files := attachments.NewMemory()
	s.Support = &support.Service{DB: db, Files: files}

	if rec := do(t, s, http.MethodGet, "/api/v1/me/tickets", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no bearer: %d", rec.Code)
	}
	if rec := do(t, s, http.MethodPost, "/api/v1/me/tickets", tokA, map[string]string{"subject": "x", "category": "bogus", "message": "m"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad category: %d", rec.Code)
	}
	rec := do(t, s, http.MethodPost, "/api/v1/me/tickets", tokA, map[string]string{"subject": "Saves vanished", "category": "saves", "message": "All gone"})
	var created struct {
		ID     int64
		Status string
		Thread []struct{ From, Body string }
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	if rec.Code != http.StatusCreated || created.Status != "open" || len(created.Thread) != 1 || created.Thread[0].From != "you" {
		t.Fatalf("open: %d %s", rec.Code, rec.Body.String())
	}
	if tk, _ := db.GetTicket(context.Background(), created.ID); tk.Email != "a@x.test" {
		t.Fatalf("stored ticket: %+v", tk)
	}

	// A reply with a file, as multipart.
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("message", "Here is the log")
	fw, _ := mw.CreateFormFile("attachment", "app.log")
	_, _ = fw.Write([]byte("log line"))
	_ = mw.Close()
	mux := http.NewServeMux()
	s.RegisterRoutes(mux)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/me/tickets/1/messages", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+tokA)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var msg struct {
		ID         int64
		Attachment struct{ Name, URL string }
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &msg)
	if rec.Code != http.StatusCreated || msg.Attachment.Name != "app.log" || msg.Attachment.URL != "/api/v1/me/tickets/1/attachments/2" {
		t.Fatalf("reply: %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(t, s, http.MethodGet, msg.Attachment.URL, tokA, nil); rec.Code != http.StatusOK || rec.Body.String() != "log line" {
		t.Fatalf("download: %d", rec.Code)
	}
	if rec := do(t, s, http.MethodGet, "/api/v1/me/tickets/999/attachments/2", tokA, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("mismatched ticket id download: %d", rec.Code)
	}

	// Staff answer (and a note the app must never see).
	sup := s.Support
	_, _ = sup.StaffReply(context.Background(), 1, "adm", "internal only", true, nil, "")
	_, _ = sup.StaffReply(context.Background(), 1, "adm", "Restored from backup", false, nil, "")
	rec = do(t, s, http.MethodGet, "/api/v1/me/tickets/1", tokA, nil)
	if body := rec.Body.String(); rec.Code != http.StatusOK || !strings.Contains(body, `"status":"waiting"`) ||
		!strings.Contains(body, "Restored from backup") || strings.Contains(body, "internal only") || !strings.Contains(body, `"from":"staff"`) {
		t.Fatalf("thread: %d %s", rec.Code, body)
	}
	rec = do(t, s, http.MethodGet, "/api/v1/me/tickets", tokA, nil)
	if !strings.Contains(rec.Body.String(), `"categories"`) || !strings.Contains(rec.Body.String(), "Saves vanished") {
		t.Fatalf("list: %s", rec.Body.String())
	}

	// Another account sees nothing of it.
	for _, path := range []string{"/api/v1/me/tickets/1", "/api/v1/me/tickets/1/attachments/2"} {
		if rec := do(t, s, http.MethodGet, path, tokB, nil); rec.Code != http.StatusNotFound {
			t.Fatalf("%s as B: %d", path, rec.Code)
		}
	}
	if rec := do(t, s, http.MethodPost, "/api/v1/me/tickets/1/messages", tokB, map[string]string{"message": "hi"}); rec.Code != http.StatusNotFound {
		t.Fatalf("reply as B: %d", rec.Code)
	}
	if rec := do(t, s, http.MethodGet, "/api/v1/me/tickets", tokB, nil); strings.Contains(rec.Body.String(), "Saves vanished") {
		t.Fatal("B lists A's ticket")
	}
	// A banned account's sessions are gone, so its bearer stops working.
	delete(fc.sessions, "sess-a@x.test")
	if rec := do(t, s, http.MethodGet, "/api/v1/me/tickets", tokA, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("after ban: %d", rec.Code)
	}
	if tk, _ := db.GetTicket(context.Background(), 1); tk.Status != store.TicketWaiting {
		t.Fatalf("status: %s", tk.Status)
	}
}

func TestStaffQueue(t *testing.T) {
	s, fc, db := newTestAPI(t)
	fc.accounts["b@x.test"], fc.verified["b@x.test"] = "password-B-1", true
	tok := mintFor(t, s, "a@x.test", "password-A-1")
	s.Support = &support.Service{DB: db, Files: attachments.NewMemory()}
	const path = "/api/v1/me/community/staff/tickets"
	permitted := false
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !permitted {
			w.WriteHeader(403)
			return
		}
		w.Write([]byte(`{"channels":[{"name":"tickets","private":true,"history":true,"manage":true}]}`))
	}))
	defer upstream.Close()
	s.Chat = &chat.Client{BaseURL: upstream.URL, HTTP: upstream.Client(), CommunityEligible: func(context.Context, string) bool { return true }}
	call := func(action string, code int) string {
		rec := do(t, s, "POST", path, tok, map[string]any{"action": action, "id": 1, "status": "open", "message": "test " + action})
		if rec.Code != code {
			t.Fatalf("%s %d %s", action, rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	call("list", 403)
	s.AdminIDs = []string{"acct-a@x.test"}
	call("view", 403)
	permitted = true
	do(t, s, "POST", "/api/v1/me/tickets", tok, map[string]string{"subject": "Saves vanished", "category": "saves", "message": "All gone"})
	s.Identity = mentionIdentity{&handleIdentity{Identity: s.Identity}}
	if strings.Contains(call("list", 200), "author1") {
		t.Fatal("creator in list")
	}
	view := call("view", 200)
	if !strings.Contains(view, `"handle":"author1"`) || strings.Contains(view, "a@x.test") {
		t.Fatal("wrong owner projection")
	}
	call("note", 200)
	call("reply", 200)
	if strings.Count(call("view", 200), `"sender":"Pakka"`) != 1 {
		t.Fatal("only public responses should be Pakka")
	}
	if !strings.Contains(call("view", 200), "test note") || strings.Contains(do(t, s, "GET", "/api/v1/me/tickets/1", tok, nil).Body.String(), "test note") {
		t.Fatal("note visibility")
	}
	// Personal reply is rejected until an explicit manual handoff is performed.
	call("personal_reply", 403)
	// Generic escalation / assignment must never unlock personal replies.
	if rec := do(t, s, "POST", path, tok, map[string]any{"action": "reply", "id": 1, "message": "stale", "expected_sender_mode": "human"}); rec.Code != 409 {
		t.Fatalf("expected 409 on mismatched expected_sender_mode, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(t, s, "POST", path, tok, map[string]any{"action": "handoff_human", "id": 1, "reason": "Manual escalation"}); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"public_sender":"@author1"`) {
		t.Fatalf("handoff_human: %d %s", rec.Code, rec.Body.String())
	}
	// While in human handoff, sending a Pakka reply without returning to Pakka conflicts.
	if rec := do(t, s, "POST", path, tok, map[string]any{"action": "reply", "id": 1, "message": "stale pakka"}); rec.Code != 409 {
		t.Fatalf("expected 409 sending pakka during manual handoff, got %d %s", rec.Code, rec.Body.String())
	}
	for _, change := range [][2]string{{"other", "@author1"}, {"acct-a@x.test", "@old"}} {
		if _, err := db.SetTicketPublicSender(context.Background(), 1, true, change[0], change[1]); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(call("personal_reply", 409), "handoff_required") {
			t.Fatal("missing handoff conflict")
		}
	}
	call("handoff_human", 200)
	call("personal_reply", 200)
	if body := do(t, s, "GET", "/api/v1/me/tickets/1", tok, nil).Body.String(); !strings.Contains(body, `"sender":"@author1"`) || strings.Contains(body, "acct-a@x.test") {
		t.Fatal(body)
	}
	// Returning to Pakka restores the default and blocks personal replies again.
	if rec := do(t, s, "POST", path, tok, map[string]any{"action": "handoff_pakka", "id": 1}); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"public_sender":"Pakka"`) {
		t.Fatalf("handoff_pakka: %d %s", rec.Code, rec.Body.String())
	}
	call("personal_reply", 403)
	// Newer incoming player reply blocks closing when last_message_id is stale.
	if rec := do(t, s, "POST", "/api/v1/me/tickets/1/messages", tok, map[string]string{"message": "Wait one more detail"}); rec.Code != http.StatusCreated {
		t.Fatalf("player reply: %d", rec.Code)
	}
	if rec := do(t, s, "POST", path, tok, map[string]any{"action": "reply", "id": 1, "message": "Closing now", "target_status": "closed", "last_message_id": 1}); rec.Code != 409 || !strings.Contains(rec.Body.String(), `"newer_player_reply"`) {
		t.Fatalf("expected 409 newer_player_reply, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(t, s, "POST", path, tok, map[string]any{"action": "reply", "id": 1, "message": "Closing after review", "target_status": "closed", "last_message_id": 1, "force": true}); rec.Code != 200 {
		t.Fatalf("forced reply+close: %d %s", rec.Code, rec.Body.String())
	}
	call("reply", 400)
	call("reopen", 200)
	call("draft", 502)

	// Wire a mocked Pakka assist endpoint to verify t3 creation with note, t3_status, and view projection.
	var gotAction, gotNote string
	pakkaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID     int64  `json:"id"`
			Actor  string `json:"actor"`
			Action string `json:"action"`
			Note   string `json:"note"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		gotAction = in.Action
		gotNote = in.Note
		w.Header().Set("Content-Type", "application/json")
		switch in.Action {
		case "t3_status":
			_, _ = w.Write([]byte(`{"status":"opened","report_id":"bug-1234","t3_thread_id":"thr-1","t3_thread_url":"t3code://threads/thr-1"}`))
		case "t3":
			_, _ = w.Write([]byte(`{"result":"Opened T3 Code thread.","status":"opened","report_id":"bug-1234","t3_thread_id":"thr-1","t3_thread_url":"t3code://threads/thr-1"}`))
		}
	}))
	defer pakkaSrv.Close()
	s.Support.Bridge = &support.PakkaBridge{BaseURL: pakkaSrv.URL, Key: "k"}

	t3Rec := do(t, s, "POST", path, tok, map[string]any{"action": "t3", "id": 1, "note": "Check Switch logs"})
	if t3Rec.Code != 200 || gotAction != "t3" || gotNote != "Check Switch logs" || !strings.Contains(t3Rec.Body.String(), `"t3_thread_url":"t3code://threads/thr-1"`) {
		t.Fatalf("unexpected t3 create: %d action=%q note=%q body=%s", t3Rec.Code, gotAction, gotNote, t3Rec.Body.String())
	}
	stRec := do(t, s, "POST", path, tok, map[string]any{"action": "t3_status", "id": 1})
	if stRec.Code != 200 || !strings.Contains(stRec.Body.String(), `"opened":true`) || !strings.Contains(stRec.Body.String(), `"report_id":"bug-1234"`) {
		t.Fatalf("unexpected t3_status: %d %s", stRec.Code, stRec.Body.String())
	}
	viewWithT3 := call("view", 200)
	if !strings.Contains(viewWithT3, `"thread_url":"t3code://threads/thr-1"`) {
		t.Fatalf("expected t3 metadata on view, got: %s", viewWithT3)
	}

	// Staff attachment metadata, authorized download, ?inline=1 preview, 403 unauthorized, and 404 ticket mismatch.
	tokB := mintFor(t, s, "b@x.test", "password-B-1")
	pngBytes := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52}
	var abuf bytes.Buffer
	amw := multipart.NewWriter(&abuf)
	_ = amw.WriteField("message", "Crash screenshot")
	afw, _ := amw.CreateFormFile("attachment", "crash.png")
	_, _ = afw.Write(pngBytes)
	_ = amw.Close()
	amux := http.NewServeMux()
	s.RegisterRoutes(amux)
	areq := httptest.NewRequest(http.MethodPost, "/api/v1/me/tickets/1/messages", &abuf)
	areq.Header.Set("Content-Type", amw.FormDataContentType())
	areq.Header.Set("Authorization", "Bearer "+tok)
	arec := httptest.NewRecorder()
	amux.ServeHTTP(arec, areq)
	if arec.Code != http.StatusCreated {
		t.Fatalf("upload png: %d %s", arec.Code, arec.Body.String())
	}
	var uploaded struct {
		ID int64 `json:"id"`
	}
	_ = json.Unmarshal(arec.Body.Bytes(), &uploaded)
	viewAtt := call("view", 200)
	wantStaffURL := "/api/v1/me/community/staff/tickets/1/attachments/" + string(rune('0'+uploaded.ID))
	if uploaded.ID >= 10 {
		t.Fatalf("unexpected msg id %d", uploaded.ID)
	}
	if !strings.Contains(viewAtt, `"url":"`+wantStaffURL+`"`) || !strings.Contains(viewAtt, `"content_type":"image/png"`) || !strings.Contains(viewAtt, `"size":16`) {
		t.Fatalf("expected staff attachment metadata (%s), got: %s", wantStaffURL, viewAtt)
	}
	if rec := do(t, s, http.MethodGet, wantStaffURL, tok, nil); rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/octet-stream" || !bytes.Equal(rec.Body.Bytes(), pngBytes) {
		t.Fatalf("staff download: %d %v", rec.Code, rec.Header())
	}
	if rec := do(t, s, http.MethodGet, wantStaffURL+"?inline=1", tok, nil); rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" || !strings.HasPrefix(rec.Header().Get("Content-Disposition"), "inline;") {
		t.Fatalf("staff inline preview: %d %v", rec.Code, rec.Header())
	}
	if rec := do(t, s, http.MethodGet, wantStaffURL, tokB, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("unauthorized staff download: %d", rec.Code)
	}
	if rec := do(t, s, http.MethodGet, "/api/v1/me/community/staff/tickets/999/attachments/"+string(rune('0'+uploaded.ID)), tok, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("mismatched staff ticket attachment: %d", rec.Code)
	}
}

func TestGuidePreview(t *testing.T) {
	s, _, db := newTestAPI(t)
	tok := mintFor(t, s, "a@x.test", "password-A-1")
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/tickets/suggest" || r.Header.Get("Authorization") != "Bearer test" {
			t.Error("wrong route or credentials")
		}
		var in map[string]string
		if json.NewDecoder(r.Body).Decode(&in) != nil || len(in) != 3 || in["message"] != "Game needs update" {
			t.Error("unexpected request")
		}
		w.Write([]byte(`{"answer":"Watch the guide","guide":"faq"}`))
	}))
	defer peer.Close()
	s.Support = &support.Service{DB: db, Bridge: support.NewPakkaBridge(peer.URL, "test", nil)}
	rec := do(t, s, "POST", "/api/v1/me/tickets/suggest", tok, map[string]string{"subject": "Help", "category": "switch", "message": "Game needs update", "attachment": "ignored"})
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Watch the guide") {
		t.Fatal(rec.Code, rec.Body.String())
	}
	if rows, err := db.ListTickets(context.Background(), store.TicketFilter{}, 10); err != nil || len(rows) != 0 {
		t.Fatal("preview created ticket")
	}
}

func TestChannelDraftUsesVisibleHistory(t *testing.T) {
	s, _, db := newTestAPI(t)
	tok := mintFor(t, s, "a@x.test", "password-A-1")
	role := "member"
	calls := 0
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/community/draft" {
			calls++
			var in struct {
				Target  string
				Context []string
			}
			if json.NewDecoder(r.Body).Decode(&in) != nil || r.Header.Get("Authorization") != "Bearer key" || in.Target != "Hola" || len(in.Context) != 1 || in.Context[0] != "Earlier" {
				t.Error("wrong context")
			}
			w.Write([]byte(`{"result":"¡Hola!"}`))
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"roles": []string{role}, "channels": []map[string]any{{"name": "english", "history": true, "write": true}}, "posts": []map[string]any{{"id": 1, "body": "Earlier"}, {"id": 2, "body": "Hola"}}})
	}))
	defer peer.Close()
	s.Chat = &chat.Client{BaseURL: peer.URL, HTTP: peer.Client(), CommunityEligible: func(context.Context, string) bool { return true }}
	s.Support = &support.Service{DB: db, Bridge: support.NewPakkaBridge(peer.URL, "key", nil)}
	call := func(post int, code int) {
		rec := do(t, s, "POST", "/api/v1/me/community", tok, map[string]any{"action": "draft_reply", "channel": "english", "post": post, "body": "Forged"})
		if rec.Code != code || code == 200 && !strings.Contains(rec.Body.String(), "¡Hola!") {
			t.Fatal(rec.Code, rec.Body.String())
		}
	}
	call(2, 403)
	role = "developer"
	call(3, 403)
	call(2, 200)
	if calls != 1 {
		t.Fatal(calls)
	}
}
