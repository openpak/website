package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/store"
)

type staffDirectoryLister interface {
	ListDirectory(ctx context.Context, after string, limit int) ([]core.DirectoryAccount, string, error)
}

type staffPlayerRow struct {
	AccountID      string   `json:"account_id"`
	Handle         string   `json:"handle,omitempty"`
	DisplayName    string   `json:"display_name,omitempty"`
	Email          string   `json:"email,omitempty"`
	Status         string   `json:"status"`
	Country        string   `json:"country,omitempty"`
	BanReason      string   `json:"ban_reason,omitempty"`
	CreatedAt      string   `json:"created_at,omitempty"`
	Online         bool     `json:"online,omitempty"`
	PresenceStatus string   `json:"presence_status,omitempty"`
	MatchedBy      []string `json:"matched_by,omitempty"`
}

func (s *Server) handleStaffPlayers(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx := r.Context()
	role, _ := ctx.Value(staffRoleKey{}).(string)
	if role != "admin" && role != "moderator" {
		writeError(w, http.StatusForbidden, "moderation access required")
		return
	}
	var in struct {
		Q      string `json:"q"`
		After  string `json:"after"`
		Limit  int    `json:"limit"`
		Status string `json:"status"`
	}
	if !decodeSmall(w, r, &in) {
		return
	}
	q := strings.TrimSpace(in.Q)
	after := strings.TrimSpace(in.After)
	statusFilter := strings.ToLower(strings.TrimSpace(in.Status))
	if statusFilter == "" {
		statusFilter = "all"
	}
	limit := in.Limit
	if limit <= 0 || limit > 250 {
		limit = 100
	}

	bansByID := map[string]store.Ban{}
	var allBans []store.Ban
	if s.DB != nil {
		if bans, err := s.DB.ListBans(ctx, 500); err == nil {
			allBans = bans
			for _, b := range bans {
				if b.Banned {
					bansByID[b.AccountID] = b
				}
			}
		}
	}

	rows := []staffPlayerRow{}
	seen := map[string]bool{}
	nextAfter := ""

	if q != "" {
		if s.Moderation != nil {
			searchTerm := strings.TrimPrefix(q, "@")
			found, err := s.Moderation.SearchAccounts(ctx, searchTerm, limit)
			if err == nil {
				for _, a := range found {
					if seen[a.ID] {
						continue
					}
					seen[a.ID] = true
					row := staffPlayerRow{
						AccountID:   a.ID,
						DisplayName: a.DisplayName,
						Status:      a.Status,
						BanReason:   a.BanReason,
						MatchedBy:   a.MatchedSubjects,
					}
					if role == "admin" {
						row.Email = a.Email
					}
					if !a.CreatedAt.IsZero() {
						row.CreatedAt = a.CreatedAt.UTC().Format(time.RFC3339)
					}
					if row.Status == "" {
						row.Status = "active"
					}
					if b, ok := bansByID[a.ID]; ok {
						row.Status = "banned"
						if row.BanReason == "" {
							row.BanReason = b.Reason
						}
					}
					if s.Identity != nil {
						if full, err := s.Identity.GetAccount(ctx, a.ID); err == nil {
							row.Handle = full.Handle
							if row.Country == "" {
								row.Country = full.Country
							}
						}
					}
					rows = append(rows, row)
				}
			}
		}
		// Supplement with directory handle/display-name matching if needed.
		if dir, ok := s.Identity.(staffDirectoryLister); ok && len(rows) < limit {
			needle := strings.ToLower(strings.TrimPrefix(q, "@"))
			if list, _, err := dir.ListDirectory(ctx, "", 250); err == nil {
				for _, a := range list {
					if seen[a.ID] {
						continue
					}
					if strings.Contains(strings.ToLower(a.Handle), needle) ||
						strings.Contains(strings.ToLower(a.DisplayName), needle) ||
						strings.Contains(strings.ToLower(a.ID), needle) {
						seen[a.ID] = true
						status := "active"
						banReason := ""
						if b, banned := bansByID[a.ID]; banned {
							status = "banned"
							banReason = b.Reason
						}
						rows = append(rows, staffPlayerRow{
							AccountID:   a.ID,
							Handle:      a.Handle,
							DisplayName: a.DisplayName,
							Status:      status,
							Country:     a.Country,
							BanReason:   banReason,
						})
						if len(rows) >= limit {
							break
						}
					}
				}
			}
		}
	} else if statusFilter == "banned" {
		for _, b := range allBans {
			if !b.Banned || seen[b.AccountID] {
				continue
			}
			seen[b.AccountID] = true
			row := staffPlayerRow{
				AccountID: b.AccountID,
				Status:    "banned",
				BanReason: b.Reason,
			}
			if s.Identity != nil {
				if acct, err := s.Identity.GetAccount(ctx, b.AccountID); err == nil {
					row.Handle = acct.Handle
					row.DisplayName = acct.DisplayName
					row.Country = acct.Country
					if role == "admin" {
						row.Email = acct.Email
					}
				}
			}
			rows = append(rows, row)
			if len(rows) >= limit {
				break
			}
		}
	} else {
		dir, ok := s.Identity.(staffDirectoryLister)
		if !ok {
			writeError(w, http.StatusServiceUnavailable, "account directory unavailable")
			return
		}
		list, next, err := dir.ListDirectory(ctx, after, limit)
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "account directory unavailable")
			return
		}
		nextAfter = next
		for _, a := range list {
			if seen[a.ID] {
				continue
			}
			seen[a.ID] = true
			status := "active"
			banReason := ""
			if b, banned := bansByID[a.ID]; banned {
				status = "banned"
				banReason = b.Reason
			}
			rows = append(rows, staffPlayerRow{
				AccountID:   a.ID,
				Handle:      a.Handle,
				DisplayName: a.DisplayName,
				Status:      status,
				Country:     a.Country,
				BanReason:   banReason,
			})
		}
		// Include currently banned accounts on the first page when listing all accounts.
		if after == "" && statusFilter == "all" {
			for _, b := range allBans {
				if !b.Banned || seen[b.AccountID] {
					continue
				}
				seen[b.AccountID] = true
				row := staffPlayerRow{
					AccountID: b.AccountID,
					Status:    "banned",
					BanReason: b.Reason,
				}
				if s.Identity != nil {
					if acct, err := s.Identity.GetAccount(ctx, b.AccountID); err == nil {
						row.Handle = acct.Handle
						row.DisplayName = acct.DisplayName
						row.Country = acct.Country
					}
				}
				rows = append(rows, row)
			}
		}
	}

	// Enrich with live presence status.
	if s.DB != nil && len(rows) > 0 {
		ids := make([]string, 0, len(rows))
		for _, row := range rows {
			ids = append(ids, row.AccountID)
		}
		if statuses, err := s.DB.CommunityStatuses(ctx, ids); err == nil {
			for i := range rows {
				if st, ok := statuses[rows[i].AccountID]; ok {
					ps := st.Status()
					rows[i].PresenceStatus = ps
					rows[i].Online = ps == "online" || ps == "away" || ps == "dnd"
				}
			}
		}
	}

	// Apply status filter uniformly.
	if statusFilter == "active" || statusFilter == "banned" || statusFilter == "online" {
		filtered := make([]staffPlayerRow, 0, len(rows))
		for _, row := range rows {
			switch statusFilter {
			case "active":
				if row.Status == "active" {
					filtered = append(filtered, row)
				}
			case "banned":
				if row.Status == "banned" {
					filtered = append(filtered, row)
				}
			case "online":
				if row.Online {
					filtered = append(filtered, row)
				}
			}
		}
		rows = filtered
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"accounts":   rows,
		"next_after": nextAfter,
	})
}

type staffViolationRow struct {
	ID           string `json:"id"`
	ReporterID   string `json:"reporter_id"`
	ReporterName string `json:"reporter_name,omitempty"`
	SubjectID    string `json:"subject_id"`
	SubjectName  string `json:"subject_name,omitempty"`
	Kind         string `json:"kind"`
	Detail       string `json:"detail"`
	Status       string `json:"status"`
	Resolution   string `json:"resolution,omitempty"`
	ResolvedBy   string `json:"resolved_by,omitempty"`
	CreatedAt    string `json:"created_at,omitempty"`
	ResolvedAt   string `json:"resolved_at,omitempty"`
}

func (s *Server) handleStaffViolations(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx := r.Context()
	role, _ := ctx.Value(staffRoleKey{}).(string)
	if role != "admin" && role != "moderator" {
		writeError(w, http.StatusForbidden, "moderation access required")
		return
	}
	if s.Moderation == nil {
		writeError(w, http.StatusServiceUnavailable, "moderation service unavailable")
		return
	}
	var in struct {
		Action     string `json:"action"`
		Status     string `json:"status"`
		ID         string `json:"id"`
		Resolution string `json:"resolution"`
	}
	if !decodeSmall(w, r, &in) {
		return
	}
	action := strings.ToLower(strings.TrimSpace(in.Action))
	if action == "" {
		action = "list"
	}

	switch action {
	case "list":
		st := strings.ToLower(strings.TrimSpace(in.Status))
		query := "open"
		switch st {
		case "resolved":
			query = "resolved"
		case "all":
			query = ""
		default:
			query = "open"
		}
		reports, err := s.Moderation.ListReports(ctx, query, 200)
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "violation queue unavailable")
			return
		}
		out := make([]staffViolationRow, 0, len(reports))
		for _, rep := range reports {
			row := staffViolationRow{
				ID:           rep.ID,
				ReporterID:   rep.ReporterID,
				ReporterName: rep.ReporterName,
				SubjectID:    rep.SubjectID,
				SubjectName:  rep.SubjectName,
				Kind:         rep.Kind,
				Detail:       rep.Detail,
				Status:       rep.Status,
				Resolution:   rep.Resolution,
				ResolvedBy:   rep.ResolvedBy,
			}
			if !rep.CreatedAt.IsZero() {
				row.CreatedAt = rep.CreatedAt.UTC().Format(time.RFC3339)
			}
			if !rep.ResolvedAt.IsZero() {
				row.ResolvedAt = rep.ResolvedAt.UTC().Format(time.RFC3339)
			}
			out = append(out, row)
		}
		writeJSON(w, http.StatusOK, map[string]any{"violations": out})
	case "resolve":
		id := strings.TrimSpace(in.ID)
		resolution := strings.TrimSpace(in.Resolution)
		if id == "" || resolution == "" || len(resolution) > 1024 {
			writeError(w, http.StatusBadRequest, "violation id and resolution are required")
			return
		}
		err := s.Moderation.ResolveReport(ctx, id, resolution, tok.AccountID)
		switch {
		case errors.Is(err, core.ErrNotFound):
			writeError(w, http.StatusNotFound, "violation report not found")
			return
		case errors.Is(err, core.ErrConflict):
			writeError(w, http.StatusConflict, "violation report already resolved")
			return
		case err != nil:
			writeError(w, http.StatusBadGateway, "could not resolve violation report")
			return
		}
		if s.DB != nil {
			_ = s.DB.AddAudit(ctx, tok.AccountID, "report.resolve", fmt.Sprintf("report=%s resolution=%q", id, resolution))
		}
		s.recordActivity(ctx, "moderation", "violation.resolve", "", tok.AccountID, fmt.Sprintf("Resolved violation report %s", id), map[string]string{"report_id": id})
		writeJSON(w, http.StatusOK, map[string]any{"resolved": true, "id": id})
	default:
		writeError(w, http.StatusBadRequest, "unsupported action")
	}
}
