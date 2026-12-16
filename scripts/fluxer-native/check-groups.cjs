// SPDX-License-Identifier: AGPL-3.0-or-later
// Two stock English clients in an isolated Pakka DM with a fresh Chat database.
const assert=require('node:assert/strict');
module.exports=async function checkGroups(north,south){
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
  assert.match(await send(north,'!lobby games kart'),/Trial Kart.*!lobby host 1 4/);
  const draft=await send(north,'!lobby host 1 4 Friendly race');
  const confirm=draft.match(/!lobby confirm [a-f0-9]{32}/)?.[0];
  assert(confirm);
  assert.match(await send(south,confirm),/expired/);
  assert.match(await send(north,confirm),/Public group hosted/);
  assert.match(await send(north,confirm),/already used/);
  const list=await send(south,'!lobbies');
  assert.match(list,/Trial Kart · Friendly race/);
  const id=list.match(/!lobby join ([0-9]+)/)?.[1];
  assert(id);
  assert.match(await send(south,'!lobby join '+id),/Joined/);
  assert.match(await send(north,'!lobbies'),/2\/4/);
  assert.match(await send(south,'!lobby close '+id),/unavailable/);
  assert.match(await send(south,'!lobby leave '+id),/Left the group/);
  assert.match(await send(north,'!lobbies'),/1\/4/);
  assert.match(await send(north,'!lobby close '+id),/Closed the group/);
  assert.match(await send(south,'!lobbies'),/No active groups/);
};
