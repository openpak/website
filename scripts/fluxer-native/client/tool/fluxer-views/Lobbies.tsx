// SPDX-License-Identifier: AGPL-3.0-or-later
import type {parseLobbies} from './community';
import styles from './Views.module.css';

export function Lobbies({data}: {data: NonNullable<ReturnType<typeof parseLobbies>>}) {
	return <section className={styles.lobbies} aria-label="Game lobbies">
		<header><strong>Game lobbies</strong><small>Pakka · {data.checked}</small></header>
		{data.unavailable ? <p>Lobby data unavailable. Try again shortly.</p> : <>
			<header><b>{data.rooms} public {data.rooms === 1 ? 'room' : 'rooms'}</b>
				<span>{data.online}/{data.total} servers responding</span></header>
			{data.online < data.total && <p>Some servers are offline. There may be more rooms.</p>}
			{!data.rooms && <p>No occupied public rooms reported. Check back soon.</p>}
			<div className={styles.lobbyGrid}>
				{data.games.map(({title,count,used,capacity}, index) =>
					<article key={index}>
						<strong>{title}</strong>
						<progress aria-label={title + ' seats occupied'} value={used} max={capacity}/>
						<header><span>{count} {count === 1 ? 'room' : 'rooms'}</span><span>{used}/{capacity} seats occupied</span></header>
					</article>)}
			</div>
			{data.more && <p>… and {data.more} more games</p>}
		</>}
	</section>;
}
