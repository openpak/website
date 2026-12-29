package core

import (
	"context"
	"errors"
	"time"

	accountv1 "github.com/openpak/account-api/openpak/account/v1"
)

// ActiveIDs reads a page from the home account service. Avoid carrying the
// directory's profile fields into downstream membership decisions.
func (g *GRPC) ActiveIDs(ctx context.Context, after string) ([]string, string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	resp, err := accountv1.NewIdentityClient(g.conn).ListAccounts(ctx, &accountv1.ListAccountsRequest{AfterAccountId: after, Limit: 250})
	if err != nil {
		return nil, "", mapGRPC(err)
	}
	ids := make([]string, 0, len(resp.Accounts))
	for _, a := range resp.Accounts {
		ids = append(ids, a.GetAccountId())
	}
	return ids, resp.NextAfterAccountId, nil
}

// CountActiveAccounts counts active registered accounts via the home account directory.
func (g *GRPC) CountActiveAccounts(ctx context.Context) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	client := accountv1.NewIdentityClient(g.conn)
	var (
		total int
		after string
	)
	for range 2000 {
		resp, err := client.ListAccounts(ctx, &accountv1.ListAccountsRequest{
			AfterAccountId: after,
			Limit:          500,
		})
		if err != nil {
			return 0, mapGRPC(err)
		}
		total += len(resp.Accounts)
		next := resp.GetNextAfterAccountId()
		if next == "" {
			return total, nil
		}
		if next == after {
			return 0, errors.New("core: account directory cursor did not advance")
		}
		after = next
	}
	return 0, errors.New("core: account directory exceeded page cap")
}
