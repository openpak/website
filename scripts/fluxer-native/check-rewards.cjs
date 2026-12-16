// SPDX-License-Identifier: AGPL-3.0-or-later
// Isolated stock clients with synthetic wallets and a private rewards instance.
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
module.exports=async function checkRewards(north,south,friends){
  for(const p of [north,south]){
    assert.equal(new URL(p.url()).origin,'https://127.0.0.1:18443');
    await friends.text(p,'CalendarLab').first().click({timeout:4000});
    await p.waitForTimeout(800);
  }
  assert.match(await send(south,'!account'),/!account rewards/);
  const a=await send(south,'!account rewards');
  assert.match(a,/27 points · 42 earned all time/);
  assert.match(a,/!account rewards 2/);
  assert.match(await send(south,'!account rewards 2'),/Page 2 of /);
  const b=await send(north,'!account rewards');
  assert.match(b,/0 points · 0 earned all time/);
  assert.doesNotMatch(a+b,/aaaaaaaa-|bbbbbbbb-|synthetic-summary/);
  assert.match(await send(north,'!account rewards South'),/My OpenPak account/);
};
