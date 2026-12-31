package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/openpak/website/internal/adapter"
	"github.com/openpak/website/internal/recomp"
)

func TestRecompAPIEndToEnd(t *testing.T) {
	t.Setenv("WEBSITE_CATALOG_KEY", "cat-key")
	t.Setenv("RECOMP_SWITCH_SERVER", "switch.openpak.org")
	t.Setenv("RECOMP_SWITCH_NAT", "nncs2.openpak.org")
	t.Setenv("RECOMP_TLS_PINS", "pinEnv1==")

	// Fake nx-baas internal API server.
	var lastPresence map[string]any
	var lastIDTokReq map[string]any
	baasSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/internal/switch/emulator":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"pid":          uint64(1800000001),
				"baas_user_id": "0011223344556677",
				"friend_code":  "SW-1111-2222-3333",
				"username":     "Tobagin",
				"country":      "US",
				"friends":      []any{},
				"requests":     []any{},
			})
		case "/internal/switch/recomp/id-token":
			_ = json.NewDecoder(r.Body).Decode(&lastIDTokReq)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id_token":     "eyJ.mock.baas",
				"expires_in":   3600,
				"pid":          uint64(1800000001),
				"baas_user_id": "0011223344556677",
				"friend_code":  "SW-1111-2222-3333",
				"nickname":     "Tobagin",
			})
		case "/internal/switch/recomp/presence":
			_ = json.NewDecoder(r.Body).Decode(&lastPresence)
			w.WriteHeader(http.StatusNoContent)
		case "/internal/switch/tls-pins":
			_ = json.NewEncoder(w).Encode(map[string]any{"pins": []string{"pinAdapter1=="}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer baasSrv.Close()

	s, fc, db := newTestAPI(t)
	s.Adapter = adapter.New(baasSrv.URL, "internal-key")
	s.Recomp = recomp.New(db, func(sid, tok string) bool { return tok == "csrf" })
	mux := http.NewServeMux()
	s.RegisterRoutes(mux)

	// 1. Register a recomp client via admin API.
	regBody, _ := json.Marshal(map[string]any{
		"client_id":    "recomp-horizons",
		"display_name": "Project Horizons",
		"repo_url":     "https://github.com/ProjectHorizons/Horizons",
		"oses":         []string{"windows", "macos", "linux", "android"},
	})
	regReq := httptest.NewRequest(http.MethodPost, "/api/recomp/v1/admin/clients", bytes.NewReader(regBody))
	regReq.Header.Set("Authorization", "Bearer cat-key")
	regReq.Header.Set("Content-Type", "application/json")
	regRec := httptest.NewRecorder()
	mux.ServeHTTP(regRec, regReq)
	if regRec.Code != http.StatusCreated {
		t.Fatalf("admin register client: %d %s", regRec.Code, regRec.Body.String())
	}

	// 2. Public endpoints: /endpoints, /tls-pins, /clients.
	epRec := httptest.NewRecorder()
	mux.ServeHTTP(epRec, httptest.NewRequest(http.MethodGet, "/api/recomp/v1/endpoints", nil))
	if epRec.Code != http.StatusOK || !strings.Contains(epRec.Body.String(), "switch.openpak.org") {
		t.Fatalf("endpoints: %d %s", epRec.Code, epRec.Body.String())
	}
	pinRec := httptest.NewRecorder()
	mux.ServeHTTP(pinRec, httptest.NewRequest(http.MethodGet, "/api/recomp/v1/tls-pins", nil))
	if pinRec.Code != http.StatusOK || !strings.Contains(pinRec.Body.String(), "pinEnv1==") || !strings.Contains(pinRec.Body.String(), "pinAdapter1==") {
		t.Fatalf("tls-pins: %d %s", pinRec.Code, pinRec.Body.String())
	}
	cliRec := httptest.NewRecorder()
	mux.ServeHTTP(cliRec, httptest.NewRequest(http.MethodGet, "/api/recomp/v1/clients", nil))
	if cliRec.Code != http.StatusOK || !strings.Contains(cliRec.Body.String(), "Project Horizons (Recomp)") {
		t.Fatalf("clients: %d %s", cliRec.Code, cliRec.Body.String())
	}

	// 3. Mint an OAuth PKCE bearer token for a verified active account.
	fc.sessions["sid-1"] = "a@x.test"
	const acctID = "acct-a@x.test"
	verifier := "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	sum := sha256.Sum256([]byte(verifier))
	ch := base64.RawURLEncoding.EncodeToString(sum[:])
	q := url.Values{
		"client_id":             {"recomp-horizons"},
		"response_type":         {"code"},
		"redirect_uri":          {"http://127.0.0.1:45555/cb"},
		"scope":                 {"identity friends presence game:switch"},
		"state":                 {"s1"},
		"code_challenge":        {ch},
		"code_challenge_method": {"S256"},
	}
	authPost := httptest.NewRequest(http.MethodPost, "/oauth/authorize?"+q.Encode(), strings.NewReader("csrf=csrf&allow=yes"))
	authPost.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	authRec := httptest.NewRecorder()
	s.Recomp.Authorize(authRec, authPost, "sid-1", "csrf", recomp.Profile{ID: acctID, Handle: "tobagin", EmailVerified: true})
	loc, _ := url.Parse(authRec.Header().Get("Location"))
	code := loc.Query().Get("code")

	tokForm := url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {"recomp-horizons"},
		"code":          {code},
		"redirect_uri":  {"http://127.0.0.1:45555/cb"},
		"code_verifier": {verifier},
	}
	tokReq := httptest.NewRequest(http.MethodPost, "/oauth/token", strings.NewReader(tokForm.Encode()))
	tokReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	tokRec := httptest.NewRecorder()
	s.Recomp.ServeToken(tokRec, tokReq, func(context.Context, string) (recomp.Profile, bool) {
		return recomp.Profile{ID: acctID, Handle: "tobagin", EmailVerified: true}, true
	})
	var tokOut struct {
		AccessToken string `json:"access_token"`
	}
	_ = json.Unmarshal(tokRec.Body.Bytes(), &tokOut)
	if tokOut.AccessToken == "" {
		t.Fatalf("missing access_token: %s", tokRec.Body.String())
	}

	// 4. Call /api/recomp/v1/me, /switch/id-token, and /presence.
	meReq := httptest.NewRequest(http.MethodGet, "/api/recomp/v1/me", nil)
	meReq.Header.Set("Authorization", "Bearer "+tokOut.AccessToken)
	meRec := httptest.NewRecorder()
	mux.ServeHTTP(meRec, meReq)
	if meRec.Code != http.StatusOK || !strings.Contains(meRec.Body.String(), "SW-1111-2222-3333") {
		t.Fatalf("recomp me: %d %s", meRec.Code, meRec.Body.String())
	}

	idReq := httptest.NewRequest(http.MethodPost, "/api/recomp/v1/switch/id-token", strings.NewReader(`{"title_id":"01006f8002326000","os":"android"}`))
	idReq.Header.Set("Authorization", "Bearer "+tokOut.AccessToken)
	idReq.Header.Set("Content-Type", "application/json")
	idRec := httptest.NewRecorder()
	mux.ServeHTTP(idRec, idReq)
	if idRec.Code != http.StatusOK || !strings.Contains(idRec.Body.String(), "eyJ.mock.baas") {
		t.Fatalf("recomp id-token: %d %s", idRec.Code, idRec.Body.String())
	}
	if lastIDTokReq["client"] != "recomp-horizons" || lastIDTokReq["os"] != "android" {
		t.Fatalf("adapter id-token req = %+v", lastIDTokReq)
	}

	presReq := httptest.NewRequest(http.MethodPost, "/api/recomp/v1/presence", strings.NewReader(`{"title_id":"01006f8002326000","state":"online_play"}`))
	presReq.Header.Set("Authorization", "Bearer "+tokOut.AccessToken)
	presReq.Header.Set("X-OpenPak-Client", "recomp-horizons/1.2.0 (android)")
	presReq.Header.Set("Content-Type", "application/json")
	presRec := httptest.NewRecorder()
	mux.ServeHTTP(presRec, presReq)
	if presRec.Code != http.StatusOK {
		t.Fatalf("recomp presence: %d %s", presRec.Code, presRec.Body.String())
	}
	if lastPresence["client"] != "recomp-horizons" || lastPresence["os"] != "android" || lastPresence["state"] != "PLAYING" {
		t.Fatalf("adapter presence req = %+v", lastPresence)
	}

	// 5. Suspending client immediately blocks token use.
	suspReq := httptest.NewRequest(http.MethodPatch, "/api/recomp/v1/admin/clients/recomp-horizons/status", strings.NewReader(`{"status":"suspended"}`))
	suspReq.Header.Set("Authorization", "Bearer cat-key")
	suspReq.Header.Set("Content-Type", "application/json")
	suspRec := httptest.NewRecorder()
	mux.ServeHTTP(suspRec, suspReq)
	if suspRec.Code != http.StatusOK {
		t.Fatalf("suspend client: %d %s", suspRec.Code, suspRec.Body.String())
	}
	meReq2 := httptest.NewRequest(http.MethodGet, "/api/recomp/v1/me", nil)
	meReq2.Header.Set("Authorization", "Bearer "+tokOut.AccessToken)
	meRec2 := httptest.NewRecorder()
	mux.ServeHTTP(meRec2, meReq2)
	if meRec2.Code != http.StatusForbidden {
		t.Fatalf("suspended client should get 403, got %d", meRec2.Code)
	}
}
