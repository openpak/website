// SPDX-License-Identifier: AGPL-3.0-or-later
// Only run against the disposable disposable rewards instance. This claims a test mission.
const assert=require('node:assert/strict');

module.exports=async function checkMissions(page,{isolated,earned=false}={}) {
  assert.equal(isolated,true);
  assert.match(page.url(), /^https:\/\/127\.0\.0\.1:18443\/channels\/@me\/[0-9]+$/);
  const text=await page.locator('body').innerText();
  assert(text.includes('Message @CalendarLab') && text.includes(earned?'LabSouth':'LabNorth'));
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
  await step('gift',earned?'27 points · 42 earned all time':'0 points · 0 earned all time');
  assert.doesNotMatch(await last.innerText(),/!account claim|[0-9a-f]{32}/);
  if (!earned) {
    assert.doesNotMatch(await last.innerText(),/review a reward/);
    return;
  }
  await step('arrow_right','Page 2 of');
  await step('arrow_left','Page 1 of');
  await step('one','Claim this mission');
  assert.match(await last.innerText(),/3 points/);
  await step('leftwards_arrow_with_hook','27 points · 42 earned all time');
  await step('one','Claim this mission');
  await step('white_check_mark','Balance · 30 points');
  await step('gift','30 points · 45 earned all time');
  assert.doesNotMatch(await last.innerText(),/review a reward|!account claim|[0-9a-f]{32}/);
};
