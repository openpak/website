package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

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

func (s *Server) handleGetCommunityChannelSubscribers(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	w.Header().Set("Cache-Control", "private, no-store")
	if s.Chat == nil || s.Chat.CommunityEligible == nil || !s.Chat.CommunityEligible(r.Context(), tok.AccountID) {
		writeError(w, http.StatusForbidden, "Community unavailable")
		return
	}
	q := r.URL.Query()
	gameRaw := strings.TrimSpace(q.Get("game"))
	platformRaw := strings.TrimSpace(q.Get("platform"))
	if (gameRaw != "") == (platformRaw != "") {
		writeError(w, http.StatusBadRequest, "specify exactly one of game or platform")
		return
	}

	var (
		ids []string
		err error
	)
	if gameRaw != "" {
		gameID, parseErr := strconv.ParseInt(gameRaw, 10, 64)
		if parseErr != nil || gameID <= 0 {
			writeError(w, http.StatusBadRequest, "invalid game id")
			return
		}
		ids, err = s.DB.GameChannelSubscribers(r.Context(), gameID)
	} else {
		slug, ok := store.NormalizePlatformSlug(platformRaw)
		if !ok {
			writeError(w, http.StatusBadRequest, "invalid platform slug")
			return
		}
		ids, err = s.DB.PlatformChannelSubscribers(r.Context(), slug)
	}
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "channel subscribers unavailable")
		return
	}

	out := []string{}
	if len(ids) > 0 {
		if s.Social != nil {
			vis := make([]bool, len(ids))
			forEachIndex(r.Context(), len(ids), rosterWorkers, func(i int) {
				v, _ := s.visibleRelation(r.Context(), tok.AccountID, ids[i])
				vis[i] = v
			})
			if r.Context().Err() != nil {
				writeError(w, http.StatusServiceUnavailable, "channel subscribers unavailable")
				return
			}
			for i, id := range ids {
				if vis[i] {
					out = append(out, id)
				}
			}
		} else {
			out = append(out, ids...)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"account_ids": out})
}
