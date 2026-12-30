package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/openpak/website/internal/store"
)

type dmRequest struct {
	Actor   string `json:"actor"`
	Peer    string `json:"peer,omitempty"`
	Action  string `json:"action"`
	Before  string `json:"before,omitempty"`
	Body    string `json:"body,omitempty"`
	Nonce   string `json:"nonce,omitempty"`
	Through string `json:"through,omitempty"`
}

type dmMessage struct {
	ID         string    `json:"id"`
	Mine       bool      `json:"mine"`
	Body       string    `json:"body"`
	Timestamp  time.Time `json:"timestamp"`
	Attachment bool      `json:"attachment"`
}

type dmResponse struct {
	Conversations []struct {
		Subject string `json:"subject"`
		Last    string `json:"last"`
		Unread  bool   `json:"unread"`
	} `json:"conversations"`
	Messages []dmMessage `json:"messages"`
	Message  *dmMessage  `json:"message"`
	OK       bool        `json:"ok"`
}

func dmCall(ctx context.Context, socket string, in dmRequest) (dmResponse, int) {
	var out dmResponse
	dir, err := os.Lstat(filepath.Dir(socket))
	if !filepath.IsAbs(socket) || err != nil || !dir.IsDir() || dir.Mode().Perm() != 0700 {
		return out, 503
	}
	body, err := json.Marshal(in)
	if err != nil {
		return out, 400
	}
	req, err := http.NewRequestWithContext(ctx, "POST", "http://localhost/v1/dms", bytes.NewReader(body))
	if err != nil {
		return out, 503
	}
	client := http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		}}}
	res, err := client.Do(req)
	if err != nil {
		return out, 503
	}
	defer res.Body.Close()
	if res.StatusCode == 403 {
		return out, 403
	}
	if res.StatusCode != 200 {
		return out, 503
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil || len(data) >= 1<<20 || json.Unmarshal(data, &out) != nil {
		return out, 503
	}
	return out, 200
}

var dmNonce = regexp.MustCompile("^[A-Za-z0-9_-]{1,32}$")

func validDMID(id string) bool {
	n, err := strconv.ParseInt(id, 10, 64)
	return err == nil && n > 0 && strconv.FormatInt(n, 10) == id
}

func (in *dmRequest) parse(r *http.Request, w http.ResponseWriter) bool {
	if in.Action == "history" {
		in.Before = r.URL.Query().Get("before")
		return in.Before == "" || validDMID(in.Before)
	}
	if in.Action == "list" {
		return true
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
	d.DisallowUnknownFields()
	if in.Action == "read" {
		var ack struct {
			Through string `json:"through"`
		}
		if d.Decode(&ack) != nil || d.Decode(new(any)) != io.EOF {
			return false
		}
		in.Through = ack.Through
		return validDMID(in.Through)
	}
	var send struct {
		Body  string `json:"body"`
		Nonce string `json:"nonce"`
	}
	if d.Decode(&send) != nil || d.Decode(new(any)) != io.EOF {
		return false
	}
	in.Body, in.Nonce = send.Body, send.Nonce
	return strings.TrimSpace(in.Body) != "" && len(utf16.Encode([]rune(in.Body))) <= 2000 && dmNonce.MatchString(in.Nonce)
}

func (s *Server) communityDM(action string) func(http.ResponseWriter, *http.Request, store.APIToken) {
	return func(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
		w.Header().Set("Cache-Control", "no-store")
		if s.CommunitySubject == nil || s.FluxerHandle == nil || s.Social == nil {
			writeError(w, 503, "unavailable")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()
		actor := tok.AccountID
		eligible := func(id string) bool { handle, err := s.FluxerHandle(ctx, id); return err == nil && handle != "" }
		allowed := func(id string) bool {
			return actor != id && s.Social.CanMessage(ctx, actor, id) == nil && s.Social.CanMessage(ctx, id, actor) == nil && eligible(id)
		}
		in := dmRequest{Action: action, Actor: s.CommunitySubject(actor)}
		if !in.parse(r, w) {
			writeError(w, 400, "invalid message request")
			return
		}
		if in.Actor == "" || !eligible(actor) {
			writeError(w, 403, "unavailable")
			return
		}
		if action != "list" {
			peer := r.PathValue("peer")
			in.Peer = s.CommunitySubject(peer)
			if in.Peer == "" || !allowed(peer) {
				writeError(w, 403, "unavailable")
				return
			}
		}
		out, status := dmCall(ctx, s.CommunityDMSocket, in)
		if status != 200 {
			writeError(w, status, "community messages unavailable")
			return
		}
		switch action {
		case "list":
			friends, err := s.Social.ListFriends(ctx, actor)
			if err != nil || out.Conversations == nil {
				break
			}
			bySubject := map[string]string{}
			for _, f := range friends {
				if sub := s.CommunitySubject(f.AccountID); sub != "" {
					bySubject[sub] = f.AccountID
				}
			}
			type row struct {
				Peer   string `json:"peer"`
				Last   string `json:"last"`
				Unread bool   `json:"unread"`
			}
			rows := []row{}
			for _, conv := range out.Conversations {
				if id := bySubject[conv.Subject]; id != "" && validDMID(conv.Last) && allowed(id) {
					rows = append(rows, row{id, conv.Last, conv.Unread})
				}
			}
			sort.Slice(rows, func(i, j int) bool {
				a, b := rows[i].Last, rows[j].Last
				return len(a) > len(b) || len(a) == len(b) && a > b
			})
			writeJSON(w, 200, map[string]any{"conversations": rows})
			return
		case "send":
			if out.Message != nil && out.Message.Mine && validDMID(out.Message.ID) {
				writeJSON(w, 201, map[string]any{"message": out.Message})
				return
			}
		case "history":
			if out.Messages != nil {
				writeJSON(w, 200, map[string]any{"messages": out.Messages})
				return
			}
		case "read":
			if out.OK {
				writeJSON(w, 200, map[string]bool{"ok": true})
				return
			}
		}
		writeError(w, 503, "community messages unavailable")
	}
}
