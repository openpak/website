// SPDX-License-Identifier: AGPL-3.0-or-later
// Two synthetic sessions, one Trial Kart fixture. Never point at a live instance.
const assert=require('node:assert/strict');
module.exports=async function checkGroupActions(north,south) {
  for (const p of [north,south]) {
    assert.equal(new URL(p.url()).origin,'https://127.0.0.1:18443');
    assert((await p.locator('body').innerText()).includes('Message @CalendarLab'));
  }
  const last=p=>p.locator('[id^="chat-messages-"]').last();
  async function command(p,text) {
    await p.bringToFront();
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
  async function choose(p,index) {
    await p.bringToFront();
    const row=last(p);
    const prev=await row.getAttribute('id');
    const control=row.locator('[aria-label*=": 1 reaction"]').nth(index);
    await control.hover({timeout:10000});
    await p.waitForTimeout(500);
    await control.click({timeout:5000});
    await p.waitForFunction(prev=>[...document.querySelectorAll('[id^="chat-messages-"]')].at(-1).id!==prev,
      prev,{timeout:15000});
    return row.innerText();
  }
  assert.match(await command(north,'!lobby games kart'),/Trial Kart/);
  assert.match(await choose(north,0),/Choose group size/);
  assert.match(await choose(north,1),/Public group preview/);
  assert.match(await command(south,'!lobbies'),/No active groups/);
  assert.match(await choose(north,0),/Public group hosted/);
  assert.match(await command(south,'!lobbies'),/1\/4/);
  assert.match(await choose(south,0),/Join\?/);
  assert.match(await choose(south,1),/Cancelled/);
  assert.match(await command(north,'!lobbies'),/1\/4/);
  assert.match(await command(south,'!lobbies'),/Trial Kart/);
  assert.match(await choose(south,0),/Join\?/);
  assert.match(await choose(south,0),/Joined/);
  assert.match(await command(north,'!lobbies'),/2\/4/);
  assert.match(await command(south,'!lobbies'),/2\/4/);
  assert.match(await choose(south,0),/Leave\?/);
  assert.match(await choose(south,0),/Left the group/);
  assert.match(await command(north,'!lobbies'),/1\/4/);
  assert.match(await choose(north,0),/Close for everyone\?/);
  assert.match(await choose(north,0),/Closed the group/);
  assert.match(await command(south,'!lobbies'),/No active groups/);
};
