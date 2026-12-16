// SPDX-License-Identifier: AGPL-3.0-or-later
// Run only with the offline demo OpenVerse store and synthetic north client.
const assert = require('node:assert/strict');

module.exports = async function checkVerse(page) {
  async function send(command) {
    assert.equal(new URL(page.url()).origin, 'https://127.0.0.1:18443');
    assert((await page.locator('body').innerText()).includes('Message @CalendarLab'));
    const last = page.locator('[id^="chat-messages-"]').last();
    const before = await last.getAttribute('id');
    await page.locator('[contenteditable=true]').last().click();
    await page.keyboard.insertText('!verse ' + command);
    await page.keyboard.press('Enter');
    await page.waitForFunction(old => {
      const row = [...document.querySelectorAll('[id^="chat-messages-"]')].at(-1);
      return row && row.id !== old && row.innerText.startsWith('CalendarLab');
    }, before, {timeout:10000});
    return last.innerText();
  }

  const preview = await send('#english draft Test the demo discussion');
  assert.match(preview, /Public OpenVerse post/);
  const publish = preview.match(/!verse (publish [0-9a-f]{16})/)[1];
  const posted = await send(publish);
  assert.match(posted, /Published publicly/);
  const root = posted.match(/post ([a-zA-Z0-9_-]+)/)[1];
  assert.match(await send(publish), /already used/);
  const reply = await send('#english spoiler-reply ' + root + ' Hidden demo ending');
  assert.match(reply, /Public OpenVerse reply/);
  assert.match(await send(reply.match(/!verse (publish [0-9a-f]{16})/)[1]), /Published publicly/);
  const thread = await send('#english thread ' + root);
  assert.match(thread, /Spoiler hidden/);
  assert.doesNotMatch(thread, /Hidden demo ending/);
  assert.match(thread, /1 reply/);
  assert.match(await send('#english reveal ' + root), /Hidden demo ending/);
};
