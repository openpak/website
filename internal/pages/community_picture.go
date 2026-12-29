package pages

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"strings"
	"time"

	"github.com/openpak/website/internal/media"
	"github.com/openpak/website/internal/store"
)

func communityPreset(id string) ([]byte, error) {
	return media.PresetImage(media.PresetForAccount(id), media.SizeSmall)
}

// A missed hint only delays a picture until the normal rotation.
func (s *Server) recentCommunityPictures(ctx context.Context) []string {
	if s.DB == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	rows, err := s.DB.RecentAvatars(ctx)
	if err != nil {
		return nil
	}
	cutoff := time.Now().Add(-time.Hour)
	var ids []string
	for _, row := range rows {
		if row.UpdatedAt.After(cutoff) {
			ids = append(ids, row.AccountID)
		}
	}
	return ids
}

// Only the private Community bridge supplies the verified account ID.
func (s *Server) setCommunityPicture(ctx context.Context, id, action string) error {
	if s.Media == nil || s.MediaLimit == nil || s.DB == nil || !s.MediaLimit.Allow(id) {
		return media.ErrInvalid
	}
	if action == "reset" {
		if err := s.Media.StorePreset(ctx, id, media.PresetForAccount(id)); err != nil {
			return err
		}
	} else {
		raw, err := communityPicture(action)
		if err != nil {
			return err
		}
		if err = s.Media.StoreAvatar(ctx, id, bytes.NewReader(raw)); err != nil {
			return err
		}
	}
	return s.DB.UpsertMedia(ctx, store.MediaRecord{AccountID: id, Kind: "avatar", UpdatedAt: time.Now().UTC()})
}

func communityPicture(value string) ([]byte, error) {
	kind, encoded, ok := strings.Cut(value, ",")
	if !ok || (kind != "data:image/png;base64" && kind != "data:image/jpeg;base64") || len(encoded) > base64.StdEncoding.EncodedLen(media.MaxUploadBytes) {
		return nil, media.ErrInvalid
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || len(raw) > media.MaxUploadBytes {
		return nil, media.ErrInvalid
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || kind != "data:image/"+format+";base64" || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 4096 || cfg.Height > 4096 {
		return nil, media.ErrInvalid
	}
	return raw, nil
}
