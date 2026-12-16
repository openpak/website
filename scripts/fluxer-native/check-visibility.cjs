// SPDX-License-Identifier: AGPL-3.0-or-later
// Run after check-friends.exercise with disposable lab accounts only.
const assert=require('node:assert/strict');
const send=async (p,command)=>{
const rows=p.locator('[id^="chat-messages-"]')
const before=await rows.last().getAttribute('id')
await p.locator('[contenteditable=true]').last().click()
await p.keyboard.insertText(command)
await p.keyboard.press('Enter')
await p.waitForFunction(before=>{const row=[...document.querySelectorAll('[id^="chat-messages-"]')].at(-1);return row&&row.id!==before&&row.innerText.startsWith('CalendarLab')},before,{timeout:10000})
return await rows.last().innerText()
};
module.exports=async function checkVisibility(page,south,friends){
  for(const p of [page,south]) assert.equal(new URL(p.url()).origin,'https://127.0.0.1:18443');
  const view=async expected=>{
    await page.reload();
    await friends.list(page,['LabWest','LabSouth']);
    await friends.text(page,'LabSouth').last().click({timeout:3000});
    await page.waitForFunction(()=>document.body.innerText.includes('User profile: LabSouth'),null,{timeout:6000});
    await page.waitForTimeout(700);
    const text=await page.locator('body').innerText();
    assert.equal(text.includes('Playing now · Stardew Valley · Switch'),expected);
    assert.equal(text.includes('Trial Kart · Switch · 1h 25m'),expected);
    await page.keyboard.press('Escape');
  };
  await view(true);
  await friends.text(south,'CalendarLab').first().click({timeout:3000});
  await south.waitForTimeout(800);
  assert.match(await send(south,'!visibility nobody'),/Saved/);
  await view(false);
  const prompt=await send(south,'!visibility friends');
  const cmd=prompt.match(/!visibility friends confirm [a-f0-9]{24}/)?.[0];
  assert(cmd);
  await view(false);
  assert.match(await send(south,cmd),/Saved/);
  assert.match(await send(south,cmd),/expired/);
  await view(true);
};
