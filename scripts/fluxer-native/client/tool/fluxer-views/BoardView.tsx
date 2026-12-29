// SPDX-License-Identifier: AGPL-3.0-or-later
import RuntimeConfig from '@app/features/app/state/RuntimeConfig';
import type { Channel } from '@app/features/channel/models/Channel';
import { canRequestForumPosts } from '@app/features/forum/state/ForumPosts';
import Permission from '@app/features/permissions/state/Permission';
import { ChannelTypes, Permissions } from '@fluxer/constants/src/ChannelConstants';
import { observer } from 'mobx-react-lite';
import type { ReactNode } from 'react';
import { board } from './boards';
import { Views } from './Views';

export const BoardView = observer(({ forum, children }: { forum: Channel; children: ReactNode }) => {
	const help = forum.guildId === '1582520607717720065' && forum.id === '1587111031971250176' &&
		forum.type === ChannelTypes.GUILD_FORUM;
	const kind = board(forum);
	const supported = forum.type === ChannelTypes.GUILD_FORUM ||
		(forum.type === ChannelTypes.GUILD_MEDIA && forum.id === kind?.original);
	if (
		(!kind && !help) ||
		!supported ||
		!Permission.can(Permissions.VIEW_CHANNEL, forum) ||
		!canRequestForumPosts(forum) ||
		new URL(RuntimeConfig.getSnapshot().apiEndpoint).origin !== 'https://community.openpak.org'
	) {
		return <>{children}</>;
	}
	if (help) {
		return <>
			<aside aria-label="Private support" style={{
				padding: '10px 16px', background: 'var(--background-secondary)', color: 'var(--text-primary)',
				fontSize: 14, lineHeight: 1.5, maxHeight: '30dvh', overflowY: 'auto', flexShrink: 0,
			}}>
				Posts here are public. Keep personal details and sign-in codes private.{' '}
				<a href="https://openpak.org/help" target="_blank" rel="noopener noreferrer" style={{textDecoration: 'underline'}}>
					Open private support
				</a>
			</aside>
			{children}
		</>;
	}
	if (!kind) return <>{children}</>;
	return (
		<Views key={forum.id} name={kind.name} View={kind.View}>
			{children}
		</Views>
	);
});
