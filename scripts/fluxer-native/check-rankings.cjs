// SPDX-License-Identifier: AGPL-3.0-or-later
// Only run against the disposable two-account fixture with the Trial Kart catalogue entry.
const assert=require('node:assert/strict');

module.exports=async function checkRankings(page,{isolated}={}) {
  assert.equal(isolated,true);
  assert.match(page.url(), /^https:\/\/127\.0\.0\.1:18443\/channels\/@me\/[0-9]+$/);
  const text=await page.locator('body').innerText();
  assert(text.includes('Message @CalendarLab') && text.includes("LabNorth"));
  const last=page.locator('[id^="chat-messages-"]').last();
  async function step(icon,expected,message) {
    const before=await last.getAttribute('id');
    if (message) {
      await page.locator('[contenteditable=true]').last().click();
      await page.keyboard.insertText(message);
      await page.keyboard.press('Enter');
    } else {
      const control=last.locator('[aria-label^="'+icon+': 1 reaction"]').first();
      await control.hover({timeout:9500});
      await page.waitForTimeout(500);
      await control.click();
    }
    await page.waitForFunction(([id,want])=>{
      const row=[...document.querySelectorAll('[id^="chat-messages-"]')].at(-1);
      return row && row.id!==id && row.innerText.includes(want);
    },[before,expected],{timeout:17000});
  }
  await page.bringToFront();
  await step(null,'OpenPak  ·  Pakka','Hi');
  await step('bar_chart','Trial Kart');
  await step('mag_right','Cancel search');
  await step(null,'Trial Kart','kart switch');
  await step('one','Time trial');
  await step('one','1:23.456');
  assert.match(await last.innerText(),/You/);
  assert.doesNotMatch(await last.innerText(),/HiddenName/);
  await step('leftwards_arrow_with_hook','Time trial');
  await step('leftwards_arrow_with_hook','Trial Kart');
}
