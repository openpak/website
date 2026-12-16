package pages

import (
	"embed"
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
	return template.New("site").Funcs(template.FuncMap{"fairPlayEnabled": fairplay.Enabled, "t": i18n.T, "tid": func(lang, key, id string) string { return strings.ReplaceAll(i18n.T(lang, key), "{id}", id) }, "langs": i18n.Supported, "date": i18n.Date, "consoleSlug": consoleSlug, "consoleSlugs": consoleSlugs, "featureGroups": featureGroups, "featureIcon": featureIcon, "titleArt": artPath, "badgeClass": badgeClass, "statusText": statusText, "hasPrefix": strings.HasPrefix, "lower": strings.ToLower, "arr": func(v ...any) []any { return v }, "add": func(a, b int) int { return a + b }, "sub": func(a, b int) int { return a - b }, "deref": func(p *int) int {
		if p == nil {
			return 0
		}
		return *p
	},
		"netmapStrings": netmapStrings, "crashSourceLabel": store.CrashSourceLabel, "contactEmail": func() string { return ContactEmail }, "takedownEmail": func() string { return TakedownEmail }, "communityURL": func() string { return CommunityURL }, "discordURL": func() string { return DiscordURL }}).ParseFS(templateFS, "templates/*.html")
}
