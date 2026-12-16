// SPDX-License-Identifier: AGPL-3.0-or-later
// Offline OpenVerse demo only. The caller seeds three ordinary posts and
// one JPEG spoiler, then opens CalendarLab's DM in the stock English client.
const assert = require('node:assert/strict');

module.exports = async function checkPreviews(page, {png, gif, jpg, mp4}) {
  async function send(id, action = 'thread') {
    assert.match(id, /^[a-zA-Z0-9_-]+$/);
    assert.equal(new URL(page.url()).origin, 'https://127.0.0.1:18443');
    assert((await page.locator('body').innerText()).includes('Message @CalendarLab'));
    const last = page.locator('[id^="chat-messages-"]').last();
    const before = await last.getAttribute('id');
    await page.locator('[contenteditable=true]').last().click();
    await page.keyboard.insertText('!verse #english ' + action + ' ' + id);
    await page.keyboard.press('Enter');
    await page.waitForFunction(({before,id}) => {
      const row = [...document.querySelectorAll('[id^="chat-messages-"]')].at(-1);
      return row && row.id !== before && row.innerText.startsWith('CalendarLab') &&
        row.innerText.includes(id);
    }, {before,id}, {timeout:12000});
    return last;
  }
  async function image(id, ext, action) {
    const row = await send(id,action);
    const media = row.locator('img[src*="openverse.' + ext + '"]').first();
    await media.waitFor({timeout:5000});
    assert(await media.evaluate(async el => {await el.decode();return el.naturalWidth > 0;}));
  }
  const hidden = await send(jpg);
  assert.match(await hidden.innerText(),/Spoiler hidden/);
  assert.equal(await hidden.locator('video, img[src*="openverse."]').count(),0);
  await image(jpg,'jpg','reveal');
  await image(png,'png');
  await image(gif,'gif');
  const video = await send(mp4);
  await video.locator('[aria-label="Play video"]').click({timeout:5000});
  await page.waitForFunction(() => {
    const row = [...document.querySelectorAll('[id^="chat-messages-"]')].at(-1);
    const player = row?.querySelector('video');
    return player?.videoWidth > 0 && player.currentTime > 0 && !player.error;
  },null,{timeout:5000});
};
