// SPDX-License-Identifier: AGPL-3.0-or-later
import {http} from '@app/features/platform/transport/RestTransport';
import {useEffect, useState} from 'react';

const guides = [
	['Console setup', 'https://docs.openpak.org/players/'],
	['OpenPak terms', 'https://openpak.org/terms'],
	['Service status', 'https://status.openpak.org/'],
	['Ask the team for help', 'https://openpak.org/help'],
];

async function request(action: 'read' | 'dismiss') {
	const {body} = await http.post<{welcome: boolean}>('/users/@me/openpak/welcome', {body: {action}});
	return body.welcome;
}

export function Welcome() {
	const [visible, show] = useState(false);
	const [busy, saving] = useState(false);
	const [failed, retry] = useState(false);
	useEffect(() => {
		let active = true;
		request('read').then(value => {
			if (active && value === true) show(true);
		}).catch(() => {});
		return () => {active = false;};
	}, []);
	if (!visible) return null;
	async function dismiss() {
		saving(true);
		try {
			if (await request('dismiss') === false) show(false);
			else retry(true);
		} catch {
			retry(true);
		} finally {
			saving(false);
		}
	}
	return (
		<aside data-openpak-welcome="" aria-label="Welcome to OpenPak" style={{
			padding: '12px 16px', background: 'var(--background-secondary)', color: 'var(--text-primary)',
			maxHeight: '35dvh', overflowY: 'auto', lineHeight: 1.5, fontSize: 14,
		}}>
			<strong>Welcome to OpenPak! I’m Pakka.</strong>
			<p>Keep it friendly. No harassment or spam. Keep personal details and sign-in codes private.</p>
			<div style={{display: 'flex', alignItems: 'center', flexWrap: 'wrap', gap: '6px 16px'}}>
				{guides.map(([label, url]) => (
					<a key={url} href={url} target="_blank" rel="noopener noreferrer" style={{textDecoration: 'underline'}}>{label}</a>
				))}
				<button type="button" disabled={busy} onClick={dismiss} style={{
					padding: '5px 12px', borderRadius: 6, color: 'inherit', border: '1px solid currentColor', cursor: 'pointer',
				}}>Got it</button>
				{failed && <span role="alert">Couldn’t save. Try again.</span>}
			</div>
		</aside>
	);
}
