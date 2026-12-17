package i18n

// Account presence visibility and opt-out settings (/account#privacy).
func init() {
	for lang, c := range map[string]Catalogue{
		"en": {
			"account.privacy.title":     "Rich presence & privacy",
			"account.privacy.hint":      "Choose who can see the game and console or emulator you are playing while you are online. Rich game presence is enabled for everyone on OpenPak by default.",
			"account.privacy.audience":  "Who can see what I am playing",
			"account.privacy.community": "Everyone on OpenPak (Default)",
			"account.privacy.friends":   "Friends only",
			"account.privacy.nobody":    "Nobody (Opt out)",
			"account.privacy.submit":    "Save presence settings",
			"account.privacy.ok":        "Presence settings saved.",
			"account.privacy.failed":    "Could not save presence settings. Try again.",
		},
		"de": {
			"account.privacy.title":     "Rich Presence & Privatsphäre",
			"account.privacy.hint":      "Wähle aus, wer das Spiel und die Konsole oder den Emulator sehen darf, auf dem du gerade spielst. Standardmäßig sehen alle auf OpenPak deinen Spielstatus.",
			"account.privacy.audience":  "Wer sieht, was ich spiele",
			"account.privacy.community": "Alle auf OpenPak (Standard)",
			"account.privacy.friends":   "Nur Freunde",
			"account.privacy.nobody":    "Niemand (Deaktivieren)",
			"account.privacy.submit":    "Präsenz-Einstellungen speichern",
			"account.privacy.ok":        "Präsenz-Einstellungen gespeichert.",
			"account.privacy.failed":    "Präsenz-Einstellungen konnten nicht gespeichert werden.",
		},
		"es": {
			"account.privacy.title":     "Presencia enriquecida y privacidad",
			"account.privacy.hint":      "Elige quién puede ver el juego y la consola o el emulador que estás usando mientras estás en línea. Por defecto está activado para todos en OpenPak.",
			"account.privacy.audience":  "Quién puede ver qué estoy jugando",
			"account.privacy.community": "Todos en OpenPak (Predeterminado)",
			"account.privacy.friends":   "Solo amigos",
			"account.privacy.nobody":    "Nadie (Desactivar)",
			"account.privacy.submit":    "Guardar ajustes de presencia",
			"account.privacy.ok":        "Ajustes de presencia guardados.",
			"account.privacy.failed":    "No se pudieron guardar los ajustes de presencia.",
		},
		"fr": {
			"account.privacy.title":     "Présence détaillée et confidentialité",
			"account.privacy.hint":      "Choisissez qui peut voir le jeu et la console ou l’émulateur auquel vous jouez en ligne. Par défaut, tout le monde sur OpenPak peut le voir.",
			"account.privacy.audience":  "Qui peut voir à quoi je joue",
			"account.privacy.community": "Tout le monde sur OpenPak (Par défaut)",
			"account.privacy.friends":   "Amis uniquement",
			"account.privacy.nobody":    "Personne (Désactiver)",
			"account.privacy.submit":    "Enregistrer les paramètres de présence",
			"account.privacy.ok":        "Paramètres de présence enregistrés.",
			"account.privacy.failed":    "Impossible d’enregistrer les paramètres de présence.",
		},
		"it": {
			"account.privacy.title":     "Stato di gioco e privacy",
			"account.privacy.hint":      "Scegli chi può vedere il gioco e la console o l’emulatore che stai usando mentre sei online. Per impostazione predefinita è visibile a tutti su OpenPak.",
			"account.privacy.audience":  "Chi può vedere a cosa sto giocando",
			"account.privacy.community": "Tutti su OpenPak (Predefinito)",
			"account.privacy.friends":   "Solo amici",
			"account.privacy.nobody":    "Nessuno (Disattiva)",
			"account.privacy.submit":    "Salva impostazioni stato",
			"account.privacy.ok":        "Impostazioni stato salvate.",
			"account.privacy.failed":    "Impossibile salvare le impostazioni di stato.",
		},
		"pt-BR": {
			"account.privacy.title":     "Presença detalhada e privacidade",
			"account.privacy.hint":      "Escolha quem pode ver o jogo e o console ou emulador em que você está jogando enquanto estiver online. Por padrão, fica visível para todos no OpenPak.",
			"account.privacy.audience":  "Quem pode ver o que estou jogando",
			"account.privacy.community": "Todos no OpenPak (Padrão)",
			"account.privacy.friends":   "Somente amigos",
			"account.privacy.nobody":    "Ninguém (Desativar)",
			"account.privacy.submit":    "Salvar configurações de presença",
			"account.privacy.ok":        "Configurações de presença salvas.",
			"account.privacy.failed":    "Não foi possível salvar as configurações de presença.",
		},
	} {
		for k, v := range c {
			languages[lang][k] = v
		}
	}
}
