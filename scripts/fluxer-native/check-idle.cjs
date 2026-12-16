// SPDX-License-Identifier: AGPL-3.0-or-later
// Only run with the two disposable accounts from check-visibility.
const assert=require('node:assert/strict');
const checkVisibility=require('./check-visibility.cjs');
module.exports=async function checkIdle(page,south,friends) {
  await checkVisibility(page,south,friends,{afterVisible:async view=>{
    // Advance only the second client's wall clock. Leave actual timers and
    // gateway traffic alone so the stock idle detector runs its normal poll.
    await south.clock.setSystemTime(new Date(Date.now()+11*60*1000));
    const status=async expected=>{
      await south.waitForFunction(value=>document.body.innerText.includes('LabSouth\n'+value),expected,{timeout:42000});
      await page.waitForTimeout(1400);
    };
    await status('Idle');
    await view(false);
    await south.bringToFront();
    await south.mouse.move(80,90);
    await south.mouse.move(100,120);
    await status('Online');
    await view(true);
    const url=south.url();
    assert.equal(new URL(url).origin,'https://127.0.0.1:18443');
    await south.goto('about:blank');
    await page.waitForTimeout(5500);
    await view(false);
    await south.goto(url);
    await status('Online');
    await view(true);
  }});
};
