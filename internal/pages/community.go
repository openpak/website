package pages

import (
	"net/http"

	"github.com/openpak/website/internal/news"
	"github.com/openpak/website/internal/pakkachat"
)

type communityPage struct {
	baseData
	Articles  []news.Article
	Assistant bool
	Games     map[string]string
}

func (s *Server) registerCommunity(mux *http.ServeMux) {
	mux.HandleFunc("GET /account/community", func(w http.ResponseWriter, r *http.Request) {
		v := s.viewerOf(w, r)
		if v == nil {
			http.Redirect(w, r, "/login?next=%2Faccount%2Fcommunity", http.StatusSeeOther)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		games := map[string]string{}
		titles, _ := s.DB.ListRequests(r.Context(), "title", "")
		for _, title := range titles {
			if link := VerseURL(title); link != "" {
				games[title.Name] = link
			}
		}
		s.render(w, 200, "community.html", communityPage{baseData: s.data(r, v, "Community"), Articles: s.News.Latest(r.Context(), 4), Assistant: s.CommunityPakka != nil && s.PakkaEligible(r.Context(), v.AccountID), Games: games})
	})
	mux.HandleFunc("POST /account/community", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 65536)
		v, ok := s.postGuard(w, r)
		if !ok {
			return
		}
		s.Chat.ForwardCommunity(w, r.Context(), v.AccountID, r.PostFormValue("command"))
	})
	for _, route := range pakkachat.Routes {
		mux.HandleFunc(route.Method+" /account/community/pakka"+route.Pattern, func(w http.ResponseWriter, r *http.Request) {
			v := s.requireViewer(w, r)
			if v == nil {
				return
			}
			if s.CommunityPakka == nil || !s.PakkaEligible(r.Context(), v.AccountID) || !s.Sessions.CheckCSRF(v.CoreSessionID, r.Header.Get("X-CSRF-Token")) {
				http.Error(w, "Unavailable", 403)
				return
			}
			w.Header().Set("Cache-Control", "private, no-store")
			s.CommunityPakka.Forward(w, r, pakkachat.Principal{AccountID: v.AccountID, CoreSessionID: v.CoreSessionID}, route)
		})
	}
}
