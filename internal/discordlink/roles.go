package discordlink

import "slices"

// RoleGroups lists public interest roles in the same order as the server's
// role_channels.json. Roles are choices, never derived from account activity.
var RoleGroups = []struct {
	Platform string
	Games    []string
}{
	{"Switch", []string{"Animal Crossing: New Horizons", "Crash Team Racing Nitro-Fueled", "Mario Kart 8 Deluxe", "Minecraft", "Splatoon 3", "Super Mario Odyssey", "Super Smash Bros. Ultimate", "Splatoon 2", "Super Mario Maker 2", "Stardew Valley", "Super Mario Bros. Wonder", "Pokemon Scarlet / Violet", "Super Mario Party Jamboree", "Fall Guys", "Among Us", "Castle Crashers Remastered"}},
	{"Wii U", []string{"Mario Kart 8", "Splatoon"}},
	{"3DS", []string{"Animal Crossing: New Leaf", "Mario Kart 7", "Monster Hunter 4 Ultimate"}},
	{"Wii", []string{"Mario Kart Wii", "Super Smash Bros. Brawl"}},
	{"DS", []string{"Mario Kart DS", "Pokemon Black / White"}},
}

// SelectedRoles filters the two namespaces separately. Unknown or retired
// choices must never grant arbitrary roles, even when read from storage.
func SelectedRoles(platforms, games []string) ([]string, []string) {
	p, g := []string{}, []string{}
	for _, group := range RoleGroups {
		if slices.Contains(platforms, group.Platform) {
			p = append(p, group.Platform)
		}
		for _, game := range group.Games {
			if slices.Contains(games, game) {
				g = append(g, game)
			}
		}
	}
	return p, g
}
