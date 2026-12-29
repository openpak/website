// SPDX-License-Identifier: AGPL-3.0-or-later
import RuntimeConfig from '@app/features/app/state/RuntimeConfig';
import type { Channel } from '@app/features/channel/models/Channel';
import { canRequestForumPosts } from '@app/features/forum/state/ForumPosts';
import { ChannelTypes } from '@fluxer/constants/src/ChannelConstants';
import { observer } from 'mobx-react-lite';
import type { ReactNode } from 'react';
import { board } from './boards';
import { Views } from './Views';

export const BoardView = observer(({ forum, children }: { forum: Channel; children: ReactNode }) => {
	const kind = board(forum);
	const supported = forum.type === ChannelTypes.GUILD_FORUM ||
		(forum.type === ChannelTypes.GUILD_MEDIA && forum.id === kind?.original);
	if (
		!kind ||
		!supported ||
		!canRequestForumPosts(forum) ||
		new URL(RuntimeConfig.getSnapshot().apiEndpoint).origin !== 'https://community.openpak.org'
	) {
		return <>{children}</>;
	}
	return (
		<Views key={forum.id} name={kind.name} View={kind.View}>
			{children}
		</Views>
	);
});
