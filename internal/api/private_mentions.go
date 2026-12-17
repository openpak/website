package api

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/openpak/website/internal/chat"
	"github.com/openpak/website/internal/store"
)

// Only inspect current conversation members. Never resolve arbitrary private
// text against a public directory or include a message in a live hint.
func (s *Server) PrivateMentions(parent context.Context, author, room string, id int64, body string, members []string) {
	if id < 1 || s.Chat == nil || s.Chat.CommunityEligible == nil || !strings.Contains(body, "@") {
		return
	}
	handles := mentionHandles(body)
	if len(handles) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	source := "dm"
	if room != "" {
		source = "group"
	}
	message := strconv.FormatInt(id, 10)
	for _, recipient := range members {
		if recipient == "" || recipient == author || !s.Chat.CommunityEligible(ctx, recipient) {
			continue
		}
		a, e := s.Identity.GetAccount(ctx, recipient)
		if e != nil || a.ID != recipient || a.Status != "active" || !slices.Contains(handles, normalizedMention(a.Handle)) || !s.canMention(ctx, recipient, author) {
			continue
		}
		ref := store.Mention{Source: source, Owner: recipient, Author: author, Community: room, Root: message, Post: source + ":" + message}
		if s.DB.AddMention(ctx, ref) == nil {
			s.mentionHint(recipient)
		}
	}
}

func normalizedMention(handle string) string { return strings.ToLower(strings.TrimPrefix(handle, "@")) }

func (s *Server) privateMention(ctx context.Context, ref store.Mention, handle string) map[string]any {
	id, err := strconv.ParseInt(ref.Root, 10, 64)
	if err != nil || id < 1 || id == 1<<63-1 || ref.Post != ref.Source+":"+ref.Root {
		return nil
	}
	title := "Direct message"
	var text string
	switch ref.Source {
	case "dm":
		if s.Social.CanMessage(ctx, ref.Owner, ref.Author) != nil || s.Social.CanMessage(ctx, ref.Author, ref.Owner) != nil {
			return nil
		}
		line, ok := s.Chat.DirectLine(ctx, ref.Owner, ref.Author, id)
		if !ok {
			return nil
		}
		text = line.Body
	case "group":
		// Chat rechecks membership, pairwise messaging access and the join boundary.
		g, err := s.Chat.Group(ctx, ref.Owner, chat.GroupCommand{Action: "history", Room: ref.Community, Before: id + 1})
		if err != nil || g.Room != ref.Community || !slices.Contains(g.Members, ref.Owner) || !slices.Contains(g.Members, ref.Author) || len(g.Messages) == 0 {
			return nil
		}
		line := g.Messages[0]
		if line.ID != id || line.Deleted || line.Author != ref.Author {
			return nil
		}
		title = g.Title
		text = line.Body
	default:
		return nil
	}
	if !slices.Contains(mentionHandles(text), normalizedMention(handle)) {
		return nil
	}
	a, err := s.Identity.GetAccount(ctx, ref.Author)
	if err != nil || a.ID != ref.Author || a.Status != "active" || a.Handle == "" {
		return nil
	}
	preview := []rune(text)
	if len(preview) > 180 {
		text = string(preview[:180]) + "…"
	}
	return map[string]any{"source": ref.Source, "post": ref.Post, "message": id, "peer": ref.Author, "room": ref.Community, "name": title, "author": "@" + strings.TrimPrefix(a.Handle, "@"), "created": ref.Created, "preview": text, "seen": ref.Seen}
}
