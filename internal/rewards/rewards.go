// Package rewards is the website's client for the rewards service (platforms/core/infra/rewards):
// points, missions, the shop and the inventory for a signed-in account, and the admin flags queue.
// User calls carry the account-core session id as the bearer, so the service itself decides who is
// asking; admin calls carry the admin key and the acting admin's account id.
package rewards

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Client talks to the rewards service on the private network.
type Client struct {
	gameMu      sync.Mutex
	games       map[string]bool
	nextGames   time.Time
	BaseURL     string // http://openpak-rewards:20180
	InternalKey string
	AdminKey    string
	HTTP        *http.Client
}

// New returns nil when REWARDS_URL is not set; every page then says rewards are not available.
func New(baseURL, internalKey, adminKey string) *Client {
	if baseURL == "" {
		return nil
	}
	return &Client{BaseURL: strings.TrimRight(baseURL, "/"), InternalKey: internalKey, AdminKey: adminKey,
		HTTP: &http.Client{Timeout: 8 * time.Second}}
}

// ErrUnavailable is a rewards service this deployment does not have.
var ErrUnavailable = errors.New("rewards: not configured")

// Error is a non-2xx answer from the service, with its message.
type Error struct {
	Status     int
	Message    string
	RetryAfter string
}

func (e *Error) Error() string { return fmt.Sprintf("rewards: %d %s", e.Status, e.Message) }

// Account is the points header.
type Account struct {
	AccountID           string `json:"account_id"`
	Balance             int    `json:"balance"`
	LifetimeEarned      int    `json:"lifetime_earned"`
	LifetimePlaySeconds int64  `json:"lifetime_play_seconds"`
	Frozen              bool   `json:"frozen"`
	Paused              bool   `json:"paused"`
	ShowcasePublic      bool   `json:"showcase_public"`
}

// Today is the day's earning caps.
type Today struct {
	Day         string `json:"day"`
	PlayPoints  int    `json:"play_points"`
	PlayCap     int    `json:"play_cap"`
	PlaySeconds int64  `json:"play_seconds"`
	CheckinDone bool   `json:"checkin_done"`
	NewTitles   int    `json:"new_titles"`
	NewTitleCap int    `json:"new_titles_cap"`
}

// Me is GET /v1/me.
type Me struct {
	Account  Account           `json:"account"`
	Today    Today             `json:"today"`
	Equipped map[string]string `json:"equipped"`
}

// LedgerEntry is one line of the points history.
type LedgerEntry struct {
	ID        int64     `json:"id"`
	Delta     int       `json:"delta"`
	Kind      string    `json:"kind"`
	Source    string    `json:"source"`
	Ref       string    `json:"ref"`
	CreatedAt time.Time `json:"created_at"`
}

// Mission is a mission with the caller's progress.
type Mission struct {
	ID           string `json:"id"`
	Title        string `json:"title"`
	Description  string `json:"description"`
	Kind         string `json:"kind"`
	Metric       string `json:"metric"`
	Target       int64  `json:"target"`
	RewardPoints int    `json:"reward_points"`
	RewardItem   string `json:"reward_item"`
	Period       string `json:"period"`
	Progress     int64  `json:"progress"`
	Completed    bool   `json:"completed"`
	Claimed      bool   `json:"claimed"`
	Claimable    bool   `json:"claimable"`
	Locked       bool   `json:"locked"`
}

// Item is a shop or inventory item.
type Item struct {
	ID               string   `json:"id"`
	Kind             string   `json:"kind"`
	Name             string   `json:"name"`
	Description      string   `json:"description"`
	Price            *int     `json:"price"`
	Platforms        []string `json:"platforms"`
	Limited          bool     `json:"limited"`
	HasPreview       bool     `json:"has_preview"`
	Owned            bool     `json:"owned"`
	Affordable       bool     `json:"affordable"`
	Equipped         bool     `json:"equipped"`
	RedemptionSource string   `json:"source"`
	// Game is set for game cosmetics (kind game_cosmetic): which hosted game the item belongs to.
	Game *GameInfo `json:"game,omitempty"`
	// AvailableFrom and AvailableUntil bound the sale; the upcoming list always has the first.
	AvailableFrom  *time.Time `json:"available_from,omitempty"`
	AvailableUntil *time.Time `json:"available_until,omitempty"`
}

// GameInfo is the game side of a game cosmetic.
type GameInfo struct {
	GameID  string `json:"game_id"`
	GameRef string `json:"game_ref"`
	Slot    string `json:"slot"`
	Rarity  string `json:"rarity"`
}

// Flag is one entry of the admin abuse queue.
type Flag struct {
	ID         int64      `json:"id"`
	AccountID  string     `json:"account_id"`
	Reason     string     `json:"reason"`
	Detail     string     `json:"detail"`
	RaisedAt   time.Time  `json:"raised_at"`
	ResolvedBy string     `json:"resolved_by"`
	ResolvedAt *time.Time `json:"resolved_at"`
}

// Stats is the admin overview.
type Stats struct {
	Accounts       int `json:"accounts"`
	PointsIssued   int `json:"points_issued"`
	PointsSpent    int `json:"points_spent"`
	IssuedToday    int `json:"issued_today"`
	OpenFlags      int `json:"open_flags"`
	FrozenAccounts int `json:"frozen_accounts"`
	// Redemptions counts redemptions per item id.
	Redemptions map[string]int64 `json:"redemptions_by_item"`
}

func (c *Client) do(ctx context.Context, method, path string, hdr map[string]string, in, out any) error {
	if c == nil {
		return ErrUnavailable
	}
	var body io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, body)
	if err != nil {
		return err
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &e)
		return &Error{Status: resp.StatusCode, Message: e.Error, RetryAfter: resp.Header.Get("Retry-After")}
	}
	// A successful write without a response object is already complete.
	if out == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<20))
		return nil
	}
	// Both catalogues contain every active item, including game cosmetics.
	// Read one extra byte so overflow cannot masquerade as incomplete JSON.
	limit := int64(4 << 20)
	switch req.URL.Path {
	case "/v1/catalog", "/v1/me/catalog":
		limit = 16 << 20
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return err
	}
	if int64(len(raw)) > limit {
		return fmt.Errorf("rewards response exceeds %d bytes", limit)
	}
	return json.Unmarshal(raw, out)
}

func user(session string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + session}
}

// Me reads the points header for the session's account.
func (c *Client) Me(ctx context.Context, session string) (Me, error) {
	var out Me
	return out, c.do(ctx, http.MethodGet, "/v1/me", user(session), nil, &out)
}

// ConsoleMe reads the points header and equipped slots for an account via the internal console route.
func (c *Client) ConsoleMe(ctx context.Context, accountID string) (Me, error) {
	var out Me
	if c == nil || c.InternalKey == "" || accountID == "" {
		return out, ErrUnavailable
	}
	hdr := map[string]string{
		"X-Internal-Key":    c.InternalKey,
		"X-OpenPak-Account": strings.ToLower(strings.TrimSpace(accountID)),
	}
	return out, c.do(ctx, http.MethodGet, "/internal/v1/console/me", hdr, nil, &out)
}

// Ledger reads the newest points entries.
func (c *Client) Ledger(ctx context.Context, session string, limit int) ([]LedgerEntry, error) {
	var out struct {
		Entries []LedgerEntry `json:"entries"`
	}
	err := c.do(ctx, http.MethodGet, fmt.Sprintf("/v1/me/ledger?limit=%d", limit), user(session), nil, &out)
	return out.Entries, err
}

// Missions lists the live missions with the session's progress.
func (c *Client) Missions(ctx context.Context, session string) ([]Mission, error) {
	var out struct {
		Missions []Mission `json:"missions"`
	}
	err := c.do(ctx, http.MethodGet, "/v1/me/missions", user(session), nil, &out)
	return out.Missions, err
}

// Claim collects a completed mission's reward; period "" is the current one.
func (c *Client) Claim(ctx context.Context, session, id, period string) (points int, err error) {
	var out struct {
		Points int `json:"points"`
	}
	in := map[string]string{}
	if period != "" {
		in["period"] = period
	}
	err = c.do(ctx, http.MethodPost, "/v1/me/missions/"+url.PathEscape(id)+"/claim", user(session), in, &out)
	return out.Points, err
}

// Catalog is the shop with ownership and affordability for the session.
func (c *Client) Catalog(ctx context.Context, session string) ([]Item, error) {
	var out struct {
		Items []Item `json:"items"`
	}
	err := c.do(ctx, http.MethodGet, "/v1/me/catalog", user(session), nil, &out)
	return out.Items, err
}

// Upcoming lists the priced items whose sale starts later, soonest first, without what the session owns. An older
// service ignores the parameter and answers the plain shop, so callers keep only items dated in the future.
func (c *Client) Upcoming(ctx context.Context, session string) ([]Item, error) {
	var out struct {
		Items []Item `json:"items"`
	}
	err := c.do(ctx, http.MethodGet, "/v1/me/catalog?upcoming=1", user(session), nil, &out)
	return out.Items, err
}

// Redeem buys an item; key makes a retry charge once.
func (c *Client) Redeem(ctx context.Context, session, itemID, key string) error {
	h := user(session)
	if key != "" {
		h["Idempotency-Key"] = key
	}
	return c.do(ctx, http.MethodPost, "/v1/me/redeem", h, map[string]string{"item_id": itemID}, nil)
}

// Inventory lists what the session owns.
func (c *Client) Inventory(ctx context.Context, session string) ([]Item, error) {
	var out struct {
		Items []Item `json:"items"`
	}
	err := c.do(ctx, http.MethodGet, "/v1/me/inventory", user(session), nil, &out)
	return out.Items, err
}

// Equip puts an owned item in its slot (the slot is the item's kind); itemID "" clears the slot.
func (c *Client) Equip(ctx context.Context, session, slot, itemID string) error {
	if itemID == "" {
		return c.do(ctx, http.MethodDelete, "/v1/me/equipped/"+url.PathEscape(slot), user(session), nil, nil)
	}
	return c.do(ctx, http.MethodPut, "/v1/me/equipped/"+url.PathEscape(slot), user(session), map[string]string{"item_id": itemID}, nil)
}

// Settings sets the showcase and pause switches.
func (c *Client) Settings(ctx context.Context, session string, showcase, paused bool) error {
	return c.do(ctx, http.MethodPut, "/v1/me/settings", user(session),
		map[string]bool{"showcase_public": showcase, "paused": paused}, nil)
}

// Preview fetches an item's preview image (anonymous).
func (c *Client) Preview(ctx context.Context, id string) (body []byte, contentType string, err error) {
	if c == nil {
		return nil, "", ErrUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/v1/items/"+url.PathEscape(id)+"/preview", nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", &Error{Status: resp.StatusCode}
	}
	body, err = io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return body, resp.Header.Get("Content-Type"), err
}

// PublicCatalog is the shop as an anonymous visitor sees it (active items, no ownership).
func (c *Client) PublicCatalog(ctx context.Context) ([]Item, error) {
	var out struct {
		Items []Item `json:"items"`
	}
	err := c.do(ctx, http.MethodGet, "/v1/catalog", nil, nil, &out)
	return out.Items, err
}

// ItemAsset fetches an item's asset (a theme's JSON) over the internal adapter route; the caller decides
// whether the item may be shown to whoever asked. The body is capped at 64 KiB: a theme is about 2.
func (c *Client) ItemAsset(ctx context.Context, id string) ([]byte, error) {
	return c.itemAsset(ctx, id, "", 64<<10)
}

// ItemAssetPlatform fetches an item's asset over the internal adapter route,
// optionally scoped to platform (for example "app"), capped at 4 MiB.
func (c *Client) ItemAssetPlatform(ctx context.Context, id, platform string) ([]byte, error) {
	return c.itemAsset(ctx, id, platform, 4<<20)
}

func (c *Client) itemAsset(ctx context.Context, id, platform string, limit int64) ([]byte, error) {
	if c == nil {
		return nil, ErrUnavailable
	}
	u := c.BaseURL + "/internal/v1/adapter/items/" + url.PathEscape(id) + "/asset"
	if platform != "" {
		u += "?platform=" + url.QueryEscape(platform)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Internal-Key", c.InternalKey)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &Error{Status: resp.StatusCode}
	}
	return io.ReadAll(io.LimitReader(resp.Body, limit))
}

// AvatarImage returns a profile icon's image bytes, preferring the "app"
// platform asset and falling back to the item's public preview image.
func (c *Client) AvatarImage(ctx context.Context, id string) ([]byte, error) {
	if b, err := c.ItemAssetPlatform(ctx, id, "app"); err == nil && len(b) > 0 {
		return b, nil
	}
	b, _, err := c.Preview(ctx, id)
	if err != nil {
		return nil, err
	}
	return b, nil
}

func (c *Client) admin(actor string) map[string]string {
	return map[string]string{"X-Admin-Key": c.AdminKey, "X-Admin-Actor": actor}
}

// AdminStats is the admin overview.
func (c *Client) AdminStats(ctx context.Context, actor string) (Stats, error) {
	var out Stats
	if c == nil {
		return out, ErrUnavailable
	}
	return out, c.do(ctx, http.MethodGet, "/internal/v1/admin/stats", c.admin(actor), nil, &out)
}

// AdminFlags is the abuse queue: open flags, or every flag with all.
func (c *Client) AdminFlags(ctx context.Context, actor string, all bool) ([]Flag, error) {
	if c == nil {
		return nil, ErrUnavailable
	}
	path := "/internal/v1/admin/flags?limit=100"
	if all {
		path += "&all=1"
	}
	var out struct {
		Flags []Flag `json:"flags"`
	}
	err := c.do(ctx, http.MethodGet, path, c.admin(actor), nil, &out)
	return out.Flags, err
}

// ResolveFlag closes a flag with a note.
func (c *Client) ResolveFlag(ctx context.Context, actor string, id int64, note string) error {
	if c == nil {
		return ErrUnavailable
	}
	return c.do(ctx, http.MethodPost, fmt.Sprintf("/internal/v1/admin/flags/%d/resolve", id), c.admin(actor), map[string]string{"note": note}, nil)
}

type SharedRoomCount struct {
	Game, Title      string
	Recent, Previous int
}

func (c *Client) SharedRooms(ctx context.Context, actor string) ([]SharedRoomCount, error) {
	if c == nil {
		return nil, ErrUnavailable
	}
	var out struct{ Rooms []SharedRoomCount }
	err := c.do(ctx, http.MethodGet, "/internal/v1/admin/shared-rooms", c.admin(actor), nil, &out)
	return out.Rooms, err
}

// SharedSwitchGames returns a read-only set of game keys. Cache failures briefly
// so a rewards outage cannot cause one upstream request per catalogue visitor.
func (c *Client) SharedSwitchGames(ctx context.Context) map[string]bool {
	if c == nil || c.InternalKey == "" {
		return nil
	}
	c.gameMu.Lock()
	defer c.gameMu.Unlock()
	if time.Now().Before(c.nextGames) {
		return c.games
	}
	ctx, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
	defer cancel()
	var out struct{ Games []string }
	if err := c.do(ctx, http.MethodGet, "/internal/v1/compatibility/switch", map[string]string{"X-Internal-Key": c.InternalKey}, nil, &out); err != nil {
		c.nextGames = time.Now().Add(30 * time.Second)
		c.games = nil
		return nil
	}
	games := make(map[string]bool, len(out.Games))
	for _, g := range out.Games {
		games[g] = true
	}
	c.games = games
	c.nextGames = time.Now().Add(5 * time.Minute)
	return games
}

// AdminLedgerEntry is a cross-account points ledger entry returned by GET /internal/v1/admin/ledger.
type AdminLedgerEntry struct {
	ID        int64     `json:"id"`
	AccountID string    `json:"account_id"`
	Delta     int64     `json:"delta"`
	Kind      string    `json:"kind"`
	Source    string    `json:"source"`
	Ref       string    `json:"ref"`
	RefLabel  string    `json:"ref_label,omitempty"`
	Actor     string    `json:"actor,omitempty"`
	Balance   int64     `json:"balance"`
	Frozen    bool      `json:"frozen,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// AdminLedger lists recent points transactions across all accounts (or one account if set).
func (c *Client) AdminLedger(ctx context.Context, actor string, limit int) ([]AdminLedgerEntry, error) {
	if c == nil || c.AdminKey == "" {
		return nil, ErrUnavailable
	}
	if limit < 1 || limit > 500 {
		limit = 100
	}
	var out struct {
		Entries []AdminLedgerEntry `json:"entries"`
	}
	err := c.do(ctx, http.MethodGet, fmt.Sprintf("/internal/v1/admin/ledger?limit=%d", limit), c.admin(actor), nil, &out)
	return out.Entries, err
}

// AdminAccountSummary is the compact rewards summary shown on staff player cards.
type AdminAccountSummary struct {
	Balance          int               `json:"balance"`
	Frozen           bool              `json:"frozen"`
	BadgeCount       int               `json:"badge_count"`
	RedemptionsCount int               `json:"redemptions_count"`
	Equipped         map[string]string `json:"equipped,omitempty"`
}

// AdminAccount fetches a summary of an account's points, badges, and redemptions.
func (c *Client) AdminAccount(ctx context.Context, actor, accountID string) (AdminAccountSummary, error) {
	var out AdminAccountSummary
	if c == nil || c.AdminKey == "" || accountID == "" {
		return out, ErrUnavailable
	}
	var raw struct {
		Account     Account           `json:"account"`
		Equipped    map[string]string `json:"equipped"`
		Redemptions []struct {
			ItemID string `json:"item_id"`
			State  string `json:"state"`
		} `json:"redemptions"`
	}
	if err := c.do(ctx, http.MethodGet, "/internal/v1/admin/accounts/"+url.PathEscape(accountID), c.admin(actor), nil, &raw); err != nil {
		return out, err
	}
	out.Balance = raw.Account.Balance
	out.Frozen = raw.Account.Frozen
	out.Equipped = raw.Equipped
	for _, r := range raw.Redemptions {
		if r.State != "granted" {
			continue
		}
		out.RedemptionsCount++
		if strings.HasPrefix(r.ItemID, "badge-") {
			out.BadgeCount++
		}
	}
	return out, nil
}
