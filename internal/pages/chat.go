package pages

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/i18n"
)

// The chat page (universal-social-prd US-5, platform-wiiu-prd WU-4): the
// same message store the phone reads and the Wii U surfaces read. A message
// sent here is the one that appears on a friend's console. Server-rendered,
// no script: a conversation is a form post away.

type chatView struct {
	Pins []chat.Message
	Next int64
	baseData
	Available bool
	Peers     []chatPeer        // friends who could join a conversation
	Threads   []chatThread      // existing conversations, newest message first
	With      *chatPeer         // the open conversation, when ?with= names a friend
	Messages  []chatLine        // its history, oldest last
	ReplyTo   string            // pre-fills the reply box after ?with=
	Names     map[string]string // peer account id -> display name
}

type chatPeer struct {
	AccountID   string
	DisplayName string
}

type chatThread struct {
	Unread   int
	Peer     chatPeer
	Newest   chat.Message
	When     string
	Outgoing bool   // the newest line is the viewer's own
	Preview  string // the newest line as it may be shown: plain text, or a kind name
}

type chatLine struct {
	Parent   string
	Message  chat.Message
	Body     string
	When     string
	Outgoing bool
}

func (s *Server) handleChat(w http.ResponseWriter, r *http.Request) {
	v := s.requireViewer(w, r)
	if v == nil {
		return
	}
	ctx := r.Context()
	view := chatView{baseData: s.data(r, v, i18n.T(i18n.FromRequest(r), "chat.title")), Names: map[string]string{}}
	if s.Chat == nil {
		s.render(w, http.StatusOK, "chat.html", view)
		return
	}
	view.Available = true

	friends, err := s.Social.ListFriends(ctx, v.AccountID)
	if err != nil {
		s.log.Error("chat: friends", "err", err)
	}
	for _, f := range friends {
		view.Names[f.AccountID] = f.DisplayName
		view.Peers = append(view.Peers, chatPeer{AccountID: f.AccountID, DisplayName: f.DisplayName})
	}
	nameOf := func(id string) string {
		if n, ok := view.Names[id]; ok && n != "" {
			return n
		}
		return id
	}

	convs, err := s.Chat.Conversations(ctx, v.AccountID)
	if err != nil {
		if !errors.Is(err, chat.ErrUnavailable) {
			s.log.Error("chat: conversations", "err", err)
		}
	}
	for _, c := range convs {
		view.Threads = append(view.Threads, chatThread{
			Unread: c.Unread, Peer: chatPeer{AccountID: c.Peer, DisplayName: nameOf(c.Peer)},
			Newest:   c.Newest,
			When:     c.Newest.SentAt().UTC().Format("2006-01-02 15:04"),
			Outgoing: c.Newest.From == v.AccountID,
			Preview:  lineBody(c.Newest),
		})
	}

	// An open conversation: only a friend can be on the other side, because
	// only a friend could have messages with us in the first place.
	with := r.URL.Query().Get("with")
	if with != "" {
		for _, p := range view.Peers {
			if p.AccountID == with {
				view.With = &p
				break
			}
		}
	}
	if view.With != nil {
		after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
		ms, err := s.Chat.History(ctx, v.AccountID, with, max(after, 0))
		if err != nil {
			s.log.Error("chat: history", "err", err)
		}
		if len(ms) == 200 {
			view.Next = ms[len(ms)-1].ID
		}
		byID := map[int64]chat.Message{}
		for _, m := range ms {
			if m.Pinned && !m.Deleted {
				view.Pins = append(view.Pins, m)
			}
			byID[m.ID] = m
		}
		for _, m := range ms {
			parent := ""
			if original, ok := byID[m.ReplyTo]; m.ReplyTo != 0 && ok {
				parent = lineBody(original)
			}
			view.Messages = append(view.Messages, chatLine{
				Message: m, Body: lineBody(m), Parent: parent,
				When:     m.SentAt().UTC().Format("2006-01-02 15:04"),
				Outgoing: m.From == v.AccountID,
			})
		}
	}
	s.render(w, http.StatusOK, "chat.html", view)
}

// lineBody renders one message for the page: plain text as itself, the other
// kinds named, escaped either way. The store's bytes never reach the browser
// as markup.
func lineBody(m chat.Message) string {
	if m.Deleted {
		return "Message deleted"
	}
	if m.Kind == "" || m.Kind == "text" {
		return m.Body
	}
	return "[" + strings.ToUpper(m.Kind[:1]) + m.Kind[1:] + " message]"
}

func (s *Server) handleChatSend(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1200000)
	v, ok := s.postGuard(w, r)
	if !ok {
		return
	}
	peer := r.PostFormValue("peer")
	body := strings.TrimSpace(r.PostFormValue("body"))
	back := "/account/chat"
	if peer != "" {
		back += "?with=" + url.QueryEscape(peer)
	}
	if s.Chat == nil {
		http.Redirect(w, r, back+"&m=chat+unavailable", http.StatusSeeOther)
		return
	}
	if action := r.PostFormValue("action"); action != "" {
		id, err := strconv.ParseInt(r.PostFormValue("id"), 10, 64)
		if action == "download" {
			out, e := s.Chat.Group(r.Context(), v.AccountID, chat.GroupCommand{Action: "download_dm", Target: peer, Message: id})
			writePrivateFile(w, out, e)
			return
		}
		if action == "read" && err == nil && id > 0 && peer != "" {
			if err = s.Chat.Read(r.Context(), v.AccountID, peer, id); err != nil {
				back += "&m=Could+not+mark+as+read"
			}
			http.Redirect(w, r, back, http.StatusSeeOther)
			return
		}
		if err != nil || peer == "" || (action != "delete" && s.Social.CanMessage(r.Context(), v.AccountID, peer) != nil) {
			http.Redirect(w, r, back+"&m=Message+unavailable", http.StatusSeeOther)
			return
		}
		if _, err = s.Chat.Change(r.Context(), v.AccountID, peer, id, action, body); err != nil {
			back += "&m=Could+not+update+message"
		}
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	name, data, valid := readPrivateFile(r)
	if !valid {
		http.Error(w, "Choose one file up to 1 MiB", 400)
		return
	}
	if (body == "" && name == "") || peer == "" {
		http.Redirect(w, r, back+"&m=Write+a+message+first", http.StatusSeeOther)
		return
	}
	// The core decides who may message whom; the chat service only checks friendship, and a
	// block does not end a friendship.
	switch err := s.Social.CanMessage(r.Context(), v.AccountID, peer); {
	case errors.Is(err, core.ErrBlocked):
		http.Redirect(w, r, back+"&m=chat-blocked", http.StatusSeeOther)
		return
	case errors.Is(err, core.ErrNotAllowed):
		http.Redirect(w, r, back+"&m=chat-notfriends", http.StatusSeeOther)
		return
	case err != nil:
		s.log.Error("chat: check interaction", "err", err)
		http.Redirect(w, r, back+"&m=The+message+could+not+be+sent", http.StatusSeeOther)
		return
	}
	var replyTo int64
	if raw := r.PostFormValue("reply_to"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id < 1 {
			http.Redirect(w, r, back+"&m=Message+unavailable", http.StatusSeeOther)
			return
		}
		replyTo = id
	}
	if _, err := s.Chat.SendFile(r.Context(), v.AccountID, peer, body, "", replyTo, name, data); err != nil {
		s.log.Error("chat send", "err", err)
		http.Redirect(w, r, back+"&m=The+message+could+not+be+sent", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}

func readPrivateFile(r *http.Request) (string, []byte, bool) {
	if r.MultipartForm == nil || len(r.MultipartForm.File["file"]) == 0 {
		return "", nil, true
	}
	files := r.MultipartForm.File["file"]
	if len(files) != 1 || files[0].Size < 1 || files[0].Size > 1<<20 {
		return "", nil, false
	}
	file, err := files[0].Open()
	if err != nil {
		return "", nil, false
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	return files[0].Filename, data, err == nil
}
func writePrivateFile(w http.ResponseWriter, out chat.GroupResult, err error) {
	w.Header().Set("Cache-Control", "private, no-store")
	if err != nil || len(out.Attachment) == 0 {
		http.Error(w, "File unavailable", 404)
		return
	}
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": out.Filename}))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Write(out.Attachment)
}
