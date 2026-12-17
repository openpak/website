package pages

import (
	"encoding/json"
	"github.com/openpak/website/internal/store"
	"net/http"
	"strings"
)

type resultOption struct {
	Game    int64  `json:"game"`
	Name    string `json:"name"`
	Console string `json:"console"`
	Verse   string `json:"verse"`
	Client  string `json:"client"`
	OS      string `json:"os"`
	Works   int    `json:"works"`
	Broken  int    `json:"broken"`
}

// CommunityResults uses the catalogue's exact compatibility grid. Authentication
// and CSRF are handled by the calling transport. No identity comes from JSON.
func CommunityResults(w http.ResponseWriter, r *http.Request, db store.Store, account string, raw string) {
	w.Header().Set("Cache-Control", "private, no-store")
	var in struct {
		Game       int64
		Client, OS string
		Works      *bool
	}
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if account == "" || len(raw) > 1024 || !json.Valid([]byte(raw)) || !strings.HasPrefix(strings.TrimSpace(raw), "{") || d.Decode(&in) != nil {
		http.Error(w, "Invalid result", 400)
		return
	}
	ctx := r.Context()
	titles, err := db.ListRequests(ctx, "title", "")
	if err != nil {
		http.Error(w, "Catalogue unavailable", 503)
		return
	}
	var options []resultOption
	valid := false
	for _, t := range titles {
		if VerseURL(t) == "" || t.Console == "" {
			continue
		}
		for _, p := range playTargetsOf(t.Console) {
			for _, os := range p.OSes {
				options = append(options, resultOption{Game: t.ID, Name: t.Name, Console: t.Console, Verse: verseCommunityID(t.Name), Client: p.Client, OS: os})
				if t.ID == in.Game && p.Client == in.Client && os == in.OS {
					valid = true
				}
			}
		}
	}
	if in.Works != nil {
		if !valid {
			http.Error(w, "Unknown game or device", 400)
			return
		}
		if err = db.ReportCompat(ctx, in.Game, account, in.Client, in.OS, *in.Works); err != nil {
			http.Error(w, "Unable to save", 503)
			return
		}
	} else if in.Game != 0 || in.Client != "" || in.OS != "" {
		http.Error(w, "Missing verdict", 400)
		return
	}
	counts, err := db.ListCompat(ctx)
	if err != nil {
		http.Error(w, "Counts unavailable", 503)
		return
	}
	type key struct {
		game       int64
		client, os string
	}
	by := map[key]store.CompatTally{}
	for _, c := range counts {
		by[key{c.RequestID, c.Client, c.OS}] = c
	}
	for i, o := range options {
		c := by[key{o.Game, o.Client, o.OS}]
		options[i].Works = c.Works
		options[i].Broken = c.Broken
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"options": options})
}
