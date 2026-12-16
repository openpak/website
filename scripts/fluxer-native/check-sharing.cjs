// SPDX-License-Identifier: AGPL-3.0-or-later
// Private disposable LabNorth fixture only. Start and finish on Friends.
const assert=require('node:assert/strict');

module.exports=async function checkSharing(page,{isolated}={}) {
  assert.equal(isolated,true);
  assert.match(page.url(), /^https:\/\/127\.0\.0\.1:18443\/channels\/@me\/[0-9]+$/);
  const text=await page.locator('body').innerText();
  assert(text.includes('Message @CalendarLab') && text.includes('LabNorth'));
  const last=page.locator('[id^="chat-messages-"]').last();
  async function step(icon,expected) {
    const before=await last.getAttribute('id');
    if (!icon) {
      await page.locator('[contenteditable=true]').last().click();
      await page.keyboard.insertText('Hi');
      await page.keyboard.press('Enter');
    } else {
      const control=last.locator('[aria-label^="'+icon+': 1 reaction"]').first();
      await control.hover({timeout:15000});
      await page.waitForTimeout(500);
      await control.click();
    }
    await page.waitForFunction(([id,want])=>{
      const row=[...document.querySelectorAll('[id^="chat-messages-"]')].at(-1);
      return row && row.id!==id && row.innerText.includes(want);
    },[before,expected],{timeout:20000});
    assert.doesNotMatch(await last.innerText(),/[a-f0-9]{24}/);
  }
  await page.bringToFront();
  await step(null,'OpenPak  ·  Pakka');
  await step('lock','Friends  ·  Current');
  await step('globe_with_meridians','including non-friends');
  await step('leftwards_arrow_with_hook','Friends  ·  Current');
  await step('lock','Change to Nobody?');
  await step('white_check_mark','Nobody  ·  Current');
  assert.match(await last.innerText(),/Saved/);
  await step('busts_in_silhouette','Change to Friends?');
  await step('white_check_mark','Friends  ·  Current');
  assert.match(await last.innerText(),/Saved/);
};
