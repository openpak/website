// SPDX-License-Identifier: AGPL-3.0-or-later
// Two stock English clients already in a disposable bot DM. The fixture
// has one Switch game, Trial Kart (ID 1), and only these two voters.
const assert = require('node:assert/strict');

module.exports = async function checkReports(north, south) {
  async function send(page, command, expected) {
    assert.equal(new URL(page.url()).origin, 'https://127.0.0.1:18443');
    assert((await page.locator('body').innerText()).includes('Message @CalendarLab'));
    const rows = page.locator('[id^="chat-messages-"]');
    const before = await rows.last().getAttribute('id');
    await page.locator('[contenteditable=true]').last().click();
    await page.keyboard.insertText(command);
    await page.keyboard.press('Enter');
    await page.waitForFunction(({before,expected}) => {
      const row = [...document.querySelectorAll('[id^="chat-messages-"]')].at(-1);
      return row && row.id !== before && row.innerText.includes('CalendarLab') &&
        row.innerText.replace(/\s+/g,' ').includes(expected);
    }, {before,expected}, {timeout:10000});
  }
  await send(north, '!games kart', '!game 1 Trial Kart');
  await send(north, '!result 1 switch worked', 'Saved · switch · worked');
  await send(south, '!result 1 switch failed', 'switch · 1 · 1');
  await send(north, '!result 1 switch failed', 'switch · 0 · 2');
  await send(south, '!result 1 harbor-linux worked', 'harbor-linux · 1 · 0');
  await send(north, '!game 1', 'harbor-linux · 1 · 0');
};
