// SPDX-License-Identifier: AGPL-3.0-or-later
// Touch-enabled Chromium, disposable LabNorth only. Begin in the test bot
// conversation with a prior message. This does not test a native phone app.
const assert = require('node:assert/strict');

module.exports = async function checkTouch(page, {isolated} = {}) {
  assert.equal(isolated, true);
  assert.match(page.url(), /^https:\/\/127\.0\.0\.1:18443\/channels\/@me\/[0-9]+$/);
  assert(await page.evaluate(() => navigator.maxTouchPoints > 0 && innerWidth <= 420));
  assert((await page.locator('body').innerText()).includes('LabNorth'));
  const composer = page.locator('[contenteditable=true][aria-label="Message @CalendarLab"]');
  const row = page.locator('[id^="chat-messages-"]').last();
  const home = 'OpenPak  ·  Pakka';
  async function step(input, expected) {
    const before = await row.getAttribute('id');
    if (input.message) {
      await composer.tap();
      await page.keyboard.insertText(input.message);
      await page.locator('[aria-label="Send message"]').tap();
    } else {
      const button = row.locator('[aria-label^="' + input.icon + ': 1 reaction"]').first();
      await button.waitFor({timeout:15000});
      const box = await button.boundingBox();
      assert(box && box.x >= 0 && box.x + box.width <= page.viewportSize().width);
      await button.tap();
    }
    await page.waitForFunction(([id, title]) => {
      const last = [...document.querySelectorAll('[id^="chat-messages-"]')].at(-1);
      return last && last.id !== id && last.innerText.includes(title);
    }, [before, expected], {timeout:25000});
  }
  await step({message:'Hi'}, home);
  for (const [icon, section, result] of [
    ['video_game', 'Online play · Choose a game', 'Choose your setup'],
    ['globe_with_meridians', 'OpenVerse · Choose a game', 'OpenVerse · Mario Kart 8 Deluxe · 1'],
  ]) {
    await step({icon}, section);
    await step({icon:'mag_right'}, 'Cancel search');
    await step({message:'Trial Kart'}, section);
    await step({icon:'one'}, result);
    await step({icon:'house'}, home);
  }
};
