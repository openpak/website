// SPDX-License-Identifier: AGPL-3.0-or-later
// Only run against the disposable OpenVerse fixture. This publishes a test reply.
const assert=require('node:assert/strict');

module.exports=async function checkThreads(page,options={}) {
  const {last,step}=await require('./verse-fixture.cjs')(page,options);
  await step('one','Discussion');
  if(options.root) assert((await last.innerText()).includes(options.root));
  await step('pencil','Reply in OpenVerse');
  await step('see_no_evil','Spoiler on');
  const body='Demo reply '+Date.now();
  await step(null,'Private preview',body);
  assert.match(await last.innerText(),/reply to/);
  await step('white_check_mark','Published publicly');
  await step('globe_with_meridians','Spoiler hidden');
  assert(!(await last.innerText()).includes(body));
  await step('eye',body);
  assert.match(await last.innerText(),/Demo post/);
  if(options.root) assert((await last.innerText()).includes(options.root));
  return body;
};
