package sso

import (
	"context"
	"net/http/httptest"
	"strings"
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

func TestSharkordDirectory(t *testing.T) {
	p := &Provider{client: Client{ID: "sharkord"}, subjectKey: []byte("test")}
	key := strings.Repeat("x", 32)
	for _, tc := range []struct {
		loop bool
		key  string
		want int
	}{{false, "wrong", 401}, {true, key, 503}, {false, key, 200}} {
		r := httptest.NewRequest("POST", "/", nil)
		r.Header.Set("Authorization", "Bearer "+tc.key)
		w := httptest.NewRecorder()
		p.SharkordDirectory(key, syntheticDirectory{loop: tc.loop}, func(ctx context.Context, id string) (string, error) {
			if id == "privateC" {
				return "approved", nil
			}
			return "", nil
		})(w, r)
		if w.Code != tc.want || strings.Contains(w.Body.String(), "private") || strings.Contains(w.Body.String(), "edges") || strings.Count(w.Body.String(), `"sub"`) != map[bool]int{true: 1}[tc.want == 200] {
			t.Fatal(w.Code, w.Body.String())
		}
	}
}
