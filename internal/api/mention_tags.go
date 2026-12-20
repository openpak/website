package api

import (
	"strings"
	"unicode"

	"github.com/openpak/website/internal/store"
	"github.com/openpak/website/internal/titleart"
)

// curatedTitleAliases maps canonical title slugs (from titleart.Slug("", name))
// to short, memorable @mention tags. All titles also remain addressable by
// their full slug (for example @mario-kart-8-deluxe).
var curatedTitleAliases = map[string][]string{
	"mario-kart-8-deluxe":                            {"mk8d", "mk8dx"},
	"super-smash-bros-ultimate":                      {"ssbu", "smash", "smashultimate"},
	"animal-crossing-new-horizons":                   {"acnh"},
	"splatoon-3":                                     {"s3", "splat3", "splatoon3"},
	"splatoon-2":                                     {"s2", "splat2", "splatoon2"},
	"splatoon":                                       {"s1", "splat1", "splatoon"},
	"super-mario-maker-2":                            {"smm2"},
	"super-mario-maker":                              {"smm", "smm1"},
	"super-mario-bros-wonder":                        {"smbw", "wonder"},
	"super-mario-odyssey":                            {"smo", "odyssey"},
	"super-mario-bros-35":                            {"smb35"},
	"super-mario-3d-world-bowsers-fury":              {"sm3dw", "sm3dwbf"},
	"super-mario-3d-world":                           {"sm3dw-wiiu"},
	"mario-party-superstars":                         {"mps"},
	"super-mario-party-jamboree":                     {"smpj", "jamboree"},
	"mario-golf-super-rush":                          {"mgsr"},
	"mario-tennis-aces":                              {"mta"},
	"mario-strikers-battle-league":                   {"msbl", "strikers"},
	"mario-kart-8":                                   {"mk8"},
	"mario-kart-7":                                   {"mk7"},
	"mario-kart-ds":                                  {"mkds"},
	"mario-kart-wii":                                 {"mkwii", "mkw"},
	"super-smash-bros-for-wii-u":                     {"ssb4", "smashwiiu"},
	"super-smash-bros-for-nintendo-3ds":              {"smash3ds", "ssb3ds"},
	"super-smash-bros-brawl":                         {"ssbb", "brawl"},
	"animal-crossing-new-leaf":                       {"acnl"},
	"animal-crossing-wild-world":                     {"acww"},
	"arms":                                           {"arms"},
	"luigis-mansion-3":                               {"lm3"},
	"luigis-mansion-dark-moon":                       {"lm2", "lmdm"},
	"monster-hunter-generations-ultimate":            {"mhgu"},
	"monster-hunter-generations":                     {"mhgen"},
	"monster-hunter-4-ultimate":                      {"mh4u"},
	"monster-hunter-3-ultimate":                      {"mh3u"},
	"monster-hunter-xx":                              {"mhxx"},
	"dont-starve-together":                           {"dst"},
	"crash-team-racing-nitro-fueled":                 {"ctr", "ctrnf"},
	"minecraft":                                      {"mc", "minecraft"},
	"minecraft-nintendo-switch-edition":              {"mcse", "minecraft-switch"},
	"minecraft-wii-u-edition":                        {"mcwiiu", "minecraft-wiiu"},
	"minecraft-dungeons":                             {"mcd"},
	"minecraft-legends":                              {"mcl"},
	"stardew-valley":                                 {"stardew", "sdv"},
	"terraria":                                       {"terraria"},
	"pokemon-scarlet-violet":                         {"pkmnsv", "pksv"},
	"pokemon-legends-arceus":                         {"pla"},
	"pokemon-omega-ruby-alpha-sapphire":              {"oras"},
	"pokemon-x-y":                                    {"pkxy"},
	"diablo-ii-resurrected":                          {"d2r"},
	"diablo-iii-eternal-collection":                  {"d3"},
	"risk-of-rain":                                   {"ror"},
	"risk-of-rain-2":                                 {"ror2"},
	"risk-of-rain-returns":                           {"rorr"},
	"plants-vs-zombies-battle-for-neighborville":     {"pvz", "pvzbfn"},
	"fall-guys":                                      {"fallguys", "fg"},
	"human-fall-flat":                                {"hff"},
	"streets-of-rage-4":                              {"sor4"},
	"teenage-mutant-ninja-turtles-shredders-revenge": {"tmnt"},
	"ultimate-chicken-horse":                         {"uch"},
	"hello-kitty-island-adventure":                   {"hkia"},
	"kirbys-dream-buffet":                            {"kdb"},
	"bayonetta-3":                                    {"bayo3"},
	"bayonetta-2":                                    {"bayo2"},
	"kid-icarus-uprising":                            {"kiu"},
	"the-legend-of-zelda-tri-force-heroes":           {"tfh"},
	"puyo-puyo-tetris":                               {"ppt"},
	"pokken-tournament":                              {"pokken"},
	"among-us":                                       {"amongus"},
	"pico-park":                                      {"picopark"},
	"outbound":                                       {"outbound"},
	"dinkum":                                         {"dinkum"},
	"plateup":                                        {"plateup"},
	"grounded":                                       {"grounded"},
	"core-keeper":                                    {"corekeeper"},
	"brawlhalla":                                     {"brawlhalla"},
	"overcooked-all-you-can-eat":                     {"overcooked"},
	"clubhouse-games-51-worldwide-classics":          {"clubhouse"},
	"stumble-guys":                                   {"stumbleguys"},
	"gang-beasts":                                    {"gangbeasts"},
	"duck-game":                                      {"duckgame"},
	"wargroove":                                      {"wargroove"},
	"wargroove-2":                                    {"wargroove2"},
	"spelunky-2":                                     {"spelunky2"},
	"unrailed":                                       {"unrailed"},
	"northgard":                                      {"northgard"},
	"full-metal-furies":                              {"fmf"},
	"go-go-town":                                     {"gogotown"},
	"heroes-of-hammerwatch":                          {"hoh"},
	"lethal-league-blaze":                            {"llb"},
	"moving-out-2":                                   {"movingout2"},
	"rivals-of-aether":                               {"roa"},
	"sky-children-of-the-light":                      {"sky"},
	"speedrunners":                                   {"speedrunners"},
	"stick-fight-the-game":                           {"stickfight"},
	"streets-of-rogue":                               {"sor"},
	"torchlight-ii":                                  {"tl2"},
	"torchlight-iii":                                 {"tl3"},
	"doom-doom-ii":                                   {"doom"},
	"call-of-duty-black-ops-ii":                      {"bo2"},
}

var knownChatChannelSlugs = map[string]bool{
	"welcome": true, "rules": true, "updates": true, "status": true,
	"global": true, "english": true, "español": true, "deutsch": true, "français": true, "português": true,
	"italiano": true, "nederlands": true, "polski": true, "русский": true, "日本語": true, "한국어": true,
	"help": true, "ayuda": true, "ajuda": true, "aide": true, "hilfe": true,
	"aiuto": true, "hulp": true, "pomoc": true, "помощь": true, "ヘルプ": true, "도움말": true,
	"bugs": true, "suggestions": true,
	"development": true, "staff": true, "tickets": true, "alerts": true, "logs": true, "moderation": true,
}

var platformMentionSlugs = map[string]string{
	"switch":   "switch",
	"wii-u":    "wii-u",
	"wiiu":     "wii-u",
	"3ds":      "3ds",
	"wii":      "wii",
	"ds":       "ds",
	"nds":      "ds",
	"ps3":      "ps3",
	"ps4":      "ps4",
	"ps5":      "ps5",
	"vita":     "vita",
	"psp":      "psp",
	"ps2":      "ps2",
	"xbox":     "xbox",
	"xbox-360": "xbox-360",
	"xbox360":  "xbox-360",
	"x360":     "xbox-360",
}

// titleMentionTags returns the canonical short @mention tag plus every
// lowercase alias (curated shortcuts, bare title slug, and console+title slug).
func titleMentionTags(q store.Request) (primary string, aliases []string) {
	if q.Kind != "title" || strings.TrimSpace(q.Name) == "" {
		return "", nil
	}
	slug := titleart.Slug("", q.Name)
	if slug == "" {
		return "", nil
	}
	seen := map[string]bool{}
	add := func(raw string) {
		tag := strings.ToLower(strings.TrimSpace(raw))
		if tag == "" || seen[tag] {
			return
		}
		seen[tag] = true
		aliases = append(aliases, tag)
	}
	for _, a := range curatedTitleAliases[slug] {
		add(a)
	}
	add(slug)
	if strings.TrimSpace(q.Console) != "" {
		add(titleart.Slug(q.Console, q.Name))
	}
	if len(aliases) == 0 {
		return "", nil
	}
	return aliases[0], aliases
}

func platformMentionSlug(tag string) (string, bool) {
	canonical, ok := platformMentionSlugs[strings.ToLower(strings.TrimSpace(tag))]
	return canonical, ok
}

func isChannelMentionSlug(tag string) (string, bool) {
	lower := strings.ToLower(strings.TrimSpace(tag))
	if knownChatChannelSlugs[lower] {
		return lower, true
	}
	return "", false
}

// mentionBroadcastTags extracts candidate @tag tokens for staff/Pakka broadcast
// matching (supports Unicode channel names, digits, and hyphens). URLs and
// mid-word addresses (such as emails) are ignored.
func mentionBroadcastTags(text string) []string {
	var out []string
	seen := map[string]bool{}
	for _, word := range strings.Fields(text) {
		if strings.Contains(word, "://") {
			continue
		}
		runes := []rune(word)
		for i := 0; i < len(runes); i++ {
			if runes[i] != '@' {
				continue
			}
			if i > 0 && !strings.ContainsRune("([{<'\"", runes[i-1]) {
				continue
			}
			j := i + 1
			for j < len(runes) {
				r := runes[j]
				if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' {
					j++
					continue
				}
				break
			}
			tagRunes := runes[i+1 : j]
			// Trim leading/trailing hyphens while keeping interior hyphens (e.g. wii-u, mario-kart-8-deluxe).
			tag := strings.Trim(string(tagRunes), "-")
			tagRunes = []rune(tag)
			if len(tagRunes) < 2 || len(tagRunes) > 48 {
				continue
			}
			first := tagRunes[0]
			if !unicode.IsLetter(first) && !unicode.IsDigit(first) {
				continue
			}
			if j < len(runes) {
				next := runes[j]
				if unicode.IsLetter(next) || unicode.IsDigit(next) || next == '_' || next == '@' {
					continue
				}
			}
			lower := strings.ToLower(tag)
			if !seen[lower] {
				seen[lower] = true
				out = append(out, lower)
				if len(out) >= 10 {
					return out
				}
			}
		}
	}
	return out
}
