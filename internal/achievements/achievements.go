// Package achievements is the website's small client of the achievements service's internal API:
// personal game progress, health and account erasure. PS3 trophy cards remain separate.
package achievements

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

type Client struct {
	BaseURL string // e.g. http://openpak-achievements:20220
	Key     string
	HTTP    *http.Client
}

// New returns nil when the service is not configured.
func New(baseURL, key string) *Client {
	if baseURL == "" {
		return nil
	}
	return &Client{BaseURL: baseURL, Key: key, HTTP: &http.Client{Timeout: 30 * time.Second}}
}

var ErrUnavailable = fmt.Errorf("achievements service not configured")

// EraseAccount deletes every unlock and title-history row the account holds (account erasure, after the
// grace period). Idempotent.
func (c *Client) EraseAccount(ctx context.Context, account string) error {
	if c == nil {
		return ErrUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, c.BaseURL+"/internal/accounts/"+url.PathEscape(account)+"/achievements", nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-Internal-Key", c.Key)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("achievements service: %s: %s", resp.Status, string(detail))
	}
	return nil
}

// Healthy asks the service's /healthz with a short deadline of its own.
func (c *Client) Healthy(ctx context.Context) error {
	if c == nil {
		return ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/healthz", nil)
	if err != nil {
		return err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthz: %s", resp.Status)
	}
	return nil
}

// Collection contains only the signed-in player's recorded unlocks and progress.
type Collection struct {
	Games []Game `json:"games"`
}
type Game struct {
	Name     string   `json:"name"`
	Network  string   `json:"network"`
	TitleIDs []string `json:"title_ids"`
	Items    []Item   `json:"items"`
}
type Item struct {
	Name        string     `json:"name,omitempty"`
	Description string     `json:"description,omitempty"`
	Grade       string     `json:"grade,omitempty"`
	Progress    int        `json:"progress"`
	Unlocked    *time.Time `json:"unlocked_at,omitempty"`
}

func (c *Client) Collection(ctx context.Context, account string) (Collection, error) {
	var result Collection
	if c == nil || c.Key == "" || account == "" {
		return result, ErrUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/internal/accounts/"+url.PathEscape(account)+"/achievement-collection", nil)
	if err != nil {
		return result, err
	}
	req.Header.Set("X-Internal-Key", c.Key)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return result, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return result, ErrUnavailable
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&result)
	if err != nil || result.Games == nil {
		return Collection{}, ErrUnavailable
	}
	return result, nil
}
