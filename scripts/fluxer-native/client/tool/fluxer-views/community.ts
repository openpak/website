// SPDX-License-Identifier: AGPL-3.0-or-later
import type {Message} from '@app/features/messaging/models/MessagingMessage';
import type {User} from '@app/features/user/models/User';

export const guild = '1582520607717720065';
const pakka = '1582532041214263297';
export const updates = '1582536474367098880';
const landing = `/channels/${guild}/${updates}`;

export function defaultPath(url: URL, signedIn: boolean, login: string, fallback: () => string) {
	if (url.search || url.hash) return signedIn ? fallback() : login;
	return signedIn ? landing : `${login}?redirect_to=${encodeURIComponent(landing)}`;
}

export function loginPath(expiredPath?: string) {
	return expiredPath && /^\/channels\/@me\/[1-9][0-9]{0,18}$/.test(expiredPath)
		? `/login?redirect_to=${encodeURIComponent(expiredPath)}`
		: '/login';
}

export function official(message: Message, user: User, guildId: string | undefined, preview: boolean) {
	return (
		!preview && guildId === guild && message.channelId === updates &&
		message.author?.id === pakka && message.author.bot === true && !message.author.system &&
		user.id === pakka && user.bot === true && !user.system &&
		message.type === 0 && message.state === 'SENT' && message.webhookId == null &&
		!message.isCrosspostCopy && message.messageReference == null && !message.messageSnapshots?.length
	);
}
