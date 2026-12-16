// SPDX-License-Identifier: AGPL-3.0-or-later
// Only run against the disposable OpenVerse fixture. This publishes a test post.
const assert=require('node:assert/strict');

module.exports=async function checkCompose(page,{isolated,media=false}={}) {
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
  await step('pencil','New OpenVerse post');
  await step('see_no_evil','Spoiler on');
  await step(null,'Private preview','Cancel this fixture post');
  assert.match(await last.innerText(),/spoiler/);
  await step('x','Draft cancelled');
  await step('globe_with_meridians','New post');
  assert.doesNotMatch(await last.innerText(),/Cancel this fixture post/);
  await step('pencil','New OpenVerse post');
  if (media) {
    await page.locator('[aria-label="Open menu"]').last().click();
    const [picker]=await Promise.all([page.waitForEvent('filechooser'),page.getByText('Upload file',{exact:true}).click()]);
    await picker.setFiles('/lab/runtime/clip-test.gif');
    await page.getByText('clip-test.gif',{exact:true}).last().waitFor();
  }
  const body='Demo post '+Date.now();
  await step(null,'Private preview',body);
  const preview=await last.innerText();
  assert(preview.includes(body) && !preview.includes('!verse publish'));
  if(media)assert.match(preview,/image\/gif/);
  await step('white_check_mark','Published publicly');
  await step('globe_with_meridians',body);
  if(media)assert.match(await last.innerText(),/\[Image\]/);
};
