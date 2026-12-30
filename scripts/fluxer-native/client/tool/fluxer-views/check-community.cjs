// SPDX-License-Identifier: AGPL-3.0-or-later
const assert = require('node:assert/strict');
const path = require('node:path');
const fs = require('node:fs');
const {stripTypeScriptTypes} = require('node:module');

(async () => {
	const root = path.resolve(process.argv[2]);
	const read = name => fs.readFileSync(path.join(root, name), 'utf8');
	const menu = read('fluxer_desktop/src/main/Menu.ts');
	assert.ok(menu.includes("openExternalDeduped('https://github.com/openpak/community-desktop')"));
	assert.doesNotMatch(menu, /github\.com\/fluxerapp/);
	assert.ok(read('fluxer_common/js/fluxer-instance-bootstrap/src/OfficialInstance.ts')
		.includes("OFFICIAL_FEEDBACK_URL = 'https://openpak.org/help'"));
	assert.ok(read('fluxer_app/src/features/app/config/I18nDisplayConstants.ts')
		.includes("SUPPORT_EMAIL = 'contact@openpak.org'"));
	const source = read('fluxer_app/src/features/openpak/community.ts');
	const {defaultPath, loginPath, official, updates} = await import(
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
