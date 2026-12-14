package chat

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAlertOnlyAfterDelivery(t *testing.T) {
	for _, tc := range []struct {
		status int
		to     string
		want   int
	}{{201, "target", 1}, {403, "target", 0}, {201, "elsewhere", 0}} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			w.Write([]byte(`{"message":{"id":12,"to_account":"` + tc.to + `"}}`))
		}))
		client := New(srv.URL, "test")
		calls := 0
		client.OnDelivered = func(recipient string) {
			if recipient != "target" {
				t.Fatalf("recipient %q", recipient)
			}
			calls++
		}
		_, _ = client.Send(context.Background(), "sender", "target", "body", "")
		srv.Close()
		if calls != tc.want {
			t.Fatalf("status %d recipient %s: %d calls", tc.status, tc.to, calls)
		}
	}
}
