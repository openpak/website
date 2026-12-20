package pages

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/openpak/website/internal/rewards/rewardstest"
)

func TestRewardsHKIAClaimCode(t *testing.T) {
	s, fc, _ := newTestServer(t)
	seedTwoAccounts(fc)
	rec := login(t, s, "a@x.test", "password-A-1")

	st := rewardstest.NewState()
	st.Balance = 200
	p60 := 60
	p80 := 80
	st.Extra = append(st.Extra,
		rewardstest.Item{
			ID: "hkia-furn-hellokitty-bed", Kind: "game_cosmetic", Name: "Hello Kitty Bed",
			Price: &p60, Platforms: []string{"switch"},
			GameID: "hello-kitty-island-adventure", GameRef: "770131189", GameSlot: "furniture", Rarity: "rare",
		},
		rewardstest.Item{
			ID: "hkia-outfit-kawaii-wings-pink", Kind: "game_cosmetic", Name: "Kawaii Wings (Cool Pink)",
			Price: &p80, Platforms: []string{"switch"},
			GameID: "hello-kitty-island-adventure", GameRef: "1136544279", GameSlot: "outfit", Rarity: "rare",
		},
	)
	st.Owned["hkia-furn-hellokitty-bed"] = true
	s.Rewards = rewardstest.New(t, st)

	var gotItemIDs []int
	hkSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/v1/rewards/claim-code" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("X-Internal-Key") != "hk-secret" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req struct {
			Items []struct {
				ItemID   int `json:"item_id"`
				Quantity int `json:"quantity"`
			} `json:"items"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Items) == 0 {
			http.Error(w, "bad req", http.StatusBadRequest)
			return
		}
		gotItemIDs = make([]int, 0, len(req.Items))
		for _, it := range req.Items {
			gotItemIDs = append(gotItemIDs, it.ItemID)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":"S1HKIA99"}`))
	}))
	defer hkSrv.Close()
	s.HKIAClaimCode = NewHKIAClaimCodeFunc(hkSrv.URL, "hk-secret")

	// Shop lists Hello Kitty Island Adventure with proper game title and Switch icon.
	shopW := authedRequest(s, rec, http.MethodGet, "/account/rewards?tab=shop&kind=game_cosmetic&game=hello-kitty-island-adventure", nil)
	if shopW.Code != http.StatusOK {
		t.Fatalf("hkia shop: %d", shopW.Code)
	}
	if !strings.Contains(shopW.Body.String(), "Hello Kitty Island Adventure") || !strings.Contains(shopW.Body.String(), "Kawaii Wings (Cool Pink)") {
		t.Fatalf("hkia shop missing expected content")
	}

	// Collection renders the Get code button for owned HKIA items.
	colW := authedRequest(s, rec, http.MethodGet, "/account/rewards?tab=collection", nil)
	if colW.Code != http.StatusOK {
		t.Fatalf("collection: %d", colW.Code)
	}
	if !strings.Contains(colW.Body.String(), `/account/rewards/claim-code`) || !strings.Contains(colW.Body.String(), `Get code`) {
		t.Fatalf("collection missing Get code form")
	}

	// Unowned item cannot mint a code.
	unownedForm := url.Values{"item": {"hkia-outfit-kawaii-wings-pink"}}
	w := authedRequest(s, rec, http.MethodPost, "/account/rewards/claim-code", &unownedForm)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/account/rewards?m=failed&tab=collection" {
		t.Fatalf("unowned claim-code: %d loc=%q", w.Code, w.Header().Get("Location"))
	}

	// Owned item mints an S1 code and redirects to collection with the notice.
	ownedForm := url.Values{"item": {"hkia-furn-hellokitty-bed"}}
	w = authedRequest(s, rec, http.MethodPost, "/account/rewards/claim-code", &ownedForm)
	wantLoc := "/account/rewards?code=S1HKIA99&i=hkia-furn-hellokitty-bed&m=hkiacode&tab=collection"
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != wantLoc {
		t.Fatalf("owned claim-code: %d loc=%q, want %q", w.Code, w.Header().Get("Location"), wantLoc)
	}
	if len(gotItemIDs) != 1 || gotItemIDs[0] != 770131189 {
		t.Fatalf("hellokittyd received item_ids=%v, want [770131189]", gotItemIDs)
	}

	// Following the redirect renders the Support Code notice.
	noticeW := authedRequest(s, rec, http.MethodGet, wantLoc, nil)
	if noticeW.Code != http.StatusOK || !strings.Contains(noticeW.Body.String(), "S1HKIA99") || !strings.Contains(noticeW.Body.String(), "Hello Kitty Bed") {
		t.Fatalf("claim-code notice missing code/item: %d", noticeW.Code)
	}

	// Owning a second HKIA item shows the batch "Get 1 code for all" button and mints a single batch code.
	st.Owned["hkia-outfit-kawaii-wings-pink"] = true
	col2W := authedRequest(s, rec, http.MethodGet, "/account/rewards?tab=collection", nil)
	if col2W.Code != http.StatusOK || !strings.Contains(col2W.Body.String(), "Get 1 code for all") {
		t.Fatalf("collection with 2 HKIA items missing batch button: %d", col2W.Code)
	}
	allForm := url.Values{"item": {"all"}}
	w = authedRequest(s, rec, http.MethodPost, "/account/rewards/claim-code", &allForm)
	wantAllLoc := "/account/rewards?code=S1HKIA99&i=all&m=hkiacode&n=2&tab=collection"
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != wantAllLoc {
		t.Fatalf("batch claim-code: %d loc=%q, want %q", w.Code, w.Header().Get("Location"), wantAllLoc)
	}
	if len(gotItemIDs) != 2 || gotItemIDs[0] != 770131189 || gotItemIDs[1] != 1136544279 {
		t.Fatalf("hellokittyd batch item_ids=%v, want [770131189 1136544279]", gotItemIDs)
	}
	allNoticeW := authedRequest(s, rec, http.MethodGet, wantAllLoc, nil)
	if allNoticeW.Code != http.StatusOK || !strings.Contains(allNoticeW.Body.String(), "all 2 Hello Kitty Island Adventure items is S1HKIA99") {
		t.Fatalf("batch claim-code notice missing expected copy: %d", allNoticeW.Code)
	}

	// Frozen account is rejected.
	st.Frozen = true
	w = authedRequest(s, rec, http.MethodPost, "/account/rewards/claim-code", &ownedForm)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/account/rewards?m=frozen&tab=collection" {
		t.Fatalf("frozen claim-code: %d loc=%q", w.Code, w.Header().Get("Location"))
	}

	// Direct nil helper sanity.
	if NewHKIAClaimCodeFunc("", "k") != nil || NewHKIAClaimCodeFunc(hkSrv.URL, "") != nil {
		t.Fatalf("expected nil client when URL or key is missing")
	}
	_ = context.Background()
}
