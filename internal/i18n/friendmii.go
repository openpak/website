package i18n

// Linking a FriendMii account to the OpenPak account (pages/friendmii.go).
func init() {
	for lang, c := range map[string]Catalogue{
		"en": {
			"friendmii.title":       "FriendMii",
			"friendmii.help":        "Linking is optional. Connect your FriendMii account to display your OpenPak handle and linked console codes on FriendMii.",
			"friendmii.link":        "Connect FriendMii",
			"friendmii.unlink":      "Disconnect FriendMii",
			"friendmii.linked.help": "Disconnecting removes the link and stops displaying your OpenPak badge and console codes on FriendMii.",
			"friendmii.ok":          "FriendMii connected.",
			"friendmii.removed":     "FriendMii disconnected.",
			"friendmii.failed":      "Could not update your FriendMii link. Try again in a moment.",
		},
		"de": {
			"friendmii.title":       "FriendMii",
			"friendmii.help":        "Die Verknüpfung ist freiwillig. Verbinde dein FriendMii-Konto, um dein OpenPak-Handle und deine verknüpften Konsolencodes auf FriendMii anzuzeigen.",
			"friendmii.link":        "FriendMii verbinden",
			"friendmii.unlink":      "FriendMii trennen",
			"friendmii.linked.help": "Beim Trennen wird die Verknüpfung entfernt und dein OpenPak-Abzeichen sowie deine Konsolencodes werden auf FriendMii nicht mehr angezeigt.",
			"friendmii.ok":          "FriendMii verbunden.",
			"friendmii.removed":     "FriendMii getrennt.",
			"friendmii.failed":      "Die FriendMii-Verknüpfung konnte nicht aktualisiert werden. Versuche es gleich noch einmal.",
		},
		"es": {
			"friendmii.title":       "FriendMii",
			"friendmii.help":        "Vincular es opcional. Conecta tu cuenta de FriendMii para mostrar tu usuario de OpenPak y tus códigos de consola vinculados en FriendMii.",
			"friendmii.link":        "Conectar FriendMii",
			"friendmii.unlink":      "Desconectar FriendMii",
			"friendmii.linked.help": "Al desconectar, se elimina el vínculo y dejan de mostrarse tu insignia y códigos de OpenPak en FriendMii.",
			"friendmii.ok":          "FriendMii conectado.",
			"friendmii.removed":     "FriendMii desconectado.",
			"friendmii.failed":      "No se pudo actualizar tu vínculo con FriendMii. Inténtalo de nuevo en un momento.",
		},
		"fr": {
			"friendmii.title":       "FriendMii",
			"friendmii.help":        "La liaison est facultative. Connectez votre compte FriendMii pour afficher votre pseudo OpenPak et vos codes console associés sur FriendMii.",
			"friendmii.link":        "Connecter FriendMii",
			"friendmii.unlink":      "Déconnecter FriendMii",
			"friendmii.linked.help": "La déconnexion supprime le lien et retire votre badge ainsi que vos codes OpenPak sur FriendMii.",
			"friendmii.ok":          "FriendMii connecté.",
			"friendmii.removed":     "FriendMii déconnecté.",
			"friendmii.failed":      "Impossible de mettre à jour votre lien FriendMii. Réessayez dans un instant.",
		},
		"it": {
			"friendmii.title":       "FriendMii",
			"friendmii.help":        "Il collegamento è facoltativo. Collega il tuo account FriendMii per mostrare il tuo handle OpenPak e i codici console collegati su FriendMii.",
			"friendmii.link":        "Collega FriendMii",
			"friendmii.unlink":      "Scollega FriendMii",
			"friendmii.linked.help": "Scollegando rimuovi il collegamento e smetti di mostrare il tuo badge e i codici OpenPak su FriendMii.",
			"friendmii.ok":          "FriendMii collegato.",
			"friendmii.removed":     "FriendMii scollegato.",
			"friendmii.failed":      "Impossibile aggiornare il collegamento con FriendMii. Riprova tra un attimo.",
		},
		"pt-BR": {
			"friendmii.title":       "FriendMii",
			"friendmii.help":        "A vinculação é opcional. Conecte sua conta FriendMii para exibir seu arroba do OpenPak e seus códigos de console vinculados no FriendMii.",
			"friendmii.link":        "Conectar FriendMii",
			"friendmii.unlink":      "Desconectar FriendMii",
			"friendmii.linked.help": "Ao desconectar, o vínculo é removido e seu selo e códigos do OpenPak deixam de aparecer no FriendMii.",
			"friendmii.ok":          "FriendMii conectado.",
			"friendmii.removed":     "FriendMii desconectado.",
			"friendmii.failed":      "Não foi possível atualizar o vínculo com o FriendMii. Tente novamente em instantes.",
		},
	} {
		for k, v := range c {
			languages[lang][k] = v
		}
	}
}
