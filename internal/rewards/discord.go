package rewards

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/url"
)

func (c *Client) DiscordLink(ctx context.Context, accountID, discordID string) error {
	if c == nil || c.InternalKey == "" || accountID == "" || discordID == "" {
		return ErrUnavailable
	}
	subject := fmt.Sprintf("%x", sha256.Sum256([]byte("openpak:discord-link:v1:"+discordID)))
	return c.do(ctx, http.MethodPost, "/internal/v1/accounts/"+url.PathEscape(accountID)+"/discord-link", map[string]string{"X-Internal-Key": c.InternalKey}, map[string]string{"subject_hash": subject}, nil)
}
