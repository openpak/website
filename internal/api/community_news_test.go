package api

import (
	"context"
	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/store"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestCommunityNews(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("COMMUNITY_NEWS_DIR", dir)
	if err := os.WriteFile(filepath.Join(dir, "news.json"), []byte(`{"items":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	allowed := false
	s := Server{Chat: &chat.Client{CommunityEligible: func(context.Context, string) bool { return allowed }}}
	check := func(suffix string, status int) {
		w := httptest.NewRecorder()
		s.handleCommunityNews(w, httptest.NewRequest("GET", "/api/v1/me/community/news"+suffix, nil), store.APIToken{})
		if w.Code != status {
			t.Fatal(w.Code)
		}
	}
	check("", 403)
	allowed = true
	check("", 200)
	check("?image=../news.json", 404)
}
