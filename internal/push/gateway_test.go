package push

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestGatewayBoundaries(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]*ecdsa.PublicKey{"local": &key.PublicKey}
	for _, tc := range []struct {
		aud, k string
		ttl    time.Duration
		ok     bool
	}{
		{"https://push.openpak.org", "local", time.Hour, true},
		{"https://other.invalid", "local", time.Hour, false},
		{"https://push.openpak.org", "external", time.Hour, false},
		{"https://push.openpak.org", "local", -time.Hour, false},
		{"https://push.openpak.org", "local", 25 * time.Hour, false},
	} {
		token, err := jwt.NewWithClaims(jwt.SigningMethodES256, jwt.MapClaims{"aud": tc.aud, "exp": time.Now().Add(tc.ttl).Unix()}).SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		if trustedSender("vapid t="+token+", k="+tc.k, keys) != tc.ok {
			t.Fatal("unexpected sender validation")
		}
	}
	d, err := NewDelivery(nil, "")
	if err != nil {
		t.Fatal(err)
	}
	other := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })
	gw := WithGateway(other, "", d.PublicKey())
	req := func(method, url string) int {
		rec := httptest.NewRecorder()
		gw.ServeHTTP(rec, httptest.NewRequest(method, url, nil))
		return rec.Code
	}
	if req("GET", "https://community.openpak.org/") != 204 || req("GET", "https://push.openpak.org/") != 503 {
		t.Fatal("bad disabled routing")
	}
	raw, err := key.PublicKey.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	gw = WithGateway(other, "/unavailable.sock", base64.RawURLEncoding.EncodeToString(raw))
	const origin = "https://push.openpak.org"
	for _, path := range []string{"/", "/v1/account", "/up123456789012/json?email=x", "/up123456789012,other/json", "/up123456789012%2fjson", "/short/json", "/up123456789012/ws"} {
		if req("GET", origin+path) != 404 {
			t.Errorf("allowed %s", path)
		}
	}
	if req("POST", origin+"/up123456789012?up=1") != 403 || req("POST", origin+"/up123456789012?up=1&email=1") != 404 || req("GET", origin+"/v1/health") != 503 {
		t.Fatal("gateway did not fail closed")
	}
}
