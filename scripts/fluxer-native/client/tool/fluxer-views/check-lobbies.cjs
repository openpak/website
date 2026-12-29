// SPDX-License-Identifier: AGPL-3.0-or-later
const assert = require("node:assert/strict");
const { chromium } = require("playwright-core");
(async () => {
	const { outputFiles } = await require("esbuild").build({
		stdin: {
			contents: `
import {createRoot} from 'react-dom/client';
import {lobbyDashboard} from './Lobbies';
import Users from '@app/features/user/state/Users';
import {guild} from './community';
const root=createRoot(document.querySelector('main'));
window.draw = user => {
Users.currentUserId=user;
root.render(lobbyDashboard({id:'1582521326030028819',guildId:guild}) ?? 'fallback');
};`,
			resolveDir: process.cwd(),
			loader: "tsx",
		},
		plugins: [
			{
				name: "feed",
				setup(b) {
					b.onResolve(
						{ filter: /RestTransport$|user\/state\/Users$/ },
						(args) => ({ path: args.path, namespace: "mock" }),
					);
					b.onLoad({ filter: /.*/, namespace: "mock" }, () => ({
						contents:
							"export default {currentUserId:null};export const http={post:async(path,{signal})=>{window.calls=(window.calls||0)+1;window.pendingSignal=signal;const body=structuredClone(window.snapshot);await window.hold;if(path!=='/users/@me/openpak/lobbies')throw Error();return {body}}}",
					}));
				},
			},
		],
		jsx: "automatic",
		bundle: true,
		write: false,
		outfile: "fixture.js",
	});
	const browser = await chromium.launch({
		executablePath: process.env.CHROMIUM || "/usr/bin/chromium",
	});
	try {
		const page = await browser.newPage();
		const errors = [];
		page.on("pageerror", (e) => errors.push(e.message));
		page.setDefaultTimeout(4000);
		await page.setContent(
			"<style>main{display:flex;height:95vh}*{box-sizing:border-box}</style><main></main>",
		);
		await page.clock.install();
		for (const f of outputFiles)
			await (f.path.endsWith("css")
				? page.addStyleTag({ content: f.text })
				: page.addScriptTag({ content: f.text }));
		await page.evaluate(() => {
			window.snapshot = {
				checked: new Date().toISOString(),
				online: 91,
				responding: 34,
				total: 38,
				rooms: [
					{
						title: "Puzzle",
						private: true,
						players: 1,
						capacity: 3,
						friends: [],
					},
					{
						title: "Kart",
						private: true,
						players: 3,
						capacity: 4,
						friends: ["Player"],
					},
					{
						title: "Race",
						private: false,
						players: 2,
						capacity: 2,
						friends: [],
					},
				],
			};
			window.draw("1");
		});
		await page.getByText("Some servers", { exact: false }).waitFor();
		assert.equal(await page.locator("article").count(), 3);
		for (const [label, expected] of [
			["Connected players", "91"],
			["Game sessions", "3"],
			["Seats taken", "6"],
			["Servers responding", "34/38"],
		]) {
			assert.equal(
				await page.getByText(label).locator("b").innerText(),
				expected,
			);
		}
		const room = (name) => page.locator("article").filter({ hasText: name });
		assert.equal(await room("Puzzle").locator("details").count(), 0);
		await room("Puzzle").getByText("Private").waitFor();
		await room("Race").getByText("Public").waitFor();
		await room("Kart").getByText("3 of 4 players").waitFor();
		for (const width of [320, 960]) {
			await page.setViewportSize({ width, height: 640 });
			assert(
				await page.evaluate(
					() => document.documentElement.scrollWidth <= innerWidth,
				),
			);
		}
		await page.getByText("Friends playing", { exact: false }).click();
		await page.getByText("@Player").waitFor();
		await page.getByText("Public only").click();
		assert.deepEqual(await page.locator("article strong").allTextContents(), ["Race"]);
		await page.getByText("Open seats only").click();
		await page.getByText("No matching sessions").waitFor();
		await page.getByText("Clear filters").click();
		assert.equal(await page.locator("article").count(), 3);
		await page.getByText("With friends").click();
		await page.getByText("Race", { exact: true }).waitFor({ state: "hidden" });
		await page.locator("input").fill("race");
		await page.getByText("Clear filters").click();
		await page.getByText("Race", { exact: true }).waitFor();
		await page.getByText("Open seats only").click();
		await page.getByText("Race", { exact: true }).waitFor({ state: "hidden" });
		await page.evaluate(() => {
			window.previous = window.snapshot.rooms;
			window.snapshot.rooms = [];
		});
		await page.clock.fastForward(16000);
		await page.getByText("No sessions reported").waitFor();
		await page.evaluate(() => {
			window.snapshot.rooms = window.previous;
		});
		await page.clock.fastForward(16000);
		await page.getByText("Friends playing", { exact: false }).click();
		await page.getByText("@Player").waitFor();
		await page.locator("input").fill("kart");
		await page.evaluate(() => {
			window.hold = new Promise((resolve) => { window.release = resolve; });
			window.visibility = hidden => {
				Object.defineProperty(document, "hidden", {configurable:true, value:hidden});
				document.dispatchEvent(new Event("visibilitychange"));
			};
		});
		await page.clock.fastForward(16000);
		const calls = await page.evaluate(() => {
			window.visibility(true);
			return window.calls;
		});
		await page.getByText("@Player").waitFor({state:"hidden"});
		assert.equal(await page.evaluate(() => window.pendingSignal.aborted), true);
		await page.clock.fastForward(60000);
		assert.equal(await page.evaluate(() => window.calls), calls);
		await page.evaluate(() => {
			window.hold = undefined;
			window.snapshot.rooms = [window.previous[2]];
			window.visibility(false);
		});
		await page.getByText("No matching sessions").waitFor();
		await page.evaluate(() => window.release());
		await page.clock.fastForward(16000);
		assert.equal(await page.evaluate(() => window.calls), calls + 2);
		assert.equal(await page.locator("input").inputValue(), "kart");
		assert.equal(await page.getByText("Open seats only").getAttribute("aria-pressed"), "true");
		assert.equal(await page.locator("article").count(), 0);
		await page.evaluate(() => {
			window.snapshot = null;
			window.draw("2");
		});
		await page.getByText("Sessions unavailable. Retrying shortly…").waitFor();
		assert.deepEqual(errors, []);
		assert.equal(await page.locator("article").count(), 0);
		console.log(
			"PASS 320/960 session dashboard, friend drill-down, filters, live refresh, account switch and failure",
		);
	} finally {
		await browser.close();
	}
})().catch((e) => {
	console.error(e);
	process.exitCode = 1;
});
