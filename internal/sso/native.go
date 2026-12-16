package sso

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/openpak/website/internal/core"
)

// LobbyReply keeps text commands available on older servers. Only choices
// derived from authorized snapshot rows can become reaction controls.
type LobbyReply struct {
	Servers *ServerRooms  `json:"servers,omitempty"`
	Value   string        `json:"value"`
	Groups  []GroupChoice `json:"groups,omitempty"`
	Next    string        `json:"next,omitempty"`
	Draft   string        `json:"draft,omitempty"`
	Heading string        `json:"heading,omitempty"`
}

// ServerRooms carries counts only. There are no account or room identifiers.
type ServerRooms struct {
	Total      int            `json:"total"`
	Responding int            `json:"responding"`
	Checked    int64          `json:"checked"`
	Games      []OccupiedGame `json:"games"`
}
type OccupiedGame struct {
	Title string   `json:"title"`
	Seats [][2]int `json:"seats"`
}

type GroupChoice struct {
	Label  string `json:"label"`
	Action string `json:"action"`
	Detail string `json:"detail,omitempty"`
}

// ReportReply keeps plaintext for earlier servers. Interactive controls
// use only these typed choices, never commands extracted from message text.
type ReportReply struct {
	Receipt string         `json:"receipt,omitempty"`
	Value   string         `json:"value"`
	Choices []ReportChoice `json:"reports,omitempty"`
	Next    string         `json:"next,omitempty"`
}
type ReportChoice struct {
	Game   string `json:"game"`
	Title  string `json:"title"`
	Setup  string `json:"setup,omitempty"`
	Device string `json:"device,omitempty"`
	Worked int    `json:"worked"`
	Failed int    `json:"failed"`
}

type CalendarReply struct {
	Menu    string            `json:"menu,omitempty"`
	Choices map[string]string `json:"choices,omitempty"`
	Value   string            `json:"value"`
	State   string            `json:"state,omitempty"`
	Token   string            `json:"token,omitempty"`
	Start   int64             `json:"start,omitempty"`
	End     int64             `json:"end,omitempty"`
}

type NativeHome interface {
	HomeDirectory
	RequestFriend(context.Context, string, string) error
	AcceptFriend(context.Context, string, string) error
	DeclineFriend(context.Context, string, string) error
	RemoveFriend(context.Context, string, string) error
}

type MissionChoice struct {
	Code  string `json:"code"`
	Label string `json:"label"`
	Item  bool   `json:"item,omitempty"`
}

type AccountMenuReply struct {
	Backups          []string        `json:"backups,omitempty"`
	Invitations      []string        `json:"invitations,omitempty"`
	DeclineChallenge string          `json:"decline_challenge,omitempty"`
	RankChoices      []string        `json:"rank_choices,omitempty"`
	Missions         []MissionChoice `json:"missions,omitempty"`
	Value            string          `json:"value"`
	Section          string          `json:"section,omitempty"`
	Page             int             `json:"page,omitempty"`
	Pages            int             `json:"pages,omitempty"`
	Games            []string        `json:"games,omitempty"`
}

type VerseReactionTarget struct {
	ID     string          `json:"id"`
	Label  string          `json:"label"`
	Counts map[string]int  `json:"counts,omitempty"`
	Mine   map[string]bool `json:"mine,omitempty"`
}

type VerseMenuReply struct {
	Targets []VerseReactionTarget `json:"targets,omitempty"`
	File    string                `json:"file,omitempty"`
	Video   bool                  `json:"video,omitempty"`

	Posts  []string `json:"posts,omitempty"`
	Thread string   `json:"thread,omitempty"`
	Next   string   `json:"next,omitempty"`
	Hidden bool     `json:"hidden,omitempty"`

	Name     string `json:"name,omitempty"`
	Value    string `json:"value"`
	Game     string `json:"game,omitempty"`
	Writable bool   `json:"writable,omitempty"`
	Draft    string `json:"draft,omitempty"`
	Spoiler  bool   `json:"spoiler,omitempty"`
}

type VisibilityReply struct {
	Card      bool   `json:"card"`
	Value     string `json:"value"`
	Audience  string `json:"audience,omitempty"`
	Target    string `json:"target,omitempty"`
	Challenge string `json:"challenge,omitempty"`
	Saved     bool   `json:"saved,omitempty"`
}

// NativeBridge is private to the Fluxer server process. Never mount it on
// the website router. Only verified issuer subjects are valid addresses.
type NativeBridge struct {
	ReportMenu     func(context.Context, string, string) (ReportReply, bool)
	AccountMenu    func(context.Context, string, string) (AccountMenuReply, bool)
	Account        func(context.Context, string, string) (string, bool)
	VisibilityMenu func(context.Context, string, string) (VisibilityReply, bool)
	Visibility     func(context.Context, string, string) (string, bool)
	FriendProfile  func(context.Context, string, string) (string, bool)
	GameExcerpt    func(context.Context, string, int64) string
	VersePreview   func(context.Context, string, string) (string, []byte, bool)
	VerseMenu      func(context.Context, string, string, []byte) (VerseMenuReply, bool)
	VerseMedia     func(context.Context, string, string, []byte) (string, bool)
	Verse          func(context.Context, string, string) (string, bool)
	Calendar       func(context.Context, string, string) (CalendarReply, bool)
	LobbyMenu      func(context.Context, string, string) (LobbyReply, bool)
	Lobby          func(context.Context, string, string) (string, bool)
	GameReport     func(context.Context, string, string) (string, bool)
	StaffRoles     func(context.Context) (map[string][]string, error)
	Activity       func(context.Context, string, string) (string, bool)
	AvatarRefresh  bool
	Provider       *Provider
	Home           NativeHome
	Eligible       func(context.Context, string) (string, error)
	Access         func(context.Context, string) (string, bool, error)
	mu             sync.RWMutex
	index          map[string]string
	until          time.Time
	refresh        sync.Mutex
	friendEvents   friendCursor
}

func (b *NativeBridge) directory(ctx context.Context) (*Directory, error) {
	b.refresh.Lock()
	defer b.refresh.Unlock()
	next := map[string]string{}
	d, err := b.Provider.Snapshot(ctx, b.Home, func(ctx context.Context, id string) (string, error) {
		handle, e := b.Eligible(ctx, id)
		if e == nil && handle != "" {
			sub := b.Provider.claims(Profile{ID: id})["sub"].(string)
			next[sub] = id
		}
		return handle, e
	})
	if err != nil {
		return nil, err
	}
	box, err := b.Provider.accessCipher()
	if err != nil {
		return nil, err
	}
	for i, m := range d.Members {
		d.Members[i].Reference = b64(box.Seal(nil, nil, []byte(next[m.Subject]), []byte(m.Subject)))
	}
	b.mu.Lock()
	b.index = next
	b.until = time.Now().Add(5 * time.Minute)
	b.mu.Unlock()
	return d, nil
}

type nativeRequest struct{ Actor, Peer, Action string }

var errDenied = errors.New("access denied")

func (b *NativeBridge) apply(ctx context.Context, q nativeRequest) (string, error) {
	b.mu.RLock()
	a, p := b.index[q.Actor], b.index[q.Peer]
	fresh := time.Now().Before(b.until)
	b.mu.RUnlock()
	if !fresh || a == "" {
		return "", errDenied
	}
	if handle, err := b.Eligible(ctx, a); err != nil || handle == "" {
		return "", errDenied
	} else if q.Action == "member" && q.Peer == "" {
		return handle, nil
	}
	if p == "" || p == a {
		return "", errDenied
	}
	if handle, err := b.Eligible(ctx, p); err != nil || handle == "" {
		return "", errDenied
	}
	state, err := b.Home.Relationship(ctx, a, p)
	if err != nil {
		return "", errDenied
	}
	if q.Action == "state" {
		switch state {
		case core.RelFriends:
			return "friend", nil
		case core.RelPendingIncoming:
			return "incoming", nil
		case core.RelPendingOutgoing:
			return "outgoing", nil
		case core.RelNone:
			return "none", nil
		case core.RelBlockedByOther, core.RelBlockedBySelf:
			return "blocked", nil
		}
	}
	switch {
	case q.Action == "request" && state == core.RelNone:
		err = b.Home.RequestFriend(ctx, a, p)
	case q.Action == "accept" && state == core.RelPendingIncoming:
		err = b.Home.AcceptFriend(ctx, a, p)
	case q.Action == "cancel" && state == core.RelPendingOutgoing || q.Action == "decline" && state == core.RelPendingIncoming:
		err = b.Home.DeclineFriend(ctx, a, p)
	case q.Action == "remove" && state == core.RelFriends:
		err = b.Home.RemoveFriend(ctx, a, p)
	case q.Action == "request" && state == core.RelPendingOutgoing, q.Action == "accept" && state == core.RelFriends,
		(q.Action == "cancel" || q.Action == "decline" || q.Action == "remove") && state == core.RelNone:
	default:
		return "", errDenied
	}
	if err != nil {
		return "", errDenied
	}
	return "ok", nil
}

var verseUploads = make(chan struct{}, 2)

func (b *NativeBridge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	addr, unix := r.Context().Value(http.LocalAddrContextKey).(*net.UnixAddr)
	if r.Method != "POST" || r.URL.RawQuery != "" || !unix || addr.Net != "unix" || b.Provider == nil || b.Home == nil || b.Eligible == nil {
		w.WriteHeader(403)
		return
	}
	var q nativeRequest
	limit := int64(1024)
	if r.URL.Path == "/verse" {
		limit = 4096
	}
	var input io.Reader = http.MaxBytesReader(w, r.Body, limit)
	if r.URL.Path == "/verse-media" {
		meta, err := base64.StdEncoding.DecodeString(r.Header.Get("X-OpenPak-Command"))
		if err != nil || len(meta) > 2800 || r.ContentLength <= 0 || r.ContentLength > 16<<20 || r.Header.Get("Content-Type") != "application/octet-stream" {
			w.WriteHeader(400)
			return
		}
		input = bytes.NewReader(meta)
	}
	dec := json.NewDecoder(input)
	dec.DisallowUnknownFields()
	if dec.Decode(&q) != nil || dec.Decode(new(any)) != io.EOF {
		w.WriteHeader(400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	switch r.URL.Path {
	case "/friend-changes":
		if q != (nativeRequest{}) {
			w.WriteHeader(400)
			return
		}
		events, ok := b.Home.(core.Events)
		if !ok {
			w.WriteHeader(503)
			return
		}
		bounded, stop := context.WithTimeout(ctx, 5*time.Second)
		defer stop()
		changes, err := b.friendChanges(bounded, events)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		json.NewEncoder(w).Encode(changes)
	case "/friend-profile":
		b.mu.RLock()
		viewer, peer := b.index[q.Actor], b.index[q.Peer]
		fresh := time.Now().Before(b.until)
		b.mu.RUnlock()
		bounded, stop := context.WithTimeout(ctx, 2400*time.Millisecond)
		defer stop()
		friends := func() bool {
			if !fresh || viewer == "" || peer == "" || viewer == peer || q.Action != "" || b.FriendProfile == nil {
				return false
			}
			for _, id := range []string{viewer, peer} {
				if handle, err := b.Eligible(bounded, id); err != nil || handle == "" {
					return false
				}
			}
			state, err := b.Home.Relationship(bounded, viewer, peer)
			return err == nil && state == core.RelFriends
		}
		value := ""
		if friends() {
			if text, ok := b.FriendProfile(bounded, viewer, peer); ok && friends() && bounded.Err() == nil {
				value = text
			}
		}
		json.NewEncoder(w).Encode(map[string]string{"value": value})
	case "/directory":
		if q != (nativeRequest{}) {
			w.WriteHeader(400)
			return
		}
		d, err := b.directory(ctx)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		json.NewEncoder(w).Encode(d)
	case "/staff-roles":
		if b.StaffRoles == nil || q != (nativeRequest{}) {
			w.WriteHeader(403)
			return
		}
		bounded, stop := context.WithTimeout(ctx, 6*time.Second)
		defer stop()
		roles, err := b.StaffRoles(bounded)
		if err != nil || bounded.Err() != nil {
			w.WriteHeader(503)
			return
		}
		grants := make(map[string][]string)
		for id, names := range roles {
			if id == "" {
				continue
			}
			sub := b.Provider.claims(Profile{ID: id})["sub"].(string)
			for _, role := range names {
				switch role {
				case "developer", "moderator", "admin":
					grants[sub] = append(grants[sub], role)
				}
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"grants": grants})
	case "/account", "/visibility", "/calendar", "/lobby", "/game", "/verse-preview", "/verse-media", "/verse", "/game-report", "/activity":
		var attachment []byte
		var verseMenu *VerseMenuReply
		handler := b.Activity
		if r.URL.Path == "/calendar" {
			if b.Calendar == nil || q.Peer != "" || q.Action == "" || len(q.Action) > 160 {
				w.WriteHeader(403)
				return
			}
		} else if r.URL.Path == "/game" {
			game, err := strconv.ParseInt(q.Action, 10, 64)
			if b.GameReport == nil || q.Peer != "" || err != nil || game <= 0 || strconv.FormatInt(game, 10) != q.Action {
				w.WriteHeader(403)
				return
			}
			handler = func(ctx context.Context, id, action string) (string, bool) {
				reports, ok := b.GameReport(ctx, id, "!game "+action)
				if !ok || !strings.HasPrefix(reports, "**") {
					return "", false
				}
				reports, _, _ = strings.Cut(reports, "\n\nSend ")
				card := reports + "\n\nMessage Pakka · `!game " + action + "` to vote · `!verse " + action + "` to read or post publicly.\nReplies here stay in Fluxer."
				if b.GameExcerpt != nil {
					card += b.GameExcerpt(ctx, id, game)
				}
				return card, true
			}
		} else if r.URL.Path == "/verse" || r.URL.Path == "/verse-media" || r.URL.Path == "/verse-preview" {
			handler = b.Verse
			runVerse := func(ctx context.Context, id, command string, media []byte) (string, bool) {
				if b.VerseMenu != nil && strings.HasPrefix(command, "menu !verse ") {
					result, ok := b.VerseMenu(ctx, id, strings.TrimPrefix(command, "menu "), media)
					verseMenu = &result
					return result.Value, ok
				}
				if media != nil {
					return b.VerseMedia(ctx, id, command, media)
				}
				return b.Verse(ctx, id, command)
			}
			if r.URL.Path == "/verse" && b.Verse != nil {
				handler = func(ctx context.Context, id, command string) (string, bool) { return runVerse(ctx, id, command, nil) }
			}
			if r.URL.Path == "/verse-preview" {
				if b.VersePreview == nil {
					w.WriteHeader(403)
					return
				}
				handler = func(ctx context.Context, id, command string) (string, bool) {
					select {
					case verseUploads <- struct{}{}:
						defer func() { <-verseUploads }()
					default:
						return "Media busy. Please try again shortly.", true
					}
					var text string
					var ok bool
					text, attachment, ok = b.VersePreview(ctx, id, command)
					return text, ok
				}
			}
			if r.URL.Path == "/verse-media" {
				if b.VerseMedia == nil {
					w.WriteHeader(403)
					return
				}
				handler = func(ctx context.Context, id, command string) (string, bool) {
					select {
					case verseUploads <- struct{}{}:
						defer func() { <-verseUploads }()
					default:
						return "Media busy. Please try again shortly.", true
					}
					raw := make([]byte, r.ContentLength)
					if _, err := io.ReadFull(r.Body, raw); err != nil {
						return "", false
					}
					return runVerse(ctx, id, command, raw)
				}
			}
			if handler == nil || q.Peer != "" || len(q.Action) > 1800 || q.Action == "" {
				w.WriteHeader(403)
				return
			}
		} else if r.URL.Path == "/game-report" || r.URL.Path == "/lobby" || r.URL.Path == "/visibility" || r.URL.Path == "/account" {
			handler = b.GameReport
			if r.URL.Path == "/account" {
				handler = b.Account
			}
			if r.URL.Path == "/visibility" {
				handler = b.Visibility
			}
			if r.URL.Path == "/lobby" {
				handler = b.Lobby
			}
			if handler == nil || q.Peer != "" || q.Action == "" || len(q.Action) > 240 {
				w.WriteHeader(403)
				return
			}
		} else if b.Activity == nil || q.Peer != "" || (q.Action != "logs" && q.Action != "moderation" && q.Action != "admin-log") {
			w.WriteHeader(403)
			return
		}
		b.mu.RLock()
		account, fresh := b.index[q.Actor], time.Now().Before(b.until)
		b.mu.RUnlock()
		if !fresh || account == "" {
			w.WriteHeader(403)
			return
		}
		if handle, err := b.Eligible(ctx, account); err != nil || handle == "" {
			w.WriteHeader(403)
			return
		}
		if r.URL.Path == "/account" && q.Action == "menu !account avatar" {
			if !b.AvatarRefresh || b.Provider.AvatarPNG == nil {
				w.WriteHeader(403)
				return
			}
			req, cancel := context.WithTimeout(ctx, 2*time.Second)
			data, err := b.Provider.AvatarPNG(req, account)
			cancel()
			if err != nil || len(data) == 0 || len(data) > 300*1024 || http.DetectContentType(data) != "image/png" {
				w.WriteHeader(404)
				return
			}
			if handle, err := b.Eligible(ctx, account); err != nil || handle == "" {
				w.WriteHeader(403)
				return
			}
			b.mu.RLock()
			valid := b.index[q.Actor] == account && time.Now().Before(b.until)
			b.mu.RUnlock()
			if !valid {
				w.WriteHeader(403)
				return
			}
			digest := sha256.Sum256(data)
			json.NewEncoder(w).Encode(map[string]any{"png": data, "digest": hex.EncodeToString(digest[:])})
			return
		}
		if r.URL.Path == "/account" && b.AccountMenu != nil && strings.HasPrefix(q.Action, "menu !account ") {
			result, ok := b.AccountMenu(ctx, account, strings.TrimPrefix(q.Action, "menu "))
			if !ok {
				w.WriteHeader(403)
				return
			}
			json.NewEncoder(w).Encode(result)
			return
		}
		if r.URL.Path == "/visibility" && b.VisibilityMenu != nil {
			result, ok := b.VisibilityMenu(ctx, account, q.Action)
			if !ok {
				w.WriteHeader(403)
				return
			}
			json.NewEncoder(w).Encode(result)
			return
		}
		if r.URL.Path == "/lobby" && b.LobbyMenu != nil {
			result, ok := b.LobbyMenu(ctx, account, q.Action)
			if !ok {
				w.WriteHeader(403)
				return
			}
			json.NewEncoder(w).Encode(result)
			return
		}
		if r.URL.Path == "/game-report" && b.ReportMenu != nil {
			result, ok := b.ReportMenu(ctx, account, q.Action)
			if !ok {
				w.WriteHeader(403)
				return
			}
			json.NewEncoder(w).Encode(result)
			return
		}
		if r.URL.Path == "/calendar" {
			result, ok := b.Calendar(ctx, account, q.Action)
			if !ok {
				w.WriteHeader(403)
				return
			}
			json.NewEncoder(w).Encode(result)
			return
		}
		value, ok := handler(ctx, account, q.Action)
		if !ok {
			w.WriteHeader(403)
			return
		}
		if verseMenu != nil {
			json.NewEncoder(w).Encode(verseMenu)
			return
		}
		if len(attachment) > 0 {
			w.Header().Set("Content-Type", http.DetectContentType(attachment))
			w.Header().Set("X-OpenPak-Preview", base64.StdEncoding.EncodeToString([]byte(value)))
			w.Write(attachment)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"value": value})
	case "/access":
		if q.Action != "" {
			w.WriteHeader(400)
			return
		}
		value, err := b.access(ctx, q.Actor, q.Peer)
		if err != nil {
			w.WriteHeader(403)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"value": value})
	case "/relationship":
		value, err := b.apply(ctx, q)
		if err != nil {
			w.WriteHeader(403)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"value": value})
	default:
		w.WriteHeader(404)
	}
}
