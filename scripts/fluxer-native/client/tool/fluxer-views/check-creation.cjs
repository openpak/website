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
		export {ChannelTypes} from '@fluxer/constants/src/ChannelConstants';
	`, resolveDir: app},
	alias: {'@app': path.join(app, 'src')},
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
	const endpoints = {apiEndpoint: origin + '/api', apiPublicEndpoint: origin + '/api',
		gatewayEndpoint: 'wss://community.openpak.org/gateway', webAppEndpoint: origin,
		staticCdnEndpoint: origin, mediaEndpoint: origin + '/media', uploadRelayEndpoint: origin + '/media'};
	checkInstance(endpoints);
	for (const key of Object.keys(endpoints)) {
		assert.throws(() => checkInstance({...endpoints, [key]: endpoints[key].replace('.org', '.org.invalid')}));
	}
	assert.throws(() => checkInput(origin + '@example.org'));
	console.log('PASS channel creation, private permissions, forum fallback and instance checks');
}
check().catch(error => { console.error(error); process.exitCode = 1; });
