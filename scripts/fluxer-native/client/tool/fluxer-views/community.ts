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

export const lobbies = '1582521326030028819';

export function official(message: Message, user: User, guildId: string | undefined, preview: boolean, channel = updates) {
	return (
		!preview && guildId === guild && message.channelId === channel &&
		message.author?.id === pakka && message.author.bot === true && !message.author.system &&
		user.id === pakka && user.bot === true && !user.system &&
		message.type === 0 && message.state === 'SENT' && message.webhookId == null &&
		!message.isCrosspostCopy && message.messageReference == null && !message.messageSnapshots?.length
	);
}

export function parseLobbies(text: string) {
	const lines = text.trim().split('\n').filter(Boolean);
	if (lines.shift() !== '## Game lobbies') return;
	const checked = lines.pop();
	if (!checked || !/^Checked \d\d [A-Z][a-z]{2} \d{4} · \d\d:\d\d UTC$/.test(checked)) return;
	const header = lines.shift();
	if (header === 'Lobby data unavailable. Try again shortly.' && !lines.length)
		return {checked, unavailable:true as const};
	const summary = /^(?:No occupied public rooms reported|(\d+) public rooms?)  ·  (\d+)\/(\d+) servers responding$/.exec(header ?? '');
	if (!summary) return;
	const rooms = Number(summary[1] ?? 0), online = Number(summary[2]), total = Number(summary[3]);
	if (!Number.isSafeInteger(rooms) || !Number.isSafeInteger(total) || !online || online > total) return;
	const games = [];
	let remaining = rooms;
	while (lines.length > 1) {
		const title = /^\*\*(.+)\*\*$/.exec(lines.shift()!)?.[1];
		const stats = /^(\d+) rooms?  ·  (\d+)\/(\d+) seats occupied$/.exec(lines.shift()!);
		if (!title || !stats) return;
		const count = Number(stats[1]), used = Number(stats[2]), capacity = Number(stats[3]);
		if (!count || count > remaining || used < count || used > capacity || !Number.isSafeInteger(capacity)) return;
		remaining -= count;
		games.push({title, count, used, capacity});
	}
	const more = lines.length ? /^… and ([1-9]\d*) more$/.exec(lines[0]) : null;
	if (lines.length && !more || Boolean(remaining) !== Boolean(more) || Number(more?.[1] ?? 0) > remaining) return;
	return {checked, unavailable:false as const, rooms, online, total, games, more:more?.[1]};
}
