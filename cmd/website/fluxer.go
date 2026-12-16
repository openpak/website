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

	"github.com/openpak/website/internal/api"
	"github.com/openpak/website/internal/pages"
	"github.com/openpak/website/internal/sso"
)

// Serve only on a dedicated, owner-only directory shared with the trusted
// Fluxer API. No TCP listener and no registration on the web router.
func serveFluxer(ctx context.Context, log *slog.Logger, s *pages.Server, home sso.NativeHome, srvAPI *api.Server) error {
	dir := os.Getenv("FLUXER_NATIVE_DIR")
	s.FluxerSupervision = os.Getenv("FLUXER_SUPERVISION") == "1"
	if s.FluxerSupervision && dir == "" {
		return errors.New("Fluxer supervision requires native directory")
	}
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
	srv := &http.Server{Handler: &sso.NativeBridge{AvatarRefresh: os.Getenv("FLUXER_AVATAR_REFRESH") == "1", Account: srvAPI.FluxerAccount, AccountMenu: srvAPI.FluxerAccountMenu, Visibility: srvAPI.FluxerVisibility, VisibilityMenu: srvAPI.FluxerVisibilityMenu, FriendProfile: srvAPI.FluxerProfile, Calendar: srvAPI.FluxerCalendar, Lobby: srvAPI.FluxerLobby, LobbyMenu: srvAPI.FluxerLobbyMenu, GameExcerpt: srvAPI.FluxerGameExcerpt, VersePreview: srvAPI.FluxerVersePreview, VerseMenu: srvAPI.FluxerVerseMenu, VerseMedia: srvAPI.FluxerVerseMedia, Verse: srvAPI.FluxerVerse, GameReport: s.FluxerGameReport, ReportMenu: s.FluxerReportMenu, Activity: srvAPI.FluxerActivity, StaffRoles: srvAPI.FluxerRoles, Provider: s.OIDC, Home: home, Eligible: s.FluxerHandle, Access: s.FluxerAccess}, ReadTimeout: 5 * time.Second, WriteTimeout: 100 * time.Second, IdleTimeout: 15 * time.Second, MaxHeaderBytes: 4096}
	go func() { <-ctx.Done(); srv.Close() }()
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("Fluxer directory stopped")
		}
	}()
	return nil
}
