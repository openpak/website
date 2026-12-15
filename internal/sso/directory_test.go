package sso

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/openpak/website/internal/core"
)

type syntheticDirectory struct{ loop, blocked bool }

func (s syntheticDirectory) ActiveIDs(_ context.Context, after string) ([]string, string, error) {
	if after == "" {
		return []string{"privateA", "privateB"}, "page2", nil
	}
	if s.loop {
		return nil, after, nil
	}
	return []string{"privateC", "privateD"}, "", nil
}
func (s syntheticDirectory) ListFriends(_ context.Context, id string) ([]core.Friend, error) {
	if id == "privateA" {
		return []core.Friend{{AccountID: "privateB", DisplayName: "hidden"}, {AccountID: "privateD"}}, nil
	}
	if id == "privateB" {
		return []core.Friend{{AccountID: "privateA"}}, nil
	}
	return nil, nil
}
func (s syntheticDirectory) ListOutgoing(_ context.Context, id string) ([]core.Friend, error) {
	if id == "privateC" {
		return []core.Friend{{AccountID: "privateA"}}, nil
	}
	return nil, nil
}
func (s syntheticDirectory) Relationship(_ context.Context, a, b string) (core.Relationship, error) {
	if a == "privateC" {
		return core.RelPendingOutgoing, nil
	}
	if b == "privateC" {
		return core.RelPendingIncoming, nil
	}
	if s.blocked && a == "privateB" {
		return core.RelBlockedBySelf, nil
	}
	return core.RelFriends, nil
}
func TestNativeDirectory(t *testing.T) {
	p := Provider{client: Client{ID: "fluxer"}, subjectKey: []byte(strings.Repeat("x", 32))}
	eligible := func(_ context.Context, id string) (string, error) {
		if id == "privateD" {
			return "", nil
		}
		return "player" + id[7:], nil
	}
	ctx := context.Background()
	d, err := p.Snapshot(ctx, syntheticDirectory{}, eligible)
	if err != nil || len(d.Members) != 3 || len(d.Edges) != 2 {
		t.Fatal("missing or duplicate relationships", err)
	}
	raw, _ := json.Marshal(d)
	if strings.Contains(string(raw), "private") || strings.Contains(string(raw), "hidden") {
		t.Fatal("private field leaked")
	}
	sub := func(id string) string { return p.claims(Profile{ID: id})["sub"].(string) }
	pending := Edge{sub("privateC"), sub("privateA"), true}
	if d.Edges[0] != pending && d.Edges[1] != pending {
		t.Fatal("request direction changed")
	}
	d, err = p.Snapshot(ctx, syntheticDirectory{blocked: true}, eligible)
	if err != nil || len(d.Edges) != 1 || d.Edges[0] != pending {
		t.Fatal("block missed")
	}
	if d, err = p.Snapshot(ctx, syntheticDirectory{loop: true}, eligible); d != nil || err == nil {
		t.Fatal("repeated cursor accepted")
	}
	if d, err = p.Snapshot(ctx, syntheticDirectory{}, func(context.Context, string) (string, error) { return "", context.DeadlineExceeded }); d != nil || err == nil {
		t.Fatal("failed policy accepted")
	}
}
