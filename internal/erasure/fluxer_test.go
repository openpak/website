package erasure

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/openpak/website/internal/store"
)

func TestFluxerReceipt(t *testing.T) {
	dir, err := os.MkdirTemp("", "fx")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "erasure.sock")
	a, b := strings.Repeat("A", 43), strings.Repeat("B", 42)+"A"
	step := FluxerStep(dir, func(id string) string { return map[string]string{"first": a, "second": b}[id] })
	ctx := context.Background()
	if step.Erase(ctx, "first") == nil {
		t.Fatal("missing socket")
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if err = os.Chmod(path, 0660); err != nil {
		t.Fatal(err)
	}
	if step.Erase(ctx, "first") == nil {
		t.Fatal("accepted a group-accessible socket")
	}
	if err = os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Method != "POST" || r.URL.RequestURI() != "/v1/erase" || r.Header.Get("Content-Type") != "text/plain" {
			t.Error("wrong request")
		}
		if string(body) == b {
			io.WriteString(w, "erased "+b)
			return
		}
		if string(body) != a {
			t.Error("unexpected identity")
		}
		switch calls.Add(1) {
		case 1:
			w.WriteHeader(202)
		case 2:
			io.WriteString(w, "erased "+b)
		case 3:
			io.WriteString(w, "erased "+a+"!")
		case 4:
			http.Redirect(w, r, "/other", 307)
		case 5:
			w.WriteHeader(204)
		default:
			io.WriteString(w, "erased "+a)
		}
	})}
	go server.Serve(l)
	defer server.Close()
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if step.Erase(cancelled, "first") == nil {
		t.Fatal("accepted a cancelled request")
	}
	if step.Erase(ctx, "invalid") == nil {
		t.Fatal("invalid identity")
	}
	core := &fakeCore{due: []string{"first", "second"}}
	f := &Finaliser{Core: core, Lock: store.NewMemory(), Log: quiet(), Steps: []Step{step}}
	for i := 1; i <= 5; i++ {
		res, err := f.RunOnce(ctx)
		if err != nil || res.Failed != 1 || strings.Join(core.finalized, ",") != "second" {
			t.Fatalf("attempt %d: %+v %v", i, res, err)
		}
	}
	core.failFinal = true
	if res, err := f.RunOnce(ctx); err != nil || res.Failed != 1 {
		t.Fatal(res, err)
	}
	core.failFinal = false
	if res, err := f.RunOnce(ctx); err != nil || res.Erased != 1 || calls.Load() != 7 || strings.Join(core.finalized, ",") != "second,first" {
		t.Fatal(res, err)
	}
}
