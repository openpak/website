package pages

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/openpak/website/internal/i18n"
	"github.com/openpak/website/internal/rewards"
)

const (
	shopPageSize        = 24
	shopPackDrillMinNum = 17
)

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
	Sub            string
	Slot           string
	Query          string
	AffordableOnly bool
	Page           int
	FullAPI        bool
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
	sub := strings.TrimSpace(q.Get("sub"))
	if sub == "" {
		sub = strings.TrimSpace(q.Get("game"))
	}
	page, _ := strconv.Atoi(q.Get("page"))
	if page < 1 {
		page = 1
	}
	return shopQuery{
		Kind:           strings.TrimSpace(q.Get("kind")),
		Sub:            sub,
		Slot:           strings.TrimSpace(q.Get("slot")),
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
	if sq.Sub != "" {
		v.Set("sub", sq.Sub)
	}
	if sq.Slot != "" {
		v.Set("slot", sq.Slot)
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

// packForItem derives a stable pack/collection slug and label for profile icons and themes.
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
		if strings.HasPrefix(it.ID, "theme-era-") {
			return "console-eras", i18n.T(lang, "rewards.shop.pack.eras")
		}
		return "palettes", i18n.T(lang, "rewards.shop.pack.palettes")
	default:
		return "", ""
	}
}

func packSortRank(slug, label string) (int, int, string) {
	if slug == "classics" {
		return 0, 0, ""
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

func formatItemCount(lang string, n int) string {
	if n == 1 {
		return i18n.T(lang, "rewards.shop.item.one")
	}
	return fmt.Sprintf(i18n.T(lang, "rewards.shop.items"), n)
}

func buildShopCard(lang, key, label, subLabel, href string, items []itemView, wide, isGame bool) shopCard {
	minP, maxP := -1, -1
	afford := 0
	var previews []string
	seenPreview := map[string]bool{}
	maxPreviews := 4
	if wide {
		maxPreviews = 2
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
		if len(previews) >= maxPreviews {
			continue
		}
		u := previewURL(it.ID)
		if isGame && it.Art != "" {
			u = it.Art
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
		Wide:       wide,
		IsGame:     isGame,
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
	for _, field := range []string{it.Name, it.Description, it.Pack, it.GameName, it.KindLabel, it.Slot, it.Where} {
		if field != "" && strings.Contains(strings.ToLower(field), q) {
			return true
		}
	}
	return false
}

func populateShopDrilldown(lang string, page *rewardsPage, forSale, upcomingAll []itemView, sq shopQuery) {
	kinds := orderedKinds(forSale)
	if sq.Kind != "" && !slices.Contains(kinds, sq.Kind) {
		sq.Kind, sq.Sub, sq.Slot = "", "", ""
	}
	if sq.Kind == "" {
		sq.Sub, sq.Slot = "", ""
	}

	page.Kind = sq.Kind
	page.ShopSub = sq.Sub
	page.ShopSlot = sq.Slot
	page.ShopQuery = sq.Query
	page.ShopAffordActive = sq.AffordableOnly
	page.ShopHasFilter = sq.Query != "" || sq.AffordableOnly || sq.Sub != "" || sq.Slot != ""

	affordToggle := sq
	affordToggle.AffordableOnly = !sq.AffordableOnly
	affordToggle.Page = 1
	page.ShopAffordHref = rewardsShopURL(affordToggle)
	if sq.Query != "" || sq.AffordableOnly || sq.Slot != "" {
		clr := shopQuery{Kind: sq.Kind, Sub: sq.Sub}
		page.ShopClearHref = rewardsShopURL(clr)
	}

	page.ShopTitle = i18n.T(lang, "rewards.tab.shop")
	page.ShopSubtitle = i18n.T(lang, "rewards.shop.sub")
	page.ShopSearchPlaceholder = i18n.T(lang, "rewards.shop.search")

	// 1. Landing Categories screen.
	if sq.Kind == "" && sq.Query == "" && !sq.AffordableOnly {
		page.ShopMode = "categories"
		for _, k := range kinds {
			var kItems []itemView
			for _, it := range forSale {
				if it.Kind == k {
					kItems = append(kItems, it)
				}
			}
			var subLabel string
			switch k {
			case "profile_icon":
				packs, _, _ := groupByPack(kItems)
				if len(packs) >= 2 {
					subLabel = fmt.Sprintf(i18n.T(lang, "rewards.shop.packs"), len(packs))
				}
			case "game_cosmetic":
				games, _, _ := groupByGame(kItems)
				if len(games) >= 2 {
					subLabel = fmt.Sprintf(i18n.T(lang, "rewards.shop.games"), len(games))
				}
			case "theme":
				cols, _, _ := groupByPack(kItems)
				if len(cols) >= 2 {
					subLabel = fmt.Sprintf(i18n.T(lang, "rewards.shop.collections"), len(cols))
				}
			}
			page.ShopCards = append(page.ShopCards, buildShopCard(
				lang, k, kindName(lang, "rewards.k.", k), subLabel, rewardsShopURL(shopQuery{Kind: k}),
				kItems, k == "theme", k == "game_cosmetic",
			))
		}
		page.Upcoming = upcomingAll
		return
	}

	// Narrow to chosen top-level kind if selected.
	var kindItems []itemView
	for _, it := range forSale {
		if sq.Kind == "" || it.Kind == sq.Kind {
			kindItems = append(kindItems, it)
		}
	}

	// 2. Sub-categories screen (Game items by game; large Profile icons catalog by pack).
	if sq.Kind != "" && sq.Sub == "" && sq.Query == "" && !sq.AffordableOnly {
		if sq.Kind == "game_cosmetic" {
			gKeys, byGame, gLabels := groupByGame(kindItems)
			if len(gKeys) >= 2 {
				page.ShopMode = "subcategories"
				page.ShopTitle = kindName(lang, "rewards.k.", sq.Kind)
				page.ShopSubtitle = fmt.Sprintf(i18n.T(lang, "rewards.shop.games"), len(gKeys))
				page.ShopSearchPlaceholder = fmt.Sprintf(i18n.T(lang, "rewards.shop.search.in"), page.ShopTitle)
				page.ShopCrumbs = []shopCrumb{
					{Label: i18n.T(lang, "rewards.tab.shop"), Href: rewardsShopURL(shopQuery{})},
					{Label: page.ShopTitle, Current: true},
				}
				for _, gid := range gKeys {
					gItems := byGame[gid]
					page.ShopCards = append(page.ShopCards, buildShopCard(
						lang, gid, gLabels[gid], gItems[0].Consoles,
						rewardsShopURL(shopQuery{Kind: sq.Kind, Sub: gid}),
						gItems, false, true,
					))
				}
				for _, iv := range upcomingAll {
					if iv.Kind == sq.Kind {
						page.Upcoming = append(page.Upcoming, iv)
					}
				}
				return
			}
		}
		if sq.Kind == "profile_icon" {
			pKeys, byPack, pLabels := groupByPack(kindItems)
			if len(pKeys) >= 2 && len(kindItems) >= shopPackDrillMinNum {
				page.ShopMode = "subcategories"
				page.ShopTitle = kindName(lang, "rewards.k.", sq.Kind)
				page.ShopSubtitle = fmt.Sprintf(i18n.T(lang, "rewards.shop.packs"), len(pKeys))
				page.ShopSearchPlaceholder = fmt.Sprintf(i18n.T(lang, "rewards.shop.search.in"), page.ShopTitle)
				page.ShopViewAllHref = rewardsShopURL(shopQuery{Kind: sq.Kind, Sub: "all"})
				page.ShopViewAllLabel = fmt.Sprintf(i18n.T(lang, "rewards.shop.view.all"), len(kindItems))
				page.ShopCrumbs = []shopCrumb{
					{Label: i18n.T(lang, "rewards.tab.shop"), Href: rewardsShopURL(shopQuery{})},
					{Label: page.ShopTitle, Current: true},
				}
				for _, slug := range pKeys {
					page.ShopCards = append(page.ShopCards, buildShopCard(
						lang, slug, pLabels[slug], "",
						rewardsShopURL(shopQuery{Kind: sq.Kind, Sub: slug}),
						byPack[slug], false, false,
					))
				}
				for _, iv := range upcomingAll {
					if iv.Kind == sq.Kind {
						page.Upcoming = append(page.Upcoming, iv)
					}
				}
				return
			}
		}
	}

	// 3. Items mode (filtered + paginated).
	page.ShopMode = "items"

	var subLabel string
	// Build sub-filter chips where useful & validate sq.Sub / sq.Slot.
	if sq.Kind == "theme" && sq.Query == "" && !sq.AffordableOnly {
		pKeys, _, pLabels := groupByPack(kindItems)
		if sq.Sub != "" && sq.Sub != "all" && !slices.Contains(pKeys, sq.Sub) {
			sq.Sub = ""
			page.ShopSub = ""
		}
		if len(pKeys) >= 2 {
			page.ShopSubChips = append(page.ShopSubChips, shopFilterChip{
				Label:   i18n.T(lang, "rewards.filter.all"),
				Href:    rewardsShopURL(shopQuery{Kind: "theme"}),
				Current: sq.Sub == "" || sq.Sub == "all",
			})
			for _, slug := range pKeys {
				page.ShopSubChips = append(page.ShopSubChips, shopFilterChip{
					Label:   pLabels[slug],
					Href:    rewardsShopURL(shopQuery{Kind: "theme", Sub: slug}),
					Current: sq.Sub == slug,
				})
			}
		}
		if sq.Sub != "" && sq.Sub != "all" {
			subLabel = pLabels[sq.Sub]
		}
	} else if sq.Kind == "profile_icon" && sq.Sub != "" && sq.Sub != "all" {
		pKeys, _, pLabels := groupByPack(kindItems)
		if !slices.Contains(pKeys, sq.Sub) {
			sq.Sub = ""
			page.ShopSub = ""
		} else {
			subLabel = pLabels[sq.Sub]
		}
	} else if sq.Kind == "game_cosmetic" && sq.Sub != "" && sq.Sub != "all" {
		gKeys, byGame, gLabels := groupByGame(kindItems)
		if !slices.Contains(gKeys, sq.Sub) {
			sq.Sub, sq.Slot = "", ""
			page.ShopSub, page.ShopSlot = "", ""
		} else {
			subLabel = gLabels[sq.Sub]
			var slots []string
			seenSlot := map[string]bool{}
			for _, it := range byGame[sq.Sub] {
				if it.Slot != "" && !seenSlot[it.Slot] {
					seenSlot[it.Slot] = true
					slots = append(slots, it.Slot)
				}
			}
			sort.Strings(slots)
			if sq.Slot != "" && !seenSlot[sq.Slot] {
				sq.Slot = ""
				page.ShopSlot = ""
			}
			if len(slots) >= 2 && sq.Query == "" && !sq.AffordableOnly {
				page.ShopSubChips = append(page.ShopSubChips, shopFilterChip{
					Label:   i18n.T(lang, "rewards.filter.all"),
					Href:    rewardsShopURL(shopQuery{Kind: sq.Kind, Sub: sq.Sub}),
					Current: sq.Slot == "",
				})
				for _, sl := range slots {
					page.ShopSubChips = append(page.ShopSubChips, shopFilterChip{
						Label:   titleCaseSlot(sl),
						Href:    rewardsShopURL(shopQuery{Kind: sq.Kind, Sub: sq.Sub, Slot: sl}),
						Current: sq.Slot == sl,
					})
				}
			}
		}
	}

	var matched []itemView
	for _, it := range kindItems {
		if sq.Sub != "" && sq.Sub != "all" {
			if sq.Kind == "game_cosmetic" {
				if it.Game == nil || it.Game.GameID != sq.Sub {
					continue
				}
			} else if it.PackSlug != sq.Sub {
				continue
			}
		}
		if sq.Slot != "" && it.Slot != sq.Slot {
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
		kindLabel := kindName(lang, "rewards.k.", sq.Kind)
		if sq.Sub != "" {
			page.ShopCrumbs = append(page.ShopCrumbs, shopCrumb{Label: kindLabel, Href: rewardsShopURL(shopQuery{Kind: sq.Kind})})
			crumbLabel := subLabel
			if sq.Sub == "all" || crumbLabel == "" {
				crumbLabel = i18n.T(lang, "rewards.filter.all")
				page.ShopTitle = kindLabel
			} else {
				page.ShopTitle = crumbLabel
			}
			page.ShopCrumbs = append(page.ShopCrumbs, shopCrumb{Label: crumbLabel, Current: true})
		} else {
			page.ShopTitle = kindLabel
			page.ShopCrumbs = append(page.ShopCrumbs, shopCrumb{Label: kindLabel, Current: true})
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

	if sq.Query == "" && !sq.AffordableOnly && (sq.Sub == "" || sq.Sub == "all") && curPage == 1 {
		for _, iv := range upcomingAll {
			if sq.Kind == "" || iv.Kind == sq.Kind {
				page.Upcoming = append(page.Upcoming, iv)
			}
		}
	}
}
