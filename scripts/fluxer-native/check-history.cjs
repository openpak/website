// SPDX-License-Identifier: AGPL-3.0-or-later
// Only run against the disposable two-account fixture with the Trial Kart catalogue entry.
const assert=require('node:assert/strict');

module.exports=async function checkHistory(page,{isolated,linked=false}={}) {
  assert.equal(isolated,true);
  assert.match(page.url(), /^https:\/\/127\.0\.0\.1:18443\/channels\/@me\/[0-9]+$/);
  const text=await page.locator('body').innerText();
  assert(text.includes('Message @CalendarLab') && text.includes(linked?'LabSouth':'LabNorth'));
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
  await step('trophy',linked?'Page 1 of 2':'No PS3 trophy profile linked');
  if (linked) {
    await step('arrow_right','Page 2 of 2');
    assert.equal((await last.innerText()).split('NPWR00001_00').length,2);
    await step('arrow_left','Page 1 of 2');
    return;
  }
  await step('house','OpenPak  ·  Pakka');
  await step('clock3','Trial Kart · Switch');
  await step('one','OpenVerse · Mario Kart 8 Deluxe');
  await step('video_game','Choose your setup');
  assert.match(await last.innerText(),/Trial Kart/);
};
