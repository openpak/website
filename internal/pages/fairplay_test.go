// SPDX-License-Identifier: AGPL-3.0-only
package pages

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestPlayerFairPlay(t *testing.T) {
	s, fc, _ := newTestServer(t)
	a, _ := seedTwoAccounts(fc)
	la := login(t, s, a, "password-A-1")
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q map[string]string
		json.NewDecoder(r.Body).Decode(&q)
		if q["Actor"] == "" || q["Actor"] == "forged" || q["Action"] != "" {
			t.Error("untrusted identity")
		}
		w.Write([]byte(`{"Peers":[{"Name":"Other racer","Title":"MK8D","ID":"one"}],"Cases":[{"Kind":"score","Title":"MK8D","Status":"restrict"}]}`))
	}))
	defer remote.Close()
	t.Setenv("FAIRPLAY_URL", remote.URL)
	t.Setenv("FAIRPLAY_WEB_KEY", "key")
	rec := authedRequest(s, la, "GET", "/fair-play", nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Other racer") || !strings.Contains(rec.Body.String(), "Submit appeal") {
		t.Fatalf("player view: %d", rec.Code)
	}
	v := url.Values{"op": {"review"}, "action": {"suspend"}, "actor": {"forged"}}
	if r := authedRequest(s, la, "POST", "/fair-play", &v); r.Code != 400 {
		t.Fatal("player review accepted")
	}
	v.Set("op", "report")
	if r := authedRequest(s, la, "POST", "/fair-play", &v); r.Code != 303 {
		t.Fatal(r.Code)
	}
}
