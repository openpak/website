// SPDX-License-Identifier: AGPL-3.0-or-later
// Stock web client smoke test. Use isolated synthetic accounts only.
// The test harness owns the browser, identity provider and disposable fixture.
const assert = require('node:assert/strict');
const text = (page, label) =>
  page
    .getByText(label, { exact: typeof label === 'string' })
    .filter({ visible: true })
    .last();
const button = (page, label) =>
  page
    .locator('[aria-label="' + label + '"]')
    .filter({ visible: true })
    .first();
async function open(page, handle) {
  assert(['LabNorth', 'LabSouth'].includes(handle));
  await page.goto('https://127.0.0.1:18443/login', { waitUntil: 'domcontentloaded' });
  await text(page, 'Sign in with OpenPak').click();
  await text(page, 'Continue to Fluxer').waitFor();
  assert.equal(new URL(page.url()).origin, 'https://127.0.0.1:19443');
  assert((await page.locator('body').innerText()).includes('@' + handle + ' '));
  await text(page, 'Continue to Fluxer').click();
  await button(page, 'Direct messages').click();
  await text(page, 'All').click();
}
async function list(page, expected) {
  assert.equal(new URL(page.url()).origin, 'https://127.0.0.1:18443');
  await text(page, 'All').click();
  await text(page, 'All friends — ' + expected.length).waitFor();
  const result = (await page.locator('body').innerText())
    .split('All friends — ')
    .at(-1)
    .split('Active now')[0];
  for (const handle of expected) assert(result.split('\n').includes(handle), 'missing ' + handle);
}
module.exports = { open, list, button, text };

// Fixture starts with North and West as friends. South has no friends.
// All actions below affect only disposable users in that fixture.
async function exercise(north, south) {
  await list(north, ['LabWest']);
  assert.equal(new URL(south.url()).origin, 'https://127.0.0.1:18443');
  const pending = async (page) => text(page, /^Pending/).click();
  const send = async () => {
    await text(south, 'Add friend').click();
    await south.getByPlaceholder('Fluxer').fill('LabNorth');
    await text(south, 'Send request').click();
    await text(south, 'Friend request sent').waitFor();
    await pending(south);
    await text(south, 'Outgoing friend requests — 1').waitFor();
    await pending(north);
    await text(north, 'Incoming friend requests — 1').waitFor();
  };
  const empty = async () => Promise.all([north, south].map((p) => text(p, 'No pending requests').waitFor()));
  await send();
  await button(south, 'Cancel').click();
  await text(south, 'Cancel friend request').click();
  await empty();
  await send();
  await button(north, 'Ignore').click();
  await text(north, 'Ignore').click();
  await empty();
  await send();
  await button(north, 'Accept').click();
  await text(north, 'Accept').click();
  await empty();
  await list(north, ['LabWest', 'LabSouth']);
  await list(south, ['LabNorth']);
}
module.exports.exercise = exercise;

// After exercise(), open a populated channel. The fixture briefly removes
// its synthetic policy socket around one read, restoring it in a finally.
async function checkRecovery(page, whileOffline) {
  const origin = 'https://127.0.0.1:18443';
  assert.equal(new URL(page.url()).origin, origin);
  const mask = origin + '/api/v1/**';
  let taken = false;
  const done = Promise.withResolvers();
  const handler = async (route) => {
    const req = route.request();
    if (taken || req.method() !== 'GET' || !req.headers().authorization) return route.continue();
    taken = true;
    try {
      const failed = await whileOffline(() => route.fetch({ timeout: 1500, maxRedirects: 0 }));
      const retry = await route.fetch({ maxRedirects: 0 });
      await route.fulfill({ response: failed });
      done.resolve([failed.status(), retry.status()]);
    } catch (error) {
      done.reject(error);
      await route.abort().catch(() => {});
    }
  };
  await page.route(mask, handler);
  const timer = setTimeout(() => done.reject(Error('No authenticated read')), 15000);
  try {
    const [statuses] = await Promise.all([
      done.promise,
      page.reload({ waitUntil: 'domcontentloaded' }),
    ]);
    assert.deepEqual(statuses, [503, 200]);
  } finally {
    clearTimeout(timer);
    await page.unroute(mask, handler);
  }
  await button(page, 'Direct messages').click();
  await list(page, ['LabWest', 'LabSouth']);
}
module.exports.checkRecovery = checkRecovery;

// Supply a disposable account-side fixture that updates the South -> North
// pair and emits normal account events. Never inject Fluxer relationships.
module.exports.changes = async function changes(north,south,change) {
  for (const [page,name] of [[north,'LabNorth'],[south,'LabSouth']]) {
    assert.equal(new URL(page.url()).origin,'https://127.0.0.1:18443');
    assert((await page.locator('body').innerText()).includes(name));
  }
  const elapsed=[];
  async function check(state,expected) {
    const start=Date.now();
    await change(state);
    await Promise.all([north,south].map((page,i)=>text(page,expected[i]).waitFor({timeout:12500})));
    elapsed.push(Date.now()-start);
  }
  const pending=async()=>Promise.all([north,south].map(p=>text(p,/^Pending/).click()));
  const request=()=>check('pending',['Incoming friend requests — 1','Outgoing friend requests — 1']);
  await pending();
  await request();
  await check('none',['No pending requests','No pending requests']);
  await request();
  await Promise.all([north,south].map(p=>text(p,'All').click()));
  await check('accepted',['All friends — 2','All friends — 1']);
  await list(north,['LabWest','LabSouth']);
  await list(south,['LabNorth']);
  const start=Date.now();
  await change('none');
  await text(north,'All friends — 1').waitFor({timeout:12500});
  await list(north,['LabWest']);
  await text(south,'All friends — 1').waitFor({state:'hidden',timeout:12500});
  elapsed.push(Date.now()-start);
  return elapsed;
};

module.exports.remove = async function remove(north,south) {
  await list(north,['LabWest','LabSouth']);
  await list(south,['LabNorth']);
  await north.bringToFront();
  await text(north,'LabSouth').last().click({button:'right'});
  await text(north,'Remove friend').click();
  await text(north,'Remove LabSouth from your friends?').waitFor();
  await text(north,'Remove friend').click();
  await list(north,['LabWest']);
  await text(south,'All friends — 1').waitFor({state:'hidden',timeout:12500});
};
