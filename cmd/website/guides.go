package main

import (
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

var guideContentTypes = map[string]string{
	".mp4":  "video/mp4",
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".webp": "image/webp",
	".srt":  "text/plain; charset=utf-8",
	".vtt":  "text/vtt; charset=utf-8",
	".json": "application/json; charset=utf-8",
}

// newGuidesHandler serves static video guide assets under dir at /media/guides/.
// Only allowlisted extensions are returned; directories and traversal attempts
// return 404. http.ServeContent handles HTTP Range requests for MP4 seeking.
func newGuidesHandler(dir string) http.Handler {
	cleanDir := filepath.Clean(dir)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		rel := strings.TrimPrefix(r.URL.Path, "/media/guides/")
		if rel == "" || strings.HasSuffix(rel, "/") || strings.Contains(rel, "\\") || strings.ContainsRune(rel, 0) || strings.Contains(rel, "..") {
			http.NotFound(w, r)
			return
		}
		cleaned := path.Clean("/" + rel)
		cleaned = strings.TrimPrefix(cleaned, "/")
		if cleaned == "" || cleaned == "." || strings.HasPrefix(cleaned, "..") {
			http.NotFound(w, r)
			return
		}
		ext := strings.ToLower(path.Ext(cleaned))
		ct, ok := guideContentTypes[ext]
		if !ok {
			http.NotFound(w, r)
			return
		}
		f, err := os.OpenInRoot(cleanDir, filepath.FromSlash(cleaned))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil || info.IsDir() || info.Mode()&fs.ModeType != 0 {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Access-Control-Allow-Origin", "*")
		if cleaned == "manifest.json" {
			w.Header().Set("Cache-Control", "public, max-age=300")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=86400")
		}
		http.ServeContent(w, r, info.Name(), info.ModTime(), f)
	})
}
