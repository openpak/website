package pages

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/openpak/website/internal/accounts"
	"github.com/openpak/website/internal/adapter"
	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/friendmiilink"
	"github.com/openpak/website/internal/i18n"
	"github.com/openpak/website/internal/lobbies"
	"github.com/openpak/website/internal/media"
	"github.com/openpak/website/internal/miistudio"
	"github.com/openpak/website/internal/rewards"
	"github.com/openpak/website/internal/store"
	"github.com/openpak/website/internal/wfc"
)

// accountView is the profile page model (WEB-02, WEB-03).
type accountView struct {
	baseData
	FriendCode    string
	HasFriendCode bool
	// Codes is every code people can add this account by, one per console
	// family, shown together in the profile banner.
	Codes          []accounts.Code
	Links          []linkRow
	Discord        discordRow
	FriendMii      friendmiiRow
	AddFriendCode  string
	CanLinkWFC     bool // a Wii/DS server is configured, so the link hint is shown
	Sessions       []core.Session
	CurrentSession string
	AvatarURL      string
	AvatarPending  bool
	// MiiURL is the account's Mii rendered by Mii Studio; empty when the account has none.
	MiiURL       string
	Presets      []string
	ShopIcons    []rewards.Item
	Bio          string
	Motto        string
	DisplayName  string
	GameAudience string
	Country      string
	Birthday     string
	Countries    []country
	MaxBirthday  string
	// Security: the address as the core has it, whether it is confirmed, and
	// whether a second factor is on.
	Email            string
	EmailVerified    bool
	TwoFactorEnabled bool
	MuteOfficial     bool
	OptOutGifts      bool
	friendsData
	// Console is the Wii U / 3DS sign-in: the ID to type and where its password comes from.
	Console consoleRow
	// Saves storage onboarding prompt: shown when automated cloud drives are offered and the
	// account has not connected one yet (otherwise saves are capped at the small OpenPak allowance).
	SavesPrompt    bool
	SavesGDrive    bool
	SavesOneDrive  bool
	SavesDropbox   bool
	SavesPCloud    bool
	SavesNextcloud bool
	SavesLimitText string
}

// miiImageHost lets the page's CSP admit the Mii Studio image when one is shown.
func (v accountView) miiImageHost() string {
	if v.MiiURL != "" {
		return "https://studio.mii.nintendo.com"
	}
	return ""
}

type consoleRow struct {
	Show             bool
	NNID             string
	Mode             string // adapter.ConsolePassword.Mode
	Synced           bool   // the OpenPak password is the console password
	Custom           bool
	Incompatible     bool
	Min, Max         int
	NeedSecondFactor bool
	Open             bool // the separate-password form is open by default
}

type linkRow struct {
	Namespace string
	Subject   string
	LinkID    string
	// Revocable is false for Wii U and 3DS: those links are nn-account's
	// console accounts, and cutting one here would orphan it.
	Revocable bool
	// WFC rows are revoked through wfc-api and offer to erase the console's game data.
	WFC bool
}

func wfcUnitName(unit string) string {
	if unit == "ds" {
		return "Nintendo DS"
	}
	return "Wii"
}

func (s *Server) handleAccount(w http.ResponseWriter, r *http.Request) {
	v := s.requireViewer(w, r)
	if v == nil {
		return
	}
	ctx := r.Context()
	view := accountView{baseData: s.data(r, v, i18n.T(i18n.FromRequest(r), "account.title")), CurrentSession: v.CoreSessionID}
	view.AvatarURL = "/media/avatars/" + v.AccountID + "/512"
	// Version the URL from the media row the upload stamps: the image bytes
	// are served with `Cache-Control: max-age=300`, so without a version the
	// overview keeps showing the old picture after a change until the
	// browser's cache expires.
	if rec, err := s.DB.GetMedia(ctx, v.AccountID, "avatar"); err == nil && !rec.UpdatedAt.IsZero() {
		view.AvatarURL += "?v=" + strconv.FormatInt(rec.UpdatedAt.UnixNano(), 10)
	}

	if s.Mii != nil {
		if raw, err := s.Mii.PrimaryMii(ctx, v.AccountID); err == nil {
			if m, err := miistudio.Parse(raw); err == nil {
				view.MiiURL = miistudio.URL(m, "normal")
			}
		}
	}

	// Every code people can add this account by, shared with the API's /me.
	view.Codes = accounts.FriendCodes(ctx, s.Identity, s.Links, s.Adapter, v.AccountID, v.Email)
	for _, c := range view.Codes {
		if c.Kind == accounts.CodeSwitch {
			view.FriendCode, view.HasFriendCode = c.Code, true
		}
	}
	// The consoles behind them. Wii U and 3DS are listed but not revocable
	// here: those links are nn-account's console accounts.
	for _, l := range []struct {
		ns, name  string
		revocable bool
	}{{"switch", "Switch", true}, {"wiiu", "Wii U", false}, {"3ds", "3DS", false}} {
		if link, err := s.Links.ActiveLinkByAccount(ctx, l.ns, v.AccountID); err == nil {
			view.Links = append(view.Links, linkRow{Namespace: l.name, Subject: link.SubjectID, LinkID: link.LinkID, Revocable: l.revocable})
		}
	}

	// Wii and DS link through /link with the code the console shows when it is refused online.
	// One account may hold several; each is listed with the games it has played, never its
	// console id (a bearer value on the DS).
	if s.WFC != nil {
		if consoles, err := s.WFC.Consoles(ctx, v.AccountID); err == nil {
			for _, c := range consoles {
				view.Links = append(view.Links, linkRow{Namespace: wfcUnitName(c.Unit), Subject: strings.Join(c.Games, ", "),
					LinkID: c.LinkID, Revocable: true, WFC: true})
			}
		} else {
			s.log.Warn("wfc consoles", "err", err)
		}
	}
	view.CanLinkWFC = s.WFC != nil
	if s.NNAdapter != nil {
		if cp, err := s.NNAdapter.ConsolePasswordStatus(ctx, v.AccountID); err == nil {
			view.Console = consoleRow{Show: true, NNID: cp.NNID, Mode: cp.Mode, Min: cp.Min, Max: cp.Max,
				Synced: cp.Mode == "sync", Custom: cp.Mode == "custom", Incompatible: cp.Mode == "incompatible"}
			view.Console.Open = view.Console.Custom || view.Console.Incompatible
		}
	}
	view.Discord = s.discordView(r, v.AccountID, view.Lang)
	view.FriendMii = s.friendmiiView(r, v.AccountID, view.Lang)
	if add, ok := friendmiilink.SanitizeUsername(r.URL.Query().Get("add")); ok {
		view.AddFriendCode = add
	}
	if pc, ok := s.Identity.(core.PreferencesClient); ok {
		if prefs, err := pc.GetPreferences(ctx, v.AccountID); err == nil {
			view.MuteOfficial = prefs.MuteOfficialNotifications
			view.OptOutGifts = prefs.OptOutOfficialGifts
		}
	}
	if s.Saves != nil {
		if kinds, err := s.Saves.Kinds(ctx); err == nil && (kinds["gdrive"] || kinds["onedrive"] || kinds["dropbox"] || kinds["pcloud"] || kinds["nextcloud"]) {
			if st, err := s.Saves.Storage(ctx, v.AccountID); err == nil && !st.Connected {
				view.SavesPrompt = true
				view.SavesGDrive = kinds["gdrive"]
				view.SavesOneDrive = kinds["onedrive"]
				view.SavesDropbox = kinds["dropbox"]
				view.SavesPCloud = kinds["pcloud"]
				view.SavesNextcloud = kinds["nextcloud"]
				if st.Usage.Allowance > 0 {
					view.SavesLimitText = sizeText(st.Usage.Allowance)
				} else {
					view.SavesLimitText = "25.0 MB"
				}
			}
		}
	}

	sessions, err := s.Core.ListSessions(ctx, v.CoreSessionID)
	if err != nil {
		s.log.Error("list sessions", "err", err)
	}
	view.Sessions = sessions
	view.friendsData = s.loadFriends(ctx, v.AccountID)
	view.Presets = media.PresetIDs
	if s.Rewards != nil && v.CoreSessionID != "" {
		if items, err := s.Rewards.Inventory(ctx, v.CoreSessionID); err == nil {
			for _, it := range items {
				if it.Kind == "profile_icon" {
					view.ShopIcons = append(view.ShopIcons, it)
				}
			}
		}
	}
	// The console's user object carries both, and accounts made before registration asked for
	// them hold neither; the form below is the only way to fill them in.
	view.Countries, view.MaxBirthday = countriesForLang(view.Lang), time.Now().Format("2006-01-02")
	if acct, err := s.Identity.GetAccount(ctx, v.AccountID); err == nil {
		view.DisplayName, view.Country, view.Birthday = acct.DisplayName, acct.Country, acct.Birthday
		view.Bio, view.Motto = acct.Bio, acct.Motto
	} else {
		s.log.Error("get account", "err", err)
	}
	view.GameAudience = "community"
	if s.DB != nil {
		if statuses, err := s.DB.CommunityStatuses(ctx, []string{v.AccountID}); err == nil {
			view.GameAudience = statuses[v.AccountID].EffectiveAudience()
		}
	}
	// The security section reads the session's own account: the address may
	// have changed since sign-in (email change), and the cached row follows.
	view.Email = v.Email
	if me, err := s.Core.Whoami(ctx, v.CoreSessionID); err == nil {
		view.Email, view.EmailVerified, view.TwoFactorEnabled = me.Email, me.EmailVerified, me.TwoFactorEnabled
		if me.Email != v.Email {
			s.refreshSession(r, v)
			view.User.Email = me.Email
		}
	} else {
		s.log.Error("whoami", "err", err)
		view.EmailVerified = true // unknown: do not nag
	}
	view.Console.NeedSecondFactor = view.TwoFactorEnabled

	// No existence check: the URL always resolves, to the account's own
	// picture or to the preset its id picks.
	if s.Media == nil {
		view.AvatarURL, view.AvatarPending = "", true
	}
	s.render(w, http.StatusOK, "account.html", view)
}

// handleChangePassword rotates the password of the signed-in account. The core requires the
// current one and revokes the account's other sessions, so this page only has to report back.
func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	v, ok := s.postGuard(w, r)
	if !ok {
		return
	}
	current := r.PostFormValue("current_password")
	next := r.PostFormValue("new_password")
	if next != r.PostFormValue("confirm_password") {
		redirectMsg(w, r, "/account", "password-mismatch")
		return
	}
	if err := s.Core.ChangePassword(r.Context(), v.CoreSessionID, current, next); err != nil {
		redirectMsg(w, r, "/account", "password-failed")
		return
	}
	redirectMsg(w, r, "/account", "password-changed")
}

// handleConsolePassword sets a separate console password (POST /account/console-password). It
// is the fallback for an OpenPak password a Wii U cannot take; the OpenPak password itself is
// otherwise the console password, set at sign-in (internal/consolesync).
func (s *Server) handleConsolePassword(w http.ResponseWriter, r *http.Request) {
	v, ok := s.postGuard(w, r)
	if !ok {
		return
	}
	pw := r.PostFormValue("console_password")
	if pw != r.PostFormValue("confirm_console_password") {
		redirectMsg(w, r, "/account#devices", "console-mismatch")
		return
	}
	_, err := accounts.SetConsolePassword(r.Context(), s.Identity, s.NNAdapter, v.AccountID,
		r.PostFormValue("password"), r.PostFormValue("code"), pw)
	var refused *adapter.ErrConsolePassword
	switch {
	case err == nil:
		redirectMsg(w, r, "/account#devices", "console-saved")
	case errors.As(err, &refused):
		redirectMsg(w, r, "/account#devices", "console-rules")
	case errors.Is(err, core.ErrInvalidCredentials):
		redirectMsg(w, r, "/account#devices", "console-wrongpassword")
	case errors.Is(err, core.ErrSecondFactorRequired), errors.Is(err, core.ErrInvalidCode):
		redirectMsg(w, r, "/account#devices", "console-wrongcode")
	default:
		s.log.Error("console password", "err", err)
		redirectMsg(w, r, "/account#devices", "console-failed")
	}
}

// handleUpdateProfile saves the display name, country and date of birth. Country and birthday
// are optional here: an account that holds neither is valid, and nothing downstream substitutes
// a value for what is missing. The name field arrives filled with the current name, and the
// core keeps that name if the field is sent empty, so a name is never erased by accident.
func (s *Server) handleUpdateProfile(w http.ResponseWriter, r *http.Request) {
	v, ok := s.postGuard(w, r)
	if !ok {
		return
	}
	display := strings.TrimSpace(r.PostFormValue("display_name"))
	country := strings.TrimSpace(r.PostFormValue("country"))
	birthday := strings.TrimSpace(r.PostFormValue("birthday"))
	bio, motto := r.PostFormValue("bio"), r.PostFormValue("motto")
	text := core.ProfileText{}
	if r.PostForm.Has("bio") {
		text.Bio = &bio
	}
	if r.PostForm.Has("motto") {
		text.Motto = &motto
	}
	if err := s.Core.UpdateProfile(r.Context(), v.CoreSessionID, country, birthday, display, text); err != nil {
		s.log.Error("update profile", "err", err)
		redirectMsg(w, r, "/account", "profile-failed")
		return
	}
	// The header reads the name through the profile cache; drop the entry so the next
	// request reads what the core actually kept.
	s.profiles().Invalidate(v.CoreSessionID)
	redirectMsg(w, r, "/account", "profile-saved")
}

// handleUpdatePresence persists the user's rich game presence visibility ("community", "friends",
// or "nobody") so users can opt out from /account#privacy on the web even without opening the app.
func (s *Server) handleUpdatePresence(w http.ResponseWriter, r *http.Request) {
	v, ok := s.postGuard(w, r)
	if !ok {
		return
	}
	audience := strings.TrimSpace(r.PostFormValue("audience"))
	switch audience {
	case "community", "friends", "nobody":
	default:
		redirectMsg(w, r, "/account#privacy", "presence-failed")
		return
	}
	if s.DB == nil {
		redirectMsg(w, r, "/account#privacy", "presence-failed")
		return
	}
	if err := s.DB.SetCommunityAudience(r.Context(), v.AccountID, audience); err != nil {
		s.log.Error("update presence audience", "err", err)
		redirectMsg(w, r, "/account#privacy", "presence-failed")
		return
	}
	redirectMsg(w, r, "/account#privacy", "presence-saved")
}

// handleDeleteAccount ends the account. Both the password and the tick box are asked for: the
// first guards against a session someone else is sitting at, the second against a slipped click.
func (s *Server) handleDeleteAccount(w http.ResponseWriter, r *http.Request) {
	v, ok := s.postGuard(w, r)
	if !ok {
		return
	}
	if r.PostFormValue("confirm") != "yes" {
		redirectMsg(w, r, "/account", "delete-unconfirmed")
		return
	}
	err := accounts.Delete(r.Context(), s.Identity, s.DB, v.AccountID, r.PostFormValue("password"), r.PostFormValue("code"))
	switch {
	case errors.Is(err, core.ErrInvalidCredentials):
		s.renderMessage(w, r, v, http.StatusForbidden, "account.delete.title", "account.delete.wrongpassword")
		return
	case errors.Is(err, core.ErrSecondFactorRequired), errors.Is(err, core.ErrInvalidCode):
		s.renderMessage(w, r, v, http.StatusForbidden, "account.delete.title", "account.delete.wrongcode")
		return
	case errors.Is(err, core.ErrTwoFactorLocked):
		s.renderMessage(w, r, v, http.StatusTooManyRequests, "account.delete.title", "auth.2fa.locked")
		return
	}
	if err != nil {
		s.log.Error("delete account", "err", err)
		http.Error(w, "could not delete the account", http.StatusInternalServerError)
		return
	}
	if s.FriendMii != nil {
		if l, removed, rerr := s.FriendMii.RevokeAccount(r.Context(), s.DB, v.AccountID, friendmiilink.ReasonAccountDeleted); rerr != nil {
			s.log.Warn("friendmii: revoke on delete failed", "account", v.AccountID, "err", rerr)
		} else if removed {
			_ = s.DB.AddAudit(r.Context(), v.AccountID, "friendmii.unlink", "partner_sub="+l.PartnerSub+" reason=account_deleted")
		}
	}
	s.Sessions.ClearCookie(w)
	s.render(w, http.StatusOK, "message.html", struct {
		baseData
		Message string
	}{s.data(r, nil, i18n.T(i18n.FromRequest(r), "account.delete.title")), i18n.T(i18n.FromRequest(r), "account.delete.ok")})
}

func (s *Server) handleRevokeSession(w http.ResponseWriter, r *http.Request) {
	v, ok := s.postGuard(w, r)
	if !ok {
		return
	}
	id := r.PostFormValue("id")
	err := s.Core.RevokeSession(r.Context(), v.CoreSessionID, id)
	switch {
	case err == nil:
		// If the user revoked the device they are on, the core session is
		// gone; drop local state and send them to login.
		if id == v.CoreSessionID {
			_ = s.DB.DeleteWebSession(r.Context(), v.CoreSessionID)
			s.Sessions.ClearCookie(w)
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		redirectMsg(w, r, "/account", "saved")
	case errors.Is(err, core.ErrNotFound):
		http.Error(w, "session not found", http.StatusNotFound)
	default:
		s.log.Error("revoke session", "err", err)
		http.Error(w, "could not revoke session", http.StatusInternalServerError)
	}
}

// handleUnlink revokes the console-created link (journey 1).
func (s *Server) handleUnlink(w http.ResponseWriter, r *http.Request) {
	v, ok := s.postGuard(w, r)
	if !ok {
		return
	}
	linkID := r.PostFormValue("link_id")
	if linkID == "" {
		http.Error(w, "link required", http.StatusBadRequest)
		return
	}
	// A Wii or DS: wfc-api checks it is one of the viewer's own consoles, revokes the core
	// link, kicks the console and, if asked, erases its online game data.
	if r.PostFormValue("kind") == "wfc" && s.WFC != nil {
		switch err := s.WFC.Unlink(r.Context(), v.AccountID, linkID, r.PostFormValue("erase") == "1"); {
		case err == nil:
			redirectMsg(w, r, "/account", "saved")
		case errors.Is(err, wfc.ErrNotFound):
			http.Error(w, "link not found", http.StatusNotFound)
		default:
			s.log.Error("wfc unlink", "err", err)
			http.Error(w, "could not revoke link", http.StatusInternalServerError)
		}
		return
	}
	// The form names a link id; only one of the viewer's own links may be revoked.
	owned := false
	for _, ns := range []string{"switch"} {
		if l, err := s.Links.ActiveLinkByAccount(r.Context(), ns, v.AccountID); err == nil && l.LinkID == linkID {
			owned = true
		}
	}
	if !owned {
		http.Error(w, "link not found", http.StatusNotFound)
		return
	}
	key := "unlink:" + v.AccountID + ":" + linkID
	if err := s.Links.Unlink(r.Context(), linkID, key); err != nil {
		s.log.Error("unlink", "err", err)
		http.Error(w, "could not revoke link", http.StatusInternalServerError)
		return
	}
	redirectMsg(w, r, "/account", "saved")
}

func (s *Server) handleAvatarUpload(w http.ResponseWriter, r *http.Request) {
	v, ok := s.postGuard(w, r)
	if !ok {
		return
	}
	if s.Media == nil {
		s.render(w, http.StatusServiceUnavailable, "message.html", struct {
			baseData
			Message string
		}{s.data(r, v, i18n.T(i18n.FromRequest(r), "account.avatar")), i18n.T(i18n.FromRequest(r), "account.avatar.pending")})
		return
	}
	if !s.MediaLimit.Allow(v.AccountID) {
		http.Error(w, "too many uploads; slow down", http.StatusTooManyRequests)
		return
	}
	// One form, three ways to choose: upload a file, pick a purchased
	// Rewards profile icon, or pick a built-in. An uploaded file wins — it is
	// the more deliberate act, and the tiles cannot be made mutually
	// exclusive without script.
	file, hdr, fileErr := r.FormFile("avatar")
	if fileErr == nil {
		defer file.Close()
	}
	if fileErr == nil && (hdr.Size > 0 || hdr.Filename != "") {
		if err := s.Media.StoreAvatar(r.Context(), v.AccountID, file); err != nil {
			if errors.Is(err, media.ErrInvalid) {
				http.Error(w, "upload a PNG or JPEG up to 4 MiB", http.StatusBadRequest)
				return
			}
			s.log.Error("store avatar", "err", err)
			http.Error(w, "could not store avatar", http.StatusInternalServerError)
			return
		}
	} else if rewardItem := r.PostFormValue("reward_item"); rewardItem != "" {
		if s.Rewards == nil {
			http.Error(w, "rewards are not available", http.StatusServiceUnavailable)
			return
		}
		items, err := s.Rewards.Inventory(r.Context(), v.CoreSessionID)
		if err != nil {
			s.log.Error("rewards inventory for avatar", "err", err)
			http.Error(w, "could not verify profile icon", http.StatusBadGateway)
			return
		}
		if !ownsProfileIcon(items, rewardItem) {
			http.Error(w, "you do not own this profile icon", http.StatusForbidden)
			return
		}
		imgBytes, err := s.Rewards.AvatarImage(r.Context(), rewardItem)
		if err != nil {
			s.log.Error("fetch reward avatar", "item", rewardItem, "err", err)
			http.Error(w, "could not load profile icon", http.StatusBadGateway)
			return
		}
		if err := s.Media.StoreAvatar(r.Context(), v.AccountID, bytes.NewReader(imgBytes)); err != nil {
			if errors.Is(err, media.ErrInvalid) {
				http.Error(w, "could not store profile icon", http.StatusBadGateway)
				return
			}
			s.log.Error("store reward avatar", "err", err)
			http.Error(w, "could not store avatar", http.StatusInternalServerError)
			return
		}
		if err := s.Rewards.Equip(r.Context(), v.CoreSessionID, "profile_icon", rewardItem); err != nil && s.log != nil {
			s.log.Warn("equip profile icon after avatar change", "item", rewardItem, "err", err)
		}
	} else if preset := r.PostFormValue("preset"); preset != "" {
		if err := s.Media.StorePreset(r.Context(), v.AccountID, preset); err != nil {
			if errors.Is(err, media.ErrInvalid) {
				http.Error(w, "unknown avatar", http.StatusBadRequest)
				return
			}
			s.log.Error("store preset avatar", "err", err)
			http.Error(w, "could not store avatar", http.StatusInternalServerError)
			return
		}
	} else {
		http.Error(w, "choose an avatar or upload a file", http.StatusBadRequest)
		return
	}
	// UpdatedAt is the version the console path needs: the adapter builds
	// its ?v= cache key from it, so a stale value means a stale picture on
	// the console (CR-2).
	if err := s.DB.UpsertMedia(r.Context(), store.MediaRecord{
		AccountID: v.AccountID, Kind: "avatar", UpdatedAt: time.Now().UTC(),
	}); err != nil {
		s.log.Error("media metadata", "err", err)
	}
	redirectMsg(w, r, "/account", "saved")
}

// handleAvatarServe serves the website's own PNG copies, the console JPEG,
// and previews of the built-in avatars.
func (s *Server) handleAvatarServe(w http.ResponseWriter, r *http.Request) {
	if s.Media == nil {
		http.NotFound(w, r)
		return
	}
	accountID, size := r.PathValue("accountID"), r.PathValue("size")

	// Preset previews are account-independent and immutable.
	if accountID == "preset" {
		data, err := media.PresetImage(strings.TrimSuffix(size, ".png"), 128)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "public, max-age=604800, immutable")
		_, _ = w.Write(data)
		return
	}

	// The console JPEG (CR-2 interim): served with a validator so a refresh
	// costs a 304 when nothing changed.
	if size == "console.jpg" {
		data, err := s.Media.ConsoleAvatar(r.Context(), accountID)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		s.writeWithValidators(w, r, accountID, data)
		return
	}

	px, err := strconv.Atoi(size)
	if err != nil || (px != media.SizeSmall && px != media.SizeLarge) {
		http.NotFound(w, r)
		return
	}
	data, err := s.Media.Avatar(r.Context(), accountID, px)
	if err != nil {
		// Never a 404: every account has a picture, chosen from its id until
		// somebody picks another. A missing avatar used to mean a blank
		// initial on the site and the generic default on a console.
		data, err = media.PresetImage(media.PresetForAccount(accountID), px)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "public, max-age=300")
		_, _ = w.Write(data)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=300")
	s.writeWithValidators(w, r, accountID, data)
}

// writeWithValidators stamps ETag/Last-Modified from the avatar's recorded
// update time and answers conditional requests with 304, so a console or
// browser re-checking after a refresh transfers nothing when nothing moved.
func (s *Server) writeWithValidators(w http.ResponseWriter, r *http.Request, accountID string, data []byte) {
	rec, err := s.DB.GetMedia(r.Context(), accountID, "avatar")
	if err == nil && !rec.UpdatedAt.IsZero() {
		etag := fmt.Sprintf("\"%d\"", rec.UpdatedAt.UnixNano())
		w.Header().Set("ETag", etag)
		w.Header().Set("Last-Modified", rec.UpdatedAt.UTC().Format(http.TimeFormat))
		if match := r.Header.Get("If-None-Match"); match == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		if since, err := http.ParseTime(r.Header.Get("If-Modified-Since")); err == nil &&
			!rec.UpdatedAt.Truncate(time.Second).After(since) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	_, _ = w.Write(data)
}

// --- Friends (WEB-04): every write goes through the Social contract. ---

// friendsData is the friend-graph half of the account page: friends,
// pending requests in both directions, and invitations (WEB-04, WEB-05).
type friendsData struct {
	Friends            []friendCard
	Incoming, Outgoing []core.Friend
	Blocked            []core.Blocked
	Invites            []inviteRow
}

// inviteRow is one pending game invitation with its game name resolved so raw
// hex title IDs are never shown to players.
type inviteRow struct {
	core.PendingInvitation
	Game string
}

// friendCard is one row of the friends list and its expandable detail panel.
// A row never carries a raw title id to the template: Game is already a name
// (or empty, when even the catalogue and nlib do not know the id), and
// TitleID exists only to build the /titles/icon/{id} art URL.
type friendCard struct {
	Activity string
	core.Friend
	Online    bool
	Platform  string // "Nintendo Switch", from the presence namespace; "" when offline
	Via       string // the client when it is not the console itself ("Ryujinx", "Cemu"); "" otherwise
	Console   string // consoleSlug's key for Platform's logo; "" when offline
	Game      string // the game's name; "" when offline, or unknown to every source
	TitleID   string // for the icon URL only — never rendered as text
	HasIcon   bool   // /titles/icon/{TitleID} draws art (Switch titles only)
	Since     string // when the session started, formatted; "" when offline
	AvatarURL string
}

// handleFriends keeps the old URL working; friends are a section of the
// account page now, not a page of their own. Supports ?add=<handle> deep links.
func (s *Server) handleFriends(w http.ResponseWriter, r *http.Request) {
	if v := s.requireViewer(w, r); v == nil {
		return
	}
	if add, ok := friendmiilink.SanitizeUsername(r.URL.Query().Get("add")); ok {
		http.Redirect(w, r, "/account?add="+url.QueryEscape(add)+"#add-friend", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/account#friends", http.StatusSeeOther)
}

// loadFriends fills the friend-graph half of the account page.
func (s *Server) loadFriends(ctx context.Context, accountID string) friendsData {
	var d friendsData
	friends, _ := s.Social.ListFriends(ctx, accountID)
	// Presence is best-effort, as in the API: a friends list that loads with
	// everyone shown offline beats one that does not load.
	ids := make([]string, 0, len(friends))
	for _, f := range friends {
		ids = append(ids, f.AccountID)
	}
	statuses, statusErr := s.DB.CommunityStatuses(ctx, ids)
	presence, err := s.Invites.Presence(ctx, ids)
	if err != nil {
		s.log.Error("presence", "err", err)
	}
	// Built once for every friend row, not once per friend: the requests
	// catalogue names a title even when the small static map does not.
	catalogue := TitleCatalogue(ctx, s.DB)
	activity := lobbies.FriendActivity(ctx, ids, presence, statuses, statusErr)
	d.Friends = make([]friendCard, len(friends))
	for i, f := range friends {
		row := friendCard{Friend: f}
		if statusErr != nil || statuses[f.AccountID].Status() == "invisible" {
			d.Friends[i] = row
			continue
		}
		row.Online = statuses[f.AccountID].Status() != ""
		if p, ok := presence[f.AccountID]; ok && statuses[f.AccountID].CanShowGame() {
			row.Online = true
			row.Platform = platformLabel(p.Namespace)
			row.Console = namespaceConsole(p.Namespace)
			if label := p.Label(); label != core.ClientLabel(p.Namespace, "") {
				row.Via = label
			}
			row.Activity = activity[f.AccountID]
			row.TitleID = p.TitleID
			row.Game, row.HasIcon = FriendGame(ctx, catalogue, p.Namespace, p.TitleID)
			if !p.Since.IsZero() {
				row.Since = p.Since.UTC().Format("2006-01-02 15:04 UTC")
			}
		}
		row.AvatarURL = "/media/avatars/" + f.AccountID + "/512"
		if rec, err := s.DB.GetMedia(ctx, f.AccountID, "avatar"); err == nil && !rec.UpdatedAt.IsZero() {
			row.AvatarURL += "?v=" + strconv.FormatInt(rec.UpdatedAt.UnixNano(), 10)
		}
		d.Friends[i] = row
	}
	d.Incoming, _ = s.Social.ListIncoming(ctx, accountID)
	d.Outgoing, _ = s.Social.ListOutgoing(ctx, accountID)
	if d.Blocked, err = s.Social.ListBlocks(ctx, accountID); err != nil {
		s.log.Error("list blocks", "err", err)
	}
	// Read-only here: the core's ListInvitations consumes nothing, so showing
	// someone their inbox cannot disturb delivery to their console.
	inv, err := s.Invites.ListPending(ctx, accountID)
	if err != nil {
		s.log.Error("list invitations", "err", err)
	}
	d.Invites = make([]inviteRow, len(inv))
	for i, it := range inv {
		game, _ := FriendGame(ctx, catalogue, it.Namespace, it.TitleID)
		d.Invites[i] = inviteRow{PendingInvitation: it, Game: game}
	}
	return d
}

func (s *Server) handleFriendRequest(w http.ResponseWriter, r *http.Request) {
	v, ok := s.postGuard(w, r)
	if !ok {
		return
	}
	typed := strings.TrimSpace(r.PostFormValue("friend_code"))
	if r.PostFormValue("kind") == accounts.CodeEmail {
		// The answer is the same whether or not the address has an account,
		// so the field cannot be used to find out who is registered.
		if target := accounts.AccountByEmail(r.Context(), s.Moderation, typed); target != "" && target != v.AccountID {
			if err := s.Social.RequestFriend(r.Context(), v.AccountID, target); err != nil && !errors.Is(err, core.ErrConflict) {
				s.log.Error("request friend by email", "err", err)
			}
		}
		redirectMsg(w, r, "/account", "frequest-email")
		return
	}
	code := normalizeFriendCode(typed)
	if code == "" {
		http.Error(w, "friend code required", http.StatusBadRequest)
		return
	}
	// kind is the add-friend dialog's choice; the resolution order within a
	// kind is the API's, so a code finds the same person on both.
	target := accounts.ResolveFriendCode(r.Context(), s.Identity, s.Links, s.Adapter, r.PostFormValue("kind"), typed, code)
	if target == "" {
		redirectMsg(w, r, "/account", "funknown")
		return
	}
	if target == v.AccountID {
		redirectMsg(w, r, "/account", "fself")
		return
	}
	if err := s.Social.RequestFriend(r.Context(), v.AccountID, target); err != nil {
		if errors.Is(err, core.ErrConflict) {
			http.Error(w, "Request conflicts with an existing relationship. Check your friends and incoming requests.", http.StatusConflict)
			return
		}
		s.log.Error("request friend", "err", err)
		http.Error(w, "could not send request", http.StatusInternalServerError)
		return
	}
	redirectMsg(w, r, "/account", "frequest")
}

// normalizeFriendCode strips display formatting: SW-1234-5678-9012,
// sw123456789012 and 1234-5678-9012 all arrive at the contract as the
// stored subject — 12 lower-case hex digits.
func normalizeFriendCode(code string) string {
	out := make([]rune, 0, len(code))
	for _, c := range code {
		if c != '-' && c != ' ' {
			out = append(out, c)
		}
	}
	// Subjects are stored lower-case; the field accepts either case.
	s := strings.ToLower(string(out))
	// The "sw" prefix is display-only; adapter subjects are 12 or 16 chars.
	if (len(s) == 14 || len(s) == 18) && strings.HasPrefix(s, "sw") {
		s = s[2:]
	}
	return s
}

func (s *Server) handleFriendAccept(w http.ResponseWriter, r *http.Request) {
	v, ok := s.postGuard(w, r)
	if !ok {
		return
	}
	if err := s.Social.AcceptFriend(r.Context(), v.AccountID, r.PostFormValue("account_id")); err != nil {
		s.log.Error("accept friend", "err", err)
		http.Error(w, "could not accept request", http.StatusInternalServerError)
		return
	}
	redirectMsg(w, r, "/account", "saved")
}

func (s *Server) handleFriendDecline(w http.ResponseWriter, r *http.Request) {
	v, ok := s.postGuard(w, r)
	if !ok {
		return
	}
	if err := s.Social.DeclineFriend(r.Context(), v.AccountID, r.PostFormValue("account_id")); err != nil && !errors.Is(err, core.ErrConflict) {
		s.log.Error("decline friend", "err", err)
		http.Error(w, "could not decline request", http.StatusInternalServerError)
		return
	}
	redirectMsg(w, r, "/account", "saved")
}

func (s *Server) handleFriendRemove(w http.ResponseWriter, r *http.Request) {
	v, ok := s.postGuard(w, r)
	if !ok {
		return
	}
	if err := s.Social.RemoveFriend(r.Context(), v.AccountID, r.PostFormValue("account_id")); err != nil {
		if errors.Is(err, core.ErrBlocked) {
			http.Error(w, "official account cannot be removed", http.StatusForbidden)
			return
		}
		s.log.Error("remove friend", "err", err)
		http.Error(w, "could not remove friend", http.StatusInternalServerError)
		return
	}
	redirectMsg(w, r, "/account", "saved")
}

func (s *Server) handleFriendBlock(w http.ResponseWriter, r *http.Request) {
	v, ok := s.postGuard(w, r)
	if !ok {
		return
	}
	if err := s.Social.Block(r.Context(), v.AccountID, r.PostFormValue("account_id")); err != nil {
		if errors.Is(err, core.ErrBlocked) {
			http.Error(w, "official account cannot be blocked", http.StatusForbidden)
			return
		}
		s.log.Error("block", "err", err)
		http.Error(w, "could not block", http.StatusInternalServerError)
		return
	}
	redirectMsg(w, r, "/account", "saved")
}

func (s *Server) handlePreferencesUpdate(w http.ResponseWriter, r *http.Request) {
	v, ok := s.postGuard(w, r)
	if !ok {
		return
	}
	pc, ok := s.Identity.(core.PreferencesClient)
	if !ok {
		http.Error(w, "preferences unavailable", http.StatusServiceUnavailable)
		return
	}
	mute := r.PostFormValue("mute_official_notifications") == "1"
	optOut := r.PostFormValue("opt_out_official_gifts") == "1"
	if _, err := pc.UpdatePreferences(r.Context(), v.AccountID, &mute, &optOut); err != nil {
		s.log.Error("update preferences", "err", err)
		http.Error(w, "could not save preferences", http.StatusInternalServerError)
		return
	}
	redirectMsg(w, r, "/account", "saved")
}

func (s *Server) handleFriendUnblock(w http.ResponseWriter, r *http.Request) {
	v, ok := s.postGuard(w, r)
	if !ok {
		return
	}
	if err := s.Social.Unblock(r.Context(), v.AccountID, r.PostFormValue("account_id")); err != nil {
		s.log.Error("unblock", "err", err)
		http.Error(w, "could not unblock", http.StatusInternalServerError)
		return
	}
	redirectMsg(w, r, "/account", "saved")
}

// handleInvitations keeps the old URL working: invitations are a section
// of the friends page (WEB-05), not a separate destination.
func (s *Server) handleInvitations(w http.ResponseWriter, r *http.Request) {
	if v := s.requireViewer(w, r); v == nil {
		return
	}
	http.Redirect(w, r, "/account/friends#invitations", http.StatusSeeOther)
}

// handleDeclineInvitation turns an invitation down. One already gone (expired, delivered, or
// declined from the phone) is not an error: the page just no longer lists it.
func (s *Server) handleDeclineInvitation(w http.ResponseWriter, r *http.Request) {
	v, ok := s.postGuard(w, r)
	if !ok {
		return
	}
	if _, err := s.Invites.Decline(r.Context(), v.AccountID, r.PostFormValue("invitation_id")); err != nil {
		s.log.Error("decline invitation", "err", err)
		http.Error(w, "could not decline the invitation", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/account?m=saved#invitations", http.StatusSeeOther)
}
