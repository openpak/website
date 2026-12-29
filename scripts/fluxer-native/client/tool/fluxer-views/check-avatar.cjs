// SPDX-License-Identifier: AGPL-3.0-or-later
const assert = require('node:assert/strict');
const path = require('node:path');
const {chromium} = require('playwright-core');
const {build} = require('esbuild');

async function run() {
	const app = path.resolve(process.argv[2], 'fluxer_app');
	const result = await build({
		entryPoints: [path.join(app, 'src/features/openpak/avatar.ts')],
		bundle: true, globalName: 'account', write: false,
	});
	const browser = await chromium.launch({executablePath: process.env.CHROMIUM || '/usr/bin/chromium'});
	try {
		const page = await browser.newPage();
		await page.addScriptTag({content: result.outputFiles[0].text});
		const cases = await page.evaluate(async () => {
			const results = [];
			for (const [type, w, h, noisy] of [
				['png', 16, 8], ['jpeg', 20, 40], ['webp', 24, 12], ['png', 1, 4097],
				['png', 4096, 8], ['png', 1600, 1200, true],
			]) {
				const c = document.createElement('canvas');
				c.width = w;
				c.height = h;
				const ctx = c.getContext('2d');
				if (noisy) {
					const pixels = ctx.createImageData(w, h);
					for (let i = 0; i < pixels.data.length; i += 65536) {
						crypto.getRandomValues(pixels.data.subarray(i, i + 65536));
					}
					ctx.putImageData(pixels, 0, 0);
				}
				const original = c.toDataURL('image/' + type);
				if (noisy && original.length < 4 * 1024 * 1024 * 4 / 3) throw Error('Fixture too small');
				const url = await account.prepareAccountAvatar(original);
				const img = new Image();
				img.src = url;
				await img.decode();
				c.width = c.height = 1;
				ctx.drawImage(img, 0, 0);
				if (type === 'webp' && ctx.getImageData(0, 0, 1, 1).data[3] !== 0) throw Error('Alpha lost');
				results.push([url === original, img.width, img.height, url.startsWith('data:image/png;base64,')]);
			}
			for (const bad of ['data:image/png;base64,AAAA', 'https://example.invalid/image']) {
				await account.prepareAccountAvatar(bad).then(() => {throw Error('Accepted invalid input');}, () => {});
			}
			return results;
		});
		assert.deepEqual(cases, [
			[true, 16, 8, true], [true, 20, 40, false], [false, 24, 12, true],
			[false, 1, 512, true], [true, 4096, 8, true], [false, 512, 384, true],
		]);
		console.log('PASS account pictures, transparency, bounds and invalid input');
	} finally {
		await browser.close();
	}
}
run().catch((error) => {console.error(error); process.exitCode = 1;});
