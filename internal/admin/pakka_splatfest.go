package admin

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/openpak/website/internal/i18n"
	"github.com/openpak/website/internal/store"
)

type pakkaS1Form struct {
	ID       string
	TeamA    string
	TeamB    string
	Stage1   string
	Stage2   string
	Stage3   string
	Announce string
	Start    string
	End      string
	Result   string
}

type pakkaS3Form struct {
	ID               string
	Title            string
	Team1            string
	Team2            string
	Team3            string
	GameData         string
	GameDataRevision string
	Regions          string
	Announce         string
	Start            string
	Mid              string
	End              string
	Close            string
}

type pakkaS2Form struct {
	ID           string
	TeamA        string
	TeamB        string
	ColorA       string
	ColorB       string
	SpecialStage string
	Announce     string
	Start        string
	End          string
	Result       string
}

type pakkaRewardForm struct {
	Game       string
	FestID     string
	ItemID     string
	Kind       string
	Reason     string
	MinMatches string
	WinnerOnly bool
	Team       string
}

type pakkaSplatfestView struct {
	base
	Failed          bool
	CheckedAt       time.Time
	CanGrantRewards bool
	Games           []pakkaSplatfestGame
	S1              pakkaS1Form
	S2              pakkaS2Form
	S3              pakkaS3Form
	Reward          pakkaRewardForm
	DryRun          *pakkaSplatfestDryRun
	RewardPreview   *pakkaSplatfestRewardPreview
	FormError       string
}

func defaultS1Form() pakkaS1Form {
	return pakkaS1Form{Stage1: "0", Stage2: "1", Stage3: "2"}
}

func defaultS3Form() pakkaS3Form {
	return pakkaS3Form{GameData: "v1", GameDataRevision: "1", Regions: "us,eu,jp"}
}

func orderedSplatfestGames(snap pakkaSplatfestSnapshot) []pakkaSplatfestGame {
	out := make([]pakkaSplatfestGame, 0, len(snap.Games))
	seen := map[string]bool{}
	for _, k := range []string{"s1", "s2", "s3"} {
		if g, ok := snap.Games[k]; ok {
			out = append(out, g)
			seen[k] = true
		}
	}
	for k, g := range snap.Games {
		if !seen[k] {
			out = append(out, g)
		}
	}
	return out
}

func (s *Server) buildSplatfestView(ctx context.Context, r *http.Request, ws store.WebSession, by string) pakkaSplatfestView {
	s1Def := defaultS1Form()
	v := pakkaSplatfestView{
		base: s.page(r, ws, i18n.T("en", "admin.pakka.splatfest")),
		S1:   s1Def,
		S2: pakkaS2Form{
			Announce: s1Def.Announce,
			Start:    s1Def.Start,
			End:      s1Def.End,
			Result:   s1Def.Result,
		},
		S3:     defaultS3Form(),
		Reward: pakkaRewardForm{Game: "s1", ItemID: "badge-event-first-splatfest", Kind: "event", MinMatches: "1"},
	}
	v.Path = "/admin/pakka"
	v.Flash = pakkaFlash(r.URL.Query().Get("m"))
	snap, err := s.Pakka.SplatfestStatus(ctx, by)
	if err != nil {
		s.log.Warn("pakka splatfest status", "err", err)
		v.Failed = true
		return v
	}
	v.CheckedAt = snap.CheckedAt
	v.CanGrantRewards = snap.CanGrantRewards
	v.Games = orderedSplatfestGames(snap)
	return v
}

func parseSplatfestTime(label, raw string) (time.Time, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, fmt.Errorf("%s timestamp (UTC) is required", label)
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), nil
		}
	}
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(layout, s, time.UTC); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid %s timestamp %q (use RFC3339 or YYYY-MM-DDTHH:MM UTC)", label, s)
}

func splitCSV(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if s := strings.TrimSpace(part); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func parseS1SplatfestForm(r *http.Request) (pakkaSplatfestPlan, pakkaS1Form, error) {
	f := pakkaS1Form{
		ID:       strings.TrimSpace(r.PostFormValue("id")),
		TeamA:    strings.TrimSpace(r.PostFormValue("team_a")),
		TeamB:    strings.TrimSpace(r.PostFormValue("team_b")),
		Stage1:   strings.TrimSpace(r.PostFormValue("stage_1")),
		Stage2:   strings.TrimSpace(r.PostFormValue("stage_2")),
		Stage3:   strings.TrimSpace(r.PostFormValue("stage_3")),
		Announce: strings.TrimSpace(r.PostFormValue("announce")),
		Start:    strings.TrimSpace(r.PostFormValue("start")),
		End:      strings.TrimSpace(r.PostFormValue("end")),
		Result:   strings.TrimSpace(r.PostFormValue("result")),
	}
	var teams []string
	if f.TeamA != "" || f.TeamB != "" {
		if f.TeamA != "" {
			teams = append(teams, f.TeamA)
		}
		if f.TeamB != "" {
			teams = append(teams, f.TeamB)
		}
	} else {
		teams = splitCSV(r.PostFormValue("teams"))
		if len(teams) > 0 {
			f.TeamA = teams[0]
		}
		if len(teams) > 1 {
			f.TeamB = teams[1]
		}
	}
	stageInputs := []string{f.Stage1, f.Stage2, f.Stage3}
	if f.Stage1 == "" && f.Stage2 == "" && f.Stage3 == "" {
		stageInputs = splitCSV(r.PostFormValue("stages"))
		if len(stageInputs) > 0 {
			f.Stage1 = stageInputs[0]
		}
		if len(stageInputs) > 1 {
			f.Stage2 = stageInputs[1]
		}
		if len(stageInputs) > 2 {
			f.Stage3 = stageInputs[2]
		}
	}
	var stages []int
	for _, raw := range stageInputs {
		if raw == "" {
			return pakkaSplatfestPlan{}, f, fmt.Errorf("s1 requires three stage IDs (0..15)")
		}
		n, err := strconv.Atoi(raw)
		if err != nil {
			return pakkaSplatfestPlan{}, f, fmt.Errorf("invalid s1 stage ID %q", raw)
		}
		stages = append(stages, n)
	}
	announce, err := parseSplatfestTime("announce", f.Announce)
	if err != nil {
		return pakkaSplatfestPlan{}, f, err
	}
	start, err := parseSplatfestTime("start", f.Start)
	if err != nil {
		return pakkaSplatfestPlan{}, f, err
	}
	end, err := parseSplatfestTime("end", f.End)
	if err != nil {
		return pakkaSplatfestPlan{}, f, err
	}
	result, err := parseSplatfestTime("result", f.Result)
	if err != nil {
		return pakkaSplatfestPlan{}, f, err
	}
	return pakkaSplatfestPlan{
		Game:     "s1",
		ID:       f.ID,
		Teams:    teams,
		Stages:   stages,
		Announce: announce,
		Start:    start,
		End:      end,
		Result:   &result,
	}, f, nil
}

func parseS3SplatfestForm(r *http.Request) (pakkaSplatfestPlan, pakkaS3Form, error) {
	closeRaw := strings.TrimSpace(r.PostFormValue("close"))
	if closeRaw == "" {
		closeRaw = strings.TrimSpace(r.PostFormValue("result"))
	}
	f := pakkaS3Form{
		ID:               strings.TrimSpace(r.PostFormValue("id")),
		Title:            strings.TrimSpace(r.PostFormValue("title")),
		Team1:            strings.TrimSpace(r.PostFormValue("team_1")),
		Team2:            strings.TrimSpace(r.PostFormValue("team_2")),
		Team3:            strings.TrimSpace(r.PostFormValue("team_3")),
		GameData:         strings.TrimSpace(r.PostFormValue("game_data")),
		GameDataRevision: strings.TrimSpace(r.PostFormValue("game_data_revision")),
		Regions:          strings.TrimSpace(r.PostFormValue("regions")),
		Announce:         strings.TrimSpace(r.PostFormValue("announce")),
		Start:            strings.TrimSpace(r.PostFormValue("start")),
		Mid:              strings.TrimSpace(r.PostFormValue("mid")),
		End:              strings.TrimSpace(r.PostFormValue("end")),
		Close:            closeRaw,
	}
	var teams []string
	for _, t := range []string{f.Team1, f.Team2, f.Team3} {
		if t != "" {
			teams = append(teams, t)
		}
	}
	if len(teams) == 0 {
		teams = splitCSV(r.PostFormValue("teams"))
		if len(teams) > 0 {
			f.Team1 = teams[0]
		}
		if len(teams) > 1 {
			f.Team2 = teams[1]
		}
		if len(teams) > 2 {
			f.Team3 = teams[2]
		}
	}
	announce, err := parseSplatfestTime("announce", f.Announce)
	if err != nil {
		return pakkaSplatfestPlan{}, f, err
	}
	start, err := parseSplatfestTime("start", f.Start)
	if err != nil {
		return pakkaSplatfestPlan{}, f, err
	}
	mid, err := parseSplatfestTime("mid", f.Mid)
	if err != nil {
		return pakkaSplatfestPlan{}, f, err
	}
	end, err := parseSplatfestTime("end", f.End)
	if err != nil {
		return pakkaSplatfestPlan{}, f, err
	}
	closeAt, err := parseSplatfestTime("close", f.Close)
	if err != nil {
		return pakkaSplatfestPlan{}, f, err
	}
	return pakkaSplatfestPlan{
		Game:             "s3",
		ID:               f.ID,
		Title:            f.Title,
		Teams:            teams,
		Regions:          splitCSV(f.Regions),
		GameData:         f.GameData,
		GameDataRevision: f.GameDataRevision,
		Announce:         announce,
		Start:            start,
		Mid:              &mid,
		End:              end,
		Close:            &closeAt,
	}, f, nil
}

func (s *Server) handlePakkaSplatfest(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.authorize(w, r)
	if !ok {
		return
	}
	if s.Pakka == nil {
		http.NotFound(w, r)
		return
	}
	by := approverName(s.adminUser(r, ws).DisplayName, ws.AccountID)
	v := s.buildSplatfestView(r.Context(), r, ws, by)
	s.render(w, http.StatusOK, "admin_pakka_splatfest.html", v)
}

func parseHexRGBAColor(raw string) ([4]float32, error) {
	s := strings.TrimPrefix(strings.TrimSpace(raw), "#")
	if len(s) != 6 {
		return [4]float32{}, fmt.Errorf("color %q must be #RRGGBB hex", raw)
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return [4]float32{}, fmt.Errorf("color %q must be #RRGGBB hex", raw)
	}
	return [4]float32{
		float32((v>>16)&0xff) / 255.0,
		float32((v>>8)&0xff) / 255.0,
		float32(v&0xff) / 255.0,
		1.0,
	}, nil
}

func parseS2SplatfestForm(r *http.Request) (pakkaSplatfestPlan, pakkaS2Form, error) {
	f := pakkaS2Form{
		ID:           strings.TrimSpace(r.PostFormValue("id")),
		TeamA:        strings.TrimSpace(r.PostFormValue("team_a")),
		TeamB:        strings.TrimSpace(r.PostFormValue("team_b")),
		ColorA:       strings.TrimSpace(r.PostFormValue("color_a")),
		ColorB:       strings.TrimSpace(r.PostFormValue("color_b")),
		SpecialStage: strings.TrimSpace(r.PostFormValue("special_stage")),
		Announce:     strings.TrimSpace(r.PostFormValue("announce")),
		Start:        strings.TrimSpace(r.PostFormValue("start")),
		End:          strings.TrimSpace(r.PostFormValue("end")),
		Result:       strings.TrimSpace(r.PostFormValue("result")),
	}
	if f.ID == "" {
		return pakkaSplatfestPlan{}, f, fmt.Errorf("s2 festival id is required")
	}
	if f.TeamA == "" || f.TeamB == "" {
		return pakkaSplatfestPlan{}, f, fmt.Errorf("both team names are required")
	}
	var colors [][4]float32
	if f.ColorA != "" || f.ColorB != "" {
		if f.ColorA == "" || f.ColorB == "" {
			return pakkaSplatfestPlan{}, f, fmt.Errorf("provide both team colors or leave both blank")
		}
		ca, err := parseHexRGBAColor(f.ColorA)
		if err != nil {
			return pakkaSplatfestPlan{}, f, err
		}
		cb, err := parseHexRGBAColor(f.ColorB)
		if err != nil {
			return pakkaSplatfestPlan{}, f, err
		}
		colors = [][4]float32{ca, cb}
	}
	var specialStage *int
	if f.SpecialStage != "" {
		st, err := strconv.Atoi(f.SpecialStage)
		if err != nil || st < 0 {
			return pakkaSplatfestPlan{}, f, fmt.Errorf("invalid special_stage %q", f.SpecialStage)
		}
		specialStage = &st
	}
	announce, err := parseSplatfestTime("announce", f.Announce)
	if err != nil {
		return pakkaSplatfestPlan{}, f, err
	}
	start, err := parseSplatfestTime("start", f.Start)
	if err != nil {
		return pakkaSplatfestPlan{}, f, err
	}
	end, err := parseSplatfestTime("end", f.End)
	if err != nil {
		return pakkaSplatfestPlan{}, f, err
	}
	result, err := parseSplatfestTime("result", f.Result)
	if err != nil {
		return pakkaSplatfestPlan{}, f, err
	}
	return pakkaSplatfestPlan{
		Game:         "s2",
		ID:           f.ID,
		Teams:        []string{f.TeamA, f.TeamB},
		Colors:       colors,
		SpecialStage: specialStage,
		Announce:     announce,
		Start:        start,
		End:          end,
		Result:       &result,
	}, f, nil
}

func parseSplatfestRewardForm(r *http.Request) (pakkaSplatfestRewardPlan, pakkaRewardForm, error) {
	f := pakkaRewardForm{
		Game:       strings.ToLower(strings.TrimSpace(r.PostFormValue("game"))),
		FestID:     strings.TrimSpace(r.PostFormValue("fest_id")),
		ItemID:     strings.TrimSpace(r.PostFormValue("item_id")),
		Kind:       strings.ToLower(strings.TrimSpace(r.PostFormValue("kind"))),
		Reason:     strings.TrimSpace(r.PostFormValue("reason")),
		MinMatches: strings.TrimSpace(r.PostFormValue("min_matches")),
		WinnerOnly: r.PostFormValue("winner_only") != "",
		Team:       strings.TrimSpace(r.PostFormValue("team")),
	}
	if f.Kind == "" {
		f.Kind = "event"
	}
	if f.MinMatches == "" {
		f.MinMatches = "1"
	}
	minM, err := strconv.Atoi(f.MinMatches)
	if err != nil || minM < 0 {
		return pakkaSplatfestRewardPlan{}, f, fmt.Errorf("min_matches must be a non-negative integer")
	}
	if minM == 0 {
		minM = 1
	}
	if f.Game != "s1" && f.Game != "s2" && f.Game != "s3" {
		return pakkaSplatfestRewardPlan{}, f, fmt.Errorf("select game s1, s2, or s3")
	}
	if f.FestID == "" || f.ItemID == "" || f.Reason == "" {
		return pakkaSplatfestRewardPlan{}, f, fmt.Errorf("fest id, reward item id, and reason are required")
	}
	if f.WinnerOnly && f.Team != "" {
		return pakkaSplatfestRewardPlan{}, f, fmt.Errorf("winner only and team filter cannot both be set")
	}
	return pakkaSplatfestRewardPlan{
		Game:       f.Game,
		FestID:     f.FestID,
		ItemID:     f.ItemID,
		Kind:       f.Kind,
		Reason:     f.Reason,
		MinMatches: minM,
		WinnerOnly: f.WinnerOnly,
		Team:       f.Team,
	}, f, nil
}

func (s *Server) handlePakkaSplatfestSubmit(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.authorizePost(w, r)
	if !ok {
		return
	}
	if s.Pakka == nil {
		http.NotFound(w, r)
		return
	}
	by := approverName(s.adminUser(r, ws).DisplayName, ws.AccountID)
	v := s.buildSplatfestView(r.Context(), r, ws, by)

	game := strings.ToLower(strings.TrimSpace(r.PostFormValue("game")))
	var plan pakkaSplatfestPlan
	var err error
	switch game {
	case "s1":
		var f pakkaS1Form
		plan, f, err = parseS1SplatfestForm(r)
		v.S1 = f
	case "s2":
		var f pakkaS2Form
		plan, f, err = parseS2SplatfestForm(r)
		v.S2 = f
	case "s3":
		var f pakkaS3Form
		plan, f, err = parseS3SplatfestForm(r)
		v.S3 = f
	default:
		err = fmt.Errorf("select game s1, s2, or s3")
	}
	if err != nil {
		v.FormError = err.Error()
		s.render(w, http.StatusOK, "admin_pakka_splatfest.html", v)
		return
	}

	mode := strings.ToLower(strings.TrimSpace(r.PostFormValue("mode")))
	if mode == "dry-run" {
		res, err := s.Pakka.SplatfestDryRun(r.Context(), by, plan)
		if err != nil {
			s.log.Warn("pakka splatfest dry-run", "game", plan.Game, "id", plan.ID, "err", err)
			v.FormError = err.Error()
			s.render(w, http.StatusOK, "admin_pakka_splatfest.html", v)
			return
		}
		v.DryRun = &res
		s.render(w, http.StatusOK, "admin_pakka_splatfest.html", v)
		return
	}

	resp, err := s.Pakka.SplatfestPropose(r.Context(), by, plan)
	if err != nil {
		s.log.Warn("pakka splatfest propose", "game", plan.Game, "id", plan.ID, "err", err)
		v.FormError = err.Error()
		s.render(w, http.StatusOK, "admin_pakka_splatfest.html", v)
		return
	}
	_ = s.DB.AddAudit(r.Context(), ws.AccountID, "pakka.splatfest.propose",
		fmt.Sprintf("game=%s id=%s draft=%s", plan.Game, plan.ID, resp.DraftID))
	http.Redirect(w, r, "/admin/pakka/"+url.PathEscape(resp.DraftID), http.StatusSeeOther)
}

func (s *Server) handlePakkaSplatfestRewardSubmit(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.authorizePost(w, r)
	if !ok {
		return
	}
	if s.Pakka == nil {
		http.NotFound(w, r)
		return
	}
	by := approverName(s.adminUser(r, ws).DisplayName, ws.AccountID)
	v := s.buildSplatfestView(r.Context(), r, ws, by)

	plan, form, err := parseSplatfestRewardForm(r)
	v.Reward = form
	if err != nil {
		v.FormError = err.Error()
		s.render(w, http.StatusOK, "admin_pakka_splatfest.html", v)
		return
	}
	mode := strings.ToLower(strings.TrimSpace(r.PostFormValue("mode")))
	if mode == "" || mode == "preview" {
		prev, err := s.Pakka.SplatfestRewardPreview(r.Context(), by, plan)
		if err != nil {
			s.log.Warn("pakka splatfest reward preview", "game", plan.Game, "fest", plan.FestID, "err", err)
			v.FormError = err.Error()
			s.render(w, http.StatusOK, "admin_pakka_splatfest.html", v)
			return
		}
		v.RewardPreview = &prev
		s.render(w, http.StatusOK, "admin_pakka_splatfest.html", v)
		return
	}
	resp, err := s.Pakka.SplatfestRewardPropose(r.Context(), by, plan)
	if err != nil {
		s.log.Warn("pakka splatfest reward propose", "game", plan.Game, "fest", plan.FestID, "err", err)
		v.FormError = err.Error()
		s.render(w, http.StatusOK, "admin_pakka_splatfest.html", v)
		return
	}
	_ = s.DB.AddAudit(r.Context(), ws.AccountID, "pakka.splatfest.reward.propose",
		fmt.Sprintf("game=%s fest=%s item=%s draft=%s", plan.Game, plan.FestID, plan.ItemID, resp.DraftID))
	http.Redirect(w, r, "/admin/pakka/"+url.PathEscape(resp.DraftID), http.StatusSeeOther)
}

func (s *Server) handlePakkaSplatfestCancelS3(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.authorizePost(w, r)
	if !ok {
		return
	}
	if s.Pakka == nil {
		http.NotFound(w, r)
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		http.Error(w, "splatfest id is required", http.StatusBadRequest)
		return
	}
	by := approverName(s.adminUser(r, ws).DisplayName, ws.AccountID)
	if err := s.Pakka.SplatfestCancelS3(r.Context(), by, id); err != nil {
		s.log.Warn("pakka splatfest cancel s3", "id", id, "err", err)
		s.pakkaRefused(w, r, ws.AccountID, by, id, "splatfest.cancel", err)
		return
	}
	_ = s.DB.AddAudit(r.Context(), ws.AccountID, "pakka.splatfest.cancel", fmt.Sprintf("game=s3 id=%s", id))
	http.Redirect(w, r, "/admin/pakka/splatfest?m=cancelled", http.StatusSeeOther)
}
