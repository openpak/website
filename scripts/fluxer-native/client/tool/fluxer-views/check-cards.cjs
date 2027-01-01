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
 window.showCalendar = () => root.render(<Views key="calendar" name="Calendar" View={Calendar}><p>Posts</p></Views>);
 window.showGuides = () => root.render(<Views name="Help videos" View={HelpVideos}><p>Posts</p></Views>);
 `,
			resolveDir: process.cwd(),
			loader: 'tsx',
		},
		plugins: [{name:'account',setup(api) {
			api.onResolve({filter:/RestTransport$/},()=>({path:'mock',namespace:'test'}));
			api.onLoad({filter:/.*/,namespace:'test'},()=>({contents:'export const http={post:(path,options)=>window.squadPost(path,options.body)}'}));
		}}],
		bundle: true,
		jsx: 'automatic',
		write: false,
		outfile: 'fixture.js',
	});
	const browser = await chromium.launch({ executablePath: process.env.CHROMIUM || '/usr/bin/chromium' });
	try {
		const page = await browser.newPage({locale: 'pt-BR', timezoneId: 'UTC'});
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
		games[10].name = 'Super Mario Maker 2';
		Object.assign(games[11], {id: 1014, console: 'Wii U', name: 'Super Mario Maker'});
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
		await page.setViewportSize({width:320,height:740});
		for (const [title, edition] of [['Super Mario Maker 2','smm2'], ['Super Mario Maker','smm1']]) {
			await page.getByRole('button', {name:'Details for ' + title, exact:true}).click();
			const dialog = page.getByRole('dialog');
			assert.equal(await dialog.getByText('Browse OpenMaker').getAttribute('href'),
				'https://maker.openpak.org/browse?game=' + edition);
			assert.equal(await dialog.getByText('Course history (browse only)').count(), edition === 'smm1' ? 1 : 0);
			await dialog.getByLabel('Course, maker, tag or ID').fill(' 星 &game=other#x ');
			const result = new URL(await dialog.getByText('Search OpenMaker').getAttribute('href'));
			assert.deepEqual([...result.searchParams], [['game',edition],['q','星 &game=other#x']]);
			assert.equal(result.hash, '');
			assert(await dialog.evaluate(el => el.scrollWidth <= el.clientWidth));
			await dialog.getByRole('button', {name:'Close'}).click();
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
		const extraEvents = ['two','three'].map(id => ({...event,id,title:id,game:'Race'}));
		await page.route('**/calendar.json', route => route.fulfill({json:{checked, events:[event,...extraEvents]}}));
		await page.evaluate(() => window.showCalendar());
		await page.getByText('Subscribe to all games').click();
		await page.evaluate(() => Object.defineProperty(navigator, 'clipboard', {
			value: { writeText: async value => { window.copiedURL = value; } }, configurable: true
		}));
		const copy = page.getByRole('button', {name:'Copy link'});
		await copy.click();
		await page.getByText('Link copied').waitFor();
		assert.equal(await page.evaluate(() => window.copiedURL), 'https://openpak.org/calendar.ics');
		await page.getByLabel('15-minute reminders').check();
		await page.getByText('Link copied').waitFor({state:'hidden'});
		await copy.click();
		await page.getByText('Link copied').waitFor();
		assert.equal(await page.evaluate(() => window.copiedURL), 'https://openpak.org/calendar.ics?reminder=15');
		await page.evaluate(() => Object.defineProperty(navigator, 'clipboard', {value: undefined}));
		await copy.click();
		await page.getByText('Copy the selected link manually.').waitFor();
		assert.equal(await page.getByLabel('Subscription URL').evaluate(e => e.value.slice(e.selectionStart,e.selectionEnd)), 'https://openpak.org/calendar.ics?reminder=15');
		await page.getByText('Subscribe to all games').click();
		console.log('PASS subscription links, reminders and clipboard fallback');
		const retry = page.getByRole('button', {name:/out of date/});
		await retry.waitFor();
		assert.equal(await page.getByText('Tournament').count(), 0);
		checked = '2026-03-10T11:46:00Z';
		await retry.click();
		await page.getByText('Tournament').waitFor();
		await retry.waitFor({state:'hidden'});
		await page.setViewportSize({width:320,height:680});
		const today = page.locator('button[aria-current="date"]');
		assert.match(await today.getAttribute('aria-label'), /, 3 events$/);
		assert.equal(await today.locator('small').innerText(), '+1');
		assert.equal(await today.locator('small').isVisible(), false);
		await page.getByLabel('Game', {exact:true}).selectOption('ARMS');
		assert.match(await today.getAttribute('aria-label'), /, 1 event$/);
		extraEvents.length = 0;
		await page.setViewportSize({width:1024,height:768});
		await page.getByText('Subscribe to ARMS').click();
		assert.equal(await page.getByLabel('Subscription URL').inputValue(), 'https://openpak.org/calendar.ics?game=ARMS');
		await page.getByLabel('15-minute reminders').check();
		assert.equal(await page.getByLabel('Subscription URL').inputValue(), 'https://openpak.org/calendar.ics?game=ARMS&reminder=15');
		await page.getByLabel('Game', {exact:true}).selectOption('');
		await page.getByText('Subscribe to all games').waitFor();
		console.log('PASS single-game subscriptions and reset to all games');
		await page.getByLabel('Next month').click();
		await page.clock.fastForward(61000);
		await retry.waitFor();
		checked = '2026-03-10T12:01:00Z';
		await retry.click();
		await retry.waitFor({state:'hidden'});
		assert.equal(await page.getByText('Tournament').count(), 0);
		const results = page.getByRole('link',{name:'Cup results'});
		assert.equal(await results.getAttribute('href'),'https://kart.openpak.org/cups');
		assert.equal(await results.getAttribute('rel'),'noopener noreferrer');
		await page.getByText('Today', {exact:true}).click();
		await page.getByText('Tournament').waitFor();
		console.log('PASS Calendar stale response, expiry, retry and month selection');
		await page.route('**/api/v1/titles', route => route.fulfill({json:{titles:[
			{name:'Race', console:'Switch', art_url:'/static/art/titles/race.png'},
			{name:'Race', console:'Wii U', art_url:'/static/art/titles/other.png'},
		]}}));
		event.game = 'Race · Switch';
		event.start = '2026-03-10T18:00:00Z';
		event.end = '2026-03-11T03:00:00Z';
		event.title = 'Tournament, 春; ' + '🎉'.repeat(28) + '\r\nATTENDEE:ignored';
		await page.evaluate(() => window.showGuides());
		await page.getByLabel('Search guides').waitFor();
		await page.evaluate(() => window.showCalendar());
		// The cup runs overnight. Both dates must open the same full event.
		const dates = page.locator('button[data-outside="false"]').filter({
			has: page.locator('img[src$="/race.png"]'),
		});
		await dates.nth(1).waitFor();
		assert.equal(await dates.count(), 2);
		const focusedDate = page.locator('button[data-outside][tabindex="0"]');
		assert.equal(await focusedDate.count(), 1);
		await focusedDate.focus();
		assert.equal(await page.locator('button[data-outside]').evaluateAll(days => days.filter(day => day.tabIndex >= 0).length), 1);
		async function move(key, day) {
			await page.keyboard.press(key);
			assert.equal(await focusedDate.evaluate(e => e === document.activeElement && e.firstChild.textContent), String(day));
		}
		await move('Home', 9);
		await move('End', 15);
		await move('ArrowDown', 22);
		await move('ArrowDown', 29);
		await move('ArrowRight', 30);
		await move('ArrowRight', 31);
		await move('PageUp', 28); // February clamps March 31.
		await move('PageUp', 28);
		await move('PageUp', 28);
		await move('PageDown', 28); // December to January.
		for (const date of [29, 30, 31]) await move('ArrowRight', date);
		await move('PageDown', 28);
		await move('ArrowRight', 1);
		await move('ArrowLeft', 28);
		await move('PageDown', 28);
		await move('ArrowUp', 21);
		await move('ArrowUp', 14);
		await move('Home', 9);
		await move('ArrowRight', 10);
		await page.keyboard.press('Enter');
		await page.locator('aside h3:focus').waitFor();
		await page.keyboard.press('Shift+Tab');
		await page.keyboard.press('Enter');
		await page.locator('button[aria-current="date"]:focus').waitFor();
		console.log('PASS Calendar keyboard navigation, short months and day focus restoration');
		assert.ok(await dates.first().locator('span').isVisible());
		await page.setViewportSize({width:320,height:680});
		const emptyDay = page.locator('button[data-has-events="false"]').first();
		const dot = day => day.evaluate(el => getComputedStyle(el, '::after').visibility);
		assert.equal(await dot(dates.first()), 'visible');
		assert.equal(await dot(emptyDay), 'hidden');
		assert.match(await dates.first().getAttribute('aria-label'), /, 1 event$/);
		assert.equal(await dates.first().locator('span').isVisible(), false);
		assert.equal((await emptyDay.boundingBox()).height, (await dates.first().boundingBox()).height);
		await dates.first().click();
		await page.getByText('Back to month').click();
		await page.setViewportSize({width:1024,height:768});
		await dates.nth(1).click();
		await page.locator('aside summary').first().click();
		await page.locator('details[open] time').first().waitFor();
		await page.locator('aside summary').first().click();
		await page.getByText('Back to month').click();
		assert.equal(await dates.nth(1).getAttribute('aria-pressed'), 'true');
		await dates.first().click();
		await page.locator('aside summary').first().click();
		const details = page.locator('details[open]');
		await details.locator('img[alt=Race]').waitFor({state:'attached'});
		assert.equal(await details.locator('img').getAttribute('src'), 'https://openpak.org/static/art/titles/race.png');
		assert.deepEqual(await details.locator('time').evaluateAll(nodes=>nodes.map(n=>n.dateTime)),[event.start,event.end]);
		const save = page.getByRole('button',{name:'Download calendar file'});
		async function download() {
			const pending = page.waitForEvent('download');
			await save.click();
			const file = await pending;
			assert.equal(file.suggestedFilename(),'openpak-event.ics');
			const text = require('node:fs').readFileSync(await file.path(), 'utf8');
			assert(text.split('\r\n').every(line=>Buffer.byteLength(line)<=75));
			assert(!text.includes('\nATTENDEE:'));
			assert(text.includes('DTSTART:20260310T180000Z\r\nDTEND:20260311T030000Z'));
			assert(text.includes('SUMMARY:Tournament\\, 春\\;'));
			return text;
		}
		assert(!(await download()).includes('VALARM'));
		await page.getByRole('checkbox').check();
		assert((await download()).includes('TRIGGER:-PT15M'));
		await page.setViewportSize({width:320,height:680});
		assert(await page.evaluate(() => document.documentElement.scrollWidth <= 320));
		checked = '2026-03-10T11:00:00Z';
		await page.clock.fastForward(301000);
		await retry.waitFor();
		assert.equal(await save.count(),0);
		checked = '2026-03-10T12:06:00Z';
		event.start = '2026-03-10T10:00:00Z';
		event.end = '2026-03-10T11:00:00Z';
		await retry.click();
		await page.getByText('Event ended').waitFor();
		assert.equal(await save.count(),0);
		const wii = 'Mario Kart 8 · Wii U';
		const nx = 'Mario Kart 8 Deluxe · Switch';
		const preview = async (game,id,detail='Tournament code 012345678901\nTeam scores') => {
			Object.assign(event,{game,id,detail,title:'Sample',end:'2026-03-10T18:00:00Z'});
			await page.evaluate(() => window.showGuides());
			await page.getByLabel('Search guides').waitFor();
			await page.evaluate(() => window.showCalendar());
			await page.getByText('Today', {exact:true}).click();
			await page.locator('aside summary').first().click();
		};
		await page.evaluate(() => Object.defineProperty(navigator,'clipboard',{value:{writeText:async text=>{window.copiedURL=text;}}}));
		async function checkDraft(community, ref, game) {
			const action = details.getByRole('link',{name:'Open composer'});
			assert.equal(await action.count(),0);
			await details.getByRole('button',{name:'Share to OpenVerse'}).click();
			await details.getByText('Public · '+game,{exact:true}).waitFor();
			assert.equal(await action.getAttribute('href'),'https://verse.openpak.org/new?community='+community+'&event='+ref);
			assert.match(await action.getAttribute('rel'),/noreferrer/);
		}
		for (const [game,consoleName,path] of [[wii,'Wii U',''],[nx,'Switch','/mk8d']]) {
			await preview(game,game+'/42');
			assert.equal(await details.locator('a').getAttribute('href'),'https://kart.openpak.org'+path+'/tournaments/42');
			await page.getByText('Copy '+consoleName+' code').click();
			await page.getByText(consoleName+' code copied').waitFor();
			if (path) await checkDraft('11174369897908572408','mk8d-42','Mario Kart 8 Deluxe');
			else await checkDraft('15978639002408142580','mk8-42','Mario Kart 8');
			assert.equal(await page.evaluate(()=>window.copiedURL),'012345678901');
		}
		await preview(nx,nx+'/42','Tournament code 0123456789012');
		assert.equal(await details.getByText('Copy Switch code').count(),0);
		await preview(nx,wii+'/42');
		assert.equal(await details.locator('a').count(),0);
		await preview(nx,nx+'/42?x=3');
		assert.equal(await details.locator('a').count(),0);
		await preview('Splatoon 3','s3/42','');
		assert.equal(await details.locator('a').count(),0);
		const rows = ['Regular Battle · Turf War · Wahoo World / Inkblot Art Academy',
			'Anarchy (Open) · Rainmaker · Crableg Capital / Um’ami Ruins'];
		await preview('Splatoon 3','s3/'+Date.parse(event.start)/1000,rows.join('\n'));
		assert.deepEqual(await page.locator('aside [data-event-description] > p').allTextContents(), rows);
		assert.equal(await details.locator('a').getAttribute('href'),'https://splat.openpak.org/splatoon3');
		let current = null, actionCount = 0;
		await page.exposeFunction('squadPost',async (path,body) => {
			assert.equal(path,'/users/@me/openpak/squads');
			assert.equal(body.slot,event.id);
			actionCount++;
			if (body.action === 'create') {
				assert.equal(body.capacity,3);
				assert.equal(body.mode,'open');
				current={id:'hosted',host:'You',hosting:true,count:1,capacity:3,mode:'open',members:['You']};
			} else if (body.action === 'leave') {
				assert.equal(body.room,current.id);
				current=null;
				return {};
			} else if (body.action === 'join') {
				assert.equal(body.room,'open');
				current={...current,members:['Pilot','You'],count:2};
			} else assert.equal(body.action,'list');
			return {body:{end:Date.parse(event.end),modes:['regular','open'],rooms:current?[current]:[]}};
		});
		const press = name => details.getByRole('button',{name,exact:true}).click();
		assert.equal(actionCount,0);
		await press('Find a squad');
		await details.getByLabel('Squad size').selectOption('3');
		await press('Host Anarchy (Open)');
		await press('Close squad');
		await details.getByText('Find a squad').waitFor();
		current={id:'open',host:'Pilot',hosting:false,count:1,capacity:2,mode:'regular'};
		await press('Find a squad');
		await press('Join squad');
		await details.getByText('Players · Pilot, You').waitFor();
		await press('Leave squad');
		await details.getByText('Find a squad').waitFor();
		assert.equal(actionCount,6);
		console.log('PASS squad discovery, size, host, close, join and leave');
		await checkDraft('16400792646994346638','s3-'+Date.parse(event.start)/1000,'Splatoon 3');
		checked = '2026-03-10T11:00:00Z';
		await page.clock.fastForward(301000);
		await retry.waitFor();
		assert.equal(await details.locator('a').count(),0);
		console.log('PASS edition-specific codes, cup pages, rotation timestamps and stale actions');
		console.log('PASS event artwork, local dates, optional alarm, text escaping, stale and ended events');

	} finally {
		await browser.close();
	}
}
check().catch((error) => {
	console.error(error);
	process.exitCode = 1;
});
