package pages

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// SwitchCatalog reads only the fixed listing endpoint. Only the public
// projection is cached or passed to templates.
type SwitchCatalog struct {
	endpoint, key string
	mu            sync.Mutex
	until         time.Time
	list          []shopApp
	err           error
}

func NewSwitchCatalog(base, key string) *SwitchCatalog {
	if base == "" || key == "" {
		return nil
	}
	return &SwitchCatalog{endpoint: strings.TrimRight(base, "/") + "/internal/store/titles", key: key}
}

type shopApp struct {
	Slug, Name, Version, Changes string
	Revised                      int64
}

var shopVersionNumber = regexp.MustCompile(`^[vV]?\d+(?:\.\d+){3}$`)

func shopVersion(label string) string {
	if len(label) <= 48 && shopVersionNumber.MatchString(label) {
		return label
	}
	return shopText(label)
}

var shopPrivate = regexp.MustCompile("(?i)" + `(?:[a-f0-9]{16}|https?://|www\.|[<>@]|(?:\d{1,3}\.){3}\d{1,3}|(?:secret|password|token|key)\s*[:=]|/(?:etc|home|var|srv|opt)/|\b(?:nex|npln|bcat|boss|datastore|playlog|nx-baas|switch-nexd|4tu|ryujinx|citron|cemu|dolphin|eden|dns_mitm|ssl_mitm|hle|lle)\b)`)

func shopText(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if shopPrivate.MatchString(s) || len(s) > 600 {
		return ""
	}
	return s
}

// Skip changelog preambles, version headings and configuration samples.
// Stop at the next release rather than attributing older changes to this one.
var releaseHeading = regexp.MustCompile(`(?i)^(?:version +)?v?\d+(?:\.\d+)+(?:[-+][\w.-]+)?(?:\s+[-(].*\d{4}.*)?$`)
var releaseNoise = regexp.MustCompile(`(?i)^(?:all notable changes|the format is based on|this project adheres to|full changelog|[\w.-]+\s*=|(?:added|fixed|changed|removed|changes|changelog|what.s new|what.s changed|release notes|bug fixes):?$)`)

func shopChanges(s string) string {
	version := false
	fence := ""
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if fence != "" {
			if strings.HasPrefix(line, fence) {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			fence = line[:3]
			continue
		}
		line = strings.TrimSpace(strings.ReplaceAll(line, "**", ""))
		if releaseHeading.MatchString(strings.Trim(line, "# []")) {
			if version {
				return ""
			}
			version = true
			continue
		}
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!") || strings.ContainsAny(line, "[]`") {
			continue
		}
		line = strings.TrimLeft(line, "- •*= ")
		if len(line) <= 3 || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "//") || releaseNoise.MatchString(line) || strings.HasSuffix(line, ":") {
			continue
		}
		if text := shopText(line); text != "" {
			return text
		}
	}
	return ""
}

func (c *SwitchCatalog) fetch(ctx context.Context) ([]shopApp, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Internal-Key", c.key)
	client := http.Client{Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, errors.New("store unavailable")
	}
	var data struct {
		Titles []struct {
			ID        string `json:"title_id"`
			Published bool
			Default   string `json:"default_lang"`
			Localized map[string]struct{ Name string }
			Label     string `json:"version_label"`
			Revised   int64  `json:"revised_at"`
			Changelog string
		}
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, 32<<20))
	if err != nil || len(raw) >= 32<<20 || json.Unmarshal(raw, &data) != nil || data.Titles == nil {
		return nil, errors.New("invalid catalog")
	}
	var list []shopApp
	for _, t := range data.Titles {
		id := strings.ToLower(strings.TrimSpace(t.ID))
		if !t.Published || id == "" {
			continue
		}
		name := shopText(t.Localized["en-US"].Name)
		if name == "" {
			name = shopText(t.Localized[t.Default].Name)
		}
		if name == "" {
			for _, lang := range slices.Sorted(maps.Keys(t.Localized)) {
				if name = shopText(t.Localized[lang].Name); name != "" {
					break
				}
			}
		}
		if name == "" || strings.EqualFold(name, id) {
			name = "Switch app"
		}
		list = append(list, shopApp{
			Slug:    fmt.Sprintf("%x", sha256.Sum256([]byte(id)))[:24],
			Name:    name,
			Version: shopVersion(t.Label),
			Changes: shopChanges(t.Changelog),
			Revised: t.Revised,
		})
	}
	slices.SortFunc(list, func(a, b shopApp) int {
		if a.Revised > b.Revised {
			return -1
		}
		if a.Revised < b.Revised {
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	return list, nil
}

func (c *SwitchCatalog) apps(ctx context.Context) ([]shopApp, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Now().After(c.until) {
		c.list, c.err = c.fetch(ctx)
		if ctx.Err() == nil {
			ttl := time.Minute
			if c.err != nil {
				ttl = 5 * time.Second
			}
			c.until = time.Now().Add(ttl)
		}
	}
	return c.list, c.err
}

func (s *Server) handleSwitchCatalog(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	q := r.URL.Query()
	search := strings.TrimSpace(q.Get("q"))
	slug := q.Get("app")
	if len(search) > 160 || len(slug) > 24 {
		http.Error(w, "Invalid search", 400)
		return
	}
	list, err := s.SwitchCatalog.apps(r.Context())
	if err != nil {
		http.Error(w, "The eShop catalogue is temporarily unavailable. Please try again shortly.", 503)
		return
	}
	var results []shopApp
	for _, app := range list {
		if slug != "" && app.Slug != slug {
			continue
		}
		if slug == "" && !strings.Contains(strings.ToLower(app.Name), strings.ToLower(search)) {
			continue
		}
		results = append(results, app)
	}
	title := "OpenPak eShop"
	if slug != "" {
		if len(results) != 1 {
			http.NotFound(w, r)
			return
		}
		title = results[0].Name + " · " + title
	}
	view := struct {
		baseData
		Apps              []shopApp
		Total             int
		Query, Prev, Next string
		Detail            bool
	}{baseData: s.data(r, s.viewerOf(w, r), title), Total: len(results), Query: search, Detail: slug != ""}
	const size = 24
	page, _ := strconv.Atoi(q.Get("page"))
	if page < 1 || page > (len(results)+size-1)/size {
		page = 1
	}
	link := func(i int) string { return "/eshop?q=" + url.QueryEscape(search) + "&page=" + strconv.Itoa(i) }
	if page > 1 {
		view.Prev = link(page - 1)
	}
	if page*size < len(results) {
		view.Next = link(page + 1)
	}
	view.Apps = results[(page-1)*size : min(page*size, len(results))]
	s.render(w, http.StatusOK, "eshop.html", view)
}
