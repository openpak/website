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
	check := func(want string, failed bool) {
		t.Helper()
		got, _, err := directoryAccess(ctx, a, now, func(context.Context, string) (supervision.Profile, error) { return profile, failure }, true)
		if got != want || (err != nil) != failed {
			t.Fatalf("got %q, %v", got, err)
		}
	}
	check("player", false)
	for _, level := range supervision.Levels {
		profile = supervision.Profile{Supervised: true, OpenVerse: level}
		check("", false)
	}
	profile = supervision.Profile{}
	failure = context.DeadlineExceeded
	check("", true)
	failure = nil
	a.Status = "banned"
	check("", false)
	a.Status = "active"
	for _, birthday := range []string{"", "invalid", "2008-01-02"} {
		a.Birthday = birthday
		check("", false)
	}
	a.Birthday = "2000-01-01"
	a.Handle = ""
	check("", false)
	if d, err := new(Server).FluxerDirectory(ctx, nil); d != nil || err == nil {
		t.Fatal("unconfigured directory")
	}
}

func TestFluxerModes(t *testing.T) {
	a := core.Account{ID: "test", Handle: "tester", Status: "active", Birthday: "1999-01-01"}
	for _, c := range []struct {
		enabled     bool
		level       string
		chat, voice bool
	}{
		{false, "chat_voice", false, false}, {true, "off", false, false}, {true, "chat", true, false}, {true, "chat_voice", true, true}, {true, "unknown", false, false},
	} {
		lookup := func(context.Context, string) (supervision.Profile, error) {
			return supervision.Profile{Supervised: true, Fluxer: c.level}, nil
		}
		handle, voice, err := directoryAccess(context.Background(), a, time.Now(), lookup, c.enabled)
		if err != nil || (handle != "") != c.chat || voice != c.voice {
			t.Fatal(c, handle, voice, err)
		}
		young := a
		young.Birthday = time.Now().AddDate(-17, 0, 0).Format("2006-01-02")
		if h, v, _ := directoryAccess(context.Background(), young, time.Now(), lookup, c.enabled); h != "" || v {
			t.Fatal("age policy bypass")
		}
	}
}
