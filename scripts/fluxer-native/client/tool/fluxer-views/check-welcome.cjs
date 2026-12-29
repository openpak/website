// SPDX-License-Identifier: AGPL-3.0-or-later
const assert = require('node:assert/strict');
const {chromium} = require('playwright-core');
const {build} = require('esbuild');

async function check() {
	const {outputFiles} = await build({
		stdin: {contents: `
			import {createRoot} from 'react-dom/client';
			import {Welcome} from './Welcome';
			const root = createRoot(document.querySelector('main'));
			window.show = key => root.render(<Welcome key={key} />);
		`, loader: 'tsx', resolveDir: process.cwd()},
		plugins: [{name: 'account', setup(api) {
			api.onResolve({filter: /RestTransport$/}, () => ({path: 'mock', namespace: 'test'}));
			api.onLoad({filter: /.*/, namespace: 'test'}, () => ({contents: 'export const http = window.http;'}));
		}}],
		bundle: true, jsx: 'automatic', write: false,
	});
	const browser = await chromium.launch({executablePath: process.env.CHROMIUM || '/usr/bin/chromium'});
	try {
		const page = await browser.newPage({viewport: {width: 320, height: 480}});
		page.setDefaultTimeout(4000);
		await page.setContent('<main></main>');
		await page.evaluate(() => {
			window.calls = [];
			window.http = {post: async (url, {body}) => {
				window.calls.push([url,body]);
				if (window.calls.length === 2) throw Error('offline');
				return {body: {welcome: window.calls.length === 1}};
			}};
			document.addEventListener('click', event => event.preventDefault());
		});
		await page.addScriptTag({content: outputFiles[0].text});
		await page.evaluate(() => window.show('new'));
		const dismiss = page.getByRole('button', {name: 'Got it'});
		await page.getByText('Console setup').click();
		assert.equal(await page.locator('a').count(), 4);
		assert.equal(await page.evaluate(() => window.calls.length), 1);
		await dismiss.click();
		await page.getByRole('alert').waitFor();
		await dismiss.click();
		await dismiss.waitFor({state: 'detached'});
		await page.evaluate(() => window.show('existing'));
		await page.waitForFunction(() => window.calls.length === 4);
		assert.equal(await page.locator('aside').count(), 0);
		assert.deepEqual(await page.evaluate(() => window.calls),
			['read','dismiss','dismiss','read'].map(action => ['/users/@me/openpak/welcome',{action}]));
		console.log('PASS welcome, guide, retry, dismissal and existing account');
	} finally {
		await browser.close();
	}
}
check().catch(error => { console.error(error); process.exitCode = 1; });
