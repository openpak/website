package store

import (
	"slices"
	"testing"
)

func TestMemoryCommunityChannelPrefs(t *testing.T) {
	m := NewMemory()
	ctx := t.Context()
	const acct = "acct-channel-prefs"

	got, err := m.GetCommunityChannelPrefs(ctx, acct)
	if err != nil {
		t.Fatalf("initial get failed: %v", err)
	}
	if got.Stored || got.Games == nil || got.Platforms == nil || len(got.Games) != 0 || len(got.Platforms) != 0 {
		t.Fatalf("unexpected initial state: %+v", got)
	}

	manyGames := make([]int64, 0, maxSubscribedGames+25)
	for i := 1; i <= maxSubscribedGames+25; i++ {
		manyGames = append(manyGames, int64(i))
	}
	manyGames = append([]int64{0, -5, 29, 29, 42}, manyGames...)

	manyPlatforms := []string{" WiiU ", "xbox360", "X360", "wii-u", "Bad Slug!", "ps3"}
	for i := 0; i < maxSubscribedPlatforms+10; i++ {
		manyPlatforms = append(manyPlatforms, "net-"+string(rune('a'+(i%26)))+string(rune('0'+(i/26))))
	}

	saved, err := m.SetCommunityChannelPrefs(ctx, acct, manyGames, manyPlatforms)
	if err != nil {
		t.Fatalf("set failed: %v", err)
	}
	if !saved.Stored || saved.UpdatedAt.IsZero() {
		t.Fatalf("expected stored=true with timestamp, got %+v", saved)
	}
	if len(saved.Games) != maxSubscribedGames || saved.Games[0] != 29 || saved.Games[1] != 42 {
		t.Fatalf("unexpected normalized games: len=%d head=%v", len(saved.Games), saved.Games[:min(4, len(saved.Games))])
	}
	if len(saved.Platforms) != maxSubscribedPlatforms ||
		!slices.Equal(saved.Platforms[:3], []string{"wii-u", "xbox-360", "ps3"}) {
		t.Fatalf("unexpected normalized platforms: len=%d head=%v", len(saved.Platforms), saved.Platforms[:min(4, len(saved.Platforms))])
	}

	// Verify subscriber lookups before clearing.
	_, _ = m.SetCommunityChannelPrefs(ctx, "acct-other", []int64{42}, []string{"switch"})
	subsGame, err := m.GameChannelSubscribers(ctx, 29)
	if err != nil || !slices.Equal(subsGame, []string{acct}) {
		t.Fatalf("GameChannelSubscribers(29) = %v, %v", subsGame, err)
	}
	subsPlat, err := m.PlatformChannelSubscribers(ctx, "WiiU")
	if err != nil || !slices.Equal(subsPlat, []string{acct}) {
		t.Fatalf("PlatformChannelSubscribers(WiiU) = %v, %v", subsPlat, err)
	}
	subsNone, err := m.GameChannelSubscribers(ctx, 99999)
	if err != nil || subsNone == nil || len(subsNone) != 0 {
		t.Fatalf("GameChannelSubscribers(99999) = %v, %v", subsNone, err)
	}

	// Mutating returned slices does not corrupt stored state.
	saved.Games[0] = 99999
	saved.Platforms[0] = "tampered"
	again, err := m.GetCommunityChannelPrefs(ctx, acct)
	if err != nil {
		t.Fatalf("get after set failed: %v", err)
	}
	if again.Games[0] != 29 || again.Platforms[0] != "wii-u" || !again.Stored {
		t.Fatalf("stored state mutated or lost: %+v", again)
	}

	// Explicit empty save remains Stored=true so devices do not re-seed defaults.
	cleared, err := m.SetCommunityChannelPrefs(ctx, acct, nil, nil)
	if err != nil {
		t.Fatalf("clear failed: %v", err)
	}
	if !cleared.Stored || cleared.Games == nil || cleared.Platforms == nil || len(cleared.Games) != 0 || len(cleared.Platforms) != 0 {
		t.Fatalf("unexpected cleared state: %+v", cleared)
	}

	if err := m.EraseAccount(ctx, acct); err != nil {
		t.Fatalf("erase failed: %v", err)
	}
	afterErase, err := m.GetCommunityChannelPrefs(ctx, acct)
	if err != nil {
		t.Fatalf("get after erase failed: %v", err)
	}
	if afterErase.Stored || len(afterErase.Games) != 0 || len(afterErase.Platforms) != 0 {
		t.Fatalf("expected erased row to revert to stored=false, got %+v", afterErase)
	}
}

func TestPGCommunityChannelPrefs(t *testing.T) {
	db := testPG(t)
	ctx := t.Context()
	const acct = "pg-channel-prefs-user"
	_, _ = db.pool.Exec(ctx, `DELETE FROM community_channel_prefs WHERE account_id = $1`, acct)

	got, err := db.GetCommunityChannelPrefs(ctx, acct)
	if err != nil || got.Stored || len(got.Games) != 0 || len(got.Platforms) != 0 {
		t.Fatalf("initial PG get = %+v, %v", got, err)
	}

	saved, err := db.SetCommunityChannelPrefs(ctx, acct, []int64{29, 29, 42, -1}, []string{"wiiu", "switch", "xbox360"})
	if err != nil || !saved.Stored {
		t.Fatalf("PG set = %+v, %v", saved, err)
	}
	if !slices.Equal(saved.Games, []int64{29, 42}) || !slices.Equal(saved.Platforms, []string{"wii-u", "switch", "xbox-360"}) {
		t.Fatalf("PG normalized values = %+v", saved)
	}

	if subsGame, err := db.GameChannelSubscribers(ctx, 42); err != nil || !slices.Contains(subsGame, acct) {
		t.Fatalf("PG GameChannelSubscribers(42) = %v, %v", subsGame, err)
	}
	if subsPlat, err := db.PlatformChannelSubscribers(ctx, "wiiu"); err != nil || !slices.Contains(subsPlat, acct) {
		t.Fatalf("PG PlatformChannelSubscribers(wiiu) = %v, %v", subsPlat, err)
	}

	cleared, err := db.SetCommunityChannelPrefs(ctx, acct, []int64{}, []string{})
	if err != nil || !cleared.Stored || len(cleared.Games) != 0 || len(cleared.Platforms) != 0 {
		t.Fatalf("PG clear = %+v, %v", cleared, err)
	}

	if err := db.EraseAccount(ctx, acct); err != nil {
		t.Fatalf("PG erase failed: %v", err)
	}
	afterErase, err := db.GetCommunityChannelPrefs(ctx, acct)
	if err != nil || afterErase.Stored {
		t.Fatalf("PG after erase = %+v, %v", afterErase, err)
	}
}
