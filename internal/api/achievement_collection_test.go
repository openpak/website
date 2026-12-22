package api

import (
	"github.com/openpak/website/internal/achievements"
	"github.com/openpak/website/internal/store"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAchievementCollection(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() != "/internal/accounts/owner/achievement-collection" || r.Header.Get("X-Internal-Key") != "test-key" {
			t.Error("wrong account or key")
		}
		w.Write([]byte(`{"games":[{"network":"switch","items":[{"name":"Champion","progress":100,"internal":"private"}]}]}`))
	}))
	defer server.Close()
	s := &Server{}
	for _, code := range []int{503, 200} {
		w := httptest.NewRecorder()
		s.handleAchievements(w, httptest.NewRequest("GET", "/api/v1/me/achievements?account=someone", nil), store.APIToken{AccountID: "owner"})
		if w.Code != code || w.Header().Get("Cache-Control") != "private, no-store" || strings.Contains(w.Body.String(), "internal") || code == 200 && !strings.Contains(w.Body.String(), "Champion") {
			t.Fatal(w.Code, w.Body.String())
		}
		s.Achievements = achievements.New(server.URL, "test-key")
	}
}
