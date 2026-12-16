// SPDX-License-Identifier: AGPL-3.0-or-later
// Only use a disposable profile in a network namespace with no external route.
const assert=require('node:assert/strict');

module.exports=async function verseFixture(page,options) {
  const {last,step}=await require('./private-fixture.cjs')(page,options);
  await step('globe_with_meridians','OpenVerse · Choose');
  await step('one','New post');
  assert.match(await last.innerText(),/Mario Kart 8 Deluxe/);
  return {last,step};
};
