package erasure

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// FluxerStep uses a separate socket from the sign-in and messaging bridges.
// A retry after a lost response must resolve to the same durable receipt.
func FluxerStep(dir string, subject func(string) string) Step {
	socket := filepath.Join(dir, "erasure.sock")
	client := &http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			DisableKeepAlives: true, DisableCompression: true,
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "unix", socket)
			},
		},
	}
	return Step{Name: "fluxer", Erase: func(ctx context.Context, id string) error {
		sub := subject(id)
		raw, err := base64.RawURLEncoding.DecodeString(sub)
		if err != nil || len(raw) != 32 || base64.RawURLEncoding.EncodeToString(raw) != sub {
			return errors.New("invalid Community erasure subject")
		}
		parent, err := os.Lstat(dir)
		if err != nil || !filepath.IsAbs(dir) || !parent.IsDir() || parent.Mode().Perm() != 0700 {
			return errors.New("invalid Community erasure directory")
		}
		fi, err := os.Lstat(socket)
		if err != nil || fi.Mode()&os.ModeSocket == 0 || fi.Mode().Perm() != 0600 {
			return errors.New("Community erasure socket unavailable")
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://community/v1/erase", strings.NewReader(sub))
		if err != nil {
			return errors.New("invalid Community erasure request")
		}
		req.Header.Set("Content-Type", "text/plain")
		resp, err := client.Do(req)
		if err != nil {
			return errors.New("Community erasure request failed")
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return errors.New("Community erasure incomplete")
		}
		receipt := "erased " + sub
		body, err := io.ReadAll(io.LimitReader(resp.Body, int64(len(receipt)+1)))
		if err != nil || string(body) != receipt {
			return errors.New("invalid Community erasure receipt")
		}
		return nil
	}}
}
