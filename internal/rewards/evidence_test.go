package rewards

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSharedSwitchGames(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("X-Internal-Key") != "internal" || r.Header.Get("X-Admin-Key") != "" || r.URL.Path != "/internal/v1/compatibility/switch" {
			t.Error("wrong credentials or path")
		}
		fmt.Fprint(w, `{"games":["arms"]}`)
	}))
	defer srv.Close()
	c := New(srv.URL, "internal", "admin")
	for range 2 {
		if !c.SharedSwitchGames(context.Background())["arms"] {
			t.Fatal("missing game")
		}
	}
	if calls != 1 {
		t.Fatal(calls)
	}
}
