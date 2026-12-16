// SPDX-License-Identifier: AGPL-3.0-or-later
// Only run against the disposable two-account fixture with a synthetic two-version save.
const assert=require('node:assert/strict');

module.exports=async function checkSaves(page,{isolated}={}) {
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
  await step('floppy_disk','Trial Kart');
  assert.match(await last.innerText(),/1.0 KiB/);
  await step('one','Backup versions');
  const details=await last.innerText();
  for (const label of ['Current','Pinned','Conflict','512 B']) assert(details.includes(label));
  assert.doesNotMatch(details,/lab-private|997781/);
  await step('arrows_counterclockwise','Backup versions');
  await step('leftwards_arrow_with_hook','Trial Kart');
}
