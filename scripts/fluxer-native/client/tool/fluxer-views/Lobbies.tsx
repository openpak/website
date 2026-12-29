// SPDX-License-Identifier: AGPL-3.0-or-later
import {GameControllerIcon, UsersThreeIcon, BroadcastIcon, ArmchairIcon} from '@phosphor-icons/react';
import {useState} from 'react';
import type {Channel} from '@app/features/channel/models/Channel';
import Messages from '@app/features/messaging/state/MessagingMessages';
import {lobbies, official, parseLobbies} from './community';
import styles from './Views.module.css';

// Called inside the observed guild view after its access and content gates.
export function lobbyDashboard(channel: Channel) {
	if (channel.id !== lobbies) return null;
	const feed = Messages.getMessages(channel.id);
	const post = feed.ready && !feed.hasMoreAfter ? feed.last() : undefined;
	if (!post || post.blocked || !official(post, post.author, channel.guildId ?? undefined, false, lobbies)) return null;
	const data = parseLobbies(post.content);
	return data ? <Lobbies data={data}/> : null;
}

export function Lobbies({data}: {data: NonNullable<ReturnType<typeof parseLobbies>>}) {
	const [query, search] = useState('');
	const [open, toggle] = useState(false);
	const games = data.games ?? [];
	const shown = games.filter(g => (!open || g.used < g.capacity) && g.title.toLowerCase().includes(query.trim().toLowerCase()));
	const occupied = games.reduce((sum,g) => sum + g.used, 0);
	const seats = games.reduce((sum,g) => sum + g.capacity, 0);
	return <section className={styles.body} aria-label="Public lobby dashboard">
		<div className={styles.lobbies}>
			<header><h2>Game lobbies</h2><small>{data.checked}</small></header>
			{data.unavailable ? <p role="status">Lobby data unavailable. Try again shortly.</p> : <>
				<div className={styles.metrics}>
					<div><GameControllerIcon/><b>{data.rooms}</b>Public rooms</div>
					<div><UsersThreeIcon/><b>{occupied}{data.more && '+'}</b>Seats taken</div>
					<div><ArmchairIcon/><b>{seats - occupied}{data.more && '+'}</b>Open seats</div>
					<div><BroadcastIcon/><b>{data.online}/{data.total}</b>Servers responding</div>
				</div>
				{data.online < data.total && <p>Some servers haven’t reported yet. More rooms may be available.</p>}
				{games.length > 0 && <div className={styles.controls}>
					<input type="search" aria-label="Find a game" placeholder="Find a game" value={query} onChange={e => search(e.target.value)}/>
					<button type="button" aria-pressed={open} onClick={() => toggle(!open)}>Open seats only</button>
				</div>}
				{!shown.length && <div className={styles.lobbyEmpty}>
					<GameControllerIcon weight="duotone" size={76}/>
					<strong>{games.length ? 'No matching games' : 'No occupied public rooms reported'}</strong>
					{games.length ? <button type="button" onClick={() => {search(''); toggle(false);}}>Clear filters</button>
						: <span>Start a public room in a supported game. This dashboard updates automatically.</span>}
				</div>}
				<div className={styles.lobbyGrid}>
					{shown.map(({title,count,used,capacity}, index) =>
						<article key={index}>
							<header><span>{count} {count === 1 ? 'room' : 'rooms'}</span><b>{used < capacity ? (capacity-used) + ' open' : 'Full'}</b></header>
							<strong>{title}</strong>
							<progress aria-label={title + ' seats occupied'} value={used} max={capacity}/>
							<span>{used} of {capacity} seats occupied</span>
						</article>)}
				</div>
				{data.more && <p>{data.more} more games omitted. Seat totals cover listed games only.</p>}
			</>}
		</div>
	</section>;
}
