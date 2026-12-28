// SPDX-License-Identifier: AGPL-3.0-or-later
import { CalendarBlankIcon, GameControllerIcon, VideoCameraIcon } from '@phosphor-icons/react';
import { Calendar, Games, HelpVideos } from './Views';

const guild = '1582520607717720065';
// Keep saved markers stable across display name changes. Negative values are picker-only.
const choices = [
	{
		value: -101,
		marker: '[OpenPak: Calendar]',
		name: 'Calendar',
		desc: 'Browse OpenPak events by date and game',
		original: '1582597187882188804',
		icon: CalendarBlankIcon,
		View: Calendar,
	},
	{
		value: -102,
		marker: '[OpenPak: Games]',
		name: 'Games',
		desc: 'Browse OpenPak titles and live player counts',
		original: '1582597187882188815',
		icon: GameControllerIcon,
		View: Games,
	},
	{
		value: -103,
		marker: '[OpenPak: Help videos]',
		name: 'Help videos',
		desc: 'Watch OpenPak guides from Pakka in your language',
		original: '1587110978913304576',
		icon: VideoCameraIcon,
		View: HelpVideos,
	},
] as const;

export function options(guildId: string, forums: boolean) {
	return guildId === guild && forums ? [...choices] : [];
}

export function creation(guildId: string, value: number, forumType: number) {
	if (value >= 0) return { type: value };
	const item = options(guildId, true).find((x) => x.value === value);
	if (!item) throw new Error('Unsupported channel type');
	return { type: forumType, topic: item.marker };
}

export function board(channel: { id?: string; guildId?: string | null; topic?: string | null }) {
	if (channel.guildId !== guild) return;
	const marker = channel.topic?.split('\n', 1)[0]?.trim();
	return choices.find((x) => marker === x.marker) ?? choices.find((x) => x.original === channel.id);
}

export function pickerIcon(value: number) {
	return choices.find((x) => x.value === value)?.icon;
}
