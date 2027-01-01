// SPDX-License-Identifier: AGPL-3.0-or-later
// Exercise the patched Fluxer create path without creating live channels.
const assert = require('node:assert/strict');
const path = require('node:path');
const esbuild = require('esbuild');

const app = path.resolve(process.argv[2], 'fluxer_app');
const guild = '1582520607717720065';
const calls = [];
const mocks = {
	ChannelCommands: {create: async (id, body) => { calls.push({id, body}); return body; }},
	NavigationCommands: {selectChannel() {}},
	ModalCommands: {pop() {}},
	ThreadGuilds: {isActive: id => id === guild},
	ForumChannelTypeOptions: {},
	macro: {msg: value => value},
	Views: {Games() {}, Calendar() {}, HelpVideos() {}},
	react: {},
};
const result = esbuild.buildSync({
	stdin: {contents: `
		export * from './src/features/channel/utils/ChannelCreateModalUtils';
		export * from './src/features/openpak/boards';
		export * from './src/features/openpak/instance';
		export {parseInstanceDiscoveryDocument, fetchInstanceDiscovery, buildInstanceDiscoveryCandidates} from '@fluxer/instance_bootstrap/src/Discovery';
		export {projectClientRuntimeDiscovery} from '@fluxer/instance_bootstrap/src/ClientRuntimeDiscovery';
		export {ChannelTypes} from '@fluxer/constants/src/ChannelConstants';
	`, resolveDir: app},
	alias: {'@app': path.join(app, 'src'),
		'@fluxer/schema': path.join(app, 'node_modules/@fluxer/schema'),
		'@fluxer/instance_bootstrap': path.resolve(app, '../fluxer_common/js/fluxer-instance-bootstrap')},
	nodePaths: [path.join(app, 'node_modules')],
	external: ['@lingui/core/macro', '@phosphor-icons/react', './Views',
		...['channel/commands/ChannelCommands', 'navigation/commands/NavigationCommands',
			'ui/commands/ModalCommands', 'threads/state/ThreadGuilds', 'forum/utils/ForumChannelTypeOptions']
			.map(name => path.join(app, 'src/features', name))],
	platform: 'node', bundle: true, write: false,
});
const api = {};
new Function('module', 'require', result.outputFiles[0].text)(api, name => {
	const mock = mocks[path.basename(name)];
	if (mock) return mock;
	return require(name);
});
async function check() {
	const {options, board, createChannel, buildPrivateChannelOverwrites, ChannelTypes, checkInput, checkInstance} = api.exports;
	const items = options(guild, true);
	assert.deepEqual(items.map(item => item.name), ['Calendar', 'Games', 'Help videos']);
	assert.deepEqual(options('other', true), []);
	assert.deepEqual(options(guild, false), []);
	const access = buildPrivateChannelOverwrites(guild, ChannelTypes.GUILD_FORUM, [{id: '123', type: 1}]);
	for (const item of items) {
		const privateAccess = buildPrivateChannelOverwrites(guild, item.value, [{id: '123', type: 1}]);
		assert.deepEqual(privateAccess, access);
		await createChannel(guild, {name: 'new', type: String(item.value), url: 'stale'}, 'parent', privateAccess);
		const {id, body} = calls.pop();
		assert.equal(id, guild);
		assert.equal(body.type, ChannelTypes.GUILD_FORUM);
		assert.equal(body.topic, '[OpenPak: ' + item.name + ']');
		assert.equal(body.url, null);
		assert.equal(body.parent_id, 'parent');
		assert.deepEqual(body.permission_overwrites, access);
		assert.equal(board({guildId: id, topic: body.topic + '\nRules'}), item);
		assert.equal(board({guildId: id, id: item.original}), item);
		assert.equal(board({guildId: 'other', topic: body.topic}), undefined);
		await assert.rejects(createChannel('other', {type: String(item.value)}));
	}
	await createChannel(guild, {name: 'forum', type: String(ChannelTypes.GUILD_FORUM), url: null});
	assert.equal('topic' in calls.pop().body, false);
	assert.equal(calls.length, 0);
	const origin = 'https://community.openpak.org';
	const {parseInstanceDiscoveryDocument, fetchInstanceDiscovery, buildInstanceDiscoveryCandidates,
		projectClientRuntimeDiscovery} = api.exports;
	const document = process.argv[3] ? JSON.parse(require('node:fs').readFileSync(process.argv[3], 'utf8')) : {
		endpoints: {api: origin + '/api', api_client: origin + '/api', api_public: origin + '/api',
			gateway: 'wss://community.openpak.org/gateway', webapp: origin, static_cdn: origin,
			media: origin + '/media', upload_relay: origin + '/media', marketing: origin,
			admin: origin + '/admin', invite: origin + '/invite', gift: origin + '/gift'},
	};
	const parsed = parseInstanceDiscoveryDocument(document);
	const e = parsed.endpoints;
	const endpoints = process.argv[3] ? projectClientRuntimeDiscovery(parsed).endpoints : {
		apiEndpoint: e.api_client, apiPublicEndpoint: e.api_public, gatewayEndpoint: e.gateway,
		mediaEndpoint: e.media, uploadRelayEndpoint: e.upload_relay, staticCdnEndpoint: e.static_cdn,
		webAppEndpoint: e.webapp, marketingEndpoint: e.marketing, adminEndpoint: e.admin,
		inviteEndpoint: e.invite, giftEndpoint: e.gift,
	};
	checkInstance(endpoints);
	checkInstance({...endpoints, uploadRelayEndpoint: null});
	for (const key of ['apiEndpoint', 'apiPublicEndpoint', 'gatewayEndpoint', 'webAppEndpoint',
		'staticCdnEndpoint', 'mediaEndpoint', 'uploadRelayEndpoint', 'marketingEndpoint',
		'adminEndpoint', 'inviteEndpoint', 'giftEndpoint']) {
		assert.throws(() => checkInstance({...endpoints, [key]: origin + '.invalid'}), key);
	}
	for (const key of [...Object.keys(document.endpoints), 'api_transport', 'docs']) {
		assert.throws(() => parseInstanceDiscoveryDocument({...document,
			endpoints: {...document.endpoints, [key]: 'https://other.invalid'}}), /Community/, key);
	}
	for (const suffix of ['', '/', '/api', '/api/']) {
		const candidates = buildInstanceDiscoveryCandidates({input: origin + suffix});
		assert.ok(candidates.length && candidates.every(url => new URL(url).origin === origin));
	}
	let attempts = 0;
	for (const input of ['https://other.invalid', origin + '@example.org', origin + ':8443',
		'https://user@community.openpak.org', 'http://community.openpak.org', 'blob:' + origin + '/id']) {
		assert.throws(() => checkInput(input));
		assert.throws(() => checkInstance({...endpoints, mediaEndpoint: input}));
		await assert.rejects(fetchInstanceDiscovery({input, fetch: async () => { attempts++; }}), /Community/);
	}
	assert.equal(attempts, 0);
	console.log('PASS channel creation, private permissions, forum fallback and instance checks');
}
check().catch(error => { console.error(error); process.exitCode = 1; });
