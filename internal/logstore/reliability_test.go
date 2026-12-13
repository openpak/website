package logstore

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestReliabilitySQL(t *testing.T) {
	url := os.Getenv("RELIABILITY_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	ctx := context.Background()
	s, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Now().Add(-time.Minute)
	const game = "openpak-switch-arms"
	const archive = "method=POST path=/save_data_archives/1/"
	if err := s.Ingest(ctx, []Line{
		{TS: now, Service: "openpak-monster-hunter-rise", Msg: "[RPC=] /user.Service/CreateUser code=Unimplemented ms=1"},
		{TS: now, Service: "openpak-monster-hunter-rise", Msg: "[RPC] /user.Service/CreateUser -> ERROR code=Unimplemented"},
		{TS: now, Service: "openpak-monster-hunter-rise", Msg: "[H2] TLS handshake failed client=private"},
		{TS: now, Service: game, Msg: "prudplite: CONNECT rejected from private: hidden"},
		{TS: now, Service: game, Msg: "[test] matchmake: auto-joined gid=42"},
		{TS: now, Service: game, Msg: "x connected carriage=1 reason: read: eof"},
		{TS: now, Service: game, Msg: "x connected carriage=1 reason: client closed"},
		{TS: now, Service: "openpak-saves", Msg: archive + "component_files/2/finish_upload status=200"},
		{TS: now, Service: "openpak-saves", Msg: archive + "finish_upload status=503"},
		{TS: now.Add(-25 * time.Hour), Service: "openpak-saves", Msg: archive + "finish_upload status=201"},
	}); err != nil {
		t.Fatal(err)
	}
	rows, err := s.Reliability(ctx)
	if err != nil || len(rows) != 5 || rows[0] != (Signal{"Close · arms", 2, 0, 1, 0}) || rows[1].Recent != 1 || rows[1].Name != "CreateUser unavailable · monster-hunter-rise" || rows[2].Recent != 1 || rows[3].Name != "Rejected connection · arms" || rows[4] != (Signal{"Upload", 1, 1, 1, 0}) {
		t.Fatalf("%+v %v", rows, err)
	}
}
