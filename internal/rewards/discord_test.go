package rewards

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDiscordLink(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		if r.Method != "POST" || r.URL.Path != "/internal/v1/accounts/abcd1234/discord-link" || r.Header.Get("X-Internal-Key") != "test-key" || json.NewDecoder(r.Body).Decode(&body) != nil || len(body) != 1 || len(body["subject_hash"]) != 64 || strings.Contains(body["subject_hash"], "123456789012345678") {
			t.Error("invalid claim")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	if err := New(server.URL, "test-key", "").DiscordLink(context.Background(), "abcd1234", "123456789012345678"); err != nil {
		t.Fatal(err)
	}
}
