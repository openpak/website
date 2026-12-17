package logstore

import (
	"regexp"
	"strings"
	"time"
)

// AnomalySeverity is the closed severity enum accepted in [ANOMALY] log lines.
type AnomalySeverity string

const (
	SeverityWarn  AnomalySeverity = "warn"
	SeverityError AnomalySeverity = "error"
)

// AnomalyAudience is the closed audience enum controlling Staff -> Logs visibility.
type AnomalyAudience string

const (
	AudienceDev   AnomalyAudience = "dev"
	AudienceAdmin AnomalyAudience = "admin"
)

// AnomalySpec defines an allowlisted (service, code) anomaly in the closed registry.
type AnomalySpec struct {
	DisplayService string
	Label          string
	AllowWarn      bool
	AllowError     bool
	MinAudience    AnomalyAudience
}

// ServiceAnomaly is an aggregated UTC-minute anomaly bucket projected to Community Staff -> Logs.
// It carries only allowlisted registry metadata, never raw log text, IDs, player data or addresses.
type ServiceAnomaly struct {
	Service        string
	Code           string
	DisplayService string
	Label          string
	Severity       AnomalySeverity
	Audience       AnomalyAudience
	At             time.Time
	Count          int
}

type anomalyKey struct {
	service string
	code    string
}

const maxAnomalyBucketsPerAudience = 100

// Closed registry keyed by trusted ingestion service name + closed anomaly code.
// Every label, display service name, permitted severity and minimum audience lives here.
var anomalyRegistry = map[anomalyKey]AnomalySpec{
	{service: "openpak-monster-hunter-generations-ultimate", code: "mhgu_health_bridge_refused"}: {
		DisplayService: "MHGU",
		Label:          "Health bridge listener failed",
		AllowError:     true,
		MinAudience:    AudienceDev,
	},
	{service: "openpak-splatoon-3", code: "splat3_ugc_commit_rejected"}: {
		DisplayService: "Splatoon 3",
		Label:          "UGC commit rejected",
		AllowWarn:      true,
		AllowError:     true,
		MinAudience:    AudienceDev,
	},
	{service: "openpak-photon", code: "photon_bridge_reset"}: {
		DisplayService: "Photon",
		Label:          "Health bridge connection reset",
		AllowWarn:      true,
		AllowError:     true,
		MinAudience:    AudienceDev,
	},
	{service: "openpak-photon", code: "photon_presence_bad_request"}: {
		DisplayService: "Photon",
		Label:          "Room presence rejected (HTTP 400)",
		AllowWarn:      true,
		AllowError:     true,
		MinAudience:    AudienceDev,
	},
	{service: "openpak-account", code: "account_heartbeat_not_found_spike"}: {
		DisplayService: "Account",
		Label:          "Session heartbeat NotFound spike",
		AllowWarn:      true,
		AllowError:     true,
		MinAudience:    AudienceAdmin,
	},
}

// Known logger envelopes emitted by OpenPak Go and C# servers.
// Only these exact envelopes are stripped before matching the whole-message [ANOMALY] contract.
var (
	// Go log/slog text handler with no extra attrs:
	// time=2026-12-15T09:24:01.123Z level=WARN msg="[ANOMALY] code=... sev=... audience=..."
	reSlogTextEnvelope = regexp.MustCompile(`^time=\S+ level=(?:DEBUG|INFO|WARN|ERROR)(?:[+-]\d+)? msg="((?:[^"\\]|\\.)*)"$`)
	// Same slog prefix even when malformed extra attrs trail the quoted message,
	// used only to exclude malformed marker lines from generic ServiceError counts.
	reSlogAnomalyMarker = regexp.MustCompile(`^time=\S+ level=(?:DEBUG|INFO|WARN|ERROR)(?:[+-]\d+)? msg="\[ANOMALY\](?:[ \t"]|$)`)
	// Go standard log package or default slog prefix:
	// 2026/12/15 09:24:01 [ANOMALY] ...
	// 2026/12/15 09:24:01.123456 WARN [ANOMALY] ...
	reGoStdEnvelope = regexp.MustCompile(`^\d{4}/\d{2}/\d{2} \d{2}:\d{2}:\d{2}(?:\.\d{1,6})?(?: UTC)? (?:(?:DEBUG|INFO|WARN|ERROR) )?`)
	// C# OpenPak.Server.Core.Log prefix:
	// 05:50:33.061 [WRN] [Account] [t6] [ANOMALY] ...
	reCSharpEnvelope = regexp.MustCompile(`^\d{2}:\d{2}:\d{2}\.\d{3} \[(?:TRC|DBG|INF|WRN|ERR)\] \[[A-Za-z0-9_.-]{1,32}\] \[t\d+\] `)
	// RFC3339 / ISO-8601 timestamp + optional level prefix:
	// 2026-12-15T09:24:01.123Z WARN [ANOMALY] ...
	reISOEnvelope = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?(?:Z|[+-]\d{2}:\d{2}) (?:(?:DEBUG|INFO|WARN|WARNING|ERROR|ERR|WRN|INF|DBG) )?`)
	// Bare level prefix when stdout/stderr has no timestamp:
	// WARN [ANOMALY] ... / ERROR [ANOMALY] ...
	reBareLevelEnvelope = regexp.MustCompile(`^(?:DEBUG|INFO|WARN|WARNING|ERROR|ERR|WRN) `)
)

func stripLoggerEnvelope(msg string) string {
	s := strings.TrimSpace(msg)
	if m := reSlogTextEnvelope.FindStringSubmatch(s); m != nil {
		return strings.NewReplacer(`\"`, `"`, `\\`, `\`).Replace(m[1])
	}
	if loc := reGoStdEnvelope.FindStringIndex(s); loc != nil {
		return s[loc[1]:]
	}
	if loc := reCSharpEnvelope.FindStringIndex(s); loc != nil {
		return s[loc[1]:]
	}
	if loc := reISOEnvelope.FindStringIndex(s); loc != nil {
		return s[loc[1]:]
	}
	if loc := reBareLevelEnvelope.FindStringIndex(s); loc != nil {
		return s[loc[1]:]
	}
	return s
}

// isAnomalyMarker reports whether a line carries an [ANOMALY] marker after stripping
// known logger envelopes. Even malformed marker lines return true so they are excluded
// from generic ServiceError counts and cannot leak restricted occurrences.
func isAnomalyMarker(msg string) bool {
	trimmed := strings.TrimSpace(msg)
	if reSlogAnomalyMarker.MatchString(trimmed) {
		return true
	}
	s := stripLoggerEnvelope(trimmed)
	return s == "[ANOMALY]" || strings.HasPrefix(s, "[ANOMALY] ") || strings.HasPrefix(s, "[ANOMALY]\t")
}

// ParseAnomaly validates a single log line against the strict v1 contract:
//
//	[ANOMALY] code=<enum> sev=<warn|error> audience=<dev|admin>
//
// Service and timestamp come solely from trusted ingestion metadata. Unknown,
// mismatched, extra or duplicate fields are rejected. Minimum audience from
// the registry can never be downgraded by the line.
func ParseAnomaly(service, msg string) (ServiceAnomaly, bool) {
	s := stripLoggerEnvelope(msg)
	rest, ok := strings.CutPrefix(s, "[ANOMALY] ")
	if !ok || rest == "" {
		return ServiceAnomaly{}, false
	}
	parts := strings.Split(rest, " ")
	if len(parts) != 3 {
		return ServiceAnomaly{}, false
	}
	var code, sevRaw, audRaw string
	var seenCode, seenSev, seenAud bool
	for _, p := range parts {
		k, v, ok := strings.Cut(p, "=")
		if !ok || k == "" || v == "" {
			return ServiceAnomaly{}, false
		}
		switch k {
		case "code":
			if seenCode {
				return ServiceAnomaly{}, false
			}
			code, seenCode = v, true
		case "sev":
			if seenSev {
				return ServiceAnomaly{}, false
			}
			sevRaw, seenSev = v, true
		case "audience":
			if seenAud {
				return ServiceAnomaly{}, false
			}
			audRaw, seenAud = v, true
		default:
			return ServiceAnomaly{}, false
		}
	}
	if !seenCode || !seenSev || !seenAud {
		return ServiceAnomaly{}, false
	}

	spec, ok := anomalyRegistry[anomalyKey{service: service, code: code}]
	if !ok {
		return ServiceAnomaly{}, false
	}

	var sev AnomalySeverity
	switch AnomalySeverity(sevRaw) {
	case SeverityWarn:
		if !spec.AllowWarn {
			return ServiceAnomaly{}, false
		}
		sev = SeverityWarn
	case SeverityError:
		if !spec.AllowError {
			return ServiceAnomaly{}, false
		}
		sev = SeverityError
	default:
		return ServiceAnomaly{}, false
	}

	var aud AnomalyAudience
	switch AnomalyAudience(audRaw) {
	case AudienceDev:
		aud = AudienceDev
	case AudienceAdmin:
		aud = AudienceAdmin
	default:
		return ServiceAnomaly{}, false
	}
	// Never let a log line downgrade admin-only anomalies to dev visibility.
	if spec.MinAudience == AudienceAdmin {
		aud = AudienceAdmin
	}

	return ServiceAnomaly{
		Service:        service,
		Code:           code,
		DisplayService: spec.DisplayService,
		Label:          spec.Label,
		Severity:       sev,
		Audience:       aud,
	}, true
}
