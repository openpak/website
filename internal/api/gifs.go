package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/openpak/website/internal/store"
)

const (
	defaultKlipyBase  = "https://api.klipy.com"
	maxGifProxyBytes  = 8 << 20 // 8 MiB (OpenVerse ceiling)
	maxChatGifBytes   = 4 << 20 // 4 MiB (chat/DM/group ceiling)
	maxGifCacheItems  = 200
	gifCacheTrendTTL  = 60 * time.Second
	gifCacheSearchTTL = 30 * time.Second
)

// GifItem is a privacy-preserving proxied GIF result returned to Community clients.
type GifItem struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	PreviewURL string `json:"preview_url"`
	GifURL     string `json:"gif_url"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	Size       int    `json:"size"`
}

type gifCacheEntry struct {
	expires  time.Time
	items    []GifItem
	nextPage int
}

var (
	gifCacheMu sync.Mutex
	gifCache   = map[string]gifCacheEntry{}
)

func (s *Server) gifSigningKey() []byte {
	h := hmac.New(sha256.New, []byte("openpak-gif-proxy-v1"))
	h.Write([]byte(strings.TrimSpace(os.Getenv("KLIPY_API_KEY"))))
	h.Write([]byte{0})
	h.Write([]byte(strings.TrimSpace(os.Getenv("WEBSITE_SESSION_SECRET"))))
	return h.Sum(nil)
}

func (s *Server) signGifURL(raw string) string {
	enc := base64.RawURLEncoding.EncodeToString([]byte(raw))
	mac := hmac.New(sha256.New, s.gifSigningKey())
	mac.Write([]byte(enc))
	sig := hex.EncodeToString(mac.Sum(nil))
	return "/api/v1/community/gif-media?u=" + enc + "&sig=" + sig
}

func (s *Server) verifySignedGifURL(enc, sigHex string) (string, bool) {
	if enc == "" || sigHex == "" || len(enc) > 2048 || len(sigHex) != 64 {
		return "", false
	}
	sig, err := hex.DecodeString(sigHex)
	if err != nil {
		return "", false
	}
	mac := hmac.New(sha256.New, s.gifSigningKey())
	mac.Write([]byte(enc))
	if !hmac.Equal(sig, mac.Sum(nil)) {
		return "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(enc)
	if err != nil {
		return "", false
	}
	u := string(raw)
	if !isAllowedKlipyMediaURL(u) {
		return "", false
	}
	return u, true
}

func isAllowedKlipyMediaURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "klipy.com" || strings.HasSuffix(host, ".klipy.com")
}

type klipyVariant struct {
	URL    string `json:"url"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Size   int    `json:"size"`
}

type klipySizeGroup struct {
	Gif  *klipyVariant `json:"gif"`
	Webp *klipyVariant `json:"webp"`
}

func (s *Server) handleCommunityGifs(w http.ResponseWriter, r *http.Request, tok store.APIToken) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx := r.Context()
	if s.Chat == nil || s.Chat.CommunityEligible == nil || !s.Chat.CommunityEligible(ctx, tok.AccountID) {
		writeError(w, http.StatusForbidden, "unavailable")
		return
	}
	apiKey := strings.TrimSpace(os.Getenv("KLIPY_API_KEY"))
	if apiKey == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"configured": false,
			"items":      []GifItem{},
			"next_page":  0,
		})
		return
	}

	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len([]rune(q)) > 80 {
		q = string([]rune(q)[:80])
	}
	page := 1
	if raw := strings.TrimSpace(r.URL.Query().Get("page")); raw != "" {
		p, err := strconv.Atoi(raw)
		if err != nil || p < 1 {
			p = 1
		} else if p > 10 {
			p = 10
		}
		page = p
	}

	cacheKey := strings.ToLower(q) + "\x00" + strconv.Itoa(page)
	now := time.Now()
	gifCacheMu.Lock()
	if ent, ok := gifCache[cacheKey]; ok && now.Before(ent.expires) {
		items := ent.items
		nextPage := ent.nextPage
		gifCacheMu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{
			"configured": true,
			"items":      items,
			"next_page":  nextPage,
		})
		return
	}
	gifCacheMu.Unlock()

	base := strings.TrimRight(strings.TrimSpace(os.Getenv("KLIPY_API_BASE")), "/")
	if base == "" {
		base = defaultKlipyBase
	}
	anonSum := sha256.Sum256([]byte(tok.AccountID))
	anonID := hex.EncodeToString(anonSum[:8])

	params := url.Values{}
	params.Set("page", strconv.Itoa(page))
	params.Set("per_page", "24")
	params.Set("customer_id", anonID)
	params.Set("content_filter", "medium")
	endpoint := base + "/api/v1/" + url.PathEscape(apiKey) + "/gifs/trending?" + params.Encode()
	ttl := gifCacheTrendTTL
	if q != "" {
		params.Set("q", q)
		endpoint = base + "/api/v1/" + url.PathEscape(apiKey) + "/gifs/search?" + params.Encode()
		ttl = gifCacheSearchTTL
	}

	callCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(callCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		writeError(w, http.StatusBadGateway, "gif search unavailable")
		return
	}
	req.Header.Set("Accept", "application/json")
	client := &http.Client{
		Timeout:       8 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	res, err := client.Do(req)
	if err != nil {
		if s.log != nil {
			s.log.Warn("gifs: upstream request failed", "err", err)
		}
		writeError(w, http.StatusBadGateway, "gif search unavailable")
		return
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		if s.log != nil {
			s.log.Warn("gifs: upstream non-200", "status", res.StatusCode)
		}
		writeError(w, http.StatusBadGateway, "gif search unavailable")
		return
	}

	var parsed struct {
		Result bool `json:"result"`
		Data   struct {
			HasNext bool `json:"has_next"`
			Data    []struct {
				ID    any    `json:"id"`
				Slug  string `json:"slug"`
				Title string `json:"title"`
				File  struct {
					HD *klipySizeGroup `json:"hd"`
					MD *klipySizeGroup `json:"md"`
					SM *klipySizeGroup `json:"sm"`
					XS *klipySizeGroup `json:"xs"`
				} `json:"file"`
			} `json:"data"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(&parsed); err != nil {
		writeError(w, http.StatusBadGateway, "gif search unavailable")
		return
	}

	allowMedia := func(v *klipyVariant) bool {
		return v != nil && v.URL != "" && (base != defaultKlipyBase || isAllowedKlipyMediaURL(v.URL))
	}
	items := make([]GifItem, 0, len(parsed.Data.Data))
	for _, raw := range parsed.Data.Data {
		var preview *klipyVariant
		for _, cand := range []*klipyVariant{
			variantOf(raw.File.SM, true),
			variantOf(raw.File.XS, true),
			variantOf(raw.File.SM, false),
			variantOf(raw.File.MD, true),
			variantOf(raw.File.XS, false),
			variantOf(raw.File.MD, false),
		} {
			if allowMedia(cand) {
				preview = cand
				break
			}
		}
		var full *klipyVariant
		for _, cand := range []*klipyVariant{
			variantOf(raw.File.MD, false),
			variantOf(raw.File.SM, false),
			variantOf(raw.File.XS, false),
			variantOf(raw.File.HD, false),
		} {
			if allowMedia(cand) && (cand.Size == 0 || cand.Size <= maxChatGifBytes) {
				full = cand
				break
			}
		}
		if full == nil {
			for _, cand := range []*klipyVariant{
				variantOf(raw.File.SM, false),
				variantOf(raw.File.XS, false),
				variantOf(raw.File.MD, false),
				variantOf(raw.File.HD, false),
			} {
				if allowMedia(cand) {
					full = cand
					break
				}
			}
		}
		if preview == nil || full == nil {
			continue
		}
		idStr := raw.Slug
		switch v := raw.ID.(type) {
		case string:
			if strings.TrimSpace(v) != "" {
				idStr = strings.TrimSpace(v)
			}
		case float64:
			idStr = strconv.FormatInt(int64(v), 10)
		}
		if idStr == "" {
			continue
		}
		wPx, hPx := full.Width, full.Height
		if wPx <= 0 || hPx <= 0 {
			wPx, hPx = preview.Width, preview.Height
		}
		title := strings.TrimSpace(raw.Title)
		if title == "" {
			title = strings.ReplaceAll(raw.Slug, "-", " ")
		}
		items = append(items, GifItem{
			ID:         idStr,
			Title:      title,
			PreviewURL: s.signGifURL(preview.URL),
			GifURL:     s.signGifURL(full.URL),
			Width:      wPx,
			Height:     hPx,
			Size:       full.Size,
		})
	}

	nextPage := 0
	if parsed.Data.HasNext && page < 10 {
		nextPage = page + 1
	}

	gifCacheMu.Lock()
	if len(gifCache) >= maxGifCacheItems {
		for k, v := range gifCache {
			if now.After(v.expires) {
				delete(gifCache, k)
			}
		}
		if len(gifCache) >= maxGifCacheItems {
			gifCache = map[string]gifCacheEntry{}
		}
	}
	gifCache[cacheKey] = gifCacheEntry{
		expires:  now.Add(ttl),
		items:    items,
		nextPage: nextPage,
	}
	gifCacheMu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"configured": true,
		"items":      items,
		"next_page":  nextPage,
	})
}

func variantOf(g *klipySizeGroup, preferWebp bool) *klipyVariant {
	if g == nil {
		return nil
	}
	if preferWebp {
		return g.Webp
	}
	return g.Gif
}

func gifMediaContentType(head []byte) (string, bool) {
	if len(head) >= 6 && (bytes.HasPrefix(head, []byte("GIF87a")) || bytes.HasPrefix(head, []byte("GIF89a"))) {
		return "image/gif", true
	}
	if len(head) >= 12 && bytes.HasPrefix(head, []byte("RIFF")) && bytes.Equal(head[8:12], []byte("WEBP")) {
		return "image/webp", true
	}
	return "", false
}

var gifMediaHTTPClient = &http.Client{
	Timeout: 10 * time.Second,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 2 || !isAllowedKlipyMediaURL(req.URL.String()) {
			return http.ErrUseLastResponse
		}
		return nil
	},
}

func (s *Server) handleCommunityGifMedia(w http.ResponseWriter, r *http.Request) {
	target, ok := s.verifySignedGifURL(r.URL.Query().Get("u"), r.URL.Query().Get("sig"))
	if !ok {
		writeError(w, http.StatusForbidden, "invalid media link")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		writeError(w, http.StatusBadGateway, "media unavailable")
		return
	}
	res, err := gifMediaHTTPClient.Do(req)
	if err != nil {
		writeError(w, http.StatusBadGateway, "media unavailable")
		return
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		writeError(w, http.StatusBadGateway, "media unavailable")
		return
	}
	ctHeader := strings.ToLower(strings.TrimSpace(strings.Split(res.Header.Get("Content-Type"), ";")[0]))
	if ctHeader != "" && ctHeader != "image/gif" && ctHeader != "image/webp" && ctHeader != "application/octet-stream" {
		writeError(w, http.StatusBadGateway, "unsupported media type")
		return
	}
	head := make([]byte, 12)
	n, err := io.ReadFull(res.Body, head)
	if err != nil && err != io.ErrUnexpectedEOF {
		writeError(w, http.StatusBadGateway, "media unavailable")
		return
	}
	head = head[:n]
	ct, valid := gifMediaContentType(head)
	if !valid {
		writeError(w, http.StatusBadGateway, "unsupported media type")
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(head)
	_, _ = io.Copy(w, io.LimitReader(res.Body, maxGifProxyBytes-int64(len(head))))
}
