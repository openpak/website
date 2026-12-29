package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/openpak/website/internal/pages"
	"github.com/openpak/website/internal/sso"
)

// Serve only on a dedicated, owner-only directory shared with the trusted
// Fluxer API. No TCP listener and no registration on the web router.
func serveFluxer(ctx context.Context, log *slog.Logger, s *pages.Server, home sso.HomeDirectory, alert func(context.Context, string) error, lobbies func(context.Context, string, func(string) string) (any, error)) error {
	dir := os.Getenv("COMMUNITY_FLUXER_SOCKET_DIR")
	if dir == "" {
		return nil
	}
	info, err := os.Lstat(dir)
	if err != nil || !filepath.IsAbs(dir) || !info.IsDir() || info.Mode().Perm() != 0700 || s.Supervision == nil || s.OIDC == nil || s.CommunityMember == nil || s.Identity == nil {
		return errors.New("invalid private Fluxer directory or missing policy")
	}
	path := filepath.Join(dir, "directory.sock")
	if fi, err := os.Lstat(path); err == nil {
		if fi.Mode()&os.ModeSocket == 0 {
			return errors.New("invalid Fluxer socket path")
		}
		conn, dialErr := net.DialTimeout("unix", path, time.Second)
		if dialErr == nil {
			conn.Close()
			return errors.New("Fluxer bridge already running")
		}
		if !errors.Is(dialErr, syscall.ECONNREFUSED) {
			return dialErr
		}
		if err = os.Remove(path); err != nil {
			return err
		}
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	if err = os.Chmod(path, 0600); err != nil {
		ln.Close()
		return err
	}
	bridge := s.FluxerBridge(home)
	bridge.CompanionAlert = alert
	bridge.Lobbies = lobbies
	bridge.Calendar = os.DirFS("web/static/announce/community")
	srv := &http.Server{Handler: bridge, ReadTimeout: 5 * time.Second, WriteTimeout: 100 * time.Second, IdleTimeout: 15 * time.Second, MaxHeaderBytes: 4096}
	go func() { <-ctx.Done(); srv.Close() }()
	// Do not wait for the next Fluxer reconciliation after a website restart.
	go func() {
		warm, cancel := context.WithTimeout(ctx, 90*time.Second)
		defer cancel()
		if err := bridge.WarmDirectory(warm); err != nil {
			log.Warn("Community directory startup check failed, waiting for regular sync")
			return
		}
		log.Info("Community directory ready")
	}()
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("Fluxer directory stopped")
		}
	}()
	return nil
}
