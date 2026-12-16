// SPDX-License-Identifier: AGPL-3.0-or-later
// Run only with an isolated network and a disposable instance. The launcher
// owns the Flatpak profile and browser pairing. Never attach a real profile.
const assert = require('node:assert/strict');

module.exports = async function checkFlatpak(page, {instance, isolated, capture} = {}) {
  assert.equal(isolated, true);
  assert.equal(instance, 'https://127.0.0.1:18443');
  const last = page.locator('[id^="chat-messages-"]').last();
  const home = /OpenPak  ·  Pakka/;
  async function checkSession() {
    assert.match(page.url(), /^fluxer-app:\/\/app\/channels\/@me\/[0-9]+$/);
    const text = await page.locator('body').innerText();
    assert(text.includes('Message @CalendarLab') && text.includes('LabNorth'));
    assert.equal(await page.evaluate(() => navigator.onLine), true);
  }
  async function step(icon, expected, message = 'Hi') {
    await checkSession();
    const before = await last.getAttribute('id');
    if (icon) {
      const control = last.locator('[aria-label^="' + icon + ': 1 reaction"]').first();
      await control.hover({timeout:15000});
      await page.waitForTimeout(500);
      await control.click({timeout:15000});
    } else {
      await page.locator('[contenteditable=true]').last().click();
      await page.keyboard.insertText(message);
      await page.keyboard.press('Enter');
    }
    await page.waitForFunction(([id,pattern]) => {
      const row = [...document.querySelectorAll('[id^="chat-messages-"]')].at(-1);
      return row && row.id !== id && new RegExp(pattern,'i').test(row.innerText);
    }, [before, expected.source], {timeout:25000});
    assert.match(await last.innerText(), expected);
  }

  await step(null, home);
  await last.locator('[aria-label*=": 1 reaction"]').nth(7).waitFor({timeout:15000});
  if (capture) await capture(last);
  for (const [icon, expected] of [
    ['busts_in_silhouette', /Public groups/],
    ['date', /Calendar/],
    ['bell', /Saved|No visible events/],
    ['video_game', /Online play/],
    ['globe_with_meridians', /OpenVerse · Choose a game/],
    ['clock3', /My play history/],
    ['trophy', /No PS3 trophy profile linked/],
    ['lock', /sharing|current game/i],
  ]) {
    await step(icon, expected);
    if (icon === 'video_game' || icon === 'globe_with_meridians') {
      assert.match(await last.innerText(), /Trial Kart/);
      await step('mag_right', /Cancel search/);
      await step(null, /No matching games/, 'Nonexistent fixture game');
      await step(null, expected, 'Trial Kart');
      assert.match(await last.innerText(), /Trial Kart/);
      if (icon === 'video_game') await step('one', /Choose your setup/);
    }
    if (icon === 'globe_with_meridians') {
      await step('one', /OpenVerse · Mario Kart 8 Deluxe · 1/);
      await step('star', /Latest/);
    }
    await step('house', home);
  }
  await step(null, home, '👋');
  await step('video_game', /Online play/);
  await step('mag_right', /Cancel search/);
  await step('house', home);
};
