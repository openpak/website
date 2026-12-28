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
 import {Games,Views} from './Views';
 createRoot(document.querySelector('main')).render(<Views name="Games" View={Games}>Discussions</Views>);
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
		const page = await browser.newPage();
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
	} finally {
		await browser.close();
	}
}
check().catch((error) => {
	console.error(error);
	process.exitCode = 1;
});
