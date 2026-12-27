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
	"time"

	"github.com/openpak/website/internal/clientip"
)

// Keep the retired listener closed unless the operator has explicitly opened
// a short test window for one address. Login and authorization stay in Fluxer.
func communityListener() http.Handler {
	return communityPreview(os.Getenv("COMMUNITY_TEST_IP"), os.Getenv("COMMUNITY_TEST_UNTIL"), "/run/fluxer-preview/http.sock")
}

func communityPreview(ip, expiry, socket string) http.Handler {
	addr, err := netip.ParseAddr(ip)
	until, timeErr := time.Parse(time.RFC3339, expiry)
	if err != nil || !addr.IsGlobalUnicast() || addr.IsPrivate() || addr.Zone() != "" || timeErr != nil || time.Until(until) <= 0 || time.Until(until) > 2*time.Hour {
		return http.HandlerFunc(retiredCommunity)
	}
	dialer := net.Dialer{Timeout: 4 * time.Second}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(p *httputil.ProxyRequest) {
			p.Out.URL.Scheme = "http"
			p.Out.URL.Host = "community.openpak.org"
			p.Out.Host = p.Out.URL.Host
			p.Out.Header.Del("CF-Connecting-IP")
			p.Out.Header.Del("X-Real-IP")
			p.Out.Header.Set("X-Forwarded-Proto", "https")
			p.Out.Header.Set("X-Forwarded-For", addr.String())
		},
		Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			conn, err := dialer.DialContext(ctx, "unix", socket)
			if err != nil {
				return nil, err
			}
			// This also bounds upgraded gateway connections after hijack.
			if err = conn.SetDeadline(until); err != nil {
				conn.Close()
				return nil, err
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
			http.Error(w, "Community test unavailable", http.StatusServiceUnavailable)
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "community.openpak.org" || !time.Now().Before(until) || r.Method == http.MethodConnect || r.URL.IsAbs() || r.Header.Get("CF-Connecting-IP") != addr.String() || clientip.Of(r) != addr.String() {
			retiredCommunity(w, r)
			return
		}
		proxy.ServeHTTP(w, r)
	})
}
