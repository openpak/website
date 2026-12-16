// SPDX-License-Identifier: AGPL-3.0-or-later
// English stock clients in an isolated synthetic instance only.
const assert = require('node:assert/strict');
const { text } = require('./check-friends.cjs');

module.exports = async function checkActivity(staff, member, setAccess) {
  const neutral = 'Staff activity requires OpenPak access.';
  const sample = 'Demo server was restarted manually';
  const open = async (page) => {
    assert.equal(new URL(page.url()).origin, 'https://127.0.0.1:18443');
    await page.locator('[aria-label^="OpenPak"]').first().click();
    await text(page, 'logs').click();
    await page.reload({ waitUntil: 'domcontentloaded' });
  };
  await Promise.all([open(staff), open(member)]);
  await text(staff, /Demo server was restarted manually/).waitFor();
  await text(member, neutral).waitFor();
  assert(!(await member.locator('body').innerText()).includes(sample));
  try {
    await setAccess(false);
    await staff.reload({ waitUntil: 'domcontentloaded' });
    await text(staff, neutral).waitFor();
    assert(!(await staff.locator('body').innerText()).includes(sample));
  } finally {
    await setAccess(true);
  }
  await staff.reload({ waitUntil: 'domcontentloaded' });
  await text(staff, /Demo server was restarted manually/).waitFor();
};
