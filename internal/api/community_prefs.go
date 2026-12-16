package api

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/openpak/website/internal/store"
)

func (s *Server) handleGetCommunityChannels(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	w.Header().Set("Cache-Control", "private, no-store")
	prefs, err := s.DB.GetCommunityChannelPrefs(r.Context(), tok.AccountID)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "channel preferences unavailable")
		return
	}
	writeJSON(w, http.StatusOK, prefs)
}

func (s *Server) handlePutCommunityChannels(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	w.Header().Set("Cache-Control", "private, no-store")
	var input struct {
		Games     []int64  `json:"games"`
		Platforms []string `json:"platforms"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	if err := dec.Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid channel preferences payload")
		return
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		writeError(w, http.StatusBadRequest, "invalid channel preferences payload")
		return
	}
	saved, err := s.DB.SetCommunityChannelPrefs(r.Context(), tok.AccountID, input.Games, input.Platforms)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "channel preferences unavailable")
		return
	}
	s.live.account(tok.AccountID, "channel-prefs")
	writeJSON(w, http.StatusOK, saved)
}
