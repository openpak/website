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
    let homeHandoff = 0, homePosts = 0;
    let styles = 0, blockStyles = false;
    let hideNext = false, logoutStatus = 204, logouts = 0, wrongUser = false;
    let windowEnd = 0, latest = 10,
      reads = [],
      sends = [],
      deny = false,
      errors = [];
    let switchAlerts = true;
  let alertToggles = [];
  p.on('pageerror', (e) => errors.push(String(e)));
    await p.route('**/*', async (r) => {
      const u = new URL(r.request().url()),
        path = u.pathname;
      if (!['lp1.nso.nintendo.net', 'community.openpak.org'].includes(u.host)) return r.abort();
      if (u.host === 'lp1.nso.nintendo.net') {
        if (path === '/') {
          const fs = require('node:fs');
          const html = fs.readFileSync('cmd/website/chat-lite/index.html', 'utf8');
          const css = fs.readFileSync('cmd/website/chat-lite/chat.css', 'utf8');
          const js = fs.readFileSync('cmd/website/chat-lite/chat.js', 'utf8');
          const inline = html
            .replace('</head>', '<style id="chat-css">' + css + '</style></head>')
            .replace('<script async src="chat.js"></script>', '<script>' + js + '</script>');
          return r.fulfill({ contentType: 'text/html; charset=utf-8', body: inline });
        }
        if (path.endsWith('/handoff.js')) homeHandoff++;
        if (r.request().method() === 'POST') homePosts++;
      }
      if (path === '/chat-lite/chat.css' && u.host === 'lp1.nso.nintendo.net') {
        styles++;
        if (blockStyles) return r.abort();
      }
      if (path.startsWith('/chat-lite/'))
        return r.fulfill({
          path: 'cmd/website' + path + (path.endsWith('/') ? 'index.html' : ''),
        });
      const reply = (json) => r.fulfill({ json });
      if (path === '/api/v1/auth/openpak/switch-login') {
        assert.equal(u.host, 'lp1.nso.nintendo.net');
        assert.deepEqual(r.request().postDataJSON(), { proof: 'test.player.proof' });
        return reply({
          token: 'fixture',
          user_id: '123',
          switch_alerts: switchAlerts,
          theme: {
            id: 'theme-ember',
            light: { paper: '#faf5f0', accent: '#c2410c' },
            dark: { paper: '#1c120d', accent: '#fb923c' },
          },
        });
      }
      if (path === '/api/v1/users/@me/openpak/switch-home-alerts') {
        assert.equal(u.host, 'lp1.nso.nintendo.net');
        assert.equal(r.request().method(), 'POST');
        assert.equal(r.request().headers().authorization, 'fixture');
        assert.equal(r.request().headers()['x-fluxer-features'], 'channel_threads');
        const body = r.request().postDataJSON();
        assert.equal(body.proof, 'test.player.proof');
        assert.equal(typeof body.enabled, 'boolean');
        switchAlerts = body.enabled;
        alertToggles.push(body.enabled);
        return reply({ enabled: switchAlerts });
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
      if (path.endsWith('/auth/logout')) {
        assert.equal(r.request().method(), 'POST');
        assert.equal(r.request().headers()['x-fluxer-features'], 'channel_threads');
        logouts++;
        return r.fulfill({ status: logoutStatus });
      }
      if (path.endsWith('/@me')) return reply({ id: wrongUser ? '456' : '123', username: 'Sam' });
      if (path === '/api/v1/users/@me/openpak/read-states')
        return reply({
          read_states: { '42': '1582536474367098809', '1587104639143116800': '1582536474367098809' },
          dm_unread: reads.length === 0,
          room_unread: !reads.some(([, p]) => p.includes('/1587104639143116800/')),
        });
      if (path.endsWith('/@me/channels'))
        return reply([
          {
            type: 1,
            id: '42',
            last_message_id: '1582536474367098810',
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
            last_message_id: '1582536474367098810',
          })),
        );
      if (path.endsWith('/ack')) {
        reads.push([r.request().method(), path, r.request().postDataJSON()]);
        return r.fulfill({ status: 204 });
      }
      if (path.endsWith('/messages')) {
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
    await p.waitForSelector('#list button.unread');
    assert.equal(await p.locator('#dm.unread').count(), 1);
    assert.equal(await p.locator('#rooms.unread').count(), 1);
    await Promise.all([ack(), click('list button')]);
    await p.waitForSelector('article');
    assert.equal(await p.locator('#list button.unread').count(), 0);
    assert.equal(await p.locator('#dm.unread').count(), 0);
    assert.equal(await p.locator('#rooms.unread').count(), 1);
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
    await p.waitForSelector('#list button.unread');
    await Promise.all([ack(), click('list button')]);
    assert.equal(await p.locator('#list button').count(), 1);
    assert.equal(sends.length, 3);
    await p.waitForSelector('article');
    assert.equal(reads.length, 7);
    assert.equal(await p.locator('#list button.unread').count(), 0);
    assert.equal(await p.locator('#rooms.unread').count(), 0);
    deny = true;
    await click('reload');
    await p.waitForSelector('article', { state: 'detached' });
    await click('out');
    assert.equal(await p.innerText('#who'), '');
    await p.waitForSelector('#start:enabled');
    assert.equal(await p.innerText('#notice'), 'Signed out.');
    assert.equal(logouts, 1);
    assert.equal(await p.locator('#leave').count(),0);
    await p.goto('https://lp1.nso.nintendo.net/chat-lite/');
    await p.waitForSelector('#start:enabled');
    assert.match(await p.innerText('#notice'), /Could not verify/);
    await p.addInitScript(() => {
      window.profileRequests = [];
      if (sessionStorage.noFrame) window.requestAnimationFrame = fn => { window.lateFrame = fn; };
      window.nx = { endApplet: () => { window.left = true; }, lhub: { requestNaIdToken: async (age,timeout) => {
        window.profileRequests.push([document.readyState,document.hidden,age,timeout]);
        if (sessionStorage.stall) return new Promise(resolve => { window.completeProfile = resolve; });
        return {token:'test.player.proof'};
      } } };
    });
    await p.reload();
    assert.match(await p.innerText('#notice'), /Opening OpenPak Chat/);
    await p.evaluate(() => window.dispatchEvent(new Event('pagehide')));
    await p.waitForTimeout(1200);
    assert.deepEqual(await p.evaluate(()=>window.profileRequests),[]);
    const beforeFrame = styles;
    await p.evaluate(()=>{sessionStorage.noFrame='1';});
    await p.reload();
    await p.waitForFunction(()=>!document.querySelector('#start').disabled,null,{polling:100,timeout:9500});
    assert.match(await p.innerText('#notice'), /could not finish opening/);
    await p.evaluate(()=>{delete sessionStorage.noFrame;window.lateFrame();});
    await p.waitForTimeout(1200);
    assert.deepEqual(await p.evaluate(()=>window.profileRequests),[]);
    assert.equal(styles,beforeFrame);
    blockStyles = true;
    await p.reload();
    await p.waitForFunction(()=>!document.querySelector('#start').disabled,null,{polling:100,timeout:9500});
    assert.equal(styles,beforeFrame+1);
    assert.deepEqual(await p.evaluate(()=>window.profileRequests),[]);
    assert.equal(await p.isVisible('#leave'),true);
    blockStyles = false;
    await p.evaluate(()=>{sessionStorage.stall='1';});
    await click('start');
    await p.waitForFunction(()=>window.completeProfile !== undefined);
    assert.equal(styles,beforeFrame+2);
    assert.deepEqual(await p.evaluate(()=>window.profileRequests),[['complete',false,0,8000]]);
    await click('leave');
    console.log('PASS HOME requests CSS after first frame and skips profile on stylesheet failure');
    await p.reload();
    await p.waitForFunction(()=>window.completeProfile !== undefined);
    await click('leave');
    assert.equal(await p.evaluate(()=>window.left),true);
    await p.evaluate(()=>window.completeProfile({token:'test.player.proof'}));
    assert.equal(await p.isVisible('#app'),false);
    console.log('PASS missing first paint, stale frame and Close Chat during profile lookup');
    await p.reload();
    await p.waitForSelector('#start:enabled',{timeout:14000});
    assert.match(await p.innerText('#notice'), /Could not verify/);
    assert.deepEqual(await p.evaluate(()=>window.profileRequests),[['complete',false,3000,8000]]);
    await p.evaluate(()=>{
      sessionStorage.removeItem('stall');
      window.completeProfile({token:'test.player.proof'});
    });
    assert.equal(await p.isVisible('#app'),false);
    await click('start');
    console.log('PASS HOME exit before startup, stalled profile, late result and retry');
    await p.waitForSelector('#list button');
    assert.equal(await p.innerText('#who'), 'Sam');
    assert.ok(['#faf5f0', '#1c120d'].includes(await p.evaluate(() => document.documentElement.style.getPropertyValue('--paper'))));
    assert.deepEqual(await p.evaluate(()=>window.profileRequests.map(r=>r[2])),[3000,0]);
    deny = false;
    windowEnd = 0;
    assert.equal(await p.locator('#alerts, #alertsPanel').count(),0);
    await Promise.all([ack(), click('list button')]);
    assert.equal(reads.length,8);
    console.log('PASS HOME opens conversations without an alert setup step');
    await click('out');
    assert.equal(await p.evaluate(() => document.documentElement.style.getPropertyValue('--paper')), '');
    assert.equal(await p.innerText('#who'), '');
    await p.waitForSelector('#start:enabled');
    assert.equal(logouts, 2);
    const posts = homePosts, beforePause = styles;
    await click('pause');
    assert.equal(await p.isVisible('#start'),false);
    assert.deepEqual(await p.evaluate(()=>Object.keys(localStorage)),['op.chat.pauseUntil']);
    await p.reload();
    await p.waitForSelector('#pause:visible');
    assert.match(await p.innerText('#notice'), /No profile requested/);
    await p.waitForTimeout(1700);
    assert.deepEqual(await p.evaluate(()=>window.profileRequests),[]);
    assert.equal(styles,beforePause+1);
    assert.equal(homePosts,posts);
    assert.equal(await p.isVisible('#start'),false);
    await click('pause');
    assert.equal(await p.evaluate(()=>localStorage.length),0);
    assert.equal(await p.isVisible('#start'),true);
    assert.equal(homeHandoff,0);
    console.log('PASS isolated HOME startup, no profile requests, no handoff or API posts, manual resume');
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
    await p.evaluate(()=>{localStorage.setItem('op.chat.pauseUntil',String(Date.now()-1)); sessionStorage.stall='1';});
    await p.reload();
    await p.waitForFunction(()=>window.completeProfile !== undefined);
    assert.deepEqual(await p.evaluate(()=>window.profileRequests),[['complete',false,3000,8000]]);
    await click('leave');
    await p.addInitScript(()=>Object.defineProperty(window,'localStorage',{get(){throw Error('disabled');}}));
    await p.reload();
    await p.waitForFunction(()=>window.completeProfile !== undefined);
    await click('leave');
    await click('pause');
    assert.match(await p.innerText('#notice'), /Could not save/);
    assert.equal(homeHandoff,0);
    console.log('PASS expired and unavailable browser storage');
    // Inline single-document HOME launch on / skips external chat.css and chat.js fetches.
    const stylesBeforeInline = styles;
    await p.evaluate(() => { sessionStorage.removeItem('stall'); });
    await p.goto('https://lp1.nso.nintendo.net/');
    await p.waitForSelector('#list button', { timeout: 10000 });
    assert.equal(await p.innerText('#who'), 'Sam');
    assert.equal(styles, stylesBeforeInline);
    // Per-profile Switch notifications toggle is on by default and persists per profile.
    assert.equal(await p.isVisible('#notify'), true);
    assert.equal(await p.innerText('#notify'), 'Alerts: On');
    await click('notify');
    await p.waitForFunction(() => document.getElementById('notify').textContent === 'Alerts: Off');
    await click('notify');
    await p.waitForFunction(() => document.getElementById('notify').textContent === 'Alerts: On');
    assert.deepEqual(alertToggles, [false, true]);
    console.log('PASS inline single-document HOME launch on / and per-profile Switch alerts toggle');
    assert.deepEqual(errors, []);
    console.log(
      'PASS sign-in, DM, scroll anchor, deferred read, literal content, attachment, emoji, send, filtered channels, 403, logout, HOME exit, wrong player, failed logout',
    );
  } finally {
    await browser.close();
  }
})();
