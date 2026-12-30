package erasure

import (
	"context"

	"github.com/openpak/website/internal/friendmiilink"
	"github.com/openpak/website/internal/store"
)

// FriendMiiStep unlinks any active FriendMii link and enqueues a signed
// link.revoked webhook before WebsiteStep deletes local account rows.
func FriendMiiStep(fm *friendmiilink.Service, db store.FriendMiiStore) Step {
	return Step{Name: "friendmii", Erase: func(ctx context.Context, id string) error {
		if fm == nil || db == nil {
			return nil
		}
		_, _, err := fm.RevokeAccount(ctx, db, id, friendmiilink.ReasonAccountDeleted)
		return err
	}}
}
