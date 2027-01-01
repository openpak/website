package push

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// Only exercise a throwaway loopback ntfy server. Do not send to live devices.
func TestLocalUnifiedPush(t *testing.T) {
	if os.Getenv("OPENPAK_TEST_NTFY") != "1" {
		t.Skip("requires disposable local ntfy")
	}
	enc := base64.RawURLEncoding.EncodeToString
	key := func() *ecdh.PrivateKey {
		k, err := ecdh.P256().GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	file := filepath.Join(t.TempDir(), "vapid")
	if err := os.WriteFile(file, []byte(enc(key().Bytes())), 0600); err != nil {
		t.Fatal(err)
	}
	d, err := NewDelivery(nil, file)
	if err != nil {
		t.Fatal(err)
	}
	random := func(n int) []byte {
		b := make([]byte, n)
		if _, err := rand.Read(b); err != nil {
			t.Fatal(err)
		}
		return b
	}
	topic := "/up" + enc(random(24))
	endpoint := "https://push.openpak.org" + topic + "?up=1"
	token := Prefix + `{"endpoint":"` + endpoint + `","keys":{"auth":"` + enc(random(16)) + `","p256dh":"` + enc(key().PublicKey().Bytes()) + `"}}`
	gateway := WithGateway(http.NotFoundHandler(), os.Getenv("OPENPAK_TEST_SOCKET"), d.PublicKey())
	var sent []byte
	d.client = fakePushClient(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != endpoint || r.Header.Get("Content-Encoding") != "aes128gcm" {
			t.Fatal("unexpected subscription")
		}
		sent, err = io.ReadAll(r.Body)
		r.Body.Close()
		if err != nil || len(sent) == 0 || bytes.Contains(sent, []byte("synthetic message")) {
			t.Fatal("invalid encrypted payload")
		}
		r.Body = io.NopCloser(bytes.NewReader(sent))
		rec := httptest.NewRecorder()
		gateway.ServeHTTP(rec, r)
		t.Log("publish", rec.Code)
		return rec.Result(), nil
	})
	if err := d.Send(context.Background(), token, "Test", "synthetic message", nil); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	gateway.ServeHTTP(rec, httptest.NewRequest("GET", "https://push.openpak.org"+topic+"/json?poll=1&since=all", nil))
	resp := rec.Result()
	defer resp.Body.Close()
	var event struct{ Event, Encoding, Message string }
	if err = json.NewDecoder(io.LimitReader(resp.Body, 16384)).Decode(&event); err != nil {
		t.Fatal(err)
	}
	body, err := base64.StdEncoding.DecodeString(event.Message)
	if event.Event != "message" || event.Encoding != "base64" || err != nil || !bytes.Equal(sent, body) {
		t.Fatal("binary payload changed in transit")
	}
}
