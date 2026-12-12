// Command openpak-discord-titles keeps per-console Discord Forum channels
// synchronized with the OpenPak titles catalog (https://openpak.org/api/v1/titles)
// using incoming webhooks only (no Discord bot or Gateway connection).
//
// Each active title (live, beta, alpha) becomes one Forum post in its console's
// channel. Subsequent runs edit only posts whose rendered embed changed and
// persist state after every Discord write so backfills resume cleanly.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	defaultTitlesURL = "https://openpak.org/api/v1/titles"
	defaultSiteURL   = "https://openpak.org"

	colorLive  = 0x34d399 // green
	colorBeta  = 0xfbbf24 // amber
	colorAlpha = 0xf97316 // orange
	colorMuted = 0x64748b // slate (for previously synced titles no longer active)

	maxThreadNameRunes = 100
	maxDescRunes       = 2000
	maxRetries         = 5
)

var defaultStatuses = []string{"live", "beta", "alpha"}

// Config describes the per-console Discord Forum webhooks and optional tag IDs.
type Config struct {
	TitlesURL string                   `json:"titles_url,omitempty"`
	SiteURL   string                   `json:"site_url,omitempty"`
	Statuses  []string                 `json:"statuses,omitempty"`
	Consoles  map[string]ConsoleConfig `json:"consoles"`
}

// ConsoleConfig holds the webhook URL and optional status -> Forum tag ID map
// for one console's Forum channel.
type ConsoleConfig struct {
	WebhookURL string            `json:"webhook_url"`
	Tags       map[string]string `json:"tags,omitempty"`
}

// Title is one entry from /api/v1/titles.
type Title struct {
	ID          int               `json:"id"`
	Name        string            `json:"name"`
	Console     string            `json:"console"`
	Category    string            `json:"category"`
	Status      string            `json:"status"`
	Notes       string            `json:"notes"`
	ArtURL      string            `json:"art_url"`
	TitleID     string            `json:"title_id"`
	TitleIDs    []string          `json:"title_ids"`
	Playability map[string]string `json:"playability"`
	Requestable bool              `json:"requestable"`
}

// PostRecord stores the Discord thread/message IDs and last rendered signature
// for a single title ID.
type PostRecord struct {
	Console   string    `json:"console"`
	Name      string    `json:"name"`
	ThreadID  string    `json:"thread_id"`
	MessageID string    `json:"message_id"`
	Signature string    `json:"signature"`
	UpdatedAt time.Time `json:"updated_at"`
}

// State persists created Forum posts keyed by title ID string.
type State struct {
	Posts map[string]PostRecord `json:"posts"`
}

func loadConfig(path string) (Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	var cfg Config
	if err := json.Unmarshal(b, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse config %s: %w", path, err)
	}
	if cfg.TitlesURL == "" {
		cfg.TitlesURL = defaultTitlesURL
	}
	if cfg.SiteURL == "" {
		cfg.SiteURL = defaultSiteURL
	}
	cfg.SiteURL = strings.TrimRight(cfg.SiteURL, "/")
	if len(cfg.Statuses) == 0 {
		cfg.Statuses = append([]string(nil), defaultStatuses...)
	}
	return cfg, nil
}

func loadState(path string) (*State, error) {
	st := &State{Posts: map[string]PostRecord{}}
	if path == "" {
		return st, nil
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, st); err != nil {
		return nil, fmt.Errorf("parse state %s: %w", path, err)
	}
	if st.Posts == nil {
		st.Posts = map[string]PostRecord{}
	}
	return st, nil
}

func saveState(path string, st *State) error {
	if path == "" {
		return nil
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

type discordCreatePayload struct {
	ThreadName  string         `json:"thread_name"`
	AppliedTags []string       `json:"applied_tags,omitempty"`
	Embeds      []discordEmbed `json:"embeds"`
}

type discordEditPayload struct {
	Embeds []discordEmbed `json:"embeds"`
}

type discordEmbed struct {
	Title       string         `json:"title"`
	Description string         `json:"description,omitempty"`
	URL         string         `json:"url,omitempty"`
	Color       int            `json:"color"`
	Image       *discordImage  `json:"image,omitempty"`
	Fields      []discordField `json:"fields,omitempty"`
	Footer      *discordFooter `json:"footer,omitempty"`
}

type discordImage struct {
	URL string `json:"url"`
}

type discordField struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Inline bool   `json:"inline,omitempty"`
}

type discordFooter struct {
	Text string `json:"text"`
}

func statusMeta(status string) (emoji, label string, color int) {
	switch strings.ToLower(status) {
	case "live":
		return "🟢", "Live", colorLive
	case "beta":
		return "🟡", "Beta", colorBeta
	case "alpha":
		return "🟠", "Alpha", colorAlpha
	default:
		if status == "" {
			return "⚪", "Inactive", colorMuted
		}
		return "⚪", strings.ToUpper(status[:1]) + status[1:], colorMuted
	}
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	if max <= 1 {
		return string(r[:max])
	}
	return string(r[:max-1]) + "…"
}

func resolveArtURL(siteURL, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "https://") || strings.HasPrefix(raw, "http://") {
		return raw
	}
	if !strings.HasPrefix(raw, "/") {
		raw = "/" + raw
	}
	return strings.TrimRight(siteURL, "/") + raw
}

func formatTitleIDs(t Title) string {
	ids := t.TitleIDs
	if len(ids) == 0 && t.TitleID != "" {
		ids = []string{t.TitleID}
	}
	if len(ids) == 0 {
		return ""
	}
	const limit = 8
	extra := 0
	if len(ids) > limit {
		extra = len(ids) - limit
		ids = ids[:limit]
	}
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id != "" {
			parts = append(parts, "`"+id+"`")
		}
	}
	if len(parts) == 0 {
		return ""
	}
	out := strings.Join(parts, " ")
	if extra > 0 {
		out += fmt.Sprintf(" (+%d more)", extra)
	}
	return out
}

// playabilityTargets mirrors internal/pages/titles.go: only real hardware and
// Harbor (OpenPak's Switch emulator). Retired emulators like Ryujinx/Eden/Citron
// are never displayed.
var playabilityTargets = map[string][]string{
	"Switch":        {"Switch", "Harbor"},
	"Wii U":         {"Wii U"},
	"3DS":           {"3DS"},
	"Wii":           {"Wii", "Wii U"},
	"DS":            {"DS", "3DS"},
	"Xbox":          {"Xbox", "Xbox 360"},
	"Xbox 360":      {"Xbox 360", "Xbox One"},
	"PS2":           {"PS2"},
	"PS3":           {"PS3"},
	"PlayStation 3": {"PS3"},
	"PSP":           {"PSP"},
	"Vita":          {"Vita"},
}

func formatPlayability(console string, m map[string]string) string {
	targets, ok := playabilityTargets[console]
	if !ok {
		if console == "" {
			return ""
		}
		targets = []string{console}
	}
	byLower := make(map[string]string, len(m))
	for k, v := range m {
		if val := strings.TrimSpace(v); val != "" {
			byLower[strings.ToLower(strings.TrimSpace(k))] = val
		}
	}
	parts := make([]string, 0, len(targets))
	for _, client := range targets {
		status := byLower[strings.ToLower(client)]
		if status == "" {
			status = "unknown"
		}
		parts = append(parts, fmt.Sprintf("%s: %s", client, status))
	}
	return strings.Join(parts, " · ")
}

func buildTitleEmbed(t Title, siteURL string) (discordEmbed, string) {
	emoji, label, color := statusMeta(t.Status)
	fields := []discordField{
		{Name: "Status", Value: emoji + " " + label, Inline: true},
		{Name: "Console", Value: t.Console, Inline: true},
	}
	if cat := strings.TrimSpace(t.Category); cat != "" {
		fields = append(fields, discordField{Name: "Category", Value: truncateRunes(cat, 256), Inline: true})
	}
	if play := formatPlayability(t.Console, t.Playability); play != "" {
		fields = append(fields, discordField{Name: "Playability", Value: truncateRunes(play, 1024), Inline: false})
	}
	if ids := formatTitleIDs(t); ids != "" {
		fields = append(fields, discordField{Name: "Title IDs", Value: truncateRunes(ids, 1024), Inline: false})
	}

	titlesPage := strings.TrimRight(siteURL, "/") + "/titles"
	footerText := "OpenPak Titles"
	if u, err := url.Parse(titlesPage); err == nil && u.Host != "" {
		footerText += " · " + u.Host + "/titles"
	}

	embed := discordEmbed{
		Title:       truncateRunes(t.Name, 256),
		Description: truncateRunes(strings.TrimSpace(t.Notes), maxDescRunes),
		URL:         titlesPage,
		Color:       color,
		Fields:      fields,
		Footer:      &discordFooter{Text: footerText},
	}
	if art := resolveArtURL(siteURL, t.ArtURL); art != "" {
		embed.Image = &discordImage{URL: art}
	}

	raw, _ := json.Marshal(embed)
	sum := sha256.Sum256(raw)
	return embed, hex.EncodeToString(sum[:])
}

type syncer struct {
	cfg        Config
	statePath  string
	state      *State
	client     *http.Client
	dryRun     bool
	onlyCon    string
	createPace time.Duration
	now        func() time.Time
	sleep      func(context.Context, time.Duration) error
}

func defaultSleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (s *syncer) fetchTitles(ctx context.Context) ([]Title, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.cfg.TitlesURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch titles: %s", resp.Status)
	}
	var out struct {
		Titles []Title `json:"titles"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("decode titles: %w", err)
	}
	return out.Titles, nil
}

type syncStats struct {
	Created   int
	Updated   int
	Unchanged int
	Skipped   int
	Errors    int
}

func (s *syncer) syncOnce(ctx context.Context) (syncStats, error) {
	titles, err := s.fetchTitles(ctx)
	if err != nil {
		return syncStats{}, err
	}
	allowed := map[string]bool{}
	for _, st := range s.cfg.Statuses {
		allowed[strings.ToLower(strings.TrimSpace(st))] = true
	}

	// Sort deterministically: console, then live -> beta -> alpha, then name.
	// Forum channels show newest posts first, so during initial backfill creating
	// reverse-alphabetically or alphabetical is predictable; alphabetical is easy to follow in logs.
	rank := map[string]int{"live": 0, "beta": 1, "alpha": 2}
	sort.SliceStable(titles, func(i, j int) bool {
		if titles[i].Console != titles[j].Console {
			return titles[i].Console < titles[j].Console
		}
		ri, rj := rank[strings.ToLower(titles[i].Status)], rank[strings.ToLower(titles[j].Status)]
		if ri != rj {
			return ri < rj
		}
		if titles[i].Name != titles[j].Name {
			return strings.ToLower(titles[i].Name) < strings.ToLower(titles[j].Name)
		}
		return titles[i].ID < titles[j].ID
	})

	byID := make(map[string]Title, len(titles))
	for _, t := range titles {
		byID[strconv.Itoa(t.ID)] = t
	}

	var stats syncStats
	for _, t := range titles {
		if ctx.Err() != nil {
			return stats, ctx.Err()
		}
		if s.onlyCon != "" && !strings.EqualFold(t.Console, s.onlyCon) {
			continue
		}
		cc, configured := s.cfg.Consoles[t.Console]
		if !configured || strings.TrimSpace(cc.WebhookURL) == "" {
			stats.Skipped++
			continue
		}
		key := strconv.Itoa(t.ID)
		rec, exists := s.state.Posts[key]
		active := allowed[strings.ToLower(t.Status)]
		if !active {
			if !exists {
				stats.Skipped++
				continue
			}
			// Previously synced title is no longer in the active statuses:
			// update its existing Forum post honestly instead of leaving stale info.
		}

		embed, sig := buildTitleEmbed(t, s.cfg.SiteURL)
		if exists && rec.Console == t.Console && rec.Signature == sig {
			stats.Unchanged++
			continue
		}

		if s.dryRun {
			if exists && rec.Console == t.Console {
				log.Printf("[dry-run] update %s: %s (%s)", t.Console, t.Name, t.Status)
				stats.Updated++
			} else {
				log.Printf("[dry-run] create %s: %s (%s)", t.Console, t.Name, t.Status)
				stats.Created++
			}
			continue
		}

		if exists && rec.Console == t.Console && rec.ThreadID != "" && rec.MessageID != "" {
			notFound, err := s.patchForumPost(ctx, cc.WebhookURL, rec.ThreadID, rec.MessageID, embed)
			if err == nil {
				rec.Name = t.Name
				rec.Signature = sig
				rec.UpdatedAt = s.now().UTC()
				s.state.Posts[key] = rec
				if saveErr := saveState(s.statePath, s.state); saveErr != nil {
					log.Printf("titlesync: save state: %v", saveErr)
				}
				stats.Updated++
				log.Printf("titlesync: updated %s — %s (%s)", t.Console, t.Name, t.Status)
				continue
			}
			if !notFound {
				stats.Errors++
				log.Printf("titlesync: update %s — %s: %v", t.Console, t.Name, err)
				continue
			}
			// Deleted in Discord: fall through and recreate if still active.
			if !active {
				delete(s.state.Posts, key)
				_ = saveState(s.statePath, s.state)
				continue
			}
			log.Printf("titlesync: post for %s — %s missing in Discord; recreating", t.Console, t.Name)
		}

		var tags []string
		if tagID := strings.TrimSpace(cc.Tags[strings.ToLower(t.Status)]); tagID != "" {
			tags = []string{tagID}
		}
		threadID, msgID, err := s.createForumPost(ctx, cc.WebhookURL, t.Name, tags, embed)
		if err != nil {
			stats.Errors++
			log.Printf("titlesync: create %s — %s: %v", t.Console, t.Name, err)
			continue
		}
		s.state.Posts[key] = PostRecord{
			Console:   t.Console,
			Name:      t.Name,
			ThreadID:  threadID,
			MessageID: msgID,
			Signature: sig,
			UpdatedAt: s.now().UTC(),
		}
		if saveErr := saveState(s.statePath, s.state); saveErr != nil {
			log.Printf("titlesync: save state: %v", saveErr)
		}
		stats.Created++
		log.Printf("titlesync: created %s — %s (%s) [thread %s]", t.Console, t.Name, t.Status, threadID)
		if err := s.sleep(ctx, s.createPace); err != nil {
			return stats, err
		}
	}

	// Note: titles removed completely from /api/v1/titles remain in state until manually pruned.
	_ = byID
	return stats, nil
}

func redactWebhook(err error, webhookURL string) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if webhookURL != "" {
		msg = strings.ReplaceAll(msg, webhookURL, "<discord-webhook>")
		if u, parseErr := url.Parse(webhookURL); parseErr == nil && u.Path != "" {
			msg = strings.ReplaceAll(msg, strings.TrimRight(u.Path, "/"), "/api/webhooks/<redacted>")
		}
	}
	return msg
}

func parseRetryAfter(resp *http.Response, body []byte) time.Duration {
	if h := strings.TrimSpace(resp.Header.Get("Retry-After")); h != "" {
		if secs, err := strconv.ParseFloat(h, 64); err == nil && secs > 0 {
			return time.Duration(secs*float64(time.Second)) + 500*time.Millisecond
		}
	}
	var rl struct {
		RetryAfter float64 `json:"retry_after"`
	}
	if json.Unmarshal(body, &rl) == nil && rl.RetryAfter > 0 {
		return time.Duration(rl.RetryAfter*float64(time.Second)) + 500*time.Millisecond
	}
	return 10 * time.Second
}

func rateLimitPause(resp *http.Response) time.Duration {
	rem := strings.TrimSpace(resp.Header.Get("X-RateLimit-Remaining"))
	resetAfter := strings.TrimSpace(resp.Header.Get("X-RateLimit-Reset-After"))
	if rem == "0" && resetAfter != "" {
		if secs, err := strconv.ParseFloat(resetAfter, 64); err == nil && secs > 0 {
			return time.Duration(secs*float64(time.Second)) + 250*time.Millisecond
		}
	}
	return 0
}

func (s *syncer) doWebhookJSON(ctx context.Context, method, targetURL, webhookURL string, payload any) (int, []byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return 0, nil, err
	}
	for attempt := 0; attempt <= maxRetries; attempt++ {
		req, err := http.NewRequestWithContext(ctx, method, targetURL, bytes.NewReader(body))
		if err != nil {
			return 0, nil, errors.New(redactWebhook(err, webhookURL))
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := s.client.Do(req)
		if err != nil {
			return 0, nil, errors.New(redactWebhook(err, webhookURL))
		}
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
		resp.Body.Close()

		if resp.StatusCode == http.StatusTooManyRequests {
			wait := parseRetryAfter(resp, respBody)
			if attempt == maxRetries {
				return resp.StatusCode, respBody, fmt.Errorf("discord rate limited after %d retries", maxRetries)
			}
			log.Printf("titlesync: rate limited; waiting %s", wait.Round(time.Second))
			if err := s.sleep(ctx, wait); err != nil {
				return resp.StatusCode, respBody, err
			}
			continue
		}
		if pause := rateLimitPause(resp); pause > 0 {
			if err := s.sleep(ctx, pause); err != nil {
				return resp.StatusCode, respBody, err
			}
		}
		return resp.StatusCode, respBody, nil
	}
	return 0, nil, errors.New("unreachable")
}

func (s *syncer) createForumPost(ctx context.Context, webhookURL, title string, tags []string, embed discordEmbed) (threadID, messageID string, err error) {
	u, err := url.Parse(strings.TrimSpace(webhookURL))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", "", errors.New("invalid webhook URL")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	q := u.Query()
	q.Set("wait", "true")
	u.RawQuery = q.Encode()

	payload := discordCreatePayload{
		ThreadName:  truncateRunes(title, maxThreadNameRunes),
		AppliedTags: tags,
		Embeds:      []discordEmbed{embed},
	}
	status, body, err := s.doWebhookJSON(ctx, http.MethodPost, u.String(), webhookURL, payload)
	if err != nil {
		return "", "", err
	}
	if status < 200 || status >= 300 {
		snippet := strings.TrimSpace(string(body))
		if len(snippet) > 300 {
			snippet = snippet[:300]
		}
		return "", "", fmt.Errorf("discord post %d: %s", status, snippet)
	}
	var out struct {
		ID        string `json:"id"`
		ChannelID string `json:"channel_id"`
	}
	if err := json.Unmarshal(body, &out); err != nil || out.ID == "" {
		return "", "", errors.New("discord post: missing message id in response")
	}
	tid := out.ChannelID
	if tid == "" {
		tid = out.ID
	}
	return tid, out.ID, nil
}

func (s *syncer) patchForumPost(ctx context.Context, webhookURL, threadID, messageID string, embed discordEmbed) (notFound bool, err error) {
	u, err := url.Parse(strings.TrimSpace(webhookURL))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return false, errors.New("invalid webhook URL")
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/messages/" + url.PathEscape(messageID)
	q := u.Query()
	q.Set("thread_id", threadID)
	u.RawQuery = q.Encode()

	status, body, err := s.doWebhookJSON(ctx, http.MethodPatch, u.String(), webhookURL, discordEditPayload{Embeds: []discordEmbed{embed}})
	if err != nil {
		return false, err
	}
	if status == http.StatusNotFound {
		return true, fmt.Errorf("discord patch 404")
	}
	if status < 200 || status >= 300 {
		snippet := strings.TrimSpace(string(body))
		if len(snippet) > 300 {
			snippet = snippet[:300]
		}
		return false, fmt.Errorf("discord patch %d: %s", status, snippet)
	}
	return false, nil
}

func main() {
	var (
		configPath = flag.String("config", "", "path to JSON config file (required)")
		statePath  = flag.String("state", "", "path to JSON state file (defaults to $STATE_DIRECTORY/state.json)")
		interval   = flag.Duration("interval", 0, "repeat sync on this interval (0 = run once and exit)")
		pace       = flag.Duration("pace", 1200*time.Millisecond, "delay between creating new Forum posts")
		console    = flag.String("console", "", "sync only this console name (optional)")
		dryRun     = flag.Bool("dry-run", false, "log planned creates/updates without calling Discord")
	)
	flag.Parse()

	if *configPath == "" {
		*configPath = strings.TrimSpace(os.Getenv("TITLES_DISCORD_CONFIG"))
	}
	if *configPath == "" {
		log.Fatal("titlesync: -config (or TITLES_DISCORD_CONFIG) is required")
	}
	if *statePath == "" {
		*statePath = strings.TrimSpace(os.Getenv("TITLES_DISCORD_STATE"))
		if *statePath == "" {
			if dir := strings.TrimSpace(os.Getenv("STATE_DIRECTORY")); dir != "" {
				*statePath = filepath.Join(dir, "state.json")
			}
		}
	}

	cfg, err := loadConfig(*configPath)
	if err != nil {
		log.Fatalf("titlesync: load config: %v", err)
	}
	st, err := loadState(*statePath)
	if err != nil {
		log.Fatalf("titlesync: load state: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	s := &syncer{
		cfg:        cfg,
		statePath:  *statePath,
		state:      st,
		client:     &http.Client{Timeout: 30 * time.Second},
		dryRun:     *dryRun,
		onlyCon:    strings.TrimSpace(*console),
		createPace: *pace,
		now:        time.Now,
		sleep:      defaultSleep,
	}

	run := func() error {
		stats, err := s.syncOnce(ctx)
		if err != nil {
			return err
		}
		log.Printf("titlesync: done (created=%d updated=%d unchanged=%d skipped=%d errors=%d)",
			stats.Created, stats.Updated, stats.Unchanged, stats.Skipped, stats.Errors)
		if stats.Errors > 0 {
			return fmt.Errorf("%d Discord sync errors", stats.Errors)
		}
		return nil
	}

	if *interval <= 0 {
		if err := run(); err != nil {
			log.Fatalf("titlesync: %v", err)
		}
		return
	}

	if err := run(); err != nil && ctx.Err() == nil {
		log.Printf("titlesync: %v", err)
	}
	ticker := time.NewTicker(*interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := run(); err != nil && ctx.Err() == nil {
				log.Printf("titlesync: %v", err)
			}
		}
	}
}
