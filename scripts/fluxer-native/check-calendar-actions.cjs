// SPDX-License-Identifier: AGPL-3.0-or-later
// Use only the isolated calendar fixture with its two disposable sessions.
const assert=require('node:assert/strict');
module.exports=async function checkCalendarActions(north,south,schedule){
  const rows=p=>p.locator('[id^="chat-messages-"]');
  const live=p=>rows(p).filter({hasText:'Live now · Splatoon 3 · Splatfest'}).count();
  const send=async(p,text)=>{
    await p.bringToFront();
    const previous=await rows(p).last().getAttribute('id');
    await p.locator('[contenteditable=true]').last().click();
    await p.keyboard.insertText(text);
    await p.keyboard.press('Enter');
    await p.waitForFunction(id=>{
      const row=[...document.querySelectorAll('[id^="chat-messages-"]')].at(-1);
      return row && row.id!==id && row.innerText.startsWith('CalendarLab');
    },previous,{timeout:10000});
    return rows(p).last().innerText();
  };
  const react=async(p,expected)=>{
    const row=rows(p).last();
    const previous=await row.getAttribute('id');
    const control=row.locator('[aria-label^="one: 1 reaction"]');
    await control.hover({timeout:5000});
    await p.waitForTimeout(500);
    await control.click({timeout:5000});
    await p.waitForFunction(id=>[...document.querySelectorAll('[id^="chat-messages-"]')].at(-1)?.id!==id,previous,{timeout:10000});
    assert.match(await row.innerText(),expected);
  };
  for (const p of [north,south]){
    assert.equal(new URL(p.url()).origin,'https://127.0.0.1:18443');
    assert((await p.locator('body').innerText()).includes('Message @CalendarLab'));
  }
  const before=await live(north),other=await live(south);
  await schedule();
  await north.waitForTimeout(700);
  assert.match(await send(north,'!events'),/Tap a number/);
  await react(north,/Saved/);
  assert.match(await send(south,'!reminders'),/No visible events/);
  assert.match(await send(south,'!events'),/Tap a number/);
  await react(south,/Saved/);
  assert.match(await send(south,'!reminders'),/cancel its reminder/);
  await react(south,/Reminder removed/);
  assert.match(await send(south,'!reminders'),/No visible events/);
  assert.match(await send(north,'!reminders'),/cancel its reminder/);
  await north.waitForTimeout(73000);
  assert.equal(await live(north),before+1);
  assert.equal(await live(south),other);
};
