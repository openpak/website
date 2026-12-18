package chat

import (
	"context"
	"encoding/json"
	"os"
	"regexp"
)

var roomID = regexp.MustCompile("^[1-9][0-9]{0,19}$")

// Only known public destinations are configurable. Unrelated chat and staff
// channels must never become public because of a configuration typo.
func roomBindings() map[string]string {
	var bindings map[string]string
	if json.Unmarshal([]byte(os.Getenv("COMMUNITY_VERSE_ROOMS")), &bindings) != nil {
		return nil
	}
	for slug, id := range bindings {
		switch slug {
		case "welcome", "rules", "updates",
			"english", "español", "deutsch", "français", "português", "italiano",
			"nederlands", "polski", "日本語", "한국어",
			"help", "ayuda", "ajuda", "aide", "hilfe", "aiuto", "hulp", "pomoc", "ヘルプ", "도움말",
			"bugs", "suggestions",
			"switch", "wii-u", "3ds", "ds", "wii", "ps3", "ps4", "xbox", "xbox-360":
			if roomID.MatchString(id) {
				continue
			}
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
