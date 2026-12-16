// SPDX-License-Identifier: AGPL-3.0-or-later
// Stock clients after check-friends.exercise, linked disposable accounts only.
const assert=require('node:assert/strict');
module.exports=async function checkProfile(page,friends,deny){
  assert.equal(new URL(page.url()).origin,'https://127.0.0.1:18443');
  const open=async expected=>{
    await friends.list(page,['LabWest','LabSouth']);
    const result=page.waitForResponse(r=>new URL(r.url()).pathname.endsWith('/profile') && r.request().method()==='GET',{timeout:10000});
    await friends.text(page,'LabSouth').first().click({timeout:3000});
    const response=await result;
    assert.equal(response.status(),200);
    assert.match(response.headers()['cache-control'],/no-store/);
    const profile=await response.json();
    assert.equal(!!profile.user_profile.bio?.includes('Trial Kart'),expected);
    await page.waitForTimeout(600);
    const text=await page.locator('body').innerText();
    assert(text.includes('User profile: LabSouth'));
    assert.equal(text.includes('Trial Kart · Switch · 1h 25m'),expected);
    await page.keyboard.press('Escape');
  };
  await page.reload();
  await open(true);
  await deny(true);
  try{
    // Stock profile objects have a one-minute in-memory cache.
    await page.waitForTimeout(63000);
    await open(false);
  }finally{await deny(false)}
};
