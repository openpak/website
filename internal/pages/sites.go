package pages

import (
	"net/http"

	"github.com/openpak/website/internal/i18n"
)

// openSite is one of the Open sites: a companion web service on its own openpak.org host.
// Key selects the copy (sites.<key>.line, sites.<key>.games) and the mark under /static/sites.
type openSite struct {
	Key, Name, URL string
}

// Mark is the site's squircle app icon under /static/sites.
func (o openSite) Mark() string { return "/static/sites/" + o.Key + ".webp" }

// openSites is the directory in the order /sites shows it.
var openSites = []openSite{
	{"community", "OpenPak Community", CommunityURL},
	{"opensplat", "OpenSplat", "https://splat.openpak.org"},
	{"openkart", "OpenKart", "https://kart.openpak.org"},
	{"openmaker", "OpenMaker", "https://maker.openpak.org"},
	{"opensmash", "OpenSmash", "https://smash.openpak.org"},
	{"opencrossing", "OpenCrossing", "https://crossing.openpak.org"},
	{"opendoom", "OpenDoom", "https://doom.openpak.org"},
	{"openverse", "OpenVerse", "https://verse.openpak.org"},
}

// titleSites says which Open site covers a title, keyed by catalogue name and console. It is
// code, not data: a new game page needs a line here and nothing in the database.
var titleSites = map[[2]string]string{
	{"Splatoon", "Wii U"}:                         "opensplat",
	{"Splatoon 2", "Switch"}:                      "opensplat",
	{"Splatoon 3", "Switch"}:                      "opensplat",
	{"Mario Kart 8", "Wii U"}:                     "openkart",
	{"Mario Kart 8 Deluxe", "Switch"}:             "openkart",
	{"Mario Kart 7", "3DS"}:                       "openkart",
	{"Mario Kart Wii", "Wii"}:                     "openkart",
	{"Super Mario Maker", "Wii U"}:                "openmaker",
	{"Super Mario Maker for Nintendo 3DS", "3DS"}: "openmaker",
	{"Super Mario Maker", "3DS"}:                  "openmaker",
	{"Super Mario Maker 2", "Switch"}:             "openmaker",
	{"Super Smash Bros. Ultimate", "Switch"}:      "opensmash",
	{"Animal Crossing: New Horizons", "Switch"}:   "opencrossing",
	{"DOOM + DOOM II", "Switch"}:                  "opendoom",
}

// siteFor is the Open site for a title, nil when it has none.
func siteFor(name, console string) *openSite {
	key, ok := titleSites[[2]string{name, console}]
	if !ok {
		return nil
	}
	for i := range openSites {
		if openSites[i].Key == key {
			return &openSites[i]
		}
	}
	return nil
}

// partnerSite is an independent third-party service that integrates with OpenPak accounts.
// Key selects the copy (sites.partners.<key>.line) and the mark under /static/sites.
type partnerSite struct {
	Key, Name, Host, URL, AccountPath string
}

// Mark is the partner's icon under /static/sites.
func (p partnerSite) Mark() string { return "/static/sites/" + p.Key + ".webp" }

func (s *Server) partnerSites() []partnerSite {
	var out []partnerSite
	if s.FriendMii != nil {
		out = append(out, partnerSite{
			Key:         "friendmii",
			Name:        "FriendMii",
			Host:        "friendmii.cc",
			URL:         "https://friendmii.cc",
			AccountPath: "/account#friendmii",
		})
	}
	return out
}

// handleSites is /sites, the directory of the Open sites and configured partner integrations.
func (s *Server) handleSites(w http.ResponseWriter, r *http.Request) {
	v := s.viewerOf(w, r)
	d := s.data(r, v, i18n.T(i18n.FromRequest(r), "sites.title"))
	s.render(w, http.StatusOK, "sites.html", struct {
		baseData
		Sites    []openSite
		Partners []partnerSite
	}{d, openSites, s.partnerSites()})
}
