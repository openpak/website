// Package friendmiilink implements OpenPak's side of the bidirectional
// OpenPak <-> FriendMii account integration (PRD prds/friendmii-integration-prd.md):
//   - OpenPak OAuth 2.0 / OIDC authorization server (PKCE S256, RS256 ID tokens, pairwise sub)
//   - Signed S2S HMAC-SHA256 request verification and webhook delivery
//   - Durable link.revoked webhook outbox with exponential backoff
package friendmiilink

import (
	"crypto/hmac"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	PartnerName      = "friendmii"
	DefaultClientID  = "friendmii"
	DefaultIssuer    = "https://openpak.org"
	DefaultStartURL  = "https://friendmii.cc/auth/openpak/start"
	DefaultKeyID     = "k1"
	Scope            = "openid profile friend_codes"
	CodeTTL          = 60 * time.Second
	AccessTokenTTL   = 60 * time.Second
	IDTokenTTL       = 2 * time.Minute
	MaxClockSkew     = 300 * time.Second
	WebhookTimeout   = 5 * time.Second
	WebhookMaxAge    = 24 * time.Hour
	WebhookBatchSize = 20
)

var (
	partnerSubPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{16,128}$`)
	pkceVerifierRe    = regexp.MustCompile(`^[a-zA-Z0-9._~-]{43,128}$`)
	stateRe           = regexp.MustCompile(`^[\x21-\x7e]{16,128}$`)
	nonceRe           = regexp.MustCompile(`^[\x21-\x7e]{1,128}$`)
)

// Config configures the FriendMii OAuth 2.0 provider, S2S HMAC verification, and webhook sender.
type Config struct {
	Issuer        string
	ClientID      string
	ClientSecret  string
	CallbackURL   string
	StartURL      string
	SubjectKey    string
	S2SKeyID      string
	S2SSecret     string
	S2SPrevKeyID  string
	S2SPrevSecret string
	WebhookURL    string
	WebhookKeyID  string
	WebhookSecret string
	SigningKey    *rsa.PrivateKey
	// AllowHTTP is for unit tests against httptest.Server only.
	AllowHTTP bool
	HTTP      *http.Client
	Now       func() time.Time
}

// Service holds the configured FriendMii partner integration state.
// A nil *Service means the integration is not configured and all routes stay disabled.
type Service struct {
	issuer        string
	clientID      string
	clientSecret  string
	callbackURL   string
	startURL      string
	subjectKey    []byte
	s2sSecrets    map[string]string
	webhookURL    string
	webhookKeyID  string
	webhookSecret string
	key           *rsa.PrivateKey
	kid           string
	httpClient    *http.Client
	now           func() time.Time

	mu     sync.Mutex
	codes  map[string]authCodeGrant
	tokens map[string]AccessGrant
}

// FromEnv builds the FriendMii Service from environment variables.
// When FRIENDMII_OAUTH_CALLBACK is unset, it returns (nil, nil) so the feature stays disabled.
func FromEnv() (*Service, error) {
	callback := strings.TrimSpace(os.Getenv("FRIENDMII_OAUTH_CALLBACK"))
	if callback == "" {
		return nil, nil
	}
	keyFile := strings.TrimSpace(os.Getenv("FRIENDMII_OIDC_KEY_FILE"))
	if keyFile == "" {
		keyFile = strings.TrimSpace(os.Getenv("PARTNER_OIDC_KEY_FILE"))
	}
	if keyFile == "" {
		return nil, errors.New("friendmii: FRIENDMII_OIDC_KEY_FILE (or PARTNER_OIDC_KEY_FILE) is required")
	}
	key, err := loadRSAPrivateKey(keyFile)
	if err != nil {
		return nil, err
	}
	cfg := Config{
		Issuer:        envOr("FRIENDMII_ISSUER", DefaultIssuer),
		ClientID:      envOr("FRIENDMII_OAUTH_CLIENT_ID", DefaultClientID),
		ClientSecret:  strings.TrimSpace(os.Getenv("FRIENDMII_OAUTH_CLIENT_SECRET")),
		CallbackURL:   callback,
		StartURL:      envOr("FRIENDMII_START_URL", DefaultStartURL),
		SubjectKey:    strings.TrimSpace(os.Getenv("FRIENDMII_SUBJECT_KEY")),
		S2SKeyID:      envOr("FRIENDMII_S2S_KEY_ID", DefaultKeyID),
		S2SSecret:     strings.TrimSpace(os.Getenv("FRIENDMII_S2S_SECRET")),
		S2SPrevKeyID:  strings.TrimSpace(os.Getenv("FRIENDMII_S2S_PREV_KEY_ID")),
		S2SPrevSecret: strings.TrimSpace(os.Getenv("FRIENDMII_S2S_PREV_SECRET")),
		WebhookURL:    strings.TrimSpace(os.Getenv("FRIENDMII_WEBHOOK_URL")),
		WebhookKeyID:  envOr("FRIENDMII_WEBHOOK_KEY_ID", DefaultKeyID),
		WebhookSecret: strings.TrimSpace(os.Getenv("FRIENDMII_WEBHOOK_SECRET")),
		SigningKey:    key,
	}
	return New(cfg)
}

// New validates cfg and returns a ready Service.
func New(cfg Config) (*Service, error) {
	if cfg.Issuer == "" {
		cfg.Issuer = DefaultIssuer
	}
	if cfg.ClientID == "" {
		cfg.ClientID = DefaultClientID
	}
	if cfg.StartURL == "" {
		cfg.StartURL = DefaultStartURL
	}
	if cfg.S2SKeyID == "" {
		cfg.S2SKeyID = DefaultKeyID
	}
	if cfg.WebhookKeyID == "" {
		cfg.WebhookKeyID = DefaultKeyID
	}
	if !validEndpointURL(cfg.Issuer, cfg.AllowHTTP) {
		return nil, errors.New("friendmii: invalid issuer URL")
	}
	if !validEndpointURL(cfg.CallbackURL, cfg.AllowHTTP) {
		return nil, errors.New("friendmii: invalid OAuth callback URL")
	}
	if !validEndpointURL(cfg.StartURL, cfg.AllowHTTP) {
		return nil, errors.New("friendmii: invalid FriendMii start URL")
	}
	if cfg.WebhookURL != "" && !validEndpointURL(cfg.WebhookURL, cfg.AllowHTTP) {
		return nil, errors.New("friendmii: invalid webhook URL")
	}
	if len(cfg.ClientSecret) < 32 {
		return nil, errors.New("friendmii: OAuth client secret must be at least 32 characters")
	}
	if len(cfg.SubjectKey) < 32 {
		return nil, errors.New("friendmii: subject key must be at least 32 characters")
	}
	if len(cfg.S2SSecret) < 32 {
		return nil, errors.New("friendmii: S2S secret must be at least 32 characters")
	}
	if cfg.WebhookURL != "" && len(cfg.WebhookSecret) < 32 {
		return nil, errors.New("friendmii: webhook secret must be at least 32 characters")
	}
	if cfg.SubjectKey == cfg.ClientSecret || cfg.SubjectKey == cfg.S2SSecret || (cfg.WebhookSecret != "" && cfg.SubjectKey == cfg.WebhookSecret) {
		return nil, errors.New("friendmii: subject key must be distinct from transport secrets")
	}
	if cfg.SigningKey == nil || cfg.SigningKey.N.BitLen() < 2048 || cfg.SigningKey.Validate() != nil {
		return nil, errors.New("friendmii: RSA signing key of at least 2048 bits is required")
	}
	s2s := map[string]string{cfg.S2SKeyID: cfg.S2SSecret}
	if cfg.S2SPrevKeyID != "" && cfg.S2SPrevSecret != "" {
		if len(cfg.S2SPrevSecret) < 32 {
			return nil, errors.New("friendmii: previous S2S secret must be at least 32 characters")
		}
		s2s[cfg.S2SPrevKeyID] = cfg.S2SPrevSecret
	}
	digest := sha256.Sum256(x509.MarshalPKCS1PublicKey(&cfg.SigningKey.PublicKey))
	httpCli := cfg.HTTP
	if httpCli == nil {
		httpCli = &http.Client{Timeout: WebhookTimeout}
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	return &Service{
		issuer:        strings.TrimRight(cfg.Issuer, "/"),
		clientID:      cfg.ClientID,
		clientSecret:  cfg.ClientSecret,
		callbackURL:   cfg.CallbackURL,
		startURL:      cfg.StartURL,
		subjectKey:    []byte(cfg.SubjectKey),
		s2sSecrets:    s2s,
		webhookURL:    cfg.WebhookURL,
		webhookKeyID:  cfg.WebhookKeyID,
		webhookSecret: cfg.WebhookSecret,
		key:           cfg.SigningKey,
		kid:           b64(digest[:]),
		httpClient:    httpCli,
		now:           nowFn,
		codes:         map[string]authCodeGrant{},
		tokens:        map[string]AccessGrant{},
	}, nil
}

// StartLinkURL returns FriendMii's link-start handoff URL when initiated from OpenPak.
func (s *Service) StartLinkURL() string {
	u, err := url.Parse(s.startURL)
	if err != nil {
		return s.startURL
	}
	q := u.Query()
	q.Set("from", "openpak")
	u.RawQuery = q.Encode()
	return u.String()
}

// Issuer returns the configured canonical OpenPak issuer URL (no trailing slash).
func (s *Service) Issuer() string { return s.issuer }

// ClientID returns the registered OAuth2 client_id.
func (s *Service) ClientID() string { return s.clientID }

// PairwiseSub computes the stable, partner-specific subject identifier for accountID.
func (s *Service) PairwiseSub(accountID string) string {
	mac := hmac.New(sha256.New, s.subjectKey)
	mac.Write([]byte(s.clientID + "\x00" + accountID))
	return b64(mac.Sum(nil))
}

// ValidPartnerSub reports whether s matches FriendMii's opaque partner_sub format.
func ValidPartnerSub(s string) bool {
	return partnerSubPattern.MatchString(s)
}

// SanitizeUsername trims and validates a FriendMii display username (1..64 runes, no control chars).
func SanitizeUsername(raw string) (string, bool) {
	u := strings.TrimSpace(raw)
	if u == "" {
		return "", false
	}
	n := 0
	for _, r := range u {
		if r < 0x20 || r == 0x7f {
			return "", false
		}
		n++
	}
	if n > 64 {
		return "", false
	}
	return u, true
}

func loadRSAPrivateKey(path string) (*rsa.PrivateKey, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(raw)
	if block == nil {
		return nil, errors.New("friendmii: missing PEM block in signing key")
	}
	priv, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	key, ok := priv.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("friendmii: signing key is not an RSA private key")
	}
	return key, nil
}

func validEndpointURL(raw string, allowHTTP bool) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.Fragment != "" || u.Opaque != "" {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	return allowHTTP && u.Scheme == "http"
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }
