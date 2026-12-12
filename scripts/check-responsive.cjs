// Run with Playwright Core on NODE_PATH and the HTML fixtures from TestWritePreview.
// Link web/static as PREVIEW_DIR/static first. No server or external requests needed.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { pathToFileURL } = require('node:url');
const { chromium } = require('playwright-core');

async function check(browser, directory) {
  const fixtures = fs.readdirSync(directory).filter(name => name.endsWith('.html'));
  assert(fixtures.includes('home.html'), 'Generate the preview files first');
  const page = await browser.newPage({ reducedMotion: 'reduce' });
  await page.route(/^https?:/, route => route.abort());
  const failures = [];
  let checks = 0;
  for (const name of fixtures) {
    await page.goto(pathToFileURL(path.join(directory, name)).href);
    await page.evaluate(() => document.fonts.ready);
    const styled = await page.evaluate(() => Array.from(document.styleSheets)
      .some(sheet => sheet.href?.includes('/site.css')));
    assert(styled, name + ' did not load site.css');
    for (const width of [320, 390, 768, 820, 1024, 1216, 1440]) {
      await page.setViewportSize({ width, height: 850 });
      const overflow = await page.evaluate(() =>
        document.documentElement.scrollWidth - document.documentElement.clientWidth);
      if (overflow > 1) failures.push({ name, width, overflow });
      checks++;
    }
  }
  assert.deepEqual(failures, []);
  console.log(checks, 'layouts checked');

  for (const javaScriptEnabled of [true, false]) {
    const home = await browser.newPage({ javaScriptEnabled, colorScheme: 'dark', reducedMotion: 'reduce' });
    await home.route(/^https?:/, route => route.abort());
    await home.goto(pathToFileURL(path.join(directory, 'home.html')).href);
    for (const width of [320, 390, 768, 1024]) {
      await home.setViewportSize({ width, height: 750 });
      const toggle = home.locator('.compact-nav summary');
      await toggle.click();
      await home.locator('.compact-nav a[href="/downloads"]').waitFor({ state: 'visible', timeout: 3000 });
      if (javaScriptEnabled) await home.keyboard.press('Escape');
      else await toggle.click();
      assert.equal(await home.locator('.compact-nav[open]').count(), 0);
    }
    await home.close();
  }
}

(async () => {
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM });
  try {
    await check(browser, process.env.PREVIEW_DIR);
  } finally {
    await browser.close();
  }
})().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
