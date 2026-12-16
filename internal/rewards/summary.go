package rewards

import (
	"context"
	"net/http"
	"regexp"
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
	private := c.companionClient()
	var result Summary
	if err := private.do(ctx, http.MethodGet, "/internal/v1/companion/summary", map[string]string{"X-Summary-Key": c.SummaryKey, "X-OpenPak-Account": id}, nil, &result); err != nil || result.AccountID != id || result.Missions == nil {
		return Summary{}, ErrUnavailable
	}
	return result, nil
}
func (c *Client) companionClient() *Client {
	return &Client{BaseURL: c.BaseURL, HTTP: &http.Client{Transport: c.HTTP.Transport, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

var codePattern = regexp.MustCompile(`^[a-f0-9]{32}$`)

func (c *Client) CanConfirm(code string) bool {
	return c.HasSummary() && len(c.ClaimKey) >= 32 && c.ClaimKey != c.SummaryKey && c.ClaimKey != c.AdminKey && c.ClaimKey != c.InternalKey && codePattern.MatchString(code)
}

type ClaimReceipt struct {
	AccountID   string `json:"account_id"`
	Balance     int64  `json:"balance"`
	Points      int    `json:"points"`
	ItemGranted bool   `json:"item_granted"`
}

func (c *Client) ConfirmMission(ctx context.Context, id, code string) (ClaimReceipt, error) {
	if id == "" || !c.CanConfirm(code) {
		return ClaimReceipt{}, ErrUnavailable
	}
	var result ClaimReceipt
	err := c.companionClient().do(ctx, http.MethodPost, "/internal/v1/companion/claim", map[string]string{"X-Claim-Key": c.ClaimKey, "X-OpenPak-Account": id}, map[string]string{"code": code}, &result)
	if err != nil || result.AccountID != id {
		return ClaimReceipt{}, ErrUnavailable
	}
	return result, nil
}
