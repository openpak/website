package api

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/openpak/website/internal/logstore"
	"github.com/openpak/website/internal/store"
)

type staffLogSource interface {
	RecentErrors() []logstore.ServiceError
	RecentAnomalies(includeAdmin bool) []logstore.ServiceAnomaly
}
type activityRow struct {
	At      time.Time `json:"at"`
	Kind    string    `json:"kind"`
	Message string    `json:"message"`
}

var serviceName = regexp.MustCompile("^[a-zA-Z0-9_@.-]{1,120}$")

func (s *Server) handleStaffLogs(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	rows, missing, ok := s.staffRows(ctx, tok.AccountID, "")
	if !ok {
		writeError(w, 403, "staff access required")
		return
	}
	writeJSON(w, 200, map[string]any{"events": rows, "unavailable": missing})
}

// An empty view is the combined app feed. Named Fluxer views can narrow
// existing permissions only. A server role or channel name cannot grant access.
func (s *Server) staffRows(ctx context.Context, account, view string) ([]activityRow, []string, bool) {
	a, ok := s.Chat.StaffActivity(ctx, account)
	if !ok {
		return nil, nil, false
	}
	admin := slices.Contains(a.Scopes, "admin") && slices.Contains(s.AdminIDs, account)
	moderation := slices.Contains(a.Scopes, "moderation")
	services := admin || slices.Contains(a.Scopes, "services")
	switch view {
	case "":
	case "admin-log":
		if !admin {
			return nil, nil, false
		}
	case "logs":
		if !services {
			return nil, nil, false
		}
		admin, moderation = false, false
	case "moderation":
		if !moderation {
			return nil, nil, false
		}
		admin, services = false, false
	default:
		return nil, nil, false
	}
	rows := []activityRow{}
	missing := []string{}
	if moderation {
		verbs := map[string]string{"remove": "Post removed", "dismiss": "Report dismissed", "pin": "Post pinned", "unpin": "Post unpinned", "warn": "Warning issued", "restrict": "Restriction applied", "restore": "Access restored", "reverse": "Decision reversed", "uphold": "Decision upheld", "slow": "Slow mode changed", "channel": "Permissions changed", "category": "Category settings changed", "allow_role": "Role access allowed", "deny_role": "Role access denied"}
		for _, e := range a.Events {
			if verb := verbs[e.Action]; verb != "" {
				rows = append(rows, activityRow{e.At, "moderation", verb + " in #" + e.Channel})
			}
		}
	}
	if services {
		if s.StaffLogs == nil {
			missing = append(missing, "Server errors")
		} else {
			for _, anom := range s.StaffLogs.RecentAnomalies(admin) {
				if anom.Audience == logstore.AudienceAdmin && !admin {
					continue
				}
				if anom.DisplayService == "" || anom.Label == "" || anom.Count <= 0 {
					continue
				}
				var kind, sevWord string
				switch anom.Severity {
				case logstore.SeverityError:
					kind = "error"
					sevWord = "Error"
				case logstore.SeverityWarn:
					kind = "service"
					sevWord = "Warning"
				default:
					continue
				}
				occ := "1 occurrence"
				if anom.Count > 1 {
					occ = fmt.Sprintf("%d occurrences", anom.Count)
				}
				rows = append(rows, activityRow{
					At:      anom.At,
					Kind:    kind,
					Message: fmt.Sprintf("%s · %s · %s · %s", sevWord, anom.DisplayService, anom.Label, occ),
				})
			}
			for _, e := range s.StaffLogs.RecentErrors() {
				if !serviceName.MatchString(e.Service) {
					continue
				}
				label := "reported an error"
				if e.Count > 1 {
					label = fmt.Sprintf("reported %d errors", e.Count)
				}
				rows = append(rows, activityRow{e.At, "error", e.Service + " " + label})
			}
		}
		audit, err := s.DB.ListAudit(ctx, 500)
		if err != nil {
			missing = append(missing, "Service changes")
		}
		for _, e := range audit {
			action := strings.TrimSuffix(e.Action, ".failed")
			verb := map[string]string{"service.restart": "restarted", "service.start": "started", "service.stop": "stopped", "service.update": "updated"}[action]
			if verb == "" {
				continue
			}
			_, name, _ := strings.Cut(e.Detail, "/")
			name, _, _ = strings.Cut(name, ":")
			if !serviceName.MatchString(name) {
				continue
			}
			text := name + " was " + verb + " manually"
			kind := "service"
			if action != e.Action {
				text = name + " manual " + strings.TrimPrefix(action, "service.") + " failed"
				kind = "error"
			}
			rows = append(rows, activityRow{e.CreatedAt, kind, text})
		}
	}
	if admin {
		media, err := s.DB.RecentAvatars(ctx)
		if err != nil {
			missing = append(missing, "Avatar changes")
		}
		for _, m := range media {
			user, err := s.Identity.GetAccount(ctx, m.AccountID)
			if err != nil || user.ID != m.AccountID || user.Status != "active" || user.Handle == "" {
				continue
			}
			rows = append(rows, activityRow{m.UpdatedAt, "account", "@" + strings.TrimPrefix(user.Handle, "@") + " changed their avatar"})
		}
	}
	slices.SortStableFunc(rows, func(a, b activityRow) int { return b.At.Compare(a.At) })
	return rows[:min(len(rows), 200)], missing, true
}

// FluxerActivity returns a bounded snapshot to the verified session alone.
func (s *Server) FluxerActivity(ctx context.Context, account, view string) (string, bool) {
	if view == "" {
		return "", false
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	rows, missing, ok := s.staffRows(ctx, account, view)
	if !ok || ctx.Err() != nil {
		return "", false
	}
	var out strings.Builder
	out.WriteString("**" + map[string]string{"logs": "Service activity", "admin-log": "Admin activity", "moderation": "Moderation activity"}[view] + "** · UTC")
	if len(missing) > 0 {
		out.WriteString("\nUnavailable · " + strings.Join(missing, ", "))
	}
	if len(rows) == 0 {
		out.WriteString("\nNo recent activity from available sources.")
	}
	for i, row := range rows {
		if row.At.IsZero() {
			continue
		}
		text := strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune(" ·#@._-():", r) {
				return r
			}
			return ' '
		}, row.Message)
		line := "\n`" + row.At.UTC().Format("02 Jan 15:04") + "`  " + strings.Join(strings.Fields(text), " ")
		if out.Len()+len(line) > 1800 {
			fmt.Fprintf(&out, "\n%d older entries omitted", len(rows)-i)
			break
		}
		out.WriteString(line)
	}
	return out.String(), true
}

// FluxerRoles is not an HTTP endpoint. Site admin membership is an
// additional requirement, never an independent grant of Community access.
func (s *Server) FluxerRoles(ctx context.Context) (map[string][]string, error) {
	roles, err := s.Chat.StaffRoles(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]string)
	for id, list := range roles {
		for _, role := range []string{"developer", "moderator", "admin"} {
			if slices.Contains(list, role) && (role != "admin" || slices.Contains(s.AdminIDs, id)) {
				out[id] = append(out[id], role)
			}
		}
	}
	return out, nil
}
