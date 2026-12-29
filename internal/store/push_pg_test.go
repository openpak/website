package store

import (
	"context"
	"testing"
)

func TestPGPushOwnership(t *testing.T) {
	db := testPG(t)
	ctx := context.Background()
	const token = "test-shared-phone"
	for _, account := range []string{"test-first", "test-second"} {
		if err := db.SavePushToken(ctx, account, token, "fcm"); err != nil {
			t.Fatal(err)
		}
	}
	for _, owner := range []string{"test-first", "test-second"} {
		if err := db.DeletePushToken(ctx, owner, token); err != nil {
			t.Fatal(err)
		}
		tokens, err := db.PushTokensForAccount(ctx, "test-second")
		if err != nil {
			t.Fatal(err)
		}
		if owner == "test-first" && (len(tokens) != 1 || tokens[0].Token != token) {
			t.Fatal("old owner removed reassigned device")
		}
		if owner == "test-second" && len(tokens) != 0 {
			t.Fatal("current owner could not remove device")
		}
	}
}
