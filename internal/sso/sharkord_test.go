package sso

import (
	"context"
	"testing"
)

func TestSharkordPairwiseResolution(t *testing.T) {
	p := &Provider{client: Client{ID: "sharkord"}, subjectKey: []byte("unit-test")}
	sub := p.claims(Profile{ID: "privateD"})["sub"].(string)
	other := &Provider{client: Client{ID: "fluxer"}, subjectKey: p.subjectKey}
	ctx := context.Background()
	resolve := p.SharkordResolver(syntheticDirectory{})
	for _, bad := range []string{"privateD", "", other.claims(Profile{ID: "privateD"})["sub"].(string)} {
		if resolve(ctx, bad) != "" {
			t.Fatal("untrusted identity")
		}
	}
	if resolve(ctx, sub) != "privateD" || resolve(ctx, sub) != "privateD" {
		t.Fatal("lost subject")
	}
	if p.SharkordResolver(syntheticDirectory{loop: true})(ctx, sub) != "" {
		t.Fatal("bad cursor")
	}
}
