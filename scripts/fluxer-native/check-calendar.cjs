// SPDX-License-Identifier: AGPL-3.0-or-later
// Disposable stock clients. The fixture starts special/searchtest 45 seconds
// after schedule() and the shared calendar starts with no reminders.
const assert=require('node:assert/strict');
module.exports=async function checkCalendar(north,south,schedule){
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
  const count=async p=>p.locator('[id^="chat-messages-"]').filter({hasText:'Live now · Splatoon 3 · Splatfest'}).count();
  const before=await count(north),other=await count(south);
  await schedule();
  const list=await send(north,'!events');
  const code=list.match(/!remind ([a-f0-9]{12})/)?.[1];
  assert.equal(code,'1ccb91c44047');
  assert.match(await send(north,'!remind '+code),/Saved/);
  assert.match(await send(north,'!reminders'),/!forget/);
  assert.match(await send(south,'!reminders'),/No visible events/);
  assert.match(await send(south,'!remind '+code),/Saved/);
  assert.match(await send(south,'!forget '+code),/removed/);
  await north.waitForTimeout(80000);
  assert.equal(await count(north),before+1);
  assert.equal(await count(south),other);
};
