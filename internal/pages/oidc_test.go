package pages

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	pb "github.com/openpak/website/internal/parentalpb"
	"github.com/openpak/website/internal/supervision"
	"google.golang.org/grpc"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/sso"
)

type handleCore struct{ *fakeCore }

func (h handleCore) Whoami(ctx context.Context, sid string) (core.Account, error) {
	a, err := h.fakeCore.Whoami(ctx, sid)
	a.Handle = "PlayerOne"
	return a, err
}

func (h handleCore) GetAccount(ctx context.Context, id string) (core.Account, error) {
	a, err := h.fakeCore.GetAccount(ctx, id)
	a.Handle = "PlayerOne"
	return a, err
}

type oidcPolicy struct {
	pb.UnimplementedParentalServer
	doc atomic.Value
}

func (p *oidcPolicy) GetProfile(context.Context, *pb.GetProfileRequest) (*pb.GetProfileResponse, error) {
	d, _ := p.doc.Load().(string)
	return &pb.GetProfileResponse{Supervised: d != "", ProfileJson: d}, nil
}

func TestOIDCSessionAndEligibility(t *testing.T) {
	s, fc, _ := newTestServer(t)
	if got := getPath(s, "/.well-known/openid-configuration"); got.Code == 200 {
		t.Fatal("provider enabled by default")
	}
	email, _ := seedTwoAccounts(fc)
	s.Core = handleCore{fc}
	s.Identity = handleCore{fc}
	policy := new(oidcPolicy)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	rpc := grpc.NewServer()
	pb.RegisterParentalServer(rpc, policy)
	go rpc.Serve(ln)
	t.Cleanup(rpc.Stop)
	s.Supervision, err = supervision.New(ln.Addr().String(), "", "", "test")
	if err != nil {
		t.Fatal(err)
	}
	id := "acct-" + email
	fc.birthdays = make(map[string]string)
	fc.birthdays[id] = "1994-01-01"
	enabled := true
	s.CommunityMember = func(account string) bool { return enabled && account == id }
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "provider.pem")
	if err = os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0600); err != nil {
		t.Fatal(err)
	}
	const cb = "https://chat.example.org/auth/sso/callback"
	secret := strings.Repeat("a", 43)
	s.OIDC, err = sso.NewProvider("https://openpak.org", cb, secret, strings.Repeat("b", 43), path)
	if err != nil {
		t.Fatal(err)
	}
	verifier := strings.Repeat("v", 43)
	sum := sha256.Sum256([]byte(verifier))
	q := url.Values{"client_id": {"fluxer"}, "state": {"bound-state"}, "response_type": {"code"}, "scope": {"openid profile"}, "nonce": {"unique-nonce"}, "redirect_uri": {cb}, "code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"}}
	target := "/account/oidc/authorize?" + q.Encode()
	if got := getPath(s, target); got.Code != 303 || got.Header().Get("Location") != "/login?next="+url.QueryEscape(target) {
		t.Fatalf("login redirect %d", got.Code)
	}
	rec := login(t, s, email, "password-A-1")
	getConsent := func() *httptest.ResponseRecorder { return authedRequest(s, rec, "GET", target, nil) }
	enabled = false
	if got := getConsent(); got.Code != 403 {
		t.Fatalf("not enrolled: %d", got.Code)
	}
	enabled = true
	fc.birthdays[id] = ""
	if got := getConsent(); got.Code != 403 {
		t.Fatalf("unknown age: %d", got.Code)
	}
	fc.birthdays[id] = "1994-01-01"
	approve := func() string {
		got := getConsent()
		proof := regexp.MustCompile(`name="csrf" value="([^"]+)"`).FindStringSubmatch(got.Body.String())
		if got.Code != 200 || len(proof) != 2 || !strings.Contains(got.Body.String(), "@PlayerOne") {
			t.Fatalf("consent page status %d", got.Code)
		}
		req := post(target, url.Values{"csrf": {proof[1]}, "allow": {"yes"}})
		for _, c := range rec.Result().Cookies() {
			req.AddCookie(c)
		}
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, req)
		u, _ := url.Parse(w.Header().Get("Location"))
		if w.Code != 303 || u == nil || u.Query().Get("code") == "" {
			t.Fatalf("approval status %d", w.Code)
		}
		return u.Query().Get("code")
	}
	exchangeCode := func(code string, want int) {
		req := post("/oidc/token", url.Values{"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {verifier}, "redirect_uri": {cb}})
		req.SetBasicAuth("fluxer", secret)
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("token status %d, want %d", w.Code, want)
		}
	}
	exchangeCode(approve(), http.StatusOK)
	code := approve()
	enabled = false
	exchangeCode(code, http.StatusBadRequest)
	enabled = true
	code = approve()
	policy.doc.Store(`{"fluxer":"chat"}`)
	exchangeCode(code, http.StatusBadRequest)
	s.FluxerSupervision = true
	if s.PakkaEligible(context.Background(), id) {
		t.Fatal("supervision must still block Pakka assistant")
	}
	exchangeCode(approve(), http.StatusOK)
	code = approve()
	policy.doc.Store(`{"fluxer":"off","openverse":"read_post"}`)
	exchangeCode(code, http.StatusBadRequest)
	policy.doc.Store(`{"fluxer":"chat_voice","communication":{"mode":"friends_only"}}`)
	if getConsent().Code != http.StatusForbidden {
		t.Fatal("stricter parent control ignored")
	}
	policy.doc.Store(`{"fluxer":"chat_voice"}`)
	code = approve()
	clear(fc.sessions)
	exchangeCode(code, http.StatusBadRequest)
}
