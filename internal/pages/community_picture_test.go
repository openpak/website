package pages

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/openpak/website/internal/store"
)

func TestCommunityPicture(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	value := "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
	if raw, err := communityPicture(value); err != nil || !bytes.Equal(raw, buf.Bytes()) {
		t.Fatal("PNG round trip")
	}
	for _, bad := range []string{"", "https://example.com/image", value + "!", strings.Replace(value, "png", "jpeg", 1), "data:image/png;base64,AAAA"} {
		if _, err := communityPicture(bad); err == nil {
			t.Fatal("accepted invalid upload")
		}
	}
}

func TestRecentCommunityPictures(t *testing.T) {
	db := store.NewMemory()
	s := &Server{DB: db}
	ctx := context.Background()
	for _, row := range []store.MediaRecord{
		{AccountID: "old", Kind: "avatar", UpdatedAt: time.Now().Add(-2 * time.Hour)},
		{AccountID: "current", Kind: "avatar", UpdatedAt: time.Now().Add(-time.Minute)},
		{AccountID: "unrelated", Kind: "banner", UpdatedAt: time.Now()},
	} {
		if err := db.UpsertMedia(ctx, row); err != nil {
			t.Fatal(err)
		}
	}
	if ids := s.recentCommunityPictures(ctx); len(ids) != 1 || ids[0] != "current" {
		t.Fatal("expected only the recent avatar")
	}
}
