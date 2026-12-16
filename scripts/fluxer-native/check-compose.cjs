// SPDX-License-Identifier: AGPL-3.0-or-later
// Only run against the disposable OpenVerse fixture. This publishes a test post.
const assert=require('node:assert/strict');

module.exports=async function checkCompose(page,options={}) {
  const {last,step}=await require('./verse-fixture.cjs')(page,options);
  const {media=false}=options;
  await step('pencil','New OpenVerse post');
  await step('see_no_evil','Spoiler on');
  await step(null,'Private preview','Cancel this fixture post');
  assert.match(await last.innerText(),/spoiler/);
  await step('x','Draft cancelled');
  await step('globe_with_meridians','New post');
  assert.doesNotMatch(await last.innerText(),/Cancel this fixture post/);
  await step('pencil','New OpenVerse post');
  if (media) {
    await page.locator('[aria-label="Open menu"]').last().click();
    const [picker]=await Promise.all([page.waitForEvent('filechooser'),page.getByText('Upload file',{exact:true}).click()]);
    await picker.setFiles('/lab/runtime/clip-test.gif');
    await page.getByText('clip-test.gif',{exact:true}).last().waitFor();
  }
  const body='Demo post '+Date.now();
  await step(null,'Private preview',body);
  const preview=await last.innerText();
  assert(preview.includes(body) && !preview.includes('!verse publish'));
  if(media)assert.match(preview,/image\/gif/);
  await step('white_check_mark','Published publicly');
  await step('globe_with_meridians',body);
  if(media)assert.match(await last.innerText(),/\[Image\]/);
  return body;
};
