package pages

import (
	"embed"
	"fmt"
	"github.com/openpak/website/internal/fairplay"
	"html/template"
	"strings"

	"github.com/openpak/website/internal/i18n"
	"github.com/openpak/website/internal/store"
)

//go:embed templates/*.html
var templateFS embed.FS

// ContactEmail is the project's public contact address (footer, help, legal pages).
const ContactEmail = "contact@openpak.org"

// TakedownEmail is where copyright and takedown notices go (legal pages). It is forwarded to the
// operators' inbox; the takedown form on the legal page opens a help ticket, so nothing depends on
// the inbox alone.
const TakedownEmail = "takedown@openpak.org"

// Keep the Fluxer instance and the existing Discord invite distinct.
const CommunityURL = "https://docs.openpak.org/players/account/#sign-in-to-openpak-community"
const DiscordURL = "https://discord.gg/dmztkueT5u"

// LoadTemplates parses the embedded page templates with the i18n function
// bound as `t` (WEB-09: one string catalogue).
func LoadTemplates() (*template.Template, error) {
	return template.New("site").Funcs(template.FuncMap{"fairPlayEnabled": fairplay.Enabled, "t": i18n.T, "tid": func(lang, key, id string) string { return strings.ReplaceAll(i18n.T(lang, key), "{id}", id) }, "langs": i18n.Supported, "date": i18n.Date, "consoleSlug": consoleSlug, "consoleSlugs": consoleSlugs, "featureGroups": featureGroups, "featureIcon": featureIcon, "titleArt": artPath, "badgeClass": badgeClass, "statusText": statusText, "hasPrefix": strings.HasPrefix, "ticketLines": func(body string) []string { return strings.Split(body, "\n") }, "lower": strings.ToLower, "arr": func(v ...any) []any { return v }, "add": func(a, b int) int { return a + b }, "sub": func(a, b int) int { return a - b }, "deref": func(p *int) int {
		if p == nil {
			return 0
		}
		return *p
	},
		"netmapStrings": netmapStrings, "crashSourceLabel": store.CrashSourceLabel, "ringOffset": func(pct int) string {
			if pct < 0 {
				pct = 0
			}
			if pct > 100 {
				pct = 100
			}
			return fmt.Sprintf("%.2f", 119.38*(1.0-float64(pct)/100.0))
		}, "pctRingClass": func(pct int) string {
			switch {
			case pct >= 100:
				return "ok"
			case pct > 0:
				return "warn"
			default:
				return "idle"
			}
		}, "contactEmail": func() string { return ContactEmail }, "takedownEmail": func() string { return TakedownEmail }, "communityURL": func() string { return CommunityURL }, "discordURL": func() string { return DiscordURL }, "formatInt": formatInt}).ParseFS(templateFS, "templates/*.html")
}

// formatInt formats a non-negative integer with comma thousands separators (e.g. 1234 -> "1,234").
func formatInt(n int) string {
	s := fmt.Sprintf("%d", n)
	neg := false
	if strings.HasPrefix(s, "-") {
		neg = true
		s = s[1:]
	}
	if len(s) <= 3 {
		if neg {
			return "-" + s
		}
		return s
	}
	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	rem := len(s) % 3
	if rem > 0 {
		b.WriteString(s[:rem])
		b.WriteByte(',')
	}
	for i := rem; i < len(s); i += 3 {
		if i > rem {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}
