package rewards

import (
	"context"
	"net/http"
	"time"
)

// Summary is deliberately independent of core sessions and admin access.
type Summary struct {
	AccountID  string    `json:"account_id"`
	Balance    int64     `json:"balance"`
	Lifetime   int64     `json:"lifetime_earned"`
	PlayPoints int       `json:"play_points"`
	PlayCap    int       `json:"play_cap"`
	Missions   []Mission `json:"missions"`
}

func (c *Client) HasSummary() bool {
	return c != nil && c.HTTP != nil && len(c.SummaryKey) >= 32 && c.SummaryKey != c.AdminKey && c.SummaryKey != c.InternalKey
}
func (c *Client) ReadSummary(ctx context.Context, id string) (Summary, error) {
	if !c.HasSummary() || id == "" {
		return Summary{}, ErrUnavailable
	}
	// Never send the account or service credential to a redirect target.
	private := &Client{BaseURL: c.BaseURL, HTTP: &http.Client{Transport: c.HTTP.Transport, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	var result Summary
	if err := private.do(ctx, http.MethodGet, "/internal/v1/companion/summary", map[string]string{"X-Summary-Key": c.SummaryKey, "X-OpenPak-Account": id}, nil, &result); err != nil || result.AccountID != id || result.Missions == nil {
		return Summary{}, ErrUnavailable
	}
	return result, nil
}
