package pages

import (
	"context"
	"log"
	"time"
)

// Linking remains available during a Rewards outage. Saving choices retries the claim.
func (s *Server) rewardDiscordLink(ctx context.Context, accountID, discordID string) {
	if s.Rewards == nil || s.Rewards.InternalKey == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := s.Rewards.DiscordLink(ctx, accountID, discordID); err != nil {
		log.Print("Discord link bonus unavailable")
	}
}
