package api

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/openpak/website/internal/logstore"
	"github.com/openpak/website/internal/rewards"
	"github.com/openpak/website/internal/store"
	"github.com/openpak/website/internal/support"
)

type staffLogSource interface {
	RecentErrors() []logstore.ServiceError
	RecentAnomalies(includeAdmin bool) []logstore.ServiceAnomaly
}

type activityDetailField struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Mono  bool   `json:"mono,omitempty"`
}

type activityDetails struct {
	Category  string                `json:"category,omitempty"`
	Action    string                `json:"action,omitempty"`
	Source    string                `json:"source,omitempty"`
	Actor     string                `json:"actor,omitempty"`
	Subject   string                `json:"subject,omitempty"`
	AccountID string                `json:"account_id,omitempty"`
	Delta     *int64                `json:"delta,omitempty"`
	Fields    []activityDetailField `json:"fields,omitempty"`
	Hint      string                `json:"hint,omitempty"`
}

type activityRow struct {
	InvestigationID string           `json:"investigation_id,omitempty"`
	At              time.Time        `json:"at"`
	Kind            string           `json:"kind"`
	Message         string           `json:"message"`
	Details         *activityDetails `json:"details,omitempty"`
}

var serviceName = regexp.MustCompile("^[a-zA-Z0-9_@.-]{1,120}$")

// isSyntheticActor reports whether id is a non-account audit/ticket label
// (e.g. "api-key", "Pakka", "pakka:timeout", "user (discord:123)") that must
// not be sent to Identity.GetAccount.
func isSyntheticActor(id string) bool {
	if strings.ContainsAny(id, " \t():") {
		return true
	}
	switch strings.ToLower(id) {
	case "api-key", "pakka", "system", "admin", "staff":
		return true
	}
	return false
}

// recordActivity appends a small diagnostic event for Community Staff -> Activity logs.
// Callers must never pass passwords, tokens, email addresses, or raw IP addresses.
func (s *Server) recordActivity(ctx context.Context, kind, action, accountID, actorID, summary string, detail map[string]string) {
	if s == nil || s.DB == nil {
		return
	}
	_ = s.DB.RecordStaffActivity(ctx, store.StaffActivityEvent{
		Kind:      kind,
		Action:    action,
		AccountID: accountID,
		ActorID:   actorID,
		Summary:   summary,
		Detail:    detail,
	})
}

func (s *Server) handleStaffLogs(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	rows, missing, ok := s.staffActivityRows(ctx, tok)
	if !ok {
		writeError(w, 403, "staff access required")
		return
	}
	writeJSON(w, 200, map[string]any{"events": rows, "unavailable": missing})
}

func (s *Server) staffActivityRows(ctx context.Context, tok store.APIToken) ([]activityRow, []string, bool) {
	a, ok := s.Chat.StaffActivity(ctx, tok.AccountID)
	if !ok {
		return nil, nil, false
	}
	admin := slices.Contains(a.Scopes, "admin") && slices.Contains(s.AdminIDs, tok.AccountID)
	hasMod := slices.Contains(a.Scopes, "moderation")
	hasServices := admin || slices.Contains(a.Scopes, "services")

	rows := []activityRow{}
	missing := []string{}
	addMissing := func(name string) {
		if !slices.Contains(missing, name) {
			missing = append(missing, name)
		}
	}

	// Per-request account handle lookup cache so repeated references avoid extra RPCs.
	handleCache := map[string]string{}
	activeCache := map[string]bool{}
	resolveHandle := func(id string) string {
		id = strings.TrimSpace(id)
		if id == "" || s.Identity == nil || isSyntheticActor(id) {
			return ""
		}
		if h, seen := handleCache[id]; seen {
			return h
		}
		user, err := s.Identity.GetAccount(ctx, id)
		if err != nil || user.ID == "" {
			handleCache[id] = ""
			return ""
		}
		activeCache[id] = user.Status == "active"
		if user.Handle == "" {
			handleCache[id] = ""
			return ""
		}
		h := "@" + strings.TrimPrefix(user.Handle, "@")
		handleCache[id] = h
		return h
	}
	displayAccount := func(id string) string {
		if h := resolveHandle(id); h != "" {
			return h
		}
		id = strings.TrimSpace(id)
		if len(id) > 8 {
			return "account " + id[:8]
		}
		if id != "" {
			return "account " + id
		}
		return "unknown account"
	}

	// 1. Channel moderation events (authorized managed channels from chat).
	if hasMod {
		verbs := map[string]string{
			"remove":     "Post removed",
			"dismiss":    "Report dismissed",
			"pin":        "Post pinned",
			"unpin":      "Post unpinned",
			"warn":       "Warning issued",
			"restrict":   "Restriction applied",
			"restore":    "Access restored",
			"reverse":    "Decision reversed",
			"uphold":     "Decision upheld",
			"slow":       "Slow mode changed",
			"channel":    "Permissions changed",
			"category":   "Category settings changed",
			"allow_role": "Role access allowed",
			"deny_role":  "Role access denied",
			"pakka_ban":  "Automated moderation action",
		}
		for _, e := range a.Events {
			verb := verbs[e.Action]
			if verb == "" {
				continue
			}
			actorLabel := resolveHandle(e.Actor)
			if actorLabel == "" && e.Action == "pakka_ban" {
				actorLabel = "Pakka"
			}
			subjectLabel := resolveHandle(e.Subject)
			fields := []activityDetailField{
				{Label: "Channel", Value: "#" + e.Channel, Mono: true},
				{Label: "Action", Value: verb},
			}
			if e.Detail != "" {
				fields = append(fields, activityDetailField{Label: "Parameter", Value: e.Detail, Mono: true})
			}
			if e.Post > 0 {
				fields = append(fields, activityDetailField{Label: "Post ID", Value: "#" + strconv.FormatInt(e.Post, 10), Mono: true})
			}
			rows = append(rows, activityRow{
				At:      e.At,
				Kind:    "moderation",
				Message: verb + " in #" + e.Channel,
				Details: &activityDetails{
					Category:  "Channel Moderation",
					Action:    "moderation." + e.Action,
					Source:    "chat",
					Actor:     actorLabel,
					Subject:   subjectLabel,
					AccountID: e.Subject,
					Fields:    fields,
					Hint:      "Open Staff -> Roles & Permissions channel audit or the channel moderation queue for full context.",
				},
			})
		}
	}

	// Shared admin_audit fetch (used by services, moderation, and admin).
	var audit []store.AuditEntry
	var auditLoaded bool
	if hasServices || hasMod || admin {
		var err error
		audit, err = s.DB.ListAudit(ctx, 500)
		if err != nil {
			if hasServices {
				addMissing("Service changes")
			}
		} else {
			auditLoaded = true
		}
	}

	// 2. Service errors, anomalies, manual service operations, and crash reports.
	if hasServices {
		if s.StaffLogs == nil {
			addMissing("Server errors")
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
					Details: &activityDetails{
						Category: "Service Anomaly",
						Action:   anom.Code,
						Source:   "logstore",
						Subject:  anom.DisplayService,
						Fields: []activityDetailField{
							{Label: "Service Unit", Value: anom.Service, Mono: true},
							{Label: "Anomaly Code", Value: anom.Code, Mono: true},
							{Label: "Severity", Value: sevWord},
							{Label: "Occurrences", Value: strconv.Itoa(anom.Count)},
							{Label: "Audience", Value: string(anom.Audience)},
							{Label: "UTC Minute", Value: anom.At.UTC().Truncate(time.Minute).Format("2006-01-02 15:04 UTC"), Mono: true},
						},
						Hint: fmt.Sprintf("Inspect full raw lines for %s in Admin -> Service Logs around this UTC minute.", anom.Service),
					},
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
				rows = append(rows, activityRow{
					At:      e.At,
					Kind:    "error",
					Message: e.Service + " " + label,
					Details: &activityDetails{
						Category: "Service Error",
						Action:   "service.error",
						Source:   "logstore",
						Subject:  e.Service,
						Fields: []activityDetailField{
							{Label: "Service Unit", Value: e.Service, Mono: true},
							{Label: "Error Count", Value: strconv.Itoa(e.Count)},
							{Label: "UTC Minute", Value: e.At.UTC().Truncate(time.Minute).Format("2006-01-02 15:04 UTC"), Mono: true},
						},
						Hint: fmt.Sprintf("Open Admin -> Service Logs filtered to %s (level ERROR) to inspect exact stack traces or messages.", e.Service),
					},
				})
			}
		}

		if auditLoaded {
			for _, e := range audit {
				action := strings.TrimSuffix(e.Action, ".failed")
				verb := map[string]string{
					"service.restart": "restarted",
					"service.start":   "started",
					"service.stop":    "stopped",
					"service.update":  "updated",
				}[action]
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
				outcome := "Succeeded"
				if action != e.Action {
					text = name + " manual " + strings.TrimPrefix(action, "service.") + " failed"
					kind = "error"
					outcome = "Failed"
				}
				var actorLabel string
				if admin {
					actorLabel = resolveHandle(e.ActorID)
				}
				rows = append(rows, activityRow{
					At:      e.CreatedAt,
					Kind:    kind,
					Message: text,
					Details: &activityDetails{
						Category: "Service Operation",
						Action:   e.Action,
						Source:   "admin_audit",
						Actor:    actorLabel,
						Subject:  name,
						Fields: []activityDetailField{
							{Label: "Service", Value: name, Mono: true},
							{Label: "Operation", Value: strings.TrimPrefix(action, "service.")},
							{Label: "Outcome", Value: outcome},
						},
						Hint: "Check Admin -> Services or Admin -> Service Logs if the unit failed to restart cleanly.",
					},
				})
			}
		}

		// Recent crash reports help developers and admins pinpoint client/console issues quickly.
		if crashes, err := s.DB.ListCrashes(ctx, store.CrashFilter{}, 25); err == nil {
			for _, c := range crashes {
				srcLabel := store.CrashSourceLabel(c.Source)
				msg := srcLabel + " crash report"
				if c.ErrorCode != "" {
					msg += " (" + c.ErrorCode + ")"
				}
				if c.TitleID != "" {
					msg += " · " + c.TitleID
				}
				kind := "error"
				status := "Open"
				if c.Resolved {
					kind = "service"
					status = "Resolved"
				}
				fields := []activityDetailField{
					{Label: "Crash ID", Value: "#" + strconv.FormatInt(c.ID, 10), Mono: true},
					{Label: "Source", Value: srcLabel},
					{Label: "Status", Value: status},
				}
				if c.Version != "" {
					fields = append(fields, activityDetailField{Label: "Version", Value: c.Version, Mono: true})
				}
				if c.OS != "" {
					fields = append(fields, activityDetailField{Label: "OS", Value: c.OS})
				}
				if c.TitleID != "" {
					fields = append(fields, activityDetailField{Label: "Title ID", Value: c.TitleID, Mono: true})
				}
				if c.ErrorCode != "" {
					fields = append(fields, activityDetailField{Label: "Error Code", Value: c.ErrorCode, Mono: true})
				}
				if c.Signature != "" {
					fields = append(fields, activityDetailField{Label: "Signature", Value: c.Signature, Mono: true})
				}
				if c.TicketID > 0 {
					fields = append(fields, activityDetailField{Label: "Linked Ticket", Value: "#" + strconv.FormatInt(c.TicketID, 10), Mono: true})
				}
				var subject, accountID string
				if admin && c.AccountID != "" {
					accountID = c.AccountID
					subject = displayAccount(c.AccountID)
				}
				if admin && c.Message != "" {
					summary := strings.TrimSpace(c.Message)
					if len(summary) > 180 {
						summary = summary[:180] + "…"
					}
					fields = append(fields, activityDetailField{Label: "Summary", Value: summary})
				}
				at := c.CreatedAt
				if at.IsZero() {
					at = c.ReceivedAt
				}
				rows = append(rows, activityRow{
					At:      at,
					Kind:    kind,
					Message: msg,
					Details: &activityDetails{
						Category:  "Crash Report",
						Action:    "crash.reported",
						Source:    "crashes",
						Subject:   subject,
						AccountID: accountID,
						Fields:    fields,
						Hint:      "Group matching signatures in Admin -> Crashes to see affected versions and frequency.",
					},
				})
			}
		}
	}

	// 3. Account & community moderation actions from admin_audit (visible to moderators and admins).
	if (hasMod || admin) && auditLoaded {
		for _, e := range audit {
			row, ok := formatModerationAuditRow(e, resolveHandle, displayAccount)
			if ok {
				rows = append(rows, row)
			}
		}
	}

	// 4. Rewards ledger (points earned/spent/adjusted/reversed) & rewards flags (verified admin).
	if admin && s.Rewards != nil && s.Rewards.AdminKey != "" {
		ledger, err := s.Rewards.AdminLedger(ctx, tok.AccountID, 80)
		if err != nil {
			addMissing("Rewards activity")
		} else {
			for _, entry := range ledger {
				rows = append(rows, s.formatRewardsLedgerRow(ctx, entry, resolveHandle, displayAccount))
			}
		}
		if flags, err := s.Rewards.AdminFlags(ctx, tok.AccountID, true); err == nil {
			for i, f := range flags {
				if i >= 20 {
					break
				}
				rows = append(rows, formatRewardsFlagRow(f, resolveHandle, displayAccount))
			}
		}
	}

	// 5. Small recorded diagnostic activities (staff_activity table).
	if admin || hasServices {
		if acts, err := s.DB.ListStaffActivity(ctx, 100); err == nil {
			for _, ev := range acts {
				if !admin && (ev.AccountID != "" || (ev.Kind != "service" && ev.Kind != "error")) {
					continue
				}
				rows = append(rows, formatStaffActivityRow(ev, resolveHandle, displayAccount))
			}
		}
	}

	// 6. Admin-only account, Discord link, ticket, and avatar events.
	if admin {
		if auditLoaded {
			for _, e := range audit {
				if row, ok := formatAdminExtraAuditRow(e, resolveHandle, displayAccount); ok {
					rows = append(rows, row)
				}
			}
		}

		if tickets, err := s.DB.ListTickets(ctx, store.TicketFilter{}, 25); err == nil {
			for _, t := range tickets {
				subject := displayAccount(t.AccountID)
				if t.AccountID == "" && t.DisplayName != "" {
					subject = t.DisplayName
				}
				at := t.UpdatedAt
				if at.IsZero() {
					at = t.CreatedAt
				}
				fields := []activityDetailField{
					{Label: "Ticket ID", Value: "#" + strconv.FormatInt(t.ID, 10), Mono: true},
					{Label: "Status", Value: t.Status},
					{Label: "Category", Value: t.Category},
					{Label: "Messages", Value: strconv.Itoa(t.Messages)},
				}
				if t.Assignee != "" {
					fields = append(fields, activityDetailField{Label: "Assignee", Value: displayAccount(t.Assignee)})
				}
				rows = append(rows, activityRow{
					At:      at,
					Kind:    "account",
					Message: fmt.Sprintf("Ticket #%d (%s · %s): %s", t.ID, t.Status, t.Category, t.Subject),
					Details: &activityDetails{
						Category:  "Support Ticket",
						Action:    "ticket." + t.Status,
						Source:    "tickets",
						Subject:   subject,
						AccountID: t.AccountID,
						Fields:    fields,
						Hint:      "Open Staff -> Tickets to inspect the full thread, internal notes, and attachments.",
					},
				})
			}
		}

		media, err := s.DB.RecentAvatars(ctx)
		if err != nil {
			addMissing("Avatar changes")
		}
		for _, m := range media {
			handle := resolveHandle(m.AccountID)
			if handle == "" || !activeCache[m.AccountID] {
				continue
			}
			rows = append(rows, activityRow{
				At:      m.UpdatedAt,
				Kind:    "account",
				Message: handle + " changed their avatar",
				Details: &activityDetails{
					Category:  "Avatar Updated",
					Action:    "account.avatar.update",
					Source:    "media",
					Actor:     handle,
					Subject:   handle,
					AccountID: m.AccountID,
					Fields: []activityDetailField{
						{Label: "Media Kind", Value: m.Kind, Mono: true},
						{Label: "Updated At", Value: m.UpdatedAt.UTC().Format(time.RFC3339), Mono: true},
					},
					Hint: "If the user reports a stale avatar, clients cache avatar URLs briefly and refresh on next profile fetch.",
				},
			})
		}
	}

	if (hasMod || admin) && s.Support != nil {
		if bridge, ok := s.Support.Bridge.(*support.PakkaBridge); ok && bridge != nil {
			allowed := s.Chat.ManagedStaffStreams(ctx, tok.AccountID)
			if notices, ok := pakkaActivity(ctx, bridge, allowed); ok {
				rows = append(rows, notices...)
			} else {
				addMissing("Pakka")
			}
		}
	}
	slices.SortStableFunc(rows, func(a, b activityRow) int { return b.At.Compare(a.At) })
	rows = rows[:min(len(rows), 200)]
	if hasServices {
		for i := range rows {
			if rows[i].Kind == "error" {
				if _, _, restricted := investigationBrief(rows[i]); admin || !restricted {
					rows[i].InvestigationID = activityID(rows[i])
				}
			}
		}
	}
	return rows, missing, true
}

func (s *Server) formatRewardsLedgerRow(ctx context.Context, e rewards.AdminLedgerEntry, resolveHandle, displayAccount func(string) string) activityRow {
	subject := displayAccount(e.AccountID)
	actor := resolveHandle(e.Actor)
	if actor == "" && e.Actor != "" {
		actor = displayAccount(e.Actor)
	}
	delta := e.Delta
	absDelta := delta
	if absDelta < 0 {
		absDelta = -absDelta
	}

	refLabel := strings.TrimSpace(e.RefLabel)
	if refLabel == "" && (e.Source == "play" || e.Source == "new_title") && e.Ref != "" && s.SaveTitle != nil {
		if name, _ := s.SaveTitle(ctx, "", e.Ref); name != "" {
			refLabel = name
		}
	}

	sourceLabel := map[string]string{
		"play":      "Play time",
		"new_title": "New game bonus",
		"checkin":   "Daily check-in",
		"friend":    "Friend bonus",
		"mission":   "Mission claim",
		"game":      "Game activity",
		"history":   "Play history",
		"redeem":    "Shop redemption",
		"revoke":    "Redemption refund",
		"admin":     "Admin adjustment",
	}[e.Source]
	if sourceLabel == "" {
		sourceLabel = e.Source
	}

	var msg, category, hint string
	switch e.Kind {
	case "earn":
		category = "Points Earned"
		if refLabel != "" {
			msg = fmt.Sprintf("%s earned +%d pts (%s · %s)", subject, absDelta, sourceLabel, refLabel)
		} else {
			msg = fmt.Sprintf("%s earned +%d pts (%s)", subject, absDelta, sourceLabel)
		}
		hint = "Points are credited idempotently per event. If a user expected more points, check daily caps or whether rewards are paused/frozen on their player card."
	case "spend":
		category = "Points Spent"
		target := refLabel
		if target == "" {
			target = e.Ref
		}
		if target != "" {
			msg = fmt.Sprintf("%s spent %d pts on %s", subject, absDelta, target)
		} else {
			msg = fmt.Sprintf("%s spent %d pts in the rewards shop", subject, absDelta)
		}
		hint = "Check Owned Items / Equipped slots on the player card if the user reports a missing item or theme."
	case "reverse":
		category = "Points Refunded"
		who := actor
		if who == "" {
			who = "Staff"
		}
		target := refLabel
		if target == "" {
			target = e.Ref
		}
		if target != "" {
			msg = fmt.Sprintf("%s refunded +%d pts to %s (%s)", who, absDelta, subject, target)
		} else {
			msg = fmt.Sprintf("%s refunded +%d pts to %s", who, absDelta, subject)
		}
		hint = "Refund resulted from a revoked redemption; the revoked item slot was cleared."
	default: // "adjust"
		category = "Points Adjusted"
		who := actor
		if who == "" {
			who = "Staff"
		}
		sign := "+"
		if delta < 0 {
			sign = "-"
		}
		msg = fmt.Sprintf("%s adjusted %s by %s%d pts", who, subject, sign, absDelta)
		if e.Ref != "" {
			msg += " (" + e.Ref + ")"
		}
		hint = "Manual staff adjustment recorded in the rewards ledger and admin audit log."
	}

	deltaStr := fmt.Sprintf("%+d pts", delta)
	walletStatus := "Active"
	if e.Frozen {
		walletStatus = "Frozen"
		hint = "This account's rewards wallet is currently frozen. " + hint
	}

	fields := []activityDetailField{
		{Label: "Points Change", Value: deltaStr, Mono: true},
		{Label: "Current Balance", Value: fmt.Sprintf("%d pts", e.Balance), Mono: true},
		{Label: "Transaction", Value: e.Kind},
		{Label: "Source", Value: sourceLabel},
	}
	if refLabel != "" {
		fields = append(fields, activityDetailField{Label: "Item / Mission", Value: refLabel})
	}
	if e.Ref != "" {
		fields = append(fields, activityDetailField{Label: "Reference", Value: e.Ref, Mono: true})
	}
	fields = append(fields,
		activityDetailField{Label: "Wallet Status", Value: walletStatus},
		activityDetailField{Label: "Ledger ID", Value: "#" + strconv.FormatInt(e.ID, 10), Mono: true},
	)

	if actor == "" && (e.Kind == "earn" || e.Kind == "spend") {
		actor = subject
	}

	return activityRow{
		At:      e.CreatedAt,
		Kind:    "rewards",
		Message: msg,
		Details: &activityDetails{
			Category:  category,
			Action:    "rewards." + e.Kind + "." + e.Source,
			Source:    "rewards",
			Actor:     actor,
			Subject:   subject,
			AccountID: e.AccountID,
			Delta:     &delta,
			Fields:    fields,
			Hint:      hint,
		},
	}
}

func formatRewardsFlagRow(f rewards.Flag, resolveHandle, displayAccount func(string) string) activityRow {
	subject := displayAccount(f.AccountID)
	status := "Open"
	msg := fmt.Sprintf("%s flagged in rewards: %s", subject, f.Reason)
	if f.ResolvedAt != nil {
		status = "Resolved"
		if f.ResolvedBy != "" {
			if by := resolveHandle(f.ResolvedBy); by != "" {
				status = "Resolved by " + by
			}
		}
		msg = fmt.Sprintf("%s rewards flag resolved: %s", subject, f.Reason)
	}
	fields := []activityDetailField{
		{Label: "Flag ID", Value: "#" + strconv.FormatInt(f.ID, 10), Mono: true},
		{Label: "Reason", Value: f.Reason, Mono: true},
		{Label: "Status", Value: status},
	}
	if d := strings.TrimSpace(f.Detail); d != "" && d != "{}" {
		if len(d) > 220 {
			d = d[:220] + "…"
		}
		fields = append(fields, activityDetailField{Label: "Flag Detail", Value: d, Mono: true})
	}
	return activityRow{
		At:      f.RaisedAt,
		Kind:    "rewards",
		Message: msg,
		Details: &activityDetails{
			Category:  "Rewards Flag",
			Action:    "rewards.flag." + f.Reason,
			Source:    "rewards",
			Subject:   subject,
			AccountID: f.AccountID,
			Fields:    fields,
			Hint:      "Held metric events or cap anomalies wait in Admin -> Rewards until reviewed and resolved.",
		},
	}
}

func formatStaffActivityRow(ev store.StaffActivityEvent, resolveHandle, displayAccount func(string) string) activityRow {
	subject := ""
	if ev.AccountID != "" {
		subject = displayAccount(ev.AccountID)
	}
	actor := ""
	if ev.ActorID != "" {
		actor = resolveHandle(ev.ActorID)
		if actor == "" {
			actor = displayAccount(ev.ActorID)
		}
	}
	msg := ev.Summary
	if subject != "" && !strings.Contains(msg, subject) && strings.HasPrefix(msg, "@user ") {
		msg = subject + strings.TrimPrefix(msg, "@user")
	}

	category := activityCategoryFor(ev.Kind, ev.Action)
	source := "website"
	if strings.HasPrefix(ev.Action, "rewards.") {
		source = "rewards"
	}

	keys := make([]string, 0, len(ev.Detail))
	for k := range ev.Detail {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	fields := make([]activityDetailField, 0, len(keys))
	for _, k := range keys {
		v := strings.TrimSpace(ev.Detail[k])
		if v == "" {
			continue
		}
		mono := k == "code" || k == "status" || k == "item" || k == "mission" || k == "period" ||
			k == "slot" || k == "namespace" || k == "unit" || k == "error_code" || k == "action"
		fields = append(fields, activityDetailField{
			Label: prettyDetailKey(k),
			Value: v,
			Mono:  mono,
		})
	}

	return activityRow{
		At:      ev.CreatedAt,
		Kind:    ev.Kind,
		Message: msg,
		Details: &activityDetails{
			Category:  category,
			Action:    ev.Action,
			Source:    source,
			Actor:     actor,
			Subject:   subject,
			AccountID: ev.AccountID,
			Fields:    fields,
			Hint:      activityHintFor(ev.Action),
		},
	}
}

func formatModerationAuditRow(e store.AuditEntry, resolveHandle, displayAccount func(string) string) (activityRow, bool) {
	verb := map[string]string{
		"account.ban":        "banned",
		"account.unban":      "unbanned",
		"account.restore":    "restored",
		"community.warn":     "warned",
		"community.restrict": "restricted",
		"community.restore":  "restored community access for",
		"report.resolve":     "resolved a report",
	}[e.Action]
	if verb == "" {
		return activityRow{}, false
	}
	actor := resolveHandle(e.ActorID)
	if actor == "" && e.ActorID != "" {
		actor = displayAccount(e.ActorID)
	}
	kv := parseAuditKV(e.Detail)
	targetID := kv["account"]
	subject := ""
	if targetID != "" {
		subject = displayAccount(targetID)
	}
	who := actor
	if who == "" {
		who = "Staff"
	}
	msg := who + " " + verb
	if subject != "" {
		msg += " " + subject
	}
	if h := kv["hours"]; h != "" && h != "0" {
		msg += " (" + h + "h)"
	}

	fields := []activityDetailField{
		{Label: "Action", Value: e.Action, Mono: true},
	}
	if h := kv["hours"]; h != "" && h != "0" {
		fields = append(fields, activityDetailField{Label: "Duration", Value: h + " hours"})
	}
	if reason := kv["reason"]; reason != "" {
		fields = append(fields, activityDetailField{Label: "Reason", Value: reason})
	}
	if rep := kv["report"]; rep != "" {
		fields = append(fields, activityDetailField{Label: "Report ID", Value: rep, Mono: true})
	}
	if res := kv["resolution"]; res != "" {
		fields = append(fields, activityDetailField{Label: "Resolution", Value: res})
	}

	return activityRow{
		At:      e.CreatedAt,
		Kind:    "moderation",
		Message: msg,
		Details: &activityDetails{
			Category:  "Account Moderation",
			Action:    e.Action,
			Source:    "admin_audit",
			Actor:     actor,
			Subject:   subject,
			AccountID: targetID,
			Fields:    fields,
			Hint:      "Inspect the player card to review full moderation history, active restrictions, and bans.",
		},
	}, true
}

func formatAdminExtraAuditRow(e store.AuditEntry, resolveHandle, displayAccount func(string) string) (activityRow, bool) {
	actor := resolveHandle(e.ActorID)
	if actor == "" && e.ActorID != "" {
		actor = displayAccount(e.ActorID)
	}
	switch e.Action {
	case "discord.link", "discord.unlink", "discord.link.refused":
		kv := parseAuditKV(e.Detail)
		label := map[string]string{
			"discord.link":         "linked their Discord account",
			"discord.unlink":       "unlinked their Discord account",
			"discord.link.refused": "failed to link Discord (already linked elsewhere)",
		}[e.Action]
		who := actor
		if who == "" {
			who = "An account"
		}
		fields := []activityDetailField{{Label: "Action", Value: e.Action, Mono: true}}
		if did := kv["discord_id"]; did != "" {
			fields = append(fields, activityDetailField{Label: "Discord ID", Value: did, Mono: true})
		}
		return activityRow{
			At:      e.CreatedAt,
			Kind:    "account",
			Message: who + " " + label,
			Details: &activityDetails{
				Category:  "Discord Link",
				Action:    e.Action,
				Source:    "admin_audit",
				Actor:     actor,
				Subject:   actor,
				AccountID: e.ActorID,
				Fields:    fields,
				Hint:      "Each Discord account can only be linked to one OpenPak account at a time.",
			},
		}, true
	case "ticket.reply", "ticket.note", "ticket.close", "ticket.reopen", "ticket.assign":
		kv := parseAuditKV(e.Detail)
		tid := kv["ticket"]
		verb := map[string]string{
			"ticket.reply":  "replied to",
			"ticket.note":   "added an internal note to",
			"ticket.close":  "closed",
			"ticket.reopen": "reopened",
			"ticket.assign": "assigned",
		}[e.Action]
		who := actor
		if who == "" {
			who = "Staff"
		}
		msg := who + " " + verb + " ticket"
		if tid != "" {
			msg += " #" + tid
		}
		fields := []activityDetailField{{Label: "Action", Value: e.Action, Mono: true}}
		if tid != "" {
			fields = append(fields, activityDetailField{Label: "Ticket ID", Value: "#" + tid, Mono: true})
		}
		if asg := kv["assignee"]; asg != "" {
			fields = append(fields, activityDetailField{Label: "Assignee", Value: asg})
		}
		return activityRow{
			At:      e.CreatedAt,
			Kind:    "account",
			Message: msg,
			Details: &activityDetails{
				Category: "Support Ticket Action",
				Action:   e.Action,
				Source:   "admin_audit",
				Actor:    actor,
				Fields:   fields,
				Hint:     "Open Staff -> Tickets to inspect the full conversation.",
			},
		}, true
	}
	return activityRow{}, false
}

func parseAuditKV(detail string) map[string]string {
	out := map[string]string{}
	s := strings.TrimSpace(detail)
	for len(s) > 0 {
		eq := strings.IndexByte(s, '=')
		if eq <= 0 {
			break
		}
		key := s[:eq]
		if sp := strings.LastIndexByte(key, ' '); sp >= 0 {
			key = key[sp+1:]
		}
		s = s[eq+1:]
		var val string
		if strings.HasPrefix(s, `"`) {
			if unq, rest, ok := cutQuoted(s); ok {
				val, s = unq, strings.TrimSpace(rest)
			} else {
				val, s = strings.Trim(s, `"`), ""
			}
		} else if sp := strings.IndexByte(s, ' '); sp >= 0 {
			val, s = s[:sp], strings.TrimSpace(s[sp+1:])
		} else {
			val, s = s, ""
		}
		if key != "" {
			out[key] = val
		}
	}
	return out
}

func cutQuoted(s string) (string, string, bool) {
	if !strings.HasPrefix(s, `"`) {
		return "", s, false
	}
	var b strings.Builder
	escaped := false
	for i := 1; i < len(s); i++ {
		c := s[i]
		if escaped {
			b.WriteByte(c)
			escaped = false
			continue
		}
		if c == '\\' {
			escaped = true
			continue
		}
		if c == '"' {
			return b.String(), s[i+1:], true
		}
		b.WriteByte(c)
	}
	return "", s, false
}

func prettyDetailKey(k string) string {
	parts := strings.Split(k, "_")
	for i, p := range parts {
		switch strings.ToLower(p) {
		case "id":
			parts[i] = "ID"
		case "os":
			parts[i] = "OS"
		case "wfc":
			parts[i] = "WFC"
		case "2fa":
			parts[i] = "2FA"
		case "http":
			parts[i] = "HTTP"
		default:
			if len(p) > 0 {
				parts[i] = strings.ToUpper(p[:1]) + p[1:]
			}
		}
	}
	return strings.Join(parts, " ")
}

func activityCategoryFor(kind, action string) string {
	switch {
	case strings.HasPrefix(action, "rewards.claim"):
		return "Mission Claim"
	case strings.HasPrefix(action, "rewards.redeem"):
		return "Shop Purchase"
	case strings.HasPrefix(action, "rewards.equip"):
		return "Rewards Equip"
	case strings.HasPrefix(action, "rewards.settings"):
		return "Rewards Settings"
	case strings.HasPrefix(action, "rewards.avatar"):
		return "Rewards Avatar"
	case strings.HasPrefix(action, "account.login"):
		return "Sign-in Issue"
	case strings.HasPrefix(action, "account.register"):
		return "Account Registration"
	case strings.HasPrefix(action, "account.password"):
		return "Password Security"
	case strings.HasPrefix(action, "account.profile"):
		return "Profile Update"
	case strings.HasPrefix(action, "account.link"), strings.HasPrefix(action, "account.unlink"):
		return "Console Link"
	case strings.HasPrefix(action, "account.delete"), strings.HasPrefix(action, "account.restore"):
		return "Account Lifecycle"
	case strings.HasPrefix(action, "account.avatar"):
		return "Avatar Upload"
	default:
		switch kind {
		case "rewards":
			return "Rewards Activity"
		case "account":
			return "Account Activity"
		case "error":
			return "System Error"
		case "service":
			return "Service Activity"
		default:
			return "Activity"
		}
	}
}

func activityHintFor(action string) string {
	switch action {
	case "rewards.redeem.failed":
		return "Check the failure code (insufficient points, already owned, frozen wallet, or upstream rewards outage) to advise the player."
	case "rewards.claim.failed":
		return "Verify mission eligibility, period, and whether the account's rewards wallet is frozen or paused."
	case "rewards.settings":
		return "If a player asks why points stopped accruing, check whether 'Paused' was toggled on here."
	case "rewards.equip", "rewards.equip.failed":
		return "If an equipped theme or icon did not apply, confirm item ownership and client refresh."
	case "rewards.avatar.failed":
		return "The rewards icon was equipped, but syncing the avatar image to media storage failed."
	case "account.login.banned":
		return "Sign-in was blocked because the account is currently suspended. Check Staff moderation history for the ban reason."
	case "account.login.2fa_locked":
		return "Too many invalid 2FA codes triggered a 15-minute lockout."
	case "account.login.deletion_pending":
		return "The account is inside its deletion grace period and can still be restored via sign-in."
	case "account.link.wfc.failed":
		return "WFC pairing codes expire quickly; conflicts mean the console is already linked to another account or the account hit its console limit."
	case "account.password.change.failed", "account.password.reset.failed":
		return "Invalid current password or expired reset token; advise the user to request a fresh reset link if needed."
	case "account.avatar.failed":
		return "Avatar uploads must be PNG or JPEG images under 4 MiB."
	default:
		return ""
	}
}
