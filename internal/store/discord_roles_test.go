package store

import (
	"errors"
	"testing"
)

func TestDiscordRoleStorage(t *testing.T) {
	t.Run("memory", func(t *testing.T) { checkDiscordRoles(t, NewMemory()) })
	t.Run("postgres", func(t *testing.T) { checkDiscordRoles(t, testPG(t)) })
}
func checkDiscordRoles(t *testing.T, db DiscordStore) {
	ctx := t.Context()
	link := DiscordLink{AccountID: "test-roles", DiscordID: "1234567"}
	if err := db.LinkDiscord(ctx, link); err != nil {
		t.Fatal(err)
	}
	defer db.UnlinkDiscord(ctx, link.AccountID)
	if err := db.SetDiscordRoles(ctx, link.AccountID, link.DiscordID, []string{"DS"}, []string{"Mario Kart DS"}); err != nil {
		t.Fatal(err)
	}
	first, err := db.DiscordLinkByDiscordID(ctx, link.DiscordID)
	if err != nil || len(first.Platforms) != 1 || len(first.Games) != 1 {
		t.Fatal(first, err)
	}
	if err = db.LinkDiscord(ctx, link); err != nil {
		t.Fatal(err)
	}
	again, err := db.DiscordLinkByAccount(ctx, link.AccountID)
	if err != nil || len(again.Games) != 1 || !again.LinkedAt.Equal(first.LinkedAt) {
		t.Fatal(again, err)
	}
	if links, err := db.ListDiscordLinks(ctx); err != nil || len(links) == 0 {
		t.Fatal(links, err)
	}
	link.DiscordID = "7777777"
	if err = db.LinkDiscord(ctx, link); err != nil {
		t.Fatal(err)
	}
	if err = db.SetDiscordRoles(ctx, link.AccountID, first.DiscordID, []string{"DS"}, nil); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	next, err := db.DiscordLinkByAccount(ctx, link.AccountID)
	if err != nil || len(next.Games)+len(next.Platforms) != 0 {
		t.Fatal(next, err)
	}
}
