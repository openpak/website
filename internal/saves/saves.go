// Package saves talks to the saves service's internal API on behalf of a signed-in account.
// The website decides who the account is; the service holds the index and the bytes.
package saves

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type Client struct {
	BaseURL string // e.g. http://openpak-saves:20020
	Key     string
	HTTP    *http.Client
}

// New returns nil when the service is not configured; every method on a nil client answers
// ErrUnavailable so the pages can say so instead of failing.
func New(baseURL, key string) *Client {
	if baseURL == "" {
		return nil
	}
	return &Client{BaseURL: baseURL, Key: key, HTTP: &http.Client{Timeout: 10 * time.Minute}}
}

var ErrUnavailable = fmt.Errorf("saves service not configured")

// Error is a non-2xx answer from the service, with what it said.
type Error struct {
	Status int
	Code   string
	Detail string
	Used   int64
	Limit  int64
}

func (e *Error) Error() string {
	if e.Detail != "" {
		return e.Code + ": " + e.Detail
	}
	return e.Code
}

type Version struct {
	ID        int64      `json:"id"`
	Number    int        `json:"number"`
	Base      *int       `json:"base,omitempty"`
	Conflict  bool       `json:"conflict"`
	Pinned    bool       `json:"pinned"`
	Size      int64      `json:"size"`
	SHA256    string     `json:"sha256,omitempty"`
	Console   string     `json:"console,omitempty"` // "Harbor" or "Switch"; the service never sends a device id
	Backend   string     `json:"backend"`
	Parts     int        `json:"parts"`
	SavedAt   *time.Time `json:"saved_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
}

type Save struct {
	Platform string    `json:"platform"`
	TitleID  string    `json:"title_id"`
	Versions []Version `json:"versions"`
}

type Usage struct {
	AllowanceUsed int64 `json:"allowance_used"`
	Allowance     int64 `json:"allowance"`
	Total         int64 `json:"total"`
}

type Storage struct {
	Connected  bool       `json:"connected"`
	Kind       string     `json:"kind"`
	Endpoint   string     `json:"endpoint"`
	Region     string     `json:"region"`
	Bucket     string     `json:"bucket"`
	Prefix     string     `json:"prefix"`
	AccessKey  string     `json:"access_key"`
	PathStyle  bool       `json:"path_style"`
	Insecure   bool       `json:"insecure"`
	URL           string     `json:"url"`            // webdav / nextcloud
	Username      string     `json:"username"`       // webdav / nextcloud
	Account       string     `json:"account"`        // oauth: the e-mail the provider reported
	SwitchingFrom string     `json:"switching_from"` // previous drive kind still being drained
	LastTestAt    *time.Time `json:"last_test_at"`
	LastTestOK *bool      `json:"last_test_ok"`
	LastError  string     `json:"last_error"`
	MoveState  string     `json:"move_state"`
	Usage      Usage      `json:"usage"`
}

// StorageConfig is what a settings form submits: one kind and its section. Secrets are
// optional on an edit: empty keeps the stored one when the key or username is unchanged.
type StorageConfig struct {
	Kind   string        `json:"kind"`
	S3     *S3Config     `json:"s3,omitempty"`
	WebDAV *WebDAVConfig `json:"webdav,omitempty"`
}

type S3Config struct {
	Endpoint  string `json:"endpoint"`
	Region    string `json:"region"`
	Bucket    string `json:"bucket"`
	Prefix    string `json:"prefix"`
	AccessKey string `json:"access_key"`
	SecretKey string `json:"secret_key"`
	Insecure  bool   `json:"insecure"`
	PathStyle bool   `json:"path_style"`
}

type WebDAVConfig struct {
	URL      string `json:"url"`
	Username string `json:"username"`
	Password string `json:"password"`
}

// Kinds says which storage kinds the service offers; the OAuth ones need registered apps.
func (c *Client) Kinds(ctx context.Context) (map[string]bool, error) {
	var out map[string]bool
	err := c.doJSON(ctx, http.MethodGet, "/internal/storage/kinds", nil, &out)
	return out, err
}

// OAuthURL is the provider's consent page for a player; redirectURI is the website's callback
// and state is what the callback checks.
func (c *Client) OAuthURL(ctx context.Context, provider, redirectURI, state string) (string, error) {
	var out struct {
		URL string `json:"url"`
	}
	err := c.doJSON(ctx, http.MethodGet, "/internal/storage/oauth/"+url.PathEscape(provider)+"/url?redirect_uri="+url.QueryEscape(redirectURI)+"&state="+url.QueryEscape(state), nil, &out)
	return out.URL, err
}

// OAuthConnect finishes a consent for the account: the service exchanges the code, tests the
// drive, stores the refresh token, and immediately starts moving any hosted saves onto it.
// location is an optional provider region hint (pCloud's locationid/hostname callback parameter).
func (c *Client) OAuthConnect(ctx context.Context, account, provider, code, redirectURI, location string) (warning string, moving bool, err error) {
	var out struct {
		Storage Storage `json:"storage"`
		Warning string  `json:"warning"`
	}
	payload := map[string]string{"provider": provider, "code": code, "redirect_uri": redirectURI}
	if location != "" {
		payload["location"] = location
	}
	err = c.doJSON(ctx, http.MethodPost, acct(account)+"/storage/oauth", payload, &out)
	return out.Warning, strings.HasPrefix(out.Storage.MoveState, "moving"), err
}

// NextcloudStart initiates Nextcloud Login Flow v2 for account and returns the browser approval
// URL and an opaque flow token to poll until the player clicks Grant access.
func (c *Client) NextcloudStart(ctx context.Context, account, server string) (loginURL, flowToken string, err error) {
	var out struct {
		LoginURL  string `json:"login_url"`
		FlowToken string `json:"flow_token"`
	}
	err = c.doJSON(ctx, http.MethodPost, acct(account)+"/storage/nextcloud/start", map[string]string{"server": server}, &out)
	return out.LoginURL, out.FlowToken, err
}

// NextcloudPoll checks whether the Nextcloud Login Flow v2 approval completed.
// When ready is false and err is nil, the player has not finished approving in Nextcloud yet.
func (c *Client) NextcloudPoll(ctx context.Context, account, flowToken string) (ready bool, warning string, moving bool, err error) {
	b, _ := json.Marshal(map[string]string{"flow_token": flowToken})
	resp, err := c.do(ctx, http.MethodPost, acct(account)+"/storage/nextcloud/poll", bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return false, "", false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusAccepted {
		return false, "", false, nil
	}
	var out struct {
		Storage Storage `json:"storage"`
		Warning string  `json:"warning"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return false, "", false, err
	}
	return true, out.Warning, strings.HasPrefix(out.Storage.MoveState, "moving"), nil
}

func (c *Client) do(ctx context.Context, method, path string, body io.Reader, size int64) (*http.Response, error) {
	if c == nil {
		return nil, ErrUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, body)
	if err != nil {
		return nil, err
	}
	if size >= 0 {
		req.ContentLength = size
	}
	req.Header.Set("X-Internal-Key", c.Key)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		defer resp.Body.Close()
		e := &Error{Status: resp.StatusCode}
		var body struct {
			Error  string `json:"error"`
			Detail string `json:"detail"`
			Used   int64  `json:"used"`
			Limit  int64  `json:"limit"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&body)
		e.Code, e.Detail, e.Used, e.Limit = body.Error, body.Detail, body.Used, body.Limit
		if e.Code == "" {
			e.Code = resp.Status
		}
		return nil, e
	}
	return resp, nil
}

func (c *Client) doJSON(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	size := int64(0)
	if in != nil {
		b, _ := json.Marshal(in)
		body, size = bytes.NewReader(b), int64(len(b))
	}
	resp, err := c.do(ctx, method, path, body, size)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if out != nil && resp.StatusCode != http.StatusNoContent {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}

func acct(account string) string { return "/internal/accounts/" + url.PathEscape(account) }

func (c *Client) List(ctx context.Context, account string) ([]Save, Usage, error) {
	var out struct {
		Saves []Save `json:"saves"`
		Usage Usage  `json:"usage"`
	}
	err := c.doJSON(ctx, http.MethodGet, acct(account)+"/saves", nil, &out)
	return out.Saves, out.Usage, err
}

func (c *Client) Storage(ctx context.Context, account string) (Storage, error) {
	var out Storage
	err := c.doJSON(ctx, http.MethodGet, acct(account)+"/storage", nil, &out)
	return out, err
}

// Connect tests then stores the storage config. The returned warning is advisory (a public bucket),
// and moving reports whether hosted saves immediately started moving to the new storage.
func (c *Client) Connect(ctx context.Context, account string, cfg StorageConfig) (warning string, moving bool, err error) {
	var out struct {
		Storage Storage `json:"storage"`
		Warning string  `json:"warning"`
	}
	err = c.doJSON(ctx, http.MethodPut, acct(account)+"/storage", cfg, &out)
	return out.Warning, strings.HasPrefix(out.Storage.MoveState, "moving"), err
}

func (c *Client) Disconnect(ctx context.Context, account string) error {
	return c.doJSON(ctx, http.MethodDelete, acct(account)+"/storage", nil, nil)
}

func (c *Client) Move(ctx context.Context, account string) error {
	return c.doJSON(ctx, http.MethodPost, acct(account)+"/storage/move", nil, nil)
}

func (c *Client) Restore(ctx context.Context, account string, id int64) error {
	return c.doJSON(ctx, http.MethodPost, acct(account)+"/versions/"+strconv.FormatInt(id, 10)+"/restore", nil, nil)
}

func (c *Client) Delete(ctx context.Context, account string, id int64) error {
	return c.doJSON(ctx, http.MethodDelete, acct(account)+"/versions/"+strconv.FormatInt(id, 10), nil, nil)
}

// Download streams one version's bytes; the caller closes the body.
func (c *Client) Download(ctx context.Context, account string, id int64) (*http.Response, error) {
	return c.do(ctx, http.MethodGet, acct(account)+"/versions/"+strconv.FormatInt(id, 10), nil, -1)
}

// DeleteTitle deletes every backup of one title; the number deleted comes back.
func (c *Client) DeleteTitle(ctx context.Context, account, platform, title string) (int, error) {
	var out struct {
		Deleted int `json:"deleted"`
	}
	err := c.doJSON(ctx, http.MethodDelete, acct(account)+"/saves/"+url.PathEscape(platform)+"/"+url.PathEscape(title), nil, &out)
	return out.Deleted, err
}

// WipeAccount erases every backup, the storage credential and every row of an
// account (account erasure, after the grace period). Idempotent; a 503 means
// bytes on OpenPak storage survived and the call must be retried.
func (c *Client) WipeAccount(ctx context.Context, account string) error {
	return c.doJSON(ctx, http.MethodDelete, acct(account)+"/saves", nil, nil)
}

// Healthy asks the service's /healthz, for the admin monitor. A short deadline of its own:
// the client's timeout is sized for uploads, and a health check that waits that long is
// not answering the question.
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
