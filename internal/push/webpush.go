package push

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
)

const Prefix = "wp1:"

// Delivery multiplexes the existing phone tokens and encrypted Web Push
// subscriptions. Never forward a subscription to Firebase or log its URL.
type Delivery struct {
	fallback        Sender
	public, private string
	client          webpush.HTTPClient
}

func NewDelivery(fcm *FCM, keyFile string) (*Delivery, error) {
	d := &Delivery{}
	if fcm != nil {
		d.fallback = fcm
	}
	if keyFile == "" {
		return d, nil
	}
	data, err := os.ReadFile(keyFile)
	if err != nil {
		return nil, err
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(string(data)))
	if err != nil {
		return nil, errors.New("invalid Web Push key file")
	}
	key, err := ecdh.P256().NewPrivateKey(raw)
	if err != nil {
		return nil, errors.New("invalid Web Push key")
	}
	d.private = base64.RawURLEncoding.EncodeToString(key.Bytes())
	d.public = base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes())
	d.client = &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return d, nil
}

func (d *Delivery) PublicKey() string {
	if d == nil {
		return ""
	}
	return d.public
}
func (d *Delivery) Enabled() bool { return d.fallback != nil || d.public != "" }

// Only accept a single UnifiedPush topic on the dedicated OpenPak origin.
// Exclude management paths, escaped separators and extra publish options.
var openPakEndpoint = regexp.MustCompile(`^https://push[.]openpak[.]org/up[A-Za-z0-9_-]{12,62}[?]up=1$`)

// An authenticated client still controls the endpoint. Allow only known
// distributor and browser push origins, HTTPS, default port, no redirects.
func subscription(token string) *webpush.Subscription {
	if len(token) > 4096 || !strings.HasPrefix(token, Prefix) {
		return nil
	}
	var s webpush.Subscription
	if json.Unmarshal([]byte(token[len(Prefix):]), &s) != nil {
		return nil
	}
	u, err := url.Parse(s.Endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" || len(u.Path) < 2 {
		return nil
	}
	switch u.Host {
	case "push.openpak.org":
		if !openPakEndpoint.MatchString(s.Endpoint) {
			return nil
		}
	case "ntfy.sh", "push.ntfy.sh", "fcm.googleapis.com", "updates.push.services.mozilla.com", "web.push.apple.com":
	default:
		return nil
	}
	point, e := base64.RawURLEncoding.DecodeString(s.Keys.P256dh)
	if e != nil {
		return nil
	}
	if _, e = ecdh.P256().NewPublicKey(point); e != nil {
		return nil
	}
	auth, e := base64.RawURLEncoding.DecodeString(s.Keys.Auth)
	if e != nil || len(auth) != 16 {
		return nil
	}
	return &s
}
func (d *Delivery) Accepts(token string) bool {
	return !strings.HasPrefix(token, Prefix) || (d.PublicKey() != "" && subscription(token) != nil)
}
func (d *Delivery) Send(ctx context.Context, token, title, body string, data map[string]string) error {
	if !strings.HasPrefix(token, Prefix) {
		if d.fallback == nil {
			return errors.New("FCM unavailable")
		}
		return d.fallback.Send(ctx, token, title, body, data)
	}
	s := subscription(token)
	if s == nil || d.public == "" {
		return errors.New("Web Push unavailable")
	}
	var id [12]byte
	if _, e := rand.Read(id[:]); e != nil {
		return e
	}
	payload, e := json.Marshal(map[string]any{"notification": map[string]any{"title": title, "body": body, "id": hex.EncodeToString(id[:]), "data": data}})
	if e != nil {
		return e
	}
	res, e := webpush.SendNotificationWithContext(ctx, payload, s, &webpush.Options{HTTPClient: d.client, Subscriber: "contact@openpak.org", VAPIDPublicKey: d.public, VAPIDPrivateKey: d.private, TTL: 300})
	if e != nil {
		return errors.New("Web Push send failed")
	}
	defer res.Body.Close()
	if res.StatusCode == 404 || res.StatusCode == 410 {
		return ErrGone
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return errors.New("Web Push rejected")
	}
	return nil
}
