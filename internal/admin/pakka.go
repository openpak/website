package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/openpak/website/internal/i18n"
)

// The Pakka approval queue (/admin/pakka). Pakka is the publisher and the official OpenVerse account.
// Templated factual posts publish by themselves; anything the model wrote waits here for a staff
// member to publish it as it is, edit it first, or reject it with a reason. Pakka owns the queue, the
// scopes, the kill switch and the audit log (its docs/publisher.md); this page is a front for its
// publisher admin API (PAKKA_URL + PAKKA_PUBLISH_ADMIN_KEY) and adds nothing of its own to publish with.

// PakkaAPI is Pakka's publisher admin API; nil hides the section.
type PakkaAPI struct {
	URL, Key string
	HTTP     *http.Client
}

// NewPakkaAPI returns nil when PAKKA_URL or the publisher admin key is unset.
func NewPakkaAPI(baseURL, key string) *PakkaAPI {
	if baseURL == "" || key == "" {
		return nil
	}
	return &PakkaAPI{URL: strings.TrimRight(baseURL, "/"), Key: key, HTTP: &http.Client{Timeout: 60 * time.Second}}
}

type pakkaAction struct {
	Bulletin    string `json:"bulletin,omitempty"`
	Revision    int    `json:"revision,omitempty"`
	Tool        string `json:"tool"`
	Category    string `json:"category"`
	Body        string `json:"body"`
	Template    string `json:"template"`
	Title       string `json:"title"`
	Description string `json:"description"`
	ImageURL    string `json:"image_url"`
	Discuss     bool   `json:"discuss"`
	SendAsNews  bool   `json:"send_as_news"`
	Community   struct {
		ID      string `json:"id"`
		TitleID string `json:"title_id"`
		Name    string `json:"name"`
	} `json:"community"`
	Channels        []string                  `json:"channels"`
	Splatfest       *pakkaSplatfestPlan       `json:"splatfest,omitempty"`
	SplatfestReward *pakkaSplatfestRewardPlan `json:"splatfest_reward,omitempty"`
	LiveEvent       *pakkaEventPlan           `json:"live_event,omitempty"`
	LiveEventReward *pakkaEventRewardPlan     `json:"live_event_reward,omitempty"`
}

type pakkaEventPlan struct {
	Kind    string          `json:"kind"`
	ID      string          `json:"id,omitempty"`
	Title   string          `json:"title,omitempty"`
	Payload json.RawMessage `json:"payload"`
}

type pakkaEventRewardPlan struct {
	Kind       string `json:"kind"`
	EventID    string `json:"event_id"`
	Season     int    `json:"season,omitempty"`
	ItemID     string `json:"item_id"`
	RewardKind string `json:"reward_kind,omitempty"`
	Reason     string `json:"reason"`
	MinMatches int    `json:"min_matches,omitempty"`
	WinnerOnly bool   `json:"winner_only,omitempty"`
	Team       string `json:"team,omitempty"`
}

type pakkaSplatfestPlan struct {
	Game             string       `json:"game"`
	ID               string       `json:"id"`
	Title            string       `json:"title,omitempty"`
	Teams            []string     `json:"teams"`
	Colors           [][4]float32 `json:"colors,omitempty"`
	SpecialStage     *int         `json:"special_stage,omitempty"`
	Stages           []int        `json:"stages,omitempty"`
	Regions          []string     `json:"regions,omitempty"`
	GameData         string       `json:"game_data,omitempty"`
	GameDataRevision string       `json:"game_data_revision,omitempty"`
	Announce         time.Time    `json:"announce"`
	Start            time.Time    `json:"start"`
	Mid              *time.Time   `json:"mid,omitempty"`
	End              time.Time    `json:"end"`
	Result           *time.Time   `json:"result,omitempty"`
	Close            *time.Time   `json:"close,omitempty"`
}

type pakkaSplatfestRewardPlan struct {
	Game       string `json:"game"`
	FestID     string `json:"fest_id"`
	ItemID     string `json:"item_id"`
	Kind       string `json:"kind,omitempty"`
	Reason     string `json:"reason"`
	MinMatches int    `json:"min_matches,omitempty"`
	WinnerOnly bool   `json:"winner_only,omitempty"`
	Team       string `json:"team,omitempty"`
}

type pakkaSplatfestRewardPreview struct {
	OK                bool                     `json:"ok"`
	Game              string                   `json:"game"`
	FestID            string                   `json:"fest_id"`
	FestTitle         string                   `json:"fest_title,omitempty"`
	ItemID            string                   `json:"item_id"`
	Kind              string                   `json:"kind"`
	Reason            string                   `json:"reason"`
	MinMatches        int                      `json:"min_matches"`
	WinnerOnly        bool                     `json:"winner_only,omitempty"`
	Team              string                   `json:"team,omitempty"`
	WinningTeam       string                   `json:"winning_team,omitempty"`
	TotalParticipants int                      `json:"total_participants"`
	EligibleCount     int                      `json:"eligible_count"`
	UnlinkedCount     int                      `json:"unlinked_count"`
	CanGrant          bool                     `json:"can_grant"`
	Note              string                   `json:"note,omitempty"`
	Plan              pakkaSplatfestRewardPlan `json:"plan"`
}

type pakkaSplatfestRewardProposeResp struct {
	Mode    string                      `json:"mode"`
	DraftID string                      `json:"draft_id"`
	Preview pakkaSplatfestRewardPreview `json:"preview"`
}

type pakkaSplatfestTeam struct {
	Index        int     `json:"index"`
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Participants int     `json:"participants"`
	Matches      int     `json:"matches,omitempty"`
	Wins         int     `json:"wins,omitempty"`
	Score        uint64  `json:"score,omitempty"`
	WinPercent   float64 `json:"win_percent,omitempty"`
}

type pakkaSplatfestFest struct {
	Game              string               `json:"game"`
	ID                string               `json:"id"`
	Title             string               `json:"title"`
	Phase             string               `json:"phase"`
	Announce          *time.Time           `json:"announce,omitempty"`
	Start             *time.Time           `json:"start,omitempty"`
	Mid               *time.Time           `json:"mid,omitempty"`
	End               *time.Time           `json:"end,omitempty"`
	Result            *time.Time           `json:"result,omitempty"`
	Close             *time.Time           `json:"close,omitempty"`
	Stages            []int                `json:"stages,omitempty"`
	Regions           []string             `json:"regions,omitempty"`
	GameData          string               `json:"game_data,omitempty"`
	GameDataRevision  string               `json:"game_data_revision,omitempty"`
	Teams             []pakkaSplatfestTeam `json:"teams,omitempty"`
	TotalMatches      int                  `json:"total_matches,omitempty"`
	TotalParticipants int                  `json:"total_participants,omitempty"`
	LeaderIndex       *int                 `json:"leader_index,omitempty"`
	LeaderName        string               `json:"leader_name,omitempty"`
}

type pakkaSplatfestGame struct {
	Game                string               `json:"game"`
	Label               string               `json:"label"`
	Configured          bool                 `json:"configured"`
	Reachable           bool                 `json:"reachable"`
	CanPublish          bool                 `json:"can_publish"`
	CanReadParticipants bool                 `json:"can_read_participants"`
	PublishNote         string               `json:"publish_note,omitempty"`
	Error               string               `json:"error,omitempty"`
	Current             *pakkaSplatfestFest  `json:"current,omitempty"`
	Fests               []pakkaSplatfestFest `json:"fests"`
}

type pakkaSplatfestSnapshot struct {
	CheckedAt       time.Time                     `json:"checked_at"`
	CanGrantRewards bool                          `json:"can_grant_rewards"`
	Games           map[string]pakkaSplatfestGame `json:"games"`
}

type pakkaSplatfestDryRun struct {
	OK      bool               `json:"ok"`
	Game    string             `json:"game"`
	ID      string             `json:"id"`
	Message string             `json:"message"`
	Bytes   int                `json:"bytes,omitempty"`
	SHA256  string             `json:"sha256,omitempty"`
	Plan    pakkaSplatfestPlan `json:"plan"`
}

type pakkaSplatfestProposeResp struct {
	Mode    string               `json:"mode"`
	DraftID string               `json:"draft_id"`
	DryRun  pakkaSplatfestDryRun `json:"dry_run"`
}

type pakkaResult struct {
	Status string            `json:"status"`
	Detail string            `json:"detail"`
	Refs   map[string]string `json:"refs"`
}

type pakkaDraft struct {
	ID           string       `json:"id"`
	Action       pakkaAction  `json:"action"`
	Original     *pakkaAction `json:"original"`
	Preview      string       `json:"preview"`
	CreatedBy    string       `json:"created_by"`
	CreatedAt    time.Time    `json:"created_at"`
	Status       string       `json:"status"`
	Reviewer     string       `json:"reviewer"`
	EditedBy     string       `json:"edited_by"`
	DecidedAt    *time.Time   `json:"decided_at"`
	Result       *pakkaResult `json:"result"`
	Error        string       `json:"error"`
	RejectReason string       `json:"reject_reason"`
}

type pakkaAudit struct {
	Time     time.Time `json:"time"`
	Actor    string    `json:"actor"`
	Event    string    `json:"event"`
	Tool     string    `json:"tool"`
	Category string    `json:"category"`
	DraftID  string    `json:"draft_id"`
	Detail   string    `json:"detail"`
}

type modelUsage struct {
	Calls, Failures, Escalations, EstimatedTokens, ReportedTokens, ReportedCalls, TotalMS, Refused, Hits int64
}

func (u modelUsage) MeanMS() int64 { return u.TotalMS / max(1, u.Calls) }
func (u modelUsage) EscalationRate() float64 {
	return 100 * float64(u.Escalations) / float64(max(1, u.Calls))
}

type pakkaStatus struct {
	Usage       map[string]modelUsage     `json:"usage"`
	StaffAdvice bool                      `json:"staff_advice"`
	Rules       map[string]map[string]int `json:"review_by_rule"`
	Streams     map[string]struct {
		State    string
		LastSeen *time.Time `json:"last_seen"`
	} `json:"streams"`
	Reviews          map[string]map[string]int `json:"review_by_source"`
	Delivery         map[string]int            `json:"delivery"`
	CommunityEnabled bool                      `json:"community_enabled"`
	Killed           bool                      `json:"killed"`
	Configured       bool                      `json:"configured"`
	CategoriesOn     []string                  `json:"categories_on"`
	AutoCategory     []string                  `json:"auto_categories"`
	Queue            map[string]int            `json:"queue"`
}

func (p *PakkaAPI) call(ctx context.Context, by, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, p.URL+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("X-Admin-Key", p.Key)
	req.Header.Set("X-Approver", by)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := p.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 16<<10)).Decode(&e)
		return &apiError{Status: resp.StatusCode, Message: e.Error}
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out)
}

func (p *PakkaAPI) Status(ctx context.Context, by string) (pakkaStatus, error) {
	var st pakkaStatus
	return st, p.call(ctx, by, http.MethodGet, "/v1/publisher/status", nil, &st)
}

func (p *PakkaAPI) Drafts(ctx context.Context, by, status string) ([]pakkaDraft, error) {
	var out struct {
		Drafts []pakkaDraft `json:"drafts"`
	}
	err := p.call(ctx, by, http.MethodGet, "/v1/publisher/drafts?status="+url.QueryEscape(status), nil, &out)
	return out.Drafts, err
}

func (p *PakkaAPI) Draft(ctx context.Context, by, id string) (pakkaDraft, []pakkaAudit, error) {
	var out struct {
		Draft   pakkaDraft   `json:"draft"`
		History []pakkaAudit `json:"history"`
	}
	err := p.call(ctx, by, http.MethodGet, "/v1/publisher/drafts/"+url.PathEscape(id), nil, &out)
	return out.Draft, out.History, err
}

// pakkaEdit is the reviewer's change to the free text; empty fields stay as written.
type pakkaEdit struct {
	Body        string `json:"body,omitempty"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
}

func (p *PakkaAPI) Approve(ctx context.Context, by, id string, e pakkaEdit) error {
	return p.call(ctx, by, http.MethodPost, "/v1/publisher/drafts/"+url.PathEscape(id)+"/approve", e, nil)
}

func (p *PakkaAPI) Reject(ctx context.Context, by, id, reason string) error {
	return p.call(ctx, by, http.MethodPost, "/v1/publisher/drafts/"+url.PathEscape(id)+"/reject", map[string]string{"reason": reason}, nil)
}

func (p *PakkaAPI) Kill(ctx context.Context, by string) error {
	return p.call(ctx, by, http.MethodPost, "/v1/publisher/kill", nil, nil)
}

func (p *PakkaAPI) SplatfestStatus(ctx context.Context, by string) (pakkaSplatfestSnapshot, error) {
	var snap pakkaSplatfestSnapshot
	return snap, p.call(ctx, by, http.MethodGet, "/v1/splatfest/status", nil, &snap)
}

func (p *PakkaAPI) SplatfestDryRun(ctx context.Context, by string, plan pakkaSplatfestPlan) (pakkaSplatfestDryRun, error) {
	var out pakkaSplatfestDryRun
	return out, p.call(ctx, by, http.MethodPost, "/v1/splatfest/dry-run", plan, &out)
}

func (p *PakkaAPI) SplatfestPropose(ctx context.Context, by string, plan pakkaSplatfestPlan) (pakkaSplatfestProposeResp, error) {
	var out pakkaSplatfestProposeResp
	return out, p.call(ctx, by, http.MethodPost, "/v1/splatfest/propose", plan, &out)
}

func (p *PakkaAPI) SplatfestRewardPreview(ctx context.Context, by string, plan pakkaSplatfestRewardPlan) (pakkaSplatfestRewardPreview, error) {
	var out pakkaSplatfestRewardPreview
	return out, p.call(ctx, by, http.MethodPost, "/v1/splatfest/reward/preview", plan, &out)
}

func (p *PakkaAPI) SplatfestRewardPropose(ctx context.Context, by string, plan pakkaSplatfestRewardPlan) (pakkaSplatfestRewardProposeResp, error) {
	var out pakkaSplatfestRewardProposeResp
	return out, p.call(ctx, by, http.MethodPost, "/v1/splatfest/reward/propose", plan, &out)
}

func (p *PakkaAPI) SplatfestCancelS3(ctx context.Context, by, id string) error {
	return p.call(ctx, by, http.MethodDelete, "/v1/splatfest/s3/"+url.PathEscape(id), nil, nil)
}

// --- views -----------------------------------------------------------------

type pakkaRow struct {
	pakkaDraft
	Kind      string // what it is, in words
	Target    string // where it goes
	Editable  bool
	Label     string // status label
	StatusCSS string
}

type pakkaView struct {
	Advice string
	base
	Failed   bool
	Status   pakkaStatus
	Rows     []pakkaRow
	All      bool
	Pending  int
	Disabled bool // kill switch on or nothing configured: approving is refused
}

type pakkaDraftView struct {
	base
	Failed             bool
	Row                pakkaRow
	History            []pakkaAudit
	Text               string // the editable text
	Title              string
	Desc               string
	EventPayloadPretty string
	CanAct             bool
}

func kindLabel(a pakkaAction) string {
	if a.Tool == "community.publish" {
		return "Community announcement"
	}
	switch a.Tool {
	case "openverse.post":
		return i18n.T("en", "admin.pakka.kind.post")
	case "openverse.community":
		return i18n.T("en", "admin.pakka.kind.community")
	case "news.publish":
		return i18n.T("en", "admin.pakka.kind.news")
	case "boss.notify":
		return i18n.T("en", "admin.pakka.kind.boss")
	case "splatfest.publish":
		return i18n.T("en", "admin.pakka.kind.splatfest")
	case "splatfest.reward":
		return i18n.T("en", "admin.pakka.kind.splatfest_reward")
	case "events.publish":
		return i18n.T("en", "admin.pakka.kind.event")
	case "events.reward":
		return i18n.T("en", "admin.pakka.kind.event_reward")
	}
	return a.Tool
}

func targetLabel(a pakkaAction) string {
	if a.Tool == "community.publish" {
		return fmt.Sprintf("Pakka Updates · %s · revision %d", a.Bulletin, a.Revision)
	}
	switch a.Tool {
	case "openverse.post":
		t := a.Community.Name
		if t == "" && a.Community.TitleID != "" {
			t = "title " + a.Community.TitleID
		}
		if t == "" {
			t = a.Community.ID
		}
		if a.SendAsNews {
			t += " + News"
		}
		return t
	case "news.publish":
		if len(a.Channels) > 0 {
			return strings.Join(a.Channels, ", ")
		}
		return i18n.T("en", "admin.pakka.target.fitting")
	case "splatfest.publish":
		if a.Splatfest == nil {
			return ""
		}
		switch a.Splatfest.Game {
		case "s1":
			return "Splatoon 1 #" + a.Splatfest.ID
		case "s2":
			return "Splatoon 2 #" + a.Splatfest.ID
		case "s3":
			return "Splatoon 3 " + a.Splatfest.ID
		default:
			return strings.TrimSpace(a.Splatfest.Game + " " + a.Splatfest.ID)
		}
	case "splatfest.reward":
		if a.SplatfestReward == nil {
			return ""
		}
		return strings.ToUpper(a.SplatfestReward.Game) + " " + a.SplatfestReward.FestID + " -> " + a.SplatfestReward.ItemID
	case "events.publish":
		if a.LiveEvent == nil {
			return ""
		}
		lbl := strings.TrimSpace(a.LiveEvent.ID)
		if a.LiveEvent.Title != "" {
			lbl = a.LiveEvent.Title
		}
		return strings.TrimSpace(a.LiveEvent.Kind + " " + lbl)
	case "events.reward":
		if a.LiveEventReward == nil {
			return ""
		}
		return a.LiveEventReward.Kind + " " + a.LiveEventReward.EventID + " -> " + a.LiveEventReward.ItemID
	}
	return ""
}

func statusLabel(st string) (string, string) {
	switch st {
	case "pending":
		return i18n.T("en", "admin.pakka.status.pending"), "warn"
	case "approving":
		return i18n.T("en", "admin.pakka.status.approving"), "warn"
	case "published":
		return i18n.T("en", "admin.pakka.status.published"), "ok"
	case "rejected":
		return i18n.T("en", "admin.pakka.status.rejected"), "bad"
	case "failed":
		return i18n.T("en", "admin.pakka.status.failed"), "bad"
	}
	return st, ""
}

func isEditableAction(a pakkaAction) bool {
	return a.Template == "" && a.Tool != "boss.notify" && a.Tool != "splatfest.publish" && a.Tool != "splatfest.reward" && a.Tool != "events.publish" && a.Tool != "events.reward"
}

func rowOf(d pakkaDraft) pakkaRow {
	l, css := statusLabel(d.Status)
	return pakkaRow{pakkaDraft: d, Kind: kindLabel(d.Action), Target: targetLabel(d.Action), Label: l, StatusCSS: css,
		Editable: (d.Result == nil || d.Result.Refs["openverse"] == "") && isEditableAction(d.Action) && (d.Status == "pending" || d.Status == "failed")}
}

// approver is who the audit log names: the staff member's name, never the admin key.
func approverName(displayName, accountID string) string {
	n := strings.TrimSpace(displayName)
	if n == "" {
		n = accountID
	}
	return n
}

func pakkaFlash(code string) string {
	switch code {
	case "approved":
		return i18n.T("en", "admin.pakka.flash.approved")
	case "rejected":
		return i18n.T("en", "admin.pakka.flash.rejected")
	case "killed":
		return i18n.T("en", "admin.pakka.flash.killed")
	case "cancelled":
		return i18n.T("en", "admin.pakka.splatfest.flash.cancelled")
	case "event_cancelled":
		return i18n.T("en", "admin.pakka.events.flash.cancelled")
	}
	return ""
}

func (s *Server) handlePakka(w http.ResponseWriter, r *http.Request) {
	authorize := s.authorize
	if r.Method == http.MethodPost {
		authorize = s.authorizePost
	}
	ws, ok := authorize(w, r)
	if !ok {
		return
	}
	if s.Pakka == nil {
		http.NotFound(w, r)
		return
	}
	by := approverName(s.adminUser(r, ws).DisplayName, ws.AccountID)
	v := pakkaView{base: s.page(r, ws, i18n.T("en", "admin.pakka")), All: r.URL.Query().Get("all") == "1"}
	if r.Method == http.MethodPost {
		w.Header().Set("Cache-Control", "no-store")
		kind, text := r.PostFormValue("kind"), strings.TrimSpace(r.PostFormValue("text"))
		if r.PostFormValue("confirm") != "1" || (kind != "announcement" && kind != "investigation") || text == "" || len(text) > 4000 {
			http.Error(w, "Choose a purpose, provide up to 4000 bytes and confirm the request.", 400)
			return
		}
		var out struct{ Text string }
		if err := s.Pakka.call(r.Context(), "web:"+ws.AccountID, http.MethodPost, "/v1/publisher/advice", map[string]any{"kind": kind, "text": text, "confirm": true}, &out); err != nil {
			http.Error(w, "Staff review unavailable", 502)
			return
		}
		v.Advice = out.Text
	}
	v.Flash = pakkaFlash(r.URL.Query().Get("m"))
	st, err := s.Pakka.Status(r.Context(), by)
	if err != nil {
		s.log.Warn("pakka status", "err", err)
		v.Failed = true
	} else {
		v.Status = st
		v.Pending = st.Queue["pending"]
		v.Disabled = st.Killed || !st.Configured
		want := "pending"
		if v.All {
			want = "all"
		}
		drafts, err := s.Pakka.Drafts(r.Context(), by, want)
		if err != nil {
			s.log.Warn("pakka drafts", "err", err)
			v.Failed = true
		}
		// newest first reads best in a log; the queue is oldest first so nothing waits behind newer posts.
		for _, d := range drafts {
			v.Rows = append(v.Rows, rowOf(d))
		}
		if v.All {
			for i, j := 0, len(v.Rows)-1; i < j; i, j = i+1, j-1 {
				v.Rows[i], v.Rows[j] = v.Rows[j], v.Rows[i]
			}
			if len(v.Rows) > 100 {
				v.Rows = v.Rows[:100]
			}
		}
	}
	s.render(w, http.StatusOK, "admin_pakka.html", v)
}

func (s *Server) handlePakkaDraft(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.authorize(w, r)
	if !ok {
		return
	}
	if s.Pakka == nil {
		http.NotFound(w, r)
		return
	}
	by := approverName(s.adminUser(r, ws).DisplayName, ws.AccountID)
	v := pakkaDraftView{base: s.page(r, ws, i18n.T("en", "admin.pakka"))}
	v.Path = "/admin/pakka"
	d, hist, err := s.Pakka.Draft(r.Context(), by, r.PathValue("id"))
	var ae *apiError
	if errors.As(err, &ae) && ae.Status == http.StatusNotFound {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.log.Warn("pakka draft", "err", err)
		v.Failed = true
	}
	v.Row = rowOf(d)
	v.History = hist
	v.Text, v.Title, v.Desc = d.Action.Body, d.Action.Title, d.Action.Description
	if d.Action.LiveEvent != nil && len(d.Action.LiveEvent.Payload) > 0 {
		var buf bytes.Buffer
		if json.Indent(&buf, d.Action.LiveEvent.Payload, "", "  ") == nil {
			v.EventPayloadPretty = buf.String()
		} else {
			v.EventPayloadPretty = string(d.Action.LiveEvent.Payload)
		}
	}
	v.CanAct = d.Status == "pending" || d.Status == "failed"
	v.Flash = pakkaFlash(r.URL.Query().Get("m"))
	s.render(w, http.StatusOK, "admin_pakka_draft.html", v)
}

// handlePakkaDecide approves (with the textarea's text, which Pakka treats as an edit only when it
// differs from the draft) or rejects. Every decision is also written to the website's own audit log.
func (s *Server) handlePakkaDecide(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.authorizePost(w, r)
	if !ok {
		return
	}
	if s.Pakka == nil {
		http.NotFound(w, r)
		return
	}
	id := r.PathValue("id")
	by := approverName(s.adminUser(r, ws).DisplayName, ws.AccountID)
	back := "/admin/pakka/" + url.PathEscape(id)
	switch r.PathValue("action") {
	case "approve":
		cur, _, err := s.Pakka.Draft(r.Context(), by, id)
		if err != nil {
			s.log.Warn("pakka draft", "err", err)
			http.Error(w, "Pakka did not answer", http.StatusBadGateway)
			return
		}
		if cur.Action.Tool == "community.publish" {
			by = "web:" + ws.AccountID
		}
		var e pakkaEdit
		if isEditableAction(cur.Action) {
			if b := strings.TrimSpace(r.PostFormValue("body")); b != "" && b != strings.TrimSpace(cur.Action.Body) {
				e.Body = b
			}
			if t := strings.TrimSpace(r.PostFormValue("title")); t != "" && t != cur.Action.Title {
				e.Title = t
			}
			if d := strings.TrimSpace(r.PostFormValue("description")); d != "" && d != cur.Action.Description {
				e.Description = d
			}
		}
		if err := s.Pakka.Approve(r.Context(), by, id, e); err != nil {
			s.log.Warn("pakka approve", "draft", id, "err", err)
			s.pakkaRefused(w, r, ws.AccountID, by, id, "approve", err)
			return
		}
		detail := "approved"
		if e != (pakkaEdit{}) {
			detail = "approved with edits"
		}
		_ = s.DB.AddAudit(r.Context(), ws.AccountID, "pakka.approve", fmt.Sprintf("draft=%s %s", id, detail))
		http.Redirect(w, r, back+"?m=approved", http.StatusSeeOther)
	case "reject":
		reason := strings.TrimSpace(r.PostFormValue("reason"))
		if reason == "" {
			http.Error(w, i18n.T("en", "admin.pakka.reason.required"), http.StatusBadRequest)
			return
		}
		if err := s.Pakka.Reject(r.Context(), by, id, reason); err != nil {
			s.log.Warn("pakka reject", "draft", id, "err", err)
			s.pakkaRefused(w, r, ws.AccountID, by, id, "reject", err)
			return
		}
		_ = s.DB.AddAudit(r.Context(), ws.AccountID, "pakka.reject", fmt.Sprintf("draft=%s reason=%q", id, reason))
		http.Redirect(w, r, back+"?m=rejected", http.StatusSeeOther)
	default:
		http.NotFound(w, r)
	}
}

// pakkaRefused tells the staff member what Pakka said (kill switch, category off, already decided).
func (s *Server) pakkaRefused(w http.ResponseWriter, r *http.Request, accountID, by, id, what string, err error) {
	msg := "Pakka did not accept that."
	status := http.StatusBadGateway
	var ae *apiError
	if errors.As(err, &ae) {
		msg = "Pakka refused: " + ae.Error()
		status = http.StatusConflict
		if ae.Status >= 500 && ae.Status != http.StatusServiceUnavailable {
			status = http.StatusBadGateway
		}
	}
	_ = s.DB.AddAudit(r.Context(), accountID, "pakka."+what+".refused", fmt.Sprintf("draft=%s %s", id, msg))
	http.Error(w, msg, status)
}

// handlePakkaKill engages Pakka's kill switch. It cannot be released from here by design: only
// Pakka's environment and a restart release it (docs/publisher.md).
func (s *Server) handlePakkaKill(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.authorizePost(w, r)
	if !ok {
		return
	}
	if s.Pakka == nil {
		http.NotFound(w, r)
		return
	}
	if r.PostFormValue("confirm") != "1" {
		http.Error(w, i18n.T("en", "admin.pakka.kill.confirm"), http.StatusBadRequest)
		return
	}
	by := approverName(s.adminUser(r, ws).DisplayName, ws.AccountID)
	if err := s.Pakka.Kill(r.Context(), by); err != nil {
		s.log.Warn("pakka kill", "err", err)
		http.Error(w, "Pakka did not answer", http.StatusBadGateway)
		return
	}
	_ = s.DB.AddAudit(r.Context(), ws.AccountID, "pakka.kill", "kill switch engaged")
	http.Redirect(w, r, "/admin/pakka?m=killed", http.StatusSeeOther)
}

func (s *Server) handleCommunityDraft(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.authorizePost(w, r)
	if !ok {
		return
	}
	if s.Pakka == nil {
		http.NotFound(w, r)
		return
	}
	revision, err := strconv.Atoi(r.PostFormValue("revision"))
	if err != nil || revision < 1 {
		http.Error(w, "Invalid revision", 400)
		return
	}
	a := pakkaAction{Tool: "community.publish", Category: "announcement", Bulletin: strings.TrimSpace(r.PostFormValue("bulletin")), Revision: revision, Title: strings.TrimSpace(r.PostFormValue("title")), Body: strings.TrimSpace(r.PostFormValue("body"))}
	var out struct {
		ID string `json:"draft_id"`
	}
	if err = s.Pakka.call(r.Context(), "web:"+ws.AccountID, "POST", "/v1/publisher/drafts", a, &out); err != nil || out.ID == "" {
		http.Error(w, "Draft unavailable. Check the destination configuration, key and text.", 502)
		return
	}
	_ = s.DB.AddAudit(r.Context(), ws.AccountID, "pakka.community.draft", "draft="+out.ID)
	http.Redirect(w, r, "/admin/pakka/"+url.PathEscape(out.ID), http.StatusSeeOther)
}
