package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"unicode"

	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/lobbies"
	"github.com/openpak/website/internal/pages"
	"github.com/openpak/website/internal/store"
)

// Only expose the fields used on the friend card. Do not copy the account ID,
// avatar URL, presence, session times or raw play history to Fluxer.
func (s *Server) FluxerProfile(ctx context.Context, viewer, peer string) (string, bool) {
	if viewer == "" || peer == "" || viewer == peer || s.Chat == nil || s.Chat.CommunityEligible == nil || s.Social == nil || s.Identity == nil {
		return "", false
	}
	visible := func() bool {
		if !s.Chat.CommunityEligible(ctx, viewer) || !s.Chat.CommunityEligible(ctx, peer) {
			return false
		}
		status, err := s.DB.CommunityStatuses(ctx, []string{peer})
		return err == nil && status[peer].FluxerCard && status[peer].CanShowGame()
	}
	if !visible() {
		return "", false
	}
	req, err := http.NewRequestWithContext(ctx, "GET", "/me/friends/profile", nil)
	if err != nil {
		return "", false
	}
	req.SetPathValue("peer", peer)
	buf := verseBuffer{status: 200, header: make(http.Header)}
	s.handleFriendProfile(&buf, req, store.APIToken{AccountID: viewer})
	var card struct {
		Account string `json:"account_id"`
		Handle  string
		Recent  []struct {
			Game, Network string
			Minutes       int64
		}
	}
	if buf.status != 200 || json.Unmarshal(buf.Bytes(), &card) != nil || card.Account != peer || card.Handle == "" || !visible() {
		return "", false
	}
	var lines []string
	if os.Getenv("FLUXER_LIVE_GAMES") == "1" && s.Invites != nil {
		if presence, err := s.Invites.Presence(ctx, []string{peer}); err == nil {
			if active, ok := presence[peer]; ok && active.TitleID != "" {
				name, _ := pages.FriendGame(ctx, pages.TitleCatalogue(ctx, s.DB), active.Namespace, active.TitleID)
				if title, network := profileGame(name, active.Namespace); title != "" && network != "" {
					label := "Connected"
					if lobbies.Activity(ctx, map[string]core.Presence{peer: active})[peer] == "lobby" {
						label = "In lobby"
					}
					lines = append(lines, label+" · "+title+" · "+network)
				}
			}
		}
	}
	for _, game := range card.Recent {
		title, network := profileGame(game.Game, game.Network)
		if network == "" || title == "" || game.Minutes < 0 {
			continue
		}
		duration := fmt.Sprintf("%d min", game.Minutes)
		if game.Minutes >= 60 {
			duration = fmt.Sprintf("%dh %02dm", game.Minutes/60, game.Minutes%60)
		}
		lines = append(lines, title+" · "+network+" · "+duration)
	}
	if len(lines) == 0 || ctx.Err() != nil || !visible() || s.Social.CanMessage(ctx, viewer, peer) != nil {
		return "", false
	}
	return strings.Join(lines, "\n"), true
}

func profileGame(name, namespace string) (string, string) {
	network := map[string]string{"switch": "Switch", "wiiu": "Wii U", "3ds": "3DS", "wfc": "Wii/DS", "xbox": "Xbox", "x360": "Xbox 360", "np": "PlayStation"}[namespace]
	title := strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune(" -+’'&():,", r) {
			return r
		}
		return ' '
	}, name)), " ")
	if chars := []rune(title); len(chars) > 44 {
		title = string(chars[:43]) + "…"
	}
	return title, network
}
