// SPDX-License-Identifier: AGPL-3.0-or-later
const assert = require('node:assert/strict');
const path = require('node:path');
const {chromium} = require('playwright-core');
const {build} = require('esbuild');

async function run() {
	const stubs = {
		RuntimeConfig: 'export default {getSnapshot: () => ({apiEndpoint: window.originUnderTest})}',
		Permission: 'export default {can: (bit, forum) => bit === 1 && forum.visible}',
		ForumPosts: 'export const canRequestForumPosts = forum => forum.readable',
		ChannelConstants: 'export const ChannelTypes = {GUILD_FORUM: 15, GUILD_MEDIA: 16}, Permissions = {VIEW_CHANNEL: 1}',
		boards: 'export const board = forum => forum.calendar ? {name: "Calendar"} : undefined',
		Views: 'export const Views = ({name}) => name',
	};
	const {outputFiles} = await build({
		stdin: {resolveDir: path.resolve(process.argv[2], 'fluxer_app'), loader: 'tsx', contents: `
			import {createRoot} from 'react-dom/client';
			import {flushSync} from 'react-dom';
			import {BoardView} from './src/features/openpak/BoardView';
			const root = createRoot(document.querySelector('main'));
			window.show = overrides => {
				window.originUnderTest = overrides.origin || 'https://community.openpak.org/api';
				const forum = {name:'help', guildId:'1582520607717720065', id:'1587111031971250176',
					type:15, visible:true, readable:true, ...overrides};
				flushSync(() => root.render(<BoardView forum={forum}><div>Threads</div></BoardView>));
			};
		`},
		plugins: [{name:'fixtures', setup(api) {
			api.onResolve({filter:/.*/}, args => {
				const name = path.basename(args.path);
				if (Object.hasOwn(stubs, name)) return {path:name, namespace:'fixture'};
			});
			api.onLoad({filter:/.*/,namespace:'fixture'}, args => ({contents:stubs[args.path]}));
		}}],
		jsx:'automatic', bundle:true, write:false,
	});
	const browser = await chromium.launch({executablePath:process.env.CHROMIUM || '/usr/bin/chromium'});
	try {
		for (const width of [320,1280]) {
			const page = await browser.newPage({viewport:{width,height:480}});
			await page.setContent('<main></main>');
			await page.addScriptTag({content:outputFiles[0].text});
			const render = overrides => page.evaluate(o => window.show(o), overrides);
			const link = page.getByRole('link',{name:'Open private support'});
			await render({});
			assert.equal(await link.count(),1);
			assert.equal(await link.getAttribute('href'),'https://openpak.org/help');
			assert.equal(await link.getAttribute('rel'),'noopener noreferrer');
			assert.equal(await link.getAttribute('target'),'_blank');
			assert.match(await page.innerText('main'), /Posts here are public.*Threads/s);
			assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
			for (const change of [{visible:false},{readable:false},{guildId:'other'},{id:'other'},
				{type:16},{origin:'https://example.org/api'}]) {
				await render(change);
				assert.equal(await page.innerText('main'),'Threads');
			}
			await render({id:'another', calendar:true});
			assert.equal(await page.innerText('main'),'Calendar');
			await page.close();
			console.log('PASS Help forum at width',width);
		}
	} finally { await browser.close(); }
}
run().catch(error => {console.error(error);process.exitCode = 1;});
