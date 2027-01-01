package push

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakePushClient func(*http.Request) (*http.Response, error)

func (f fakePushClient) Do(r *http.Request) (*http.Response, error) { return f(r) }

func TestWebPushDelivery(t *testing.T) {
	enc := base64.RawURLEncoding.EncodeToString
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "vapid")
	if err = os.WriteFile(file, []byte(enc(key.Bytes())), 0600); err != nil {
		t.Fatal(err)
	}
	d, err := NewDelivery(nil, file)
	if err != nil {
		t.Fatal(err)
	}
	if d.PublicKey() != enc(key.PublicKey().Bytes()) || !d.Enabled() {
		t.Fatal("missing public key")
	}
	client, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	endpoint := "https://ntfy.sh/upExample"
	token := Prefix + `{"endpoint":"` + endpoint + `","keys":{"auth":"` + enc(make([]byte, 16)) + `","p256dh":"` + enc(client.PublicKey().Bytes()) + `"}}`
	off, _ := NewDelivery(nil, "")
	if off.Accepts(token) || off.Enabled() || !off.Accepts("existing-phone") || !d.Accepts(token) {
		t.Fatal("bad provider routing")
	}
	// Changing distributors must keep the original endpoint intact. Never
	// rewrite browser subscriptions or a player's external distributor.
	for _, host := range []string{"push.openpak.org", "ntfy.sh", "push.ntfy.sh", "web.push.apple.com", "updates.push.services.mozilla.com", "fcm.googleapis.com"} {
		url := "https://" + host + "/up0123456789ab?up=1"
		s := subscription(strings.Replace(token, endpoint, url, 1))
		if s == nil || s.Endpoint != url {
			t.Errorf("provider %s did not round-trip", host)
		}
	}
	for _, path := range []string{"/", "/upshort?up=1", "/up0123456789ab", "/up0123456789ab/json?up=1", "/up0123456789ab?up=1&email=1", "/up0123456789ab?up=1#fragment", "/%75p0123456789ab?up=1", ".example/up0123456789ab?up=1", ":443/up0123456789ab?up=1"} {
		if d.Accepts(strings.Replace(token, endpoint, "https://push.openpak.org"+path, 1)) {
			t.Errorf("accepted unexpected OpenPak push path %s", path)
		}
	}
	for _, bad := range []string{"http://ntfy.sh/path", "https://ntfy.sh.example/path", "https://x@ntfy.sh/path", "https://ntfy.sh:8443/path", "https://127.0.0.1/x", "https://ntfy.sh/x#fragment"} {
		if d.Accepts(strings.Replace(token, endpoint, bad, 1)) {
			t.Errorf("accepted %s", bad)
		}
	}
	if d.Accepts(Prefix+"garbage") || d.Accepts(strings.Replace(token, "auth", "missing", 1)) {
		t.Fatal("accepted malformed subscription")
	}
	for _, status := range []int{201, 302, 404, 410, 500} {
		d.client = fakePushClient(func(r *http.Request) (*http.Response, error) {
			b, e := io.ReadAll(r.Body)
			if e != nil || len(b) == 0 || bytes.Contains(b, []byte("private body")) || r.Method != "POST" || r.URL.String() != endpoint || r.Header.Get("Content-Encoding") != "aes128gcm" || r.Header.Get("TTL") != "300" || !strings.HasPrefix(r.Header.Get("Authorization"), "vapid ") {
				t.Fatal("invalid encrypted request")
			}
			return &http.Response{StatusCode: status, Body: http.NoBody}, nil
		})
		err = d.Send(context.Background(), token, "Test", "private body", nil)
		if (err == nil) != (status == 201) || errors.Is(err, ErrGone) != (status == 404 || status == 410) {
			t.Errorf("status %d returned %v", status, err)
		}
	}
}
