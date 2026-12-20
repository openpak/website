package chat

import (
	"context"
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"unicode"
)

var roomID = regexp.MustCompile("^[1-9][0-9]{0,19}$")

// Staff and internal channels must never become public OpenVerse rooms due to
// a configuration typo; all other channels are still verified against chat's
// live !private && history check before projecting or authorizing access.
var blockedVerseRoomSlugs = map[string]bool{
	"staff":       true,
	"tickets":     true,
	"alerts":      true,
	"logs":        true,
	"moderation":  true,
	"development": true,
}

func isValidPublicRoomSlug(slug string) bool {
	s := strings.TrimSpace(slug)
	if s == "" || s != slug || blockedVerseRoomSlugs[strings.ToLower(s)] {
		return false
	}
	n := 0
	for _, r := range s {
		n++
		if n > 64 {
			return false
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' {
			continue
		}
		return false
	}
	return n > 0
}

func roomBindings() map[string]string {
	var bindings map[string]string
	if json.Unmarshal([]byte(os.Getenv("COMMUNITY_VERSE_ROOMS")), &bindings) != nil {
		return nil
	}
	for slug, id := range bindings {
		if isValidPublicRoomSlug(slug) && roomID.MatchString(id) {
			continue
		}
		delete(bindings, slug)
	}
	return bindings
}

func readOnlyRoom(slug string) bool { return slug == "rules" || slug == "welcome" || slug == "updates" }

func projectRooms(data []byte, rooms map[string]string) ([]byte, error) {
	var snap map[string]json.RawMessage
	if err := json.Unmarshal(data, &snap); err != nil {
		return nil, err
	}
	if snap["channels"] == nil {
		return data, nil
	}
	var channels []map[string]any
	if err := json.Unmarshal(snap["channels"], &channels); err != nil {
		return nil, err
	}
	for _, ch := range channels {
		slug, _ := ch["name"].(string)
		if id := rooms[slug]; id != "" && ch["private"] == false && ch["history"] == true {
			ch["verse_url"] = "https://verse.openpak.org/communities/" + id
			ch["write"] = false
		}
	}
	snap["channels"], _ = json.Marshal(channels)
	return json.Marshal(snap)
}

// RoomCommunityBySlug returns the configured OpenVerse community ID for slug, or "".
func RoomCommunityBySlug(slug string) string {
	return roomBindings()[slug]
}

// RoomSlugByCommunity returns the community channel slug mapped to communityID, or "".
func RoomSlugByCommunity(communityID string) string {
	if communityID == "" {
		return ""
	}
	for slug, id := range roomBindings() {
		if id == communityID {
			return slug
		}
	}
	return ""
}

// A fresh list checks pilot membership, role overrides and posting restrictions
// using the same account as the original channel. Never trust a client room ID.
func (c *Client) VerseRoom(ctx context.Context, account, slug string) (string, bool) {
	id := roomBindings()[slug]
	if id == "" || c == nil || c.CommunityEligible == nil || !c.CommunityEligible(ctx, account) {
		return "", false
	}
	ch, ok := c.channelAccess(ctx, account, slug)
	if !ok || ch.Private || !ch.History {
		return "", false
	}
	return id, ch.Write && !readOnlyRoom(slug)
}
