package attachments

import (
	"errors"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSaveOpenServe(t *testing.T) {
	s := NewMemory()
	got, err := s.Save("tickets", strings.NewReader("<html>hello</html>"), 100)
	if err != nil || got.Size != 18 || !strings.HasPrefix(got.ContentType, "text/html") {
		t.Fatalf("save: %+v %v", got, err)
	}
	f, err := s.Open(got.Key)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(f)
	f.Close()
	if string(b) != "<html>hello</html>" {
		t.Fatalf("read back %q", b)
	}
	// Served as an opaque download, never as a page.
	rec := httptest.NewRecorder()
	s.Serve(rec, httptest.NewRequest("GET", "/", nil), got.Key, `../../evil".html`)
	if rec.Header().Get("Content-Type") != "application/octet-stream" ||
		rec.Header().Get("Content-Disposition") != `attachment; filename=evil.html` || rec.Body.String() != "<html>hello</html>" {
		t.Fatalf("serve: %v %q", rec.Header(), rec.Body.String())
	}

	if _, err := s.Save("crashes", strings.NewReader(strings.Repeat("x", 101)), 100); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("over the limit: %v", err)
	}
	if _, err := s.Save("../etc", strings.NewReader("x"), 100); err == nil {
		t.Fatal("unknown kind accepted")
	}
	if _, err := s.Open("tickets/../../etc/passwd"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("traversal: %v", err)
	}
	if NewPG(nil) != nil {
		t.Fatal("nil pool must disable attachments")
	}

	// ServeInlineImage serves safe raster images inline and forces downloads for unsafe types.
	pngBytes := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52}
	pngSaved, err := s.Save("tickets", strings.NewReader(string(pngBytes)), 100)
	if err != nil {
		t.Fatalf("save png: %v", err)
	}
	rec = httptest.NewRecorder()
	s.ServeInlineImage(rec, httptest.NewRequest("GET", "/", nil), pngSaved.Key, "screen.png")
	if rec.Header().Get("Content-Type") != "image/png" ||
		rec.Header().Get("X-Content-Type-Options") != "nosniff" ||
		rec.Header().Get("Content-Security-Policy") != "sandbox; default-src 'none'" ||
		!strings.HasPrefix(rec.Header().Get("Content-Disposition"), "inline;") ||
		rec.Body.String() != string(pngBytes) {
		t.Fatalf("serve inline png: %v", rec.Header())
	}
	// HTML and SVG must fall back to opaque attachment downloads.
	svgSaved, err := s.Save("tickets", strings.NewReader(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`), 100)
	if err != nil {
		t.Fatalf("save svg: %v", err)
	}
	for _, tc := range []struct{ key, name string }{{got.Key, "x.html"}, {svgSaved.Key, "x.svg"}} {
		rec = httptest.NewRecorder()
		s.ServeInlineImage(rec, httptest.NewRequest("GET", "/", nil), tc.key, tc.name)
		if rec.Header().Get("Content-Type") != "application/octet-stream" ||
			!strings.HasPrefix(rec.Header().Get("Content-Disposition"), "attachment;") {
			t.Fatalf("serve inline unsafe %s: %v", tc.name, rec.Header())
		}
	}
	if !IsSafeInlineImage("image/png; charset=binary") || IsSafeInlineImage("image/svg+xml") || IsSafeInlineImage("text/html") {
		t.Fatal("IsSafeInlineImage classification mismatch")
	}
}
