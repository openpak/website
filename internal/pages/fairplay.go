// SPDX-License-Identifier: AGPL-3.0-only
package pages

import (
	"github.com/openpak/website/internal/fairplay"
	"net/http"
)

func (s *Server) fairPlay(w http.ResponseWriter, r *http.Request) {
	if r.Method == "POST" {
		r.Body = http.MaxBytesReader(w, r.Body, 8192)
		v, ok := s.postGuard(w, r)
		if !ok {
			return
		}
		op := r.PostFormValue("op")
		if op != "report" && op != "appeal" {
			http.Error(w, "Invalid request", 400)
			return
		}
		if _, ok = fairplay.Call(w, r, op, v.AccountID); ok {
			http.Redirect(w, r, "/fair-play?sent=1", 303)
		}
		return
	}
	v := s.requireViewer(w, r)
	if v == nil {
		return
	}
	data, ok := fairplay.Call(w, r, "mine", v.AccountID)
	if !ok {
		return
	}
	s.render(w, 200, "fair_play.html", struct {
		baseData
		fairplay.Data
		Sent bool
	}{s.data(r, v, "Fair play"), data, r.URL.Query().Get("sent") == "1"})
}
