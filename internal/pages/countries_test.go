package pages

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/openpak/website/internal/i18n"
)

func TestCountriesListCompleteAndLocalized(t *testing.T) {
	latam := []string{
		"AR", "BO", "BR", "CL", "CO", "CR", "CU", "DO", "EC", "SV",
		"GT", "HN", "MX", "NI", "PA", "PY", "PE", "PR", "UY", "VE",
		"BZ", "GY", "SR", "HT", "JM",
	}

	enCount := len(countriesForLang("en"))
	if enCount < 249 {
		t.Fatalf("expected full ISO 3166-1 country list (>=249), got %d", enCount)
	}

	for _, lang := range i18n.Supported() {
		list := countriesForLang(lang)
		if len(list) != enCount {
			t.Errorf("%s: got %d countries, want %d", lang, len(list), enCount)
		}
		seenCode := make(map[string]bool, len(list))
		seenName := make(map[string]bool, len(list))
		for _, c := range list {
			if len(c.Code) != 2 || c.Code != strings.ToUpper(c.Code) {
				t.Errorf("%s: invalid country code %q", lang, c.Code)
			}
			if c.Name == "" || c.Name == c.Code {
				t.Errorf("%s: invalid name for %q: %q", lang, c.Code, c.Name)
			}
			if seenCode[c.Code] {
				t.Errorf("%s: duplicate code %q", lang, c.Code)
			}
			seenCode[c.Code] = true
			if seenName[c.Name] {
				t.Errorf("%s: duplicate name %q", lang, c.Name)
			}
			seenName[c.Name] = true
		}
		for _, code := range latam {
			if !seenCode[code] {
				t.Errorf("%s: missing LATAM country %q", lang, code)
			}
		}
	}

	// Unknown language falls back to English.
	if len(countriesForLang("xx")) != enCount {
		t.Errorf("fallback country list length mismatch")
	}
}

func TestProfileAndRegisterIncludeChileAndLatam(t *testing.T) {
	s, fc, _ := newTestServer(t)
	fc.accounts["a@x.test"] = "password-A-1"
	fc.verified["a@x.test"] = true

	// Registration page in Spanish renders localized country options including Chile.
	regBody := getLang(t, s, "/register", "es")
	for _, want := range []string{
		`<option value="CL">Chile</option>`,
		`<option value="AR">Argentina</option>`,
		`<option value="CO">Colombia</option>`,
		`<option value="PE">Perú</option>`,
		`<option value="MX">México</option>`,
		`<option value="BR">Brasil</option>`,
	} {
		if !strings.Contains(regBody, want) {
			t.Errorf("/register (es) missing %q", want)
		}
	}

	// Signed-in account page renders Chile and saves it cleanly.
	rec := login(t, s, "a@x.test", "password-A-1")
	body := url.Values{"country": {"CL"}, "birthday": {"1995-09-18"}}
	loc := authedRequest(s, rec, http.MethodPost, "/account/profile", &body).Header().Get("Location")
	if !strings.Contains(loc, "profile-saved") {
		t.Fatalf("saving CL redirected to %q", loc)
	}
	if fc.profile[0] != "CL" {
		t.Fatalf("core received country %q, want CL", fc.profile[0])
	}
	acctBody := authedRequest(s, rec, http.MethodGet, "/account", nil).Body.String()
	if !strings.Contains(acctBody, `<option value="CL" selected>Chile</option>`) {
		t.Errorf("/account did not pre-select Chile after saving CL")
	}
}
