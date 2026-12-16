package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const lobbyHelp = "**Community groups** · `!lobbies` to browse · `!lobby games kart` to search titles · `!lobby host GAME SIZE Plan` to preview a public group.\nJoin the match separately in your game."
const lobbyUnavailable = "Group unavailable. Refresh with `!lobbies`."

type communityCommand struct {
	Event    string `json:"event,omitempty"`
	Action   string `json:"action"`
	Channel  string `json:"channel,omitempty"`
	Post     int64  `json:"post,omitempty"`
	Capacity int    `json:"capacity,omitempty"`
	Body     string `json:"body,omitempty"`
	Nonce    string `json:"nonce,omitempty"`
}
type lobbyDraft struct {
	game  int64
	title string
	cmd   communityCommand
	until time.Time
}
type lobbyDrafts struct {
	sync.Mutex
	pending map[string]lobbyDraft
}

func (d *lobbyDrafts) save(id string, v lobbyDraft) bool {
	d.Lock()
	defer d.Unlock()
	if d.pending == nil {
		d.pending = map[string]lobbyDraft{}
	}
	if len(d.pending) >= 2048 {
		return false
	}
	d.pending[id] = v
	time.AfterFunc(5*time.Minute, func() { d.take(id, v.cmd.Nonce) })
	return true
}
func (d *lobbyDrafts) take(id, code string) (lobbyDraft, bool) {
	d.Lock()
	defer d.Unlock()
	v, ok := d.pending[id]
	if !ok || v.cmd.Nonce != code {
		return lobbyDraft{}, false
	}
	delete(d.pending, id)
	return v, time.Now().Before(v.until)
}

type communitySnapshot struct {
	Events   []calendarEntry
	Channels []struct {
		Name, Category          string
		Private, Muted, History bool
		GroupWrite              bool `json:"group_write"`
	}
	Lobbies []struct {
		ID              int64
		Channel, Body   string
		Capacity, Count int
		Own, Joined     bool
		Expires         time.Time
	}
}

func (s *Server) communityCall(ctx context.Context, id string, cmd communityCommand) (communitySnapshot, bool) {
	var out communitySnapshot
	raw, _ := json.Marshal(cmd)
	buf := verseBuffer{status: 200, header: make(http.Header)}
	if !s.Chat.ForwardCommunity(&buf, ctx, id, string(raw)) {
		// Chat enrolls first-time members only on an ordinary list request.
		// Retry the read once under the same policy. Never replay mutations.
		if cmd.Action != "lobbies" || buf.status != 403 || os.Getenv("COMMUNITY_OPEN_ENROLLMENT") != "1" || s.Chat.CommunityBackend == nil {
			return out, false
		}
		list := verseBuffer{status: 200, header: make(http.Header)}
		if !s.Chat.ForwardCommunity(&list, ctx, id, `{"action":"list"}`) {
			return out, false
		}
		buf = verseBuffer{status: 200, header: make(http.Header)}
		if !s.Chat.ForwardCommunity(&buf, ctx, id, string(raw)) {
			return out, false
		}
	}
	if buf.status != 200 || json.Unmarshal(buf.Bytes(), &out) != nil {
		return out, false
	}
	return out, true
}

func (snap communitySnapshot) list(page int) string {
	var out strings.Builder
	out.WriteString("**Public Community groups** · Members are visible in the app. Join the match separately in your game.\n")
	shown := 0
	for _, room := range snap.Lobbies {
		if room.ID <= 0 || room.Capacity < 2 || !room.Expires.After(time.Now()) {
			continue
		}
		shown++
		if shown <= 4*(page-1) {
			continue
		}
		if shown > 4*page {
			fmt.Fprintf(&out, "\nNext · `!lobbies %d`", page+1)
			break
		}
		button := fmt.Sprintf("`!lobby join %d`", room.ID)
		switch {
		case room.Own:
			button = fmt.Sprintf("Hosting · `!lobby close %d`", room.ID)
		case room.Joined:
			button = fmt.Sprintf("Joined · `!lobby leave %d`", room.ID)
		case room.Count >= room.Capacity:
			button = "Full"
		}
		fmt.Fprintf(&out, "\n`%s` · `%s`\n%d/%d · Ends <t:%d:R> · %s\n", versePlain(room.Body, 100), versePlain(room.Channel, 24), room.Count, room.Capacity, room.Expires.Unix(), button)
	}
	if shown <= 4*(page-1) {
		out.WriteString("No active groups on this page.\n")
	}
	out.WriteString("\nFind a title · `!lobby games kart`")
	return out.String()
}

// FluxerLobby accepts standalone Pakka DMs. The account comes exclusively
// from the private bridge. No channel, role or membership is caller supplied.
func (s *Server) FluxerLobby(ctx context.Context, id, command string) (string, bool) {
	if id == "" || s.Chat == nil || s.Chat.CommunityEligible == nil || !s.Chat.CommunityEligible(ctx, id) {
		return "", false
	}
	args := strings.Fields(command)
	if len(args) == 0 || len(command) > 240 || strings.ContainsAny(command, "\n\r") {
		return lobbyHelp, true
	}
	snap, ok := s.communityCall(ctx, id, communityCommand{Action: "lobbies"})
	if !ok {
		return "Community groups unavailable. Try again shortly.", true
	}
	if args[0] == "!lobbies" && len(args) <= 2 {
		page := 1
		if len(args) == 2 {
			page, _ = strconv.Atoi(args[1])
		}
		if page < 1 || page > 25 {
			return lobbyHelp, true
		}
		return snap.list(page), true
	}
	if args[0] != "!lobby" || len(args) < 2 {
		return lobbyHelp, true
	}
	op := args[1]
	if op == "join" || op == "leave" || op == "close" {
		if len(args) != 3 {
			return lobbyHelp, true
		}
		target, err := strconv.ParseInt(args[2], 10, 64)
		if err != nil || target <= 0 {
			return lobbyUnavailable, true
		}
		for _, r := range snap.Lobbies {
			if r.ID != target || !r.Expires.After(time.Now()) || r.Capacity < 2 {
				continue
			}
			cmd := communityCommand{Action: op, Post: target, Channel: r.Channel}
			reply := "Joined. Start the match separately in your game."
			switch op {
			case "join":
				if r.Joined || r.Own {
					return "Already in this group.", true
				}
				if r.Count >= r.Capacity {
					return "This group is full.", true
				}
			case "leave":
				if r.Own {
					return fmt.Sprintf("You host this group. Close it for everyone with `!lobby close %d`.", target), true
				}
				if !r.Joined {
					return lobbyUnavailable, true
				}
				reply = "Left the group."
			case "close":
				if !r.Own {
					return lobbyUnavailable, true
				}
				cmd.Action = "leave"
				reply = "Closed the group."
			}
			if _, ok := s.communityCall(ctx, id, cmd); !ok {
				return "Could not verify the change. Check `!lobbies`.", true
			}
			return reply, true
		}
		return lobbyUnavailable, true
	}
	if op == "cancel" && len(args) == 3 {
		if _, ok := s.lobbyDrafts.take(id, args[2]); ok {
			return "Group draft cancelled.", true
		}
		return "No matching draft.", true
	}
	if !(op == "games" || op == "host" && len(args) >= 4 || op == "confirm" && len(args) == 3) {
		return lobbyHelp, true
	}
	writable := map[string]bool{}
	for _, ch := range snap.Channels {
		if ch.Category == "platforms" && !ch.Private && ch.GroupWrite {
			writable[ch.Name] = true
		}
	}
	titles, err := s.DB.ListRequests(ctx, "title", "")
	if err != nil {
		return "Game catalogue unavailable.", true
	}
	var draft lobbyDraft
	var game int64
	page := 1
	query := ""
	switch op {
	case "games":
		terms := args[2:]
		if len(terms) > 0 && strings.HasPrefix(terms[0], "page=") {
			page, err = strconv.Atoi(strings.TrimPrefix(terms[0], "page="))
			if err != nil || page < 1 || page > len(titles)+1 {
				return lobbyHelp, true
			}
			terms = terms[1:]
		}
		query = strings.Join(terms, " ")
		if len(query) > 180 || strings.ContainsRune(query, 96) {
			return "Use a shorter title or console name.", true
		}
	case "host":
		game, _ = strconv.ParseInt(args[2], 10, 64)
	case "confirm":
		draft, ok = s.lobbyDrafts.take(id, args[2])
		if !ok {
			return "Group draft expired, cancelled or already used.", true
		}
		game = draft.game
	}
	var results strings.Builder
	found := 0
	for _, t := range titles {
		channel := strings.ReplaceAll(strings.ToLower(t.Console), " ", "-")
		if t.ID <= 0 || !writable[channel] || strings.TrimSpace(t.Name) == "" {
			continue
		}
		if op == "games" {
			label := t.Name + " · " + t.Console
			if !strings.Contains(strings.ToLower(label), strings.ToLower(query)) {
				continue
			}
			if found < 6*(page-1) {
				found++
				continue
			}
			if found == 6*page {
				fmt.Fprintf(&results, "Next · `%s`\n", strings.TrimSpace(fmt.Sprintf("!lobby games page=%d %s", page+1, query)))
				break
			}
			fmt.Fprintf(&results, "`%s` · `!lobby host %d 4`\n", versePlain(label, 82), t.ID)
			found++
			continue
		}
		if t.ID != game {
			continue
		}
		if op == "confirm" {
			if draft.title != t.Name || draft.cmd.Channel != channel {
				return lobbyUnavailable, true
			}
			if _, ok := s.communityCall(ctx, id, draft.cmd); !ok {
				return "Could not verify publication. Check `!lobbies` before trying again.", true
			}
			return "Public group hosted. Use `!lobbies` to manage it.", true
		}
		capacity, err := strconv.Atoi(args[3])
		plan := strings.Join(args[4:], " ")
		if err != nil || capacity < 2 || capacity > 64 || utf8.RuneCountInString(plan) > 100 {
			return "Choose 2–64 players and at most 100 characters for your plan.", true
		}
		body := t.Name
		if plan != "" {
			body += " · " + plan
		}
		var nonce [16]byte
		if _, err := rand.Read(nonce[:]); err != nil {
			return "", false
		}
		code := hex.EncodeToString(nonce[:])
		cmd := communityCommand{Action: "host_lobby", Channel: channel, Body: body, Capacity: capacity, Nonce: code}
		if !s.lobbyDrafts.save(id, lobbyDraft{game, t.Name, cmd, time.Now().Add(5 * time.Minute)}) {
			return "Drafts busy. Try again shortly.", true
		}
		return fmt.Sprintf("**Public group preview** · `%s` · %d players · up to 2 hours\n```\n%s\n```\nMembers are visible in the app. Keep private codes and personal details out.\nWithin five minutes · `!lobby confirm %s` or `!lobby cancel %s`", versePlain(channel, 24), capacity, versePlain(body, 300), code, code), true
	}
	if results.Len() > 0 {
		return results.String() + "Replace 4 with the group size. Add an optional plan after the size.", true
	}
	return "No matching game on a platform where you can host.", true
}
