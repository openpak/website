(function () {
  'use strict';
  function label(id,s) { el(id).textContent = s; }
  function el(id) { return document.getElementById(id); }
  function put(parent, tag, label) {
    var node = document.createElement(tag);
    node.textContent = label;
    parent.appendChild(node);
    return node;
  }
  var home = location.origin === 'https://lp1.nso.nintendo.net';
  var guild = '1582520607717720065';
  var rooms = ['1587104639143116800','1582521326030028826','1582521326030028824',
    '1582521326030028828','1582521326030028830','1582521679265923072',
    '1582521679265923074','1587104193372487680'];
  var token = '', handoff = {}, timer, epoch = 0, current = '', sending = false;
  var direct = true, busy = false, retryAt = 0;
  var latest = '', read = '', reading = false, retry = null;
  var alertsOn = true, alertsBusy = false, homeProof = '';
  var readStates = {}, dmUnread = false, roomUnread = false, rowLast = {};
  var themeData = null, themeVars = [], themeMedia = window.matchMedia && window.matchMedia('(prefers-color-scheme:dark)');
  var themeColor = /^(#[0-9a-f]{3,8}|rgba?\(\s*\d{1,3}(\s*,\s*\d{1,3}){2}(\s*,\s*[0-9.]{1,6})?\s*\))$/i;
  function paintTheme() {
    var s = document.documentElement.style, m = themeData && (themeMedia && themeMedia.matches ? themeData.dark : themeData.light);
    themeVars.forEach(function (k) { s.removeProperty(k); });
    themeVars = [];
    if (!m || typeof m !== 'object') return;
    Object.keys(m).forEach(function (k) {
      if (/^[a-z0-9-]{1,20}$/.test(k) && typeof m[k] === 'string' && themeColor.test(m[k])) {
        s.setProperty('--' + k, m[k]); themeVars.push('--' + k);
      }
    });
  }
  function applyTheme(t) { themeData = t && t.light && t.dark ? t : null; paintTheme(); }
  if (themeMedia && themeMedia.addEventListener) themeMedia.addEventListener('change', paintTheme);
  function newer(a, b) {
    return id(a) && (!id(b) || a.length > b.length || (a.length === b.length && a > b));
  }
  function renderTabs() {
    el('dm').className = (direct ? 'active' : '') + (dmUnread ? ' unread' : '');
    el('rooms').className = (!direct ? 'active' : '') + (roomUnread ? ' unread' : '');
  }
  function refreshListDots() {
    var any = false, btns = el('list').querySelectorAll('button');
    for (var i = 0; i < btns.length; i++) {
      var b = btns[i], cid = b.getAttribute('data-channel');
      var u = newer(rowLast[cid], readStates[cid]);
      if (u) any = true;
      b.className = (cid === current ? 'active' : '') + (u ? ' unread' : '');
    }
    if (direct) dmUnread = any; else roomUnread = any;
    renderTabs();
  }
  function fetchReadStates(done) {
    request('GET', 'users/@me/openpak/read-states', null, function (s, d) {
      if (s === 200 && d) {
        if (d.read_states && typeof d.read_states === 'object') readStates = d.read_states;
        dmUnread = !!d.dm_unread;
        roomUnread = !!d.room_unread;
        refreshListDots();
      }
      if (done) done();
    });
  }
  function renderAlerts() {
    var b = el('notify');
    if (!b) return;
    b.hidden = !home || !token;
    b.disabled = alertsBusy;
    b.className = alertsOn ? 'active' : '';
    b.setAttribute('aria-pressed', String(alertsOn));
    b.textContent = alertsOn ? 'Alerts: On' : 'Alerts: Off';
  }
  function id(s) { return typeof s === 'string' && /^[1-9][0-9]{0,19}$/.test(s); }
  function status(s) { label('status',s); }
  function request(method, path, body, done) {
    var x = new XMLHttpRequest(), version = epoch;
    if (Date.now() < retryAt && method !== 'DELETE' && path !== 'auth/logout') {
      done(429); return;
    }
    x.open(method, '/api/v1/' + path, true);
    x.timeout = 12000;
    x.setRequestHeader('X-Fluxer-Features', 'channel_threads');
    if (token) x.setRequestHeader('Authorization', token);
    if (body) x.setRequestHeader('Content-Type', 'application/json');
    x.onloadend = function () {
      if (version !== epoch) return;
      var data = null;
      try { data = JSON.parse(x.responseText); } catch (ignore) {}
      if (x.status === 401 && token) return reset('Session ended. Sign in again.');
      if (x.status === 429) retryAt = Date.now() + Math.max(60, Number(x.getResponseHeader('Retry-After')) || 0) * 1000;
      done(x.status, data);
    };
    x.send(body ? JSON.stringify(body) : null);
  }
  function later(fn, ms) {
    clearTimeout(timer);
    timer = setTimeout(fn, ms);
  }
  function compose(enabled) {
    el('send').disabled = el('draft').disabled = el('emoji').disabled = !enabled;
    if (!enabled) el('picker').hidden = true;
  }
  function clear() {
    ++epoch;
    clearTimeout(timer);
    busy = sending = reading = false;
    latest = read = '';
    retry = null;
    current = el('history').textContent = el('draft').value = '';
    compose(false);
    status('');
  }
  function reset(message) {
    clear();
    token = homeProof = el('who').textContent = el('list').textContent = el('title').textContent = '';
    alertsOn = true;
    alertsBusy = false;
    readStates = {};
    rowLast = {};
    dmUnread = roomUnread = false;
    applyTheme(null);
    renderAlerts();
    renderTabs();
    handoff.pending = null;
    el('login').hidden = false;
    el('app').hidden = true;
    el('pause').hidden = !home;
    label('start',home ? 'Retry with Switch profile' : 'Sign in');
    el('start').disabled = false;
    label('notice',message);
    label('code','');
  }
  function cancel(message) {
    if (handoff.pending) request('DELETE', handoff.pending.path, handoff.pending.body, function () {});
    reset(message);
  }
  function enter(d) {
    handoff.pending = null;
    token = d.token;
    alertsOn = d.switch_alerts !== false;
    alertsBusy = false;
    applyTheme(d.theme);
    el('start').disabled = true;
    label('code','');
    request('GET','users/@me',null,function (result,user) {
      if (result !== 200 || !user || user.id !== d.user_id) {
        revokeOnExit();
        return reset('Could not confirm your account.');
      }
      label('who',user.username);
      el('login').hidden = true;
      el('app').hidden = false;
      renderAlerts();
      list(true);
    });
  }
  function list(dm) {
    if (sending) return;
    clear();
    direct = dm;
    rowLast = {};
    label('list','');
    label('title',dm ? 'Direct messages' : 'Channels');
    renderTabs();
    status('Loading…');
    fetchReadStates();
    request('GET',dm ? 'users/@me/channels' : 'guilds/'+guild+'/channels',null,function (s,rows) {
      if (s !== 200 || !Array.isArray(rows)) return status('Could not load chats. Try Refresh later.');
      if (!dm) rows.sort(function (a,b) { return rooms.indexOf(a.id)-rooms.indexOf(b.id); });
      rows.forEach(function (row) {
        if (!row || !id(row.id)) return;
        var name;
        if (dm) {
          if (row.type !== 1 || !Array.isArray(row.recipients) || row.recipients.length !== 1) return;
          var peer = row.recipients[0];
          if (!peer || !id(peer.id)) return;
          name = '@ ' + (peer.global_name || peer.username);
        } else {
          if (row.guild_id !== guild || row.type !== 0 || rooms.indexOf(row.id) < 0) return;
          name = '# ' + row.name;
        }
        if (id(row.last_message_id)) rowLast[row.id] = row.last_message_id;
        var btn = put(el('list'),'button',name);
        btn.setAttribute('data-channel', row.id);
        btn.onclick = function () {
          if (sending || current === row.id) return;
          clear();
          current = row.id;
          refreshListDots();
          label('title',name);
          history();
        };
      });
      refreshListDots();
      status(el('list').firstChild ? 'Choose a conversation.' : 'No conversations yet.');
    });
  }
  function atBottom(log) {
    return log.scrollHeight-log.scrollTop-log.clientHeight <= 2;
  }
  function readingPosition(log) {
    if (atBottom(log)) return null;
    var top = log.getBoundingClientRect().top;
    for (var i = 0; i < log.children.length; i++) {
      var row = log.children[i], rect = row.getBoundingClientRect();
      if (rect.bottom > top) {
        return {id:row.getAttribute('data-message'), offset:rect.top-top};
      }
    }
    return {};
  }
  function markRead() {
    var log = el('history'), through = latest;
    if (!current || !through || reading || document.hidden || el('app').hidden || sending ||
        !atBottom(log) ||
        read.length > through.length || (read.length === through.length && read >= through)) return;
    var cid = current;
    reading = true;
    request('POST','channels/'+cid+'/messages/'+through+'/ack',{},function (s) {
      reading = false;
      if (s === 403 || s === 404) { clear(); status('Chat unavailable. Refresh the list.'); return; }
      if (s >= 200 && s < 300) {
        read = through;
        if (newer(through, readStates[cid])) readStates[cid] = through;
        refreshListDots();
        if (latest !== through) markRead();
      }
    });
  }
  el('history').onscroll = markRead;
  document.addEventListener('visibilitychange',function () {
    if (!document.hidden && current && !busy && !sending) history();
  });
  function history() {
    if (busy || sending || !current) return;
    if (document.hidden || el('app').hidden) return later(history,8000);
    busy = true;
    request('GET','channels/'+current+'/messages?limit=25',null,function (s,rows) {
      busy = false;
      if (el('app').hidden) return later(history,8000);
      var log = el('history');
      if (s === 403 || s === 404) { clear(); status('Chat unavailable. Refresh the list.'); return; }
      if (s !== 200 || !Array.isArray(rows)) {
        status('Could not refresh. Retrying…');
        return later(history,s === 429 ? 60000 : 15000);
      }
      // Anchor the first visible row across refreshes.
      var position = readingPosition(log), anchor = null;
      latest = '';
      log.textContent = '';
      rows.slice(0,25).reverse().forEach(function (m) {
        if (!m || !m.author) return;
        if (m === rows[0] && id(m.id)) latest = m.id;
        var item = put(log,'article','');
        if (id(m.id)) {
          item.setAttribute('data-message',m.id);
          if (position && position.id === m.id) anchor = item;
        }
        put(item,'b',m.author.global_name || m.author.username);
        if (m.timestamp) put(item,'time',new Date(m.timestamp).toLocaleString());
        if (m.content) put(item,'div',m.content);
        if (Array.isArray(m.attachments)) m.attachments.forEach(function (file) {
          put(item,'div',/^image\//.test(file.content_type) || /\.(png|jpe?g|gif|webp)$/i.test(file.filename) ? '[image]' : '[file]');
        });
      });
      if (!position) log.scrollTop = log.scrollHeight;
      else if (anchor) {
        log.scrollTop += anchor.getBoundingClientRect().top-log.getBoundingClientRect().top-position.offset;
      } else log.scrollTop = 0;
      compose(true);
      status(retry ? 'Send unconfirmed. Check the conversation before retrying.' : rows.length ? '' : 'No messages yet.');
      markRead();
      later(history,10000);
    });
  }
  el('send').onclick = function () {
    var content = el('draft').value.trim();
    if (!current || sending || !content) return;
    ++epoch;
    clearTimeout(timer);
    busy = reading = false;
    sending = true;
    compose(false);
    status('Sending…');
    if (!retry || retry.content !== content) {
      retry = {content:content,nonce:String(Date.now())+String(Math.floor(Math.random()*10000))};
    }
    request('POST','channels/'+current+'/messages',retry,function (s) {
      sending = false;
      if (s === 403 || s === 404) { clear(); status('Chat unavailable.'); return; }
      compose(true);
      if (s < 200 || s >= 300) {
        status('Send unconfirmed. Check the conversation before retrying.');
        return later(history,s === 429 ? 60000 : 10000);
      }
      retry = null;
      el('draft').value = '';
      el('history').scrollTop = el('history').scrollHeight;
      history();
    });
  };
  el('emoji').onclick = function () { el('picker').hidden = !el('picker').hidden; };
  ['😀','😂','❤️','👍','🎮','👋','🔥','👏'].forEach(function (emoji) {
    put(el('picker'),'button',emoji).onclick = function () {
      if (el('draft').value.length + emoji.length <= 2000) el('draft').value += emoji;
      el('picker').hidden = true;
    };
  });
  el('rooms').onclick = function () { list(false); };
  el('dm').onclick = function () { list(true); };
  el('reload').onclick = function () { if (current) { fetchReadStates(); history(); } else list(direct); };
  // Never block HOME exit or persist the browser token.
  function revokeOnExit() {
    if (!token) return;
    if (window.fetch) {
      try {
        window.fetch('/api/v1/auth/logout', {
          method:'POST', body:'{}', keepalive:true, redirect:'error',
          headers:{'Authorization':token, 'Content-Type':'application/json',
                   'X-Fluxer-Features':'channel_threads'}
        }).catch(function () {});
        return;
      } catch (ignore) {}
    }
    try { request('POST','auth/logout',{},function () {}); } catch (ignore) {}
  }
  el('out').onclick = function () {
    if (!token) return;
    clear();
    applyTheme(null);
    el('app').hidden = true;
    request('POST','auth/logout',{},function (s) {
      reset(s === 200 || s === 204 ? 'Signed out.' :
        'Chat cleared on this device. Server sign-out unconfirmed.');
    });
    token = el('who').textContent = el('list').textContent = '';
    label('notice','Signing out…');
    el('start').disabled = true;
    el('login').hidden = false;
  };
  function homeLogin(forceRefresh) {
    var version = epoch;
    if (document.hidden) return reset('Return to Chat to retry.');
    el('start').disabled = true;
    label('notice','Checking your Switch profile…');
    function failed() {
      if (version === epoch) reset('Could not verify this Switch profile. Close Chat and select your linked player.');
    }
    timer = setTimeout(failed, 9000);
    try {
      // HOME prefetches the selected player's proof. Use Lhub's normal
      // freshness window on launch. Only an explicit retry forces renewal.
      window.nx.lhub.requestNaIdToken(forceRefresh ? 0 : 3000,8000).then(function (result) {
        if (version !== epoch) return;
        if (document.hidden) return failed();
        var proof = result && result.token;
        if (typeof proof !== 'string' || proof.length > 16384 ||
            !/^[\w-]+\.[\w-]+\.[\w-]+$/.test(proof)) return failed();
        clearTimeout(timer);
        homeProof = proof;
        label('notice','Connecting to OpenPak Chat…');
        request('POST','auth/openpak/switch-login',{proof:proof},function (s,d) {
          if (s !== 200 || !d || !id(d.user_id) || typeof d.token !== 'string' ||
              !/^[!-~]+$/.test(d.token)) return failed();
          clearTimeout(timer);
          enter(d);
        });
      },failed);
    } catch (ignore) { failed(); }
  }
  // HOME requests CSS only after the visible frame callback unless already inlined.
  var sheet, loaded = !!el('chat-css');
  function styleChat(done) {
    if (loaded) return done();
    if (sheet) sheet.parentNode.removeChild(sheet);
    var link = sheet = document.createElement('link');
    link.rel = 'stylesheet';
    link.href = 'chat.css';
    link.onload = function () {
      if (sheet !== link) return;
      loaded = true;
      done();
    };
    document.head.appendChild(link);
  }
  function prepareHome(forceRefresh) {
    var version = epoch;
    el('start').disabled = true;
    el('pause').hidden = true;
    label('notice','Opening OpenPak Chat…');
    // Bound startup independently of the profile timeout.
    timer = setTimeout(function () {
      if (version === epoch) reset('Chat could not finish opening. Close Chat or try again.');
    },7000);
    function ready() {
      if (version !== epoch) return;
      if (document.hidden || document.readyState !== 'complete') return setTimeout(ready,250);
      if (typeof window.requestAnimationFrame !== 'function') return;
      window.requestAnimationFrame(function () {
        if (version !== epoch) return;
        function styled() {
          if (version !== epoch) return;
          setTimeout(function () {
            if (version !== epoch) return;
            if (document.hidden) return ready();
            clearTimeout(timer);
            if (paused) return reset('Startup check. Automatic sign-in is paused. No profile requested.');
            homeLogin(forceRefresh);
          },1000);
        }
        if (document.hidden) return ready();
        styleChat(styled);
      });
    }
    ready();
  }
  if (home) {
    var nb = el('notify');
    if (nb) nb.onclick = function () {
      if (!token || alertsBusy) return;
      var next = !alertsOn;
      alertsBusy = true; renderAlerts();
      function send(p) {
        if (typeof p !== 'string' || p.length > 16384 || !/^[\w-]+\.[\w-]+\.[\w-]+$/.test(p)) {
          alertsBusy = false; renderAlerts(); return status('Could not update alerts.');
        }
        homeProof = p;
        request('POST','users/@me/openpak/switch-home-alerts',{proof:p,enabled:next},function (s,d) {
          alertsBusy = false;
          if (s === 200 && d && typeof d.enabled === 'boolean') {
            alertsOn = d.enabled; renderAlerts();
            status(alertsOn ? 'Switch alerts on for this profile.' : 'Switch alerts off for this profile.');
          } else { renderAlerts(); status('Could not update alerts.'); }
        });
      }
      try {
        window.nx.lhub.requestNaIdToken(3000,8000).then(function (r) { send((r && r.token) || homeProof); }, function () { send(homeProof); });
      } catch (ignore) { send(homeProof); }
    };
    var leave = put(el('login'),'button','Close Chat');
    leave.id = 'leave';
    leave.onclick = function () {
      revokeOnExit();
      reset('Closing Chat…');
      try {
        if (window.nx && typeof window.nx.endApplet === 'function') window.nx.endApplet();
        else window.close();
      } catch (ignore) {}
      later(function () { label('notice','Use the system Close button to leave Chat.'); },1500);
    };
    var key = 'op.chat.pauseUntil', pause = el('pause'), paused = false;
    function setPause(on) {
      try {
        if (on) localStorage.setItem(key, String(Date.now()+600000));
        else localStorage.removeItem(key);
        if (on !== !!localStorage.getItem(key)) throw Error();
        paused = on;
        el('start').hidden = on;
        pause.textContent = on ? 'Resume automatic sign-in' : 'Pause automatic sign-in';
        reset(on ? 'Automatic sign-in paused for 10 minutes on this console. Close Chat and reopen to check.' : 'Automatic sign-in restored.');
      } catch (e) {
        label('notice','Could not save this setting. Keep other software closed.');
      }
    }
    pause.onclick = function () { setPause(!paused); };
    el('start').onclick = function () { prepareHome(true); };
    try {
      var left = Number(localStorage.getItem(key)) - Date.now();
      paused = left > 0 && left <= 600000;
    } catch (e) {}
    if (paused) {
      el('start').hidden = true;
      pause.textContent = 'Resume automatic sign-in';
    }
    prepareHome(false);
  } else {
    styleChat(function () {});
    var script = document.createElement('script');
    script.src = 'handoff.js';
    script.onload = function () {
      window.startChatHandoff(el,label,request,later,reset,enter,cancel,handoff,id);
      el('start').disabled = false;
      label('notice','Sign in to see your direct messages and channels.');
    };
    script.onerror = function () { label('notice','Reload Chat to sign in.'); };
    document.head.appendChild(script);
  }
  window.addEventListener('pagehide',function () {
    if (home) revokeOnExit();
    cancel('Sign in to continue.');
  });
}());
