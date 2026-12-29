package pages

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/openpak/website/internal/i18n"
	"github.com/openpak/website/internal/netorder"
)

// The downloads page reads like the status pages: the four families (Nintendo, Sony, Microsoft,
// OpenPak) from the shared network order, each console under its family oldest first with what can
// be downloaded for it. A console with nothing to download is left out, and a client whose repository
// has no public release yet is not offered (it appears once a release exists).

// consoleNames maps the network map's console ids to the console names the downloads and the
// platform list use.
var consoleNames = map[string]string{
	"wii": "Wii", "ds": "DS", "wiiu": "Wii U", "3ds": "3DS", "switch": "Switch",
	"ps3": "PS3", "psp": "PSP", "vita": "Vita", "ps4": "PS4", "ps5": "PS5",
	"xbox": "Xbox", "xbox360": "Xbox 360", "xboxone": "Xbox One",
}

// consoleLabels is how a console is named in a heading, where the short name is ambiguous.
var consoleLabels = map[string]string{"Xbox": "Original Xbox", "Vita": "PS Vita"}

// dlCard is a client with the console as a heading names it.
type dlCard struct {
	download
	Label      string
	Guide      string
	NoGuide    bool
	DescKey    string
	Author     string
	ComingSoon bool
}

type dlGroup struct {
	Console, Label, Status string
	Cards                  []dlCard
}

type dlFamily struct {
	Name, ID string
	Groups   []dlGroup
}

// releaseExists reports whether a client's "latest release" link leads somewhere. ReleaseCheck nil
// (tests, a deployment without outbound access) offers every client as before.
func (s *Server) releaseExists(ctx context.Context, url string) bool {
	if url == "" || s.ReleaseCheck == nil {
		return true
	}
	return s.ReleaseCheck(ctx, url)
}

// downloadFamilies groups the clients by family and console in the shared order.
func (s *Server) downloadFamilies(ctx context.Context, stages map[string]string) []dlFamily {
	status := map[string]string{}
	for _, p := range platformsAt(stages) {
		status[p.Console] = p.Status
	}
	all := append(append([]download{}, emulators...), downloads...)
	var out []dlFamily
	add := func(fam string, g dlGroup) {
		if len(out) == 0 || out[len(out)-1].Name != fam {
			out = append(out, dlFamily{Name: fam, ID: strings.ToLower(fam)})
		}
		f := &out[len(out)-1]
		f.Groups = append(f.Groups, g)
	}
	for _, n := range netorder.All {
		for _, id := range n.Consoles {
			name := consoleNames[id]
			g := dlGroup{Console: name, Label: name, Status: status[name]}
			if l, ok := consoleLabels[name]; ok {
				g.Label = l
			}
			var real int
			for _, d := range all {
				if d.Console != name {
					continue
				}
				if d.URL != "" {
					if !s.releaseExists(ctx, d.URL) {
						continue
					}
					real++
				}
				g.Cards = append(g.Cards, dlCard{download: d, Label: g.Label})
			}
			// Nothing to download: no group, and a lone "not public yet" card does not make one.
			if real > 0 {
				add(n.Family, g)
			}
		}
	}
	// OpenPak's own tools and apps (including coming-soon placeholders).
	var oc []dlCard
	for _, d := range apps {
		if s.releaseExists(ctx, d.URL) {
			card := dlCard{download: d, Label: d.Console, ComingSoon: d.URL == ""}
			switch d.Name {
			case "OpenPak SD Tool":
				card.DescKey = "downloads.sdtool"
			case "OpenPak Companion":
				card.DescKey = "downloads.companion"
			case "OpenPak Community":
				card.DescKey = "downloads.communityapp"
			case "OpenPak Staff":
				card.DescKey = "downloads.staffapp"
				card.NoGuide = true
			}
			oc = append(oc, card)
		}
	}
	if len(oc) > 0 {
		add("OpenPak", dlGroup{Console: "", Label: "", Cards: oc})
	}
	// Community-built apps and emulators maintained outside OpenPak.
	if len(communityApps) > 0 {
		var cc []dlCard
		for _, c := range communityApps {
			label := c.Label
			if label == "" {
				label = c.Console
			}
			cc = append(cc, dlCard{
				download: c.download,
				Label:    label,
				Guide:    c.Guide,
				DescKey:  c.DescKey,
				Author:   c.Author,
			})
		}
		add("Community", dlGroup{Console: "", Label: "", Cards: cc})
	}
	return out
}

// GitHubReleaseCheck answers ReleaseCheck from the GitHub API, remembering each answer for half an
// hour so the page does not spend the API's anonymous allowance. A failed lookup keeps the last
// answer. On a cold start only offer projects with known published installers.
func GitHubReleaseCheck() func(ctx context.Context, url string) bool {
	return githubReleaseCheck(http.DefaultClient)
}

// publishedInstaller is the offline baseline from the player setup catalogue.
// A successful GitHub response always takes priority, including a 404.
func publishedInstaller(url string) bool {
	repo, ok := strings.CutPrefix(url, "https://github.com/openpak/")
	if !ok {
		return false
	}
	repo, ok = strings.CutSuffix(repo, "/releases/latest")
	if !ok {
		return false
	}
	switch repo {
	case "app", "sd-tool", "harbor", "quay", "marina", "3ds-patcher", "ds-patcher", "ps3-patcher", "switch-patcher", "wii-patcher", "wiiu-patcher":
		return true
	}
	return false
}

func githubReleaseCheck(client *http.Client) func(ctx context.Context, url string) bool {
	type entry struct {
		ok bool
		at time.Time
	}
	var mu sync.Mutex
	seen := map[string]entry{}
	return func(ctx context.Context, url string) bool {
		mu.Lock()
		e, have := seen[url]
		mu.Unlock()
		if have && time.Since(e.at) < 30*time.Minute {
			return e.ok
		}
		api := strings.Replace(url, "https://github.com/", "https://api.github.com/repos/", 1)
		ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, api, nil)
		if err != nil {
			return false
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		ok := e.ok
		if !have {
			ok = publishedInstaller(url)
		}
		resp, err := client.Do(req)
		if err == nil {
			resp.Body.Close()
			switch resp.StatusCode {
			case http.StatusOK:
				ok = true
			case http.StatusNotFound:
				ok = false
			}
		}
		mu.Lock()
		seen[url] = entry{ok, time.Now()}
		mu.Unlock()
		return ok
	}
}

func (s *Server) handleDownloads(w http.ResponseWriter, r *http.Request) {
	v := s.viewerOf(w, r)
	s.render(w, http.StatusOK, "downloads.html", struct {
		baseData
		Families []dlFamily
	}{s.data(r, v, i18n.T(i18n.FromRequest(r), "downloads.title")), s.downloadFamilies(r.Context(), s.consoleStages(r.Context()))})
}

// GuideURL keeps emulator instructions separate from the corresponding hardware guide,
// and honors explicit external project links on community-built cards.
func (d dlCard) GuideURL() string {
	if d.NoGuide {
		return ""
	}
	if d.Guide != "" {
		return d.Guide
	}
	const players = "https://docs.openpak.org/players/"
	if d.URL == sdToolReleases {
		return players + "setup/sd-tool/"
	}
	if d.Name == "OpenPak Community" {
		return CommunityURL
	}
	switch d.Kind {
	case "downloads.kind.app":
		return players + "app/"
	case "downloads.kind.emulator":
		return players + "setup/emulators/" + strings.ToLower(d.Name) + "/"
	case "downloads.kind.patch":
		for id, name := range consoleNames {
			if name == d.Console {
				return players + "setup/" + id + "/"
			}
		}
	}
	return players + "setup/"
}

// ExternalGuide reports whether the card links to an external project page rather than OpenPak docs.
func (d dlCard) ExternalGuide() bool { return d.Guide != "" }
