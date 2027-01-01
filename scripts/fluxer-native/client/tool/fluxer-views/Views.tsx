// SPDX-License-Identifier: AGPL-3.0-or-later
import { useRef, useEffect, useLayoutEffect, useState, type KeyboardEvent, type ReactNode } from 'react';

import {http} from '@app/features/platform/transport/RestTransport';
import { guides } from './guides';
import css from './Views.module.css';

type Game = {
	id: number;
	name: string;
	status: string;
	console: string;
	art_url?: string;
	title_id?: string;
	title_ids?: string[];
	features?: { supported: boolean; label: string }[];
};
type Count = { namespace: string; title_id: string; players: number };
type Event = { id: string; start: string; end: string; game: string; title: string; detail?: string };
const host = 'https://openpak.org';

function useFeed<T>(path: string, key: string, interval: number, maxAge?: number) {
	const [rows, setRows] = useState<T[]>();
	const [failed, setFailed] = useState(false);
	const [attempt, retry] = useState(0);
	useEffect(() => {
		const controller = new AbortController();
		const { signal } = controller;
		let timer: number;
		let expiry: number;
		async function refresh() {
			try {
				const response = await fetch(host + path, {
					credentials: 'omit',
					referrerPolicy: 'no-referrer',
					signal: AbortSignal.any([signal, AbortSignal.timeout(15000)]),
				});
				if (!response.ok) throw Error();
				const body = await response.json();
				const data = body[key];
				if (!Array.isArray(data)) throw Error();
				if (!signal.aborted) {
					if (maxAge !== undefined) {
						const checked = typeof body.checked === 'string' ? Date.parse(body.checked) : NaN;
						const remaining = checked + maxAge - Date.now();
						if (!Number.isFinite(remaining) || remaining <= 0 || remaining > maxAge + 60000) throw Error();
						window.clearTimeout(expiry);
						expiry = window.setTimeout(() => setFailed(true), Math.min(remaining, maxAge));
					}
					setRows(data);
					setFailed(false);
				}
			} catch {
				if (!signal.aborted) setFailed(true);
			}
			if (!signal.aborted) timer = window.setTimeout(refresh, interval);
		}
		void refresh();
		return () => {
			controller.abort();
			window.clearTimeout(timer);
			window.clearTimeout(expiry);
		};
	}, [path, key, interval, attempt, maxAge]);
	return { rows, failed, reload: () => retry((x) => x + 1) };
}

function isCover(path?: string): path is string {
	return !!path && /^\/(?:static\/art\/titles\/[\w.-]+|titles\/icon\/[a-f0-9]+)(?:\?v=\w+)?$/i.test(path);
}

function Courses({game}: {game: Game}) {
	const [query, setQuery] = useState('');
	const edition = game.id === 10 && game.console === 'Switch' ? 'smm2'
		: game.id === 1014 && game.console === 'Wii U' ? 'smm1' : null;
	if (!edition) return null;
	const url = new URL('https://maker.openpak.org/browse');
	url.searchParams.set('game', edition);
	if (query.trim()) url.searchParams.set('q', query.trim());
	return (
		<div className={css.controls}>
			<input type="search" maxLength={100} value={query} aria-label="Course, maker, tag or ID"
				placeholder="Course, maker, tag or ID" onChange={(e) => setQuery(e.target.value)} />
			<a href={url.href} target="_blank" rel="noopener noreferrer">
				{query.trim() ? 'Search OpenMaker' : 'Browse OpenMaker'}
			</a>
			{edition === 'smm1' && (
				<a href="https://maker.openpak.org/history" target="_blank" rel="noopener noreferrer">
					Course history (browse only)
				</a>
			)}
		</div>
	);
}

export function Games() {
	const dialog = useRef<HTMLDialogElement>(null);
	const [selected, select] = useState<Game>();
	const catalogue = useFeed<Game>('/api/v1/titles', 'titles', 300000);
	const status = useFeed<Count>('/api/v1/status', 'titles', 60000);
	const [query, search] = useState('');
	const [platform, filter] = useState('');
	const [active, toggle] = useState(false);
	const counts = new Map(
		(status.failed ? [] : (status.rows ?? [])).map((x) => [
			x.namespace + ':' + x.title_id.toLowerCase(),
			x.players,
		]),
	);
	const games = (catalogue.rows ?? [])
		.filter((g) => ['live', 'beta'].includes(g.status))
		.map((g) => {
			const prefix = g.console.toLowerCase().replaceAll(' ', '') + ':';
			const ids = new Set([g.title_id ?? '', ...(g.title_ids ?? [])].map((x) => prefix + x.toLowerCase()));
			const known = [...ids].filter((k) => counts.has(k));
			return { ...g, players: known.length ? known.reduce((n, k) => n + counts.get(k)!, 0) : null };
		});
	const visible = games
		.filter(
			(g) =>
				(!platform || platform === g.console) &&
				(!active || g.players) &&
				g.name.toLowerCase().includes(query.trim().toLowerCase()),
		)
		.sort((a, b) => (b.players ?? 0) - (a.players ?? 0) || a.name.localeCompare(b.name));
	return (
		<>
			<div className={css.controls}>
				<input
					type="search"
					aria-label="Search games"
					placeholder="Search games"
					value={query}
					onChange={(e) => search(e.target.value)}
				/>
				<select aria-label="Console" value={platform} onChange={(e) => filter(e.target.value)}>
					<option value="">All consoles</option>
					{[...new Set(games.map((g) => g.console))].map((x) => (
						<option key={x}>{x}</option>
					))}
				</select>
				<button aria-pressed={active} onClick={() => toggle(!active)}>
					Playing now
				</button>
			</div>
			{catalogue.failed && <button onClick={catalogue.reload}>Catalogue unavailable · Retry</button>}
			{status.failed && <button onClick={status.reload}>Player counts unavailable · Retry</button>}
			{!catalogue.rows && !catalogue.failed && 'Loading games…'}
			{catalogue.rows && !visible.length && 'No games match these filters.'}
			<div className={css.cards}>
				{visible.map((g) => {
					const art = isCover(g.art_url);
					const features = g.features?.filter((f) => f.supported) ?? [];
					return (
						<article key={g.id}>
							<div className={css.cover}>
								{g.name.slice(0, 1)}
								{art && (
									<img
										loading="lazy"
										alt=""
										referrerPolicy="no-referrer"
										src={host + g.art_url}
										onError={(e) => (e.currentTarget.hidden = true)}
									/>
								)}
							</div>
							<small>
								{g.console} · {g.status === 'live' ? 'Live' : 'Beta'}
							</small>
							<h3>{g.name}</h3>
							<strong>{(g.players ?? 0) + ' playing'}</strong>
							<button
								aria-label={'Details for ' + g.name}
								onClick={() => {
									select(g);
									dialog.current?.showModal();
								}}
							>
								{features.length
									? features.length + ' supported ' + (features.length === 1 ? 'feature' : 'features')
									: 'Game details'}{' '}
								→
							</button>
						</article>
					);
				})}
			</div>
			<dialog ref={dialog} className={css.details} aria-label="Game details" onClose={() => select(undefined)}>
				<form method="dialog">
					<button>Close</button>
				</form>
				{selected && (
					<>
						<small>
							{selected.console} · {selected.status === 'live' ? 'Live' : 'Beta'}
						</small>
						<h3>{selected.name}</h3>
						<Courses key={selected.id} game={selected} />
						{selected.features
							?.filter((f) => f.supported)
							.map((f) => (
								<p key={f.label}>{f.label}</p>
							))}
					</>
				)}
			</dialog>
		</>
	);
}

function midnight(d: Date, offset = 0) {
	return new Date(d.getFullYear(), d.getMonth(), d.getDate() + offset);
}
function month(d: Date, offset = 0) {
	return new Date(d.getFullYear(), d.getMonth() + offset, 1);
}
function occurs(event: Event, day: Date) {
	return Date.parse(event.start) < +midnight(day, 1) && Date.parse(event.end) > +day;
}
const dateLabel = new Intl.DateTimeFormat(undefined, { dateStyle: 'full' });
const time = new Intl.DateTimeFormat(undefined, { hour: 'numeric', minute: '2-digit' });
const eventDate = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' });

function calendarText(value: string) {
	return value.replace(/[\u0000-\u001f\u007f]+/g, ' ').replace(/[\\;,]/g, '\\$&');
}

// Fold at UTF-8 character boundaries, counting the continuation space.
function foldCalendarLine(line: string) {
	const encoder = new TextEncoder();
	let length = 0;
	let result = '';
	for (const character of line) {
		const bytes = encoder.encode(character).length;
		if (length + bytes > 75) {
			result += '\r\n ';
			length = 1;
		}
		result += character;
		length += bytes;
	}
	return result;
}

function downloadEvent(event: Event, remind: boolean) {
	const now = new Date();
	if (Date.parse(event.end) <= +now) return;
	const utc = (date: Date) => date.toISOString().slice(0, 19).replace(/[-:]/g, '') + 'Z';
	const lines = [
		'BEGIN:VCALENDAR',
		'VERSION:2.0',
		'PRODID:-//OpenPak//Community//EN',
		'BEGIN:VEVENT',
		'UID:' + calendarText(event.id) + '@community.openpak.org',
		'DTSTAMP:' + utc(now),
		'DTSTART:' + utc(new Date(event.start)),
		'DTEND:' + utc(new Date(event.end)),
		'SUMMARY:' + calendarText(event.title),
		'DESCRIPTION:OpenPak Community · ' + calendarText(event.game),
	];
	if (remind && Date.parse(event.start) > +now + 15 * 60000) {
		lines.push('BEGIN:VALARM', 'ACTION:DISPLAY', 'TRIGGER:-PT15M', 'DESCRIPTION:OpenPak event', 'END:VALARM');
	}
	lines.push('END:VEVENT', 'END:VCALENDAR', '');
	const file = new Blob([lines.map(foldCalendarLine).join('\r\n')], {type: 'text/calendar;charset=utf-8'});
	const link = document.createElement('a');
	link.download = 'openpak-event.ics';
	link.href = URL.createObjectURL(file);
	link.click();
	window.setTimeout(() => URL.revokeObjectURL(link.href), 60000);
}

// Pakka namespaces cups by edition. Cup numbers alone are ambiguous.
// Only route validated public event IDs. Never forward the event description.
const verseGames = {
	mk8: ['15978639002408142580', 'Mario Kart 8'],
	mk8d: ['11174369897908572408', 'Mario Kart 8 Deluxe'],
	s3: ['16400792646994346638', 'Splatoon 3'],
} as const;

function VerseDraft({kind, id, end}: {kind: keyof typeof verseGames; id: string; end: string}) {
	const [review, setReview] = useState(false);
	if (!/^[1-9][0-9]{0,9}$/.test(id) || Number(id) > 0xffffffff) return null;
	const [community, game] = verseGames[kind];
	const href = 'https://verse.openpak.org/new?' + new URLSearchParams({community, event: kind + '-' + id});
	return <div>
		<button aria-expanded={review} onClick={() => setReview(!review)}>Share to OpenVerse</button>
		{review && <div>
			<p>Public · {game}</p>
			<p>Review the event link and write a new post. Chat and room details stay here.</p>
			<a href={href} target="_blank" rel="noopener noreferrer"
				onClick={e => { if (!(Date.parse(end) > Date.now())) e.preventDefault(); }}>Open composer</a>
		</div>}
	</div>;
}

type Squad = {id: string; host: string; hosting: boolean; mode: string; count: number; capacity: number; members?: string[]};
type SquadList = {rooms: Squad[]; modes: string[]; end: number};

function RotationSquads({event}: {event: Event}) {
	const [data, show] = useState<SquadList>();
	const [busy, wait] = useState(false);
	const [error, fail] = useState('');
	const [capacity, size] = useState(4);
	const [ended, expire] = useState(false);
	const end = Date.parse(event.end);
	useEffect(() => {
		const timer = setTimeout(() => expire(true), Math.max(0, end - Date.now()));
		return () => clearTimeout(timer);
	}, [end]);
	if (ended || !(end > Date.now())) return null;
	const mine = data?.rooms.find(r => r.members);
	async function act(action: 'list' | 'join' | 'create' | 'leave', extra = {}) {
		if (busy || Date.now() >= end) return;
		wait(true);
		fail('');
		try {
			const {body} = await http.post<SquadList>('/users/@me/openpak/squads', {
				body: {slot: event.id, action, ...extra},
			});
			if (action === 'leave') show(undefined);
			else if (body && body.end === end && Array.isArray(body.rooms) && Array.isArray(body.modes)) show(body);
			else throw Error();
		} catch {
			show(undefined);
			fail('Couldn’t update squads. Check availability again.');
		} finally {
			wait(false);
		}
	}
	return <section className={css.squads} aria-label="Rotation squads" aria-busy={busy}>
		<button disabled={busy} onClick={() => act('list')}>{data ? 'Refresh squads' : 'Find a squad'}</button>
		{error && <p role="alert">{error}</p>}
		{data && <>
			<p>Hosts are visible to Community members. Joining shares your name with the squad until you leave or this rotation ends. Start the game separately.</p>
			{!data.rooms.length && <p>No squads yet.</p>}
			{data.rooms.filter(r => !mine || r === mine).map(r => <div key={r.id}>
				<strong>{r.mode === 'regular' ? 'Regular Battle' : 'Anarchy (Open)'} · {r.count}/{r.capacity}</strong>
				<p>Host · {r.host}</p>
				{r.members ? <>
					<p>Players · {r.members.join(', ')}</p>
					<button disabled={busy} onClick={() => act('leave', {room:r.id})}>{r.hosting ? 'Close squad' : 'Leave squad'}</button>
				</> : <button disabled={busy || r.count >= r.capacity} onClick={() => act('join', {room:r.id})}>
					{r.count >= r.capacity ? 'Squad full' : 'Join squad'}
				</button>}
			</div>)}
			{!mine && data.modes.length > 0 && <>
				<label>Squad size <select value={capacity} disabled={busy} onChange={e => size(Number(e.target.value))}>
					{[2,3,4].map(n => <option key={n}>{n}</option>)}
				</select></label>
				{data.modes.map(mode => <button key={mode} disabled={busy} onClick={() => act('create',{mode,capacity})}>
					Host {mode === 'regular' ? 'Regular Battle' : 'Anarchy (Open)'}
				</button>)}
			</>}
		</>}
	</section>;
}

function EventSource({event}: {event: Event}) {
	const [feedback, show] = useState('');
	const expired = () => !(Date.parse(event.end) > Date.now());
	if (expired()) return null;
	if (event.game === 'Splatoon 3' && event.id === 's3/' + Math.floor(Date.parse(event.start) / 1000)) {
		return <><a href="https://splat.openpak.org/splatoon3" target="_blank" rel="noopener noreferrer"
			onClick={e => { if (expired()) e.preventDefault(); }}>View OpenSplat schedule</a>
			<RotationSquads event={event} />
			<VerseDraft kind="s3" id={event.id.slice(3)} end={event.end} /></>;
	}
	const edition = event.game === 'Mario Kart 8 · Wii U' ? 'Wii U' :
		event.game === 'Mario Kart 8 Deluxe · Switch' ? 'Switch' : null;
	if (!edition || !event.id.startsWith(event.game + '/')) return null;
	const id = event.id.slice(event.game.length + 1);
	if (!/^[1-9][0-9]{0,9}$/.test(id) || Number(id) > 0xffffffff) return null;
	const url = 'https://kart.openpak.org' + (edition === 'Switch' ? '/mk8d' : '') + '/tournaments/' + id;
	const code = /^Tournament code ([0-9]{12})(?:\n|$)/.exec(event.detail ?? '')?.[1];
	async function copy() {
		if (!code || expired()) return;
		try {
			await navigator.clipboard.writeText(code);
			show(edition + ' code copied');
		} catch {
			show('Copy the code manually · ' + code);
		}
	}
	return (
		<div className={css.controls}>
			<a href={url} target="_blank" rel="noopener noreferrer"
				onClick={e => { if (expired()) e.preventDefault(); }}>View {edition} cup on OpenKart</a>
			{code && <button onClick={copy}>Copy {edition} code</button>}
			<VerseDraft kind={edition === 'Switch' ? 'mk8d' : 'mk8'} id={id} end={event.end} />
			<span role="status">{feedback}</span>
		</div>
	);
}

function eventGame(event: Event, games: Game[]) {
	const [name, platform] = event.game.split(' · ');
	const matches = games.filter(g => g.name === name && (!platform || g.console === platform));
	return matches.length === 1 ? matches[0] : undefined;
}

function EventDetails({event, games, stale}: {event: Event; games: Game[]; stale: boolean}) {
	const [remind, setRemind] = useState(false);
	const game = eventGame(event, games);
	const now = Date.now();
	const canRemind = Date.parse(event.start) > now + 15 * 60000;
	return (
		<details className={css.eventDetails}>
			<summary>
				<small>{event.game}</small>
				<strong>{event.title}</strong>
				<span>{time.format(new Date(event.start))} · Event details</span>
			</summary>
			<div data-event-description>{event.detail?.split('\n').map((line, index) => line && <p key={index}>{line}</p>)}</div>
			{game && isCover(game.art_url) && (
				<img key={game.art_url} loading="lazy" src={host + game.art_url} alt={game.name}
					referrerPolicy="no-referrer" onError={e => (e.currentTarget.hidden = true)} />
			)}
			{game && <p>{game.console}</p>}
			<p>Starts · <time dateTime={event.start}>{eventDate.format(new Date(event.start))}</time></p>
			<p>Ends · <time dateTime={event.end}>{eventDate.format(new Date(event.end))}</time></p>
			<small>Local time</small>
			{Date.parse(event.end) <= now ? <p>Event ended</p> : stale ? <p>Refresh the schedule before saving.</p> : (
				<>
					<EventSource key={JSON.stringify([event.id, event.detail])} event={event} />
					{canRemind && (
						<label>
							<input type="checkbox" checked={remind} onChange={e => setRemind(e.target.checked)} />
							Remind me 15 minutes before
						</label>
					)}
					<button onClick={() => downloadEvent(event, remind)}>Download calendar file</button>
					<p>Open the file in your calendar app. Saved events won’t update if the schedule changes.</p>
				</>
			)}
		</details>
	);
}

function ScheduleSubscription({game}: {game: string}) {
	const [remind, setRemind] = useState(false);
	const [feedback, setFeedback] = useState('');
	const params = new URLSearchParams();
	if (game) params.set('game', game);
	if (remind) params.set('reminder', '15');
	const link = host + '/calendar.ics' + (params.toString() ? '?' + params.toString() : '');
	const field = useRef<HTMLInputElement>(null);
	async function copy() {
		try {
			await navigator.clipboard.writeText(link);
			if (field.current?.value === link) setFeedback('Link copied');
		} catch {
			if (field.current?.value !== link) return;
			field.current.select();
			setFeedback('Copy the selected link manually.');
		}
	}
	return (
		<details className={css.subscription} onToggle={() => setFeedback('')}>
			<summary>Subscribe to {game || 'all games'}</summary>
			<p>Paste this link into Subscribe by URL in your calendar app. Changes appear when your app refreshes.</p>
			<div className={css.controls}>
				<label>
					<input type="checkbox" checked={remind} onChange={(e) => {
						setRemind(e.target.checked);
						setFeedback('');
					}} /> 15-minute reminders
				</label>
				<input ref={field} readOnly aria-label="Subscription URL" value={link} onFocus={(e) => e.target.select()} />
				<button onClick={copy}>Copy link</button>
				<span role="status">{feedback}</span>
			</div>
		</details>
	);
}

export function Calendar() {
	const catalogue = useFeed<Game>('/api/v1/titles', 'titles', 300000);
	const feed = useFeed<Event>('/static/announce/community/calendar.json', 'events', 300000, 15 * 60 * 1000);
	const today = midnight(new Date());
	const [selected, select] = useState(today);
	const [daily, openDay] = useState(false);
	const dateButton = useRef<HTMLButtonElement>(null);
	const dayHeading = useRef<HTMLHeadingElement>(null);
	const focusRequested = useRef(false);
	useLayoutEffect(() => {
		if (!focusRequested.current) return;
		focusRequested.current = false;
		(daily ? dayHeading.current : dateButton.current)?.focus();
	}, [selected, daily]);
	function chooseDay(day: Date, details = true) {
		focusRequested.current = true;
		select(day);
		openDay(details);
	}
	function navigate(event: KeyboardEvent<HTMLButtonElement>, day: Date) {
		if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
		const weekday = (day.getDay() + 6) % 7;
		let target: Date;
		switch (event.key) {
			case 'ArrowLeft': target = midnight(day, -1); break;
			case 'ArrowRight': target = midnight(day, 1); break;
			case 'ArrowUp': target = midnight(day, -7); break;
			case 'ArrowDown': target = midnight(day, 7); break;
			case 'Home': target = midnight(day, -weekday); break;
			case 'End': target = midnight(day, 6 - weekday); break;
			case 'PageUp':
			case 'PageDown': {
				const first = month(day, event.key === 'PageUp' ? -1 : 1);
				const last = midnight(month(first, 1), -1);
				target = midnight(first, Math.min(day.getDate(), last.getDate()) - 1);
				break;
			}
			default: return;
		}
		event.preventDefault();
		event.stopPropagation();
		chooseDay(target, false);
	}
	const [game, filter] = useState('');
	const events = (feed.rows ?? [])
		.filter((e) => (!game || game === e.game) && Date.parse(e.start) < Date.parse(e.end))
		.sort((a, b) => Date.parse(a.start) - Date.parse(b.start));
	const first = month(selected);
	const start = midnight(first, -((first.getDay() + 6) % 7));
	const agenda = events.filter((e) => occurs(e, selected));
	const next = events.find((e) => Date.parse(e.start) >= +midnight(selected, 1));
	return (
		<>
			<div className={css.controls}>
				<button aria-label="Previous month" onClick={() => {openDay(false); select(month(selected, -1));}}>
					‹
				</button>
				<h3>{first.toLocaleString(undefined, { month: 'long', year: 'numeric' })}</h3>
				<button aria-label="Next month" onClick={() => {openDay(false); select(month(selected, 1));}}>
					›
				</button>
				<button onClick={() => chooseDay(today)}>Today</button>
				<a href="https://kart.openpak.org/cups" target="_blank" rel="noopener noreferrer">Cup results</a>
				<select aria-label="Game" onChange={(e) => filter(e.target.value)} value={game}>
					<option value="">All games</option>
					{[...new Set([...(feed.rows ?? []).map(e => e.game), game])].filter(Boolean).map((x) => (
						<option key={x}>{x}</option>
					))}
				</select>
			</div>
			<ScheduleSubscription key={game} game={game} />
			{feed.failed && <button onClick={feed.reload}>Schedule unavailable or out of date · Retry</button>}
			<div className={css.calendar}>
				{!daily ? <div className={css.grid}>
					{Array.from({ length: 7 }, (_, i) => (
						<small key={i}>{midnight(start, i).toLocaleString(undefined, { weekday: 'short' })}</small>
					))}
					{Array.from({ length: 42 }, (_, i) => {
						const day = midnight(start, i);
						const items = events.filter((e) => occurs(e, day));
						return (
							<button
								key={i}
								aria-label={`${dateLabel.format(day)}, ${items.length} ${items.length === 1 ? 'event' : 'events'}`}
								data-has-events={items.length > 0}
								ref={+day === +selected ? dateButton : undefined}
								tabIndex={+day === +selected ? 0 : -1}
								onKeyDown={event => navigate(event, day)}
								aria-pressed={+day === +selected}
								aria-current={+day === +today ? 'date' : undefined}
								data-outside={day.getMonth() !== first.getMonth()}
								onClick={() => chooseDay(day)}
							>
								{day.getDate()}
								{items.slice(0, 2).map(event => {
									const art = eventGame(event, catalogue.rows ?? [])?.art_url;
									return <span key={event.id} title={event.game + ' · ' + event.title}>
										{isCover(art) ? <img alt="" src={host+art} referrerPolicy="no-referrer"
											onError={e => {e.currentTarget.hidden = true;}}/> : <b>{event.game.slice(0,1)}</b>}
										<em>{event.title}</em>
									</span>;
								})}
								{items.length > 2 && <small>+{items.length-2}</small>}
							</button>
						);
					})}
				</div> : <aside key={+selected}>
					<button onClick={() => chooseDay(selected, false)}>← Back to month</button>
					<h3 ref={dayHeading} tabIndex={-1}>{dateLabel.format(selected)}</h3>
					{!feed.rows && !feed.failed && 'Loading events…'}
					{feed.rows && !agenda.length && <p>No events on this day.</p>}
					{agenda.map((e) => (
						<article key={e.id}>
							<EventDetails key={+selected} event={e} games={catalogue.rows ?? []} stale={feed.failed} />
						</article>
					))}
					{next && <button onClick={() => chooseDay(midnight(new Date(next.start)))}>Next event →</button>}
				</aside>}
			</div>
		</>
	);
}

export function Views({
	name,
	View,
	children,
}: {
	name: string;
	View: () => ReactNode;
	children: ReactNode;
}) {
	const [posts, toggle] = useState(false);

	return (
		<>
			<div className={css.tabs}>
				<button aria-pressed={!posts} onClick={() => toggle(false)}>
					{name}
				</button>
				<button aria-pressed={posts} onClick={() => toggle(true)}>
					Discussions
				</button>
			</div>
			{posts ? (
				children
			) : (
				<section className={css.body}>
					<View />
				</section>
			)}
		</>
	);
}

const languages = {
	en: 'English', es: 'Español', pt: 'Português', fr: 'Français', de: 'Deutsch',
	it: 'Italiano', ja: '日本語', ko: '한국어', pl: 'Polski', nl: 'Nederlands',
};
type Language = keyof typeof languages;

export function HelpVideos() {
	const [language, choose] = useState<Language>(() => {
		const preferred = navigator.language.toLowerCase().split('-')[0];
		return preferred && Object.hasOwn(languages, preferred) ? preferred as Language : 'en';
	});
	const [term, search] = useState('');
	const query = term.trim().toLocaleLowerCase(language);
	const matches = Object.entries(guides).filter(([, titles]) =>
		titles[language].toLocaleLowerCase(language).includes(query),
	);
	return (
		<>
			<div className={css.controls}>
				<strong>Guides by Pakka</strong>
				<select aria-label="Video language" value={language} onChange={(e) => {
					choose(e.target.value as Language);
					search('');
				}}>
					{Object.entries(languages).map(([code, label]) => (
						<option key={code} value={code} lang={code}>{label}</option>
					))}
				</select>
				<input type="search" aria-label="Search guides" placeholder="Search guides"
					value={term} onChange={(e) => search(e.target.value)} />
			</div>
			{!matches.length && <p role="status">No matching guides.</p>}
			<div className={css.guides} lang={language}>
				{matches.map(([slug, titles]) => (
					<a key={slug} href={host + '/media/guides/videos/' + language + '/' + slug + '.mp4'}
						target="_blank" rel="noopener noreferrer" hrefLang={language}>
						<span aria-hidden="true">▶</span>{titles[language]}
					</a>
				))}
			</div>
		</>
	);
}
