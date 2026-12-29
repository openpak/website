// SPDX-License-Identifier: AGPL-3.0-or-later
const assert = require('node:assert/strict');
const path = require('node:path');
const {chromium} = require('playwright-core');
const {build} = require('esbuild');

async function run() {
	const app = path.resolve(process.argv[2], 'fluxer_app');
	const result = await build({
		stdin: {resolveDir: app, loader: 'tsx', contents: `
			import {createRoot} from 'react-dom/client';
			import {AccountTabContent, SecurityTabContent, DangerZoneTabContent} from './src/features/openpak/AccountSecurity';
			import {accountSecurityIndex} from './src/features/user/components/settings_utils/search_index/AccountSecurityIndex';
			window.entries = accountSecurityIndex.map(entry => entry.id);
			window.actions = [];
			createRoot(document.querySelector('main')).render(<>
				<AccountTabContent/>
				<SecurityTabContent onManageAuthorizedApps={() => actions.push('apps')}
					onManageLinkedDevices={() => actions.push('devices')}/>
				<DangerZoneTabContent/>
			</>);
		`},
		alias: {'@app': path.join(app, 'src')},
		outdir: 'out', bundle: true, jsx: 'automatic', write: false,
		plugins: [{name: 'adapters', setup(api) {
			api.onResolve({filter: /(@lingui\/(react|core)\/macro|\/ui\/button\/Button|\/SettingsVisibility|PremiumUtils)$/},
				({path}) => ({path, namespace: 'stub'}));
			api.onLoad({filter: /.*/, namespace: 'stub'}, () => ({resolveDir: app, loader:'tsx', contents:`
				export const getPremiumProductName = () => "Premium";
				export const msg = o => o, useLingui = () => ({i18n:{_: o => o.message}});
				export const Trans = ({children}) => children;
				export const Button = ({onClick, children}) => <button onClick={onClick}>{children}</button>;
				export const shouldShowClaimedAccountSettings = () => true;
				export const shouldShowEmailAccountSettings = () => true;
				export const shouldShowRecoveryKitSettings = () => true;
			`}));
		}}],
	});
	const browser = await chromium.launch({executablePath: process.env.CHROMIUM || '/usr/bin/chromium'});
	try {
		for (const width of [320, 1280]) {
			const page = await browser.newPage({viewport: {width, height: 800}});
			page.setDefaultTimeout(5000);
			await page.setContent('<style>*{box-sizing:border-box}</style><main></main>');
			for (const file of result.outputFiles) {
				if (file.path.endsWith('.css')) await page.addStyleTag({content: file.text});
				else await page.addScriptTag({content: file.text});
			}
			await page.waitForSelector('a');
			assert.deepEqual(await page.evaluate(() => entries), ['account-password','account-2fa','account-delete']);
			const links = await page.locator('a').evaluateAll(nodes => nodes.map(a => [a.href,a.target,a.rel]));
			assert.deepEqual(links, ['password','security','delete'].map(id =>
				['https://openpak.org/account#'+id, '_blank', 'noopener noreferrer']));
			assert.equal(await page.locator('input, form').count(), 0);
			assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), width);
			for (const button of await page.getByRole('button').all()) await button.click();
			assert.deepEqual(await page.evaluate(() => actions), ['apps','devices']);
			await page.close();
			console.log('PASS account links, search and management callbacks at width', width);
		}
	} finally { await browser.close(); }
}
run().catch(error => { console.error(error); process.exitCode = 1; });
