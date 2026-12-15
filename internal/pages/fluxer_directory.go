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
	if s.CommunityMember == nil || s.Identity == nil || s.Supervision == nil {
		return "", errMissingPolicy
	}
	if !s.CommunityMember(id) {
		return "", nil
	}
	a, err := s.Identity.GetAccount(ctx, id)
	if errors.Is(err, core.ErrNotFound) {
		return "", nil
	}
	if err != nil || a.ID != id {
		return "", errMissingPolicy
	}
	return directoryHandle(ctx, a, time.Now(), s.Supervision.Lookup)
}

func directoryHandle(ctx context.Context, a core.Account, now time.Time, lookup func(context.Context, string) (supervision.Profile, error)) (string, error) {
	if a.Status != "active" || a.Handle == "" || a.ID == "" || !AdultBirthday(a.Birthday, now) {
		return "", nil
	}
	profile, err := lookup(ctx, a.ID)
	if err != nil {
		return "", errMissingPolicy
	}
	// OpenVerse read/post levels alone cannot authorize private chat and calls.
	if profile.Supervised {
		return "", nil
	}
	return a.Handle, nil
}
