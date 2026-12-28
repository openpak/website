package pages

import (
	"context"
	"testing"
	"time"

	"github.com/openpak/website/internal/core"
	"github.com/openpak/website/internal/supervision"
)

func TestDirectoryAccess(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	a := core.Account{ID: "private", Handle: "player", Status: "active", Birthday: "2008-01-01"}
	var profile supervision.Profile
	var failure error
	check := func(want, reason string, failed bool) {
		t.Helper()
		got, stage, err := directoryEligibility(ctx, a, now, func(context.Context, string) (supervision.Profile, error) { return profile, failure })
		if stage != reason || got != want || (err != nil) != failed {
			t.Fatalf("got %q, %q, %v", got, stage, err)
		}
	}
	check("player", "", false)
	for _, level := range supervision.Levels {
		profile = supervision.Profile{Supervised: true, OpenVerse: level}
		check("", "supervision", false)
	}
	profile = supervision.Profile{}
	failure = context.DeadlineExceeded
	check("", "", true)
	failure = nil
	a.Status = "banned"
	check("", "account", false)
	a.Status = "active"
	a.Birthday = ""
	check("", "birthday", false)
	for _, birthday := range []string{"invalid", "2008-01-02"} {
		a.Birthday = birthday
		check("", "age", false)
	}
	a.Birthday = "2000-01-01"
	a.Handle = ""
	check("", "handle", false)
	if d, err := new(Server).FluxerDirectory(ctx, nil); d != nil || err == nil {
		t.Fatal("unconfigured directory")
	}
}
