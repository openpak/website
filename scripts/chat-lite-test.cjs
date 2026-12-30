const { chromium } = require('playwright-core'),
  assert = require('node:assert/strict');
(async () => {
  const browser = await chromium.launch({
    executablePath: '/usr/bin/chromium',
    args: ['--disable-dev-shm-usage'],
  });
  try {
    const p = await browser.newPage({ viewport: { width: 1280, height: 720 } });
    p.setDefaultTimeout(7500);
    let hideNext = false, logoutStatus = 204, logouts = 0, wrongUser = false;
    let heldHistory;
    let alerts = false, registered = false, expired = true;
    let windowEnd = 0, latest = 10,
      reads = [],
      sends = [],
      deny = false,
      errors = [];
    p.on('pageerror', (e) => errors.push(String(e)));
    await p.route('**/*', async (r) => {
      const u = new URL(r.request().url()),
        path = u.pathname;
      if (!['lp1.nso.nintendo.net', 'community.openpak.org'].includes(u.host)) return r.abort();
      if (path.startsWith('/chat-lite/'))
        return r.fulfill({
          path: 'cmd/website' + path + (path.endsWith('/') ? 'index.html' : ''),
        });
      const reply = (json) => r.fulfill({ json });
      if (path === '/api/v1/auth/openpak/switch-login') {
        assert.equal(u.host, 'lp1.nso.nintendo.net');
        assert.deepEqual(r.request().postDataJSON(), { proof: 'test.player.proof' });
        return reply({ token: 'fixture', user_id: '123' });
      }
      if (path.endsWith('/initiate'))
        return reply({
          return_method: 'code',
          code: 'ABCDEF-ABCDEF',
          poll_secret: 'a'.repeat(43),
        });
      if (path.endsWith('/status'))
        return reply({ status: 'completed', token: 'fixture', user_id: '123' });
      if (r.request().headers().authorization !== 'fixture')
        return r.fulfill({ status: 401 });
      if (path.endsWith('/openpak/home-alerts')) {
        const {action,challenge,proof} = r.request().postDataJSON();
        assert.equal(u.host,'lp1.nso.nintendo.net');
        assert.equal(proof,'test.player.proof');
        if (action === 'enable') {
          assert.equal(challenge,(expired ? 'd' : 'e').repeat(32));
          if (expired) {
            expired = false;
            return r.fulfill({status:403});
          }
          alerts = true;
        } else if (action === 'disable') alerts = false;
        else assert.equal(action,'status');
        return reply({enabled:alerts,challenge:registered && action === 'status' ? (expired ? 'd' : 'e').repeat(32) : null});
      }
      if (path.endsWith('/auth/logout')) {
        assert.equal(r.request().method(), 'POST');
        assert.equal(r.request().headers()['x-fluxer-features'], 'channel_threads');
        logouts++;
        return r.fulfill({ status: logoutStatus });
      }
      if (path.endsWith('/@me')) return reply({ id: wrongUser ? '456' : '123', username: 'Sam' });
      if (path.endsWith('/@me/channels'))
        return reply([
          {
            type: 1,
            id: '42',
            recipients: [{ id: '567', username: 'Taylor' }],
          },
        ]);
      if (path.includes('/guilds/'))
        return reply(
          ['1587104639143116800', '555'].map((id) => ({
            id,
            name: 'global',
            type: 0,
            guild_id: '1582520607717720065',
          })),
        );
      if (path.endsWith('/ack')) {
        reads.push([r.request().method(), path, r.request().postDataJSON()]);
        return r.fulfill({ status: 204 });
      }
      if (path.endsWith('/messages')) {
        if (heldHistory) await heldHistory;
        if (deny) return r.fulfill({ status: 403 });
        if (r.request().method() === 'POST') {
          sends.push(r.request().postDataJSON());
          if (sends.length === 1) return r.fulfill({ status: 503 });
          return reply({});
        }
        if (hideNext) {
          await p.evaluate(() => {
            Object.defineProperty(document, 'hidden', {
              configurable: true,
              value: true,
            });
          });
          hideNext = false;
        }
        if (windowEnd) {
          return reply(Array.from({ length: 25 }, (_, i) => ({
            id: '15825364743670989' + (windowEnd - i),
            author: { username: 'Sam' },
            content: 'Row ' + (windowEnd - i),
          })));
        }
        return reply([
          {
            id: '15825364743670988' + latest,
            author: { username: 'Sam' },
            content: '<img src=x>' + latest + '\ntext'.repeat(60),
            attachments: [{ content_type: 'image/png' }],
          },
        ]);
      }
      return reply({});
    });
    await p.goto('https://community.openpak.org/chat-lite/');
    const ack = () =>
      p.waitForResponse((r) => r.url().endsWith('/ack'), { timeout: 5000 });
    const click = (s) => p.click('#' + s);
    await click('start');
    assert.equal(await p.isVisible('#alerts'),false);
    await Promise.all([ack(), click('list button')]);
    await p.waitForSelector('article');
    assert.equal(await p.locator('article img').count(), 0);
    assert.match(await p.innerText('article'), /\[image\]/);
    assert.deepEqual(reads, [
      ['POST', '/api/v1/channels/42/messages/1582536474367098810/ack', {}],
    ]);
    await p.evaluate(() => {
      document.querySelector('#history').scrollTop = 0;
    });
    latest++;
    await click('reload');
    await p.waitForSelector('article:has-text("x>11")');
    assert.equal(reads.length, 1);
    await Promise.all([
      ack(),
      p.evaluate(() => {
        const log = document.querySelector('#history');
        log.scrollTop = log.scrollHeight;
      }),
    ]);
    hideNext = true;
    assert.match(reads[1][1], /8811\/ack$/);
    latest++;
    await click('reload');
    await p.waitForSelector('article:has-text("x>12")');
    assert.equal(reads.length, 2);
    await Promise.all([
      ack(),
      p.evaluate(() => {
        delete document.hidden;
        document.dispatchEvent(new Event('visibilitychange'));
      }),
    ]);
    assert.match(reads[2][1], /8812\/ack$/);
    await p.fill('#draft', 'Hey');
    await click('emoji');
    const previous = await p.locator('article').first().elementHandle();
    await click('reload');
    await p.waitForFunction((node) => !node.isConnected, previous);
    assert.equal(await p.isVisible('#picker'), true);
    assert.equal(await p.inputValue('#draft'), 'Hey');
    await click('picker button');
    assert.equal(await p.isVisible('#picker'), false);
    await click('send');
    await p.waitForSelector('#status:has-text("unconfirmed")');
    assert.equal(await p.inputValue('#draft'), 'Hey😀');
    latest++;
    await p.waitForSelector('article:has-text("x>13")', { timeout: 14000 });
    await click('send');
    await p.waitForFunction(() => !document.querySelector('#draft').value);
    await p.fill('#draft', 'Hey😀');
    await click('send');
    await p.waitForFunction(() => !document.querySelector('#draft').value);
    assert.equal(sends[0].content, 'Hey😀');
    assert.ok(sends[0].nonce);
    assert.deepEqual(sends[0], sends[1]);
    assert.notEqual(sends[1].nonce, sends[2].nonce);
    // A one-line scroll away from the bottom must survive a rolling page
    // of messages without clearing unread state on the other clients.
    windowEnd = 50;
    await Promise.all([ack(), click('reload')]);
    const offset = () => p.locator('article').filter({hasText: 'Row 48'}).evaluate(
      (row) => row.getBoundingClientRect().top,
    );
    await p.evaluate(() => {
      const log = document.querySelector('#history');
      log.scrollTop = log.scrollHeight - log.clientHeight - 24;
    });
    const before = await offset();
    windowEnd++;
    await click('reload');
    await p.waitForSelector('article:has-text("Row 51")');
    const after = await offset();
    assert.ok(Math.abs(before - after) <= 1, 'Refresh moved the reader');
    assert.equal(reads.length, 5);
    await Promise.all([ack(), p.evaluate(() => {
      const log = document.querySelector('#history');
      log.scrollTop = log.scrollHeight;
    })]);
    assert.match(reads[5][1], /8951\/ack$/);
    await p.evaluate(() => { document.querySelector('#history').scrollTop = 260; });
    windowEnd = 80;
    await click('reload');
    await p.waitForSelector('article:has-text("Row 80")');
    assert.equal(await p.locator('#history').evaluate(log => log.scrollTop), 0);
    assert.equal(reads.length, 6);
    windowEnd = 0;
    await click('emoji');
    await click('rooms');
    assert.equal(await p.isVisible('#picker'), false);
    await click('list button');
    assert.equal(await p.locator('#list button').count(), 1);
    assert.equal(sends.length, 3);
    await p.waitForSelector('article');
    assert.equal(reads.length, 6);
    deny = true;
    await click('reload');
    await p.waitForSelector('article', { state: 'detached' });
    await click('out');
    assert.equal(await p.innerText('#who'), '');
    await p.waitForSelector('#start:enabled');
    assert.equal(await p.innerText('#notice'), 'Signed out.');
    assert.equal(logouts, 1);
    await p.goto('https://lp1.nso.nintendo.net/chat-lite/');
    await p.waitForSelector('#start:enabled');
    assert.match(await p.innerText('#notice'), /Could not verify/);
    await p.addInitScript(() => {
      window.nx = { lhub: { requestNaIdToken: async () => ({ token: 'test.player.proof' }) } };
    });
    await p.reload();
    await p.waitForSelector('#list button');
    assert.equal(await p.innerText('#who'), 'Sam');
    deny = false;
    windowEnd = 0;
    let release;
    heldHistory = new Promise(resolve => { release = resolve; });
    const historyUrl = r => r.url().includes('/channels/42/messages?');
    await Promise.all([p.waitForRequest(historyUrl), click('list button')]);
    await click('alerts');
    const opened = await p.isVisible('#alertsPanel');
    const arrived = p.waitForResponse(historyUrl);
    release();
    heldHistory = null;
    await arrived;
    assert.ok(opened, 'Alerts must open during a slow chat refresh');
    await p.waitForFunction(()=>document.querySelector('#alertState').textContent.includes('Alerts are off'));
    assert.match(await p.innerText('#alertState'), /Sam/);
    assert.match(await p.innerText('#alertHelp'), /close the game/i);
    assert.equal(await p.isVisible('#alertChange'),false);
    await p.waitForSelector('#alertRetry');
    assert.ok(await p.evaluate(()=>document.querySelector('#alertRetry').getBoundingClientRect().bottom <= innerHeight));
    registered = true;
    await click('alertRetry');
    await p.waitForSelector('#alertChange');
    assert.match(await p.innerText('#alertState'), /Sam/);
    await click('alertChange');
    await p.waitForSelector('#alertRetry');
    assert.equal(alerts,false);
    assert.equal(await p.isVisible('#alertChange'),false);
    await click('alertRetry');
    await p.waitForSelector('#alertChange');
    assert.equal(alerts,false);
    await click('alertChange');
    await p.waitForFunction(()=>document.querySelector('#alertChange').textContent === 'Turn off alerts');
    assert.equal(alerts,true);
    await click('alertChange');
    await p.waitForFunction(()=>document.querySelector('#alertState').textContent === 'Alerts are off.');
    assert.equal(alerts,false);
    assert.equal(reads.length, 6);
    assert.equal(await p.locator('#history article').count(), 0);
    await Promise.all([ack(), click('alertBack')]);
    assert.equal(reads.length, 7);
    console.log('PASS Alerts during slow refresh, no hidden read, history resumes on Back');
    await click('out');
    assert.equal(await p.innerText('#who'), '');
    await p.waitForSelector('#start:enabled');
    assert.equal(logouts, 2);
    await click('start');
    await p.waitForSelector('#list button');
    const exitRequest = p.waitForResponse(r => r.url().endsWith('/auth/logout'));
    await p.evaluate(() => window.dispatchEvent(new Event('pagehide')));
    await exitRequest;
    assert.equal(logouts, 3);
    assert.equal(await p.innerText('#who'), '');
    assert.equal(await p.isVisible('#app'), false);
    wrongUser = true;
    const rejected = p.waitForResponse(r => r.url().endsWith('/auth/logout'));
    await click('start');
    await rejected;
    assert.match(await p.innerText('#notice'), /Could not confirm/);
    assert.equal(await p.isVisible('#app'), false);
    wrongUser = false;
    logoutStatus = 503;
    await click('start');
    await p.waitForSelector('#list button');
    await click('out');
    await p.waitForSelector('#start:enabled');
    assert.match(await p.innerText('#notice'), /sign-out unconfirmed/);
    assert.equal(await p.innerText('#who'), '');
    assert.equal(logouts, 5);
    assert.deepEqual(errors, []);
    console.log(
      'PASS sign-in, DM, scroll anchor, deferred read, literal content, attachment, emoji, send, filtered channels, 403, logout, HOME exit, wrong player, failed logout',
    );
  } finally {
    await browser.close();
  }
})();
