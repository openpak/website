package i18n

// Pakka, the assistant: privacy disclosure for chat data.
func init() {
	for lang, c := range map[string]Catalogue{
		"en": {
			"pakka.priv.h":            "Pakka, the assistant",
			"pakka.priv.intro":        "Pakka is an AI assistant you can chat with in the OpenPak app. It is only for accounts of players aged 18 and over. Child, supervised and under-18 accounts, and accounts without a date of birth, cannot use it, see no way in to it, and there is no parental override.",
			"pakka.priv.store":        "What we store: your conversations with Pakka (your messages and its replies, with a title taken from your first message) and a note that you accepted the data-use notice. A conversation is deleted 30 days after its last message, or at once when you delete it in the chat. We do not train models on your chats.",
			"pakka.priv.sent":         "What is sent to our AI provider: Pakka runs on Google's AI models. To write a reply we send the messages of the conversation, with email addresses, friend codes, IP addresses, IDs, serial numbers, phone-like numbers and passwords removed first, plus short summaries of what Pakka looked up for you (for example how many consoles you have linked or your Rewards balance). We do not send your account ID, email address, name or session. Do not share passwords or personal details.",
			"pakka.priv.provider":     "Google's terms and privacy policy govern how Google processes and retains model traffic. See",
			"pakka.priv.providerlink": "Google's terms of service",
			"pakka.priv.providerpriv": "Google's privacy policy",
			"pakka.priv.delete":       "Deleting: deleting a conversation removes our copy at once. Data already sent to Google follows Google's own retention, which we cannot recall.",
			"pakka.priv.consent":      "Consent: you accept the data-use notice before your first message and can withdraw at any time from the chat panel.",
		},
		"de": {
			"pakka.priv.h":            "Pakka, der Assistent",
			"pakka.priv.intro":        "Pakka ist ein KI-Assistent, mit dem du in der OpenPak-App chatten kannst. Er ist nur für Konten von Personen ab 18 Jahren. Kinder-, beaufsichtigte und Konten unter 18 sowie Konten ohne Geburtsdatum können ihn nicht nutzen, sehen keinen Zugang dazu, und es gibt keine Freigabe durch Eltern.",
			"pakka.priv.store":        "Was wir speichern: deine Unterhaltungen mit Pakka (deine Nachrichten und seine Antworten, mit einem Titel aus deiner ersten Nachricht) und einen Vermerk, dass du den Hinweis zur Datennutzung bestätigt hast. Eine Unterhaltung wird 30 Tage nach der letzten Nachricht gelöscht, oder sofort, wenn du sie im Chat löschst. Wir trainieren keine Modelle mit deinen Chats.",
			"pakka.priv.sent":         "Was an unseren KI-Anbieter geht: Pakka läuft auf KI-Modellen von Google. Für eine Antwort senden wir die Nachrichten der Unterhaltung, zuvor bereinigt um E-Mail-Adressen, Freundescodes, IP-Adressen, IDs, Seriennummern, telefonnummernähnliche Zahlen und Passwörter, sowie kurze Zusammenfassungen dessen, was Pakka für dich nachgesehen hat (zum Beispiel wie viele Konsolen verknüpft sind oder dein Rewards-Stand). Konto-ID, E-Mail-Adresse, Name und Sitzung senden wir nicht. Teile keine Passwörter oder persönlichen Daten.",
			"pakka.priv.provider":     "Wie Google Modellanfragen verarbeitet und aufbewahrt, richtet sich nach den Nutzungsbedingungen und der Datenschutzerklärung von Google. Siehe",
			"pakka.priv.providerlink": "Nutzungsbedingungen von Google",
			"pakka.priv.providerpriv": "Datenschutzerklärung von Google",
			"pakka.priv.delete":       "Löschen: Wenn du eine Unterhaltung löschst, entfernen wir unsere Kopie sofort. Daten, die schon an Google gingen, unterliegen Googles eigener Aufbewahrung; wir können sie nicht zurückholen.",
			"pakka.priv.consent":      "Einwilligung: Du bestätigst den Hinweis zur Datennutzung vor deiner ersten Nachricht und kannst ihn jederzeit im Chat-Bereich widerrufen.",
		},
		"fr": {
			"pakka.priv.h":            "Pakka, l'assistant",
			"pakka.priv.intro":        "Pakka est un assistant IA avec lequel tu peux discuter dans l'application OpenPak. Il est réservé aux comptes de personnes de 18 ans et plus. Les comptes d'enfants, supervisés ou de moins de 18 ans, et les comptes sans date de naissance ne peuvent pas l'utiliser, n'y voient aucun accès, et aucune autorisation parentale n'est possible.",
			"pakka.priv.store":        "Ce que nous conservons : tes conversations avec Pakka (tes messages et ses réponses, avec un titre tiré de ton premier message) et une trace de ton acceptation de l'information sur l'utilisation des données. Une conversation est supprimée 30 jours après son dernier message, ou immédiatement quand tu la supprimes dans le chat. Nous n'entraînons pas de modèle sur tes discussions.",
			"pakka.priv.sent":         "Ce qui est envoyé à notre fournisseur d'IA : Pakka fonctionne sur les modèles d'IA de Google. Pour rédiger une réponse, nous envoyons les messages de la conversation, après suppression des adresses e-mail, codes ami, adresses IP, identifiants, numéros de série, numéros ressemblant à des téléphones et mots de passe, ainsi que de courts résumés de ce que Pakka a consulté pour toi (par exemple le nombre de consoles liées ou ton solde Rewards). Nous n'envoyons ni ton identifiant de compte, ni ton e-mail, ni ton nom, ni ta session. Ne partage pas de mots de passe ni d'informations personnelles.",
			"pakka.priv.provider":     "Les conditions d'utilisation et la politique de confidentialité de Google régissent le traitement et la conservation des échanges par Google. Voir",
			"pakka.priv.providerlink": "les conditions d'utilisation de Google",
			"pakka.priv.providerpriv": "la politique de confidentialité de Google",
			"pakka.priv.delete":       "Suppression : supprimer une conversation retire immédiatement notre copie. Les données déjà envoyées à Google suivent la conservation propre à Google, que nous ne pouvons pas rappeler.",
			"pakka.priv.consent":      "Consentement : tu acceptes l'information sur l'utilisation des données avant ton premier message et peux la retirer à tout moment depuis le chat.",
		},
		"es": {
			"pakka.priv.h":            "Pakka, el asistente",
			"pakka.priv.intro":        "Pakka es un asistente de IA con el que puedes chatear en la app de OpenPak. Es solo para cuentas de personas de 18 años o más. Las cuentas de menores, supervisadas o de menos de 18 años, y las cuentas sin fecha de nacimiento no pueden usarlo, no ven ningún acceso y no existe autorización de los padres.",
			"pakka.priv.store":        "Lo que guardamos: tus conversaciones con Pakka (tus mensajes y sus respuestas, con un título tomado de tu primer mensaje) y una nota de que aceptaste el aviso de uso de datos. Una conversación se elimina 30 días después de su último mensaje, o de inmediato cuando la eliminas en el chat. No entrenamos modelos con tus chats.",
			"pakka.priv.sent":         "Lo que se envía a nuestro proveedor de IA: Pakka funciona con modelos de IA de Google. Para redactar una respuesta enviamos los mensajes de la conversación, tras quitar direcciones de correo, códigos de amigo, direcciones IP, identificadores, números de serie, números parecidos a teléfonos y contraseñas, además de breves resúmenes de lo que Pakka consultó para ti (por ejemplo cuántas consolas tienes vinculadas o tu saldo de Rewards). No enviamos tu ID de cuenta, correo, nombre ni sesión. No compartas contraseñas ni datos personales.",
			"pakka.priv.provider":     "Las condiciones del servicio y la política de privacidad de Google rigen cómo Google procesa y conserva este contenido. Consulta",
			"pakka.priv.providerlink": "las condiciones del servicio de Google",
			"pakka.priv.providerpriv": "la política de privacidad de Google",
			"pakka.priv.delete":       "Eliminación: al eliminar una conversación borramos nuestra copia de inmediato. Los datos ya enviados a Google siguen la conservación propia de Google, que no podemos retirar.",
			"pakka.priv.consent":      "Consentimiento: aceptas el aviso de uso de datos antes de tu primer mensaje y puedes retirarlo en cualquier momento desde el chat.",
		},
		"it": {
			"pakka.priv.h":            "Pakka, l'assistente",
			"pakka.priv.intro":        "Pakka è un assistente IA con cui puoi chattare nell'app OpenPak. È solo per account di persone dai 18 anni in su. Gli account di minori, supervisionati o sotto i 18 anni, e gli account senza data di nascita non possono usarlo, non vedono alcun accesso e non esiste un'autorizzazione dei genitori.",
			"pakka.priv.store":        "Cosa conserviamo: le tue conversazioni con Pakka (i tuoi messaggi e le sue risposte, con un titolo tratto dal primo messaggio) e un'annotazione che hai accettato l'informativa sull'uso dei dati. Una conversazione viene eliminata 30 giorni dopo l'ultimo messaggio, o subito quando la elimini nella chat. Non addestriamo modelli sulle tue chat.",
			"pakka.priv.sent":         "Cosa viene inviato al nostro fornitore di IA: Pakka utilizza i modelli di IA di Google. Per scrivere una risposta inviamo i messaggi della conversazione, dopo aver rimosso indirizzi email, codici amico, indirizzi IP, identificatori, numeri di serie, numeri simili a telefoni e password, più brevi riepiloghi di ciò che Pakka ha consultato per te (per esempio quante console hai collegato o il tuo saldo Rewards). Non inviamo ID account, email, nome o sessione. Non condividere password o dati personali.",
			"pakka.priv.provider":     "I termini di servizio e l'informativa sulla privacy di Google regolano il trattamento e la conservazione dei dati da parte di Google. Vedi",
			"pakka.priv.providerlink": "i termini di servizio di Google",
			"pakka.priv.providerpriv": "l'informativa sulla privacy di Google",
			"pakka.priv.delete":       "Eliminazione: eliminare una conversazione rimuove subito la nostra copia. I dati già inviati a Google seguono la conservazione propria di Google, che non possiamo richiamare.",
			"pakka.priv.consent":      "Consenso: accetti l'informativa sull'uso dei dati prima del primo messaggio e puoi revocarla in qualsiasi momento dal pannello della chat.",
		},
		"pt-BR": {
			"pakka.priv.h":            "Pakka, a assistente",
			"pakka.priv.intro":        "A Pakka é uma assistente de IA com quem você pode conversar no app do OpenPak. Ela é só para contas de pessoas com 18 anos ou mais. Contas de crianças, supervisionadas ou de menores de 18 anos, e contas sem data de nascimento não podem usá-la, não veem nenhum acesso a ela e não há autorização dos pais.",
			"pakka.priv.store":        "O que guardamos: suas conversas com a Pakka (suas mensagens e as respostas dela, com um título tirado da sua primeira mensagem) e um registro de que você aceitou o aviso de uso de dados. Uma conversa é apagada 30 dias após a última mensagem, ou na hora quando você a apaga no chat. Não treinamos modelos com suas conversas.",
			"pakka.priv.sent":         "O que é enviado ao nosso provedor de IA: a Pakka funciona com modelos de IA do Google. Para escrever uma resposta, enviamos as mensagens da conversa, depois de remover endereços de e-mail, códigos de amigo, endereços IP, IDs, números de série, números parecidos com telefones e senhas, além de resumos curtos do que a Pakka consultou para você (por exemplo quantos consoles você vinculou ou seu saldo de Rewards). Não enviamos seu ID de conta, e-mail, nome nem sessão. Não compartilhe senhas nem dados pessoais.",
			"pakka.priv.provider":     "Os termos de serviço e a política de privacidade do Google regem como o Google processa e retém esse conteúdo. Veja",
			"pakka.priv.providerlink": "os termos de serviço do Google",
			"pakka.priv.providerpriv": "a política de privacidade do Google",
			"pakka.priv.delete":       "Exclusão: apagar uma conversa remove nossa cópia na hora. Os dados já enviados ao Google seguem a retenção própria do Google, que não podemos recolher.",
			"pakka.priv.consent":      "Consentimento: você aceita o aviso de uso de dados antes da primeira mensagem e pode retirá-lo a qualquer momento no painel do chat.",
		},
	} {
		for k, v := range c {
			languages[lang][k] = v
		}
	}
}
