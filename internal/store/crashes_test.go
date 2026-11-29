package store

import (
	"context"
	"errors"
	"testing"
)

func TestValidateCrashSources(t *testing.T) {
	wantActive := []string{"harbor", "azahar", "marina", "quay", "melonds", "pier", "wharf", "berth", "nro", "app", "console"}
	for _, src := range wantActive {
		c := CrashReport{Source: " " + src + " "}
		if err := ValidateCrash(&c); err != nil {
			t.Errorf("active source %q rejected: %v", src, err)
		}
		if c.Source != src {
			t.Errorf("source not normalized: got %q want %q", c.Source, src)
		}
	}
	for _, retired := range []string{"ryujinx", "citron", "eden", "cemu", "dolphin", "yuzu", ""} {
		c := CrashReport{Source: retired}
		if err := ValidateCrash(&c); !errors.Is(err, ErrInvalid) {
			t.Errorf("retired/unknown source %q: got %v, want ErrInvalid", retired, err)
		}
	}
}

func TestCrashSourceLabel(t *testing.T) {
	cases := map[string]string{
		"harbor":  "Harbor",
		"azahar":  "Azahar",
		"marina":  "Marina",
		"quay":    "Quay",
		"melonds": "melonDS",
		"pier":    "Pier",
		"wharf":   "Wharf",
		"berth":   "Berth",
		"nro":     "NRO",
		"app":     "App",
		"console": "Console",
		"ryujinx": "Ryujinx",
		"citron":  "Citron",
		"eden":    "Eden",
		"cemu":    "Cemu",
		"dolphin": "Dolphin",
		"custom":  "custom",
	}
	for in, want := range cases {
		if got := CrashSourceLabel(in); got != want {
			t.Errorf("CrashSourceLabel(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLegacyCrashRowsReadable(t *testing.T) {
	m := NewMemory()
	ctx := context.Background()
	seeded := m.SeedCrash(ctx, CrashReport{Source: "ryujinx", Version: "1.3.2", ErrorCode: "2162-0002", Message: "legacy crash"})
	got, err := m.GetCrash(ctx, seeded.ID)
	if err != nil || got.Source != "ryujinx" {
		t.Fatalf("GetCrash legacy: %+v %v", got, err)
	}
	groups, err := m.CrashGroups(ctx, CrashFilter{Source: "ryujinx"}, 10)
	if err != nil || len(groups) != 1 || groups[0].Source != "ryujinx" {
		t.Fatalf("CrashGroups legacy: %+v %v", groups, err)
	}
}
