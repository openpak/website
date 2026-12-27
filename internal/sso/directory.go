package sso

import (
	"context"
	"errors"
	"sort"

	"github.com/openpak/website/internal/core"
)

// Directory is a server-side snapshot, never an OIDC claim or public API.
// Absence is not a deletion instruction. The consumer must recheck policy
// before making changes and leave independent Fluxer edges untouched.
type Directory struct {
	Members []Member `json:"members"`
	Edges   []Edge   `json:"edges"`
}
type Member struct {
	Subject   string `json:"sub"`
	Handle    string `json:"handle"`
	Reference string `json:"ref,omitempty"`
}
type Edge struct {
	From    string `json:"from"`
	To      string `json:"to"`
	Pending bool   `json:"pending"`
}

type HomeDirectory interface {
	ActiveIDs(context.Context, string) ([]string, string, error)
	ListFriends(context.Context, string) ([]core.Friend, error)
	ListOutgoing(context.Context, string) ([]core.Friend, error)
	Relationship(context.Context, string, string) (core.Relationship, error)
}

var errDirectory = errors.New("incomplete community directory")

// Snapshot returns no partial results on service failure. eligible returns an
// empty handle on a definitive denial, and an error on an uncertain decision.
func (p *Provider) Snapshot(ctx context.Context, home HomeDirectory, eligible func(context.Context, string) (string, error)) (*Directory, error) {
	return p.snapshot(ctx, home, true, eligible)
}

func (p *Provider) snapshot(ctx context.Context, home HomeDirectory, friends bool, eligible func(context.Context, string) (string, error)) (*Directory, error) {
	if home == nil || eligible == nil || len(p.subjectKey) == 0 {
		return nil, errDirectory
	}
	d := &Directory{Members: []Member{}, Edges: []Edge{}}
	seen := map[string]bool{}
	cursors := map[string]bool{}
	subjects := map[string]string{}
	var ids []string
	for after := ""; ; {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if cursors[after] {
			return nil, errDirectory
		}
		cursors[after] = true
		page, next, err := home.ActiveIDs(ctx, after)
		if err != nil {
			return nil, errDirectory
		}
		for _, id := range page {
			if id == "" || seen[id] {
				return nil, errDirectory
			}
			seen[id] = true
			handle, err := eligible(ctx, id)
			if err != nil {
				return nil, errDirectory
			}
			if handle == "" {
				continue
			}
			sub := p.claims(Profile{ID: id, Handle: handle})["sub"].(string)
			subjects[id] = sub
			ids = append(ids, id)
			d.Members = append(d.Members, Member{Subject: sub, Handle: handle})
		}
		if next == "" {
			break
		}
		after = next
	}
	if !friends {
		sort.Slice(d.Members, func(i, j int) bool { return d.Members[i].Subject < d.Members[j].Subject })
		return d, ctx.Err()
	}
	emitted := map[[2]string]bool{}
	for _, id := range ids {
		for _, pending := range []bool{false, true} {
			list := home.ListFriends
			want, reverse := core.RelFriends, core.RelFriends
			if pending {
				list = home.ListOutgoing
				want, reverse = core.RelPendingOutgoing, core.RelPendingIncoming
			}
			peers, err := list(ctx, id)
			if err != nil {
				return nil, errDirectory
			}
			for _, peer := range peers {
				a, b := subjects[id], subjects[peer.AccountID]
				if b == "" || a == b {
					continue
				}
				key := [2]string{min(a, b), max(a, b)}
				if emitted[key] {
					continue
				}
				l, err := home.Relationship(ctx, id, peer.AccountID)
				if err != nil {
					return nil, errDirectory
				}
				if l != want {
					continue
				}
				r, err := home.Relationship(ctx, peer.AccountID, id)
				if err != nil {
					return nil, errDirectory
				}
				if r != reverse {
					continue
				}
				emitted[key] = true
				if !pending {
					a, b = key[0], key[1]
				}
				d.Edges = append(d.Edges, Edge{a, b, pending})
			}
		}
	}
	sort.Slice(d.Members, func(i, j int) bool { return d.Members[i].Subject < d.Members[j].Subject })
	sort.Slice(d.Edges, func(i, j int) bool {
		a, b := d.Edges[i], d.Edges[j]
		if a.From != b.From {
			return a.From < b.From
		}
		return a.To < b.To
	})
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return d, nil
}
