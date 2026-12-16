// SPDX-License-Identifier: AGPL-3.0-or-later
// Only run against the disposable OpenVerse fixture. This publishes a test reply.
const assert=require('node:assert/strict');

module.exports=async function checkThreads(page,{isolated,reactions=false}={}) {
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
  await step('globe_with_meridians','OpenVerse · Choose');
  await step('one','New post');
  assert.match(await last.innerText(),/Mario Kart 8 Deluxe/);
  await step('one','Discussion');
  if (reactions) {
    await step('one','Public OpenVerse reaction');
    assert.match(await last.innerText(),/Demo post/);
    await step('fire','Added');
    await step('leftwards_arrow_with_hook','Discussion');
    await step('one','Remove yours');
    assert.match(await last.innerText(),/Remove yours\s*·\s*1/);
    await step('fire','Removed');
    await step('leftwards_arrow_with_hook','Discussion');
    await step('one','Public OpenVerse reaction');
    assert.doesNotMatch(await last.innerText(),/Remove yours/);
    return;
  }
  await step('pencil','Reply in OpenVerse');
  await step('see_no_evil','Spoiler on');
  const body='Demo reply '+Date.now();
  await step(null,'Private preview',body);
  assert.match(await last.innerText(),/reply to/);
  await step('white_check_mark','Published publicly');
  await step('globe_with_meridians','Spoiler hidden');
  assert(!(await last.innerText()).includes(body));
  await step('eye',body);
  assert.match(await last.innerText(),/Demo post/);
};
