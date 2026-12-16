// SPDX-License-Identifier: AGPL-3.0-or-later
// Two stock English clients in an isolated Pakka DM with a fresh Chat database.
const assert=require('node:assert/strict');
module.exports=async function checkEventGroups(north,south,schedule){
  for(const p of [north,south]){
    assert.equal(new URL(p.url()).origin,'https://127.0.0.1:18443');
    assert((await p.locator('body').innerText()).includes('Message @CalendarLab'));
  }
  const send=async (p,command)=>{
    const rows=p.locator('[id^="chat-messages-"]')
    const before=await rows.last().getAttribute('id')
    await p.locator('[contenteditable=true]').last().click()
    await p.keyboard.insertText(command)
    await p.keyboard.press('Enter')
    await p.waitForFunction(before=>{const row=[...document.querySelectorAll('[id^="chat-messages-"]')].at(-1);return row&&row.id!==before&&row.innerText.startsWith('CalendarLab')},before,{timeout:10000})
    return await rows.last().innerText()
    };
  // The isolated feed exposes special/searchtest with a controlled end.
  const command='!lobby event 1ccb91c44047';
  const end=await schedule();
  assert.match(await send(north,'!lobby events'),/!lobby event 1ccb91c44047/);
  assert.match(await send(north,command),/Host a group/);
  const draft=await send(north,command+' 4 Friendly race');
  const confirm=draft.match(/!lobby confirm [a-f0-9]{32}/)?.[0];
  assert(confirm);
  assert.match(await send(south,confirm),/expired/);
  assert.match(await send(north,confirm),/Public group hosted/);
  const groups=await send(south,command);
  assert.match(groups,/Friendly race/);
  const id=groups.match(/!lobby join ([0-9]+)/)?.[1];
  assert(id);
  assert.match(await send(south,'!lobby join '+id),/Joined/);
  assert.match(await send(north,command),/2\/4/);
  await north.waitForTimeout(Math.max(0,end-Date.now())+1500);
  assert.match(await send(north,command),/not live/);
  assert.doesNotMatch(await send(south,'!lobbies'),/Friendly race/);
  assert.match(await send(south,'!lobby join '+id),/unavailable/);
};
