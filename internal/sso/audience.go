package sso

import (
	"errors"
	"regexp"
	"strings"
)

var accountKey = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// configureAudience runs before the provider starts serving requests.
// A staging exclusion blocks access without changing historical membership.
func (p *Provider) configureAudience(setting string) error {
	if setting == "all" {
		p.testers = nil
		return nil
	}
	ids, ok := strings.CutPrefix(setting, "test:")
	selected := make(map[string]bool)
	for _, id := range strings.Split(ids, ",") {
		if !ok || !accountKey.MatchString(id) || selected[id] {
			return errors.New("invalid or missing COMMUNITY_FLUXER_AUDIENCE")
		}
		selected[id] = true
	}
	p.testers = selected
	return nil
}

func (p *Provider) included(id string) bool {
	return id != "" && (p.testers == nil || p.testers[id])
}

// CommunitySubject returns the same pairwise identifier as Community sign-in.
// This value stays on the private socket and is never a bearer credential.
func (p *Provider) CommunitySubject(id string) string {
	if p == nil || !p.included(id) {
		return ""
	}
	return p.ErasureSubject(id)
}

// ErasureSubject resolves historical membership even after access was
// revoked. Only use this for accounts returned by the due-deletions queue.
func (p *Provider) ErasureSubject(id string) string {
	if p == nil || !accountKey.MatchString(id) || len(p.subjectKey) == 0 || p.client.ID == "" {
		return ""
	}
	return p.claims(Profile{ID: id})["sub"].(string)
}
