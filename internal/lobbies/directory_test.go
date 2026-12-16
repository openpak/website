package lobbies

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPrivateRoomMatch(t *testing.T) {
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nonce, _ := hex.DecodeString(r.Header.Get("X-Room-Challenge"))
		proof := func(id string) string {
			mac := hmac.New(sha256.New, []byte("test"))
			mac.Write([]byte("room-friend-v1"))
			mac.Write(nonce)
			mac.Write([]byte(id))
			return hex.EncodeToString(mac.Sum(nil))
		}
		fmt.Fprintf(w, `{"test":[{"private":true,"players":[%q,%q,%q,"friend"],"capacity":8}]}`, proof("friend"), proof("hidden"), proof("other"))
	}))
	defer h.Close()
	rooms, ok := FetchFriends(t.Context(), "test", h.URL, "test", true, map[string]bool{"friend": true, "hidden": false})
	if !ok || len(rooms) != 1 || fmt.Sprint(rooms[0].Players) != "[friend   ]" {
		t.Fatal(rooms)
	}
}
