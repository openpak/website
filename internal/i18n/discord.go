package i18n

// Linking a Discord account to the OpenPak account (pages/discord.go).
func init() {
	for lang, c := range map[string]Catalogue{
		"en": {
			"discord.title":       "Discord",
			"discord.help":        "Link Discord to apply your OpenPak account settings on the Discord server. OpenPak only reads your Discord user id and name.",
			"discord.link":        "Link Discord",
			"discord.unlink":      "Unlink Discord",
			"discord.linked.help": "Unlinking Discord stops the bot from replying to you there.",
			"discord.ok":          "Discord linked.",
			"discord.removed":     "Discord unlinked.",
			"discord.taken":       "That Discord account is already linked to another OpenPak account. Unlink it there first.",
			"discord.cancelled":   "Linking was cancelled. Nothing changed.",
			"discord.failed":      "Could not link Discord. Try again in a moment.",
		},
		"de": {
			"discord.title":       "Discord",
			"discord.help":        "Verknüpfe Discord, damit deine OpenPak-Kontoeinstellungen auf dem Discord-Server gelten. OpenPak liest nur deine Discord-Nutzer-ID und deinen Namen.",
			"discord.link":        "Discord verknüpfen",
			"discord.unlink":      "Discord-Verknüpfung lösen",
			"discord.linked.help": "Wenn du die Verknüpfung aufhebst, antwortet dir der Bot auf Discord nicht mehr.",
			"discord.ok":          "Discord verknüpft.",
			"discord.removed":     "Discord-Verknüpfung gelöst.",
			"discord.taken":       "Dieses Discord-Konto ist bereits mit einem anderen OpenPak-Konto verknüpft. Löse die Verknüpfung dort zuerst.",
			"discord.cancelled":   "Das Verknüpfen wurde abgebrochen. Nichts wurde geändert.",
			"discord.failed":      "Discord konnte nicht verknüpft werden. Versuche es gleich noch einmal.",
		},
		"es": {
			"discord.title":       "Discord",
			"discord.help":        "Vincula Discord para aplicar los ajustes de tu cuenta de OpenPak en el servidor de Discord. OpenPak solo lee tu ID de usuario y tu nombre de Discord.",
			"discord.link":        "Vincular Discord",
			"discord.unlink":      "Desvincular Discord",
			"discord.linked.help": "Si desvinculas Discord, el bot dejará de responderte allí.",
			"discord.ok":          "Discord vinculado.",
			"discord.removed":     "Discord desvinculado.",
			"discord.taken":       "Esa cuenta de Discord ya está vinculada a otra cuenta de OpenPak. Desvincúlala allí primero.",
			"discord.cancelled":   "Se canceló la vinculación. No cambió nada.",
			"discord.failed":      "No se pudo vincular Discord. Inténtalo de nuevo en un momento.",
		},
		"fr": {
			"discord.title":       "Discord",
			"discord.help":        "Associez Discord pour appliquer les paramètres de votre compte OpenPak sur le serveur Discord. OpenPak lit seulement votre identifiant et votre nom Discord.",
			"discord.link":        "Associer Discord",
			"discord.unlink":      "Dissocier Discord",
			"discord.linked.help": "Si vous dissociez Discord, le bot ne vous répondra plus sur le serveur.",
			"discord.ok":          "Discord associé.",
			"discord.removed":     "Discord dissocié.",
			"discord.taken":       "Ce compte Discord est déjà associé à un autre compte OpenPak. Dissociez-le d’abord là-bas.",
			"discord.cancelled":   "L’association a été annulée. Rien n’a changé.",
			"discord.failed":      "Impossible d’associer Discord. Réessayez dans un instant.",
		},
		"it": {
			"discord.title":       "Discord",
			"discord.help":        "Collega Discord per applicare le impostazioni del tuo account OpenPak sul server Discord. OpenPak legge solo il tuo ID utente e il tuo nome Discord.",
			"discord.link":        "Collega Discord",
			"discord.unlink":      "Scollega Discord",
			"discord.linked.help": "Se scolleghi Discord, il bot non ti risponderà più sul server.",
			"discord.ok":          "Discord collegato.",
			"discord.removed":     "Discord scollegato.",
			"discord.taken":       "Quell’account Discord è già collegato a un altro account OpenPak. Scollegalo prima da lì.",
			"discord.cancelled":   "Il collegamento è stato annullato. Non è cambiato nulla.",
			"discord.failed":      "Impossibile collegare Discord. Riprova tra un attimo.",
		},
		"pt-BR": {
			"discord.title":       "Discord",
			"discord.help":        "Vincule o Discord para aplicar as configurações da sua conta OpenPak no servidor do Discord. O OpenPak lê apenas seu ID de usuário e seu nome no Discord.",
			"discord.link":        "Vincular Discord",
			"discord.unlink":      "Desvincular Discord",
			"discord.linked.help": "Se você desvincular o Discord, o bot deixará de responder por lá.",
			"discord.ok":          "Discord vinculado.",
			"discord.removed":     "Discord desvinculado.",
			"discord.taken":       "Essa conta do Discord já está vinculada a outra conta do OpenPak. Desvincule-a lá primeiro.",
			"discord.cancelled":   "A vinculação foi cancelada. Nada mudou.",
			"discord.failed":      "Não foi possível vincular o Discord. Tente novamente em instantes.",
		},
	} {
		for k, v := range c {
			languages[lang][k] = v
		}
	}
}
