package pages

import (
	"context"
	"errors"
	"time"

	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/sso"
	"github.com/openpak/website/internal/supervision"
)

var errMissingPolicy = errors.New("community policy unavailable")

// FluxerDirectory is an internal read only. It never grants sign-in, shares
// avatar data or interprets a missing policy service as an unrestricted user.
func (s *Server) FluxerDirectory(ctx context.Context, home sso.HomeDirectory) (*sso.Directory, error) {
	if s.OIDC == nil || s.CommunityMember == nil || s.Identity == nil || s.Supervision == nil {
		return nil, errMissingPolicy
	}
	return s.OIDC.Snapshot(ctx, home, s.FluxerHandle)
}

func (s *Server) FluxerHandle(ctx context.Context, id string) (string, error) {
	handle, _, err := s.FluxerAccess(ctx, id)
	return handle, err
}

func (s *Server) FluxerAccess(ctx context.Context, id string) (string, bool, error) {
	if s.CommunityMember == nil || s.Identity == nil || s.Supervision == nil {
		return "", false, errMissingPolicy
	}
	if !s.CommunityMember(id) {
		return "", false, nil
	}
	a, err := s.Identity.GetAccount(ctx, id)
	if errors.Is(err, core.ErrNotFound) {
		return "", false, nil
	}
	if err != nil || a.ID != id {
		return "", false, errMissingPolicy
	}
	return directoryAccess(ctx, a, time.Now(), s.Supervision.Lookup, s.FluxerSupervision)
}

func directoryAccess(ctx context.Context, a core.Account, now time.Time, lookup func(context.Context, string) (supervision.Profile, error), enabled bool) (string, bool, error) {
	if a.Status != "active" || a.Handle == "" || a.ID == "" || !AdultBirthday(a.Birthday, now) {
		return "", false, nil
	}
	profile, err := lookup(ctx, a.ID)
	if err != nil {
		return "", false, errMissingPolicy
	}
	if !profile.Supervised {
		return a.Handle, true, nil
	}
	if enabled {
		switch profile.Fluxer {
		case supervision.FluxerChat:
			return a.Handle, false, nil
		case supervision.FluxerVoice:
			return a.Handle, true, nil
		}
	}
	return "", false, nil
}
