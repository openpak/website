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
	Self, Query string
	Pins        bool
	baseData
	Names               map[string]string
	Friends, Candidates []chatPeer
	Groups              []chat.GroupSummary
	Active              *chat.GroupSummary
	History             chat.GroupResult
	ReplyNonces         map[int64]string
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
	view := groupView{Self: v.AccountID, Pins: r.URL.Query().Get("pins") == "1", Query: r.PostFormValue("query"), baseData: s.data(r, v, "Group messages"), Names: map[string]string{v.AccountID: "You"}, Failed: r.URL.Query().Get("failed") != ""}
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
		before, _ := strconv.ParseInt(r.FormValue("before"), 10, 64)
		h, e := s.Chat.Group(ctx, v.AccountID, chat.GroupCommand{Action: "history", Room: g.ID, Before: before, Pins: view.Pins, Query: view.Query})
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
		if len(h.Messages) > 0 && !view.Pins && view.Query == "" {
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
		view.ReplyNonces = make(map[int64]string)
		for _, m := range h.Messages {
			rand.Read(key[:])
			view.ReplyNonces[m.ID] = hex.EncodeToString(key[:])
		}
	}
	s.render(w, http.StatusOK, "chat-groups.html", view)
}

func (s *Server) handleGroupAction(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1200000)
	v, ok := s.postGuard(w, r)
	if !ok {
		return
	}
	if r.PostFormValue("action") == "search" {
		s.handleGroupPage(w, r)
		return
	}
	message, _ := strconv.ParseInt(r.PostFormValue("message"), 10, 64)
	reply, _ := strconv.ParseInt(r.PostFormValue("reply_to"), 10, 64)
	through, _ := strconv.ParseInt(r.PostFormValue("through"), 10, 64)
	cmd := chat.GroupCommand{Message: message, ReplyTo: reply, Emoji: r.PostFormValue("emoji"), Target: r.PostFormValue("target"), Action: r.PostFormValue("action"), Room: r.PostFormValue("room"), Title: r.PostFormValue("title"), Invite: r.PostForm["invite"], Body: r.PostFormValue("body"), Nonce: r.PostFormValue("nonce"), Muted: r.PostFormValue("muted") == "true", Through: through}
	if cmd.Action == "send" {
		var valid bool
		cmd.Filename, cmd.Attachment, valid = readPrivateFile(r)
		if !valid {
			http.Error(w, "Choose one file up to 1 MiB", 400)
			return
		}
	}
	out, err := s.Chat.Group(r.Context(), v.AccountID, cmd)
	if cmd.Action == "download" {
		writePrivateFile(w, out, err)
		return
	}
	target := groupPath
	if err != nil {
		target += "?failed=1"
	} else if out.Room != "" && cmd.Action != "leave" && cmd.Action != "close" {
		target += "?room=" + url.QueryEscape(out.Room)
		if r.URL.Query().Get("pins") == "1" && cmd.Action != "send" {
			target += "&pins=1"
		}
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}
