// SPDX-License-Identifier: AGPL-3.0-or-later
// Run with disposable stock clients and the synthetic companion sources.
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
module.exports=async function checkAccount(north,south,friends){
  for(const p of [north,south]){
    assert.equal(new URL(p.url()).origin,'https://127.0.0.1:18443');
    await friends.text(p,'CalendarLab').first().click({timeout:4000});
    await p.waitForTimeout(800);
  }
  assert.match(await send(south,'!account'),/My OpenPak account/);
  assert.match(await send(south,'!account play'),/Trial Kart · Switch/);
  const first=await send(south,'!account trophies');
  assert.match(first,/810 points/);
  assert.match(first,/!account trophies 2/);
  const next=await send(south,'!account trophies 2');
  assert.match(next,/Page 2 of 2/);
  assert.equal(next.split('NPWR00001_00').length,2);
  assert.match(await send(north,'!account trophies'),/No PS3 trophy profile linked/);
  assert.match(await send(north,'!account trophies South'),/My OpenPak account/);
};
