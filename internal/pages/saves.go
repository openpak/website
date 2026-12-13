package pages

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/openpak/website/internal/accounts"
	"github.com/openpak/website/internal/i18n"
	"github.com/openpak/website/internal/saves"
)

// savesView is the cloud saves page: every platform's saves under the account, the
// allowance, and the player's own storage.
type savesView struct {
	baseData
	Available   bool
	Detail      string // the service's own words on a failure, under the flash
	Saves       []saveRow
	Consoles    []string // the consoles the saves span, for the filter
	Usage       saves.Usage
	UsedText    string
	LimitText   string
	Percent     int
	Storage     saves.Storage
	TestState   string // ok | bad | idle: the tint of the storage row
	Presets     []preset
	Kinds       map[string]bool // which kinds this deployment offers
	StorageName string          // one line naming the connected storage
	Moving      bool            // a background move is currently running
}

type saveRow struct {
	Platform string
	Console  string // the console the platform emulates, for the logo
	Name     string // the game's name when known, else the id
	Icon     bool   // a Switch title: /titles/icon/{id} draws its icon
	Conflict bool   // some version conflicts
	TitleID  string
	Versions []versionRow
}

type versionRow struct {
	saves.Version
	SizeText string
	When     string
	Single   bool // one part: downloadable here
}

// preset is a provider hint for the storage form; the values are documented by each provider.
type preset struct{ Name, Endpoint, Region, Hint string }

var presets = []preset{
	{"Cloudflare R2", "<account id>.r2.cloudflarestorage.com", "auto", "10 GB free; path-style"},
	{"Backblaze B2", "s3.<region>.backblazeb2.com", "<region>, e.g. us-west-004", "10 GB free; path-style"},
	{"Amazon S3", "s3.<region>.amazonaws.com", "<region>, e.g. eu-west-1", ""},
	{"MinIO or Garage", "<host>:<port>", "us-east-1", "tick plain HTTP for a LAN box without TLS"},
}

func sizeText(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f kB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

// buildSaveRow is one title's backups as the pages show them: name and icon from the
// catalogue, each version with its date, size and console (never a device id).
func buildSaveRow(ctx context.Context, sv saves.Save) saveRow {
	row := saveRow{Platform: sv.Platform, Console: platformConsole(sv.Platform), TitleID: sv.TitleID}
	row.Name, row.Icon = SaveTitle(ctx, sv.Platform, sv.TitleID)
	for _, ver := range sv.Versions {
		when := ver.CreatedAt
		if ver.SavedAt != nil && !ver.SavedAt.IsZero() && ver.SavedAt.Unix() > 0 {
			when = *ver.SavedAt
		}
		row.Versions = append(row.Versions, versionRow{Version: ver, SizeText: sizeText(ver.Size), When: when.UTC().Format("2006-01-02 15:04"), Single: ver.Parts == 1})
		row.Conflict = row.Conflict || ver.Conflict
	}
	return row
}

func (s *Server) handleSaves(w http.ResponseWriter, r *http.Request) {
	v := s.requireViewer(w, r)
	if v == nil {
		return
	}
	ctx := r.Context()
	view := savesView{baseData: s.data(r, v, i18n.T(i18n.FromRequest(r), "saves.title")), Detail: r.URL.Query().Get("d"), Presets: presets}
	list, usage, err := s.Saves.List(ctx, v.AccountID)
	if err != nil {
		if !errors.Is(err, saves.ErrUnavailable) {
			s.log.Error("saves list", "err", err)
		}
		s.render(w, http.StatusOK, "saves.html", view)
		return
	}
	view.Available = true
	view.Usage = usage
	view.UsedText, view.LimitText = sizeText(usage.AllowanceUsed), sizeText(usage.Allowance)
	if usage.Allowance > 0 {
		view.Percent = int(usage.AllowanceUsed * 100 / usage.Allowance)
	}
	for _, sv := range list {
		row := buildSaveRow(ctx, sv)
		if len(row.Versions) == 0 {
			continue // nothing to pick in the dropdown
		}
		view.Saves = append(view.Saves, row)
		if !slices.Contains(view.Consoles, row.Console) {
			view.Consoles = append(view.Consoles, row.Console)
		}
	}
	slices.SortStableFunc(view.Saves, func(a, b saveRow) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	view.Kinds, _ = s.Saves.Kinds(ctx)
	if st, err := s.Saves.Storage(ctx, v.AccountID); err == nil {
		view.Storage = st
		view.StorageName = storageName(st)
		view.Moving = strings.HasPrefix(st.MoveState, "moving")
		view.TestState = "idle"
		if st.LastTestOK != nil {
			view.TestState = "bad"
			if *st.LastTestOK {
				view.TestState = "ok"
			}
		}
	} else {
		s.log.Error("saves storage", "err", err)
	}
	s.render(w, http.StatusOK, "saves.html", view)
}

// SaveTitle is how a save reads: the game's name when known, else the id, and whether
// /titles/icon/{id} draws its icon. The saves page and the app's API share it.
func SaveTitle(ctx context.Context, platform, id string) (name string, icon bool) {
	name = titleName(id)
	if platformConsole(platform) == "Switch" && switchID.MatchString(id) {
		icon = true
		if n := switchTitleName(ctx, id); n != "" {
			name = n
		}
	}
	if name == id && platformConsole(platform) == "PS3" {
		name = ps3SaveTitle(ctx, id)
	}
	return name, icon
}

// SaveCatalogue returns the titles catalogue (id to name); main sets it to the database's.
var SaveCatalogue func(ctx context.Context) map[string]string

var (
	catMu   sync.Mutex
	catAt   time.Time
	catData map[string]string
	// A PS3 product or NP id opens a save directory's name: BLUS30443-AUTOSAVE, NPUB30611DATA00.
	ps3Code = regexp.MustCompile(`(?i)^[A-Z]{4}\d{5}`)
)

// saveCatalogue is SaveCatalogue cached for a minute, so one page of saves is one query.
func saveCatalogue(ctx context.Context) map[string]string {
	if SaveCatalogue == nil {
		return nil
	}
	catMu.Lock()
	defer catMu.Unlock()
	if catData == nil || time.Since(catAt) > time.Minute {
		if c := SaveCatalogue(ctx); c != nil {
			catData, catAt = c, time.Now()
		}
	}
	return catData
}

// ps3SaveTitle names a PS3 save ("<folder type>:<save directory>", e.g. "ps3:BLUS30443-AUTOSAVE")
// by the catalogue entry of the product code the directory starts with. Without one it shows the
// save directory, not the folder-type prefix.
func ps3SaveTitle(ctx context.Context, id string) string {
	dir := id
	if _, after, ok := strings.Cut(id, ":"); ok {
		dir = after
	}
	if code := ps3Code.FindString(dir); code != "" {
		if n := CatalogueTitleName(saveCatalogue(ctx), code); n != "" {
			return n
		}
	}
	return dir
}

// platformConsole names the console behind a saves platform: the emulators' own names and the
// console's. Unknown platforms fall through to consoleSlug's generic logo.
func platformConsole(p string) string {
	switch strings.ToLower(p) {
	case "citron", "switch":
		return "Switch"
	case "wii":
		return "Wii"
	case "ds":
		return "DS"
	case "ps3", "np":
		return "PS3"
	}
	return p
}

// back sends the player to the saves page with a flash and, when there is one, the service's
// own explanation.
func back(w http.ResponseWriter, r *http.Request, msg string, err error) {
	to := "/account/saves?m=" + url.QueryEscape(msg)
	if err != nil {
		to += "&d=" + url.QueryEscape(err.Error())
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

func (s *Server) handleSavesStorage(w http.ResponseWriter, r *http.Request) {
	v, ok := s.postGuard(w, r)
	if !ok {
		return
	}
	var cfg saves.StorageConfig
	switch r.PostFormValue("kind") {
	case "webdav":
		cfg = saves.StorageConfig{Kind: "webdav", WebDAV: &saves.WebDAVConfig{
			URL:      strings.TrimSpace(r.PostFormValue("url")),
			Username: strings.TrimSpace(r.PostFormValue("username")),
			Password: r.PostFormValue("password"),
		}}
	default:
		cfg = saves.StorageConfig{Kind: "s3", S3: &saves.S3Config{
			Endpoint:  strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(r.PostFormValue("endpoint"), "https://"), "http://")),
			Region:    strings.TrimSpace(r.PostFormValue("region")),
			Bucket:    strings.TrimSpace(r.PostFormValue("bucket")),
			Prefix:    strings.Trim(strings.TrimSpace(r.PostFormValue("prefix")), "/"),
			AccessKey: strings.TrimSpace(r.PostFormValue("access_key")),
			SecretKey: strings.TrimSpace(r.PostFormValue("secret_key")),
			Insecure:  r.PostFormValue("insecure") == "on",
			PathStyle: r.PostFormValue("path_style") == "on",
		}}
	}
	warning, moving, err := s.Saves.Connect(r.Context(), v.AccountID, cfg)
	if err != nil {
		back(w, r, "storage-failed", err)
		return
	}
	if warning != "" {
		back(w, r, "storage-warning", errors.New(warning))
		return
	}
	if moving {
		back(w, r, "storage-saved-moving", nil)
		return
	}
	back(w, r, "storage-saved", nil)
}

func (s *Server) handleSavesDisconnect(w http.ResponseWriter, r *http.Request) {
	v, ok := s.postGuard(w, r)
	if !ok {
		return
	}
	if err := s.Saves.Disconnect(r.Context(), v.AccountID); err != nil {
		back(w, r, "storage-failed", err)
		return
	}
	back(w, r, "storage-disconnected", nil)
}

func (s *Server) handleSavesMove(w http.ResponseWriter, r *http.Request) {
	v, ok := s.postGuard(w, r)
	if !ok {
		return
	}
	if err := s.Saves.Move(r.Context(), v.AccountID); err != nil {
		back(w, r, "storage-failed", err)
		return
	}
	back(w, r, "storage-moving", nil)
}

func versionID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PostFormValue("version"), 10, 64)
	return id, err == nil && id > 0
}

func (s *Server) handleSavesRestore(w http.ResponseWriter, r *http.Request) {
	v, ok := s.postGuard(w, r)
	if !ok {
		return
	}
	id, ok := versionID(r)
	if !ok {
		back(w, r, "saves-failed", nil)
		return
	}
	if err := s.Saves.Restore(r.Context(), v.AccountID, id); err != nil {
		back(w, r, "saves-failed", err)
		return
	}
	back(w, r, "saves-restored", nil)
}

// Deleting is two steps. The buttons on the saves pages lead to a confirmation page (GET
// /account/saves/delete); only its form, which carries confirm=yes and the CSRF token, deletes.
// A POST without confirm=yes goes back to the confirmation page instead of deleting.
func (s *Server) handleSavesDelete(w http.ResponseWriter, r *http.Request) {
	v, ok := s.postGuard(w, r)
	if !ok {
		return
	}
	id, ok := versionID(r)
	if !ok {
		back(w, r, "saves-failed", nil)
		return
	}
	if r.PostFormValue("confirm") != "yes" {
		http.Redirect(w, r, "/account/saves/delete?version="+strconv.FormatInt(id, 10), http.StatusSeeOther)
		return
	}
	if err := s.Saves.Delete(r.Context(), v.AccountID, id); err != nil {
		back(w, r, "saves-failed", err)
		return
	}
	back(w, r, "saves-deleted", nil)
}

// handleSavesDeleteTitle deletes every backup of one title, after the same confirmation.
func (s *Server) handleSavesDeleteTitle(w http.ResponseWriter, r *http.Request) {
	v, ok := s.postGuard(w, r)
	if !ok {
		return
	}
	platform, title := r.PostFormValue("platform"), r.PostFormValue("title")
	if platform == "" || title == "" {
		back(w, r, "saves-failed", nil)
		return
	}
	if r.PostFormValue("confirm") != "yes" {
		http.Redirect(w, r, "/account/saves/delete?platform="+url.QueryEscape(platform)+"&title="+url.QueryEscape(title), http.StatusSeeOther)
		return
	}
	if _, err := s.Saves.DeleteTitle(r.Context(), v.AccountID, platform, title); err != nil {
		back(w, r, "saves-failed", err)
		return
	}
	back(w, r, "saves-deleted-all", nil)
}

// savesManageView is one title's backups with a delete button on each, and one for all.
type savesManageView struct {
	baseData
	Row saveRow
}

// handleSavesManage lists one title's backups: date, size and console, never a device id.
func (s *Server) handleSavesManage(w http.ResponseWriter, r *http.Request) {
	v := s.requireViewer(w, r)
	if v == nil {
		return
	}
	row, ok := s.findSave(r, v.AccountID, r.URL.Query().Get("platform"), r.URL.Query().Get("title"))
	if !ok {
		back(w, r, "saves-failed", nil)
		return
	}
	s.render(w, http.StatusOK, "saves_manage.html", savesManageView{baseData: s.data(r, v, row.Name), Row: row})
}

// savesConfirmView is the confirmation page: what is about to go, and the form that does it.
type savesConfirmView struct {
	baseData
	Row     saveRow
	Version *versionRow // nil: every backup of the title
}

func (s *Server) handleSavesConfirm(w http.ResponseWriter, r *http.Request) {
	v := s.requireViewer(w, r)
	if v == nil {
		return
	}
	q := r.URL.Query()
	list, _, err := s.Saves.List(r.Context(), v.AccountID)
	if err != nil {
		back(w, r, "saves-failed", err)
		return
	}
	for _, sv := range list {
		row := buildSaveRow(r.Context(), sv)
		if id, err := strconv.ParseInt(q.Get("version"), 10, 64); err == nil {
			for i := range row.Versions {
				if row.Versions[i].ID == id {
					s.render(w, http.StatusOK, "saves_delete.html", savesConfirmView{baseData: s.data(r, v, row.Name), Row: row, Version: &row.Versions[i]})
					return
				}
			}
		} else if row.Platform == q.Get("platform") && row.TitleID == q.Get("title") && len(row.Versions) > 0 {
			s.render(w, http.StatusOK, "saves_delete.html", savesConfirmView{baseData: s.data(r, v, row.Name), Row: row})
			return
		}
	}
	back(w, r, "saves-failed", nil)
}

func (s *Server) findSave(r *http.Request, account, platform, title string) (saveRow, bool) {
	list, _, err := s.Saves.List(r.Context(), account)
	if err != nil {
		return saveRow{}, false
	}
	for _, sv := range list {
		if sv.Platform == platform && sv.TitleID == title && len(sv.Versions) > 0 {
			return buildSaveRow(r.Context(), sv), true
		}
	}
	return saveRow{}, false
}

func (s *Server) handleSavesDownload(w http.ResponseWriter, r *http.Request) {
	v := s.requireViewer(w, r)
	if v == nil {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	s.sendSave(w, r, v.AccountID, id)
}

// handleSavesDownloadPost is the game row's download button: the version comes from the
// row's dropdown, so it rides in the same form as pin, restore and delete.
func (s *Server) handleSavesDownloadPost(w http.ResponseWriter, r *http.Request) {
	v, ok := s.postGuard(w, r)
	if !ok {
		return
	}
	id, ok := versionID(r)
	if !ok {
		back(w, r, "saves-failed", nil)
		return
	}
	s.sendSave(w, r, v.AccountID, id)
}

func (s *Server) sendSave(w http.ResponseWriter, r *http.Request, accountID string, id int64) {
	resp, err := s.Saves.Download(r.Context(), accountID, id)
	if err != nil {
		back(w, r, "saves-failed", err)
		return
	}
	defer resp.Body.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"save-%d.bin\"", id))
	if cl := resp.Header.Get("Content-Length"); cl != "" {
		w.Header().Set("Content-Length", cl)
	}
	_, _ = io.Copy(w, resp.Body)
}

// storageName is the one line the page shows for a connected storage, whatever its kind.
func storageName(st saves.Storage) string {
	switch st.Kind {
	case "webdav":
		return st.URL
	case "nextcloud":
		host := st.URL
		if u, err := url.Parse(st.URL); err == nil && u.Host != "" {
			host = u.Host
		}
		if st.Username != "" {
			return "Nextcloud · " + st.Username + " @ " + host
		}
		return "Nextcloud · " + host
	case "gdrive":
		if st.Account != "" {
			return "Google Drive · " + st.Account
		}
		return "Google Drive"
	case "onedrive":
		if st.Account != "" {
			return "OneDrive · " + st.Account
		}
		return "OneDrive"
	case "dropbox":
		if st.Account != "" {
			return "Dropbox · " + st.Account
		}
		return "Dropbox"
	case "pcloud":
		if st.Account != "" {
			return "pCloud · " + st.Account
		}
		return "pCloud"
	}
	return st.Bucket + " · " + st.Endpoint
}

func (s *Server) oauthRedirect(r *http.Request, provider string) string {
	scheme := "https"
	if !s.Production {
		scheme = "http"
	}
	return accounts.StorageOAuthCallback(scheme, r.Host, provider)
}

// handleSavesOAuthStart sends the signed-in player to the provider's consent page.
func (s *Server) handleSavesOAuthStart(w http.ResponseWriter, r *http.Request) {
	v := s.requireViewer(w, r)
	if v == nil {
		return
	}
	provider := r.PathValue("provider")
	u, err := s.Saves.OAuthURL(r.Context(), provider, s.oauthRedirect(r, provider), accounts.StorageOAuthState(s.Sessions, v.AccountID))
	if err != nil {
		back(w, r, "storage-failed", err)
		return
	}
	http.Redirect(w, r, u, http.StatusSeeOther)
}

// handleSavesOAuthCallback is where the provider sends the player back. The state names the
// account, so this works for a consent started from the app as well as from this site.
func (s *Server) handleSavesOAuthCallback(w http.ResponseWriter, r *http.Request) {
	provider := r.PathValue("provider")
	acct, ok := accounts.AccountFromStorageOAuthState(s.Sessions, r.URL.Query().Get("state"))
	if !ok {
		back(w, r, "storage-failed", errors.New("the sign-in did not come back the way it left"))
		return
	}
	if e := r.URL.Query().Get("error"); e != "" {
		back(w, r, "storage-failed", errors.New(e))
		return
	}
	loc := cmp.Or(r.URL.Query().Get("locationid"), r.URL.Query().Get("hostname"))
	warning, moving, err := s.Saves.OAuthConnect(r.Context(), acct, provider, r.URL.Query().Get("code"), s.oauthRedirect(r, provider), loc)
	if err != nil {
		back(w, r, "storage-failed", err)
		return
	}
	if warning != "" {
		back(w, r, "storage-warning", errors.New(warning))
		return
	}
	if moving {
		back(w, r, "storage-saved-moving", nil)
		return
	}
	back(w, r, "storage-saved", nil)
}

type savesNextcloudView struct {
	baseData
	LoginURL  string
	FlowToken string
	Pending   bool
}

func (s *Server) handleSavesNextcloudStart(w http.ResponseWriter, r *http.Request) {
	v, ok := s.postGuard(w, r)
	if !ok {
		return
	}
	server := strings.TrimSpace(r.PostFormValue("server"))
	loginURL, flowToken, err := s.Saves.NextcloudStart(r.Context(), v.AccountID, server)
	if err != nil {
		back(w, r, "storage-failed", err)
		return
	}
	s.render(w, http.StatusOK, "saves_nextcloud.html", savesNextcloudView{
		baseData:  s.data(r, v, i18n.T(i18n.FromRequest(r), "saves.storage.nextcloud.title")),
		LoginURL:  loginURL,
		FlowToken: flowToken,
	})
}

func (s *Server) handleSavesNextcloudPoll(w http.ResponseWriter, r *http.Request) {
	v, ok := s.postGuard(w, r)
	if !ok {
		return
	}
	flowToken := r.PostFormValue("flow_token")
	ready, warning, moving, err := s.Saves.NextcloudPoll(r.Context(), v.AccountID, flowToken)
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		_ = json.NewEncoder(w).Encode(map[string]string{
			"status":   "error",
			"redirect": "/account/saves?m=storage-failed&d=" + url.QueryEscape(err.Error()),
		})
		return
	}
	if !ready {
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "pending"})
		return
	}
	to := "/account/saves?m=storage-saved"
	if warning != "" {
		to = "/account/saves?m=storage-warning&d=" + url.QueryEscape(warning)
	} else if moving {
		to = "/account/saves?m=storage-saved-moving"
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "done", "redirect": to})
}

func (s *Server) handleSavesNextcloudFinish(w http.ResponseWriter, r *http.Request) {
	v, ok := s.postGuard(w, r)
	if !ok {
		return
	}
	flowToken := r.PostFormValue("flow_token")
	loginURL := r.PostFormValue("login_url")
	ready, warning, moving, err := s.Saves.NextcloudPoll(r.Context(), v.AccountID, flowToken)
	if err != nil {
		back(w, r, "storage-failed", err)
		return
	}
	if !ready {
		s.render(w, http.StatusOK, "saves_nextcloud.html", savesNextcloudView{
			baseData:  s.data(r, v, i18n.T(i18n.FromRequest(r), "saves.storage.nextcloud.title")),
			LoginURL:  loginURL,
			FlowToken: flowToken,
			Pending:   true,
		})
		return
	}
	if warning != "" {
		back(w, r, "storage-warning", errors.New(warning))
		return
	}
	if moving {
		back(w, r, "storage-saved-moving", nil)
		return
	}
	back(w, r, "storage-saved", nil)
}
