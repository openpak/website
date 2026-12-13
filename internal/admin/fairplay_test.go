// SPDX-License-Identifier: AGPL-3.0-only
package admin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestFairPlayAdmin(t *testing.T) {
	mux, _, _ := newModerationAdmin(t)
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q map[string]string
		json.NewDecoder(r.Body).Decode(&q)
		if r.Header.Get("Authorization") != "Bearer key" || q["Actor"] != "acct-admin" {
			t.Error("wrong credentials or actor")
		}
		if q["Op"] == "review" && q["Action"] != "dismiss" {
			t.Error("wrong action")
		}
		w.Write([]byte(`{"Cases":[{"Kind":"score","Evidence":"<script>bad()</script>","Title":"race","Account":"a"}]}`))
	}))
	defer remote.Close()
	t.Setenv("FAIRPLAY_URL", remote.URL)
	t.Setenv("FAIRPLAY_WEB_KEY", "key")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/admin/fair-play", nil))
	b := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(b, "Monitoring only") || strings.Contains(b, "<script>bad") || strings.Contains(b, `value="restrict"`) {
		t.Fatalf("invalid review view: %d", rec.Code)
	}
	form := url.Values{"actor": {"fake"}, "action": {"dismiss"}, "id": {"123"}, "reason": {"reviewed"}}
	if r := postForm(mux, "/admin/fair-play", form); r.Code != 403 {
		t.Fatal(r.Code)
	}
	form.Set("csrf", "tok-sess-admin")
	if r := postForm(mux, "/admin/fair-play", form); r.Code != 303 {
		t.Fatal(r.Code)
	}
}
