// SPDX-License-Identifier: AGPL-3.0-only
package admin

import (
	"github.com/openpak/website/internal/fairplay"
	"net/http"
)

func (s *Server) fairPlay(w http.ResponseWriter, r *http.Request) {
	if r.Method == "POST" {
		r.Body = http.MaxBytesReader(w, r.Body, 8192)
		ws, ok := s.authorizePost(w, r)
		if !ok {
			return
		}
		if _, ok = fairplay.Call(w, r, "review", ws.AccountID); ok {
			_ = s.DB.AddAudit(r.Context(), ws.AccountID, "fairplay.review", "case="+r.PostFormValue("id")+" action="+r.PostFormValue("action"))
			http.Redirect(w, r, "/admin/fair-play", 303)
		}
		return
	}
	ws, ok := s.authorize(w, r)
	if !ok {
		return
	}
	data, ok := fairplay.Call(w, r, "queue", ws.AccountID)
	if !ok {
		return
	}
	filter := r.URL.Query().Get("account")
	rows := data.Cases[:0]
	for _, c := range data.Cases {
		if filter == "" || filter == c.Account {
			rows = append(rows, c)
		}
	}
	data.Cases = rows
	s.render(w, 200, "admin_fair_play.html", struct {
		base
		fairplay.Data
		Filter string
	}{s.page(r, ws, "Pakka fair play"), data, filter})
}
