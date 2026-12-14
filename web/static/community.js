(() => {
  const $ = id => document.getElementById(id);
  const {csrf, user} = $('community').dataset;
  const make = (tag, text) => {
    const node = document.createElement(tag);
    node.textContent = text;
    return node;
  };
  function button(text, fn) {
    const node = make('button', text);
    node.type = 'button';
    node.onclick = fn;
    return node;
  }
  let channel = 'updates', reviewing = false, busy = false, reply = 0, nonce, previous;
  const device = $('device'), results = $('results');
  let options = [], saving = false;
  function showCounts(saved = false) {
    const row = options[device.value];
    $('works').disabled = $('broken').disabled = !row || saving;
    $('counts').textContent = (saved ? 'Result saved. ' : '') + (row ?
      row.works+' worked · '+row.broken+' didn’t work' : 'Choose the setup you tested.');
  }
  async function loadResults(works) {
    if (saving) return;
    const row = options[device.value], data = {};
    if (works !== undefined) {
      if (!row) return;
      Object.assign(data,{game:row.game,client:row.client,os:row.os,works});
    }
    saving = true;
    device.disabled = $('works').disabled = $('broken').disabled = true;
    $('counts').textContent = 'Checking results…';
    try {
      const res = await fetch('/account/community/results',{method:'POST',redirect:'error',
        body:new URLSearchParams({csrf,result:JSON.stringify(data)})});
      if(!res.ok) throw Error();
      const verse = new URLSearchParams(location.search).get('verse');
      options = (await res.json()).options || [];
      options.sort((a,b)=>Number(b.verse===verse)-Number(a.verse===verse)||a.name.localeCompare(b.name));
      device.length = 1;
      options.forEach((v,i)=>device.add(new Option(v.name+' ('+v.console+') · '+v.client+' / '+v.os,String(i))));
      const index = options.findIndex(v=>row ? v.game===row.game && v.client===row.client && v.os===row.os : v.verse===verse);
      device.value = index<0 ? '' : String(index);
      saving = false;
      device.disabled = false;
      showCounts(works!==undefined);
    } catch {
      saving = false;
      $('counts').textContent = 'Results unavailable. Reopen this panel to retry.';
    }
  }
  device.onchange = () => showCounts();
  $('works').onclick = () => loadResults(true);
  $('broken').onclick = () => loadResults(false);
  results.ontoggle = () => { if(results.open) loadResults(); };
  if(new URLSearchParams(location.search).has('verse')) results.open=true;
  const compose = $('compose');
  const draft = compose.querySelector('input');
  function reset() {
    reply = 0;
    nonce = null;
    compose.reset();
    $('cancel').hidden = true;
  }
  $('cancel').onclick = reset;
  compose.oninput = () => { nonce = null; };
  async function run(action = 'list', data = {}) {
    if (busy) return;
    busy = true;
    const target = data.channel || channel;
    if (action === 'list' && reviewing && !data.channel) action = 'queue';
    try {
      const response = await fetch('/account/community', {
        method: 'POST', redirect: 'error',
        body: new URLSearchParams({csrf, command: JSON.stringify({channel,action,...data})}),
      });
      if (!response.ok) throw new Error(response.status === 403 ?
        'Community pilot access or this action is unavailable.' : 'Community unavailable. Retrying…');
      const snapshot = await response.json();
      if (target !== channel || action === 'send') reset();
      channel = target;
      reviewing = action === 'queue';
      const signature = JSON.stringify([snapshot,reviewing]);
      if (signature !== previous) render(snapshot);
      previous = signature;
      if (!['list','queue'].includes(action) || $('feedback').dataset.error) {
        $('feedback').textContent = ['list','queue'].includes(action) ? '' : 'Saved · '+action;
        delete $('feedback').dataset.error;
      }
    } catch (e) {
      previous = null;
      $('channel').hidden = $('permissions').hidden = $('access').hidden = true;
      $('posts').replaceChildren();
      $('notices').replaceChildren();
      $('channels').replaceChildren();
      $('feed').hidden = false;
      delete $('community').dataset.unread;
      channel = 'updates'; reviewing = false;
      reset();
      $('feedback').dataset.error = 'true';
      $('feedback').textContent = e.message;
    } finally { busy = false; }
  }
  function render(s) {
    const here = s.channels.find(c => c.name === channel);
    const mod = s.roles.some(r => r === 'admin' || r === 'moderator');
    $('community').dataset.unread = s.channels.filter(c => c.unread && !c.muted).length;
    $('permissions').hidden = $('access').hidden = !s.roles.includes('admin');
    $('feed').hidden = channel !== 'updates';
    $('channels').replaceChildren(...s.channels.map(c => {
      const label = c.name === 'updates' ? 'Pakka Updates' : (c.private ? '🔒 ' : '# ') + c.name;
      const node = button(label + (c.reports ? ' · '+c.reports+' reports' : '') + (c.unread && !c.muted ? ' •' : ''), () => run('list',{channel:c.name}));
      node.setAttribute('aria-current', String(c.name === channel));
      return node;
    }));
    $('notices').replaceChildren();
    for (const n of s.notices || []) {
      const row = make('article','');
      row.append(make('b','Private · Pakka warning #'+n.post+' · '+n.status),
        make('p',n.category+' · '+n.count+' of 3 at issue · '+new Date(n.issued).toLocaleString()));
      if (n.until) row.append(make('p','Original timeout end · '+new Date(n.until).toLocaleString()));
      if (n.status === 'issued') row.append(button('Appeal to staff',()=>run('appeal',{post:n.post})));
      $('notices').append(row);
    }
    for (const n of s.appeals || []) {
      const row = make('article','');
      row.append(make('b','Private appeal · Post #'+n.post+' · '+n.category),
        button('Reverse warning',()=>run('reverse',{post:n.post})),
        button('Uphold',()=>run('uphold',{post:n.post})));
      $('notices').append(row);
    }
    $('channel').hidden = false;
    $('topic').textContent = (here.private ? 'Private · ' : '# ') + channel;
    $('queue').hidden = !mod;
    $('queue').textContent = reviewing ? 'Back to chat' : 'Review reports';
    $('queue').onclick = () => run(reviewing ? 'list' : 'queue',{channel});
    $('mute').textContent = here.muted ? 'Unmute' : 'Mute';
    $('mute').onclick = () => run(here.muted ? 'unmute' : 'mute');
    $('read').hidden = reviewing || !s.posts.length || !here.unread;
    $('read').onclick = () => run('read',{post:Math.max(...s.posts.map(p=>p.id))});
    compose.hidden = reviewing || !here.write;
    $('posts').replaceChildren(...s.posts.map(p => {
      const el = document.createElement('article');
      const who = p.author === user ? 'You' : 'Player ' + p.author.slice(0,8);
      el.append(make('b',who+' · #'+p.id+' '),make('time',new Date(p.created).toLocaleString()));
      if (p.pinned) el.append(make('strong',' · Pinned'));
      if (p.reply) el.append(make('small',' ↳ #'+p.reply));
      el.append(make('p',p.body));
      const control = (label, action) => button(label, () => run(action,{post:p.id}));
      if (p.capacity) {
        el.append(make('b',p.players+'/'+p.capacity+' players · 2h room '));
        if (p.joined) el.append(control(p.own ? 'Close room' : 'Leave','leave'));
        else if (p.players < p.capacity && here.write) el.append(control('Join room','join'));
      }
      if (here.write && !reviewing) el.append(button('Reply', () => {
        reply = p.id;
        nonce = null;
        $('cancel').hidden = false;
        $('cancel').textContent = 'Cancel reply to #'+reply;
        draft.focus();
      }));
      if (here.write) el.append(control((p.liked?'♥ ':'♡ ')+(p.likes||0),p.liked?'unlike':'like'));
      if (mod) el.append(control(p.pinned?'Unpin':'Pin',p.pinned?'unpin':'pin'));
      if (p.author !== user) el.append(control('Report','report'));
      if (p.author === user || mod) el.append(control('Remove','remove'));
      if (mod && p.review) el.append(make('strong',' Pakka · '+p.review.replaceAll('_',' ')));
      if (mod && p.reported) el.append(control('Dismiss report','dismiss'));
      return el;
    }));
    if (reviewing && !s.posts.length) $('posts').append(make('p','No open reports.'));
    if (!reviewing && !s.posts.length && here.write) $('posts').append(make('p','No messages yet. Start the conversation.'));
  }
  compose.onsubmit = e => {
    e.preventDefault();
    nonce ||= crypto.randomUUID();
    run('send',{body:draft.value, capacity:Number(compose.querySelector('select').value),nonce,post:reply});
  };
  $('permissions').onsubmit = e => {
    e.preventDefault();
    const fields = e.currentTarget.elements;
    run(e.submitter.value,{channel:fields.room.value.trim(),role:fields.role.value.trim()});
  };
  $('access').onsubmit = e => {
    e.preventDefault();
    run(e.submitter.value,{target:$('access').querySelector('input').value.trim(),role:$('access').elements.role.value});
  };
  $('feedback').textContent = '';
  run();
  document.addEventListener("community-read-all", () => run("read_all"));
  document.addEventListener("community-refresh", () => {if (document.hidden) run();});
  setInterval(() => { if (!document.hidden) run(); },6000);
  document.addEventListener('visibilitychange',() => { if (!document.hidden) run(); });
  if (!$('ask')) return;
  let conversation;
  async function assistant(path,method='GET',body) {
    const res = await fetch('/account/community/pakka/'+path,{method,redirect:'error',
      headers:{'X-CSRF-Token':csrf,'Content-Type':'application/json'},body:JSON.stringify(body)});
    if (!res.ok) throw new Error('Assistant unavailable');
    return res;
  }
  let waiting = false;
  async function task(fn) {
    if (waiting) return;
    waiting = true;
    $('assistant-status').textContent = 'Connecting…';
    try { await fn(); $('assistant-status').textContent = ''; }
    catch { $('assistant-status').textContent = 'Pakka could not complete this request. Try again or contact support.'; }
    finally { waiting = false; }
  }
  async function state() {
    const s = await (await assistant('state')).json();
    if (!s.available || !s.eligible) throw new Error();
    $('consent').hidden = s.consent;
    $('session').hidden = !s.consent;
  }
  $('ask').onclick = () => {
    $('assistant').hidden = !$('assistant').hidden;
    if (!$('assistant').hidden) task(state);
  };
  $('accept').onclick = () => task(async()=>{ await assistant('consent','POST',{}); await state(); });
  for (const id of ['erase','withdraw']) $(id).onclick = () => task(async()=>{
    if (id === 'withdraw') await assistant('consent','DELETE');
    else if (conversation) await assistant('conversations/'+conversation,'DELETE');
    conversation = null;
    $('answers').replaceChildren();
    await state();
  });
  $('question').onsubmit = e => {
    e.preventDefault();
    task(async()=>{
      conversation ||= (await (await assistant('conversations','POST',{})).json()).id;
      const input = $('question').querySelector('input');
      const text = input.value;
      const response = await assistant('conversations/'+conversation+'/messages','POST',{text});
      const answer = make('p','');
      $('answers').append(make('b',text),answer);
      input.value = '';
      for (const block of (await response.text()).split(/\r?\n\r?\n/)) {
        if (/^event: *error/m.test(block)) throw new Error();
        if (/^event: *delta/m.test(block)) answer.textContent += JSON.parse(block.match(/^data: *(.*)/m)[1]).text;
      }
      if (!answer.textContent) throw new Error();
    });
  };
})();
