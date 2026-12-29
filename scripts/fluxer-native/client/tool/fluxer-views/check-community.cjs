// SPDX-License-Identifier: AGPL-3.0-or-later
const assert = require('node:assert/strict');
const path = require('node:path');
const fs = require('node:fs');
const {stripTypeScriptTypes} = require('node:module');

(async () => {
	const root = path.resolve(process.argv[2]);
	const read = name => fs.readFileSync(path.join(root, name), 'utf8');
	const source = read('fluxer_app/src/features/openpak/community.ts');
	const {defaultPath, loginPath, official, updates, parseLobbies, lobbies} = await import(
		'data:text/javascript,' + encodeURIComponent(stripTypeScriptTypes(source))
	);
	const guild = '1582520607717720065';
	const landing = '/channels/' + guild + '/' + updates;
	for (const suffix of ['', '?handoff=1', '#section']) {
		const url = new URL('https://community.openpak.org/app' + suffix);
		assert.equal(defaultPath(url, false, '/login', () => '/home'),
			suffix ? '/login' : '/login?redirect_to=' + encodeURIComponent(landing));
		assert.equal(defaultPath(url, true, '/login', () => '/home'), suffix ? '/home' : landing);
	}
	for (const value of [undefined, '/channels/@me/0', '/channels/@me/123?x', '//host', landing])
		assert.equal(loginPath(value), '/login');
	assert.equal(loginPath('/channels/@me/123'), '/login?redirect_to=%2Fchannels%2F%40me%2F123');
	const user = {id: '1582532041214263297', bot: true};
	const message = {channelId: updates, type: 0, state: 'SENT', author: user};
	assert.equal(official(message, user, guild, false), true);
	assert.equal(official(message, user, guild, false, lobbies), false);
	assert.equal(official({...message, channelId:lobbies}, user, guild, false, lobbies), true);
	const snapshot = body => parseLobbies('## Game lobbies\n' + body + '\n\nChecked 29 Dec 2026 · 18:01 UTC');
	const empty = 'No occupied public rooms reported  ·  38/38 servers responding\n';
	assert.equal(snapshot(empty).rooms, 0);
	assert.ok(snapshot('Lobby data unavailable. Try again shortly.').unavailable);
	const partial = '3 public rooms  ·  2/3 servers responding\n\n**Kart**\n2 rooms  ·  5/8 seats occupied';
	assert.equal(snapshot(partial), undefined);
	assert.equal(snapshot(partial + '\n… and 1 more').more, '1');
	const full = partial + '\n**Race**\n1 room  ·  2/2 seats occupied';
	assert.deepEqual(snapshot(full).games[0], {title:'Kart', count:2, used:5, capacity:8});
	assert.equal(snapshot(full.replace('5/8', '9/8')), undefined);
	assert.equal(snapshot(empty + 'new format'), undefined);
	for (const changed of [{author: {...user, id: '1'}}, {author: {...user, bot: false}},
		{author: {...user, system: true}}, {webhookId: '1'}, {channelId: '1'}, {state: 'PENDING'},
		{type: 19}, {isCrosspostCopy: true}, {messageReference: {}}, {messageSnapshots: [{}]}])
		assert.equal(official({...message, ...changed}, user, guild, false), false);
	for (const other of [{id: '1'}, {bot: false}, {system: true}])
		assert.equal(official(message, {...user, ...other}, guild, false), false);
	assert.equal(official(message, user, '1', false), false);
	assert.equal(official(message, user, guild, true), false);
	assert.match(read('fluxer_common/js/fluxer-constants/src/SsoConstants.ts'),
		/SSO_MOBILE_CALLBACK_URI = 'org\.openpak\.community:\/\/auth\/sso\/callback'/);
	assert.match(read('fluxer_desktop/src/main/IpcHandlers.ts'), /returnUri: \(\) => null,/);
	console.log('PASS landing, private return path, publisher exclusions and login targets');
})().catch(error => { console.error(error); process.exitCode = 1; });
