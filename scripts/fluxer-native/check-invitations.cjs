// SPDX-License-Identifier: AGPL-3.0-or-later
// Only run against the disposable two-account fixture with one disposable invitation.
const assert=require('node:assert/strict');

module.exports=async function checkInvitations(page,{isolated}={}) {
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
  await step('incoming_envelope','Game invitations');
  assert.doesNotMatch(await last.innerText(),/Private Name|lab-private/);
  await step('one','Decline this game invitation');
  await step('leftwards_arrow_with_hook','Game invitations');
  await step('one','Decline this game invitation');
  await step('white_check_mark','Invitation declined.');
  await step('arrows_counterclockwise','No pending invitations');
}
