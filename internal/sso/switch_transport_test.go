package sso

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/openpak/website/internal/adapter"
)

// Run the JS handler over its actual private transport and the HTTP adapter.
// Both the console verifier and the Fluxer account are synthetic.
func TestSwitchTransport(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("requires Node.js")
	}
	profile := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil || r.Method != "POST" || r.URL.Path != "/internal/switch/community-profile" || r.Header.Get("X-Internal-Key") != "fixture" || string(raw) != "sample.selected.profile" {
			w.WriteHeader(403)
			return
		}
		io.WriteString(w, `{"account":"privateA","link":"current"}`)
	}))
	defer profile.Close()
	p := &Provider{client: Client{ID: "fluxer"}, subjectKey: []byte(strings.Repeat("x", 32))}
	b := &NativeBridge{
		Provider:      p,
		Home:          syntheticDirectory{},
		Eligible:      func(_ context.Context, id string) (string, error) { return "tester" + id[7:], nil },
		SwitchProfile: adapter.New(profile.URL, "fixture").CommunityProfile,
	}
	sock := filepath.Join(t.TempDir(), "d")
	listener, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: b, ReadTimeout: 5 * time.Second}
	defer srv.Close()
	go srv.Serve(listener)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "check-switch-transport.mjs", sock)
	cmd.Dir = "../../scripts/fluxer-native"
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}
