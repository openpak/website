package main

import (
	"embed"
	"net/http"
	"strings"
)

//go:embed chat-lite/*
var liteFiles embed.FS

// Called only after communityProxy checks the origin and access policy.
func serveLite(w http.ResponseWriter, r *http.Request) bool {
	if !strings.HasPrefix(r.URL.Path, "/chat-lite/") {
		return false
	}
	h := w.Header()
	h.Set("Cache-Control", "private, no-store")
	h.Set("CDN-Cache-Control", "no-store")
	h.Set("Cloudflare-CDN-Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	if r.Method != "GET" && r.Method != "HEAD" {
		h.Set("Allow", "GET, HEAD")
		w.WriteHeader(405)
		return true
	}
	name := strings.TrimPrefix(r.URL.Path, "/chat-lite/")
	switch name {
	case "":
		name = "index.html"
		h.Set("Content-Type", "text/html; charset=utf-8")
	case "chat.js", "handoff.js":
		h.Set("Content-Type", "application/javascript; charset=utf-8")
	case "chat.css":
		h.Set("Content-Type", "text/css; charset=utf-8")
	default:
		http.NotFound(w, r)
		return true
	}
	data, err := liteFiles.ReadFile("chat-lite/" + name)
	if err != nil {
		w.WriteHeader(500)
		return true
	}
	if r.Method == "GET" {
		w.Write(data)
	}
	return true
}
