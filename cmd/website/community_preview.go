package main

import (
	"context"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"os"
	"strings"
	"time"

	"github.com/openpak/website/internal/clientip"
)

// Do not promote a timed preview by omitting the deadline. Persistent
// access requires a separate socket and an explicit, unambiguous mode.
func communityListener() http.Handler {
	return communityRoute(os.Getenv("COMMUNITY_ROUTE"), os.Getenv("COMMUNITY_ROUTE_IP"),
		os.Getenv("COMMUNITY_TEST_IP"), os.Getenv("COMMUNITY_TEST_UNTIL"), "/run/openpak-community/http.sock")
}

func communityRoute(mode, ip, previewIP, expiry, socket string) http.Handler {
	if mode == "" && ip == "" {
		return communityPreview(previewIP, expiry, "/run/fluxer-preview/http.sock")
	}
	if previewIP == "" && expiry == "" {
		if mode == "private" && communityAddress(ip) {
			return communityProxy(ip, time.Time{}, socket)
		}
		if mode == "public" && ip == "" {
			return communityProxy("", time.Time{}, socket)
		}
	}
	return http.HandlerFunc(retiredCommunity)
}

func communityAddress(ip string) bool {
	addr, err := netip.ParseAddr(ip)
	return err == nil && addr.IsGlobalUnicast() && !addr.IsPrivate() && addr.Zone() == "" && addr.Unmap().String() == ip
}

func communityPreview(ip, expiry, socket string) http.Handler {

	until, timeErr := time.Parse(time.RFC3339, expiry)
	if !communityAddress(ip) || timeErr != nil || time.Until(until) <= 0 || time.Until(until) > 2*time.Hour {
		return http.HandlerFunc(retiredCommunity)
	}
	return communityProxy(ip, until, socket)
}

func communityProxy(ip string, until time.Time, socket string) http.Handler {
	dialer := net.Dialer{Timeout: 4 * time.Second}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(p *httputil.ProxyRequest) {
			p.Out.URL.Scheme = "http"
			p.Out.URL.Host = "community.openpak.org"
			p.Out.Host = p.Out.URL.Host
			p.Out.Header.Del("CF-Connecting-IP")
			p.Out.Header.Del("X-Real-IP")
			p.Out.Header.Set("X-Forwarded-Proto", "https")
			p.Out.Header.Set("X-Forwarded-For", p.In.Header.Get("CF-Connecting-IP"))
		},
		Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			conn, err := dialer.DialContext(ctx, "unix", socket)
			if err != nil {
				return nil, err
			}
			// This also bounds upgraded gateway connections after hijack.
			if !until.IsZero() {
				if err = conn.SetDeadline(until); err != nil {
					conn.Close()
					return nil, err
				}
			}
			return conn, nil
		}, ResponseHeaderTimeout: 25 * time.Second, IdleConnTimeout: 30 * time.Second},
		ModifyResponse: func(r *http.Response) error {
			r.Header.Set("Cache-Control", "private, no-store")
			r.Header.Set("CDN-Cache-Control", "no-store")
			r.Header.Set("Cloudflare-CDN-Cache-Control", "no-store")
			r.Header.Del("Alt-Svc")
			return nil
		},
		ErrorLog: log.New(io.Discard, "", 0),
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, "Community unavailable", http.StatusServiceUnavailable)
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		visitor := r.Header.Get("CF-Connecting-IP")
		if r.Host != "community.openpak.org" || (!until.IsZero() && !time.Now().Before(until)) ||
			r.Method == http.MethodConnect || r.URL.IsAbs() || !clientip.TrustedPeer(r) ||
			len(r.Header.Values("CF-Connecting-IP")) != 1 || !communityAddress(visitor) ||
			(ip != "" && visitor != ip) || clientip.Of(r) != visitor {
			retiredCommunity(w, r)
			return
		}
		if serveLite(w, r) {
			return
		}
		if r.URL.Path == "/install" {
			communityInstall(w, r)
			return
		}
		// Domain associations belong to OpenPak, independently of the bundled
		// client. Publish no app grants until Community release signing is verified.
		if r.URL.Path == "/.well-known/assetlinks.json" {
			w.Header().Set("Cache-Control", "private, no-store")
			w.Header().Set("CDN-Cache-Control", "no-store")
			w.Header().Set("Cloudflare-CDN-Cache-Control", "no-store")
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				w.Header().Set("Allow", "GET, HEAD")
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			if r.Method == http.MethodGet {
				io.WriteString(w, "[]\n")
			}
			return
		}
		// The listener's write deadline also runs while receiving the body.
		// Reserve time after a slow upload for the upstream response headers.
		if r.Method == http.MethodPut && r.ContentLength != 0 && strings.HasPrefix(r.URL.Path, "/media/v1/relay/") {
			controller := http.NewResponseController(w)
			end := time.Now().Add(2 * time.Minute)
			_ = controller.SetReadDeadline(end)
			_ = controller.SetWriteDeadline(end.Add(30 * time.Second))
		}
		proxy.ServeHTTP(w, r)
	})
}
