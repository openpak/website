package pages

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"strings"
	"testing"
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
