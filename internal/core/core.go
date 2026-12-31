// Package core is the website's only doorway to the account core: versioned
// HTTP (/v1/*) and gRPC contracts (Identity, Links, Social, Events,
// Moderation, Media). The
// website never reads core storage. Interfaces here exist so handlers and
// tests stay independent of transport details.
package core

import (
	"context"
	"errors"
	"strings"
	"time"
)

// Sentinel errors mapped from core outcomes.
var (
	ErrHandleTaken        = errors.New("handle_taken")
	ErrHandleInvalid      = errors.New("handle_invalid")
	ErrHandleReserved     = errors.New("handle_reserved")
	ErrHandleProfane      = errors.New("handle_profane")
	ErrInvalidCredentials = errors.New("core: invalid credentials")
	ErrSessionInvalid     = errors.New("core: session invalid or expired")
	ErrNotFound           = errors.New("core: not found")
	ErrConflict           = errors.New("core: conflicting state")
	ErrBlocked            = errors.New("core: blocked")
	// ErrTooSoon is a rate-limited federation call (one self-test per day).
	ErrTooSoon         = errors.New("core: too soon")
	ErrNotAllowed      = errors.New("core: interaction not allowed")
	ErrBanned          = errors.New("core: account banned")
	ErrContractPending = errors.New("core: contract not yet available (see Contract requests)")
	// ErrInvalidCode is a wrong or reused second-factor code (TOTP or recovery),
	// or a sign-in challenge that is no longer valid.
	ErrInvalidCode = errors.New("core: invalid code")
	// ErrTwoFactorLocked is the core's per-account lock after five wrong codes
	// in 15 minutes (HTTP 429, gRPC ResourceExhausted).
	ErrTwoFactorLocked = errors.New("core: too many wrong codes; try again in 15 minutes")
	// ErrSecondFactorRequired is a step-up on a 2FA account that came without
	// its code.
	ErrSecondFactorRequired = errors.New("core: second factor required")
	// ErrErasureStarted is a restore asked for after the grace period: the
	// account is being erased and can no longer come back.
	ErrErasureStarted = errors.New("core: the grace period is over; the account is being erased")
)

// DeletionPending is what Login answers when the password is right but the
// account is closed and still restorable until EraseAfter. RestoreLogin
// reopens it and signs in.
type DeletionPending struct{ EraseAfter time.Time }

func (e *DeletionPending) Error() string {
	return "core: account closed; restorable until " + e.EraseAfter.UTC().Format(time.RFC3339)
}

// LoginChallenge is what Login returns when the password was right but the
// account has two-factor authentication: no session yet, only a challenge
// (10 minutes, single use) for Login2FA.
type LoginChallenge struct{ Challenge string }

func (e *LoginChallenge) Error() string { return "core: second factor required to sign in" }

// TwoFactorSecret is a pending enrolment: the base32 secret for an
// authenticator app and the same thing as an otpauth:// URI.
type TwoFactorSecret struct {
	Secret     string
	OTPAuthURI string
}

// Session is one live core web session as reported by GET /v1/sessions.
type Session struct {
	ID        string
	CreatedAt time.Time
	ExpiresAt time.Time
}

// Account is the website's projection of the signed-in account. It is
// resolved at login and cached for the lifetime of the web request only.
type Account struct {
	ID          string
	Email       string
	DisplayName string
	Handle      string
	Bio         string
	Motto       string
	// Country and Birthday are what the console's user object carries. Empty is normal for
	// accounts created before registration collected them.
	Country  string
	Birthday string
	// Status is active, banned, deletion-pending or deleted.
	Status           string
	EmailVerified    bool
	TwoFactorEnabled bool
	// EraseAfter is set while the account is closed: the moment the erasure
	// finaliser erases it unless it is restored first.
	EraseAfter time.Time
	IsOfficial bool
}

// Friend is a friend or pending request counterparty.
type Friend struct {
	AccountID   string
	DisplayName string
	Handle      string
	IsOfficial  bool
}

// Preferences holds player-controlled opt-outs for official accounts (e.g. PakkaOfficial).
type Preferences struct {
	AccountID                 string `json:"account_id"`
	MuteOfficialNotifications bool   `json:"mute_official_notifications"`
	OptOutOfficialGifts       bool   `json:"opt_out_official_gifts"`
}

// Relationship between the viewer and another account.
type Relationship int

const (
	RelNone Relationship = iota
	RelPendingIncoming
	RelPendingOutgoing
	RelFriends
	RelBlockedBySelf
	RelBlockedByOther
)

// Link is an active adapter link (e.g. the Switch console link).
type Link struct {
	LinkID    string
	Namespace string
	SubjectID string // adapter-owned subject; website treats it as opaque
	// PublicCode is the human code the adapter published for the link (the
	// Switch friend code); empty until the adapter publishes one.
	PublicCode string
}

// Blocked is one account the viewer has blocked.
type Blocked struct {
	AccountID   string
	DisplayName string
	Handle      string
	BlockedAt   time.Time
}

// Event is a durable core invalidation event (audit trail for moderators).
type Event struct {
	Version uint64
	EventID string
	Type    string
	// AccountID is who the event is about — and, for the notifiable types, who
	// gets told. SubjectID is who or what it concerns: the requester of a
	// friend request, the id of an invitation.
	AccountID string
	Namespace string
	SubjectID string
	CreatedAt time.Time
}

// HTTP is the core's public HTTP /v1/* surface used for the web journeys
// (WEB-01): registration, verification, login, logout, recovery, sessions.
type HTTP interface {
	Register(ctx context.Context, email, password, displayName string) error
	RegisterWithProfile(ctx context.Context, email, password, displayName, handle, country, birthday string) error
	VerifyEmail(ctx context.Context, token string) error
	// Login signs in. A 2FA account answers *LoginChallenge instead of a
	// session; Login2FA finishes it.
	Login(ctx context.Context, email, password string) (coreSessionID string, err error)
	// RestoreLogin reopens a closed account within its grace period with its
	// password, then signs in exactly like Login (a 2FA account still answers
	// *LoginChallenge). ErrErasureStarted once the grace period is over.
	RestoreLogin(ctx context.Context, email, password string) (coreSessionID string, err error)
	// Login2FA completes a challenged sign-in with a TOTP code or a recovery
	// code. A wrong code or a dead challenge is ErrInvalidCode; the core's lock
	// is ErrTwoFactorLocked.
	Login2FA(ctx context.Context, challenge, code, recoveryCode string) (coreSessionID string, err error)
	// Whoami names the account behind a core session (CR-4).
	Whoami(ctx context.Context, coreSessionID string) (Account, error)
	// ResendVerification mails a fresh verification link; the answer is the
	// same whether or not one was sent.
	ResendVerification(ctx context.Context, coreSessionID string) error
	// ChangeEmail starts moving the account to a new address; nothing changes
	// until the link mailed there is confirmed. A wrong password is
	// ErrInvalidCredentials.
	ChangeEmail(ctx context.Context, coreSessionID, newEmail, password string) error
	// ConfirmEmail applies an email change from its mailed token; a bad token
	// is ErrNotFound.
	ConfirmEmail(ctx context.Context, token string) error
	// TwoFactorSetup starts enrolment (password required); ErrConflict when
	// 2FA is already on.
	TwoFactorSetup(ctx context.Context, coreSessionID, password string) (TwoFactorSecret, error)
	// TwoFactorEnable finishes enrolment with a first code and returns the ten
	// recovery codes, which are never shown again.
	TwoFactorEnable(ctx context.Context, coreSessionID, code string) (recoveryCodes []string, err error)
	// TwoFactorDisable takes the password and a current code (a recovery code counts).
	TwoFactorDisable(ctx context.Context, coreSessionID, password, code string) error
	Logout(ctx context.Context, coreSessionID string) error
	ListSessions(ctx context.Context, coreSessionID string) ([]Session, error)
	RevokeSession(ctx context.Context, coreSessionID, sessionID string) error
	ChangePassword(ctx context.Context, coreSessionID, current, next string) error
	// An empty display name leaves the current one. Country and birthday are
	// stored as sent, so an empty one clears it.
	UpdateProfile(ctx context.Context, coreSessionID, country, birthday, displayName string, text ...ProfileText) error
	ForgotPassword(ctx context.Context, email string) error
	ResetPassword(ctx context.Context, token, password string) error
	Healthy(ctx context.Context) error
}

// ProfileText preserves omitted fields and permits clearing supplied empty text.
type ProfileText struct {
	Bio   *string
	Motto *string
}

// Identity projects account facts and runs the step-up checks. Who a session
// belongs to is HTTP.Whoami (CR-4).
type HandleCheck struct {
	Valid     bool   `json:"valid"`
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
}

// Handles is the public identifier contract, owned by the core.
type Handles interface {
	CheckHandle(context.Context, string) (HandleCheck, error)
	ResolveHandle(context.Context, string) (string, error)
}

type Identity interface {
	GetAccount(ctx context.Context, accountID string) (Account, error)
	// VerifyPasswordByID re-checks the password of a signed-in account before
	// something that cannot be undone. A wrong one is ErrInvalidCredentials.
	// twoFactor reports that the account has 2FA, and the caller must then
	// also pass VerifySecondFactor (core docs/two-factor.md).
	VerifyPasswordByID(ctx context.Context, accountID, password string) (twoFactor bool, err error)
	// VerifySecondFactor checks a TOTP code or a recovery code: ErrInvalidCode,
	// ErrTwoFactorLocked.
	VerifySecondFactor(ctx context.Context, accountID, code, recoveryCode string) error
	// RequestDeletion starts deleting the account: the core disables it at once
	// and revokes every one of its sessions.
	RequestDeletion(ctx context.Context, accountID string) error
}

// PreferencesClient reads and updates official-account notification and event-gift preferences.
type PreferencesClient interface {
	GetPreferences(ctx context.Context, accountID string) (Preferences, error)
	UpdatePreferences(ctx context.Context, accountID string, muteOfficial, optOutGifts *bool) (Preferences, error)
}

// MiiSource reads the account's primary Mii from the core: 96-byte Ver3 store
// data. ErrNotFound when the account has none. The Mii is shared by every
// console network; the website only displays it.
type MiiSource interface {
	PrimaryMii(ctx context.Context, accountID string) ([]byte, error)
}

// Erasure is the home-only side of account deletion: the finaliser's list of
// accounts whose grace period is over, its last step, and the admin restore.
type Erasure interface {
	DueDeletions(ctx context.Context, limit int) ([]string, error)
	// FinalizeDeletion erases the core's part; idempotent.
	FinalizeDeletion(ctx context.Context, accountID string) error
	// RestoreDeletion reopens a closed account: ErrConflict when it is not
	// closed, ErrErasureStarted once the grace period is over.
	RestoreDeletion(ctx context.Context, accountID string) error
}

// Social is the core's canonical friend graph (WEB-04). Every write goes
// through it.
type Social interface {
	RequestFriend(ctx context.Context, requesterID, addresseeID string) error
	AcceptFriend(ctx context.Context, addresseeID, requesterID string) error
	DeclineFriend(ctx context.Context, accountID, otherID string) error
	RemoveFriend(ctx context.Context, accountID, otherID string) error
	ListFriends(ctx context.Context, accountID string) ([]Friend, error)
	ListIncoming(ctx context.Context, accountID string) ([]Friend, error)
	ListOutgoing(ctx context.Context, accountID string) ([]Friend, error)
	Relationship(ctx context.Context, accountID, otherID string) (Relationship, error)
	Block(ctx context.Context, blockerID, blockedID string) error
	Unblock(ctx context.Context, blockerID, blockedID string) error
	ListBlocks(ctx context.Context, accountID string) ([]Blocked, error)
	// CanMessage is the core's enforcement answer for actorID messaging targetID
	// (CheckInteraction, kind MESSAGE). A block in either direction is
	// ErrBlocked; any other refusal (not friends, an inactive account) is
	// ErrNotAllowed.
	CanMessage(ctx context.Context, actorID, targetID string) error
}

// Links projects adapter links owned by the core. The friend code shown on
// the website is the adapter-owned subject id, read through this contract
// (contract request CR-3 records the long-term shape).
type Links interface {
	ActiveLinkByAccount(ctx context.Context, namespace, accountID string) (Link, error)
	AccountBySubject(ctx context.Context, namespace, subjectID string) (string, error)
	// AccountByPublicCode resolves a code an adapter published, as typed.
	AccountByPublicCode(ctx context.Context, namespace, code string) (string, error)
	// Unlink revokes the account's console link (journey 1: revoke the
	// console-created link). IdempotencyKey must be unique per attempt.
	Unlink(ctx context.Context, linkID, idempotencyKey string) error
	// Link claims subjectID in namespace for the account and activates it: the website-side
	// link for consoles that cannot link themselves (Wii and DS, namespace "wfc"). A subject
	// already held by another account is ErrConflict.
	Link(ctx context.Context, accountID, namespace, subjectID, idempotencyKey string) error
}

// Events is the core's durable invalidation stream, surfaced read-only to
// moderators as the audit log (WEB-06).
type Events interface {
	Poll(ctx context.Context, sinceVersion uint64, limit int32) ([]Event, uint64, error)
}

// EventPage is the core's own cap on one PollEvents page.
const EventPage = 1000

// EventHead walks the core's event stream forward from a hint and returns the
// newest version. The core only pages forward — PollEvents is oldest-first and
// its max_version is the page's, not the stream's — so there is no cheaper way
// to learn the head. The walk is capped: past that the answer is a lower bound,
// which is still more useful than a page that never loads.
func EventHead(ctx context.Context, ev Events, from uint64) (uint64, error) {
	head := from
	for range 100 {
		page, max, err := ev.Poll(ctx, head, EventPage)
		if err != nil {
			return head, err
		}
		if max > head {
			head = max
		}
		if len(page) < EventPage {
			break
		}
	}
	return head, nil
}

// InvitationsView is WEB-05: a read of what is waiting for someone, plus the
// decline that a person can act on. Both go to the core's non-consuming
// ListInvitations/RejectInvitation, never to the adapter-scoped delivery path.
type InvitationsView interface {
	ListPending(ctx context.Context, accountID string) ([]PendingInvitation, error)
	Decline(ctx context.Context, accountID, invitationID string) (bool, error)
	Presence(ctx context.Context, accountIDs []string) (map[string]Presence, error)
	// PlayerCounts is who is playing what, right now. Accounts, not sessions.
	PlayerCounts(ctx context.Context) ([]TitlePlayers, map[string]int, int, error)
}

// Playtime is how long titles have been played online, per client and OS,
// across every account. Separate from InvitationsView so a core without it (or
// a test fake) simply leaves the titles page on player reports alone.
type Playtime interface {
	Playtime(ctx context.Context) ([]PlayTally, error)
}

// PlayTally is one title on one client and OS: Client and OS are the core's
// tokens ("ryujinx", "macos"; OS "" for a console or an emulator that did not say).
type PlayTally struct {
	Namespace, TitleID, Client, OS string
	Total, Longest                 time.Duration
}

// PlayHistory is what one account played, from the core's play_sessions: one entry per title, newest
// first. The core keeps it for every account, supervised or not, and answers per network (namespace).
type PlayHistory interface {
	PlayHistory(ctx context.Context, accountID, namespace string, limit int) ([]PlayEntry, error)
}

// PlayEntry is one title in an account's history on one network.
type PlayEntry struct {
	Namespace, TitleID string
	Sessions           int
	Total              time.Duration
	First, Last        time.Time
}

// TitlePlayers is how many people are in one title. The second return of
// PlayerCounts is players per adapter namespace, keyed by namespace.
type TitlePlayers struct {
	TitleID   string
	Namespace string
	Players   int
}

type PendingInvitation struct {
	ID          string
	FromAccount string
	FromName    string
	TitleID     string
	Namespace   string
	ExpiresAt   time.Time
}

// Presence is what is known about someone who is playing right now. Absence
// from a presence map means offline; there is no explicit offline state.
type Presence struct {
	Namespace string
	TitleID   string
	Since     time.Time
	NodeID    string // federation node the session came through; "home" for the core's own
	// Client is what the session runs on inside the namespace: "switch",
	// "ryujinx", "eden", "citron", "wiiu", "3ds", "cemu", "azahar"; "" when
	// the adapter could not tell.
	Client string
}

// Label names what somebody is on, for "Playing Kirby on Ryujinx": the
// client when one is known, the platform's short name otherwise. The same
// table lives in nx-baas and nn-friends.
func (p Presence) Label() string { return ClientLabel(p.Namespace, p.Client) }

// platformLabels is what a real console's network is called, by presence namespace.
var platformLabels = map[string]string{
	"switch": "Switch", "wiiu": "Wii U", "wii": "Wii", "3ds": "3DS", "nds": "NDS", "ds": "NDS",
	"np": "PS3", "ps3": "PS3", "ps4": "PS4", "ps5": "PS5",
	"xbox": "Xbox", "xbox360": "Xbox 360", "xbox-360": "Xbox 360", "xbl": "Xbox 360",
}

// emulatorLabels is what an emulator calls itself, by the client it reports.
var emulatorLabels = map[string]string{
	"harbor": "Harbor", "openjinx": "OpenJinx", "ryujinx-openpak": "OpenJinx", "lemonx": "LemoNX", "eden-harbor": "Eden Harbor",
	"ryujinx": "Ryujinx", "eden": "Eden", "citron": "Citron",
	"quay": "Quay", "marina": "Marina", "berth": "Berth",
	"pier": "Pier", "wharf": "Wharf", "cemu": "Cemu", "azahar": "Azahar", "dolphin": "Dolphin",
	"melonds": "melonDS", "xemu": "xemu", "xenia": "Xenia", "pcsx2": "PCSX2", "rpcs3": "RPCS3",
	"ppsspp": "PPSSPP", "vita3k": "Vita3K",
}

// recompLabels maps registered static recompilation / native-port client slugs
// ("recomp-<slug>") to their player-facing project names.
var recompLabels = map[string]string{
	"recomp":            "Recomp",
	"recomp-horizons":   "Project Horizons",
	"recomp-nxnative":   "nxnative",
	"recomp-droidplay":  "DroidPlay",
	"recomp-mhgu":       "MHGU Recomp",
	"recomp-opensmash":  "OpenSmash",
	"recomp-mk8dx":      "Racing 8 DX",
	"recomp-superstars": "Superstars Recomp",
	"recomp-smo":        "SMO Recomp",
	"recomp-sp2":        "Splatoon 2 Recomp",
	"recomp-wonder":     "Super Mario Wonder Recomp",
	"recomp-swsh":       "SwSh Recomp",
}

// IsRecompClient reports whether client is a recomp / native-port slug.
func IsRecompClient(client string) bool {
	c := strings.ToLower(strings.TrimSpace(client))
	return c == "recomp" || (strings.HasPrefix(c, "recomp-") && len(c) > len("recomp-"))
}

// ClientKind classifies a session's client into "recomp", "emulator", or "console".
func ClientKind(namespace, client string) string {
	c := strings.ToLower(strings.TrimSpace(client))
	if IsRecompClient(c) {
		return "recomp"
	}
	if _, ok := emulatorLabels[c]; ok {
		return "emulator"
	}
	if c != "" || strings.TrimSpace(namespace) != "" {
		return "console"
	}
	return ""
}

// ClientLabel names what somebody is on: the recomp project or emulator when the client is one,
// the console's platform when it is real hardware (no client, or the console's own), so "PS3" is
// a PS3, "Pier" is somebody on the emulator, and "Project Horizons" is somebody on the ACNH recomp.
// The same table lives in nx-baas, the website, nn-friends and np-community.
func ClientLabel(namespace, client string) string {
	c := strings.ToLower(strings.TrimSpace(client))
	if r, ok := recompLabels[c]; ok {
		return r
	}
	if strings.HasPrefix(c, "recomp-") && len(c) > len("recomp-") {
		slug := strings.TrimPrefix(c, "recomp-")
		parts := strings.FieldsFunc(slug, func(r rune) bool { return r == '-' || r == '_' })
		for i, p := range parts {
			if p != "" {
				parts[i] = strings.ToUpper(p[:1]) + p[1:]
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, " ")
		}
		return "Recomp"
	}
	if e, ok := emulatorLabels[c]; ok {
		return e
	}
	if p, ok := platformLabels[c]; ok {
		return p
	}
	if c != "" {
		return strings.ToUpper(c[:1]) + c[1:] // an emulator this table has not heard of yet
	}
	ns := strings.ToLower(strings.TrimSpace(namespace))
	if p, ok := platformLabels[ns]; ok {
		return p
	}
	if ns == "" {
		return ""
	}
	return strings.ToUpper(ns[:1]) + ns[1:]
}

// Node is a federation region: a relay tier somewhere that announces its
// addresses. Matchmaking hands them out per room, so a joiner lands where
// the host's room lives. A node runs on one or more servers.
type Node struct {
	ID       string
	Name     string
	Country  string
	Region   string // coverage-plan code; "" outside the plan
	Services map[string]string
	LastSeen time.Time
	Approved bool
	Players  int

	InRotation bool
	Problems   []string
	// Admin view only (ListAllNodes); never in a public answer.
	WaiverReason string
	WaiverUntil  time.Time
	Waived       bool
	Servers      []NodeServer
	TotalCores   int
	TotalRAMMB   int64
	TotalDiskGB  int64
}

// NodeServer is one box of a node and what it last reported. Everything but
// the measured bandwidth is self-declared.
type NodeServer struct {
	ID         string
	Name       string
	Services   map[string]string
	Report     ServerReport
	ObservedIP string
	LastSeen   time.Time
	DownMbps   float64
	DownAt     time.Time
	UpMbps     float64
	UpAt       time.Time
	RTTMs      int
	Problems   []string
}

// ServerReport is a server's own account of its hardware.
type ServerReport struct {
	Cores    int    `json:"cores"`
	RAMMB    int64  `json:"ram_mb"`
	DiskGB   int64  `json:"disk_gb"`
	DiskSSD  bool   `json:"disk_ssd"`
	IPv4     string `json:"ipv4"`
	IPv6     string `json:"ipv6"`
	PortMbps int    `json:"port_mbps"`
}

// AnnounceResult is what a server learns from its announce.
type AnnounceResult struct {
	NodeID      string   `json:"node_id"`
	ServerID    string   `json:"server_id"`
	Approved    bool     `json:"approved"`
	InRotation  bool     `json:"in_rotation"`
	Problems    []string `json:"problems"`
	SelfTestDue bool     `json:"selftest_due"`
}

// NodeRequirements are the admission figures, owned by the core.
type NodeRequirements struct {
	NodeCores, NodeRAMGB, NodeDiskGB              int
	ServerCores, ServerRAMGB, ServerBandwidthMbps int
	MeasuredMbps, SlackPct                        int
	AvailabilityPct                               float64
	ReportStale, SelfTestInterval, SelfTestMaxAge time.Duration
	SelfTestBytes                                 int64
	Roles                                         []string
}

// NodeLocation is one entry of the coverage plan.
type NodeLocation struct {
	Code      string
	Country   string
	City      string
	Wanted    int
	Status    string // open | full | closed
	Approved  int
	Accepting bool // open and approved < wanted
}

// Federation is the node register in the core.
type Federation interface {
	// ListNodes is what may be handed out: approved and in rotation, with
	// live player counts.
	ListNodes(ctx context.Context) ([]Node, error)
	ListAllNodes(ctx context.Context) ([]Node, error)
	CreateNode(ctx context.Context, id, name, country, region string) (key string, err error)
	RotateNodeKey(ctx context.Context, id string) (key string, err error)
	SetNodeApproved(ctx context.Context, id string, approved bool) error
	SetNodeWaiver(ctx context.Context, id, reason string, until time.Time) error
	RevokeServer(ctx context.Context, serverID string) error
	NodeRequirements(ctx context.Context) (NodeRequirements, error)
	ListLocations(ctx context.Context) ([]NodeLocation, error)
	PutLocation(ctx context.Context, l NodeLocation) error
	DeleteLocation(ctx context.Context, code string) error
	// The *As calls relay a node's or server's own request, authenticated
	// with its key rather than the website's.
	JoinServerAs(ctx context.Context, nodeKey, name string) (serverID, key string, err error)
	AnnounceAs(ctx context.Context, serverKey string, services map[string]string, rep ServerReport, observedIP string) (AnnounceResult, error)
	StartSelfTestAs(ctx context.Context, serverKey, direction string) (serverID string, bytes int64, err error)
	RecordSelfTest(ctx context.Context, serverID, direction string, mbps float64, rttMs int) error
}

// ModeratedAccount is one search hit for moderators.
type ModeratedAccount struct {
	ID              string
	Email           string
	DisplayName     string
	Status          string // active, banned, deletion-pending, deleted
	EmailVerified   bool
	CreatedAt       time.Time
	BanReason       string
	MatchedSubjects []string // "namespace:subject" of links the query matched
}

// Report is one entry of the moderation queue.
type Report struct {
	ID           string
	ReporterID   string
	ReporterName string
	SubjectID    string
	SubjectName  string
	Kind         string
	Detail       string
	Status       string // open, resolved
	Resolution   string
	ResolvedBy   string
	CreatedAt    time.Time
	ResolvedAt   time.Time
}

// Moderation is the core's moderation service (CR-5, CR-6). The core audits
// every ban and resolution under the actor it is given.
type Moderation interface {
	SearchAccounts(ctx context.Context, query string, limit int) ([]ModeratedAccount, error)
	SetBanned(ctx context.Context, accountID string, banned bool, reason, actor string) error
	// ListReports takes "open", "resolved" or "" for every status.
	ListReports(ctx context.Context, status string, limit int) ([]Report, error)
	ResolveReport(ctx context.Context, reportID, resolution, actor string) error
}

// ErrIs reports whether err wraps target.
func ErrIs(err, target error) bool { return errors.Is(err, target) }
