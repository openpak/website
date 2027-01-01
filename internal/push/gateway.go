package push

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const pushHost = "push.openpak.org"

var readTopic = regexp.MustCompile(`^/up[A-Za-z0-9_-]{12,62}/json([?](poll=1(&since=all)?|since=(all|[A-Za-z0-9]{12})))?$`)

// WithGateway keeps the private broker off TCP. Only forward canonical
// subscription requests, never client-supplied headers or routing options.
func WithGateway(other http.Handler, socket string, public ...string) http.Handler {
	keys := map[string]*ecdsa.PublicKey{}
	for _, k := range public {
		raw, err := base64.RawURLEncoding.DecodeString(k)
		if err != nil {
			continue
		}
		if p, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), raw); err == nil {
			keys[k] = p
		}
	}
	dial := net.Dialer{Timeout: 2 * time.Second}
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return dial.DialContext(ctx, "unix", socket) }, ResponseHeaderTimeout: 4 * time.Second, IdleConnTimeout: 30 * time.Second, DisableCompression: true}
	slots := make(chan struct{}, 256)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != pushHost {
			other.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store, no-transform")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if socket == "" || len(keys) == 0 {
			w.WriteHeader(503)
			return
		}
		uri := r.URL.RequestURI()
		var body io.Reader
		switch {
		case r.Method == "POST" && openPakEndpoint.MatchString("https://"+pushHost+uri):
			if !trustedSender(r.Header.Get("Authorization"), keys) {
				w.WriteHeader(403)
				return
			}
			if r.Header.Get("Content-Encoding") != "aes128gcm" {
				w.WriteHeader(415)
				return
			}
			data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
			if err != nil || len(data) < 103 || data[20] != 65 || data[21] != 4 {
				w.WriteHeader(400)
				return
			}
			body = bytes.NewReader(data)
		case r.Method == "GET" && readTopic.MatchString(uri):
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			default:
				w.WriteHeader(429)
				return
			}
		case r.Method == "GET" && uri == "/v1/health":
		default:
			w.WriteHeader(404)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, r.Method, "http://localhost"+uri, body)
		if err != nil {
			w.WriteHeader(400)
			return
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/octet-stream")
		}
		res, err := tr.RoundTrip(req)
		if err != nil {
			w.WriteHeader(503)
			return
		}
		defer res.Body.Close()
		if res.StatusCode == 429 {
			w.WriteHeader(429)
			return
		}
		if res.StatusCode != 200 {
			w.WriteHeader(502)
			return
		}
		if body != nil {
			w.WriteHeader(201)
			return
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		ctrl := http.NewResponseController(w)
		buf := make([]byte, 8192)
		for {
			n, err := res.Body.Read(buf)
			if n > 0 {
				_ = ctrl.SetWriteDeadline(time.Now().Add(10 * time.Second))
				if _, e := w.Write(buf[:n]); e != nil {
					return
				}
				if ctrl.Flush() != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	})
}

func trustedSender(header string, keys map[string]*ecdsa.PublicKey) bool {
	scheme, params, ok := strings.Cut(header, " ")
	if !ok || !strings.EqualFold(scheme, "vapid") || len(header) > 2048 {
		return false
	}
	var token, key string
	for _, p := range strings.Split(params, ",") {
		name, v, _ := strings.Cut(strings.TrimSpace(p), "=")
		switch name {
		case "t":
			token = v
		case "k":
			key = v
		default:
			return false
		}
	}
	pub := keys[key]
	if pub == nil {
		return false
	}
	claims := &jwt.RegisteredClaims{}
	_, err := jwt.ParseWithClaims(token, claims, func(*jwt.Token) (any, error) { return pub, nil },
		jwt.WithValidMethods([]string{"ES256"}), jwt.WithAudience("https://"+pushHost), jwt.WithExpirationRequired())
	return err == nil && claims.ExpiresAt != nil && time.Until(claims.ExpiresAt.Time) <= 24*time.Hour
}
