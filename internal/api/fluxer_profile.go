package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"unicode"

	"github.com/openpak/website/internal/store"
)

// Only expose the fields used on the friend card. Do not copy the account ID,
// avatar URL, presence, session times or raw play history to Fluxer.
func (s *Server) FluxerProfile(ctx context.Context, viewer, peer string) (string, bool) {
	if viewer == "" || peer == "" || viewer == peer || s.Chat == nil || s.Chat.CommunityEligible == nil || s.Social == nil || s.Identity == nil || s.Companion == nil {
		return "", false
	}
	visible := func() bool {
		if !s.Chat.CommunityEligible(ctx, viewer) || !s.Chat.CommunityEligible(ctx, peer) {
			return false
		}
		status, err := s.DB.CommunityStatuses(ctx, []string{peer})
		return err == nil && status[peer].CanShowGame()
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
	if buf.status != 200 || json.Unmarshal(buf.Bytes(), &card) != nil || card.Account != peer || card.Handle == "" || len(card.Recent) == 0 || !visible() {
		return "", false
	}
	var lines []string
	for _, game := range card.Recent {
		network := map[string]string{"switch": "Switch", "wiiu": "Wii U", "3ds": "3DS", "wfc": "Wii/DS", "xbox": "Xbox", "x360": "Xbox 360", "np": "PlayStation"}[game.Network]
		title := strings.Join(strings.Fields(strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune(" -+’'&():,", r) {
				return r
			}
			return ' '
		}, game.Game)), " ")
		if network == "" || title == "" || game.Minutes < 0 {
			continue
		}
		if chars := []rune(title); len(chars) > 44 {
			title = string(chars[:43]) + "…"
		}
		duration := fmt.Sprintf("%d min", game.Minutes)
		if game.Minutes >= 60 {
			duration = fmt.Sprintf("%dh %02dm", game.Minutes/60, game.Minutes%60)
		}
		lines = append(lines, title+" · "+network+" · "+duration)
	}
	if len(lines) == 0 || ctx.Err() != nil {
		return "", false
	}
	return strings.Join(lines, "\n"), true
}
