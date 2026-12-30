package api

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCommunityDM(t *testing.T) {
	s, fc, _ := newTestAPI(t)
	tok := signIn(t, s)
	const actor = "acct-a@x.test"
	const peer = "acct-b@x.test"
	const root = "/api/v1/me/community/dms"
	const thread = root + "/" + peer
	const snow = "1582536474367098880"
	fc.friends[actor] = []string{peer}
	s.CommunitySubject = func(id string) string { return "private-" + id }
	s.FluxerHandle = func(context.Context, string) (string, error) { return "eligible", nil }
	s.CommunityDMSocket = filepath.Join(t.TempDir(), "dms.sock")
	if err := os.Chmod(filepath.Dir(s.CommunityDMSocket), 0700); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("unix", s.CommunityDMSocket)
	if err != nil {
		t.Fatal(err)
	}
	calls := make(chan dmRequest, 10)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in dmRequest
		if r.URL.Path != "/v1/dms" || json.NewDecoder(r.Body).Decode(&in) != nil {
			t.Error("wrong request")
		}
		calls <- in
		switch in.Action {
		case "list":
			writeJSON(w, 200, map[string]any{"conversations": []map[string]string{{"subject": "private-" + peer, "last": snow}, {"subject": "unrelated", "last": "9"}}})
		case "send":
			writeJSON(w, 200, map[string]any{"message": dmMessage{ID: snow, Mine: true, Body: in.Body}})
		case "history":
			writeJSON(w, 200, map[string]any{"messages": []dmMessage{{ID: snow, Body: "hello"}}})
		case "read":
			writeJSON(w, 200, map[string]bool{"ok": true})
		}
	}))
	srv.Listener.Close()
	srv.Listener = l
	srv.Start()
	defer srv.Close()
	check := func(method, path string, data any, status int, want string) {
		t.Helper()
		r := do(t, s, method, path, tok, data)
		if r.Code != status || !strings.Contains(r.Body.String(), want) || strings.Contains(r.Body.String(), "private-") || strings.Contains(r.Body.String(), "unrelated") {
			t.Fatalf("%s %d %s", path, r.Code, r.Body.String())
		}
	}
	check("GET", root, nil, 200, peer)
	check("GET", thread+"?before="+snow, nil, 200, snow)
	check("POST", thread, map[string]string{"body": "hi 👋", "nonce": "one"}, 201, snow)
	check("POST", thread+"/read", map[string]string{"through": snow}, 200, "true")
	for _, action := range []string{"list", "history", "send", "read"} {
		in := <-calls
		if in.Actor != "private-"+actor || in.Action != action || action != "list" && in.Peer != "private-"+peer || action == "history" && in.Before != snow || action == "send" && in.Body != "hi 👋" || action == "read" && in.Through != snow {
			t.Fatal(in)
		}
	}
	check("POST", thread, map[string]string{"actor": peer, "body": "hi", "nonce": "one"}, 400, "error")
	check("GET", thread+"?before=-1", nil, 400, "error")
	check("GET", root+"/stranger", nil, 403, "error")
	fc.blocks = [][2]string{{peer, actor}}
	check("GET", thread, nil, 403, "error")
	check("POST", thread, map[string]string{"body": "hi", "nonce": "one"}, 403, "error")
	check("POST", thread+"/read", map[string]string{"through": snow}, 403, "error")
	if len(calls) != 0 {
		t.Fatal("unapproved request reached Community")
	}
	check("GET", root, nil, 200, `"conversations":[]`)
}

// Exercise the actual private HTTP protocol with two synthetic players.
func TestDMTransport(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("requires Node.js")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "check-dm-transport.mjs", dir)
	cmd.Stderr = os.Stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); cmd.Wait() }()
	if line, err := bufio.NewReader(stdout).ReadString('\n'); err != nil || line != "ready\n" {
		t.Fatal("fixture unavailable", err)
	}
	a, b := strings.Repeat("a", 43), strings.Repeat("b", 43)
	call := func(in dmRequest) dmResponse {
		t.Helper()
		res, status := dmCall(ctx, filepath.Join(dir, "dms.sock"), in)
		if status != 200 {
			t.Fatalf("%s returned %d", in.Action, status)
		}
		return res
	}
	send := func(sender, peer, body string) string {
		t.Helper()
		m := call(dmRequest{Actor: sender, Peer: peer, Action: "send", Body: body, Nonce: "msg" + sender[:1]}).Message
		if m == nil || !m.Mine || m.Body != body {
			t.Fatal("send mismatch")
		}
		return m.ID
	}
	id := send(a, b, "¿Qué tal? 👋")
	inbox := call(dmRequest{Actor: b, Action: "list"})
	if len(inbox.Conversations) != 1 || !inbox.Conversations[0].Unread || inbox.Conversations[0].Subject != a {
		t.Fatal("missing unread")
	}
	if !call(dmRequest{Actor: b, Peer: a, Through: id, Action: "read"}).OK || call(dmRequest{Actor: b, Action: "list"}).Conversations[0].Unread {
		t.Fatal("read state")
	}
	reply := send(b, a, "Tudo bem!")
	rows := call(dmRequest{Actor: a, Peer: b, Action: "history"}).Messages
	if len(rows) != 2 || rows[0].ID != reply || rows[0].Mine || rows[1].ID != id || !rows[1].Mine || rows[0].Body != "Tudo bem!" || rows[1].Body != "¿Qué tal? 👋" {
		t.Fatal("shared history mismatch")
	}
}
