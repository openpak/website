package rewards

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestItemAssetPlatformAndAvatarImage(t *testing.T) {
	var seenQueries []string
	var appBody, previewBody []byte
	appStatus := http.StatusOK
	previewStatus := http.StatusOK

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/internal/v1/adapter/items/icon-tabby/asset":
			if r.Header.Get("X-Internal-Key") != "internal" {
				t.Errorf("missing internal key: %q", r.Header.Get("X-Internal-Key"))
			}
			seenQueries = append(seenQueries, r.URL.RawQuery)
			if appStatus != http.StatusOK {
				w.WriteHeader(appStatus)
				return
			}
			_, _ = w.Write(appBody)
		case "/v1/items/icon-tabby/preview":
			if previewStatus != http.StatusOK {
				w.WriteHeader(previewStatus)
				return
			}
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(previewBody)
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	c := New(srv.URL, "internal", "admin")
	ctx := context.Background()

	appBody = []byte("app-asset-bytes")
	previewBody = []byte("preview-bytes")

	got, err := c.ItemAssetPlatform(ctx, "icon-tabby", "")
	if err != nil || !bytes.Equal(got, appBody) {
		t.Fatalf("ItemAssetPlatform empty platform: got=%q err=%v", got, err)
	}
	got, err = c.ItemAssetPlatform(ctx, "icon-tabby", "app")
	if err != nil || !bytes.Equal(got, appBody) {
		t.Fatalf("ItemAssetPlatform app: got=%q err=%v", got, err)
	}
	if len(seenQueries) != 2 || seenQueries[0] != "" || seenQueries[1] != "platform=app" {
		t.Fatalf("unexpected queries: %v", seenQueries)
	}

	// AvatarImage prefers the app asset when available.
	got, err = c.AvatarImage(ctx, "icon-tabby")
	if err != nil || !bytes.Equal(got, appBody) {
		t.Fatalf("AvatarImage app hit: got=%q err=%v", got, err)
	}

	// AvatarImage falls back to Preview when the platform asset is absent.
	appStatus = http.StatusNotFound
	got, err = c.AvatarImage(ctx, "icon-tabby")
	if err != nil || !bytes.Equal(got, previewBody) {
		t.Fatalf("AvatarImage preview fallback: got=%q err=%v", got, err)
	}

	// ItemAssetPlatform caps responses at 4 MiB.
	appStatus = http.StatusOK
	appBody = bytes.Repeat([]byte("a"), (4<<20)+128)
	got, err = c.ItemAssetPlatform(ctx, "icon-tabby", "app")
	if err != nil || len(got) != 4<<20 {
		t.Fatalf("ItemAssetPlatform limit: len=%d err=%v", len(got), err)
	}

	// Nil client fails cleanly.
	var nilClient *Client
	if _, err := nilClient.AvatarImage(ctx, "icon-tabby"); err != ErrUnavailable {
		t.Fatalf("nil client: %v", err)
	}
}
