// SPDX-License-Identifier: AGPL-3.0-or-later
import {GameControllerIcon, UsersThreeIcon, BroadcastIcon, ArmchairIcon} from '@phosphor-icons/react';
import {useEffect, useState} from 'react';
import type {Channel} from '@app/features/channel/models/Channel';
import Users from '@app/features/user/state/Users';
import {http} from '@app/features/platform/transport/RestTransport';
import {guild} from './community';
import styles from './Views.module.css';

type Room = {title:string; private:boolean; players:number; capacity:number; friends:string[]};
type Snapshot = {online:number|null; checked:string; rooms:Room[]; responding:number; total:number};

export function lobbyDashboard(channel: Channel) {
	if (channel.id !== '1582521326030028819' || channel.guildId !== guild || !Users.currentUserId) return null;
	return <Lobbies key={Users.currentUserId}/>;
}

function Lobbies() {
	const [query, search] = useState('');
	const [open, toggle] = useState(false);
	const [friends, onlyFriends] = useState(false);
	const [publicOnly, onlyPublic] = useState(false);
	const [data, show] = useState<Snapshot>();
	const [error, fail] = useState(false);
	useEffect(() => {
		let timer: number | undefined;
		let request: AbortController | undefined;
		function stop() {
			window.clearTimeout(timer);
			request?.abort();
		}
		async function refresh() {
			request = new AbortController();
			const {signal} = request;
			try {
				const {body} = await http.post<Snapshot>('/users/@me/openpak/lobbies', {body:{}, signal});
				if (!body || !Array.isArray(body.rooms) || !body.total) throw Error();
				if (!signal.aborted) {show(body); fail(false);}
			} catch {
				if (!signal.aborted) {show(undefined); fail(true);}
			}
			if (!signal.aborted) timer = window.setTimeout(refresh, 15000);
		}
		function visibilityChanged() {
			stop();
			show(undefined);
			fail(false);
			if (!document.hidden) void refresh();
		}
		document.addEventListener('visibilitychange', visibilityChanged);
		visibilityChanged();
		return () => {
			document.removeEventListener('visibilitychange', visibilityChanged);
			stop();
		};
	}, []);
	const rooms = data?.rooms ?? [];
	const shown = rooms.filter(r => (!open || r.players < r.capacity) && (!friends || r.friends.length) && (!publicOnly || !r.private) &&
		r.title.toLowerCase().includes(query.trim().toLowerCase()));
	return <section className={styles.body} aria-label="Game sessions">
		<div className={styles.lobbies}>
			<header><h2>Game lobbies</h2>{data && <small>Checked {new Date(data.checked).toLocaleTimeString()}</small>}</header>
			{!data ? <p role="status">{error ? 'Sessions unavailable. Retrying shortly…' : 'Checking game sessions…'}</p> : <>
				<div className={styles.metrics}>
					<div><UsersThreeIcon/><b>{data.online ?? '—'}</b>Connected players</div>
					<div><GameControllerIcon/><b>{data.responding ? rooms.length : '—'}</b>Game sessions</div>
					<div><ArmchairIcon/><b>{data.responding ? rooms.reduce((sum,r) => sum+r.players,0) : '—'}</b>Seats taken</div>
					<div><BroadcastIcon/><b>{data.responding}/{data.total}</b>Servers responding</div>
				</div>
				{data.responding < data.total && <p>Some servers haven’t reported yet. More sessions may be available.</p>}
				<div className={styles.controls}>
					<input type="search" aria-label="Find a game" placeholder="Find a game" value={query} onChange={e => search(e.target.value)}/>
					<button type="button" aria-pressed={open} onClick={() => toggle(!open)}>Open seats only</button>
					<button type="button" aria-pressed={friends} onClick={() => onlyFriends(!friends)}>With friends</button>
					<button type="button" aria-pressed={publicOnly} onClick={() => onlyPublic(!publicOnly)}>Public only</button>
					{(query || open || friends || publicOnly) && <button type="button" onClick={() => {
						search(''); toggle(false); onlyFriends(false); onlyPublic(false);
					}}>Clear filters</button>}
				</div>
				{!shown.length && <div className={styles.lobbyEmpty}>
					<GameControllerIcon weight="duotone" size={76}/>
					<strong>{rooms.length ? 'No matching sessions' : data.responding ? 'No sessions reported' : 'Sessions unavailable'}</strong>
					{!rooms.length && <span>This dashboard updates automatically.</span>}
				</div>}
				<div className={styles.lobbyGrid}>
					{shown.map((r,index) =>
						<article key={JSON.stringify([r,index])}>
							<header><span>{r.private ? 'Private' : 'Public'}</span><b>{r.players < r.capacity ? (r.capacity-r.players) + ' open' : 'Full'}</b></header>
							<strong>{r.title}</strong>
							<progress aria-label={r.title + ' seats occupied'} value={r.players} max={r.capacity}/>
							<span>{r.players} of {r.capacity} players</span>
							{r.friends.length > 0 && <details><summary>Friends playing ({r.friends.length})</summary>
								{r.friends.map(name => <p key={name}>@{name}</p>)}</details>}
						</article>)}
				</div>
			</>}
		</div>
	</section>;
}
