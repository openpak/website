package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/openpak/website/internal/store"
)

// Canonical OpenPak Community (Fluxer) guild ID.
const CanonicalFluxerGuildID = "1582520607717720065"

var fluxerSnowflakeRe = regexp.MustCompile(`^[1-9][0-9]{0,19}$`)

// StaffChatAuthor is a staff member's individual identity in OpenPak Community.
type StaffChatAuthor struct {
	ID        string `json:"id"`
	Handle    string `json:"handle"`
	AvatarURL string `json:"avatar_url,omitempty"`
	Role      string `json:"role,omitempty"`
}

// StaffChatMessage represents one authoritative message in the private Fluxer
// staff channel. Every snowflake identifier is a string end-to-end.
type StaffChatMessage struct {
	ID        string          `json:"id"`
	ChannelID string          `json:"channel_id"`
	GuildID   string          `json:"guild_id"`
	Author    StaffChatAuthor `json:"author"`
	Body      string          `json:"body"`
	CreatedAt string          `json:"created_at"`
	EditedAt  string          `json:"edited_at,omitempty"`
	ReplyTo   string          `json:"reply_to,omitempty"`
	Pinned    bool            `json:"pinned"`
	Nonce     string          `json:"nonce,omitempty"`
}

// StaffChatEvent is pushed to live Staff Chat subscribers.
type StaffChatEvent struct {
	Type      string            `json:"type"` // message_create | message_update | message_delete | pin_update
	Message   *StaffChatMessage `json:"message,omitempty"`
	MessageID string            `json:"message_id,omitempty"`
	Pinned    *bool             `json:"pinned,omitempty"`
	At        string            `json:"at"`
}

// FluxerStaffConfig configures the private OpenPak Community staff channel.
// Live writes and reads fail closed unless ChannelID is explicitly configured.
type FluxerStaffConfig struct {
	Origin    string
	GuildID   string
	ChannelID string
	Token     string
	HTTP      *http.Client
	// CheckAccess verifies live Fluxer membership and private channel permissions
	// for the signed-in OpenPak account. Nil falls back to website Staff + Community
	// eligibility plus Fluxer private-channel overwrite verification.
	CheckAccess func(ctx context.Context, accountID, guildID, channelID string) (canWrite, canManage, ok bool)
}

func (c FluxerStaffConfig) configured() bool {
	return strings.TrimSpace(c.Origin) != "" &&
		fluxerSnowflakeRe.MatchString(strings.TrimSpace(c.GuildID)) &&
		fluxerSnowflakeRe.MatchString(strings.TrimSpace(c.ChannelID)) &&
		strings.TrimSpace(c.Token) != ""
}

func fluxerStaffConfigFromEnv() FluxerStaffConfig {
	origin := strings.TrimRight(strings.TrimSpace(os.Getenv("WEBSITE_FLUXER_ORIGIN")), "/")
	if origin == "" {
		origin = "https://community.openpak.org"
	}
	guild := strings.TrimSpace(os.Getenv("WEBSITE_FLUXER_GUILD_ID"))
	if guild == "" {
		guild = CanonicalFluxerGuildID
	}
	return FluxerStaffConfig{
		Origin:    origin,
		GuildID:   guild,
		ChannelID: strings.TrimSpace(os.Getenv("WEBSITE_FLUXER_STAFF_CHANNEL_ID")),
		Token:     strings.TrimSpace(os.Getenv("WEBSITE_FLUXER_STAFF_TOKEN")),
	}
}

type staffChatHub struct {
	mu           sync.Mutex
	subs         map[chan StaffChatEvent]string // channel -> accountID
	nonces       map[string]StaffChatMessage    // idempotency nonce -> created message
	order        []string
	cfg          *FluxerStaffConfig
	pollInterval time.Duration
	watchCancel  context.CancelFunc
	known        map[string]StaffChatMessage
	knownReady   bool
}

func compareSnowflake(a, b string) int {
	if len(a) != len(b) {
		if len(a) < len(b) {
			return -1
		}
		return 1
	}
	return strings.Compare(a, b)
}

func fluxerWireNonce(nonce string) string {
	nonce = strings.TrimSpace(nonce)
	if nonce == "" {
		return ""
	}
	// Fluxer enforces a <=25-char nonce limit; hash any client UUID/key to 24 hex chars.
	sum := sha256.Sum256([]byte(nonce))
	return fmt.Sprintf("%x", sum[:12])
}

func (h *staffChatHub) subscribe(accountID string, cfg FluxerStaffConfig) (chan StaffChatEvent, func()) {
	ch := make(chan StaffChatEvent, 32)
	h.mu.Lock()
	if h.subs == nil {
		h.subs = make(map[chan StaffChatEvent]string)
	}
	h.subs[ch] = accountID
	if h.watchCancel == nil && cfg.configured() {
		wctx, cancel := context.WithCancel(context.Background())
		h.watchCancel = cancel
		interval := h.pollInterval
		if interval <= 0 {
			interval = 2 * time.Second
		}
		go h.watchFluxer(wctx, cfg, interval)
	}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		delete(h.subs, ch)
		if len(h.subs) == 0 && h.watchCancel != nil {
			h.watchCancel()
			h.watchCancel = nil
			h.knownReady = false
			h.known = nil
		}
		h.mu.Unlock()
	}
}

func (h *staffChatHub) recordLocal(msg StaffChatMessage) {
	if msg.ID == "" {
		return
	}
	h.mu.Lock()
	if h.known == nil {
		h.known = make(map[string]StaffChatMessage)
	}
	h.known[msg.ID] = msg
	h.mu.Unlock()
}

func (h *staffChatHub) recordLocalDelete(id string) {
	if id == "" {
		return
	}
	h.mu.Lock()
	delete(h.known, id)
	h.mu.Unlock()
}

func (h *staffChatHub) recordLocalPin(id string, pinned bool) {
	if id == "" {
		return
	}
	h.mu.Lock()
	if m, ok := h.known[id]; ok {
		m.Pinned = pinned
		h.known[id] = m
	}
	h.mu.Unlock()
}

func (h *staffChatHub) watchFluxer(ctx context.Context, cfg FluxerStaffConfig, interval time.Duration) {
	syncOnce := func() {
		reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		var rawMsgs []fluxerRawMessage
		if _, err := fluxerCall(reqCtx, cfg, http.MethodGet, "/channels/"+cfg.ChannelID+"/messages?limit=50", nil, &rawMsgs); err != nil {
			return
		}
		msgs := make([]StaffChatMessage, 0, len(rawMsgs))
		for _, r := range rawMsgs {
			if !fluxerSnowflakeRe.MatchString(r.ID) {
				continue
			}
			msgs = append(msgs, convertFluxerMessage(cfg, r))
		}
		slices.SortFunc(msgs, func(a, b StaffChatMessage) int { return compareSnowflake(a.ID, b.ID) })

		var events []StaffChatEvent
		now := time.Now().UTC().Format(time.RFC3339)

		h.mu.Lock()
		if h.known == nil {
			h.known = make(map[string]StaffChatMessage, len(msgs))
		}
		if !h.knownReady {
			for _, m := range msgs {
				h.known[m.ID] = m
			}
			h.knownReady = true
			h.mu.Unlock()
			return
		}
		seen := make(map[string]bool, len(msgs))
		oldestID := ""
		if len(msgs) > 0 {
			oldestID = msgs[0].ID
		}
		for _, m := range msgs {
			seen[m.ID] = true
			prev, existed := h.known[m.ID]
			if !existed {
				h.known[m.ID] = m
				cp := m
				events = append(events, StaffChatEvent{Type: "message_create", Message: &cp, At: now})
				continue
			}
			if prev.Body != m.Body || prev.EditedAt != m.EditedAt {
				h.known[m.ID] = m
				cp := m
				events = append(events, StaffChatEvent{Type: "message_update", Message: &cp, At: now})
			} else if prev.Pinned != m.Pinned {
				h.known[m.ID] = m
				p := m.Pinned
				events = append(events, StaffChatEvent{Type: "pin_update", MessageID: m.ID, Pinned: &p, At: now})
			}
		}
		if oldestID != "" {
			for id := range h.known {
				if !seen[id] && compareSnowflake(id, oldestID) >= 0 {
					delete(h.known, id)
					events = append(events, StaffChatEvent{Type: "message_delete", MessageID: id, At: now})
				}
			}
		}
		h.mu.Unlock()

		for _, ev := range events {
			h.broadcast(ev)
		}
	}

	syncOnce()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			syncOnce()
		}
	}
}

func (h *staffChatHub) broadcast(ev StaffChatEvent) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

func (h *staffChatHub) rememberNonce(nonce string, msg StaffChatMessage) {
	if nonce == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.nonces == nil {
		h.nonces = make(map[string]StaffChatMessage)
	}
	if _, exists := h.nonces[nonce]; !exists {
		h.order = append(h.order, nonce)
		if len(h.order) > 256 {
			delete(h.nonces, h.order[0])
			h.order = h.order[1:]
		}
	}
	h.nonces[nonce] = msg
}

func (h *staffChatHub) lookupNonce(nonce string) (StaffChatMessage, bool) {
	if nonce == "" {
		return StaffChatMessage{}, false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	m, ok := h.nonces[nonce]
	return m, ok
}

// SetFluxerStaffConfig injects explicit Fluxer Staff Chat configuration (used in
// tests and production wiring). Never falls back to a public channel.
func (s *Server) SetFluxerStaffConfig(cfg FluxerStaffConfig) {
	s.staffChat.mu.Lock()
	defer s.staffChat.mu.Unlock()
	cp := cfg
	s.staffChat.cfg = &cp
}

func (s *Server) fluxerStaffCfg() FluxerStaffConfig {
	s.staffChat.mu.Lock()
	defer s.staffChat.mu.Unlock()
	if s.staffChat.cfg != nil {
		return *s.staffChat.cfg
	}
	return fluxerStaffConfigFromEnv()
}

type fluxerRawChannel struct {
	ID          string `json:"id"`
	GuildID     string `json:"guild_id"`
	Name        string `json:"name"`
	Type        int    `json:"type"`
	Permissions []struct {
		ID    string `json:"id"`
		Allow string `json:"allow"`
		Deny  string `json:"deny"`
	} `json:"permission_overwrites"`
}

type fluxerRawMessage struct {
	ID              string  `json:"id"`
	ChannelID       string  `json:"channel_id"`
	Content         string  `json:"content"`
	Timestamp       string  `json:"timestamp"`
	EditedTimestamp *string `json:"edited_timestamp"`
	Pinned          bool    `json:"pinned"`
	Nonce           string  `json:"nonce,omitempty"`
	Author          struct {
		ID         string `json:"id"`
		Username   string `json:"username"`
		GlobalName string `json:"global_name"`
		AvatarURL  string `json:"avatar_url"`
	} `json:"author"`
	MessageReference *struct {
		MessageID string `json:"message_id"`
	} `json:"message_reference"`
}

func fluxerCall(ctx context.Context, cfg FluxerStaffConfig, method, path string, body, out any) (int, error) {
	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		if err != nil {
			return 0, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(cfg.Origin, "/")+"/api/v1"+path, bytes.NewReader(raw))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bot "+strings.TrimPrefix(cfg.Token, "Bot "))
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	cli := cfg.HTTP
	if cli == nil {
		cli = &http.Client{
			Timeout:       10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
	}
	resp, err := cli.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.StatusCode, fmt.Errorf("fluxer status %d", resp.StatusCode)
	}
	if out != nil {
		if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out); err != nil {
			return resp.StatusCode, err
		}
	}
	return resp.StatusCode, nil
}

func verifyFluxerPrivateChannel(ctx context.Context, cfg FluxerStaffConfig) (fluxerRawChannel, error) {
	var ch fluxerRawChannel
	code, err := fluxerCall(ctx, cfg, http.MethodGet, "/channels/"+cfg.ChannelID, nil, &ch)
	if err != nil {
		if code == http.StatusForbidden || code == http.StatusNotFound {
			return ch, errors.New("private staff channel access denied")
		}
		return ch, err
	}
	if ch.ID != cfg.ChannelID || ch.GuildID != cfg.GuildID || ch.Type != 0 {
		return ch, errors.New("channel does not match configured OpenPak Community guild")
	}
	private := false
	for _, p := range ch.Permissions {
		if p.ID != cfg.GuildID {
			continue
		}
		deny, _ := strconv.ParseUint(p.Deny, 10, 64)
		allow, _ := strconv.ParseUint(p.Allow, 10, 64)
		if deny&1024 != 0 && allow&1024 == 0 {
			private = true
		}
	}
	if !private {
		return ch, errors.New("refusing to connect to a non-private channel")
	}
	return ch, nil
}

func convertFluxerMessage(cfg FluxerStaffConfig, m fluxerRawMessage) StaffChatMessage {
	handle := strings.TrimSpace(m.Author.GlobalName)
	if handle == "" {
		handle = strings.TrimSpace(m.Author.Username)
	}
	if handle == "" {
		handle = "staff"
	}
	replyTo := ""
	if m.MessageReference != nil && fluxerSnowflakeRe.MatchString(m.MessageReference.MessageID) {
		replyTo = m.MessageReference.MessageID
	}
	edited := ""
	if m.EditedTimestamp != nil {
		edited = *m.EditedTimestamp
	}
	return StaffChatMessage{
		ID:        m.ID,
		ChannelID: cfg.ChannelID,
		GuildID:   cfg.GuildID,
		Author: StaffChatAuthor{
			ID:        m.Author.ID,
			Handle:    handle,
			AvatarURL: m.Author.AvatarURL,
		},
		Body:      m.Content,
		CreatedAt: m.Timestamp,
		EditedAt:  edited,
		ReplyTo:   replyTo,
		Pinned:    m.Pinned,
		Nonce:     m.Nonce,
	}
}

func (s *Server) authorizeStaffChat(ctx context.Context, actor, role string, cfg FluxerStaffConfig) (canWrite, canManage bool, ch fluxerRawChannel, code int, msg string) {
	if role == "" || role == "reviewer" || !slices.Contains([]string{"admin", "moderator", "developer"}, role) {
		return false, false, ch, http.StatusForbidden, "staff chat access required"
	}
	if !cfg.configured() {
		return false, false, ch, http.StatusServiceUnavailable, "OpenPak Community private staff channel is not configured on this server."
	}
	if cfg.CheckAccess != nil {
		w, m, ok := cfg.CheckAccess(ctx, actor, cfg.GuildID, cfg.ChannelID)
		if !ok {
			return false, false, ch, http.StatusForbidden, "Community private staff channel access revoked"
		}
		canWrite, canManage = w, m
	} else {
		if s.Chat == nil || s.Chat.CommunityEligible == nil || !s.Chat.CommunityEligible(ctx, actor) {
			return false, false, ch, http.StatusForbidden, "Community eligibility required"
		}
		canWrite = true
		canManage = role == "admin" || role == "moderator"
	}
	verified, err := verifyFluxerPrivateChannel(ctx, cfg)
	if err != nil {
		return false, false, ch, http.StatusForbidden, err.Error()
	}
	return canWrite, canManage, verified, http.StatusOK, ""
}

func (s *Server) staffChatAuthor(ctx context.Context, accountID, role string) StaffChatAuthor {
	a := StaffChatAuthor{ID: accountID, Handle: accountID, Role: role}
	if s.Identity != nil {
		if acct, err := s.Identity.GetAccount(ctx, accountID); err == nil && acct.ID == accountID {
			if strings.TrimSpace(acct.Handle) != "" {
				a.Handle = "@" + strings.TrimPrefix(strings.TrimSpace(acct.Handle), "@")
			}
			a.AvatarURL = s.avatarURL(ctx, acct.ID)
		}
	}
	return a
}

func (s *Server) handleStaffChat(w http.ResponseWriter, r *http.Request, t store.APIToken) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx := r.Context()
	role, _ := ctx.Value(staffRoleKey{}).(string)
	cfg := s.fluxerStaffCfg()
	canWrite, canManage, ch, status, errMsg := s.authorizeStaffChat(ctx, t.AccountID, role, cfg)
	if status != http.StatusOK {
		code := "forbidden"
		if status == http.StatusServiceUnavailable {
			code = "staff_chat_unconfigured"
		}
		writeJSON(w, status, map[string]any{
			"error":      errMsg,
			"code":       code,
			"configured": cfg.configured(),
			"guild_id":   cfg.GuildID,
		})
		return
	}

	var cmd struct {
		Action    string `json:"action"`
		After     string `json:"after"`
		Before    string `json:"before"`
		Search    string `json:"search"`
		Pinned    bool   `json:"pinned"`
		Body      string `json:"body"`
		ReplyTo   string `json:"reply_to"`
		MessageID string `json:"message_id"`
		Nonce     string `json:"nonce"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid staff chat request")
		return
	}
	if cmd.Action == "" {
		cmd.Action = "history"
	}
	if cmd.After != "" && !fluxerSnowflakeRe.MatchString(cmd.After) {
		writeError(w, http.StatusBadRequest, "invalid after cursor")
		return
	}
	if cmd.Before != "" && !fluxerSnowflakeRe.MatchString(cmd.Before) {
		writeError(w, http.StatusBadRequest, "invalid before cursor")
		return
	}
	if cmd.ReplyTo != "" && !fluxerSnowflakeRe.MatchString(cmd.ReplyTo) {
		writeError(w, http.StatusBadRequest, "invalid reply_to id")
		return
	}
	if cmd.MessageID != "" && !fluxerSnowflakeRe.MatchString(cmd.MessageID) {
		writeError(w, http.StatusBadRequest, "invalid message_id")
		return
	}

	channelInfo := map[string]any{
		"id":         ch.ID,
		"guild_id":   ch.GuildID,
		"name":       ch.Name,
		"private":    true,
		"can_write":  canWrite,
		"can_manage": canManage,
		"origin":     cfg.Origin,
	}

	switch cmd.Action {
	case "history":
		path := "/channels/" + cfg.ChannelID + "/messages?limit=50"
		if cmd.Pinned {
			path = "/channels/" + cfg.ChannelID + "/pins"
		} else if cmd.After != "" {
			path += "&after=" + cmd.After
		} else if cmd.Before != "" {
			path += "&before=" + cmd.Before
		}
		var raw []fluxerRawMessage
		if _, err := fluxerCall(ctx, cfg, http.MethodGet, path, nil, &raw); err != nil {
			writeError(w, http.StatusBadGateway, "OpenPak Community chat unavailable")
			return
		}
		q := strings.ToLower(strings.TrimSpace(cmd.Search))
		msgs := make([]StaffChatMessage, 0, len(raw))
		for _, m := range raw {
			if !fluxerSnowflakeRe.MatchString(m.ID) {
				continue
			}
			converted := convertFluxerMessage(cfg, m)
			if q != "" && !strings.Contains(strings.ToLower(converted.Body+" "+converted.Author.Handle), q) {
				continue
			}
			msgs = append(msgs, converted)
		}
		// Sort oldest-first using string snowflake comparison (length then lex).
		slices.SortFunc(msgs, func(a, b StaffChatMessage) int {
			if len(a.ID) != len(b.ID) {
				return len(a.ID) - len(b.ID)
			}
			return strings.Compare(a.ID, b.ID)
		})
		writeJSON(w, http.StatusOK, map[string]any{
			"channel":  channelInfo,
			"messages": msgs,
		})
		return

	case "send":
		if !canWrite {
			writeError(w, http.StatusForbidden, "write permission required")
			return
		}
		body := strings.TrimSpace(cmd.Body)
		if body == "" || len(body) > 2000 {
			writeError(w, http.StatusBadRequest, "message body must be 1..2000 characters")
			return
		}
		nonce := strings.TrimSpace(cmd.Nonce)
		if existing, ok := s.staffChat.lookupNonce(nonce); ok {
			writeJSON(w, http.StatusOK, map[string]any{"channel": channelInfo, "message": existing, "duplicate": true})
			return
		}
		author := s.staffChatAuthor(ctx, t.AccountID, role)
		payload := map[string]any{
			"content":          body,
			"allowed_mentions": map[string]any{"parse": []string{}},
		}
		if wireNonce := fluxerWireNonce(nonce); wireNonce != "" {
			payload["nonce"] = wireNonce
		}
		if cmd.ReplyTo != "" {
			payload["message_reference"] = map[string]string{"message_id": cmd.ReplyTo, "channel_id": cfg.ChannelID}
		}
		var created fluxerRawMessage
		if code, err := fluxerCall(ctx, cfg, http.MethodPost, "/channels/"+cfg.ChannelID+"/messages", payload, &created); err != nil {
			if s.log != nil {
				s.log.Warn("staff chat send failed", "fluxer_status", code, "err", err)
			}
			writeError(w, http.StatusBadGateway, "failed to send message to OpenPak Community")
			return
		}
		msg := convertFluxerMessage(cfg, created)
		// Preserve individual staff identity from the authenticated server session.
		msg.Author = author
		msg.Nonce = nonce
		s.staffChat.recordLocal(msg)
		s.staffChat.rememberNonce(nonce, msg)
		s.staffChat.broadcast(StaffChatEvent{
			Type:    "message_create",
			Message: &msg,
			At:      time.Now().UTC().Format(time.RFC3339),
		})
		writeJSON(w, http.StatusOK, map[string]any{"channel": channelInfo, "message": msg})
		return

	case "edit":
		if !canWrite || cmd.MessageID == "" {
			writeError(w, http.StatusBadRequest, "message_id and write permission required")
			return
		}
		body := strings.TrimSpace(cmd.Body)
		if body == "" || len(body) > 2000 {
			writeError(w, http.StatusBadRequest, "message body must be 1..2000 characters")
			return
		}
		var edited fluxerRawMessage
		if code, err := fluxerCall(ctx, cfg, http.MethodPatch, "/channels/"+cfg.ChannelID+"/messages/"+cmd.MessageID, map[string]any{"content": body, "allowed_mentions": map[string]any{"parse": []string{}}}, &edited); err != nil {
			if s.log != nil {
				s.log.Warn("staff chat edit failed", "fluxer_status", code, "err", err)
			}
			writeError(w, http.StatusBadGateway, "failed to edit message")
			return
		}
		msg := convertFluxerMessage(cfg, edited)
		msg.Author = s.staffChatAuthor(ctx, t.AccountID, role)
		if msg.EditedAt == "" {
			msg.EditedAt = time.Now().UTC().Format(time.RFC3339)
		}
		s.staffChat.recordLocal(msg)
		s.staffChat.broadcast(StaffChatEvent{
			Type:    "message_update",
			Message: &msg,
			At:      time.Now().UTC().Format(time.RFC3339),
		})
		writeJSON(w, http.StatusOK, map[string]any{"channel": channelInfo, "message": msg})
		return

	case "delete":
		if !canManage && !canWrite || cmd.MessageID == "" {
			writeError(w, http.StatusBadRequest, "message_id required")
			return
		}
		if code, err := fluxerCall(ctx, cfg, http.MethodDelete, "/channels/"+cfg.ChannelID+"/messages/"+cmd.MessageID, nil, nil); err != nil {
			if s.log != nil {
				s.log.Warn("staff chat delete failed", "fluxer_status", code, "err", err)
			}
			writeError(w, http.StatusBadGateway, "failed to delete message")
			return
		}
		s.staffChat.recordLocalDelete(cmd.MessageID)
		s.staffChat.broadcast(StaffChatEvent{
			Type:      "message_delete",
			MessageID: cmd.MessageID,
			At:        time.Now().UTC().Format(time.RFC3339),
		})
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message_id": cmd.MessageID})
		return

	case "pin", "unpin":
		if !canManage || cmd.MessageID == "" {
			writeError(w, http.StatusForbidden, "channel manage permission and message_id required")
			return
		}
		method := http.MethodPut
		pinned := true
		if cmd.Action == "unpin" {
			method = http.MethodDelete
			pinned = false
		}
		if code, err := fluxerCall(ctx, cfg, method, "/channels/"+cfg.ChannelID+"/pins/"+cmd.MessageID, nil, nil); err != nil {
			if s.log != nil {
				s.log.Warn("staff chat pin failed", "fluxer_status", code, "err", err)
			}
			writeError(w, http.StatusBadGateway, "failed to update pin")
			return
		}
		s.staffChat.recordLocalPin(cmd.MessageID, pinned)
		s.staffChat.broadcast(StaffChatEvent{
			Type:      "pin_update",
			MessageID: cmd.MessageID,
			Pinned:    &pinned,
			At:        time.Now().UTC().Format(time.RFC3339),
		})
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message_id": cmd.MessageID, "pinned": pinned})
		return

	default:
		writeError(w, http.StatusBadRequest, "invalid staff chat action")
	}
}

func (s *Server) handleStaffChatStream(w http.ResponseWriter, r *http.Request, t store.APIToken) {
	ctx := r.Context()
	role, _ := ctx.Value(staffRoleKey{}).(string)
	cfg := s.fluxerStaffCfg()
	_, _, _, status, errMsg := s.authorizeStaffChat(ctx, t.AccountID, role, cfg)
	if status != http.StatusOK {
		writeError(w, status, errMsg)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unavailable")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	fmt.Fprintf(w, "event: connected\ndata: {\"channel_id\":%q,\"guild_id\":%q}\n\n", cfg.ChannelID, cfg.GuildID)
	flusher.Flush()

	ch, unsub := s.staffChat.subscribe(t.AccountID, cfg)
	defer unsub()
	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, _, _, st, _ := s.authorizeStaffChat(ctx, t.AccountID, role, cfg); st != http.StatusOK {
				fmt.Fprintf(w, "event: revoked\ndata: {\"error\":\"access revoked\"}\n\n")
				flusher.Flush()
				return
			}
			fmt.Fprintf(w, ": heartbeat\n\n")
			flusher.Flush()
		case ev := <-ch:
			raw, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, raw)
			flusher.Flush()
		}
	}
}
