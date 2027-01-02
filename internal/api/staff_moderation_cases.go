package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/openpak/website/internal/store"
	"github.com/openpak/website/internal/support"
)

var modCaseIDPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

type pakkaModCase struct {
	ID              string     `json:"id"`
	Status          string     `json:"status"`
	CreatedAt       time.Time  `json:"created_at"`
	SentAt          *time.Time `json:"sent_at,omitempty"`
	Source          string     `json:"source"`
	GuildID         string     `json:"guild_id,omitempty"`
	RoomID          string     `json:"room_id"`
	RoomName        string     `json:"room_name,omitempty"`
	MessageID       string     `json:"message_id,omitempty"`
	AuthorID        string     `json:"author_id"`
	AuthorName      string     `json:"author_name,omitempty"`
	Excerpt         string     `json:"excerpt"`
	Language        string     `json:"language,omitempty"`
	Severity        string     `json:"severity"`
	Category        string     `json:"category"`
	Reason          string     `json:"reason"`
	SuggestedAction string     `json:"suggested_action"`
	MonitorModel    string     `json:"monitor_model,omitempty"`
	DecisionModel   string     `json:"decision_model,omitempty"`
	Confirmed       bool       `json:"confirmed"`
	Strike          bool       `json:"strike,omitempty"`
	Deleted         bool       `json:"deleted,omitempty"`
	FirstApprover   string     `json:"first_approver,omitempty"`
	PolicyNote      string     `json:"policy_note,omitempty"`
	ResolvedBy      string     `json:"resolved_by,omitempty"`
	ResolvedAt      *time.Time `json:"resolved_at,omitempty"`
	ResolutionNote  string     `json:"resolution_note,omitempty"`
	LinkedAccountID string     `json:"linked_account_id,omitempty"`
	LinkedHandle    string     `json:"linked_handle,omitempty"`
}

type pakkaModCounts struct {
	Open      int `json:"open"`
	Banned    int `json:"banned"`
	Warned    int `json:"warned"`
	Silenced  int `json:"silenced"`
	Kicked    int `json:"kicked"`
	Dismissed int `json:"dismissed"`
	Reversed  int `json:"reversed"`
	Total     int `json:"total"`
}

func (s *Server) pakkaBridge() *support.PakkaBridge {
	if s.Support == nil {
		return nil
	}
	bridge, _ := s.Support.Bridge.(*support.PakkaBridge)
	if bridge == nil || bridge.BaseURL == "" || bridge.Key == "" {
		return nil
	}
	return bridge
}

func (s *Server) enrichModCases(ctx context.Context, cases []pakkaModCase) {
	if len(cases) == 0 || s.DB == nil {
		return
	}
	discordStore, ok := s.DB.(store.DiscordStore)
	if !ok {
		return
	}
	type linked struct {
		accountID string
		handle    string
	}
	cache := map[string]linked{}
	for i := range cases {
		c := &cases[i]
		if c.Source != "discord" || c.AuthorID == "" {
			continue
		}
		res, seen := cache[c.AuthorID]
		if !seen {
			if link, err := discordStore.DiscordLinkByDiscordID(ctx, c.AuthorID); err == nil && link.AccountID != "" {
				res.accountID = link.AccountID
				if s.Identity != nil {
					if acct, err := s.Identity.GetAccount(ctx, link.AccountID); err == nil && acct.Handle != "" {
						res.handle = acct.Handle
					}
				}
			}
			cache[c.AuthorID] = res
		}
		if res.accountID != "" {
			c.LinkedAccountID = res.accountID
			c.LinkedHandle = res.handle
		}
	}
}

func (s *Server) staffActorLabel(ctx context.Context, accountID string) string {
	if s.Identity != nil {
		if acct, err := s.Identity.GetAccount(ctx, accountID); err == nil && acct.Handle != "" {
			return "@" + acct.Handle
		}
	}
	return accountID
}

func (s *Server) handleStaffModerationCases(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx := r.Context()
	role, _ := ctx.Value(staffRoleKey{}).(string)
	if role != "admin" && role != "moderator" {
		writeError(w, http.StatusForbidden, "moderation access required")
		return
	}
	bridge := s.pakkaBridge()
	if bridge == nil {
		writeError(w, http.StatusServiceUnavailable, "pakka moderation bridge unavailable")
		return
	}

	var in struct {
		Action   string `json:"action"`
		Status   string `json:"status"`
		Limit    int    `json:"limit"`
		ID       string `json:"id"`
		Duration string `json:"duration"`
		Reason   string `json:"reason"`
	}
	if !decodeSmall(w, r, &in) {
		return
	}
	action := strings.ToLower(strings.TrimSpace(in.Action))
	if action == "" {
		action = "list"
	}

	client := http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	if action == "list" {
		q := url.Values{}
		if st := strings.ToLower(strings.TrimSpace(in.Status)); st != "" {
			q.Set("status", st)
		}
		limit := in.Limit
		if limit <= 0 || limit > 250 {
			limit = 100
		}
		q.Set("limit", strconv.Itoa(limit))
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, bridge.BaseURL+"/v1/staff/moderation/cases?"+q.Encode(), nil)
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "moderation queue unavailable")
			return
		}
		req.Header.Set("Authorization", "Bearer "+bridge.Key)
		res, err := client.Do(req)
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "pakka moderation queue unavailable")
			return
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			writeError(w, http.StatusServiceUnavailable, "pakka moderation queue unavailable")
			return
		}
		var payload struct {
			Cases  []pakkaModCase `json:"cases"`
			Counts pakkaModCounts `json:"counts"`
		}
		if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&payload); err != nil {
			writeError(w, http.StatusBadGateway, "invalid moderation response")
			return
		}
		if payload.Cases == nil {
			payload.Cases = []pakkaModCase{}
		}
		s.enrichModCases(ctx, payload.Cases)
		writeJSON(w, http.StatusOK, payload)
		return
	}

	switch action {
	case "dismiss", "warn", "silence", "kick", "ban", "reverse":
	default:
		writeError(w, http.StatusBadRequest, "unsupported moderation action")
		return
	}
	id := strings.TrimSpace(in.ID)
	if !modCaseIDPattern.MatchString(id) {
		writeError(w, http.StatusBadRequest, "invalid moderation case id")
		return
	}
	reason := strings.TrimSpace(in.Reason)
	if len(reason) > 1024 {
		writeError(w, http.StatusBadRequest, "reason too long")
		return
	}
	if reason == "" && (action == "dismiss" || action == "silence" || action == "kick" || action == "ban") {
		writeError(w, http.StatusBadRequest, "reason is required")
		return
	}
	actor := s.staffActorLabel(ctx, tok.AccountID)
	body, err := json.Marshal(map[string]string{
		"action":   action,
		"duration": strings.TrimSpace(in.Duration),
		"actor":    actor,
		"reason":   reason,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "encode failed")
		return
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, bridge.BaseURL+"/v1/staff/moderation/cases/"+url.PathEscape(id)+"/action", bytes.NewReader(body))
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "pakka moderation unavailable")
		return
	}
	req.Header.Set("Authorization", "Bearer "+bridge.Key)
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "pakka moderation unavailable")
		return
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode != http.StatusOK {
		var errBody struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &errBody)
		msg := strings.TrimSpace(errBody.Error)
		if msg == "" {
			msg = "moderation action failed"
		}
		code := res.StatusCode
		if code < 400 || code >= 600 {
			code = http.StatusBadGateway
		}
		writeError(w, code, msg)
		return
	}
	var payload struct {
		Case    pakkaModCase `json:"case"`
		Message string       `json:"message"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		writeError(w, http.StatusBadGateway, "invalid moderation response")
		return
	}
	enriched := []pakkaModCase{payload.Case}
	s.enrichModCases(ctx, enriched)
	payload.Case = enriched[0]

	if s.DB != nil {
		detail := fmt.Sprintf("case=%s action=%s", id, action)
		if reason != "" {
			detail += " reason=" + reason
		}
		_ = s.DB.AddAudit(ctx, tok.AccountID, "pakka_moderation."+action, detail)
	}
	fields := map[string]string{
		"case":   id,
		"action": action,
	}
	if payload.Case.AuthorName != "" {
		fields["author"] = payload.Case.AuthorName
	}
	if reason != "" {
		fields["reason"] = reason
	}
	s.recordActivity(ctx, "moderation", "pakka_moderation."+action, payload.Case.LinkedAccountID, tok.AccountID, fmt.Sprintf("Moderation case %s: %s", id, action), fields)
	writeJSON(w, http.StatusOK, payload)
}
