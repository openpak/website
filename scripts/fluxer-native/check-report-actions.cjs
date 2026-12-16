// SPDX-License-Identifier: AGPL-3.0-or-later
// Two synthetic sessions, one Trial Kart fixture. Never point at a live instance.
const assert=require('node:assert/strict');
module.exports=async function checkReportActions(north,south) {
  for (const p of [north,south]) {
    assert.equal(new URL(p.url()).origin,'https://127.0.0.1:18443');
    assert((await p.locator('body').innerText()).includes('Message @CalendarLab'));
  }
  const last=p=>p.locator('[id^="chat-messages-"]').last();
  async function command(p,text) {
    const row=last(p);
    const prev=await row.getAttribute('id');
    await p.locator('[contenteditable=true]').last().click();
    await p.keyboard.insertText(text);
    await p.keyboard.press('Enter');
    await p.waitForFunction(prev=>{
      const el=[...document.querySelectorAll('[id^="chat-messages-"]')].at(-1);
      return el.id!==prev&&el.innerText.startsWith('CalendarLab');
    },prev,{timeout:15000});
    return row.innerText();
  }
  async function choose(p,name) {
    const row=last(p);
    const prev=await row.getAttribute('id');
    const control=row.locator('[aria-label^="'+name+': 1 reaction"]');
    await control.hover({timeout:10000});
    await p.waitForTimeout(500);
    await control.click({timeout:5000});
    await p.waitForFunction(prev=>[...document.querySelectorAll('[id^="chat-messages-"]')].at(-1).id!==prev,
      prev,{timeout:15000});
    return row.innerText();
  }
  async function report(p,number,emoji,device,expected) {
    await p.bringToFront();
    assert.match(await command(p,'!games kart'),/Trial Kart/);
    const grid=await choose(p,'one');
    assert.match(grid,/Choose your setup/);
    assert.match(grid,/Harbor · Linux/);
    const prompt=await choose(p,number);
    assert(prompt.includes(device+' · Did online play work?'));
    assert.match(prompt,/replaces your previous vote/);
    const receipt=(await choose(p,emoji)).replace(/\s+/g,' ');
    assert(receipt.includes('Saved · '+device));
    assert(receipt.includes(expected));
    assert(!receipt.includes('!result'));
    assert(await last(p).isVisible());
  }
  await report(north,'four','thumbsup','Harbor · Linux','Player reports · 1 0');
  await report(south,'four','thumbsdown','Harbor · Linux','Player reports · 1 1');
  await report(north,'four','thumbsdown','Harbor · Linux','Player reports · 0 2');
  await report(south,'one','thumbsup','Switch','Player reports · 1 0');
};
