package core

import (
	"context"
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

// DeclineFriend cancels only a pending request, even if acceptance races the call.
func (g *GRPC) DeclineFriend(ctx context.Context, accountID, otherID string) error {
	return mapGRPC(g.conn.Invoke(ctx, "/openpak.account.v1.Social/DeclineFriend",
		&accountv1.RemoveFriendRequest{AccountId: accountID, OtherId: otherID}, &accountv1.RemoveFriendResponse{}))
}
