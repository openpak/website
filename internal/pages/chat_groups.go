package pages

import (
	"crypto/rand"
	"encoding/hex"
	"github.com/openpak/website/internal/chat"
	"net/http"
	"net/url"
	"slices"
	"strconv"
)

const groupPath = "/account/chat/groups"

type groupView struct {
	baseData
	Names               map[string]string
	Friends, Candidates []chatPeer
	Groups              []chat.GroupSummary
	Active              *chat.GroupSummary
	History             chat.GroupResult
	Nonce               string
	Earlier, Latest     int64
	Failed              bool
}

func (s *Server) handleGroupPage(w http.ResponseWriter, r *http.Request) {
	v := s.requireViewer(w, r)
	if v == nil {
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	ctx := r.Context()
	view := groupView{baseData: s.data(r, v, "Group messages"), Names: map[string]string{v.AccountID: "You"}, Failed: r.URL.Query().Get("failed") != ""}
	friends, err := s.Social.ListFriends(ctx, v.AccountID)
	if err != nil {
		view.Failed = true
	}
	for _, f := range friends {
		view.Names[f.AccountID] = f.DisplayName
		view.Friends = append(view.Friends, chatPeer{AccountID: f.AccountID, DisplayName: f.DisplayName})
	}
	result, err := s.Chat.Group(ctx, v.AccountID, chat.GroupCommand{Action: "list"})
	if err != nil {
		view.Failed = true
	}
	view.Groups = result.Groups
	for _, g := range result.Groups {
		if !g.Joined || g.Unavailable || g.ID != r.URL.Query().Get("room") {
			continue
		}
		before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
		h, e := s.Chat.Group(ctx, v.AccountID, chat.GroupCommand{Action: "history", Room: g.ID, Before: before})
		if e != nil {
			view.Failed = true
			break
		}
		if h.Owner != "" {
			g.Mine = h.Owner == v.AccountID
			g.Owner = h.Owner
			g.Title = h.Title
		}
		if g.Mine && len(h.Members)+len(h.Pending) < 10 {
			for _, f := range view.Friends {
				if !slices.Contains(h.Members, f.AccountID) && !slices.Contains(h.Pending, f.AccountID) {
					view.Candidates = append(view.Candidates, f)
				}
			}
		}
		view.Active = &g
		if len(h.Messages) > 0 {
			view.Latest = h.Messages[0].ID
		}
		if len(h.Messages) == 100 {
			view.Earlier = h.Messages[99].ID
		}
		slices.Reverse(h.Messages)
		view.History = h
		var key [16]byte
		rand.Read(key[:])
		view.Nonce = hex.EncodeToString(key[:])
	}
	s.render(w, http.StatusOK, "chat-groups.html", view)
}

func (s *Server) handleGroupAction(w http.ResponseWriter, r *http.Request) {
	v, ok := s.postGuard(w, r)
	if !ok {
		return
	}
	through, _ := strconv.ParseInt(r.PostFormValue("through"), 10, 64)
	cmd := chat.GroupCommand{Target: r.PostFormValue("target"), Action: r.PostFormValue("action"), Room: r.PostFormValue("room"), Title: r.PostFormValue("title"), Invite: r.PostForm["invite"], Body: r.PostFormValue("body"), Nonce: r.PostFormValue("nonce"), Muted: r.PostFormValue("muted") == "true", Through: through}
	out, err := s.Chat.Group(r.Context(), v.AccountID, cmd)
	target := groupPath
	if err != nil {
		target += "?failed=1"
	} else if out.Room != "" && cmd.Action != "leave" && cmd.Action != "close" {
		target += "?room=" + url.QueryEscape(out.Room)
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}
