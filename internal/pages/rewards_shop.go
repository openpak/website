package pages

import (
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/openpak/website/internal/i18n"
	"github.com/openpak/website/internal/rewards"
)

const shopSubcatArtDir = "web/static/rewards/subcats"

// shopSubcatArt maps file stems (e.g. "game-among-us-hat", "profile-icon-classics",
// "theme-palettes") to "/static/rewards/subcats/<stem>.webp" for every custom 4:3
// subcategory banner present on disk.
var shopSubcatArt = sync.OnceValue(func() map[string]string {
	dirs := []string{
		shopSubcatArtDir,
		filepath.Join("..", "..", shopSubcatArtDir),
	}
	out := map[string]string{}
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			name := e.Name()
			if !strings.HasSuffix(name, ".webp") {
				continue
			}
			stem := strings.TrimSuffix(name, ".webp")
			out[stem] = "/static/rewards/subcats/" + name
		}
		if len(out) > 0 {
			break
		}
	}
	return out
})

func shopSubcatArtSlug(kind, gameID, subKey string) string {
	sub := slugifyPack(subKey)
	if sub == "" {
		return ""
	}
	if kind == "game_cosmetic" {
		g := slugifyPack(gameID)
		if g == "" {
			return ""
		}
		return "game-" + g + "-" + sub
	}
	k := slugifyPack(kind)
	if k == "" {
		return ""
	}
	return k + "-" + sub
}

// shopSubcatArtURL returns the bespoke 4:3 banner path for a shop subcategory
// when present under web/static/rewards/subcats/, or "" to fall back to item previews.
func shopSubcatArtURL(kind, gameID, subKey string) string {
	slug := shopSubcatArtSlug(kind, gameID, subKey)
	if slug == "" {
		return ""
	}
	return shopSubcatArt()[slug]
}

// shopGameBannerURL returns the bespoke 4:3 cover banner for a top-level game
// category card (e.g. "game-minecraft-dungeons-2" -> "/static/rewards/subcats/game-minecraft-dungeons-2.webp")
// when present on disk, or "" to fall back to the game's Switch/title icon.
func shopGameBannerURL(gameID string) string {
	g := slugifyPack(gameID)
	if g == "" {
		return ""
	}
	return shopSubcatArt()["game-"+g]
}

// shopSubcatArtMap returns a copy of all available custom subcategory banner paths
// keyed by file stem, for clients such as the OpenPak App.
func shopSubcatArtMap() map[string]string {
	m := shopSubcatArt()
	if len(m) == 0 {
		return nil
	}
	return maps.Clone(m)
}

const shopPageSize = 24

var eraPackOrder = []string{
	"ds-era",
	"3ds-era",
	"wii-era",
	"wii-u-era",
	"switch-era",
	"ps3-era",
	"ps4-era",
	"ps5-era",
	"xbox-era",
	"xbox-360-era",
}

type shopQuery struct {
	Kind           string
	Game           string
	Sub            string
	Slot           string
	Rarity         string
	Query          string
	AffordableOnly bool
	Page           int
	FullAPI        bool
}

type shopCardSection struct {
	Title string
	Cards []shopCard
}

type subCategoryGroup struct {
	Key   string
	Label string
	Items []itemView
}

type shopCard struct {
	Key        string
	Label      string
	SubLabel   string
	Href       string
	PriceText  string
	AffordText string
	CountText  string
	Count      int
	Affordable int
	Wide       bool
	IsGame     bool
	Previews   []string
}

type shopCrumb struct {
	Label   string
	Href    string
	Current bool
}

type shopFilterChip struct {
	Label   string
	Href    string
	Current bool
}

type shopPager struct {
	Page       int
	TotalPages int
	TotalItems int
	PrevHref   string
	NextHref   string
	Summary    string
}

func shopQueryFromRequest(r *http.Request) shopQuery {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	if page < 1 {
		page = 1
	}
	return shopQuery{
		Kind:           strings.TrimSpace(q.Get("kind")),
		Game:           strings.TrimSpace(q.Get("game")),
		Sub:            strings.TrimSpace(q.Get("sub")),
		Slot:           strings.TrimSpace(q.Get("slot")),
		Rarity:         strings.TrimSpace(q.Get("rarity")),
		Query:          strings.TrimSpace(q.Get("q")),
		AffordableOnly: q.Get("affordable") == "1",
		Page:           page,
	}
}

func rewardsShopURL(sq shopQuery) string {
	v := url.Values{"tab": {"shop"}}
	if sq.Kind != "" {
		v.Set("kind", sq.Kind)
	}
	if sq.Game != "" {
		v.Set("game", sq.Game)
	}
	if sq.Sub != "" {
		v.Set("sub", sq.Sub)
	}
	if sq.Slot != "" {
		v.Set("slot", sq.Slot)
	}
	if sq.Rarity != "" {
		v.Set("rarity", sq.Rarity)
	}
	if sq.Query != "" {
		v.Set("q", sq.Query)
	}
	if sq.AffordableOnly {
		v.Set("affordable", "1")
	}
	if sq.Page > 1 {
		v.Set("page", strconv.Itoa(sq.Page))
	}
	return "/account/rewards?" + v.Encode()
}

func slugifyPack(label string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(strings.TrimSpace(label)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

var dstSurvivorPrefixes = []string{
	"wilson ", "willow ", "wolfgang ", "wendy ", "wx-78 ", "wickerbottom ",
	"woodie ", "wes ", "maxwell ", "wigfrid ", "webber ", "winona ",
	"warly ", "wortox ", "wormwood ", "wurt ", "walter ", "wanda ",
}

func classifyDSTPack(name string) (string, string) {
	lower := strings.ToLower(strings.TrimSpace(name))
	switch {
	case strings.Contains(lower, "starter pack"):
		return "starter-packs", "Starter Packs"
	case strings.Contains(lower, "wardrobe") || strings.Contains(lower, "deluxe"):
		return "deluxe-wardrobes", "Deluxe & Wardrobes"
	case strings.Contains(lower, "victorian"):
		return "victorian", "Victorian"
	case strings.Contains(lower, "hallowed") || strings.Contains(lower, "o'lantern"):
		return "hallowed-nights", "Hallowed Nights"
	case strings.Contains(lower, "costume"):
		return "costumes", "Costumes"
	case strings.Contains(lower, "snowfallen") || strings.Contains(lower, "merrymaker") || strings.Contains(lower, "winter"):
		return "winter-snowfallen", "Winter & Snowfallen"
	case strings.Contains(lower, "verdant") || strings.Contains(lower, "spring") || strings.Contains(lower, "roseate") || strings.Contains(lower, "rosy"):
		return "verdant-roseate", "Verdant & Roseate"
	case strings.Contains(lower, "moonbound") || strings.Contains(lower, "lunar"):
		return "moonbound", "Moonbound"
	case strings.Contains(lower, "magmatic") || strings.Contains(lower, "gladiator"):
		return "forge-gladiator", "Forge & Gladiator"
	case strings.Contains(lower, "triumphant") || strings.Contains(lower, "shadow") || strings.Contains(lower, "dark"):
		return "triumphant-shadow", "Triumphant & Shadow"
	case strings.Contains(lower, "archaic"):
		return "archaic", "Archaic"
	case strings.Contains(lower, "guest of honor"):
		return "guest-of-honor", "Guest of Honor"
	case strings.Contains(lower, "swashbuckler") || strings.Contains(lower, "pirate"):
		return "swashbuckler", "Swashbuckler"
	case strings.Contains(lower, "masquerad"):
		return "masquerader", "Masquerader"
	case strings.Contains(lower, "survivor"):
		return "survivor-chests", "Survivor Chests"
	}
	for _, p := range dstSurvivorPrefixes {
		if strings.HasPrefix(lower, p) {
			return "survivor-chests", "Survivor Chests"
		}
	}
	return "belongings-packs", "Belongings & Packs"
}

// packForItem derives a stable pack/collection slug and label for profile icons, themes, and game collections.
func packForItem(lang string, it rewards.Item) (string, string) {
	switch it.Kind {
	case "profile_icon":
		const marker = "Part of the "
		if idx := strings.Index(it.Description, marker); idx >= 0 {
			rest := it.Description[idx+len(marker):]
			if dot := strings.IndexByte(rest, '.'); dot >= 0 {
				rest = rest[:dot]
			}
			label := strings.TrimSpace(rest)
			if strings.HasSuffix(label, " pack") {
				label = strings.TrimSuffix(label, " pack") + " Pack"
			}
			if slug := slugifyPack(label); slug != "" {
				return slug, label
			}
		}
		return "classics", i18n.T(lang, "rewards.shop.pack.classics")
	case "theme":
		switch {
		case strings.HasPrefix(it.ID, "theme-era-"):
			return "console-eras", i18n.T(lang, "rewards.shop.pack.eras")
		case strings.HasPrefix(it.ID, "theme-game-"),
			it.ID == "theme-kart", it.ID == "theme-maker", it.ID == "theme-splat":
			return "game-palettes", i18n.T(lang, "rewards.shop.pack.games")
		case strings.HasPrefix(it.ID, "theme-mood-"):
			return "moods", i18n.T(lang, "rewards.shop.pack.moods")
		default:
			return "palettes", i18n.T(lang, "rewards.shop.pack.palettes")
		}
	case "game_cosmetic":
		if it.Game != nil && it.Game.GameID == "dst" {
			return classifyDSTPack(it.Name)
		}
		return "", ""
	default:
		return "", ""
	}
}

func packSortRank(slug, label string) (int, int, string) {
	if slug == "classics" {
		return 0, 0, ""
	}
	if slug == "palettes" {
		return 0, 0, strings.ToLower(label)
	}
	if slug == "game-palettes" {
		return 0, 1, strings.ToLower(label)
	}
	if slug == "console-eras" {
		return 0, 2, strings.ToLower(label)
	}
	if slug == "moods" {
		return 0, 3, strings.ToLower(label)
	}
	for i, prefix := range eraPackOrder {
		if strings.HasPrefix(slug, prefix) {
			return 2, i, strings.ToLower(label)
		}
	}
	if strings.Contains(slug, "-era") {
		return 2, len(eraPackOrder), strings.ToLower(label)
	}
	return 1, 0, strings.ToLower(label)
}

func sortPackGroups(keys []string, labels map[string]string) {
	sort.Slice(keys, func(i, j int) bool {
		gi, ei, li := packSortRank(keys[i], labels[keys[i]])
		gj, ej, lj := packSortRank(keys[j], labels[keys[j]])
		if gi != gj {
			return gi < gj
		}
		if ei != ej {
			return ei < ej
		}
		return li < lj
	})
}

var slotCategoryLabels = map[string]string{
	"skin":        "Skins",
	"animation":   "Animations",
	"emote":       "Emotes",
	"footsteps":   "Footsteps",
	"colour":      "Colours",
	"color":       "Colors",
	"pattern":     "Patterns",
	"costume":     "Costumes",
	"celebration": "Celebrations",
	"faceplate":   "Faceplates",
	"hat":         "Hats",
	"pet":         "Pets",
	"visor":       "Visors",
	"nameplate":   "Nameplates",
	"nickname":    "Nicknames",
	"banner":      "Banners",
	"kart":        "Karts",
	"wheel":       "Wheels",
	"decal":       "Decals",
	"paint":       "Paint Jobs",
	"sticker":     "Stickers",
	"character":   "Characters",
	"pack":        "Packs",
	"bundle":      "Bundles",
	"avatar":      "Avatars",
	"head":        "Headgear",
	"clothes":     "Clothing",
	"shoes":       "Shoes",
	"furniture":   "Furniture",
	"decor":       "Cabin Decor",
	"outfit":      "Outfits",
	"cape":                   "Capes",
	"flair":                  "Flairs",
	"addon":                  "Add-Ons",
	"persona_back":           "Back Items",
	"persona_bottom":         "Bottoms",
	"persona_capes":          "Capes",
	"persona_emote":          "Emotes",
	"persona_face_accessory": "Face Accessories",
	"persona_feet":           "Footwear",
	"persona_hand":           "Hand Items",
	"persona_head":           "Headwear",
	"persona_hood":           "Hoods",
	"persona_outerwear":      "Outerwear",
	"persona_top":            "Tops",
	"resource_pack":          "Resource Packs",
	"skin_pack":              "Skin Packs",
	"world_template":         "Worlds",
}

func slotCategoryLabel(slot string) string {
	clean := strings.TrimSpace(strings.ToLower(slot))
	if lbl, ok := slotCategoryLabels[clean]; ok {
		return lbl
	}
	return titleCaseSlot(slot)
}

var rarityOrder = []string{"common", "rare", "epic", "legendary", "event"}

func titleCaseRarity(r string) string {
	return titleCaseSlot(r)
}

func collectOrderedRarities(items []itemView) []string {
	have := map[string]bool{}
	for _, it := range items {
		r := strings.TrimSpace(strings.ToLower(it.Rarity))
		if r != "" {
			have[r] = true
		}
	}
	var out []string
	for _, r := range rarityOrder {
		if have[r] {
			out = append(out, r)
			delete(have, r)
		}
	}
	var rest []string
	for r := range have {
		rest = append(rest, r)
	}
	sort.Strings(rest)
	return append(out, rest...)
}

func deriveSubCategories(lang, kind, gameID string, items []itemView) (string, []subCategoryGroup) {
	if kind == "game_cosmetic" {
		bySlot := map[string][]itemView{}
		for _, it := range items {
			sl := strings.TrimSpace(strings.ToLower(it.Slot))
			if sl != "" {
				bySlot[sl] = append(bySlot[sl], it)
			}
		}
		if len(bySlot) >= 2 {
			keys := make([]string, 0, len(bySlot))
			for sl := range bySlot {
				keys = append(keys, sl)
			}
			sort.Slice(keys, func(i, j int) bool {
				return strings.ToLower(slotCategoryLabel(keys[i])) < strings.ToLower(slotCategoryLabel(keys[j]))
			})
			out := make([]subCategoryGroup, 0, len(keys))
			for _, sl := range keys {
				out = append(out, subCategoryGroup{
					Key:   sl,
					Label: slotCategoryLabel(sl),
					Items: bySlot[sl],
				})
			}
			return "slot", out
		}

		pKeys, byPack, pLabels := groupByPack(items)
		if len(pKeys) >= 2 {
			sort.Slice(pKeys, func(i, j int) bool {
				if pKeys[i] == "belongings-packs" {
					return false
				}
				if pKeys[j] == "belongings-packs" {
					return true
				}
				return strings.ToLower(pLabels[pKeys[i]]) < strings.ToLower(pLabels[pKeys[j]])
			})
			out := make([]subCategoryGroup, 0, len(pKeys))
			for _, slug := range pKeys {
				out = append(out, subCategoryGroup{
					Key:   slug,
					Label: pLabels[slug],
					Items: byPack[slug],
				})
			}
			return "pack", out
		}

		if len(items) >= 12 {
			rarities := collectOrderedRarities(items)
			if len(rarities) >= 2 {
				byRarity := map[string][]itemView{}
				for _, it := range items {
					r := strings.TrimSpace(strings.ToLower(it.Rarity))
					if r != "" {
						byRarity[r] = append(byRarity[r], it)
					}
				}
				out := make([]subCategoryGroup, 0, len(rarities))
				for _, r := range rarities {
					out = append(out, subCategoryGroup{
						Key:   r,
						Label: titleCaseRarity(r),
						Items: byRarity[r],
					})
				}
				return "rarity", out
			}
		}
		_ = gameID
		return "", nil
	}

	pKeys, byPack, pLabels := groupByPack(items)
	if len(pKeys) >= 2 {
		out := make([]subCategoryGroup, 0, len(pKeys))
		for _, slug := range pKeys {
			out = append(out, subCategoryGroup{
				Key:   slug,
				Label: pLabels[slug],
				Items: byPack[slug],
			})
		}
		return "pack", out
	}

	if kind == "badge" {
		var limitedItems, standardItems []itemView
		for _, it := range items {
			if it.Limited {
				limitedItems = append(limitedItems, it)
			} else {
				standardItems = append(standardItems, it)
			}
		}
		if len(limitedItems) > 0 && len(standardItems) > 0 {
			return "limited", []subCategoryGroup{
				{Key: "limited", Label: i18n.T(lang, "rewards.limited"), Items: limitedItems},
				{Key: "standard", Label: i18n.T(lang, "rewards.filter.all"), Items: standardItems},
			}
		}
	}
	return "", nil
}

func formatItemCount(lang string, n int) string {
	if n == 1 {
		return i18n.T(lang, "rewards.shop.item.one")
	}
	return fmt.Sprintf(i18n.T(lang, "rewards.shop.items"), n)
}

func buildShopCard(lang, key, label, subLabel, href string, items []itemView, wide, useGameCover bool, bannerURL string) shopCard {
	minP, maxP := -1, -1
	afford := 0
	var previews []string
	seenPreview := map[string]bool{}
	maxPreviews := 4
	if wide {
		maxPreviews = 2
	}
	if bannerURL != "" {
		previews = []string{bannerURL}
	}
	for _, it := range items {
		if it.HasCost {
			if minP < 0 || it.Cost < minP {
				minP = it.Cost
			}
			if it.Cost > maxP {
				maxP = it.Cost
			}
		}
		if it.Affordable {
			afford++
		}
		if bannerURL != "" || len(previews) >= maxPreviews {
			continue
		}
		var u string
		if useGameCover {
			if it.Art != "" {
				u = it.Art
			} else if it.HasPreview {
				u = previewURL(it.ID)
			}
		} else {
			if it.HasPreview {
				u = previewURL(it.ID)
			} else if it.Art != "" {
				u = it.Art
			}
		}
		if u == "" || seenPreview[u] {
			continue
		}
		seenPreview[u] = true
		previews = append(previews, u)
	}
	var priceText string
	if minP >= 0 {
		if maxP > minP {
			priceText = fmt.Sprintf(i18n.T(lang, "rewards.shop.price.range"), minP, maxP)
		} else {
			priceText = fmt.Sprintf(i18n.T(lang, "rewards.pts"), minP)
		}
	}
	var affordText string
	if afford > 0 {
		affordText = fmt.Sprintf(i18n.T(lang, "rewards.shop.can.afford"), afford)
	}
	return shopCard{
		Key:        key,
		Label:      label,
		SubLabel:   subLabel,
		Href:       href,
		PriceText:  priceText,
		AffordText: affordText,
		CountText:  formatItemCount(lang, len(items)),
		Count:      len(items),
		Affordable: afford,
		Wide:       wide && bannerURL == "",
		IsGame:     useGameCover && bannerURL == "",
		Previews:   previews,
	}
}

func groupByGame(items []itemView) ([]string, map[string][]itemView, map[string]string) {
	byGame := map[string][]itemView{}
	labels := map[string]string{}
	for _, it := range items {
		if it.Game == nil {
			continue
		}
		gid := it.Game.GameID
		byGame[gid] = append(byGame[gid], it)
		if labels[gid] == "" {
			labels[gid] = it.GameName
		}
	}
	keys := make([]string, 0, len(byGame))
	for gid := range byGame {
		keys = append(keys, gid)
	}
	sort.Slice(keys, func(i, j int) bool {
		return strings.ToLower(labels[keys[i]]) < strings.ToLower(labels[keys[j]])
	})
	return keys, byGame, labels
}

func groupByPack(items []itemView) ([]string, map[string][]itemView, map[string]string) {
	byPack := map[string][]itemView{}
	labels := map[string]string{}
	for _, it := range items {
		slug := it.PackSlug
		if slug == "" {
			continue
		}
		byPack[slug] = append(byPack[slug], it)
		if labels[slug] == "" {
			labels[slug] = it.Pack
		}
	}
	keys := make([]string, 0, len(byPack))
	for slug := range byPack {
		keys = append(keys, slug)
	}
	sortPackGroups(keys, labels)
	return keys, byPack, labels
}

func titleCaseSlot(slot string) string {
	words := strings.FieldsFunc(slot, func(r rune) bool { return r == '_' || r == '-' || r == ' ' })
	for i, w := range words {
		if len(w) > 0 {
			words[i] = strings.ToUpper(w[:1]) + strings.ToLower(w[1:])
		}
	}
	return strings.Join(words, " ")
}

func matchesShopQuery(it itemView, query string) bool {
	if query == "" {
		return true
	}
	q := strings.ToLower(query)
	for _, field := range []string{it.Name, it.Description, it.Pack, it.GameName, it.KindLabel, it.Slot, it.Rarity, it.Where} {
		if field != "" && strings.Contains(strings.ToLower(field), q) {
			return true
		}
	}
	return false
}

func populateShopDrilldown(lang string, page *rewardsPage, forSale, upcomingAll []itemView, sq shopQuery) {
	// Support legacy ?kind=game_cosmetic&sub=<gid>[&slot=...][&page=...] and ?game=<gid> URLs.
	if sq.Kind == "game_cosmetic" && sq.Game == "" && sq.Sub != "" && sq.Sub != "all" {
		_, byGameAll, _ := groupByGame(forSale)
		if _, ok := byGameAll[sq.Sub]; ok {
			sq.Game = sq.Sub
			sq.Sub = sq.Slot
			if sq.Sub == "" && sq.Page > 1 {
				sq.Sub = "all"
			}
			sq.Slot = ""
		}
	}
	if sq.Kind == "" && sq.Game != "" {
		sq.Kind = "game_cosmetic"
	}

	kinds := orderedKinds(forSale)
	if sq.Kind != "" && !slices.Contains(kinds, sq.Kind) {
		sq.Kind, sq.Game, sq.Sub, sq.Slot, sq.Rarity = "", "", "", "", ""
	}
	if sq.Kind == "" {
		sq.Game, sq.Sub, sq.Slot, sq.Rarity = "", "", "", ""
	}
	if sq.Game != "" {
		if sq.Kind != "game_cosmetic" {
			sq.Game = ""
		} else {
			_, byGameAll, _ := groupByGame(forSale)
			if _, ok := byGameAll[sq.Game]; !ok {
				sq.Game, sq.Sub, sq.Slot, sq.Rarity = "", "", "", ""
			}
		}
	}

	page.Kind = sq.Kind
	page.ShopGame = sq.Game
	page.ShopSub = sq.Sub
	page.ShopSlot = sq.Slot
	page.ShopRarity = sq.Rarity
	page.ShopQuery = sq.Query
	page.ShopAffordActive = sq.AffordableOnly
	page.ShopHasFilter = sq.Query != "" || sq.AffordableOnly || sq.Sub != "" || sq.Slot != "" || sq.Rarity != ""

	affordToggle := sq
	affordToggle.AffordableOnly = !sq.AffordableOnly
	affordToggle.Page = 1
	page.ShopAffordHref = rewardsShopURL(affordToggle)
	if sq.Query != "" || sq.AffordableOnly || sq.Slot != "" || sq.Rarity != "" {
		clr := shopQuery{Kind: sq.Kind, Game: sq.Game, Sub: sq.Sub}
		page.ShopClearHref = rewardsShopURL(clr)
	}

	page.ShopTitle = i18n.T(lang, "rewards.tab.shop")
	page.ShopSubtitle = i18n.T(lang, "rewards.shop.sub")
	page.ShopSearchPlaceholder = i18n.T(lang, "rewards.shop.search")

	subSummaryFor := func(k, subMode string, subCount int) string {
		if subCount < 2 {
			return ""
		}
		if k == "profile_icon" && subMode == "pack" {
			return fmt.Sprintf(i18n.T(lang, "rewards.shop.packs"), subCount)
		}
		if (k == "theme" || k == "game_cosmetic") && subMode == "pack" {
			return fmt.Sprintf(i18n.T(lang, "rewards.shop.collections"), subCount)
		}
		return fmt.Sprintf(i18n.T(lang, "rewards.shop.subcategories"), subCount)
	}

	// 1. Landing Categories screen: Profile/App categories + each supported game as its own top-level category.
	if sq.Kind == "" && sq.Game == "" && sq.Query == "" && !sq.AffordableOnly {
		page.ShopMode = "categories"
		var coreCards, gameCards []shopCard
		for _, k := range kinds {
			var kItems []itemView
			for _, it := range forSale {
				if it.Kind == k {
					kItems = append(kItems, it)
				}
			}
			if k == "game_cosmetic" {
				gKeys, byGame, gLabels := groupByGame(kItems)
				for _, gid := range gKeys {
					gItems := byGame[gid]
					subMode, subs := deriveSubCategories(lang, "game_cosmetic", gid, gItems)
					subLabel := gItems[0].Consoles
					if summary := subSummaryFor("game_cosmetic", subMode, len(subs)); summary != "" {
						if subLabel != "" {
							subLabel = subLabel + " · " + summary
						} else {
							subLabel = summary
						}
					}
					gameCards = append(gameCards, buildShopCard(
						lang, gid, gLabels[gid], subLabel,
						rewardsShopURL(shopQuery{Kind: "game_cosmetic", Game: gid}),
						gItems, false, true, shopGameBannerURL(gid),
					))
				}
				continue
			}
			subMode, subs := deriveSubCategories(lang, k, "", kItems)
			coreCards = append(coreCards, buildShopCard(
				lang, k, kindName(lang, "rewards.k.", k), subSummaryFor(k, subMode, len(subs)),
				rewardsShopURL(shopQuery{Kind: k}),
				kItems, k == "theme", false, "",
			))
		}
		if len(coreCards) > 0 && len(gameCards) > 0 {
			page.ShopSections = []shopCardSection{
				{Title: i18n.T(lang, "rewards.shop.sec.openpak"), Cards: coreCards},
				{Title: i18n.T(lang, "rewards.shop.sec.games"), Cards: gameCards},
			}
		} else if len(coreCards) > 0 {
			page.ShopSections = []shopCardSection{{Cards: coreCards}}
		} else if len(gameCards) > 0 {
			page.ShopSections = []shopCardSection{{Cards: gameCards}}
		}
		page.ShopCards = append(append([]shopCard{}, coreCards...), gameCards...)
		page.Upcoming = upcomingAll
		return
	}

	// Legacy ?tab=shop&kind=game_cosmetic directory -> list each game category linking to ?kind=game_cosmetic&game=<gid>.
	if sq.Kind == "game_cosmetic" && sq.Game == "" && sq.Query == "" && !sq.AffordableOnly {
		var gameCosmetics []itemView
		for _, it := range forSale {
			if it.Kind == "game_cosmetic" {
				gameCosmetics = append(gameCosmetics, it)
			}
		}
		gKeys, byGame, gLabels := groupByGame(gameCosmetics)
		if len(gKeys) > 0 {
			page.ShopMode = "subcategories"
			page.ShopTitle = kindName(lang, "rewards.k.", "game_cosmetic")
			page.ShopSubtitle = fmt.Sprintf(i18n.T(lang, "rewards.shop.games"), len(gKeys))
			page.ShopSearchPlaceholder = fmt.Sprintf(i18n.T(lang, "rewards.shop.search.in"), page.ShopTitle)
			page.ShopCrumbs = []shopCrumb{
				{Label: i18n.T(lang, "rewards.tab.shop"), Href: rewardsShopURL(shopQuery{})},
				{Label: page.ShopTitle, Current: true},
			}
			for _, gid := range gKeys {
				gItems := byGame[gid]
				subMode, subs := deriveSubCategories(lang, "game_cosmetic", gid, gItems)
				subLabel := gItems[0].Consoles
				if summary := subSummaryFor("game_cosmetic", subMode, len(subs)); summary != "" {
					if subLabel != "" {
						subLabel = subLabel + " · " + summary
					} else {
						subLabel = summary
					}
				}
				page.ShopCards = append(page.ShopCards, buildShopCard(
					lang, gid, gLabels[gid], subLabel,
					rewardsShopURL(shopQuery{Kind: "game_cosmetic", Game: gid}),
					gItems, false, true, shopGameBannerURL(gid),
				))
			}
			page.ShopSections = []shopCardSection{{Cards: page.ShopCards}}
			for _, iv := range upcomingAll {
				if iv.Kind == "game_cosmetic" {
					page.Upcoming = append(page.Upcoming, iv)
				}
			}
			return
		}
	}

	// Narrow to chosen top-level category (kind, plus game when inside a game category).
	var catItems []itemView
	for _, it := range forSale {
		if sq.Kind != "" && it.Kind != sq.Kind {
			continue
		}
		if sq.Game != "" && (it.Game == nil || it.Game.GameID != sq.Game) {
			continue
		}
		catItems = append(catItems, it)
	}

	catLabel := ""
	if sq.Game != "" {
		catLabel = gameNames[sq.Game]
		if len(catItems) > 0 && catItems[0].GameName != "" {
			catLabel = catItems[0].GameName
		}
		if catLabel == "" {
			catLabel = titleCaseSlot(sq.Game)
		}
	} else if sq.Kind != "" {
		catLabel = kindName(lang, "rewards.k.", sq.Kind)
	}

	var subMode string
	var subs []subCategoryGroup
	if sq.Kind != "" && (sq.Kind != "game_cosmetic" || sq.Game != "") {
		subMode, subs = deriveSubCategories(lang, sq.Kind, sq.Game, catItems)
	}

	// Promote explicit ?slot= into subcategory key when this category subdivides by slot.
	if sq.Sub == "" && sq.Slot != "" && subMode == "slot" {
		sq.Sub = strings.ToLower(sq.Slot)
		sq.Slot = ""
		page.ShopSub = sq.Sub
		page.ShopSlot = ""
	}

	// 2. Subcategories screen inside a category (whenever >=2 subcategories exist and no sub/filter is chosen).
	if len(subs) >= 2 && sq.Sub == "" && sq.Slot == "" && sq.Rarity == "" && sq.Query == "" && !sq.AffordableOnly {
		page.ShopMode = "subcategories"
		page.ShopTitle = catLabel
		page.ShopSubtitle = subSummaryFor(sq.Kind, subMode, len(subs))
		page.ShopSearchPlaceholder = fmt.Sprintf(i18n.T(lang, "rewards.shop.search.in"), page.ShopTitle)
		page.ShopViewAllHref = rewardsShopURL(shopQuery{Kind: sq.Kind, Game: sq.Game, Sub: "all"})
		page.ShopViewAllLabel = fmt.Sprintf(i18n.T(lang, "rewards.shop.view.all"), len(catItems))
		page.ShopCrumbs = []shopCrumb{
			{Label: i18n.T(lang, "rewards.tab.shop"), Href: rewardsShopURL(shopQuery{})},
			{Label: page.ShopTitle, Current: true},
		}
		for _, s := range subs {
			banner := shopSubcatArtURL(sq.Kind, sq.Game, s.Key)
			page.ShopCards = append(page.ShopCards, buildShopCard(
				lang, s.Key, s.Label, "",
				rewardsShopURL(shopQuery{Kind: sq.Kind, Game: sq.Game, Sub: s.Key}),
				s.Items, sq.Kind == "theme", false, banner,
			))
		}
		page.ShopSections = []shopCardSection{{Cards: page.ShopCards}}
		for _, iv := range upcomingAll {
			if sq.Kind != "" && iv.Kind != sq.Kind {
				continue
			}
			if sq.Game != "" && (iv.Game == nil || iv.Game.GameID != sq.Game) {
				continue
			}
			page.Upcoming = append(page.Upcoming, iv)
		}
		return
	}

	// 3. Items mode (filtered + paginated).
	page.ShopMode = "items"

	var subLabel string
	if sq.Sub != "" && sq.Sub != "all" {
		idx := slices.IndexFunc(subs, func(s subCategoryGroup) bool { return s.Key == sq.Sub })
		if idx < 0 {
			sq.Sub = ""
			page.ShopSub = ""
		} else {
			subLabel = subs[idx].Label
		}
	}

	if len(subs) >= 2 && len(subs) <= 8 && sq.Query == "" && !sq.AffordableOnly {
		page.ShopSubChips = append(page.ShopSubChips, shopFilterChip{
			Label:   i18n.T(lang, "rewards.filter.all"),
			Href:    rewardsShopURL(shopQuery{Kind: sq.Kind, Game: sq.Game, Sub: "all"}),
			Current: sq.Sub == "" || sq.Sub == "all",
		})
		for _, s := range subs {
			page.ShopSubChips = append(page.ShopSubChips, shopFilterChip{
				Label:   s.Label,
				Href:    rewardsShopURL(shopQuery{Kind: sq.Kind, Game: sq.Game, Sub: s.Key}),
				Current: sq.Sub == s.Key,
			})
		}
	}

	var subScoped []itemView
	for _, it := range catItems {
		if sq.Sub != "" && sq.Sub != "all" {
			switch subMode {
			case "slot":
				if strings.ToLower(it.Slot) != sq.Sub {
					continue
				}
			case "pack":
				if it.PackSlug != sq.Sub {
					continue
				}
			case "rarity":
				if strings.ToLower(it.Rarity) != sq.Sub {
					continue
				}
			case "limited":
				if (sq.Sub == "limited") != it.Limited {
					continue
				}
			}
		}
		subScoped = append(subScoped, it)
	}

	rarities := collectOrderedRarities(subScoped)
	if sq.Rarity != "" && !slices.Contains(rarities, sq.Rarity) {
		sq.Rarity = ""
		page.ShopRarity = ""
	}
	if sq.Kind == "game_cosmetic" && subMode != "rarity" && len(rarities) >= 2 && sq.Query == "" && !sq.AffordableOnly {
		page.ShopRarityChips = append(page.ShopRarityChips, shopFilterChip{
			Label:   i18n.T(lang, "rewards.shop.all.rarities"),
			Href:    rewardsShopURL(shopQuery{Kind: sq.Kind, Game: sq.Game, Sub: sq.Sub}),
			Current: sq.Rarity == "",
		})
		for _, r := range rarities {
			page.ShopRarityChips = append(page.ShopRarityChips, shopFilterChip{
				Label:   titleCaseRarity(r),
				Href:    rewardsShopURL(shopQuery{Kind: sq.Kind, Game: sq.Game, Sub: sq.Sub, Rarity: r}),
				Current: sq.Rarity == r,
			})
		}
	}

	var matched []itemView
	for _, it := range subScoped {
		if sq.Slot != "" && it.Slot != sq.Slot {
			continue
		}
		if sq.Rarity != "" && strings.ToLower(it.Rarity) != sq.Rarity {
			continue
		}
		if sq.AffordableOnly && !it.Affordable {
			continue
		}
		if !matchesShopQuery(it, sq.Query) {
			continue
		}
		matched = append(matched, it)
	}

	// Build breadcrumbs & headings.
	page.ShopCrumbs = []shopCrumb{{Label: i18n.T(lang, "rewards.tab.shop"), Href: rewardsShopURL(shopQuery{})}}
	if sq.Kind != "" {
		if sq.Sub != "" {
			page.ShopCrumbs = append(page.ShopCrumbs, shopCrumb{
				Label: catLabel,
				Href:  rewardsShopURL(shopQuery{Kind: sq.Kind, Game: sq.Game}),
			})
			crumbLabel := subLabel
			if sq.Sub == "all" || crumbLabel == "" {
				crumbLabel = i18n.T(lang, "rewards.filter.all")
				page.ShopTitle = catLabel
			} else {
				page.ShopTitle = crumbLabel
			}
			page.ShopCrumbs = append(page.ShopCrumbs, shopCrumb{Label: crumbLabel, Current: true})
		} else {
			page.ShopTitle = catLabel
			page.ShopCrumbs = append(page.ShopCrumbs, shopCrumb{Label: catLabel, Current: true})
		}
		page.ShopSearchPlaceholder = fmt.Sprintf(i18n.T(lang, "rewards.shop.search.in"), page.ShopTitle)
	} else {
		if sq.Query != "" {
			page.ShopTitle = fmt.Sprintf(i18n.T(lang, "rewards.shop.search.results"), sq.Query)
		} else if sq.AffordableOnly {
			page.ShopTitle = i18n.T(lang, "rewards.shop.affordable")
		}
		page.ShopCrumbs = append(page.ShopCrumbs, shopCrumb{Label: page.ShopTitle, Current: true})
	}
	page.ShopSubtitle = formatItemCount(lang, len(matched))

	// Paginate matched items (24 per page).
	total := len(matched)
	totalPages := (total + shopPageSize - 1) / shopPageSize
	if totalPages < 1 {
		totalPages = 1
	}
	curPage := sq.Page
	if curPage > totalPages {
		curPage = totalPages
	}
	start := (curPage - 1) * shopPageSize
	end := min(start+shopPageSize, total)
	if start < end {
		page.Shop = matched[start:end]
		page.ShopGroups = shelvesOf(lang, page.Shop)
	}
	if totalPages > 1 {
		var prevHref, nextHref string
		if curPage > 1 {
			prevSq := sq
			prevSq.Page = curPage - 1
			prevHref = rewardsShopURL(prevSq)
		}
		if curPage < totalPages {
			nextSq := sq
			nextSq.Page = curPage + 1
			nextHref = rewardsShopURL(nextSq)
		}
		page.ShopPager = &shopPager{
			Page:       curPage,
			TotalPages: totalPages,
			TotalItems: total,
			PrevHref:   prevHref,
			NextHref:   nextHref,
			Summary:    fmt.Sprintf(i18n.T(lang, "rewards.shop.page"), curPage, totalPages),
		}
	}

	if sq.Query == "" && !sq.AffordableOnly && sq.Rarity == "" && (sq.Sub == "" || sq.Sub == "all") && curPage == 1 {
		for _, iv := range upcomingAll {
			if sq.Kind != "" && iv.Kind != sq.Kind {
				continue
			}
			if sq.Game != "" && (iv.Game == nil || iv.Game.GameID != sq.Game) {
				continue
			}
			page.Upcoming = append(page.Upcoming, iv)
		}
	}
}
