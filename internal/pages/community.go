package pages

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/openpak/website/internal/news"
	"github.com/openpak/website/internal/pakkachat"
)

type publicUpdate struct {
	Title, Body string
	Date        time.Time
}

func publicUpdates() ([]publicUpdate, *publicUpdate) {
	dir := os.Getenv("COMMUNITY_NEWS_DIR")
	if dir == "" {
		return nil, nil
	}
	raw, err := os.ReadFile(filepath.Join(dir, "news.json"))
	var feed struct {
		Items []publicUpdate
		Rules *publicUpdate
	}
	if err != nil || json.Unmarshal(raw, &feed) != nil {
		return nil, nil
	}
	return feed.Items[:min(len(feed.Items), 20)], feed.Rules
}

type communityPage struct {
	Updates []publicUpdate
	Rules   *publicUpdate
	baseData
	Articles []news.Article

	Games map[string]string
}

func (s *Server) registerCommunity(mux *http.ServeMux) {
	mux.HandleFunc("GET /account/community", func(w http.ResponseWriter, r *http.Request) {
		v := s.viewerOf(w, r)
		if v == nil {
			http.Redirect(w, r, "/login?next="+url.QueryEscape(linkNext(r.URL.RequestURI())), http.StatusSeeOther)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		if s.Chat == nil || s.Chat.CommunityEligible == nil || !s.Chat.CommunityEligible(r.Context(), v.AccountID) {
			http.Error(w, "Community chat requires an active, eligible adult account.", http.StatusForbidden)
			return
		}
		games := map[string]string{}
		titles, _ := s.DB.ListRequests(r.Context(), "title", "")
		for _, title := range titles {
			if link := VerseURL(title); link != "" {
				games[title.Name] = link
			}
		}
		updates, rules := publicUpdates()
		s.render(w, 200, "community.html", communityPage{Updates: updates, Rules: rules, baseData: s.data(r, v, "Community"), Articles: s.News.Latest(r.Context(), 4), Games: games})
	})
	mux.HandleFunc("POST /account/community", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 4500000)
		v, ok := s.postGuard(w, r)
		if !ok {
			return
		}
		s.Chat.ForwardCommunity(w, r.Context(), v.AccountID, r.PostFormValue("command"))
	})
	mux.HandleFunc("POST /account/community/results", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 8192)
		v, ok := s.postGuard(w, r)
		if !ok {
			return
		}
		if s.Chat == nil || s.Chat.CommunityEligible == nil || !s.Chat.CommunityEligible(r.Context(), v.AccountID) {
			http.Error(w, "Unavailable", 403)
			return
		}
		CommunityResults(w, r, s.DB, v.AccountID, r.PostFormValue("result"))
	})
	for _, route := range pakkachat.Routes {
		mux.HandleFunc(route.Method+" /account/community/pakka"+route.Pattern, func(w http.ResponseWriter, r *http.Request) {
			v := s.requireViewer(w, r)
			if v == nil {
				return
			}
			if s.CommunityPakka == nil || s.Chat == nil || s.Chat.CommunityEligible == nil || !s.Chat.CommunityEligible(r.Context(), v.AccountID) || !s.Sessions.CheckCSRF(v.CoreSessionID, r.Header.Get("X-CSRF-Token")) {
				http.Error(w, "Unavailable", 403)
				return
			}
			w.Header().Set("Cache-Control", "private, no-store")
			s.CommunityPakka.Forward(w, r, pakkachat.Principal{AccountID: v.AccountID, CoreSessionID: v.CoreSessionID}, route)
		})
	}
}
