package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/openpak/website/internal/pages"
)

// SwitchHomeEvent is one active live/weekend event mapped to a Switch title.
type SwitchHomeEvent struct {
	ID      string `json:"id"`
	TitleID string `json:"title_id"`
	Title   string `json:"title,omitempty"`
}

// SwitchShopVersion is one published OpenPak Switch eShop homebrew app's latest version.
type SwitchShopVersion struct {
	TitleID string `json:"title_id"`
	Version string `json:"ver"`
}

// switchHomeTitleRow is one compact entry in /api/v1/switch/home.
type switchHomeTitleRow struct {
	TitleID   string `json:"title_id"`
	Players   int    `json:"players"`
	Supported bool   `json:"supported,omitempty"`
	Event     bool   `json:"event,omitempty"`
	Update    bool   `json:"update,omitempty"`
	Version   string `json:"ver,omitempty"`
	PatchVer  uint32 `json:"patch_ver,omitempty"`
}

type switchHomeSnapshot struct {
	PlayersOnline int
	ByID          map[string]switchHomeTitleRow
	Events        []SwitchHomeEvent
	Body          []byte
}

func isHexTitleID16(s string) bool {
	if len(s) != 16 {
		return false
	}
	for i := 0; i < 16; i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

// SwitchEventKindTitleIDs maps Pakka live-event kinds to Switch 16-hex title IDs (lowercase).
var SwitchEventKindTitleIDs = map[string][]string{
	"s3_big_run":       {"0100c2500fc20000"},
	"s3_eggstra_work":  {"0100c2500fc20000"},
	"s3_challenge":     {"0100c2500fc20000"},
	"mk8d_cup":         {"0100152000022000"},
	"arms_party_crash": {"01009b500007c000"},
	"sv_tera_raid":     {"0100a3d008c5c000", "01008f6008c5e000"},
	"t99_maximus_cup":  {"01000b900d8b0000"},
}

func (s *Server) loadSwitchHomeSnapshot(ctx context.Context) (*switchHomeSnapshot, error) {
	if s.StatusCacheTTL > 0 {
		s.switchHomeMu.Lock()
		if s.switchHomeSnap != nil && time.Since(s.switchHomeAt) < s.StatusCacheTTL {
			snap := s.switchHomeSnap
			s.switchHomeMu.Unlock()
			return snap, nil
		}
		s.switchHomeMu.Unlock()

		s.switchHomeRefreshMu.Lock()
		defer s.switchHomeRefreshMu.Unlock()

		s.switchHomeMu.Lock()
		if s.switchHomeSnap != nil && time.Since(s.switchHomeAt) < s.StatusCacheTTL {
			snap := s.switchHomeSnap
			s.switchHomeMu.Unlock()
			return snap, nil
		}
		s.switchHomeMu.Unlock()
	}

	titles, networks, _, err := s.Invites.PlayerCounts(ctx)
	if err != nil {
		return nil, err
	}

	byID := map[string]*switchHomeTitleRow{}
	ensure := func(tid string) *switchHomeTitleRow {
		tid = strings.ToLower(strings.TrimSpace(tid))
		if !isHexTitleID16(tid) {
			return nil
		}
		if cur, ok := byID[tid]; ok {
			return cur
		}
		row := &switchHomeTitleRow{TitleID: tid}
		byID[tid] = row
		return row
	}

	// 1. Supported Switch titles from the catalogue.
	catalogue := pages.TitleCatalogue(ctx, s.DB)
	if reqs, rerr := s.DB.ListRequests(ctx, "title", ""); rerr == nil {
		for _, req := range reqs {
			if !strings.EqualFold(req.Console, "switch") {
				continue
			}
			if req.Status != "live" && req.Status != "beta" {
				continue
			}
			for _, id := range titleIDs(req) {
				if row := ensure(id); row != nil {
					row.Supported = true
				}
			}
		}
	}

	// 2. Live online Switch player counts.
	for _, t := range titles {
		if t.Namespace != "switch" || t.Players <= 0 {
			continue
		}
		if pages.CatalogueTitleName(catalogue, t.TitleID) == "" {
			continue
		}
		if row := ensure(t.TitleID); row != nil {
			row.Players += t.Players
			row.Supported = true
		}
	}

	// 3. Active Switch live events (optional hook; fail soft).
	events := make([]SwitchHomeEvent, 0)
	if s.SwitchHomeEvents != nil {
		if evs, eerr := s.SwitchHomeEvents(ctx); eerr == nil {
			for _, ev := range evs {
				tid := strings.ToLower(strings.TrimSpace(ev.TitleID))
				if !isHexTitleID16(tid) {
					continue
				}
				if row := ensure(tid); row != nil {
					row.Event = true
					row.Supported = true
				}
				events = append(events, SwitchHomeEvent{
					ID:      ev.ID,
					TitleID: tid,
					Title:   ev.Title,
				})
			}
		}
	}

	// 4. Published Switch eShop homebrew app versions (optional hook; fail soft).
	if s.SwitchHomeShopVersions != nil {
		if vers, verr := s.SwitchHomeShopVersions(ctx); verr == nil {
			for _, v := range vers {
				ver := strings.TrimPrefix(strings.TrimSpace(v.Version), "v")
				if ver == "" {
					continue
				}
				if row := ensure(v.TitleID); row != nil {
					row.Version = ver
				}
			}
		}
	}

	// 5. Latest retail Switch patch versions from titledb (optional hook; fail soft).
	if s.SwitchHomeTitleVersions != nil {
		if tvers, terr := s.SwitchHomeTitleVersions(ctx); terr == nil && len(tvers) > 0 {
			for tid, row := range byID {
				if pv := tvers[tid]; pv > 0 {
					row.PatchVer = pv
				}
			}
		}
	}

	flat := make(map[string]switchHomeTitleRow, len(byID))
	for tid, row := range byID {
		flat[tid] = *row
	}
	body := encodeSwitchHome(networks["switch"], flat, events)
	snap := &switchHomeSnapshot{
		PlayersOnline: networks["switch"],
		ByID:          flat,
		Events:        events,
		Body:          body,
	}
	if s.StatusCacheTTL > 0 {
		s.switchHomeMu.Lock()
		s.switchHomeSnap = snap
		s.switchHomeBody = body
		s.switchHomeAt = time.Now()
		s.switchHomeMu.Unlock()
	}
	return snap, nil
}

func encodeSwitchHome(playersOnline int, byID map[string]switchHomeTitleRow, events []SwitchHomeEvent) []byte {
	rows := make([]switchHomeTitleRow, 0, len(byID))
	for _, row := range byID {
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool {
		pi := switchHomePriority(rows[i])
		pj := switchHomePriority(rows[j])
		if pi != pj {
			return pi > pj
		}
		if rows[i].Players != rows[j].Players {
			return rows[i].Players > rows[j].Players
		}
		return rows[i].TitleID < rows[j].TitleID
	})
	if len(rows) > 250 {
		rows = rows[:250]
	}
	var buf bytes.Buffer
	_ = json.NewEncoder(&buf).Encode(map[string]any{
		"players_online": playersOnline,
		"titles":         rows,
		"events":         events,
	})
	return buf.Bytes()
}

// handleSwitchHome serves a compact, 30s-cached public snapshot for Switch HOME live tiles.
func (s *Server) handleSwitchHome(w http.ResponseWriter, r *http.Request) {
	snap, err := s.loadSwitchHomeSnapshot(r.Context())
	if err != nil {
		s.log.Error("switch/home: player counts", "err", err)
		writeError(w, http.StatusBadGateway, "counts unavailable")
		return
	}
	writeStatusBytes(w, snap.Body)
}

// handleSwitchHomePost accepts {"installed":{"<16hex>":<u32_version>,...}} and merges
// per-console retail game update availability (from titledb) into the cached Switch HOME snapshot.
func (s *Server) handleSwitchHomePost(w http.ResponseWriter, r *http.Request) {
	snap, err := s.loadSwitchHomeSnapshot(r.Context())
	if err != nil {
		s.log.Error("switch/home post: player counts", "err", err)
		writeError(w, http.StatusBadGateway, "counts unavailable")
		return
	}

	var req struct {
		Installed map[string]uint32 `json:"installed"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&req)
	}
	if len(req.Installed) == 0 || s.SwitchHomeTitleVersions == nil {
		writeStatusBytes(w, snap.Body)
		return
	}

	tvers, terr := s.SwitchHomeTitleVersions(r.Context())
	if terr != nil || len(tvers) == 0 {
		writeStatusBytes(w, snap.Body)
		return
	}

	merged := make(map[string]switchHomeTitleRow, len(snap.ByID)+16)
	for tid, row := range snap.ByID {
		merged[tid] = row
	}
	checked := 0
	for rawTID, installedVer := range req.Installed {
		if checked >= 256 {
			break
		}
		tid := strings.ToLower(strings.TrimSpace(rawTID))
		if !isHexTitleID16(tid) {
			continue
		}
		checked++
		latest := tvers[tid]
		if latest == 0 || installedVer >= latest {
			continue
		}
		row, ok := merged[tid]
		if !ok {
			row = switchHomeTitleRow{TitleID: tid}
		}
		row.Update = true
		row.PatchVer = latest
		merged[tid] = row
	}

	writeStatusBytes(w, encodeSwitchHome(snap.PlayersOnline, merged, snap.Events))
}

func switchHomePriority(r switchHomeTitleRow) int {
	score := 0
	if r.Event {
		score += 16
	}
	if r.Players > 0 {
		score += 8
	}
	if r.Update {
		score += 6
	}
	if r.Version != "" {
		score += 2
	}
	if r.Supported {
		score += 1
	}
	return score
}

// NewSwitchHomeTitleDBFetcher fetches and 24h-caches borntohonk/titledb versions.json
// (lowercase 16-hex base title ID -> highest u32 patch version) so retail Switch game
// update badges work without hosting any copyrighted files.
func NewSwitchHomeTitleDBFetcher(url string) func(context.Context) (map[string]uint32, error) {
	u := strings.TrimSpace(url)
	if u == "" {
		u = "https://raw.githubusercontent.com/borntohonk/titledb/master/versions.json"
	}
	hc := &http.Client{Timeout: 10 * time.Second}
	var (
		mu       sync.Mutex
		cached   map[string]uint32
		fetched  time.Time
		failedAt time.Time
	)
	return func(ctx context.Context) (map[string]uint32, error) {
		mu.Lock()
		if len(cached) > 0 && time.Since(fetched) < 24*time.Hour {
			out := cached
			mu.Unlock()
			return out, nil
		}
		if len(cached) == 0 && !failedAt.IsZero() && time.Since(failedAt) < 10*time.Minute {
			mu.Unlock()
			return nil, nil
		}
		mu.Unlock()

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		resp, err := hc.Do(req)
		if err != nil {
			mu.Lock()
			failedAt = time.Now()
			out := cached
			mu.Unlock()
			return out, nil
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			mu.Lock()
			failedAt = time.Now()
			out := cached
			mu.Unlock()
			return out, nil
		}
		var raw map[string]map[string]json.RawMessage
		if err := json.NewDecoder(io.LimitReader(resp.Body, 48<<20)).Decode(&raw); err != nil {
			mu.Lock()
			failedAt = time.Now()
			out := cached
			mu.Unlock()
			return out, nil
		}
		parsed := make(map[string]uint32, len(raw))
		for id, vers := range raw {
			tid := strings.ToLower(strings.TrimSpace(id))
			if !isHexTitleID16(tid) {
				continue
			}
			// Normalize update ID (base | 0x800) to its base application ID.
			if n, perr := strconv.ParseUint(tid, 16, 64); perr == nil && (n&0xfff) == 0x800 {
				tid = strings.ToLower(strconv.FormatUint(n&^0x800, 16))
				for len(tid) < 16 {
					tid = "0" + tid
				}
			}
			var best uint32
			for k := range vers {
				if v, perr := strconv.ParseUint(k, 10, 32); perr == nil && uint32(v) > best {
					best = uint32(v)
				}
			}
			if best > parsed[tid] {
				parsed[tid] = best
			}
		}
		if len(parsed) > 0 {
			mu.Lock()
			cached = parsed
			fetched = time.Now()
			failedAt = time.Time{}
			mu.Unlock()
			return parsed, nil
		}
		return cached, nil
	}
}

// SwitchSplatfestGameTitleIDs maps Pakka Splatfest game codes to Switch 16-hex title IDs.
var SwitchSplatfestGameTitleIDs = map[string][]string{
	"s2": {"01003bc0000a0000", "0100f8f0000a2000", "01003c700009c000"},
	"s3": {"0100c2500fc20000"},
}

func isSwitchEventActivePhase(phase string) bool {
	switch strings.ToLower(strings.TrimSpace(phase)) {
	case "active", "live", "open", "running", "in_progress":
		return true
	}
	return false
}

// NewSwitchHomeEventsFetcher polls Pakka's /v1/events/status and /v1/splatfest/status
// endpoints for active Switch live events and Splatfests.
// Returns nil when pakkaURL or pakkaKey is empty.
func NewSwitchHomeEventsFetcher(pakkaURL, pakkaKey string) func(context.Context) ([]SwitchHomeEvent, error) {
	base := strings.TrimRight(strings.TrimSpace(pakkaURL), "/")
	key := strings.TrimSpace(pakkaKey)
	if base == "" || key == "" {
		return nil
	}
	hc := &http.Client{Timeout: 5 * time.Second}
	return func(ctx context.Context) ([]SwitchHomeEvent, error) {
		out := make([]SwitchHomeEvent, 0)

		// 1. Live events & tournaments (/v1/events/status).
		if req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/events/status", nil); err == nil {
			req.Header.Set("X-Admin-Key", key)
			req.Header.Set("X-OpenPak-Actor", "website:switch-home")
			if resp, err := hc.Do(req); err == nil {
				func() {
					defer resp.Body.Close()
					if resp.StatusCode != http.StatusOK {
						return
					}
					var snap struct {
						Kinds map[string]struct {
							Label   string `json:"label"`
							Current *struct {
								ID    string `json:"id"`
								Title string `json:"title"`
								Phase string `json:"phase"`
							} `json:"current"`
						} `json:"kinds"`
					}
					if json.NewDecoder(io.LimitReader(resp.Body, 512<<10)).Decode(&snap) != nil {
						return
					}
					for kind, st := range snap.Kinds {
						if st.Current == nil || !isSwitchEventActivePhase(st.Current.Phase) {
							continue
						}
						tids := SwitchEventKindTitleIDs[kind]
						title := strings.TrimSpace(st.Current.Title)
						if title == "" {
							title = st.Label
						}
						for _, tid := range tids {
							out = append(out, SwitchHomeEvent{
								ID:      st.Current.ID,
								TitleID: tid,
								Title:   title,
							})
						}
					}
				}()
			}
		}

		// 2. Active Switch Splatfests (/v1/splatfest/status).
		if req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/splatfest/status", nil); err == nil {
			req.Header.Set("X-Admin-Key", key)
			req.Header.Set("X-OpenPak-Actor", "website:switch-home")
			if resp, err := hc.Do(req); err == nil {
				func() {
					defer resp.Body.Close()
					if resp.StatusCode != http.StatusOK {
						return
					}
					var snap struct {
						Games map[string]struct {
							Label   string `json:"label"`
							Current *struct {
								ID    string `json:"id"`
								Title string `json:"title"`
								Phase string `json:"phase"`
							} `json:"current"`
						} `json:"games"`
					}
					if json.NewDecoder(io.LimitReader(resp.Body, 512<<10)).Decode(&snap) != nil {
						return
					}
					for game, st := range snap.Games {
						if st.Current == nil || !isSwitchEventActivePhase(st.Current.Phase) {
							continue
						}
						tids := SwitchSplatfestGameTitleIDs[game]
						title := strings.TrimSpace(st.Current.Title)
						if title == "" {
							title = st.Label
						}
						for _, tid := range tids {
							out = append(out, SwitchHomeEvent{
								ID:      "sf-" + game + "-" + st.Current.ID,
								TitleID: tid,
								Title:   title,
							})
						}
					}
				}()
			}
		}

		return out, nil
	}
}

// NewSwitchHomeShopVersionsFetcher collects latest published Switch homebrew app versions from
// shop-core (if configured) and GitHub release metadata for openpak/switch-patcher.
func NewSwitchHomeShopVersionsFetcher(shopCoreURL, shopCoreKey string, updates *ClientUpdates) func(context.Context) ([]SwitchShopVersion, error) {
	base := strings.TrimRight(strings.TrimSpace(shopCoreURL), "/")
	key := strings.TrimSpace(shopCoreKey)
	hc := &http.Client{Timeout: 5 * time.Second}
	return func(ctx context.Context) ([]SwitchShopVersion, error) {
		byID := map[string]string{}
		if base != "" {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/shop/switch/titles", nil)
			if err == nil {
				if key != "" {
					req.Header.Set("Authorization", "Bearer "+key)
				}
				if resp, err := hc.Do(req); err == nil {
					defer resp.Body.Close()
					if resp.StatusCode == http.StatusOK {
						var items []struct {
							TitleID   string `json:"title_id"`
							ID        string `json:"id"`
							Version   string `json:"latest_version"`
							VerAlt    string `json:"version"`
							Published bool   `json:"published"`
						}
						if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&items) == nil {
							for _, it := range items {
								tid := strings.ToLower(strings.TrimSpace(it.TitleID))
								if tid == "" {
									tid = strings.ToLower(strings.TrimSpace(it.ID))
								}
								ver := strings.TrimPrefix(strings.TrimSpace(it.Version), "v")
								if ver == "" {
									ver = strings.TrimPrefix(strings.TrimSpace(it.VerAlt), "v")
								}
								if isHexTitleID16(tid) && ver != "" {
									byID[tid] = ver
								}
							}
						}
					}
				}
			}
		}
		if updates != nil {
			if rel, err := updates.release(ctx, "openpak/switch-patcher"); err == nil && rel != nil {
				if ver := strings.TrimPrefix(strings.TrimSpace(rel.tag), "v"); ver != "" {
					byID["01fe000000000000"] = ver
				}
			}
		}
		out := make([]SwitchShopVersion, 0, len(byID))
		for tid, ver := range byID {
			out = append(out, SwitchShopVersion{TitleID: tid, Version: ver})
		}
		sort.Slice(out, func(i, j int) bool { return out[i].TitleID < out[j].TitleID })
		return out, nil
	}
}
