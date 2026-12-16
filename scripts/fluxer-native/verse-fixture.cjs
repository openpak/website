// SPDX-License-Identifier: AGPL-3.0-or-later
// Only use a disposable profile in a network namespace with no external route.
const assert=require('node:assert/strict');

module.exports=async function verseFixture(page,{isolated,instance,touch=false}) {
  assert.equal(isolated,true);
  const url=page.url();
  if (instance!==undefined) {
    assert.equal(instance,'https://127.0.0.1:18443');
    assert.match(url,/^fluxer-app:\/\/app\/channels\/@me\/[0-9]+$/);
  } else {
    assert.match(url,/^https:\/\/127\.0\.0\.1:18443\/channels\/@me\/[0-9]+$/);
  }
  if(touch) assert(await page.evaluate(()=>navigator.maxTouchPoints>0 && innerWidth<=420));
  await page.bringToFront();
  const last=page.locator('[id^="chat-messages-"]').last();
  const composer=page.locator('[contenteditable=true][aria-label="Message @CalendarLab"]');
  async function step(icon,expected,message) {
    assert.equal(page.url(),url);
    assert(await composer.isVisible());
    assert((await page.locator('body').innerText()).includes('LabNorth'));
    const before=await last.getAttribute('id');
    if (message) {
      if(touch) await composer.tap();
      else await composer.click();
      await page.keyboard.insertText(message);
      if(touch) await page.locator('[aria-label="Send message"]').tap();
      else await page.keyboard.press('Enter');
    } else {
      const control=last.locator('[aria-label^="'+icon+': 1 reaction"]').first();
      await control.waitFor({timeout:15000});
      if(touch) {
        const box=await control.boundingBox();
        assert(box && box.x>=0 && box.x+box.width<=page.viewportSize().width);
        await control.tap();
      } else {
        await control.hover();
        await page.waitForTimeout(500);
        await control.click();
      }
    }
    await page.waitForFunction(([id,want])=>{
      const row=[...document.querySelectorAll('[id^="chat-messages-"]')].at(-1);
      return row && row.id!==id && row.innerText.includes(want);
    },[before,expected],{timeout:25000});
  }
  await step(null,'OpenPak  ·  Pakka','Hi');
  await step('globe_with_meridians','OpenVerse · Choose');
  await step('one','New post');
  assert.match(await last.innerText(),/Mario Kart 8 Deluxe/);
  return {last,step};
};
