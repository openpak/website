package pages

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/openpak/website/internal/accounts"
	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/i18n"
	"github.com/openpak/website/internal/wfc"
	"github.com/openpak/website/internal/xbl"
)

// /link is where a person approves the code a game shows for a Microsoft-style
// device sign-in (Minecraft Dungeons first): the game says "go to openpak.org/link
// and enter ABCD2345". The site's own session is the proof of who is approving
// (password and two-factor were asked at sign-in); xbl's private API does the rest.
//
//	GET  /link[?code=|?otc=]   signed out: sign-in prompt that returns here; signed in: the code form
//	POST /link                 look the code up, show "Link <title> to <you>?"
//	POST /link/approve         approve it; the game's next poll signs it in

// linkTitles names the games behind an MSA client id; unknown ids read as "a game".
var linkTitles = map[string]string{
	"000000004426B87D": "Minecraft Dungeons",
	"00000000497C1B94": "Minecraft Dungeons II",
	"00000000441CC96B": "Minecraft",
	"000000004027A245": "Grounded",
}

type linkView struct {
	baseData
	// Step is signin, enter, confirm or done.
	Step      string
	Code      string
	LoginHref string
	Error     string
	ClientID  string
	Kind      string // "wfc" for a Wii or DS pairing code, empty for a game device code
	// ConsoleName is the in-game name typed with a 5-digit Wii/DS number (the second factor
	// when the browser is not on the console's network).
	ConsoleName string
	TitleName   string
	Handle      string
	Gamertag    string
	Expires     string
	// Question and Done are the confirm and success sentences, names filled in.
	Question string
	Note     string // overrides the standard confirm note when set
	Done     string
}

// linkCode takes a code as typed or as the game sent it: case, spaces and dashes
// do not matter, and anything that cannot be a code is dropped.
func linkCode(raw string) string {
	c := xbl.NormalizeCode(raw)
	if len(c) == 0 || len(c) > 16 {
		return ""
	}
	for _, r := range c {
		if (r < 'A' || r > 'Z') && (r < '0' || r > '9') {
			return ""
		}
	}
	return c
}

// linkNext accepts only explicitly supported local sign-in destinations.
func linkNext(raw string) string {
	if helpDestination(raw) {
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "" || u.Host != "" {
		return ""
	}
	// A subsite's sign-in comes back to /account/sso/authorize after the login; the handler
	// there validates client and redirect_uri itself, so only the path is allowed through here.
	if u.Path == "/account/sso/authorize" && len(u.RawQuery) <= 1024 {
		return "/account/sso/authorize?" + u.RawQuery
	}
	if u.Path == "/account/oidc/authorize" && len(u.RawQuery) <= 1024 {
		return "/account/oidc/authorize?" + u.RawQuery
	}
	if u.Path == "/oauth/authorize" && len(u.RawQuery) <= 1024 {
		return "/oauth/authorize?" + u.RawQuery
	}
	if u.Path == "/account/friends" {
		if add := strings.TrimSpace(u.Query().Get("add")); add != "" && len(add) <= 64 && !strings.ContainsAny(add, "\r\n") {
			return "/account/friends?add=" + url.QueryEscape(add)
		}
		return "/account/friends"
	}
	if u.Path == "/account/developers" {
		return u.Path
	}
	if u.Path == "/account/community/connect" {
		return "/account/community/connect"
	}
	if u.Path == "/account/community" {
		if id, err := strconv.ParseUint(u.Query().Get("verse"), 10, 64); err == nil && id > 0 {
			return "/account/community?verse=" + strconv.FormatUint(id, 10)
		}
		return "/account/community"
	}
	if u.Path == "/account/saves" {
		return "/account/saves"
	}
	if u.Path != "/link" {
		return ""
	}
	if c := linkCode(u.Query().Get("code")); c != "" {
		return "/link?code=" + c
	}
	return "/link"
}

func (s *Server) linkTitle(lang, clientID string) string {
	if n, ok := linkTitles[strings.ToUpper(strings.TrimSpace(clientID))]; ok {
		return n
	}
	return i18n.T(lang, "link.title.unknown")
}

func (s *Server) handleLinkForm(w http.ResponseWriter, r *http.Request) {
	lang := i18n.FromRequest(r)
	q := r.URL.Query()
	code := linkCode(q.Get("code"))
	if code == "" {
		code = linkCode(q.Get("otc")) // Microsoft's link URLs carry it as otc
	}
	v := s.viewerOf(w, r)
	view := linkView{baseData: s.data(r, v, i18n.T(lang, "link.title")), Code: code, Step: "enter"}
	if v == nil {
		next := "/link"
		if code != "" {
			next += "?code=" + code
		}
		view.Step, view.LoginHref = "signin", "/login?next="+url.QueryEscape(next)
	}
	w.Header().Set("Cache-Control", "no-store")
	s.render(w, http.StatusOK, "link.html", view)
}

// linkAllowed spends one code attempt for the account and for the address.
func (s *Server) linkAllowed(r *http.Request, accountID string) bool {
	if s.LinkLimit == nil {
		return true
	}
	return s.LinkLimit.Allow("acct:"+accountID) && s.LinkLimit.Allow("ip:"+clientKey(r))
}

// linkFail shows the code form again with what went wrong.
func (s *Server) linkFail(w http.ResponseWriter, r *http.Request, v *viewer, code string, err error) {
	lang := i18n.FromRequest(r)
	status, key := http.StatusServiceUnavailable, "link.err.unavailable"
	switch {
	case errors.Is(err, errLinkEmpty):
		status, key = http.StatusBadRequest, "link.err.empty"
	case errors.Is(err, errLinkSlow):
		status, key = http.StatusTooManyRequests, "link.err.slow"
	case errors.Is(err, xbl.ErrUnknown):
		status, key = http.StatusNotFound, "link.err.unknown"
	case errors.Is(err, xbl.ErrExpired):
		status, key = http.StatusGone, "link.err.expired"
	case errors.Is(err, xbl.ErrUsed):
		status, key = http.StatusConflict, "link.err.used"
	case errors.Is(err, core.ErrConflict):
		status, key = http.StatusConflict, "link.err.taken"
	case errors.Is(err, xbl.ErrAccount):
		status, key = http.StatusForbidden, "link.err.account"
	default:
		s.log.Error("link: xbl", "err", err)
	}
	w.Header().Set("Cache-Control", "no-store")
	s.render(w, status, "link.html", linkView{baseData: s.data(r, v, i18n.T(lang, "link.title")),
		Step: "enter", Code: code, Error: i18n.T(lang, key)})
}

var (
	errLinkEmpty = errors.New("no code")
	errLinkSlow  = errors.New("too many attempts")
)

func (s *Server) handleLinkCheck(w http.ResponseWriter, r *http.Request) {
	v, ok := s.postGuard(w, r)
	if !ok {
		return
	}
	code := linkCode(r.PostFormValue("code"))
	if code == "" {
		s.linkFail(w, r, v, xbl.NormalizeCode(r.PostFormValue("code")), errLinkEmpty)
		return
	}
	if !s.linkAllowed(r, v.AccountID) {
		s.linkFail(w, r, v, code, errLinkSlow)
		return
	}
	lang := i18n.FromRequest(r)
	// A Wii or DS shows an eight-symbol pairing code or a six-digit link number; try the
	// Wii/DS server first, and fall back to the game device codes when it does not know it.
	if s.WFC != nil {
		name := strings.TrimSpace(r.PostFormValue("console_name"))
		switch pairing, err := s.WFC.PairPreview(r.Context(), code, clientKey(r), name); {
		case err == nil:
			s.linkConfirmWFC(w, r, v, code, name, pairing)
			return
		case !errors.Is(err, wfc.ErrPairingCode):
			s.log.Warn("link: wfc lookup", "err", err)
		}
	}
	p, err := s.XBL.Lookup(r.Context(), code)
	if err != nil {
		s.linkFail(w, r, v, code, err)
		return
	}
	view := linkView{baseData: s.data(r, v, i18n.T(lang, "link.title")), Step: "confirm", Code: code,
		ClientID: p.ClientID, TitleName: s.linkTitle(lang, p.ClientID), Handle: v.DisplayName}
	if view.Handle == "" {
		view.Handle = v.Email
	}
	view.Question = strings.NewReplacer("{title}", view.TitleName, "{account}", view.Handle).Replace(i18n.T(lang, "link.confirm.q"))
	if !p.ExpiresAt.IsZero() {
		view.Expires = p.ExpiresAt.UTC().Format(time.RFC3339)
	}
	w.Header().Set("Cache-Control", "no-store")
	s.render(w, http.StatusOK, "link.html", view)
}

// linkConfirmWFC asks the player to confirm linking the console a pairing code names.
func (s *Server) linkConfirmWFC(w http.ResponseWriter, r *http.Request, v *viewer, code, name string, p wfc.Pairing) {
	lang := i18n.FromRequest(r)
	view := linkView{baseData: s.data(r, v, i18n.T(lang, "link.title")), Step: "confirm", Code: code,
		Kind: "wfc", TitleName: wfcTitle(lang, p.Unit), Handle: v.DisplayName, ConsoleName: name}
	if view.Handle == "" {
		view.Handle = v.Email
	}
	if detail := wfcDetail(lang, p); detail != "" {
		view.TitleName += " (" + detail + ")"
	}
	view.Question = strings.NewReplacer("{title}", view.TitleName, "{account}", view.Handle).Replace(i18n.T(lang, "link.confirm.q"))
	view.Note = i18n.T(lang, "link.wfc.note")
	if !p.ExpiresAt.IsZero() {
		view.Expires = p.ExpiresAt.UTC().Format(time.RFC3339)
	}
	w.Header().Set("Cache-Control", "no-store")
	s.render(w, http.StatusOK, "link.html", view)
}

func (s *Server) handleLinkApprove(w http.ResponseWriter, r *http.Request) {
	v, ok := s.postGuard(w, r)
	if !ok {
		return
	}
	code := linkCode(r.PostFormValue("code"))
	if code == "" {
		s.linkFail(w, r, v, "", errLinkEmpty)
		return
	}
	if !s.linkAllowed(r, v.AccountID) {
		s.linkFail(w, r, v, code, errLinkSlow)
		return
	}
	if r.PostFormValue("kind") == "wfc" && s.WFC != nil {
		s.linkApproveWFC(w, r, v, code)
		return
	}
	gamertag, err := s.XBL.Approve(r.Context(), code, v.AccountID)
	if err != nil {
		s.linkFail(w, r, v, code, err)
		return
	}
	s.log.Info("link: device code approved", "account", v.AccountID)
	lang := i18n.FromRequest(r)
	clientID := r.PostFormValue("client_id")
	w.Header().Set("Cache-Control", "no-store")
	title := s.linkTitle(lang, clientID)
	if gamertag == "" {
		gamertag = v.DisplayName
	}
	s.render(w, http.StatusOK, "link.html", linkView{baseData: s.data(r, v, i18n.T(lang, "link.title")),
		Step: "done", TitleName: title, Gamertag: gamertag,
		Done: strings.NewReplacer("{title}", title, "{gamertag}", gamertag).Replace(i18n.T(lang, "link.done"))})
}

// linkApproveWFC links the console the code names to the signed-in account (wfc-api makes the
// core link and spends the code).
func (s *Server) linkApproveWFC(w http.ResponseWriter, r *http.Request, v *viewer, code string) {
	p, err := accounts.ApproveWFC(r.Context(), s.WFC, v.AccountID, code, clientKey(r), strings.TrimSpace(r.PostFormValue("console_name")))
	switch {
	case err == nil:
	case errors.Is(err, wfc.ErrPairingCode):
		s.linkFail(w, r, v, code, xbl.ErrExpired)
		return
	case errors.Is(err, wfc.ErrConflict):
		s.linkFail(w, r, v, code, core.ErrConflict)
		return
	case errors.Is(err, wfc.ErrApprovalFailed):
		s.linkFail(w, r, v, code, xbl.ErrExpired)
		return
	default:
		s.linkFail(w, r, v, code, err)
		return
	}
	s.log.Info("link: wii/ds pairing code approved", "account", v.AccountID, "unit", p.Unit, "already", p.AlreadyLinked)
	lang := i18n.FromRequest(r)
	handle := v.DisplayName
	if handle == "" {
		handle = v.Email
	}
	title := wfcTitle(lang, p.Unit)
	w.Header().Set("Cache-Control", "no-store")
	s.render(w, http.StatusOK, "link.html", linkView{baseData: s.data(r, v, i18n.T(lang, "link.title")),
		Step: "done", TitleName: title,
		Done: strings.NewReplacer("{title}", capitalize(title), "{account}", handle).Replace(i18n.T(lang, "link.wfc.done"))})
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	return strings.ToUpper(string(r[:1])) + string(r[1:])
}

// wfcTitle names the console on the confirm and done screens: "your Wii", "your DS".
func wfcTitle(lang, unit string) string {
	switch unit {
	case "wii":
		return i18n.T(lang, "link.wfc.title.wii")
	case "ds":
		return i18n.T(lang, "link.wfc.title.ds")
	}
	return i18n.T(lang, "link.wfc.title")
}

// wfcDetail is the game and in-game name the console showed, so the player can tell it is theirs.
func wfcDetail(lang string, p wfc.Pairing) string {
	parts := []string{}
	if p.GameCode != "" {
		parts = append(parts, p.GameCode)
	}
	if p.Name != "" {
		parts = append(parts, "\u201c"+p.Name+"\u201d")
	}
	return strings.Join(parts, ", ")
}
