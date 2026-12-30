package friendmiilink

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	HeaderKeyID     = "X-Key-Id"
	HeaderTimestamp = "X-Signature-Timestamp"
	HeaderSignature = "X-Signature"
	HeaderEventID   = "X-Event-Id"
)

var (
	ErrMissingSignature = errors.New("friendmii: missing signature headers")
	ErrStaleTimestamp   = errors.New("friendmii: signature timestamp outside allowed window")
	ErrUnknownKey       = errors.New("friendmii: unknown key id")
	ErrInvalidSignature = errors.New("friendmii: invalid HMAC signature")
)

// CanonicalString builds the PRD Section 5.1 signing payload:
// <X-Signature-Timestamp>.<UPPERCASE_HTTP_METHOD>.<REQUEST_PATH_WITH_NO_QUERY>.<LOWERCASE_HEX_SHA256(RAW_BODY)>
func CanonicalString(timestamp, method, path string, rawBody []byte) string {
	bodySum := sha256.Sum256(rawBody)
	return timestamp + "." + strings.ToUpper(method) + "." + path + "." + hex.EncodeToString(bodySum[:])
}

// Sign computes the Unix timestamp string and v1=<hex> HMAC-SHA256 signature.
func Sign(secret string, now time.Time, method, path string, rawBody []byte) (ts, sig string) {
	ts = strconv.FormatInt(now.UTC().Unix(), 10)
	canonical := CanonicalString(ts, method, path, rawBody)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(canonical))
	return ts, "v1=" + hex.EncodeToString(mac.Sum(nil))
}

// VerifyS2S verifies FriendMii's HMAC-SHA256 signature on an incoming S2S request.
func (s *Service) VerifyS2S(r *http.Request, rawBody []byte) error {
	return VerifyRequest(s.s2sSecrets, s.now(), r, rawBody)
}

// VerifyRequest validates X-Key-Id, X-Signature-Timestamp (+/-300s), and X-Signature.
func VerifyRequest(secrets map[string]string, now time.Time, r *http.Request, rawBody []byte) error {
	kid := strings.TrimSpace(r.Header.Get(HeaderKeyID))
	tsRaw := strings.TrimSpace(r.Header.Get(HeaderTimestamp))
	sigRaw := strings.TrimSpace(r.Header.Get(HeaderSignature))
	if kid == "" || tsRaw == "" || sigRaw == "" {
		return ErrMissingSignature
	}
	secret, ok := secrets[kid]
	if !ok || secret == "" {
		return ErrUnknownKey
	}
	tsSec, err := strconv.ParseInt(tsRaw, 10, 64)
	if err != nil {
		return ErrStaleTimestamp
	}
	diff := now.UTC().Sub(time.Unix(tsSec, 0).UTC())
	if diff < 0 {
		diff = -diff
	}
	if diff > MaxClockSkew {
		return ErrStaleTimestamp
	}
	gotHex, ok := strings.CutPrefix(sigRaw, "v1=")
	if !ok || len(gotHex) != 64 {
		return ErrInvalidSignature
	}
	gotBytes, err := hex.DecodeString(gotHex)
	if err != nil {
		return ErrInvalidSignature
	}
	canonical := CanonicalString(tsRaw, r.Method, r.URL.Path, rawBody)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(canonical))
	if !hmac.Equal(gotBytes, mac.Sum(nil)) {
		return ErrInvalidSignature
	}
	return nil
}
