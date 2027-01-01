// SPDX-License-Identifier: AGPL-3.0-or-later
import {test} from 'node:test';
import assert from 'node:assert/strict';
import {createConnection, createServer} from 'node:net';
import {readFileSync, lstatSync, mkdtempSync, rmSync, symlinkSync, unlinkSync, writeFileSync} from 'node:fs';
import {spawn} from 'node:child_process';
import {once} from 'node:events';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import {randomBytes} from 'node:crypto';
import vm from 'node:vm';

const source = readFileSync(new URL('switch-alerts.js',import.meta.url),'utf8')
  .replace(/^import .*$/gm,'').replaceAll('export async function','async function');

test('only live sessions consume slots and a failed save rolls back', async () => {
  const state = {};
  const scope = vm.createContext({opState:state,opLoad:async()=>{},opSave:async()=>{},
    opSubject:async()=>'subject',opSessionAllowed:async()=>true,opRandomBytes:randomBytes,
    opRun:fn=>fn()});
  vm.runInContext(source+'\nopSwitchReady = true;',scope);
  let live=[];
  async function enable(index, sid){
    const session={userId:1n,sessionIdHash:Buffer.from([sid]),isExpiredSsoSession:()=>false};
    live=[session];
    const apiContext={services:{users:{listAuthSessions:async()=>live}}};
    return scope.opSwitchConsent({get:key=>({apiContext,authSession:session,user:{id:1n}})[key],
      body:(_,code)=>code,req:{header:name=>name.endsWith('SHA256')?String(index).padStart(64,'0'):'enable'}});
  }
  for(let i=0;i<8;i++)assert.equal(await enable(i,1),204);
  assert.equal(await enable(8,1),409);
  const old=state.switchAlerts;
  scope.opSave=async()=>{throw Error('offline')};
  await assert.rejects(enable(8,2),/offline/);
  assert.equal(state.switchAlerts,old);
  scope.opSave=async()=>{};
  assert.equal(await enable(8,2),204);
  assert.equal(Object.keys(state.switchAlerts).length,1);
});

function binding(t) {
  const dir = mkdtempSync(join(tmpdir(), 'alerts-'));
  const path = join(dir, 'alerts.sock');
  const server = createServer(socket => socket.end());
  t.after(() => {
    if (server.listening) server.close();
    rmSync(dir,{recursive:true,force:true});
  });
  let warn;
  const refused = new Promise(resolve => {warn = resolve;});
  const scope = vm.createContext({opStat:lstatSync,process,opSwitchConnect:createConnection,
    opSwitchUnlink:unlinkSync,getLogger:()=>({warn})});
  vm.runInContext(source,scope);
  return {path,server,refused,bind:()=>scope.opBindSwitchAlerts(server,path),
    ready:()=>vm.runInContext('opSwitchReady',scope)};
}

test('restart after a killed writer accepts connections and close disables consent', {timeout:5000}, async t => {
  const b = binding(t);
  const writer = spawn(process.execPath,['-e',
    "require('node:net').createServer().listen(process.argv[1],()=>console.log('up'))",b.path]);
  t.after(()=>writer.kill('SIGKILL'));
  await once(writer.stdout,'data');
  const exited = once(writer,'exit');
  writer.kill('SIGKILL');
  await exited;
  assert.ok(lstatSync(b.path).isSocket());
  const listening = once(b.server,'listening');
  b.bind();
  await listening;
  assert.equal(b.ready(),true);
  await once(createConnection(b.path),'close');
  const closed = once(b.server,'close');
  b.server.close();
  await closed;
  assert.equal(b.ready(),false);
});

test('a live socket remains reachable by its original listener', {timeout:5000}, async t => {
  const b = binding(t);
  const other = createServer(socket => socket.end());
  t.after(()=>other.close());
  other.listen(b.path);
  await once(other,'listening');
  b.bind();
  await b.refused;
  assert.equal(b.ready(),false);
  const connected = once(other,'connection');
  const client = createConnection(b.path);
  await Promise.all([connected,once(client,'close')]);
});

for (const kind of ['file','symlink']) {
  test('never replace a '+kind, {timeout:2000}, async t => {
    const b = binding(t);
    if (kind === 'file') writeFileSync(b.path,'keep');
    else symlinkSync('missing',b.path);
    b.bind();
    await b.refused;
    assert.equal(b.ready(),false);
    if (kind === 'file') assert.equal(readFileSync(b.path,'utf8'),'keep');
    else assert.ok(lstatSync(b.path).isSymbolicLink());
  });
}

function alertGuild() {
  return {
    singleCommunityService:{getStockCommunityId:async () => 3n},
    guildRepository:{getMember:async () => true},
  };
}

test('Companion receives only the eligible unread friend DM recipient', async () => {
  const calls = [];
  const channel = {type:1,id:10n,recipientIds:new Set([1n,2n])};
  const message = {id:100n,channelId:10n,authorId:1n};
  let blocked = false, settings = {}, friend = true, read = 99n;
  const services = {
    ssoService:alertGuild(),
    userRepository:{
      findSettings:async () => null,
      findUnique: async id => ({id}),
      findGuildSettings: async () => settings,
      getRelationship: async (id,peer,type) => type === 'friend' ? friend : blocked && id === 1n,
    },
    readStateService:{getReadState:async () => ({lastMessageId:read})},
    channelRepository:{messages:{getMessage:async () => message}},
  };
  const ctx = vm.createContext({
    opCompanionEnabled:true, ChannelTypes:{DM:1},MessageFlags:{SUPPRESS_NOTIFICATIONS:1 << 12}, RelationshipTypes:{BLOCKED:'blocked',FRIEND:'friend'},
    createApiContext:()=>({}),crypto6:{randomUUID:()=>''},createRequestCache:()=>({}),
    RequestServices:class {constructor(){return services;}},
    opSubject:async id => id===2n?'second':'peer', opSessionAllowed:async () => true,
    isSignInRefused:()=>false,opRPC:async (path,body) => path==='/squad-pair'?{value:'allow'}:calls.push([path,JSON.stringify(body)]),
  });
  vm.runInContext(source,ctx);
  const send = (change={}) => ctx.opCompanionDM({...channel,...change},1n,message);
  await Promise.all([send(),send()]);
  await send({type:2});
  await send({guildId:5n});
  await send({recipientIds:new Set([1n,2n,3n])});
  blocked=true; await send(); blocked=false;
  friend=false; await send(); friend=true;
  read=100n; await send(); read=99n;
  settings={channelOverrides:new Map([[10n,{muted:true}]])}; await send();
  message.mentionedUserIds=new Set([2n]); await send();
  settings={}; message.flags=1 << 12; await send(); message.flags=0;
  settings={messageNotifications:2}; await send(); settings={};
  ctx.opCompanionEnabled=false; await send(); ctx.opCompanionEnabled=true;
  let checks=0;
  ctx.opSessionAllowed=async () => ++checks === 1;
  await send();
  assert.equal(checks,2);
  assert.deepEqual(calls,[['/companion-alert','{"actor":"second"}']]);
});

test('a muted, read or failed DM cannot swallow a simultaneous eligible Companion alert', async () => {
  const calls = [], checked = [];
  const services = {
    ssoService:alertGuild(),
    userRepository:{
      findSettings:async () => null,
      findUnique:async id => ({id}),
      findGuildSettings:async () => ({channelOverrides:new Map([[10n,{muted:true}]])}),
      getRelationship:async (_,peer,type) => type === 'friend' && peer !== 2n,
    },
    readStateService:{getReadState:async () => ({lastMessageId:100n})},
    channelRepository:{messages:{getMessage:async (channelId,id) => {
      checked.push(id);
      if (id === 102n) throw Error('temporary');
      return {id,channelId,authorId:channelId / 10n};
    }}},
  };
  const ctx = vm.createContext({
    opCompanionEnabled:true, ChannelTypes:{DM:1},MessageFlags:{SUPPRESS_NOTIFICATIONS:1 << 12}, RelationshipTypes:{BLOCKED:'blocked',FRIEND:'friend'},
    createApiContext:()=>({}),crypto6:{randomUUID:()=>''},createRequestCache:()=>({}),
    RequestServices:class {constructor(){return services;}},
    opSubject:async id => id===2n?'second':'peer', opSessionAllowed:async () => true,
    isSignInRefused:()=>false,opRPC:async (path,body) => path==='/squad-pair'?{value:'allow'}:calls.push([path,JSON.stringify(body)]),
  });
  vm.runInContext(source,ctx);
  const send = (sender,id) => ctx.opCompanionDM(
    {type:1,id:sender*10n,recipientIds:new Set([sender,2n])},sender,
    {id,channelId:sender*10n,authorId:sender});
  await Promise.all([send(1n,101n),send(3n,103n),send(3n,104n),send(4n,105n)]);
  assert.deepEqual(checked,[104n]);
  await Promise.all([send(3n,100n),send(3n,101n)]);
  await Promise.all([send(3n,102n),send(4n,106n)]);
  assert.deepEqual(checked,[104n,100n,101n,102n,106n]);
  assert.deepEqual(calls,Array(3).fill(['/companion-alert','{"actor":"second"}']));
  checked.length=0;
  await Promise.all(Array.from({length:25},(_,i) => send(BigInt(i+3),BigInt(i+1))));
  assert.deepEqual(checked,[1n,2n,3n,4n,5n,6n,7n,8n,9n]);
  assert.equal(calls.length,3);
  let attempts=0;
  ctx.opRPC=async path => { if(path==='/squad-pair')return {value:'allow'}; attempts++; throw Error('lost response'); };
  await assert.rejects(Promise.all([send(3n,107n),send(4n,108n)]),/lost response/);
  assert.equal(attempts,1);
  await assert.rejects(send(3n,109n),/lost response/);
  assert.equal(attempts,2);
});

test('Switch and Companion respect timed DM mutes at send time and poll time', async () => {
  const grant = 'b'.repeat(32), digest = 'a'.repeat(64);
  const channel = {type:1,id:10n,recipientIds:new Set([1n,2n]),lastMessageId:100n};
  const calls = [];
  let settings = {}, now = 100, decision = 'allow';
  const pairs = [];
  const services = {
    ssoService:{
      ssoIdentityRepository:{findUserId:async () => 2n},
      singleCommunityService:{getStockCommunityId:async () => 3n},
      guildRepository:{getMember:async () => true},
    },
    userRepository:{
      findSettings:async () => null,
      listAuthSessions:async () => [{userId:2n,sessionIdHash:Buffer.from('x'),isExpiredSsoSession:()=>false}],
      listPrivateChannels:async () => [channel],
      findUnique:async id => ({id}),
      findGuildSettings:async () => settings,
      getRelationship:async (_,__,type) => type === 'friend',
    },
    readStateService:{getReadState:async () => null},
    channelRepository:{messages:{getMessage:async (channelId,id) => ({channelId,id,authorId:1n})}},
  };
  const ctx=vm.createContext({
    Date:class extends Date {static now(){return now;}},
    snowflakeToDate:id=>new Date(Number(id)),
    opState:{enrolled:{second:{id:'2'}},switchAlerts:{[digest]:{grant,sub:'second',sid:'eA'}}},
    opIssuer:'issuer',opRun:fn=>fn(),opLoad:async()=>{},
    opCompanionEnabled:true,ChannelTypes:{DM:1},MessageFlags:{SUPPRESS_NOTIFICATIONS:1 << 12},RelationshipTypes:{BLOCKED:'blocked',FRIEND:'friend'},
    createApiContext:()=>({}),crypto6:{randomUUID:()=>''},createRequestCache:()=>({}),
    RequestServices:class {constructor(){return services;}},
    opSubject:async id=>id===2n?'second':'first',opSessionAllowed:async ()=>true,isSignInRefused:()=>false,
    opRPC:async (path,body)=>{
      if(path==='/squad-pair') {
        pairs.push(JSON.stringify(body));
        if(decision==='offline')throw Error('offline');
        return {value:decision};
      }
      if(path==='/switch-match') return {value:'allow'};
      calls.push(path);
    },
  });
  vm.runInContext(source,ctx);
  const poll=()=>ctx.opSwitchSnapshot(services,'linked',digest);
  assert.equal(await poll(),grant+':0000000000000064:0');
  const mute=endTime=>({muted:true,muteConfig:{endTime}});
  async function check(time,sent,policy,notify,revoked=false) {
    now=time;
    channel.lastMessageId=BigInt(sent);
    settings=policy;
    await ctx.opCompanionDM(channel,1n,{id:channel.lastMessageId,channelId:10n,authorId:1n});
    assert.deepEqual(calls.splice(0),notify?['/companion-alert']:[]);
    assert.equal(await poll(),revoked ? null : grant+':'+sent.toString(16).padStart(16,'0')+':'+Number(notify));
  }
  const global=mute(new Date(200));
  const local={channelOverrides:new Map([[10n,mute(new Date(300))]])};
  await check(150,150,global,false);
  await check(210,199,global,false);
  await check(210,200,global,true);
  await check(250,250,{...global,...local},false);
  await check(310,299,local,false);
  await check(310,301,local,true);
  await check(320,320,{...global,messageNotifications:2},false);
  await check(330,330,mute(null),false);
  await check(340,340,mute(new Date('invalid')),false);
  await check(350,350,mute('invalid'),false);
  await check(360,360,{...mute(new Date(400)),muted:false},true);
  assert.equal(pairs.length,6);
  assert.ok(pairs.every(pair=>pair==='{"actor":"second","peer":"first"}'));
  for (const result of ['deny','unknown','offline']) {
    decision=result;
    await check(now+1,now+1,{},false);
  }
  decision='allow';
  assert.ok((await poll()).endsWith(':0'));
  await check(370,370,{},true);
  let preference = {status:'dnd'};
  services.userRepository.findSettings = async id => {
    if (id !== 2n) return {status:'online'};
    if (preference === 'offline') throw Error('unavailable');
    return preference;
  };
  await check(371,371,{},false);
  preference = {status:'dnd',statusResetsAt:new Date(375),statusResetsTo:'online'};
  await check(372,372,{},false);
  await check(376,374,{},false);
  await check(376,375,{},true);
  preference = {status:'idle',statusResetsAt:new Date(376),statusResetsTo:'dnd'};
  await check(376,376,{},false);
  preference = {status:'dnd',statusResetsAt:new Date('bad')};
  await check(377,377,{},false);
  preference = 'offline';
  await check(378,378,{},false);
  preference = {status:'online'};
  assert.ok((await poll()).endsWith(':0'));
  await check(379,379,{},true);
  // Another device reads while the pair decision is in flight.
  const rpc = ctx.opRPC;
  let checked = false;
  ctx.opRPC = async (path, body) => {
    checked = path === '/squad-pair';
    return rpc(path, body);
  };
  services.readStateService.getReadState = async () => {
    if (!checked) return null;
    if (now === 381) throw Error('read state unavailable');
    return {lastMessageId:channel.lastMessageId};
  };
  await check(380,380,{},false);
  checked = false;
  await check(381,381,{},false);
  ctx.opRPC = rpc;
  services.readStateService.getReadState = async () => ({lastMessageId:380n});
  assert.ok((await poll()).endsWith(':0'));
  await check(382,382,{},true);
  // A read in the first conversation must not hide a different unread DM.
  const other = {...channel,id:11n,lastMessageId:384n};
  channel.lastMessageId = 383n;
  const list = services.userRepository.listPrivateChannels;
  services.userRepository.listPrivateChannels = async () => [channel,other];
  let firstReads = 0;
  services.readStateService.getReadState = async (_,cid) =>
    cid === channel.id && ++firstReads % 2 === 0 ? {lastMessageId:383n} : null;
  await Promise.all([channel,other].map(dm =>
    ctx.opCompanionDM(dm,1n,{id:dm.lastMessageId,channelId:dm.id,authorId:1n})));
  assert.deepEqual(calls.splice(0),['/companion-alert']);
  assert.equal(await poll(),grant+':0000000000000180:1');
  assert.equal(firstReads,4);
  assert.ok((await poll()).endsWith(':0'));
  services.userRepository.listPrivateChannels = list;
  services.readStateService.getReadState = async () => null;
  now = 384;
  for (const removed of [1n,2n]) {
    services.ssoService.guildRepository.getMember=async (_,id)=>id!==removed;
    await check(now+1,now+1,{},false,removed===2n);
  }
  services.ssoService.guildRepository.getMember=async () => true;
  ctx.opSubject=async id=>id===2n?'second':null;
  await check(387,387,{},false);
  ctx.opSubject=async id=>id===2n?'second':'first';
  ctx.isSignInRefused=user=>user.id===1n;
  await check(390,390,{},false);
});

test('HOME follows the verified game player without browser setup and isolates installations',async()=>{
  let allowed=true;
  const sub='subject',link='f'.repeat(64),digest='a'.repeat(64),other='b'.repeat(64);
  const state={enrolled:{[sub]:{id:'2'}}};
  const ctx=vm.createContext({
    opState:state,opLoad:async()=>{},opRun:fn=>fn(),opRandomBytes:randomBytes,
    opIssuer:'issuer',opSubject:async id=>id===2n?sub:'sender',opSessionAllowed:async()=>allowed,
    opRPC:async(path,q)=>{
      if(path==='/switch-playing')return {value:q.peer==='player' && q.action===link?sub:null};
      if(path==='/switch-avatar')return {value:'000000000000002a'};
      return {value:'allow'};
    },isSignInRefused:()=>false,ChannelTypes:{DM:1},MessageFlags:{SUPPRESS_NOTIFICATIONS:1 << 12},RelationshipTypes:{FRIEND:'friend',BLOCKED:'blocked'},
  });
  vm.runInContext(source,ctx);
  const channel={type:1,id:10n,lastMessageId:100n,recipientIds:new Set([1n,2n])};
  const services={
    ssoService:{ssoIdentityRepository:{findUserId:async()=>2n},
      singleCommunityService:{getStockCommunityId:async()=>3n},guildRepository:{getMember:async()=>true}},
    userRepository:{findUnique:async id=>({id,username:"Sam"}),listPrivateChannels:async()=>[channel],
      findGuildSettings:async()=>null,findSettings:async()=>null,getRelationship:async(_,__,type)=>type==='friend'},
    channelRepository:{messages:{getMessage:async(channelId,id)=>({channelId,id,authorId:1n,content:"Hey!"})}},
    readStateService:{getReadState:async()=>null},
  };
  const poll=(key=digest,binding=link,account='player')=>ctx.opSwitchSnapshot(services,account,key,binding);
  assert.equal(await poll(digest,null),null);
  assert.equal(await poll(digest,'c'.repeat(64)),null);
  assert.equal(await poll(digest,link,'wrong'),null);
  assert.ok((await poll()).endsWith(':0'));
  channel.lastMessageId++;
  const data=JSON.parse(await ctx.opSwitchSnapshot(services,'player',digest,link,true));
  assert.ok(data.signal.endsWith(':1'));
  assert.equal(data.avatar,'000000000000002a');
  assert.equal(data.name,'Sam');
  assert.equal(data.text,'Hey!');
  assert.ok((await poll(other)).endsWith(':0'));
  assert.ok((await poll()).endsWith(':0'));
  const muted = {muted:true};
  const recipient = new Set([2n]);
  const users = services.userRepository;
  const getMessage = services.channelRepository.messages.getMessage;
  async function checkDM({mentionedUserIds, flags=0, override=muted, global={}, status='online',
                          blocked=false, read=false}, notify) {
    channel.lastMessageId++;
    users.findGuildSettings = async () => ({...global,channelOverrides:new Map([[10n,override]])});
    users.findSettings = async () => ({status});
    users.getRelationship = async (_,__,type) => type==='friend' || blocked;
    services.readStateService.getReadState = async () => read ? {lastMessageId:channel.lastMessageId} : null;
    services.channelRepository.messages.getMessage = async (...args) =>
      ({...await getMessage(...args),content:'<@2> hello',mentionedUserIds,flags});
    const result = await ctx.opSwitchSnapshot(services,'player',digest,link,true);
    if (notify) {
      const alert = JSON.parse(result);
      assert.equal(alert.text,'<@2> hello');
      assert.ok(alert.signal.endsWith(':1'));
    } else assert.match(result,/^[0-9a-f]{32}:[0-9a-f]{16}:0$/);
    assert.ok((await poll()).endsWith(':0'));
  }
  await checkDM({},false);
  await checkDM({mentionedUserIds:new Set([3n])},false);
  await checkDM({mentionedUserIds:recipient},true);
  await checkDM({mentionedUserIds:recipient,override:{muted:true,messageNotifications:2}},false);
  await checkDM({mentionedUserIds:recipient,global:muted},false);
  // Switch HOME alerts ignore desktop/phone DND and rely on the per-profile toggle.
  await checkDM({mentionedUserIds:recipient,status:'dnd'},true);
  await checkDM({mentionedUserIds:recipient,blocked:true},false);
  await checkDM({mentionedUserIds:recipient,read:true},false);
  await checkDM({mentionedUserIds:recipient,flags:1<<12,override:{}},false);
  await checkDM({flags:1<<12,override:{}},false);
  await checkDM({flags:1<<2,override:{}},true);
  // Per-Switch-profile toggle suppresses only the muted profile without replaying on re-enable.
  state.switchHomeMuted = {[link]: true};
  await checkDM({override:{}},false);
  // Another Switch profile link remains unaffected (enabled by default).
  const link2 = '9'.repeat(64);
  const oldRPC = ctx.opRPC;
  ctx.opRPC = async (path, q) => {
    if (path === '/switch-playing') return {value: q.peer === 'player' && (q.action === link || q.action === link2) ? sub : null};
    return oldRPC(path, q);
  };
  assert.ok((await poll(other, link2)).endsWith(':0'));
  channel.lastMessageId++;
  const secondAlert = JSON.parse(await ctx.opSwitchSnapshot(services, 'player', other, link2, true));
  assert.ok(secondAlert.signal.endsWith(':1'));
  // Polling the muted profile advances its cursor silently; re-enabling does not replay old messages.
  assert.ok((await poll()).endsWith(':0'));
  delete state.switchHomeMuted[link];
  assert.ok((await poll()).endsWith(':0'));
  await checkDM({override:{}},true);
  ctx.opRPC = oldRPC;
  allowed=false;
  assert.equal(await poll(),null);
  allowed=true;
  state.enrolled[sub].denied=true;
  assert.equal(await poll(),null);
});

test('HOME authorizes shared room notifications for the active reader and honors overrides',async()=>{
  const guild=1582520607717720065n, room=1587104639143116800n, parent=99n;
  const link='e'.repeat(64), digest='f'.repeat(64);
  const channel={id:room,guildId:guild,type:0,parentId:parent,name:'global'};
  let settings=null, status=null, forbidden=false, blocked=false, pair='allow', row, n=100n, reads=0;
  let fallback=0;
  const ctx=vm.createContext({
    opState:{enrolled:{player:{id:'2'}}},opLoad:async()=>{},opRun:fn=>fn(),opRandomBytes:randomBytes,
    opIssuer:'issuer',opSubject:async id=>id===2n?'player':'sender',opSessionAllowed:async()=>true,
    opRPC:async path=>({value:path==='/switch-playing'?'player':path==='/squad-pair'?pair:'allow'}),
    createRequestCache:()=>({}),snowflakeToDate:id=>new Date(Number(id)),isSignInRefused:()=>false,
    ChannelTypes:{DM:1,GUILD_TEXT:0},RelationshipTypes:{BLOCKED:'blocked'},
    MessageFlags:{SUPPRESS_NOTIFICATIONS:1 << 12},
  });
  vm.runInContext(source,ctx);
  const services={
    ssoService:{ssoIdentityRepository:{findUserId:async()=>2n},
      singleCommunityService:{getStockCommunityId:async()=>guild},
      guildRepository:{getMember:async()=>true,findUnique:async()=>({id:guild,defaultMessageNotifications:fallback})}},
    userRepository:{findUnique:async id=>({id,username:'Alex'}),listPrivateChannels:async()=>[],
      findGuildSettings:async(_,g)=>g===guild?settings:null,findSettings:async()=>status,
      getRelationship:async(_,__,type)=>type==='blocked' && blocked},
    channelRepository:{channelData:{findUnique:async()=>channel}},
    messageRequestService:{listMessages:async({viewer,userId,channelId})=>{
      reads++;
      if (forbidden || viewer.userId!==2n || viewer.bot || userId!==2n || channelId!==room) throw Error('denied');
      return [row];
    }},
    readStateService:{getReadState:async()=>null},
  };
  const poll=(preview=true)=>ctx.opSwitchSnapshot(services,'linked',digest,link,preview);
  function post(mention=false,flags=0,target=channel,author=1n) {
    const id=++n;
    row={id:String(id),channel_id:String(target.id),author:{id:String(author)},content:'Hi <@2>',
      mentions:mention?[{id:'2'}]:[],flags};
    ctx.opRememberRoom(target,author,{id,channelId:target.id,authorId:author,flags});
  }
  let sequence=0;
  async function check(expected,preview=true) {
    const reply=await poll(preview);
    if (expected) {
      const result=JSON.parse(reply);
      assert.equal(result.name,'Alex');
      assert.equal(result.text,'#global Hi <@2>');
      assert.ok(result.signal.endsWith(':'+ (++sequence).toString(16).padStart(16,'0')+':1'));
    } else assert.match(reply,new RegExp(':'+sequence.toString(16).padStart(16,'0')+':0$'));
    assert.ok((await poll()).endsWith(':0'));
  }
  post(); await check(false);
  post(false,0,{...channel,id:5n}); await check(false);
  post(false,0,{...channel,guildId:4n}); await check(false);
  post(true,1<<12); await check(false);
  post(true); await check(false,false);
  assert.equal(reads,0);
  post(); await check(true);
  fallback=1;
  post(); await check(false);
  post(true); await check(true);
  settings={messageNotifications:0,channelOverrides:new Map([[parent,{muted:true}]])};
  post(); await check(false);
  post(true); await check(true);
  settings.channelOverrides.set(room,{messageNotifications:2});
  post(true); await check(false);
  settings.channelOverrides.set(room,{messageNotifications:3});
  settings.channelOverrides.set(parent,{messageNotifications:1});
  post(); await check(false);
  settings.channelOverrides.set(room,{messageNotifications:0});
  post(); await check(true);
  settings.muted=true;
  post(); await check(false);
  post(true); await check(true);
  settings.muted=false;
  settings.channelOverrides.delete(parent);
  settings.channelOverrides.set(room,{muted:true,muteConfig:{endTime:new Date(Number(n)+2)}});
  post(); await check(false);
  post(); await check(true);
  forbidden=true; post(true); await check(false);
  forbidden=false; await check(false);
  blocked=true; post(true); await check(false);
  blocked=false; pair='deny'; post(true); await check(false);
  // Shared room Switch alerts ignore desktop/phone DND while honoring channel mutes and per-profile toggle.
  pair='allow'; status={status:'dnd'}; post(true); await check(true);
  status=null; post(true,0,channel,2n); await check(false);
  post(true); row=null; await check(false);
  let checks=0;
  services.readStateService.getReadState=async()=> ++checks===1?null:{lastMessageId:n};
  post(true); await check(false);
  assert.equal(checks,2);
  services.readStateService.getReadState=async()=>null;
  for(let i=0;i<40;i++) post();
  assert.equal(vm.runInContext('opRoomEvents.length',ctx),32);
  assert.equal(vm.runInContext('Object.keys(opRoomEvents[0]).sort().join(",")',ctx),'id,room,seq');
  const results=await Promise.all([poll(),poll()]);
  assert.equal(results.filter(Boolean).length,1);
  assert.ok(JSON.parse(results.find(Boolean)).signal.endsWith(':1'));
});

test('per-profile Switch HOME alerts toggle persists per link and fails closed on errors', async () => {
  const linkA = 'a'.repeat(64), linkB = 'b'.repeat(64), sub = 'subject';
  const state = {enrolled: {[sub]: {id: '2'}}};
  let saved = 0, failSave = false, rpcLink = linkA, allowed = true;
  const session = {userId: 2n, isExpiredSsoSession: () => false};
  const ctx = vm.createContext({
    opState: state, opLoad: async () => {}, opRun: fn => fn(),
    opSave: async () => { if (failSave) throw Error('disk'); saved++; },
    opSubject: async () => sub, opSessionAllowed: async () => allowed,
    opRPC: async (path, q) => {
      assert.equal(path, '/switch-profile');
      assert.equal(q.action, 'home-alerts');
      assert.equal(q.actor, sub);
      return {value: q.peer === 'valid.profile.proof' ? rpcLink : ''};
    },
    opSwitchDigest: /^[0-9a-f]{64}$/,
  });
  vm.runInContext(source, ctx);
  vm.runInContext('opSwitchReady = true;', ctx);
  const call = (body, opts = {}) => ctx.opSwitchHomeAlerts({
    header: (k, v) => { if (k === 'Cache-Control') assert.match(v, /no-store/); },
    get: k => k === 'authSession' ? (opts.session ?? session) : (opts.user ?? {id: 2n}),
    req: {
      header: h => h === 'content-length' ? String(opts.size ?? 64) : (opts.ct ?? 'application/json'),
      json: async () => body,
    },
    json: d => ({status: 200, body: d}),
    body: (_, code) => ({status: code}),
  });
  let res = await call({proof: 'valid.profile.proof', enabled: false});
  assert.equal(res.status, 200);
  assert.equal(res.body.enabled, false);
  assert.equal(state.switchHomeMuted[linkA], true);
  assert.equal(state.switchHomeMuted[linkB], undefined);
  assert.equal(saved, 1);
  // Toggling profile B does not touch profile A.
  rpcLink = linkB;
  res = await call({proof: 'valid.profile.proof', enabled: false});
  assert.equal(res.status, 200);
  assert.equal(res.body.enabled, false);
  assert.equal(state.switchHomeMuted[linkA], true);
  assert.equal(state.switchHomeMuted[linkB], true);
  // Re-enabling profile A removes only profile A from switchHomeMuted.
  rpcLink = linkA;
  res = await call({proof: 'valid.profile.proof', enabled: true});
  assert.equal(res.status, 200);
  assert.equal(res.body.enabled, true);
  assert.equal(state.switchHomeMuted[linkA], undefined);
  assert.equal(state.switchHomeMuted[linkB], true);
  // Validation and failure rollback.
  assert.equal((await call({proof: 'valid.profile.proof', enabled: 'yes'})).status, 400);
  assert.equal((await call({proof: 'bad.proof', enabled: false})).status, 400);
  assert.equal((await call({proof: 'bad.profile.proof', enabled: false})).status, 403);
  failSave = true;
  assert.equal((await call({proof: 'valid.profile.proof', enabled: false})).status, 503);
  assert.equal(state.switchHomeMuted[linkA], undefined);
  failSave = false;
  allowed = false;
  assert.equal((await call({proof: 'valid.profile.proof', enabled: false})).status, 403);
});

test('opSwitchReadStates reports DM and shared room unread flags and read states', async () => {
  const roomA = 1587104639143116800n;
  const dmA = 42n, dmB = 43n;
  let member = true;
  const readMap = new Map([[dmA, {lastMessageId: 100n}], [dmB, {lastMessageId: 200n}], [roomA, {lastMessageId: 300n}]]);
  const services = {
    userRepository: {
      listPrivateChannels: async () => [
        {id: dmA, type: 1, guildId: null, lastMessageId: 150n},
        {id: dmB, type: 1, guildId: null, lastMessageId: 200n},
      ],
    },
    ssoService: {guildRepository: {getMember: async () => member}},
    channelRepository: {
      channelData: {
        findUnique: async cid => cid === roomA ? {id: roomA, guildId: 1582520607717720065n, type: 0, lastMessageId: 350n} : null,
      },
    },
    readStateService: {getReadState: async (_, cid) => readMap.get(cid) ?? null},
  };
  const ctx = vm.createContext({
    ChannelTypes: {DM: 1, GUILD_TEXT: 0},
    RequestServices: function () { return services; },
    createRequestCache: () => ({}),
  });
  vm.runInContext(source, ctx);
  const run = (expired = false) => ctx.opSwitchReadStates({
    header: (k, v) => { if (k === 'Cache-Control') assert.match(v, /no-store/); },
    get: k => k === 'authSession' ? {userId: 2n, isExpiredSsoSession: () => expired} : (k === 'user' ? {id: 2n} : {}),
    json: d => ({status: 200, body: d}),
    body: (_, code) => ({status: code}),
  });
  let res = await run(false);
  assert.equal(res.status, 200);
  assert.equal(res.body.dm_unread, true);
  assert.equal(res.body.room_unread, true);
  assert.equal(res.body.read_states['42'], '100');
  assert.equal(res.body.read_states['43'], '200');
  assert.equal(res.body.read_states[String(roomA)], '300');
  // Non-member does not expose guild room read states.
  member = false;
  readMap.set(dmA, {lastMessageId: 150n});
  res = await run(false);
  assert.equal(res.status, 200);
  assert.equal(res.body.dm_unread, false);
  assert.equal(res.body.room_unread, false);
  assert.equal(res.body.read_states[String(roomA)], undefined);
  // Expired session rejected.
  assert.equal((await run(true)).status, 403);
});
