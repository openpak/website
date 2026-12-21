package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/openpak/website/internal/i18n"
	"github.com/openpak/website/internal/store"
)

type pakkaEventSummary struct {
	Kind         string            `json:"kind"`
	ID           string            `json:"id"`
	Title        string            `json:"title,omitempty"`
	Phase        string            `json:"phase"`
	Start        *time.Time        `json:"start,omitempty"`
	End          *time.Time        `json:"end,omitempty"`
	Participants int64             `json:"participants,omitempty"`
	TopScore     int64             `json:"top_score,omitempty"`
	Leader       string            `json:"leader,omitempty"`
	Extra        map[string]string `json:"extra,omitempty"`
}

type pakkaEventKindStatus struct {
	Kind       string              `json:"kind"`
	Label      string              `json:"label"`
	Category   string              `json:"category"`
	Configured bool                `json:"configured"`
	Reachable  bool                `json:"reachable"`
	CanPublish bool                `json:"can_publish"`
	CanRewards bool                `json:"can_rewards"`
	Error      string              `json:"error,omitempty"`
	Current    *pakkaEventSummary  `json:"current,omitempty"`
	Upcoming   []pakkaEventSummary `json:"upcoming,omitempty"`
	Events     []pakkaEventSummary `json:"events,omitempty"`
}

type pakkaEventsSnapshot struct {
	CheckedAt       time.Time                       `json:"checked_at"`
	CanGrantRewards bool                            `json:"can_grant_rewards"`
	Kinds           map[string]pakkaEventKindStatus `json:"kinds"`
}

type pakkaEventDryRun struct {
	OK      bool   `json:"ok"`
	Kind    string `json:"kind"`
	ID      string `json:"id"`
	Title   string `json:"title,omitempty"`
	Summary string `json:"summary"`
}

type pakkaEventProposeResp struct {
	Mode    string           `json:"mode"`
	DraftID string           `json:"draft_id"`
	DryRun  pakkaEventDryRun `json:"dry_run"`
}

type pakkaEventRewardPreview struct {
	OK                bool                 `json:"ok"`
	Kind              string               `json:"kind"`
	EventID           string               `json:"event_id"`
	EventTitle        string               `json:"event_title,omitempty"`
	Season            int                  `json:"season,omitempty"`
	ItemID            string               `json:"item_id"`
	RewardKind        string               `json:"reward_kind"`
	Reason            string               `json:"reason"`
	MinMatches        int                  `json:"min_matches"`
	WinnerOnly        bool                 `json:"winner_only,omitempty"`
	Team              string               `json:"team,omitempty"`
	WinningTeam       string               `json:"winning_team,omitempty"`
	TotalParticipants int                  `json:"total_participants"`
	EligibleCount     int                  `json:"eligible_count"`
	UnlinkedCount     int                  `json:"unlinked_count"`
	CanGrant          bool                 `json:"can_grant"`
	Note              string               `json:"note,omitempty"`
	Plan              pakkaEventRewardPlan `json:"plan"`
}

type pakkaEventRewardProposeResp struct {
	Mode    string                  `json:"mode"`
	DraftID string                  `json:"draft_id"`
	Preview pakkaEventRewardPreview `json:"preview"`
}

func (p *PakkaAPI) EventsStatus(ctx context.Context, by string) (pakkaEventsSnapshot, error) {
	var snap pakkaEventsSnapshot
	return snap, p.call(ctx, by, http.MethodGet, "/v1/events/status", nil, &snap)
}

func (p *PakkaAPI) EventsDryRun(ctx context.Context, by string, plan pakkaEventPlan) (pakkaEventDryRun, error) {
	var res pakkaEventDryRun
	return res, p.call(ctx, by, http.MethodPost, "/v1/events/dry-run", plan, &res)
}

func (p *PakkaAPI) EventsPropose(ctx context.Context, by string, plan pakkaEventPlan) (pakkaEventProposeResp, error) {
	var res pakkaEventProposeResp
	return res, p.call(ctx, by, http.MethodPost, "/v1/events/propose", plan, &res)
}

func (p *PakkaAPI) EventsRewardPreview(ctx context.Context, by string, plan pakkaEventRewardPlan) (pakkaEventRewardPreview, error) {
	var res pakkaEventRewardPreview
	return res, p.call(ctx, by, http.MethodPost, "/v1/events/reward/preview", plan, &res)
}

func (p *PakkaAPI) EventsRewardPropose(ctx context.Context, by string, plan pakkaEventRewardPlan) (pakkaEventRewardProposeResp, error) {
	var res pakkaEventRewardProposeResp
	return res, p.call(ctx, by, http.MethodPost, "/v1/events/reward/propose", plan, &res)
}

func (p *PakkaAPI) EventsCancel(ctx context.Context, by, kind, id string) error {
	return p.call(ctx, by, http.MethodDelete, "/v1/events/"+url.PathEscape(kind)+"/"+url.PathEscape(id), nil, nil)
}

type pakkaEventForm struct {
	Kind    string
	ID      string
	Title   string
	Payload string
}

type pakkaEventRewardForm struct {
	Kind       string
	EventID    string
	Season     string
	ItemID     string
	RewardKind string
	MinMatches string
	WinnerOnly bool
	Team       string
	Reason     string
}

type pakkaEventsView struct {
	Check *struct {
		Conflicts   []struct{ Title, Game, Start string }
		Offline     []string
		Artwork     string
		Eligibility any
	}
	Start, End, Cover string
	base
	Failed          bool
	CanGrantRewards bool
	CheckedAt       time.Time
	Kinds           []pakkaEventKindStatus
	RewardKinds     []pakkaEventKindStatus
	Form            pakkaEventForm
	Reward          pakkaEventRewardForm
	DryRun          *pakkaEventDryRun
	RewardPreview   *pakkaEventRewardPreview
	FormError       string
}

var eventKindOrder = []string{
	"s3_big_run",
	"s3_eggstra_work",
	"s3_challenge",
	"mk8_cup",
	"mk8d_cup",
	"arms_party_crash",
	"sv_tera_raid",
	"t99_maximus_cup",
}

func (s *Server) buildEventsView(ctx context.Context, r *http.Request, ws store.WebSession, by string) pakkaEventsView {
	v := pakkaEventsView{
		base:   s.page(r, ws, i18n.T("en", "admin.pakka.events")),
		Form:   pakkaEventForm{Kind: "mk8d_cup", Payload: "{}"},
		Reward: pakkaEventRewardForm{Kind: "mk8d_cup", RewardKind: "event", MinMatches: "1"},
	}
	v.Path = "/admin/pakka"
	v.Flash = pakkaFlash(r.URL.Query().Get("m"))
	snap, err := s.Pakka.EventsStatus(ctx, by)
	if err != nil {
		s.log.Warn("pakka events status", "err", err)
		v.Failed = true
		return v
	}
	v.CheckedAt = snap.CheckedAt
	v.CanGrantRewards = snap.CanGrantRewards
	for _, k := range eventKindOrder {
		if ks, ok := snap.Kinds[k]; ok {
			v.Kinds = append(v.Kinds, ks)
			if ks.Kind != "sv_tera_raid" {
				v.RewardKinds = append(v.RewardKinds, ks)
			}
		}
	}
	return v
}

func (s *Server) handlePakkaEvents(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.authorize(w, r)
	if !ok {
		return
	}
	if s.Pakka == nil {
		http.NotFound(w, r)
		return
	}
	by := approverName(s.adminUser(r, ws).DisplayName, ws.AccountID)
	s.render(w, http.StatusOK, "admin_pakka_events.html", s.buildEventsView(r.Context(), r, ws, by))
}

func parseEventForm(r *http.Request) (pakkaEventPlan, pakkaEventForm, error) {
	f := pakkaEventForm{
		Kind:    strings.TrimSpace(r.PostFormValue("kind")),
		ID:      strings.TrimSpace(r.PostFormValue("id")),
		Title:   strings.TrimSpace(r.PostFormValue("title")),
		Payload: strings.TrimSpace(r.PostFormValue("payload")),
	}
	if f.Kind == "" {
		return pakkaEventPlan{}, f, fmt.Errorf("event kind is required")
	}
	if f.Payload == "" {
		f.Payload = "{}"
	}
	if !json.Valid([]byte(f.Payload)) {
		return pakkaEventPlan{}, f, fmt.Errorf("payload must be valid JSON")
	}
	return pakkaEventPlan{
		Kind:    f.Kind,
		ID:      f.ID,
		Title:   f.Title,
		Payload: json.RawMessage(f.Payload),
	}, f, nil
}

func parseEventRewardForm(r *http.Request) (pakkaEventRewardPlan, pakkaEventRewardForm, error) {
	f := pakkaEventRewardForm{
		Kind:       strings.TrimSpace(r.PostFormValue("kind")),
		EventID:    strings.TrimSpace(r.PostFormValue("event_id")),
		Season:     strings.TrimSpace(r.PostFormValue("season")),
		ItemID:     strings.TrimSpace(r.PostFormValue("item_id")),
		RewardKind: strings.TrimSpace(r.PostFormValue("reward_kind")),
		MinMatches: strings.TrimSpace(r.PostFormValue("min_matches")),
		WinnerOnly: r.PostFormValue("winner_only") == "1" || r.PostFormValue("winner_only") == "on",
		Team:       strings.TrimSpace(r.PostFormValue("team")),
		Reason:     strings.TrimSpace(r.PostFormValue("reason")),
	}
	if f.RewardKind == "" {
		f.RewardKind = "event"
	}
	season := 0
	if f.Season != "" {
		n, err := strconv.Atoi(f.Season)
		if err != nil || n < 1 {
			return pakkaEventRewardPlan{}, f, fmt.Errorf("season must be a positive integer")
		}
		season = n
	}
	minMatches := 1
	if f.MinMatches != "" {
		n, err := strconv.Atoi(f.MinMatches)
		if err != nil || n < 1 {
			return pakkaEventRewardPlan{}, f, fmt.Errorf("min_matches must be at least 1")
		}
		minMatches = n
	} else {
		f.MinMatches = "1"
	}
	if f.Kind == "" || f.EventID == "" || f.ItemID == "" || f.Reason == "" {
		return pakkaEventRewardPlan{}, f, fmt.Errorf("kind, event_id, item_id, and reason are required")
	}
	return pakkaEventRewardPlan{
		Kind:       f.Kind,
		EventID:    f.EventID,
		Season:     season,
		ItemID:     f.ItemID,
		RewardKind: f.RewardKind,
		Reason:     f.Reason,
		MinMatches: minMatches,
		WinnerOnly: f.WinnerOnly,
		Team:       f.Team,
	}, f, nil
}

func (s *Server) handlePakkaEventsSubmit(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.authorizePost(w, r)
	if !ok {
		return
	}
	if s.Pakka == nil {
		http.NotFound(w, r)
		return
	}
	by := approverName(s.adminUser(r, ws).DisplayName, ws.AccountID)
	v := s.buildEventsView(r.Context(), r, ws, by)

	plan, form, err := parseEventForm(r)
	v.Form = form
	if err != nil {
		v.FormError = err.Error()
		s.render(w, http.StatusOK, "admin_pakka_events.html", v)
		return
	}
	mode := strings.ToLower(strings.TrimSpace(r.PostFormValue("mode")))
	if mode == "dry-run" {
		res, err := s.Pakka.EventsDryRun(r.Context(), by, plan)
		if err != nil {
			s.log.Warn("pakka events dry-run", "kind", plan.Kind, "id", plan.ID, "err", err)
			v.FormError = err.Error()
			s.render(w, http.StatusOK, "admin_pakka_events.html", v)
			return
		}
		v.DryRun = &res
		s.render(w, http.StatusOK, "admin_pakka_events.html", v)
		return
	}
	resp, err := s.Pakka.EventsPropose(r.Context(), by, plan)
	if err != nil {
		s.log.Warn("pakka events propose", "kind", plan.Kind, "id", plan.ID, "err", err)
		v.FormError = err.Error()
		s.render(w, http.StatusOK, "admin_pakka_events.html", v)
		return
	}
	_ = s.DB.AddAudit(r.Context(), ws.AccountID, "pakka.events.propose",
		fmt.Sprintf("kind=%s id=%s draft=%s", plan.Kind, plan.ID, resp.DraftID))
	http.Redirect(w, r, "/admin/pakka/"+url.PathEscape(resp.DraftID), http.StatusSeeOther)
}

func (s *Server) handlePakkaEventsRewardSubmit(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.authorizePost(w, r)
	if !ok {
		return
	}
	if s.Pakka == nil {
		http.NotFound(w, r)
		return
	}
	by := approverName(s.adminUser(r, ws).DisplayName, ws.AccountID)
	v := s.buildEventsView(r.Context(), r, ws, by)

	plan, form, err := parseEventRewardForm(r)
	v.Reward = form
	if err != nil {
		v.FormError = err.Error()
		s.render(w, http.StatusOK, "admin_pakka_events.html", v)
		return
	}
	mode := strings.ToLower(strings.TrimSpace(r.PostFormValue("mode")))
	if mode == "preflight" {
		v.Start, v.End, v.Cover = r.PostFormValue("start"), r.PostFormValue("end"), r.PostFormValue("cover")
		input := map[string]any{"start": v.Start, "end": v.End, "image_url": v.Cover, "reward": plan}
		if err := s.Pakka.call(r.Context(), by, http.MethodPost, "/v1/events/preflight", input, &v.Check); err != nil {
			v.FormError = err.Error()
		}
		s.render(w, http.StatusOK, "admin_pakka_events.html", v)
		return
	}
	if mode == "" || mode == "preview" {
		prev, err := s.Pakka.EventsRewardPreview(r.Context(), by, plan)
		if err != nil {
			s.log.Warn("pakka events reward preview", "kind", plan.Kind, "event", plan.EventID, "err", err)
			v.FormError = err.Error()
			s.render(w, http.StatusOK, "admin_pakka_events.html", v)
			return
		}
		v.RewardPreview = &prev
		s.render(w, http.StatusOK, "admin_pakka_events.html", v)
		return
	}
	resp, err := s.Pakka.EventsRewardPropose(r.Context(), by, plan)
	if err != nil {
		s.log.Warn("pakka events reward propose", "kind", plan.Kind, "event", plan.EventID, "err", err)
		v.FormError = err.Error()
		s.render(w, http.StatusOK, "admin_pakka_events.html", v)
		return
	}
	_ = s.DB.AddAudit(r.Context(), ws.AccountID, "pakka.events.reward.propose",
		fmt.Sprintf("kind=%s event=%s item=%s draft=%s", plan.Kind, plan.EventID, plan.ItemID, resp.DraftID))
	http.Redirect(w, r, "/admin/pakka/"+url.PathEscape(resp.DraftID), http.StatusSeeOther)
}

func (s *Server) handlePakkaEventsCancel(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.authorizePost(w, r)
	if !ok {
		return
	}
	if s.Pakka == nil {
		http.NotFound(w, r)
		return
	}
	kind := strings.TrimSpace(r.PathValue("kind"))
	id := strings.TrimSpace(r.PathValue("id"))
	if kind == "" || id == "" {
		http.Error(w, "event kind and id are required", http.StatusBadRequest)
		return
	}
	by := approverName(s.adminUser(r, ws).DisplayName, ws.AccountID)
	if err := s.Pakka.EventsCancel(r.Context(), by, kind, id); err != nil {
		s.log.Warn("pakka events cancel", "kind", kind, "id", id, "err", err)
		s.pakkaRefused(w, r, ws.AccountID, by, id, "events.cancel", err)
		return
	}
	_ = s.DB.AddAudit(r.Context(), ws.AccountID, "pakka.events.cancel", fmt.Sprintf("kind=%s id=%s", kind, id))
	http.Redirect(w, r, "/admin/pakka/events?m=event_cancelled", http.StatusSeeOther)
}
