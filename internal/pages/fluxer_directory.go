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
	handle, _, err := s.fluxerEligibility(ctx, id)
	return handle, err
}

func (s *Server) fluxerEligibility(ctx context.Context, id string) (string, string, error) {
	if s.CommunityMember == nil || s.Identity == nil || s.Supervision == nil {
		return "", "", errMissingPolicy
	}
	if !s.CommunityMember(id) {
		return "", "audience", nil
	}
	a, err := s.Identity.GetAccount(ctx, id)
	if errors.Is(err, core.ErrNotFound) {
		return "", "account", nil
	}
	if err != nil || a.ID != id {
		return "", "", errMissingPolicy
	}
	return directoryEligibility(ctx, a, time.Now(), s.Supervision.Lookup)
}

func directoryEligibility(ctx context.Context, a core.Account, now time.Time, lookup func(context.Context, string) (supervision.Profile, error)) (string, string, error) {
	switch {
	case a.Status != "active" || a.ID == "":
		return "", "account", nil
	case a.Handle == "":
		return "", "handle", nil
	case a.Birthday == "":
		return "", "birthday", nil
	case !AdultBirthday(a.Birthday, now):
		return "", "age", nil
	}
	profile, err := lookup(ctx, a.ID)
	if err != nil {
		return "", "", errMissingPolicy
	}
	// OpenVerse read/post levels alone cannot authorize private chat and calls.
	if profile.Supervised {
		return "", "supervision", nil
	}
	return a.Handle, "", nil
}
