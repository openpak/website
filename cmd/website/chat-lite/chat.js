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
  var token = '', pending = null, timer, epoch = 0, current = '', sending = false;
  var direct = true, busy = false, retryAt = 0;
  var latest = '', read = '', reading = false, retry = null;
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
    closeAlerts();
    token = el('who').textContent = el('list').textContent = el('title').textContent = '';
    pending = null;
    el('login').hidden = false;
    el('app').hidden = true;
    label('start',home ? 'Retry with Switch profile' : 'Sign in');
    el('start').disabled = false;
    label('notice',message);
    label('code','');
  }
  function cancel(message) {
    if (pending) request('DELETE', pending.path, pending.body, function () {});
    reset(message);
  }
  function poll() {
    if (Date.now() >= pending.end) return cancel('Code expired. Try again.');
    request('POST',pending.path + '/status',pending.body,function (s,d) {
      if (!s || s === 429 || s >= 500) return later(poll, 10000);
      if (s === 200 && d && d.status === 'pending') return later(poll, 3000);
      if (s !== 200 || !d || d.status !== 'completed' || !id(d.user_id) ||
          typeof d.token !== 'string' || !/^[!-~]+$/.test(d.token)) return reset('Sign-in ended. Try again.');
      enter(d);
    });
  }
  function enter(d) {
    pending = null;
    token = d.token;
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
      list(true);
    });
  }
  el('start').onclick = function () {
    if (home) return homeLogin();
    if (pending) return cancel('Sign-in cancelled.');
    el('start').disabled = true;
    request('POST','auth/handoff/initiate',{},function (s,d) {
      if (s === 429) return reset('Too many requests. Wait a minute before trying again.');
      if (s < 200 || s >= 300 || !d || d.return_method !== 'code' ||
          !/^[ABCDEFGHJKMNPQRSTUVWXYZ23456789]{6}-[ABCDEFGHJKMNPQRSTUVWXYZ23456789]{6}$/.test(d.code) ||
          !/^[A-Za-z0-9_-]{43}$/.test(d.poll_secret)) return reset('Could not start sign-in. Try again.');
      pending = {path:'auth/handoff/'+d.code,body:{poll_secret:d.poll_secret},end:Date.now()+300000};
      label('notice','On another device, open community.openpak.org/login?handoff=1 and enter this code. Only approve your own sign-in.');
      label('code',d.code);
      label('start','Cancel');
      el('start').disabled = false;
      later(poll,3000);
    });
  };
  function list(dm) {
    if (sending) return;
    clear();
    direct = dm;
    label('list','');
    label('title',dm ? 'Direct messages' : 'Channels');
    el('dm').className = dm ? 'active' : '';
    el('rooms').className = dm ? '' : 'active';
    status('Loading…');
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
        var btn = put(el('list'),'button',name);
        btn.onclick = function () {
          if (sending || current === row.id) return;
          clear();
          var old = el('list').querySelector('.active');
          if (old) old.className = '';
          btn.className = 'active';
          current = row.id;
          label('title',name);
          history();
        };
      });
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
    if (!direct || !current || !through || reading || document.hidden || el('app').hidden || sending ||
        !atBottom(log) ||
        read.length > through.length || (read.length === through.length && read >= through)) return;
    reading = true;
    request('POST','channels/'+current+'/messages/'+through+'/ack',{},function (s) {
      reading = false;
      if (s === 403 || s === 404) { clear(); status('Chat unavailable. Refresh the list.'); return; }
      if (s >= 200 && s < 300) {
        read = through;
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
  el('reload').onclick = function () { if (current) history(); else list(direct); };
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
  var revision = 0, deadline;
  var panel = el('alertsPanel'), change = el('alertChange'), check = el('alertRetry');
  var back = el('alertBack'), help = el('alertHelp'), note = el('alertState');
  function closeAlerts() {
    ++revision;
    clearTimeout(deadline);
    panel.hidden = true;
    change.onclick = null;
  }
  function alertAction(action, challenge) {
    var version = ++revision;
    var player = el('who').textContent;
    back.focus();
    change.onclick = null;
    help.hidden = change.hidden = check.hidden = true;
    note.textContent = 'Checking your Switch profile…';
    function failed() {
      if (version !== revision) return;
      ++revision;
      clearTimeout(deadline);
      note.textContent = 'Could not confirm alerts for ' + player + '.';
      check.hidden = false;
    }
    clearTimeout(deadline);
    deadline = setTimeout(failed, 30000);
    try {
      window.nx.lhub.requestNaIdToken(0,15000).then(function (result) {
        if (version !== revision || !token) return;
        if (!result || typeof result.token !== 'string' || result.token.length > 16384) return failed();
        request('POST','users/@me/openpak/home-alerts',{action:action,proof:result.token,challenge:challenge},function (s,d) {
          if (version !== revision) return;
          clearTimeout(deadline);
          if (s !== 200 || !d || typeof d.enabled !== 'boolean') return failed();
          var ready = typeof d.challenge === 'string' && /^[a-f0-9]{32}$/.test(d.challenge);
          note.textContent = d.enabled ? 'Alerts are on for ' + player + '.' :
            action === 'disable' ? 'Alerts are off.' : ready ? 'Turn on Switch alerts for ' + player + '?' :
            'Alerts are off. No single Switch confirmed for ' + player + '.';
          help.hidden = check.hidden = d.enabled || ready || action === 'disable';
          if (d.enabled || ready) {
            change.textContent = d.enabled ? 'Turn off alerts' : 'Turn on alerts';
            change.hidden = false;
            change.onclick = function () { alertAction(d.enabled ? 'disable' : 'enable',ready ? d.challenge : undefined); };
          }
        });
      },failed);
    } catch (ignore) { failed(); }
  }
  check.onclick = function () {
    if (token && !panel.hidden) alertAction('status');
  };
  el('alerts').hidden = !home;
  el('alerts').onclick = function () {
    if (!home || !token || sending || busy) return;
    el('app').hidden = true;
    panel.hidden = false;
    alertAction('status');
  };
  back.onclick = function () {
    closeAlerts();
    el('app').hidden = false;
    el('alerts').focus();
    history();
  };
  function homeLogin() {
    var version = epoch, bridge = window.nx && window.nx.lhub;
    el('start').disabled = true;
    label('notice','Checking your Switch profile…');
    function failed() {
      if (version === epoch) reset('Could not verify this Switch profile. Close Chat and select your linked player.');
    }
    timer = setTimeout(failed, 30000);
    try {
      bridge.requestNaIdToken(0,15000).then(function (result) {
        if (version !== epoch) return;
        var proof = result && result.token;
        if (typeof proof !== 'string' || proof.length > 16384 ||
            !/^[\w-]+\.[\w-]+\.[\w-]+$/.test(proof)) return failed();
        request('POST','auth/openpak/switch-login',{proof:proof},function (s,d) {
          if (s !== 200 || !d || !id(d.user_id) || typeof d.token !== 'string' ||
              !/^[!-~]+$/.test(d.token)) return failed();
          clearTimeout(timer);
          enter(d);
        });
      },failed);
    } catch (ignore) { failed(); }
  }
  if (home) homeLogin();
  window.addEventListener('pagehide',function () {
    if (home) revokeOnExit();
    cancel('Sign in to continue.');
  });
}());
