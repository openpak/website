// SPDX-License-Identifier: AGPL-3.0-or-later
// Only run against the disposable OpenVerse fixture. This publishes a test attachment.
const assert=require('node:assert/strict');

module.exports=async function checkDiscussionMedia(page,{isolated,video=false}={}) {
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
  const ext=video?'mp4':'gif';
  if(video) await step('see_no_evil','Spoiler on');
  await page.locator('[aria-label="Open menu"]').last().click();
  const [picker]=await Promise.all([page.waitForEvent('filechooser'),page.getByText('Upload file',{exact:true}).click()]);
  await picker.setFiles('/lab/runtime/clip-test.'+ext);
  await page.getByText('clip-test.'+ext,{exact:true}).last().waitFor();
  const body='Demo attachment '+Date.now();
  await step(null,'Private preview',body);
  await step('white_check_mark','Published publicly');
  await step('globe_with_meridians',video?'Spoiler hidden':body);
  await step('one','Discussion');
  if(video) {
    assert(!(await last.innerText()).includes('Copy video'));
    assert.equal(await last.locator('video,[aria-label^="paperclip:"]').count(),0);
    await step('eye',body);
  }
  assert((await last.innerText()).includes(body));
  await step('paperclip','Discussion');
  if(video) {
    await last.locator('[aria-label="Play video"]').click({timeout:8000});
    await page.waitForFunction(()=>{
      const player=[...document.querySelectorAll('[id^="chat-messages-"]')].at(-1)?.querySelector('video');
      return player?.videoWidth>0 && player.currentTime>0 && !player.error;
    },null,{timeout:8000});
  } else {
    const img=last.locator('img[src*="openverse.gif"]').first();
    await img.waitFor({timeout:8000});
    assert(await img.evaluate(async el=>{await el.decode();return el.naturalWidth>0;}));
  }
  await step('leftwards_arrow_with_hook',video?'Spoiler hidden':body);
};
