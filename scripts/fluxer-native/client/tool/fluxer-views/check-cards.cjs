// SPDX-License-Identifier: AGPL-3.0-or-later
// Run from the isolated test workspace described in README.md.
const assert = require('node:assert/strict');
const { chromium } = require('playwright-core');
const { build } = require('esbuild');

async function check() {
	const { outputFiles } = await build({
		stdin: {
			contents: `
 import {createRoot} from 'react-dom/client';
 import {Games,Views,HelpVideos,Calendar} from './Views';
 const root = createRoot(document.querySelector('main'));
 root.render(<Views name="Games" View={Games}><p>Posts</p></Views>);
 window.showCalendar = () => root.render(<Calendar/>);
 window.showGuides = () => root.render(<Views name="Help videos" View={HelpVideos}><p>Posts</p></Views>);
 `,
			resolveDir: process.cwd(),
			loader: 'tsx',
		},
		bundle: true,
		jsx: 'automatic',
		write: false,
		outfile: 'fixture.js',
	});
	const browser = await chromium.launch({ executablePath: process.env.CHROMIUM || '/usr/bin/chromium' });
	try {
		const page = await browser.newPage({locale: 'pt-BR'});
		page.setDefaultTimeout(5000);
		const games = Array.from({ length: 29 }, (_, id) => ({
			id,
			console: 'Switch',
			title_id: String(id),
			status: id % 2 ? 'live' : 'beta',
			name: id % 2 ? 'Short' : 'An extremely long game title '.repeat(8),
			features: Array.from({ length: id }, (_, i) => ({ label: 'Feature ' + i, supported: true })),
			art_url: id % 3 ? null : '/static/art/titles/missing.jpg',
		}));
		await page.route('**/*', (route) => {
			const path = new URL(route.request().url()).pathname;
			if (path === '/')
				return route.fulfill({
					contentType: 'text/html',
					body: '<style>body{margin:0}main{display:flex;flex-direction:column;height:100vh}</style><main></main>',
				});
			if (path.startsWith('/static/')) return route.abort();
			return route.fulfill({
				json: {
					titles: path === '/api/v1/titles' ? games : [{ namespace: 'switch', title_id: '1', players: 7 }],
				},
			});
		});
		await page.goto('https://openpak.org/');
		await page.addStyleTag({ content: outputFiles.find((f) => f.path.endsWith('.css')).text });
		await page.addScriptTag({ content: outputFiles.find((f) => f.path.endsWith('.js')).text });
		const cards = page.locator('article');
		await cards.last().waitFor();
		await page.getByText('7 playing', { exact: true }).waitFor();
		assert.equal(await page.getByText('0 playing', { exact: true }).count(), games.length - 1);
		async function measure() {
			const sizes = await cards.evaluateAll((nodes) =>
				nodes.map((node) => {
					const { width, height } = node.getBoundingClientRect();
					return width + 'x' + height;
				}),
			);
			assert.equal(sizes.length, games.length);
			assert.equal(new Set(sizes).size, 1, sizes.join(', '));
			return sizes[0];
		}
		for (const width of [320, 480, 768, 1080, 1440]) {
			await page.setViewportSize({ width, height: 820 });
			const before = await measure();
			await cards.last().getByRole('button').click();
			await page.getByRole('dialog').waitFor();
			assert.equal(await measure(), before);
			await page.keyboard.press('Escape');
			assert.equal(await measure(), before);
			console.log('PASS', width, before);
		}
		await page.evaluate(() => window.showGuides());
		const languages = page.getByLabel('Video language');
		await languages.waitFor();
		assert.equal(await languages.inputValue(), 'pt');
		const links = page.locator('a');
		const options = await languages.locator('option').evaluateAll(nodes => nodes.map(n => n.value));
		assert.equal(options.length, 10);
		for (const language of options) {
			await languages.selectOption(language);
			const urls = await links.evaluateAll(nodes => nodes.map(n => n.href));
			assert.equal(new Set(urls).size, 15);
			assert(urls.every(url => url.startsWith('https://openpak.org/media/guides/videos/' + language + '/')));
		}
		await page.setViewportSize({width:320,height:640});
		assert(await page.evaluate(() => document.documentElement.scrollWidth <= 320));
		await page.getByLabel('Search guides').fill('zzznomatch');
		await page.getByRole('status').waitFor();
		await languages.selectOption('en');
		await links.first().waitFor();
		assert.equal(await links.count(), 15);
		await page.getByRole('button', {name:'Discussions'}).click();
		await page.getByText('Posts',{exact:true}).waitFor();
		console.log('PASS Help videos locale, links, narrow layout, search and discussions');
		await page.setViewportSize({width:1024,height:768});
		await page.clock.install({time: new Date('2026-03-10T12:00:00Z')});
		let checked = '2026-03-10T11:44:00Z';
		const event = {id:'one', game:'ARMS', title:'Tournament', start:'2026-03-10T12:00:00Z', end:'2026-03-10T13:00:00Z'};
		await page.route('**/calendar.json', route => route.fulfill({json:{checked, events:[event]}}));
		await page.evaluate(() => window.showCalendar());
		const retry = page.getByRole('button', {name:/out of date/});
		await retry.waitFor();
		assert.equal(await page.getByText('Tournament').count(), 0);
		checked = '2026-03-10T11:46:00Z';
		await retry.click();
		await page.getByText('Tournament').waitFor();
		await retry.waitFor({state:'hidden'});
		await page.getByLabel('Next month').click();
		await page.clock.fastForward(61000);
		await retry.waitFor();
		checked = '2026-03-10T12:01:00Z';
		await retry.click();
		await retry.waitFor({state:'hidden'});
		assert.equal(await page.getByText('Tournament').count(), 0);
		await page.getByText('Today', {exact:true}).click();
		await page.getByText('Tournament').waitFor();
		console.log('PASS Calendar stale response, expiry, retry and month selection');

	} finally {
		await browser.close();
	}
}
check().catch((error) => {
	console.error(error);
	process.exitCode = 1;
});
