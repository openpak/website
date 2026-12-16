// SPDX-License-Identifier: AGPL-3.0-or-later
// Run after check-friends.exercise with disposable lab accounts only.
const assert=require('node:assert/strict');
const send=async (p,command)=>{
  await p.bringToFront();
  const rows=p.locator('[id^="chat-messages-"]')
  const before=await rows.last().getAttribute('id')
  await p.locator('[contenteditable=true]').last().click()
  await p.keyboard.insertText(command)
  await p.keyboard.press('Enter')
  await p.waitForFunction(before=>{const row=[...document.querySelectorAll('[id^="chat-messages-"]')].at(-1);return row&&row.id!==before&&row.innerText.startsWith('CalendarLab')},before,{timeout:10000})
  return await rows.last().innerText()
};
module.exports=async function checkVisibility(page,south,friends,{afterVisible}={}){
  for(const p of [page,south]) assert.equal(new URL(p.url()).origin,'https://127.0.0.1:18443');
  const view=async expected=>{
    await page.bringToFront();
    await page.reload();
    await friends.list(page,['LabWest','LabSouth']);
    await page.waitForTimeout(1400);
    await friends.text(page,'LabSouth').last().click({timeout:3000});
    await page.waitForFunction(()=>document.body.innerText.includes('User profile: LabSouth'),null,{timeout:6000});
    await page.waitForTimeout(700);
    const text=await page.locator('body').innerText();
    assert.equal(text.includes('Playing now · Stardew Valley · Switch'),expected);
    assert.equal(text.includes('Trial Kart · Switch · 1h 25m'),expected);
    await page.keyboard.press('Escape');
  };
  await view(false);
  if (!(await south.locator('body').innerText()).includes('Message @CalendarLab')) await friends.text(south,'CalendarLab').first().click({timeout:3000});
  await south.waitForTimeout(800);
  const last=south.locator('[id^="chat-messages-"]').last();
  async function step(icon,expected) {
    await south.bringToFront();
    const before=await last.getAttribute('id');
    if (!icon) {
      await south.locator('[contenteditable=true]').last().click();
      await south.keyboard.insertText('Hi');
      await south.keyboard.press('Enter');
    } else {
      const control=last.locator('[aria-label^="'+icon+': 1 reaction"]').first();
      await control.hover({timeout:15000});
      await south.waitForTimeout(500);
      await control.click();
    }
    await south.waitForFunction(([id,want])=>{
      const row=[...document.querySelectorAll('[id^="chat-messages-"]')].at(-1);
      return row && row.id!==id && row.innerText.includes(want);
    },[before,expected],{timeout:20000});
    assert.doesNotMatch(await last.innerText(),/[a-f0-9]{24}/);
  }
  await south.bringToFront();
  await step(null,'OpenPak  ·  Pakka');
  await step('lock','Friends  ·  Current');
  await step('identification_card','Show games on your Fluxer profile?');
  await view(false);
  await step('white_check_mark','Saved');
  await view(true);
  if (afterVisible) await afterVisible(view);
  await south.bringToFront();
  assert.match(await send(south,'!visibility nobody'),/Saved/);
  await view(false);
  const prompt=await send(south,'!visibility friends');
  const cmd=prompt.match(/!visibility friends confirm [a-f0-9]{24}/)?.[0];
  assert(cmd);
  await view(false);
  assert.match(await send(south,cmd),/Saved/);
  assert.match(await send(south,cmd),/expired/);
  await view(false);
};
