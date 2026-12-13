// SPDX-License-Identifier: AGPL-3.0-only
package fairplay

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"time"
)

type Case struct {
	ID, Account, Title, Board, Kind, Evidence, Status, Reporter, Session string
	At, Last, Until                                                      time.Time
	Count                                                                int
	History                                                              []struct {
		At                    time.Time
		Actor, Action, Reason string
	}
}
type Data struct {
	Enforce bool
	Cases   []Case
	Peers   []struct {
		ID, Title, Name string
		At              time.Time
	}
}

func Enabled() bool { return os.Getenv("FAIRPLAY_URL") != "" && os.Getenv("FAIRPLAY_WEB_KEY") != "" }
func Call(w http.ResponseWriter, r *http.Request, op, actor string) (Data, bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	var data Data
	if !Enabled() {
		http.NotFound(w, r)
		return data, false
	}
	q := map[string]string{"Op": op, "Actor": actor}
	if r.Method == "POST" {
		q["ID"] = r.PostFormValue("id")
		q["Reason"] = r.PostFormValue("reason")
		if op == "review" {
			q["Action"] = r.PostFormValue("action")
		}
	}
	raw, _ := json.Marshal(q)
	req, err := http.NewRequestWithContext(r.Context(), "POST", os.Getenv("FAIRPLAY_URL"), bytes.NewReader(raw))
	if err == nil {
		req.Header.Set("Authorization", "Bearer "+os.Getenv("FAIRPLAY_WEB_KEY"))
		req.Header.Set("Content-Type", "application/json")
		resp, err := (&http.Client{Timeout: 4 * time.Second}).Do(req)
		if err == nil {
			defer resp.Body.Close()
			if resp.StatusCode == 200 && json.NewDecoder(resp.Body).Decode(&data) == nil {
				return data, true
			}
			if resp.StatusCode == 400 || resp.StatusCode == 403 || resp.StatusCode == 409 || resp.StatusCode == 404 {
				http.Error(w, "This request is unavailable, expired or already submitted. Refresh the page and check the details.", resp.StatusCode)
				return data, false
			}
		}
	}
	http.Error(w, "Fair play is temporarily unavailable.", 503)
	return data, false
}
