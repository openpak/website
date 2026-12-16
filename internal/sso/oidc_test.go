package sso

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestFluxerOIDC(t *testing.T) {
	const cb = "https://chat.example.org/auth/sso/callback"
	const issuer = "https://openpak.org"
	t.Setenv("FLUXER_OIDC_CALLBACK", "")
	off, err := ProviderFromEnv()
	if err != nil || off != nil {
		t.Fatal("provider enabled without callback")
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "private.pem")
	if err = os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0600); err != nil {
		t.Fatal(err)
	}
	secret := strings.Repeat("a", 43)
	subject := strings.Repeat("b", 43)
	for _, bad := range []string{"http://chat.example.org/auth/sso/callback", cb + "?x=y", cb + "/", "https://user@chat.example.org/auth/sso/callback"} {
		if _, err := NewProvider(issuer, bad, secret, subject, path); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
	p, err := NewProvider(issuer, cb, secret, subject, path)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	a := Profile{ID: "private-account-id", Handle: "DemoRacer"}
	active := true
	p.Register(mux, func(w http.ResponseWriter, r *http.Request) { p.Authorize(w, r, "session", "csrf", a) }, func(_ context.Context, s string) (Profile, bool) { return a, active && s == "session" })
	verifier := strings.Repeat("v", 43)
	sum := sha256.Sum256([]byte(verifier))
	q := url.Values{"client_id": {"fluxer"}, "state": {"bound-state"}, "response_type": {"code"}, "scope": {"openid profile"}, "nonce": {"unique-nonce"}, "redirect_uri": {cb}, "code_challenge": {b64(sum[:])}, "code_challenge_method": {"S256"}}
	target := "/account/oidc/authorize?" + q.Encode()
	request := func(addr string, f url.Values, auth string, want int) string {
		method := "GET"
		if f != nil {
			method = "POST"
		}
		r := httptest.NewRequest(method, addr, strings.NewReader(f.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if addr == "/oidc/token" {
			r.SetBasicAuth("fluxer", auth)
		} else if auth != "" {
			r.Header.Set("Authorization", "Bearer "+auth)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s wanted %d got %d", addr, want, w.Code)
		}
		if want == 303 {
			return w.Header().Get("Location")
		}
		return w.Body.String()
	}
	request(target+"&state=more", nil, "", 400)
	request(strings.Replace(target, "callback", "other", 1), nil, "", 400)
	request(strings.Replace(target, "S256", "plain", 1), nil, "", 400)
	proof := regexp.MustCompile(`name="csrf" value="([^"]+)"`).FindStringSubmatch(request(target, nil, "", 200))
	if len(proof) != 2 {
		t.Fatal("consent form missing")
	}
	approval := url.Values{"csrf": {proof[1]}, "allow": {"yes"}}
	request(strings.Replace(target, "unique-nonce", "different", 1), approval, "", 403)
	issue := func() url.Values {
		u, err := url.Parse(request(target, approval, "", 303))
		if err != nil || u.Query().Get("state") != "bound-state" || u.Query().Get("code") == "" {
			t.Fatal("bad redirect")
		}
		return url.Values{"client_id": {"fluxer"}, "grant_type": {"authorization_code"}, "code": {u.Query().Get("code")}, "redirect_uri": {cb}, "code_verifier": {verifier}}
	}
	f := issue()
	f.Set("code_verifier", strings.Repeat("w", 43))
	request("/oidc/token", f, secret, 400)
	f.Set("code_verifier", verifier)
	request("/oidc/token", f, secret, 400)
	f = issue()
	active = false
	request("/oidc/token", f, secret, 400)
	active = true
	f = issue()
	request("/oidc/token", f, "wrong", 401)
	var response map[string]any
	if err = json.Unmarshal([]byte(request("/oidc/token", f, secret, 200)), &response); err != nil {
		t.Fatal(err)
	}
	request("/oidc/token", f, secret, 400)
	parts := strings.Split(response["id_token"].(string), ".")
	digest := sha256.Sum256([]byte(strings.Join(parts[:2], ".")))
	sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
	if err = rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, digest[:], sig); err != nil {
		t.Fatal(err)
	}
	body, _ := base64.RawURLEncoding.DecodeString(parts[1])
	var claims fields
	if err = json.Unmarshal(body, &claims); err != nil {
		t.Fatal(err)
	}
	if claims["iss"] != issuer || claims["aud"] != "fluxer" || claims["nonce"] != "unique-nonce" || claims["preferred_username"] != a.Handle || claims["sub"] == nil || strings.Contains(string(body), a.ID) || len(claims) != 7 {
		t.Fatal("unexpected identity claims")
	}
	access := response["access_token"].(string)
	var profile fields
	if err = json.Unmarshal([]byte(request("/oidc/userinfo", nil, access, 200)), &profile); err != nil || profile["sub"] != claims["sub"] || len(profile) != 2 {
		t.Fatal("profile mismatch")
	}
	request("/oidc/userinfo", nil, access, 401)

	t.Setenv("FLUXER_SOURCE_ARCHIVE", "community-test-1.tar.gz")
	if !strings.Contains(request(target, nil, "", 200), `href="/static/community-test-1.tar.gz"`) {
		t.Fatal("source missing without avatar sharing")
	}
	t.Setenv("FLUXER_SOURCE_ARCHIVE", "../wrong.tar.gz")
	if strings.Contains(request(target, nil, "", 200), "wrong.tar.gz") {
		t.Fatal("accepted a path instead of a filename")
	}
	t.Setenv("FLUXER_SOURCE_ARCHIVE", "community-test-2.tar.gz")
	p.AvatarPNG = func(_ context.Context, id string) ([]byte, error) {
		if id != a.ID {
			t.Fatal("wrong avatar owner")
		}
		return []byte("\x89PNG\r\n\x1a\nexample"), nil
	}
	request(target, approval, "", 403)
	form := request(target, nil, "", 200)
	if !strings.Contains(form, `href="/static/community-test-2.tar.gz"`) {
		t.Fatal("wrong source archive")
	}
	if !strings.Contains(form, `name="avatar"`) {
		t.Fatal("missing avatar choice")
	}
	approval.Set("csrf", regexp.MustCompile(`name="csrf" value="([^"]+)"`).FindStringSubmatch(form)[1])
	for _, mode := range []string{"off", "yes", "oversize"} {
		if mode == "oversize" {
			p.AvatarPNG = func(context.Context, string) ([]byte, error) {
				return []byte("\x89PNG\r\n\x1a\n" + strings.Repeat("x", 301*1024)), nil
			}
		}
		approval.Set("avatar", "yes")
		if mode == "off" {
			approval.Del("avatar")
		}
		var result, profile fields
		if err := json.Unmarshal([]byte(request("/oidc/token", issue(), secret, 200)), &result); err != nil {
			t.Fatal(err)
		}
		raw, _ := base64.RawURLEncoding.DecodeString(strings.Split(result["id_token"].(string), ".")[1])
		if strings.Contains(string(raw), "avatar") {
			t.Fatal("picture in ID token")
		}
		token := result["access_token"].(string)
		if err := json.Unmarshal([]byte(request("/oidc/userinfo", nil, token, 200)), &profile); err != nil {
			t.Fatal(err)
		}
		image, _ := profile["openpak_avatar_png"].(string)
		if strings.HasPrefix(image, "data:image/png;base64,") != (mode == "yes") {
			t.Fatalf("avatar mode %s", mode)
		}
		request("/oidc/userinfo", nil, token, 401)
	}
}

func TestSharkordSignIn(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "oidc.pem")
	if err := os.WriteFile(file, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SHARKORD_OIDC_SECRET", strings.Repeat("a", 43))
	t.Setenv("SHARKORD_OIDC_SUBJECT_KEY", strings.Repeat("b", 43))
	t.Setenv("SHARKORD_OIDC_KEY_FILE", file)
	p, err := SharkordFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	user := Profile{ID: "private", Handle: "Pilot"}
	p.AvatarPNG = func(context.Context, string) ([]byte, error) { return []byte("\x89PNG\r\n\x1a\ntest"), nil }
	p.Register(mux, func(w http.ResponseWriter, r *http.Request) { p.Authorize(w, r, "sid", "csrf", user) }, func(context.Context, string) (Profile, bool) { return user, true })
	request := func(addr string, f url.Values, want int) *httptest.ResponseRecorder {
		method := "GET"
		if f != nil {
			method = "POST"
		}
		r := httptest.NewRequest(method, "/sharkord"+addr, strings.NewReader(f.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("status %d want %d", w.Code, want)
		}
		return w
	}
	request("/.well-known/openid-configuration", nil, 200)
	request("/oidc/jwks", nil, 200)
	verifier := strings.Repeat("v", 43)
	sum := sha256.Sum256([]byte(verifier))
	q := url.Values{"client_id": {"sharkord"}, "state": {"bound"}, "response_type": {"code"}, "scope": {"openid profile email"}, "nonce": {"nonce"}, "redirect_uri": {p.callback}, "code_challenge": {b64(sum[:])}, "code_challenge_method": {"S256"}}
	target := "/account/oidc/authorize?" + q.Encode()
	request(strings.Replace(target, "client_id=sharkord", "client_id=fluxer", 1), nil, 400)
	form := request(target, nil, 200).Body.String()
	if strings.Contains(form, "Fluxer") || !strings.Contains(form, "Continue to Sharkord") {
		t.Fatal("wrong client")
	}
	proof := regexp.MustCompile(`name="csrf" value="([^"]+)"`).FindStringSubmatch(form)
	if len(proof) != 2 {
		t.Fatal("no proof")
	}
	result := request(target, url.Values{"allow": {"yes"}, "avatar": {"yes"}, "csrf": {proof[1]}}, 303)
	u, err := url.Parse(result.Header().Get("Location"))
	if err != nil || u.Path != "/oidc/callback" {
		t.Fatal("bad callback")
	}
	token := url.Values{"client_id": {"sharkord"}, "client_secret": {p.client.Secret}, "code": {u.Query().Get("code")}, "code_verifier": {verifier}, "grant_type": {"authorization_code"}, "redirect_uri": {p.callback}}
	body := request("/oidc/token", token, 200)
	request("/oidc/token", token, 400)
	var data map[string]string
	var response fields
	if json.Unmarshal(body.Body.Bytes(), &response) != nil || response["scope"] != "openid profile" {
		t.Fatal("scope")
	}
	r := httptest.NewRequest("GET", "/sharkord/oidc/userinfo", nil)
	r.Header.Set("Authorization", "Bearer "+response["access_token"].(string))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &data) != nil || len(data) != 3 || data["preferred_username"] != "Pilot" || data["sub"] == "" || data["sub"] == user.ID {
		t.Fatal("unexpected identity")
	}

	link := data["picture"]
	if !strings.HasPrefix(link, p.issuer+"/oidc/avatar/") || strings.Contains(link, user.ID) {
		t.Fatal("picture")
	}
	path := strings.TrimPrefix(link, p.issuer)
	if request(path, nil, 200).Header().Get("Content-Type") != "image/png" {
		t.Fatal("avatar")
	}
	request(path, nil, 404)
}
