package core

import (
	"context"
	"errors"
	"testing"
)

func TestGRPCGetAccountRejectsNonUUID(t *testing.T) {
	var g GRPC
	for _, id := range []string{"", "api-key", "pakka:timeout", "Pakka", "tobagin", "tobagind (discord:928370379347599451)"} {
		_, err := g.GetAccount(context.Background(), id)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("GetAccount(%q) err = %v, want ErrNotFound", id, err)
		}
	}
	if !isUUID("123e4567-e89b-12d3-a456-426614174000") {
		t.Fatal("expected canonical UUID to be accepted")
	}
}
