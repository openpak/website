package api

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestOfficialFriendAndPreferencesAPI(t *testing.T) {
	s, fc, _ := newTestAPI(t)
	fc.accounts["a@x.test"] = "password-A-1"
	fc.verified["a@x.test"] = true
	fc.official = map[string]bool{"pakka-id": true}
	fc.friends["acct-a@x.test"] = []string{"pakka-id"}

	w := do(t, s, "POST", "/api/v1/token", "", map[string]string{"email": "a@x.test", "password": "password-A-1"})
	if w.Code != http.StatusCreated {
		t.Fatalf("mint token = %d, body=%s", w.Code, w.Body.String())
	}
	var tokResp struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &tokResp); err != nil {
		t.Fatal(err)
	}
	tok := tokResp.Token

	// GET /api/v1/me/friends exposes is_official: true.
	w = do(t, s, "GET", "/api/v1/me/friends", tok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /me/friends = %d, body=%s", w.Code, w.Body.String())
	}
	var fl struct {
		Friends []struct {
			AccountID  string `json:"account_id"`
			IsOfficial bool   `json:"is_official"`
		} `json:"friends"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &fl); err != nil {
		t.Fatal(err)
	}
	if len(fl.Friends) != 1 || fl.Friends[0].AccountID != "pakka-id" || !fl.Friends[0].IsOfficial {
		t.Fatalf("friends = %+v", fl.Friends)
	}

	// Remove and Block official account return 403.
	for _, path := range []string{"/api/v1/me/friends/remove", "/api/v1/me/friends/block"} {
		w = do(t, s, "POST", path, tok, map[string]string{"account_id": "pakka-id"})
		if w.Code != http.StatusForbidden {
			t.Fatalf("POST %s = %d, want 403; body=%s", path, w.Code, w.Body.String())
		}
	}

	// PATCH & GET /api/v1/me/preferences persist partial updates.
	w = do(t, s, "PATCH", "/api/v1/me/preferences", tok, map[string]bool{"mute_official_notifications": true})
	if w.Code != http.StatusOK {
		t.Fatalf("PATCH /me/preferences = %d, body=%s", w.Code, w.Body.String())
	}
	var prefs struct {
		MuteOfficialNotifications bool `json:"mute_official_notifications"`
		OptOutOfficialGifts       bool `json:"opt_out_official_gifts"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &prefs); err != nil {
		t.Fatal(err)
	}
	if !prefs.MuteOfficialNotifications || prefs.OptOutOfficialGifts {
		t.Fatalf("prefs after first patch = %+v", prefs)
	}

	w = do(t, s, "GET", "/api/v1/me/preferences", tok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /me/preferences = %d", w.Code)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &prefs); err != nil {
		t.Fatal(err)
	}
	if !prefs.MuteOfficialNotifications || prefs.OptOutOfficialGifts {
		t.Fatalf("prefs on GET = %+v", prefs)
	}
}
