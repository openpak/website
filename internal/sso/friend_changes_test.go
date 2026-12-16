package sso

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/openpak/website/internal/core"
)

type changeHome struct {
	bridgeCore
	rows []core.Event
	fail bool
}

func (s *changeHome) Poll(_ context.Context, since uint64, limit int32) ([]core.Event, uint64, error) {
	if s.fail {
		return nil, 0, errors.New("offline")
	}
	var page []core.Event
	for _, row := range s.rows {
		if row.Version <= since {
			continue
		}
		page = append(page, row)
		since = row.Version
		if len(page) == int(limit) {
			break
		}
	}
	return page, since, nil
}
func TestFriendChanges(t *testing.T) {
	home := &changeHome{}
	b := &NativeBridge{Home: home, Provider: &Provider{client: Client{ID: "fluxer"}, subjectKey: []byte(strings.Repeat("x", 32))}, Eligible: func(_ context.Context, id string) (string, error) {
		if id == "privateD" {
			return "", nil
		}
		return "tester" + id[7:], nil
	}}
	call := func(body string, unix bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/friend-changes", strings.NewReader(body))
		if unix {
			r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, &net.UnixAddr{Net: "unix"}))
		}
		w := httptest.NewRecorder()
		b.ServeHTTP(w, r)
		return w
	}
	if call("{}", false).Code != 403 || call(`{"actor":"any"}`, true).Code != 400 {
		t.Fatal("transport")
	}
	if _, err := b.directory(t.Context()); err != nil {
		t.Fatal(err)
	}
	add := func(kind, a, z string) {
		home.rows = append(home.rows, core.Event{Version: uint64(len(home.rows) + 1), Type: kind, AccountID: a, SubjectID: z, EventID: "secret"})
	}
	check := func(n int) {
		t.Helper()
		w := call("{}", true)
		var out friendBatch
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || !out.Ready || len(out.Pairs) != n || strings.Contains(w.Body.String(), "private") || strings.Contains(w.Body.String(), "secret") || strings.Contains(w.Body.String(), "friend_") {
			t.Fatal(w.Body.String())
		}
		for _, hint := range out.Pairs {
			if b.index[hint.From] == "" || b.index[hint.To] == "" || hint.From >= hint.To {
				t.Fatal("invalid pair")
			}
		}
	}
	add("friend_requested", "privateA", "privateB")
	check(0)
	add("message", "privateA", "privateB")
	add("friend_requested", "privateA", "privateD")
	add("friend_changed", "privateB", "privateB")
	check(0)
	for _, kind := range []string{"friend_requested", "friend_accepted", "friend_changed", "friend_removed"} {
		add(kind, "privateA", "privateB")
		add(kind, "privateB", "privateA")
		check(1)
		check(0)
	}
	add("friend_removed", "privateB", "privateC")
	home.fail = true
	if call("{}", true).Code != 503 {
		t.Fatal("outage")
	}
	home.fail = false
	b.until = time.Time{}
	if call("{}", true).Code != 503 {
		t.Fatal("stale")
	}
	if _, err := b.directory(t.Context()); err != nil {
		t.Fatal(err)
	}
	check(1)
}

func TestFriendChangesBounded(t *testing.T) {
	home := &changeHome{}
	b := &NativeBridge{Home: home, Provider: &Provider{client: Client{ID: "fluxer"}, subjectKey: []byte(strings.Repeat("x", 32))}, index: map[string]string{}, until: time.Now().Add(time.Minute)}
	for i := range 4*core.EventPage + 1 {
		home.rows = append(home.rows, core.Event{Version: uint64(i + 1)})
	}
	read := func(ready bool, count int) {
		t.Helper()
		batch, err := b.friendChanges(t.Context(), home)
		if err != nil || batch.Ready != ready || len(batch.Pairs) != count {
			t.Fatal(err, batch.Ready, len(batch.Pairs))
		}
	}
	read(false, 0)
	read(true, 0)
	for i := range 66 {
		id := strings.Repeat("a", i+1)
		b.index[b.Provider.claims(Profile{ID: id})["sub"].(string)] = id
		if i > 0 {
			home.rows = append(home.rows, core.Event{Version: uint64(len(home.rows) + 1), AccountID: "a", SubjectID: id, Type: "friend_requested"})
		}
	}
	read(true, 64)
	read(true, 1)
	read(true, 0)
}
