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
  // Construct a fresh composer URL from the public schedule only. Never
  // forward location.search, draft content, a room identifier or a roster.
  function eventDiscussion(card,ev) {
    const source = new Map([
      ['Mario Kart 8 · Wii U',['Mario Kart 8','mk8']],
      ['Mario Kart 8 Deluxe · Switch',['Mario Kart 8 Deluxe','mk8d']],
      ['Splatoon 3',['Splatoon 3','s3']],
    ]).get(ev.game);
    if(!source) return;
    const [game,kind]=source;
    const prefix=(kind==='s3'?kind:ev.game)+'/';
    if(!ev.id.startsWith(prefix))return;
    const id=ev.id.slice(prefix.length);
    if(!/^[1-9][0-9]{0,9}$/.test(id))return;
    const site=[...document.querySelectorAll('[data-verse-game]')].find(a=>a.dataset.verseGame===game);
    const community=site?.pathname.match(/^\/communities\/([0-9]+)$/)?.[1];
    if(!community)return;
    const preview=make('details','');
    const link=make('a','Open composer');
    link.href='https://verse.openpak.org/new?'+new URLSearchParams({community,event:kind+'-'+id});
    link.referrerPolicy='no-referrer';
    preview.append(make('summary','Share to OpenVerse'),make('p','Public · '+game+' · Review the event link and write a new post. Chat and room details stay here.'),link);
    card.append(preview);
  }
  let retrySend=false;
  let before = 0, search = '', eventID = '';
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
    reply = 0; eventID=''; retrySend=false;
    nonce = null;
    compose.reset();
    $('cancel').hidden = true;
  }
  $('cancel').onclick = reset;
  compose.oninput = () => { nonce = null; retrySend=false; if(compose.querySelector('select').value==='0')eventID=''; };
  async function run(action = 'list', data = {}) {
    if (busy) return;
    busy = true;
    const target = data.channel || channel;
    let transient=true;
    if(target!==channel || action==='queue' || action==='send') {
      before=0;search='';$('find-post').reset();
    }
    if(!['queue','audit','preview'].includes(action)) data={before,search,...data};
    if (action === 'list' && reviewing && !data.channel) action = 'queue';
    try {
      const response = await fetch('/account/community', {
        method: 'POST', redirect: 'error',
        body: new URLSearchParams({csrf, command: JSON.stringify({channel,action,...data})}),
      });
      transient=response.status>=500;
      if (!response.ok) throw new Error(response.status === 403 ?
        'Community pilot access or this action is unavailable.' : 'Community unavailable. Retrying…');
      const snapshot = await response.json();
      if(action==='download'){
        const bytes=Uint8Array.from(atob(snapshot.attachment),ch=>ch.charCodeAt(0));
        const link=document.createElement('a');
        link.href=URL.createObjectURL(new Blob([bytes],{type:'application/octet-stream'}));
        link.download=snapshot.filename;
        link.click();
        setTimeout(()=>URL.revokeObjectURL(link.href),30000);
        return;
      }
      if(action==='preview'||action==='audit'){
        const v=snapshot.preview;
        $('inspection').textContent=v ? (v.name ? 'Can view · '+['history','write','react','manage'].filter(k=>v[k]).join(' · ') : 'Hidden') :
          (snapshot.audit||[]).map(a=>new Date(a.at).toLocaleString()+' · '+a.actor+' · '+a.action+' '+(a.subject||'')).join('\n')||'No changes';
        return;
      }
      if(target!==channel || action==='override' || action==='category'){
        $('inspection').textContent=''; $('exception').reset(); $('policy').open=false;
      }
      if (target !== channel || (action === 'send' && nonce===data.nonce) || !snapshot.channels.find(c=>c.name===target)?.write) reset();
      channel = target;
      reviewing = action === 'queue';
      const signature = JSON.stringify([snapshot,reviewing,search,before,(snapshot.events||[]).map(ev=>Date.parse(ev.start)<=Date.now()&&Date.parse(ev.end)>Date.now())]);
      if (signature !== previous) render(snapshot);
      previous = signature;
      if(retrySend) {
        $('feedback').textContent='Delivery unconfirmed. Select Send to retry.';
      } else if (!['list','queue'].includes(action) || $('feedback').dataset.error) {
        $('feedback').textContent = ['list','queue'].includes(action) ? '' : action==='dismiss_welcome' ? 'Welcome dismissed' : 'Saved · '+action;
        delete $('feedback').dataset.error;
      }
    } catch (e) {
      previous = null;
      $('inspection').textContent='';$('policy').open=false;
      $('exception').reset();$('find-post').reset();before=0;search='';
      $('channel').hidden = $('permissions').hidden = $('access').hidden = true;
      $('events').replaceChildren();
      $('posts').replaceChildren();
      $('notices').replaceChildren();
      $('channels').replaceChildren();
      $('member-welcome').hidden = $('member-rules').hidden = true;
      $('feed').hidden = false;
      delete $('community').dataset.unread;
      reviewing = false;
      retrySend=Boolean(transient && nonce && (retrySend||action==='send'));
      if(!retrySend){ channel='updates';reset(); }
      $('feedback').dataset.error = 'true';
      $('feedback').textContent = e.message;
    } finally { busy = false; }
  }
  function render(s) {
    const here = s.channels.find(c => c.name === channel);
    const mod = here.manage === true;
    $('policy').hidden=!s.roles.includes('admin');
    if($('policy').hidden) { $('inspection').textContent='';$('exception').reset(); }
    $('category').elements.category.placeholder=here.category;
    $('slow').hidden=!mod;
    $('slow').elements.seconds.placeholder=String(here.slow||0);
    $('pending').textContent=mod ? (here.pending||0)+' awaiting Pakka' : '';
    $('older').hidden=!s.older || reviewing;
    $('older').onclick=()=>{before=s.older;run();};
    $('latest').hidden=!(before || search);
    $('latest').onclick=()=>{before=0;search='';$('find-post').reset();run();};
    $('follow').textContent=here.following?'Unfollow':'Follow';
    $('follow').onclick=()=>run(here.following?'unfollow':'follow');
    $('find-post').hidden=reviewing||here.history===false;
    $('community').dataset.unread = s.channels.filter(c => c.name !== 'welcome' && c.unread && !c.muted).length;
    $('permissions').hidden = $('access').hidden = !s.roles.includes('admin');
    $('member-welcome').hidden = channel !== 'updates' || !s.welcome || reviewing;
    $('member-rules').hidden = channel !== 'rules' || !here.history;
    $('welcome-rules').hidden = !$('member-rules').childElementCount || !s.channels.some(c=>c.name==='rules' && c.history);
    $('welcome-rules').onclick = () => run('list',{channel:'rules'});
    $('dismiss-welcome').onclick = () => run('dismiss_welcome');
    $('feed').hidden = channel !== 'updates';
    $('events').replaceChildren();
    if(channel==='updates') for(const game of s.offline||[]) {
      $('events').append(make('p',game+' · schedule unavailable'));
    }
    if(channel==='updates') for(const a of s.announcements||[]){
      const card=make('article','');
      card.append(make('strong','Pakka · '+a.title),make('p',a.body),make('small',a.key+' · revision '+a.revision));
      $('events').append(card);
    }
    const now=Date.now();
    for(const ev of s.events||[]){
      const start=Date.parse(ev.start), end=Date.parse(ev.end);
      const live=start<=now && now<end;
      const due=ev.remind && live && !s.channels.find(c=>c.name===ev.channel)?.muted;
      if(channel!=='updates' && channel!==ev.channel && !due)continue;
      const card=make('article','');
      card.append(make('strong',(due?'Reminder · ':'')+ev.game+' · '+ev.title),
        make('p',(live?'Live':now<start?'Upcoming':'Ended')+' · '+new Date(start).toLocaleString()+' – '+new Date(end).toLocaleString()));
      if(ev.detail)card.append(make('p',ev.detail));
      if(ev.code && now<end)card.append(make('code',ev.code));
      eventDiscussion(card,ev);
      if(now<end)card.append(button(ev.remind?'Remove reminder':'Remind me',()=>run(ev.remind?'forget':'remind',{event:ev.id})));
      card.append(button('Find players',()=>run('list',{channel:ev.channel})));
      if(channel===ev.channel && here.write && !reviewing && live)card.append(button('Plan a room',()=>{
        reset();eventID=ev.id;draft.value=ev.title;compose.querySelector('select').value='4';
        $('cancel').hidden=false;$('cancel').textContent='Cancel event room';draft.focus();
      }));
      $('events').append(card);
    }
    if(eventID && !(s.events||[]).some(ev=>ev.id===eventID&&Date.parse(ev.end)>now))reset();
    $('channels').replaceChildren(...s.channels.filter(c => c.name !== 'welcome').map(c => {
      const label = c.name === 'updates' ? 'Updates' : (c.private ? '🔒 ' : '# ') + c.name;
      const node = button((c.following?'★ ':'') + label + (c.reports ? ' · '+c.reports+' reports' : '') + (c.unread && !c.muted ? ' •' : ''), () => run('list',{channel:c.name}));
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
    $('topic').textContent = (here.private ? 'Private · ' : '# ') + channel + ' · '+here.category+(here.slow?' · '+here.slow+'s slow mode':'');
    $('queue').hidden = !mod;
    $('queue').textContent = reviewing ? 'Back to chat' : 'Review reports';
    $('queue').onclick = () => run(reviewing ? 'list' : 'queue',{channel});
    const channelMute=here.channel_muted ?? here.muted;
    $('mute').textContent = channelMute ? 'Unmute channel' : 'Mute channel';
    $('mute').onclick = () => run(channelMute ? 'unmute' : 'mute');
    for (const [scope,name] of [['category',here.notification_group],['app','app']]) {
      const key='mute-'+scope;
      $(key)?.remove();
      if(!here.notification_group)continue;
      const muted=here[scope+'_muted'];
      const entry=button((muted?'Unmute ':'Mute ')+name,()=>run(muted?'unmute':'mute',{scope}));
      entry.id=key;
      $('mute').after(entry);
    }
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
        el.append(make('b',p.players+'/'+p.capacity+' players · '+(p.expires?'until '+new Date(p.expires).toLocaleTimeString():'2h room')+' '));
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
      if(p.filename) el.append(button('Download '+p.filename+' · '+Math.ceil(p.size/1024)+' KB',()=>run('download',{post:p.id})));
      if (here.react) el.append(control((p.liked?'♥ ':'♡ ')+(p.likes||0),p.liked?'unlike':'like'));
      if (mod) el.append(control(p.pinned?'Unpin':'Pin',p.pinned?'unpin':'pin'));
      if (p.author !== user) el.append(control('Report','report'));
      if (p.author === user || mod) el.append(control('Remove','remove'));
      if (mod && p.review) el.append(make('strong',' Pakka · '+p.review.replaceAll('_',' ')));
      if (mod && p.reported) el.append(control('Dismiss report','dismiss'));
      return el;
    }));
    if (reviewing && !s.posts.length) $('posts').append(make('p','No open reports.'));
    if (!reviewing && here.verse_url) {
      const room=make('a','Open #'+channel+' on OpenVerse');
      room.href=here.verse_url;
      $('posts').prepend(room,make('p','Earlier messages · Read only'));
    }
    if (!reviewing && !s.posts.length && here.write) $('posts').append(make('p','No messages yet. Start the conversation.'));
  }
  compose.onsubmit = e => {
    e.preventDefault();
    nonce ||= crypto.randomUUID();
    const file=$('attachment').files[0];
    const command={body:draft.value.trim(),event:eventID,capacity:Number(compose.querySelector('select').value),nonce,post:reply};
    if (!file) { if(command.body) run('send',command); return; }
    if (!file.size || file.size>1048576 || command.capacity || !/^[a-z0-9][a-z0-9_. ()-]{0,95}$/i.test(file.name)) {
      $('feedback').textContent='Use a regular message and a file up to 1 MiB with a simple filename.';
      return;
    }
    const reader=new FileReader();
    reader.onload=()=>{if(command.nonce===nonce)run('send',{...command,body:command.body||'Attachment',filename:file.name,attachment:reader.result.split(',')[1]});};
    reader.onerror=()=>{$('feedback').textContent='Could not read the file.';};
    reader.readAsDataURL(file);
  };
  $('audit').onclick=()=>run('audit');
  $('exception').onsubmit=e=>{
    e.preventDefault();
    const f=e.currentTarget.elements;
    run(e.submitter.value,{[f.kind.value]:f.who.value.trim(),scope:f.scope.value,capability:f.capability.value,effect:f.effect.value});
  };
  $('category').onsubmit=e=>{e.preventDefault();run('category',{category:e.currentTarget.elements.category.value.trim()});};
  $('slow').onsubmit=e=>{e.preventDefault();run('slow',{seconds:Number(e.currentTarget.elements.seconds.value)});};
  $('find-post').onsubmit=e=>{e.preventDefault();before=0;search=e.currentTarget.elements.term.value.trim();run();};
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
})();
