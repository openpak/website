// Command fluxer-audit checks native directory coverage without exporting
// identities, creating Fluxer accounts or modifying relationships.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/pages"
	"github.com/openpak/website/internal/sso"
	"github.com/openpak/website/internal/supervision"
)

func main() {
	if !audit() {
		fmt.Fprintln(os.Stderr, "Fluxer directory unavailable or enrollment disabled")
		os.Exit(1)
	}
}
func audit() bool {
	env := os.Getenv
	if env("CORE_INTERNAL_KEY") == "" || env("CORE_GRPC_ADDR") == "" || env("COMMUNITY_OPEN_ENROLLMENT") != "1" || env("COMMUNITY_CHAT_KEY") == "" || env("COMMUNITY_CHAT_URL") == "" || env("CHAT_URL") == "" || env("CHAT_INTERNAL_KEY") == "" || env("FLUXER_OIDC_KEY_FILE") == "" {
		return false
	}
	if _, err := os.Stat(env("FLUXER_OIDC_KEY_FILE")); err != nil {
		return false
	}
	provider, err := sso.ProviderFromEnv()
	if err != nil || provider == nil {
		return false
	}
	sup, err := supervision.New(env("PARENTAL_GRPC_ADDR"), env("PARENTAL_HTTP_URL"), env("PARENTAL_INTERNAL_KEY"), env("WEBSITE_PARENTAL_KEY"))
	if err != nil || sup == nil {
		return false
	}
	home, err := core.DialGRPC(env("CORE_GRPC_ADDR"), env("CORE_INTERNAL_KEY"))
	if err != nil {
		return false
	}
	defer home.Close()
	s := pages.Server{Identity: home, Supervision: sup, OIDC: provider, CommunityMember: func(id string) bool { return id != "" }}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if len(os.Args) == 2 && os.Args[1] == "--review" {
		var state struct {
			Enrolled map[string]struct{ Ref string }
		}
		if json.NewDecoder(os.Stdin).Decode(&state) != nil || len(state.Enrolled) == 0 {
			return false
		}
		refs := make(map[string]string)
		for sub, entry := range state.Enrolled {
			refs[sub] = entry.Ref
		}
		b := sso.NativeBridge{Provider: provider, Home: home, Eligible: s.FluxerHandle}
		allowed, denied, unknown := b.AuditReferences(ctx, refs)
		fmt.Printf("allowed=%d denied=%d unknown=%d\n", allowed, denied, unknown)
		return unknown == 0
	}
	if len(os.Args) > 1 && (len(os.Args) != 2 || os.Args[1] != "--compare") {
		return false
	}
	d, err := s.FluxerDirectory(ctx, home)
	if err != nil {
		return false
	}
	if len(os.Args) == 2 && os.Args[1] == "--compare" {
		eligible := make(map[string]bool)
		for _, member := range d.Members {
			eligible[member.Subject] = true
		}
		seen := make(map[string]bool)
		scan := bufio.NewScanner(os.Stdin)
		matched := 0
		for scan.Scan() {
			sub := scan.Text()
			if sub == "" || seen[sub] {
				return false
			}
			seen[sub] = true
			if eligible[sub] {
				matched++
			}
		}
		if scan.Err() != nil || len(seen) == 0 {
			return false
		}
		fmt.Printf("matched=%d missing=%d review=%d\n", matched, len(eligible)-matched, len(seen)-matched)
	}
	pending := 0
	for _, e := range d.Edges {
		if e.Pending {
			pending++
		}
	}
	fmt.Printf("eligible=%d friendships=%d pending=%d\n", len(d.Members), len(d.Edges)-pending, pending)
	return true
}
