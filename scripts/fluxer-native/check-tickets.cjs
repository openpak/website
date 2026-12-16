// SPDX-License-Identifier: AGPL-3.0-or-later
// Isolated CalendarLab only. Creates a real private thread on the fixture.
const assert=require('node:assert/strict');

module.exports=async function checkTickets(page,options) {
  const {last,step}=await require('./private-fixture.cjs')(page,options);
  const {touch,thread}=options;
  await step('ticket','My tickets');
  async function count() {
    const text=await last.innerText();
    const match=text.match(/My tickets\s*·\s*(\d+) active/);
    assert(match);
    return Number(match[1]);
  }
  const initial=await count();
  if (!thread) {
    await step('heavy_plus_sign','New private bug report');
    await step('leftwards_arrow_with_hook','My tickets');
    assert.equal(await count(),initial);
    await step('heavy_plus_sign','New private bug report');
    await step('white_check_mark','Ticket created');
    await step('leftwards_arrow_with_hook','My tickets');
    assert.equal(await count(),initial+1);
  } else {
    assert.match(thread,/^\d+$/);
    await step('arrows_counterclockwise','My tickets');
    assert.equal(await count(),initial);
  }
  const link=last.getByText(/^Bug report ·/).first();
  await link.waitFor({timeout:10000});
  if (touch) await link.tap();
  else await link.click();
  // Mobile opens a full-page thread. Desktop keeps the parent beside it.
  const pattern=touch ? /^\/channels\/\d+\/(\d+)$/ : /^\/channels\/\d+\/\d+\/threads\/(\d+)$/;
  await page.waitForURL(u=>pattern.test(u.pathname),{timeout:10000});
  const id=new URL(page.url()).pathname.match(pattern)[1];
  if(thread) assert.equal(id,thread);
  const box=page.locator('[contenteditable=true][aria-label^="Message #Bug report"]:visible').last();
  await box.waitFor({timeout:10000});
  if (thread) {
    const text='Ticket fixture reply '+Date.now();
    if(touch) await box.tap();
    else await box.click();
    await page.keyboard.insertText(text);
    if(touch) await page.locator('[aria-label="Send message"]:visible').last().tap();
    else await page.keyboard.press('Enter');
    await page.getByText(text,{exact:true}).last().waitFor({timeout:10000});
    return text;
  }
  return id;
};

// Run on the original device with the returned thread ID and other device's
// text. Use a screenshot of the disposable test message only, never a user file.
module.exports.attach=async function attach(page,{isolated,instance,thread,text}) {
  assert.equal(isolated,true);
  assert.equal(instance,'https://127.0.0.1:18443');
  assert.match(page.url(),/^fluxer-app:\/\/app\/channels\/\d+\/\d+\/threads\/\d+$/);
  assert.equal(new URL(page.url()).pathname.split('/').at(-1),thread);
  assert.match(text,/^Ticket fixture reply \d+$/);
  const reply=page.getByText(text,{exact:true}).last();
  await reply.waitFor({timeout:10000});
  const buffer=await reply.screenshot();
  const box=page.locator('[contenteditable=true][aria-label^="Message #Bug report"]:visible').last();
  await box.click();
  await page.locator('[aria-label="Open menu"]:visible').last().click();
  const [picker]=await Promise.all([page.waitForEvent('filechooser',{timeout:10000}),
    page.getByText('Upload file',{exact:true}).last().click()]);
  const name='ticket-test.png';
  await picker.setFiles({name,mimeType:'image/png',buffer});
  await page.getByText(name,{exact:true}).last().waitFor({timeout:10000});
  const label='Ticket attachment '+Date.now();
  await box.click();
  await page.keyboard.insertText(label);
  await page.keyboard.press('Enter');
  await page.getByText(label,{exact:true}).last().waitFor({timeout:10000});
  return label;
};

module.exports.receive=async function receive(page,{isolated,thread,label}) {
  assert.equal(isolated,true);
  assert.match(page.url(),/^https:\/\/127\.0\.0\.1:18443\/channels\/\d+\/\d+$/);
  assert.equal(new URL(page.url()).pathname.split('/').at(-1),thread);
  assert.match(label,/^Ticket attachment \d+$/);
  const post=page.locator('[id^="chat-messages-"]').filter({hasText:label}).last();
  const image=post.locator('img[alt="Image"]').last();
  await image.waitFor({timeout:15000});
  assert(await image.evaluate(async el=>{
    await el.decode();
    return el.naturalWidth>0 && el.naturalHeight>0;
  }));
};
