// SPDX-License-Identifier: AGPL-3.0-or-later
// Only run against the disposable four-server fixture with public and private rooms.
const assert=require('node:assert/strict');

module.exports=async function checkServers(page,{isolated}={}) {
  assert.equal(isolated,true);
  assert.match(page.url(), /^https:\/\/127\.0\.0\.1:18443\/channels\/@me\/[0-9]+$/);
  const text=await page.locator('body').innerText();
  assert(text.includes('Message @CalendarLab') && text.includes('LabNorth'));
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
  await step('joystick','3/4 servers responding');
  const list=await last.innerText();
  assert.match(list,/Pico Park/);
  assert.match(list,/Duck Game/);
  assert.doesNotMatch(list,/secret|alice|bob|ARMS|missing/);
  await step('mag_right','Send a game title');
  await step(null,'Pico Park','pico');
  assert.doesNotMatch(await last.innerText(),/Duck Game/);
  await step('one','Room 2');
  const rooms=await last.innerText();
  assert.match(rooms,/2\/8 seats/);
  assert.match(rooms,/2\/2 seats/);
  assert.match(rooms,/Full/);
  assert.doesNotMatch(rooms,/secret|alice|bob|Room 3|1\/7/);
  await step('arrows_counterclockwise','Room 2');
  await step('leftwards_arrow_with_hook','Tap a number');
  await step('busts_in_silhouette','Public groups');
};
