// SPDX-License-Identifier: AGPL-3.0-or-later
import {test} from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import vm from 'node:vm';
const source=['menus','calendar','game-controls','group-controls','tickets','home','reports'].map(n=>readFileSync(new URL('./'+n+'.js',import.meta.url),'utf8')).join('\n');
const game={game:'17',title:'Kart · Switch'};
const setup={...game,device:'Harbor · Linux',setup:'harbor-linux',worked:3,failed:1};
function fixture(groupRPC){
  const sent=[],calls=[],reactions=[];
  const dm={type:1,recipientIds:new Set([42n,55n])};
  const bot={id:55n,isBot:true};
  const state={user:{id:42n},authSession:{userId:42n},authTokenType:'session',
    channelRepository:{channelData:{findUnique:async()=>dm}},
    apiContext:{services:{users:{findUnique:async()=>bot}}},
    channelService:{interactions:{addReaction:async req=>reactions.push(req.emoji)}},
    messageRequestService:{sendMessage:async req=>{
      assert.equal(req.channelId,70n);
      assert.equal(req.data.allowed_mentions.parse.length,0);
      sent.push(req.data.content);
      return {id:String(100+sent.length),channel_id:'70',author:{id:'55'},content:req.data.content};
    }},
  };
  const ctx={get:key=>state[key]};
  const scope=vm.createContext({Buffer,
    opSettings:{FLUXER_LOBBY_ACTIONS:true,FLUXER_LOBBY_BOT:'55',FLUXER_REPORT_ACTIONS:true,FLUXER_REPORT_BOT:'55'},opSock:true,opFile:true,
    isSignInRefused:()=>false,opSubject:async()=>'subject',
    opRPC:async(route,req)=>{
      if (groupRPC) { assert.equal(route,'/lobby'); assert.equal(req.actor,'subject'); calls.push(req.action); return groupRPC(req.action); }
      assert.equal(route,'/game-report');
      assert.equal(req.actor,'subject');
      calls.push(req.action);
      if (req.action==='!games')return {value:'Catalogue',reports:[game],next:'!games #2'};
      if (req.action==='!game 17')return {value:'Grid',reports:[setup]};
      return {value:'Saved'};
    },
  });
  vm.runInContext(source,scope);
  const send=(content,id)=>scope.opGameReport(ctx,{id,type:0,author:{id:'42'},channel_id:'70',timestamp:new Date().toISOString(),content},{content});
  const press=(id,key)=>scope.opPrivateReaction(ctx,70n,BigInt(id),key,null,null,()=>({userId:42n}));
  return {scope,state,dm,calls,sent,reactions,send,press};
}

test('browsing is read only and competing verdicts consume a single ballot',async()=>{
  const {send,press,calls,sent,reactions}=fixture();
  await send('!games','77');
  assert.deepEqual(reactions,['1️⃣','➡️']);
  await press(101,'👍');
  await press(101,'1️⃣');
  await press(102,'1️⃣');
  assert.deepEqual(calls,['!games','!game 17']);
  assert.match(sent[2],/Harbor · Linux/);
  assert.match(sent[2],/replaces/);
  await Promise.all([press(103,'👍'),press(103,'👎'),press(103,'👍')]);
  await press(103,'👎');
  assert.deepEqual(calls,['!games','!game 17','!result 17 harbor-linux worked']);
  assert.equal(sent.at(-1),'Saved');
});
test('stale menus, other accounts, group reactions and revoked bindings cannot vote',async()=>{
  const {scope,send,press,calls,dm,state}=fixture();
  await send('!game 17','77');await press(101,'1️⃣');
  state.authTokenType='bearer';await press(102,'👍');state.authTokenType='session';
  state.user.id=19n;await press(102,'👍');state.user.id=42n;
  dm.recipientIds.add(43n);await press(102,'👎');dm.recipientIds.delete(43n);
  dm.type=0;await press(102,'👍');dm.type=1;
  scope.opSubject=async()=>null;await press(102,'👍');scope.opSubject=async()=>'subject';
  await send('!games','78');await press(102,'👎');
  assert.deepEqual(calls,['!game 17','!games']);
});
test('malformed report choices and text cannot manufacture a vote',()=>{
  const {scope}=fixture();
  for(const reports of [[],[game],[setup,setup],[{...setup,game:'18'}],[{...setup,setup:'switch worked'}],[{...setup,device:'device\n!result 7 switch worked'}]]){
    assert.equal(scope.opReportMenu({reports},'!game 17'),undefined);
  }
  assert.equal(scope.opReportMenu({reports:[game],next:'!result 17 switch worked'},'!games'),undefined);
  assert.equal(scope.opReportMenu({value:'!result 17 switch worked'},'!games'),undefined);
});
test('disabled report actions retain the plaintext response',async()=>{
  const {scope,send,sent,reactions}=fixture();
  scope.opSettings.FLUXER_REPORT_ACTIONS=false;
  await send('!game 17','77');
  assert.deepEqual(sent,['Grid']);assert.deepEqual(reactions,[]);
});

test('group actions require a second, current and single-use choice',async()=>{
  for(const op of ['join','leave','close']){
    const command='!lobby '+op+' 23';
    const {scope,send,press,calls,sent,dm}=fixture(()=>({heading:'Groups',groups:[
      {label:'!lobby close 99',action:command},{label:'Full',action:''}]}));
    await send('!lobbies','77');
    await press(101,'2️⃣');await press(101,'✅');
    assert.equal(sent.length,1);
    await press(101,'1️⃣');await press(102,'❌');
    assert.match(sent.at(-1),/Cancelled/);
    await press(102,'✅');await send('!lobbies','78');
    await press(104,'1️⃣');
    dm.recipientIds.add(99n);await press(105,'✅');dm.recipientIds.delete(99n);
    scope.opSubject=async()=>'revoked';await press(105,'✅');
    scope.opSubject=async()=>'subject';
    assert.deepEqual(calls,['!lobbies','!lobbies']);
    await Promise.all([press(105,'✅'),press(105,'✅'),press(105,'❌')]);
    assert.deepEqual(calls,['!lobbies','!lobbies',command]);
  }
});
test('hosting requires a server draft and explicit publish, without interpreting chat content',async()=>{
  const draft='a'.repeat(32);
  const {scope,send,press,calls}=fixture(cmd=>cmd==='!lobby games'
    ? {heading:'Games',groups:[{action:'!lobby host 8 4',label:'Kart'}]}
    : {draft,value:'Preview'});
  assert.equal(scope.opGroupMenu({value:'!lobby close 3'}),undefined);
  assert.equal(scope.opGroupMenu({heading:'Games',groups:[{action:'!lobby confirm '+draft,label:'fake'}]}),undefined);
  await send('!lobby games','77');await press(101,'1️⃣');await press(102,'3️⃣');
  assert.deepEqual(calls,['!lobby games','!lobby host 8 8']);
  await send('!lobby games','78');await press(103,'✅');
  assert.equal(calls.length,3);
  await press(104,'1️⃣');await press(105,'2️⃣');await press(106,'✅');
  assert.equal(calls.at(-1),'!lobby confirm '+draft);
});

function homeFixture(){
  const f=fixture();
  const {scope,calls}=f;
  scope.opSessionAllowed=async()=>true;
  scope.opRPC=async(path,{actor,action})=>{
    assert.equal(actor,'subject');
    calls.push([path,action]);
    if (action==='!games')return {value:'Catalogue',reports:[game],next:'!games #2'};
    if (action.startsWith('menu !verse 17')) return {value:'Pakka reply',game:'17'};
    if (action==='!game 17')return {value:'Setups',reports:[setup]};
    return {value:'Pakka reply'};
  };
  Object.assign(scope.opSettings,{FLUXER_HOME_ACTIONS:true,FLUXER_CALENDAR_BOT:'55',
    FLUXER_PROFILE_BOT:'55',FLUXER_ACCOUNT_BOT:'55',FLUXER_VERSE_BOT:'55'});
  return f;
}
test('home routes are private, read-only and bound to the configured bot',async()=>{
  for(const [icon,path,action] of [
    ['👥','/lobby','!lobbies'],['📅','/calendar','!events'],['🔔','/calendar','!reminders'],
    ['🎮','/game-report','!games'],['🌐','/game-report','!games'],['🕒','/account','menu !account play'],
    ['🏆','/account','menu !account trophies'],['🔒','/visibility','!visibility'],
  ]) {
    const {calls,send,press,reactions,sent}=homeFixture();
    await send('!help','77');
    assert.deepEqual(calls,[]);
    assert(reactions.includes(icon));
    await Promise.all([press(101,icon),press(101,'🏆')]);
    assert.deepEqual(calls,[[path,action]]);
    await press(102,'🏠');
    assert.match(sent.at(-1),/OpenPak  ·  Pakka/);
    assert.equal(calls.length,1);
  }
  const {scope,send,reactions,press,calls}=homeFixture();
  scope.opSettings.FLUXER_ACCOUNT_BOT='99';
  await send('!help','88');
  assert(!reactions.includes('🏆'));
  await press(101,'🏆');
  scope.opSessionAllowed=async()=>false;
  await press(101,'🔒');
  assert.deepEqual(calls,[]);
});
test('OpenVerse picker, sorting, paging and setup shortcut never publish or vote',async()=>{
  const {scope,send,press,calls,sent}=homeFixture();
  await send('!help','77');
  await press(101,'🌐');await press(102,'1️⃣');
  await press(103,'⭐');await press(104,'🕒');await press(105,'🌐');await press(106,'➡️');
  assert.deepEqual(calls.map(c=>c[1]),['!games','menu !verse 17','menu !verse 17 popular','menu !verse 17','!games','!games #2']);
  await send('!game 17','78');
  await press(108,'🌐');
  assert.equal(calls.at(-1)[1],'menu !verse 17');
  assert.match(sent.at(-1),/Popular/);
  assert.equal(scope.opVersePicker({reports:[{game:'17 draft x',title:'Bad'}]},'!games'),undefined);
});
test('new help menu retires earlier confirmations and rebinding invalidates navigation',async()=>{
  const {scope,send,press,calls}=homeFixture();
  await send('!game 17','77');await press(101,'1️⃣');
  await send('!help','78');await press(102,'👍');
  await send('!help','79');await press(103,'🏆');
  scope.opSubject=async()=>'other';
  await press(104,'🏆');
  assert.deepEqual(calls,[['/game-report','!game 17']]);
});
test('a greeting opens navigation only when enabled and never reads account data',async()=>{
  const {scope,send,calls,sent}=homeFixture();
  scope.opSettings.FLUXER_HOME_ACTIONS=false;
  await send('hi','71');
  scope.opSettings.FLUXER_HOME_ACTIONS=true;
  await send('hi there','72');
  await send('hello\n!result 9','73');
  assert.equal(sent.length,0);
  for (const word of ['Hi','hello','MENU','👋🏽']) await send(word,word);
  assert.equal(sent.length,4);
  assert(sent.every(text=>text.includes('Game reports') && !text.includes('!')));
  assert.deepEqual(calls,[]);
});
test('search stays in the chosen section and consumes only one matching DM',async()=>{
  for (const icon of ['🌐','🎮']) {
    const {scope,send,press,calls,sent}=homeFixture();
    await send('kart','70');
    await send('hi','71');
    await press(101,icon);
    await press(102,'🔎');
    assert.match(sent.at(-1),/Cancel search/);
    await send('???','72');
    await send('no match','73');
    assert.match(sent.at(-1),/No matching/);
    const rpc=scope.opRPC;
    scope.opRPC=async(path,req)=>{
      await rpc(path,req);
      return {value:'Catalogue',reports:[game],next:'!games #2 kart'};
    };
    await Promise.all([send('kart','74'),send('kart','75')]);
    assert.match(sent.at(-1),icon==='🌐'?/OpenVerse · Choose/:/Online play · Choose/);
    await send('ignored','76');
    await press(105,'➡️');
    assert.deepEqual(calls.map(c=>c[1]),['!games','!games no match','!games kart','!games #2 kart']);
  }
});
test('pending search rejects ticket replies, revoked access, expiry and cancellation',async()=>{
  for(const kind of ['reply','revoked','expired','cancel','rebound']) {
    const {scope,send,press,calls,state}=homeFixture();
    await send('menu','77');await press(101,'🌐');await press(102,'🔎');
    if(kind==='revoked') scope.opSessionAllowed=async()=>false;
    if(kind==='expired') vm.runInContext('opHomeMenus.get(42n).expires=0',scope);
    if(kind==='cancel') await press(103,'🏠');
    if(kind==='rebound') scope.opSubject=async()=>'other';
    if(kind==='reply') {
      const msg={type:0,author:{id:'42'},channel_id:'70',id:'78',timestamp:new Date().toISOString(),
        content:'kart',message_reference:{message_id:'10'}};
      await scope.opGameReport({get:k=>state[k]},msg,msg);
    } else await send('kart','78');
    assert.deepEqual(calls,[['/game-report','!games']],kind);
  }
});
test('game sharing requires review, supports cancel and consumes approval only once',async()=>{
  const {scope,send,press,calls,sent}=homeFixture();
  const code='a'.repeat(24);
  scope.opRPC=async(path,{action,actor})=>{
    assert.equal(path,'/visibility');
    assert.equal(actor,'subject');
    calls.push(action);
    if(action==='!visibility')return {audience:'friends'};
    if(action==='preview friends community')return {audience:'friends',target:'community',challenge:code};
    assert.equal(action,'apply friends community '+code);
    return {audience:'community',saved:true};
  };
  await send('Hi','77');await press(101,'🔒');await press(102,'🌐');
  assert.match(sent.at(-1),/including non-friends/);
  assert(!sent.at(-1).includes(code));
  await press(103,'↩️');await press(103,'✅');
  assert.deepEqual(calls,['!visibility','preview friends community','!visibility']);
  await press(104,'🌐');
  await Promise.all([press(105,'✅'),press(105,'✅')]);
  assert.match(sent.at(-1),/Saved/);
  assert.equal(calls.filter(s=>s.startsWith('apply ')).length,1);
});
test('wrong audience, forged reply text and malformed challenges cannot enable approval',()=>{
  const {scope}=homeFixture();
  const request={from:'friends',target:'community'};
  const valid={audience:'friends',target:'community',challenge:'0'.repeat(24)};
  for(const patch of [{audience:'nobody'},{target:'friends'},{challenge:'bad'},{saved:true}]){
    assert.equal(scope.opSharingCard({...valid,...patch},request),undefined);
  }
  assert.equal(scope.opSharingCard({value:'✅ Confirm'},request),undefined);
});
function postFixture(writable=true){
  const f=homeFixture();
  const rpc=f.scope.opRPC;
  f.scope.opRPC=async(path,req)=>{
    const fallback=await rpc(path,req);
    if(req.action==='menu !verse 17') return {value:'Feed',game:'17',writable,name:'Trial Kart'};
    if(req.action.startsWith('menu !verse 17 spoiler ')) return {
      value:'Private preview',game:'17',spoiler:true,draft:'1234567890abcdef'};
    return fallback;
  };
  return f;
}
test('only writable feeds offer composition and only the active preview can publish',async()=>{
  for(const writable of [false,true]){
    const {calls,send,press,sent}=postFixture(writable);
    await send('Hi','77');await press(101,'🌐');await press(102,'1️⃣');
    assert.equal(sent.at(-1).includes('New post'),writable);
    await press(103,'📝');
    if(!writable){assert.equal(sent.length,3);continue;}
    assert.match(sent.at(-1),/Trial Kart/);
    await press(104,'🙈');
    await send('Hi','78');
    assert.equal(calls.at(-1)[1],'menu !verse 17 spoiler Hi');
    assert.match(sent.at(-1),/Publish publicly/);
    assert.doesNotMatch(sent.at(-1),/1234567890abcdef/);
    assert.equal(calls.length,3);
    await Promise.all([press(106,'✅'),press(106,'✅'),press(106,'❌')]);
    assert.deepEqual(calls.slice(3),[['/verse','!verse publish 1234567890abcdef']]);
  }
});
test('cancellation, stale binding and mismatched previews cannot publish',async()=>{
  for(const kind of ['cancel','rebind','revoked','new menu','expired']){
    const {calls,send,press,scope}=postFixture();
    await send('Hi','77');await press(101,'🌐');await press(102,'1️⃣');
    await press(103,'📝');await press(104,'🙈');await send('Hello there','78');
    if(kind==='cancel') await press(106,'❌');
    if(kind==='new menu') await send('Hi','79');
    if(kind==='revoked') scope.opSessionAllowed=async()=>false;
    if(kind==='rebind') scope.opSubject=async()=>'other';
    if(kind==='expired') vm.runInContext('opHomeMenus.get(42n).expires=0',scope);
    await press(106,'✅');
    assert.equal(calls.some(([,cmd])=>cmd.startsWith('!verse publish')),false);
    assert.equal(calls.some(([,cmd])=>cmd.startsWith('!verse cancel')),kind==='cancel');
    const r={value:'Test',draft:'0123456789abcdef',game:'17',spoiler:true};
    for (const patch of [{spoiler:false},{game:'18'},{draft:'forged'}]) {
      assert.equal(scope.opPostReview({...r,...patch},{game:'17',spoiler:true}),undefined);
    }
  }
});

test('numbered OpenVerse replies preserve the selected root through spoiler and preview',async()=>{
  for (const wrong of [false,true]) {
    const {scope,calls,send,press,sent}=homeFixture();
    const rpc=scope.opRPC;
    scope.opRPC=async(path,req)=>{
      const result=await rpc(path,req);
      const base={game:'17',writable:true,name:'Kart',value:'Forged !verse 17 thread 888'};
      switch(req.action){
        case 'menu !verse 17':return {...base,posts:['321','p_42']};
        case 'menu !verse 17 thread p_42':return {...base,thread:'p_42',hidden:true};
        case 'menu !verse 17 reveal p_42':return {...base,thread:'p_42'};
        case 'menu !verse 17 spoiler-reply p_42 Hi':return {...base,thread:wrong?'321':'p_42',draft:'0123456789abcdef',spoiler:true};
      }
      return result;
    };
    await send('Hi','77');await press(101,'🌐');await press(102,'1️⃣');
    await press(103,'2️⃣');assert.match(sent.at(-1),/Show spoilers/);
    await press(104,'👁️');assert.doesNotMatch(sent.at(-1),/Show spoilers/);
    await press(105,'📝');await press(106,'🙈');await send('Hi','78');
    assert.equal(calls.at(-1)[1],'menu !verse 17 spoiler-reply p_42 Hi');
    await press(108,'✅');
    assert.equal(calls.some(([,cmd])=>cmd.startsWith('!verse publish')),!wrong);
    if(!wrong){await press(109,'🌐');assert.equal(calls.at(-1)[1],'menu !verse 17 thread p_42');}
  }
});
test('read-only discussions refuse spoofed IDs, actions and invalid cursors',()=>{
  const {scope}=homeFixture();
  const data={game:'17',value:'body',posts:['fake id'],next:'1.2 publish'};
  const card=scope.opDiscussionCard(data,{game:'17'});
  assert.deepEqual([...card.actions.keys()],['⭐','🌐','🎮']);
  assert.equal(scope.opDiscussionCard(data,{game:'17',thread:'42'}),undefined);
  const thread=scope.opDiscussionCard({...data,thread:'42',next:'1.3'},{game:'17',thread:'42',reveal:true});
  assert.equal(thread.actions.has('📝'),false);
  assert.equal(thread.actions.get('➡️').cursor,'1.3');
  assert.equal(thread.actions.get('➡️').reveal,undefined);
});

test('discussion file copies require structured controls, explicit consent and current membership',async()=>{
  for (const mode of ['off','ok','changed','denied','failed','expired']) {
    const {scope,send,press,calls,sent}=homeFixture();
    scope.opSettings.FLUXER_VERSE_PREVIEWS=mode!=='off';
    let clean=0;
    const rpc=scope.opRPC;
    scope.opRPC=async(path,req)=>{
      const result=await rpc(path,req);
      if(path==='/verse-preview')return {value:'File',bytes:Buffer.from('fixture'),mime:'image/gif'};
      if(req.action==='menu !verse 17')return {...result,posts:['root']};
      if(req.action==='menu !verse 17 thread root')return {...result,thread:'root',file:'reply_1',value:'file other !verse 17 reveal root'};
      return result;
    };
    scope.opAttachPreview=async()=>{
      if(mode==='failed')throw Error('quota');
      if(mode==='changed')scope.opSubject=async()=>'other';
      if(mode==='denied')scope.opSessionAllowed=async()=>false;
      if(mode==='expired')vm.runInContext('opHomeMenus.get(42n).expires=0',scope);
      return ()=>{clean++;};
    };
    await send('Hi','77');await press(101,'🌐');await press(102,'1️⃣');await press(103,'1️⃣');
    assert.equal(sent.at(-1).includes('Copy image'),mode!=='off');
    assert.equal(calls.length,3);
    await Promise.all([press(104,'📎'),press(104,'📎')]);
    if(mode==='off'){assert.equal(calls.length,3);continue;}
    assert.deepEqual(calls.slice(3),[['/verse-preview','file reply_1 !verse 17 thread root']]);
    if(['denied','changed','expired'].includes(mode)){assert.equal(clean,1);assert.equal(sent.length,4);continue;}
    assert.match(sent.at(-1),mode==='ok'?/File/:/unavailable/);
    await press(105,'↩️');assert.equal(calls.at(-1)[1],'menu !verse 17 thread root');
  }
});

test('private history pages only open verified games, with a read-only route to game setups',async()=>{
  const {scope,send,press,calls,sent}=homeFixture();
  const rpc=scope.opRPC;
  scope.opRPC=async(path,req)=>{
    const fallback=await rpc(path,req);
    if(path!=='/account')return fallback;
    return {value:'!game 222',section:'play',page:req.action.endsWith(' 2')?2:1,pages:2,games:['17']};
  };
  await send('Hi','77');await press(101,'🕒');
  await press(102,'➡️');await press(103,'⬅️');
  await press(104,'1️⃣');await press(105,'🎮');
  assert.deepEqual(calls.map(c=>c[1]),['menu !account play','menu !account play 2','menu !account play','menu !verse 17','!game 17']);
  assert.match(sent.at(-1),/Choose your setup/);
  const a={section:'play',page:1,pages:1,value:'!game 17',games:['17 draft text']};
  assert.equal(scope.opHistoryCard(a,{nav:'🕒'},'55').actions.size,0);
  assert.equal(scope.opHistoryCard(a,{nav:'🏆'},'55'),undefined);
  assert.equal(scope.opHistoryCard({...a,pages:65536},{nav:'🕒'},'55'),undefined);
});
test('account pages are suppressed after a binding change during lookup',async()=>{
  const {scope,send,press,sent}=homeFixture();
  scope.opRPC=async()=>{scope.opSubject=async()=>'other';return {value:'sensitive'};};
  await send('Hi','77');await press(101,'🏆');
  assert.equal(sent.length,1);
});

test('mission controls preview a private offer and confirm at most once',async()=>{
  for (const mode of ['off','read','confirm','cancel','rebind','revoke','expired','superseded','tampered','uncertain']) {
    const {scope,send,press,calls,sent,reactions}=homeFixture();
    scope.opSettings.FLUXER_REWARD_ACTIONS=mode!=='off';
    const rpc=scope.opRPC;
    const code='0123456789abcdef0123456789abcdef';
    scope.opRPC=async(path,req)=>{
      await rpc(path,req);
      if(req.action==='menu !account rewards')return {
        value:'First game · 3 points',section:'rewards',page:1,pages:2,
        missions:mode==='read'?[]:[{label:'First game · 3 points',code:mode==='tampered'?'wrong':code,item:true}]};
      if(mode==='uncertain')throw Error('timed out');
      return {value:'Balance · 30 points'};
    };
    await send('Hi','77');await press(101,'🎁');
    if(mode==='off'){assert(!reactions.includes('🎁'));assert.equal(calls.length,0);continue;}
    assert.equal(calls[0][1],'menu !account rewards');
    await press(102,'1️⃣');
    if(mode==='read'||mode==='tampered'){assert.equal(sent.length,2);continue;}
    assert.match(sent.at(-1),/Claim this mission/);
    assert.match(sent.at(-1),/OpenVerse/);
    assert.equal(calls.length,1);
    if(mode==='cancel')await press(103,'↩️');
    if(mode==='rebind')scope.opSubject=async()=>'other';
    if(mode==='revoke')scope.opSessionAllowed=async()=>false;
    if(mode==='expired')vm.runInContext('opHomeMenus.get(42n).actions.get("✅").mission.until=1',scope);
    if(mode==='superseded')await send('Hi','78');
    await Promise.all([press(103,'✅'),press(103,'✅')]);
    assert.equal(calls.filter(([,a])=>a==='!account claim '+code).length,['confirm','uncertain'].includes(mode)?1:0);
    if(mode==='confirm')assert.match(sent.at(-1),/Balance · 30/);
    if(mode==='uncertain')assert.match(sent.at(-1),/Check your balance/);
    assert(!sent.join('').includes(code));
  }
});

test('server search and refresh never forward user text or join a room',async()=>{
  const {scope,send,press,sent,calls}=homeFixture();
  const rpc=scope.opRPC;
  let live=true;
  scope.opRPC=async(path,req)=>{
    const fallback=await rpc(path,req);
    if(req.action!=='!lobby servers')return fallback;
    return {servers:{total:3,responding:2,checked:1700000000,games:live?[
      {title:'Duck Game',seats:[[1,4]]},{title:'Pico Park',seats:[[2,8],[2,2]]}
    ]:[]}};
  };
  await send('Hi','77');await press(101,'🕹️');
  assert.match(sent.at(-1),/2\/3 servers responding/);
  await press(102,'🔎');await send('pico','78');
  assert.doesNotMatch(sent.at(-1),/Duck Game/);
  await press(104,'1️⃣');
  assert.match(sent.at(-1),/6 free/);
  assert.match(sent.at(-1),/Full/);
  live=false;
  await press(105,'🔄');
  assert.match(sent.at(-1),/Room list changed/);
  assert.deepEqual(calls,Array.from({length:4},()=>['/lobby','!lobby servers']));
});
test('unavailable servers and empty responses are distinct, invalid rooms do not get controls',()=>{
  const {scope}=homeFixture();
  const card=(responding,games=[])=>scope.opServerCard({servers:{total:10,responding,checked:1700000000,games}},{});
  assert.match(card(0).content,/unknown/);
  assert.match(card(9).content,/No occupied/);
  assert.equal(card(2,[{title:'Bad',seats:[[3,2]]}]).actions.has('1️⃣'),false);
  const games=Array.from({length:10},(_,i)=>({title:'Game '+i,seats:[[1,4]]}));
  const next=card(10,games).actions.get('➡️');
  assert.equal(next.index,1);
  const second=scope.opServerCard({servers:{total:10,responding:10,checked:1700000000,games}},next);
  assert.equal(second.actions.get('1️⃣').title,'Game 8');
  assert.equal(second.actions.get('⬅️').index,0);
});

test('OpenVerse add and remove use only the selected discussion target, once',async()=>{
  for (const mode of ['add','remove','failure']) {
    const {scope,calls,send,press,sent}=homeFixture();
    const rpc=scope.opRPC;
    scope.opRPC=async(path,req)=>{
      const result=await rpc(path,req);
      const base={game:'17',value:'!verse 33 react forged 🎮'};
      if(req.action==='menu !verse 17')return {...base,posts:['root']};
      if(req.action==='menu !verse 17 thread root')return {...base,thread:'root',targets:[
        {id:'root',label:'root'},{id:'r2',label:'second',counts:{'🔥':7},mine:{'🔥':mode==='remove'}}]};
      if(/ react | unreact /.test(req.action))return {value:mode==='failure'?'Denied':'Reaction updated.'};
      return result;
    };
    await send('Hi','77');await press(101,'🌐');await press(102,'1️⃣');await press(103,'1️⃣');
    await press(104,'2️⃣');assert.match(sent.at(-1),/second/);
    assert.match(sent.at(-1),mode==='remove'?/🔥  Remove yours   ·   7/:/🔥  Add   ·   7/);
    assert.equal(calls.length,3);
    await press(105,'🔥');await press(105,'🔥');
    assert.deepEqual(calls.slice(3),[['/verse','!verse 17 '+(mode==='remove'?'unreact':'react')+' r2 🔥']]);
    assert.match(sent.at(-1),mode==='failure'?/Could not confirm/:mode==='remove'?/Removed/:/Added/);
    await press(106,'↩️');assert.equal(calls.at(-1)[1],'menu !verse 17 thread root');
  }
});

function ticketFixture() {
  const f=homeFixture();
  Object.assign(f.scope.opSettings,{FLUXER_TICKET_GUILD:'123',FLUXER_TICKET_BOT:'55',FLUXER_TICKET_PARENT:'456'});
  const thread={id:'789',type:12,guild_id:'123',parent_id:'456',owner_id:'42',
    thread_metadata:{archived:false,locked:false,invitable:false}};
  const result={threads:[],members:[]},created=[];
  const svc=f.state.threadService={
    lists:{listGuildActive:async({userId,guildId})=>{
      assert.equal(userId,42n);assert.equal(guildId,123n);return result;
    }},
    creation:{
      authenticateParent:async(viewer,userId,id)=>{
        assert.equal(viewer.userId,42n);assert.equal(userId,42n);assert.equal(id,456n);
        return {channel:{type:0,id,guildId:123n}};
      },
      createTextThread:async req=>{
        created.push(req);assert.equal(req.user,f.state.user);assert.equal(req.type,12);
        assert.equal(req.invitable,false);assert.equal(req.parentAuth.channel.id,456n);
        return thread;
      },
    },
  };
  return {...f,thread,result,created,svc};
}
test('My tickets requires active private membership even for moderators',async()=>{
  const {thread,result,send,press,sent,calls}=ticketFixture();
  result.threads=[thread,{...thread,owner_id:'55',id:'790'},{...thread,id:'791'},
    {...thread,id:'792',type:11},{...thread,id:'793',guild_id:'99'},{...thread,id:'794',parent_id:'4'},
    {...thread,id:'795',owner_id:'44'},{...thread,id:'796',thread_metadata:{locked:true,archived:false}},
    {...thread,id:'797',thread_metadata:{locked:false,archived:true}}];
  result.members=result.threads.map(({id})=>({id,user_id:id==='791'?'43':'42'}));
  await send('Hi','77');await press(101,'🎫');
  assert.match(sent.at(-1),/2 active/);
  assert.deepEqual(sent.at(-1).match(/<#\d+>/g),['<#790>','<#789>']);
  result.members=[];
  await press(102,'🔄');assert.match(sent.at(-1),/No active/);assert.deepEqual(calls,[]);
});
test('new tickets require current consent, a valid parent and single-use confirmation',async()=>{
  for(const mode of ['create','cancel','denied','wrong parent','expired','uncertain']){
    const {scope,svc,created,send,press,sent}=ticketFixture();
    await send('Hi','77');await press(101,'🎫');await press(102,'➕');
    assert.match(sent.at(-1),/Staff can read/);assert.equal(created.length,0);
    if(mode==='denied')svc.creation.authenticateParent=async()=>{throw Error('denied');};
    if(mode==='expired')scope.opSessionAllowed=async()=>false;
    if(mode==='wrong parent')svc.creation.authenticateParent=async()=>({channel:{type:0,id:456n,guildId:555n}});
    if(mode==='uncertain')svc.creation.createTextThread=async()=>{created.push(1);throw Error('unknown');};
    if(mode==='cancel')await press(103,'↩️');
    await Promise.all([press(103,'✅'),press(103,'✅')]);
    assert.equal(created.length,['create','uncertain'].includes(mode)?1:0);
    assert.equal(sent.at(-1).includes('<#789>'),mode==='create');
    if(mode==='uncertain'){
      await send('Hi','78');await press(105,'🎫');await press(106,'➕');await press(107,'✅');
      assert.equal(created.length,1);assert.match(sent.at(-1),/wait a minute/);
    }
  }
});
test('private game card is opt-in, reviewed and scoped to the current audience',async()=>{
  const {scope,send,press,calls,sent}=homeFixture();
  scope.opSettings.FLUXER_FRIEND_PROFILES=true;
  const code='b'.repeat(24);
  scope.opRPC=async(path,{action})=>{
    assert.equal(path,'/visibility');
    calls.push(action);
    if(action==='!visibility')return {audience:'friends',card:false};
    if(action==='card-review friends on')return {audience:'friends',card:false,target:'on',challenge:code};
    assert.equal(action,'card-save friends on '+code);
    return {audience:'friends',card:true,saved:true};
  };
  await send('Hi','77');await press(101,'🔒');await press(102,'🪪');
  assert.match(sent.at(-1),/five recent games/);
  assert(!sent.at(-1).includes(code));
  await press(103,'✅');
  assert.match(sent.at(-1),/Fluxer game card.*On/);
  assert.equal(scope.opSharingCard({audience:'nobody',card:false}).actions.has('🪪'),false);
});

test('rankings bind opaque game and board keys, retain parent pages and reject command injection',async()=>{
  const {scope,send,press,sent}=homeFixture(), calls=[];
  const g='a'.repeat(24),b='b'.repeat(24);
  scope.opRPC=async(path,{action,actor})=>{
    assert.equal(path,'/account'); assert.equal(actor,'subject'); calls.push(action);
    const [,,,page,game,board]=action.split(' ');
    return {section:'rankings',value:board?'Your rank':game?'Boards':'Games',
      page:Number(page),pages:2,rank_choices:board?[]:game?[b]:[g]};
  };
  await send('Hi','77');
  for(const [i,key] of ['📊','➡️','1️⃣','1️⃣','➡️','↩️','↩️'].entries()) await press(101+i,key);
  assert.deepEqual(calls,['1','2','1 '+g,'1 '+g+' '+b,'2 '+g+' '+b,'1 '+g,'2'].map(k=>'menu !account rankings '+k));
  assert.match(sent.at(-1),/Games/);
  for(const bad of [['!account claim'],[g,g],[42],[''],[g+' ']]) {
    assert.equal(scope.opRankCard({section:'rankings',page:1,pages:1,value:'x',rank_choices:bad},{}),undefined);
  }
});

test('ranking searches stay on the private account route across pages',async()=>{
  const {scope,send,press,sent}=homeFixture(), calls=[];
  scope.opRPC=async(path,{action})=>{
    assert.equal(path,'/account');calls.push(action);
    return {section:'rankings',value:'Choose a game',page:Number(action.split(' ')[3]),pages:2};
  };
  await send('Hi','77');
  await press(101,'📊');
  await press(102,'🔎');
  assert.match(sent.at(-1),/Cancel search/);
  await send('Kart Wii','78');
  await press(104,'➡️');
  await press(105,'↩️');
  assert.deepEqual(calls,['1','1 find Kart Wii','2 find Kart Wii','1'].map(x=>'menu !account rankings '+x));
});

test('private game invitations require explicit review and a single confirmed reaction',async()=>{
  for (const mode of ['disabled','cancel','decline','relinked','malformed']) {
    const {scope,send,press,sent,reactions}=homeFixture(), events=[];
    const key='c'.repeat(32), code='a'.repeat(24);
    scope.opSettings.FLUXER_GAME_INVITES=mode!=='disabled';
    scope.opRPC=async(path,{action,actor})=>{
      assert.equal(path,'/account'); assert.equal(actor,'subject');
      events.push(action);
      if (action.includes('review')) return {section:'invites',value:'Decline?',decline_challenge:mode==='malformed'?'invalid':code};
      if (action.includes('decline')) return {section:'invites',value:'Invitation declined.'};
      return {section:'invites',value:'Trial Kart',invitations:[key],page:1,pages:1};
    };
    await send('Hi','77');await press(101,'📨');
    if (mode==='disabled') {assert(!reactions.includes('📨'));assert.equal(events.length,0);continue;}
    await press(102,'1️⃣');
    assert.deepEqual(events,['menu !account invites 1','menu !account invites review '+key]);
    if (mode==='relinked') scope.opSubject=async()=>'other';
    const icon=mode==='cancel'?'↩️':'✅';
    await Promise.all([press(103,icon),press(103,icon)]);
    if (mode==='cancel') assert.equal(events.at(-1),events[0]);
    else if (mode==='decline') {
      assert.equal(events.at(-1),'menu !account invites decline '+key+' '+code);
      assert.match(sent.at(-1),/Invitation declined/);
    } else assert.equal(events.length,2);
    assert(events.length<=3);
    assert(!sent.join('').includes(key) && !sent.join('').includes(code));
  }
});

test('private cloud saves are read only and keep the original game page',async()=>{
  for (const mode of ['off','browse','relink','bad']) {
    const {scope,send,press,sent,reactions}=homeFixture(), events=[];
    const key='e'.repeat(24);
    scope.opSettings.FLUXER_SAVE_BROWSER=mode!=='off';
    scope.opRPC=async(path,{action,actor})=>{
      assert.equal(path,'/account'); assert.equal(actor,'subject');events.push(action);
      if (mode==='relink') scope.opSubject=async()=>'other';
      const [, , ,page,backup]=action.split(' ');
      return {section:'saves',page:Number(page),pages:2,value:backup?'Version details':'Cloud saves',
        backups:backup?[]:[mode==='bad'?'delete':key]};
    };
    await send('Hi','77');await press(101,'💾');
    if (mode==='off'){assert(!reactions.includes('💾'));assert.equal(events.length,0);continue;}
    if (mode==='relink'){assert.equal(sent.length,1);continue;}
    if (mode==='bad'){await press(102,'1️⃣');assert.equal(events.length,1);continue;}
    await press(102,'➡️');await press(103,'1️⃣');
    assert.match(sent.at(-1),/Version details/);
    await press(104,'➡️');await press(105,'🔄');await press(106,'↩️');
    assert.deepEqual(events,['1','2','1 '+key,'2 '+key,'2 '+key,'2'].map(q=>'menu !account saves '+q));
    assert(!sent.join('').includes(key));
  }
});

test('avatar refresh checks both images and the bound account before applying',async()=>{
  for (const mode of ['apply','changed','relinked','different','unavailable']) {
    const {scope,state}=homeFixture();
    const user={id:42n,avatarHash:'previous'},ctx={get:k=>state[k]};
    const fresh={...user};
    state.apiContext.services.users.findUnique=async id=>id===42n?fresh:null;
    const writes=[],reads=[];
    const png='iVBORw0KGgoAAA==';
    let digest='a'.repeat(64);
    scope.opRPC=async(path,{actor,action})=>{
      assert.equal(path,'/account'); assert.equal(actor,'subject');
      assert.equal(action,'menu !account avatar'); reads.push(actor);
      return {png:mode==='unavailable'?'':png,digest};
    };
    state.userAccountRequestService={updateCurrentUser:async({body,user,authSession})=>{
      assert.equal(user,fresh);assert.equal(authSession,state.authSession);
      assert.deepEqual(Object.keys(body),['avatar']);
      writes.push(body.avatar);return {id:'42',avatar:'new'};
    }};
    const nav='🖼️';
    let bound=true;
    const read=action=>scope.opAvatarCard(ctx,user,'subject',action,async()=>bound);
    const consent=await read({nav});
    assert.equal(reads.length,0);
    const review=await read(consent.actions.get(nav));
    if (mode==='unavailable'){assert.equal(review,undefined);continue;}
    assert.equal(review.actions.get('↩️').nav,'🏠');
    assert.equal(writes.length,0);
    if (mode==='changed') fresh.avatarHash='changed';
    if (mode==='different') digest='b'.repeat(64);
    if (mode==='relinked') bound=false;
    const reply=await read(review.actions.get('✅'));
    if (mode==='apply'){
      assert.match(reply.content,/avatar updated/);
      assert.deepEqual(writes,['data:image/png;base64,'+png]);
    } else assert.equal(writes.length,0);
  }
});
