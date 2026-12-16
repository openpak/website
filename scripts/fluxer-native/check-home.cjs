// SPDX-License-Identifier: AGPL-3.0-or-later
// Two synthetic sessions, one Trial Kart fixture. Never point at a live instance.
const assert=require('node:assert/strict');
module.exports=async function checkHome(north,south) {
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
    if (index<0) await row.locator('[aria-label^="house: 1 reaction"],[aria-label^="house_with_garden: 1 reaction"]').first().waitFor({timeout:8000});
    const control=row.locator('[aria-label*=": 1 reaction"]').nth(index);
    await control.hover({timeout:10000});
    await p.waitForTimeout(500);
    await control.click({timeout:5000});
    await p.waitForFunction(prev=>[...document.querySelectorAll('[id^="chat-messages-"]')].at(-1).id!==prev,
      prev,{timeout:15000});
    return row.innerText();
  }
  const root=/OpenPak  ·  Pakka/;
  assert.match(await command(south,'Hi'),root);
  for (const [index, section] of [[3,/Online play/],[4,/OpenVerse/]]) {
    assert.match(await choose(south,index),section);
    assert.match(await choose(south,-2),/Cancel search/);
    assert.match(await command(south,'Trial Kart'),section);
    assert.match(await choose(south,0),index===3?/Choose your setup/:/Popular/);
    assert.match(await choose(south,-1),root);
  }
  for (const [index,expected] of [
    [0,/Public groups/],[1,/Calendar/],[2,/Saved|No visible events/],
    [3,/Online play/],[4,/OpenVerse · Choose a game/],[5,/Trial Kart/],
    [6,/810 points/],[7,/sharing|current game/i],
  ]) {
    assert.match(await choose(south,index),expected);
    if (index===3) {
      assert.match(await choose(south,0),/Choose your setup/);
      assert.match(await choose(south,-2),/OpenVerse/);
    }
    if (index===4) {
      assert.match(await choose(south,0),/OpenVerse/);
      assert.match(await choose(south,0),/Latest/);
    }
    assert.match(await choose(south,-1),root);
  }
  assert.match(await command(north,'!help'),root);
  assert.match(await choose(north,6),/No PS3 trophy profile linked/);
};
