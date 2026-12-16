// SPDX-License-Identifier: AGPL-3.0-or-later
// Only run against the disposable OpenVerse fixture. This publishes a test reply or changes public reactions.
const assert=require('node:assert/strict');

module.exports=async function checkThreads(page,options={}) {
  const {last,step}=await require('./verse-fixture.cjs')(page,options);
  await step('one','Discussion');
  if(options.root) assert((await last.innerText()).includes(options.root));
  if (options.reactions) {
    const mode=options.reactions;
    assert([true,'add','remove','absent'].includes(mode));
    if(mode!==true) assert.match(options.root??'',/^Demo post [0-9]+$/);
    async function inspect(added) {
      await step('one','Public OpenVerse reaction');
      const picker=await last.innerText();
      assert(picker.includes(options.root||'Demo post'));
      assert.equal((picker.match(/Remove yours\s*·\s*1/g)||[]).length,added?1:0);
      assert.equal((picker.match(/Add\s*·\s*0/g)||[]).length,added?5:6);
      for(const name of ['thumbsup','fire','joy','video_game','tada','open_mouth','leftwards_arrow_with_hook','house']) {
        const control=last.locator('[aria-label^="'+name+': 1 reaction"]').first();
        await control.waitFor({timeout:15000});
        if(options.touch) {
          const box=await control.boundingBox();
          assert(box && box.x>=0 && box.x+box.width<=page.viewportSize().width);
        }
      }
    }
    await inspect(mode==='remove');
    if(mode==='absent') return;
    if(mode!=='remove') {
      await step('fire','Added');
      if(mode==='add') return;
      await step('leftwards_arrow_with_hook','Discussion');
      await inspect(true);
    }
    await step('fire','Removed');
    await step('leftwards_arrow_with_hook','Discussion');
    await inspect(false);
    return;
  }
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
