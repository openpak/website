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
    opCompanionEnabled:true, ChannelTypes:{DM:1}, RelationshipTypes:{BLOCKED:'blocked',FRIEND:'friend'},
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
    opCompanionEnabled:true, ChannelTypes:{DM:1}, RelationshipTypes:{BLOCKED:'blocked',FRIEND:'friend'},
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
    opCompanionEnabled:true,ChannelTypes:{DM:1},RelationshipTypes:{BLOCKED:'blocked',FRIEND:'friend'},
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

test('HOME grants bind one recent installation to a verified player, independent of the browser session',async()=>{
  let now=0, allowed=true, fault=false;
  const sub='subject',link='f'.repeat(64),digest='a'.repeat(64),other='b'.repeat(64);
  const state={enrolled:{[sub]:{id:'2'}}};
  const ctx=vm.createContext({
    Date:class extends Date {static now(){return now;}},
    opState:state,opLoad:async()=>{},opRun:fn=>fn(),opRandomBytes:randomBytes,
    opSave:async()=>{if(fault)throw Error('offline');},
    opIssuer:'issuer',opLoginEnabled:true,opSubject:async id=>id===2n?sub:'sender',opSessionAllowed:async()=>allowed,
    opRPC:async(path,q)=>{
      if(path==='/switch-profile' && q.action==='home-alerts' && q.actor===sub && q.peer==='a.b.c')return {value:link};
      return {value:path==='/switch-match' && q.peer!=='player'?'deny':'allow'};
    },isSignInRefused:()=>false,ChannelTypes:{DM:1},RelationshipTypes:{FRIEND:'friend',BLOCKED:'blocked'},
  });
  vm.runInContext(source+'\nopSwitchReady = true;',ctx);
  const channel={type:1,id:10n,lastMessageId:100n,recipientIds:new Set([1n,2n])};
  const services={
    ssoService:{ssoIdentityRepository:{findUserId:async()=>2n},
      singleCommunityService:{getStockCommunityId:async()=>3n},guildRepository:{getMember:async()=>true}},
    userRepository:{findUnique:async id=>({id}),listPrivateChannels:async()=>[channel],
      findGuildSettings:async()=>null,findSettings:async()=>null,getRelationship:async(_,__,type)=>type==='friend'},
    channelRepository:{messages:{getMessage:async(channelId,id)=>({channelId,id,authorId:1n})}},
    readStateService:{getReadState:async()=>null},
  };
  const poll=(key=digest,binding=link,account='player')=>ctx.opSwitchSnapshot(services,account,key,binding);
  const act=(action,challenge,proof='a.b.c')=>ctx.opHomeAlerts({
    header(){},get:key=>({user:{id:2n},authSession:{userId:2n,isExpiredSsoSession:()=>false}})[key],
    req:{header:name=>name==='content-length'?'100':'application/json',json:async()=>({action,challenge,proof})},
    body:(_,code)=>code,json:data=>data,
  });
  assert.equal((await act('status')).challenge,null);
  assert.equal(await poll(),null);
  const first=(await act('status')).challenge;
  assert.ok(first);
  assert.equal(await act('enable',first,'x.y.z'),403);
  await poll(other);
  assert.equal(await act('enable',first),403);
  now=90001;
  await poll();
  assert.equal(await act('enable',first),403);
  const challenge=(await act('status')).challenge;
  fault=true;
  await assert.rejects(act('enable',challenge),/offline/);
  assert.equal(await poll(),null);
  fault=false;
  assert.equal((await act('enable',challenge)).enabled,true);
  assert.equal(await act('enable',challenge),403);
  assert.equal(await poll(digest,null),null);
  assert.equal(await poll(other),null);
  assert.equal(await poll(digest,'c'.repeat(64)),null);
  assert.equal(await poll(digest,link,'wrong'),null);
  assert.ok((await poll()).endsWith(':0'));
  channel.lastMessageId++;
  assert.ok((await poll()).endsWith(':1'));
  allowed=false;
  assert.equal(await poll(),null);
  allowed=true;
  assert.equal((await act('disable')).enabled,false);
  assert.equal(await poll(),null);
  assert.equal(await act('enable',challenge),403);
});

test('HOME relink allows fresh consent without borrowing or overwriting another account grant',async()=>{
  const digest='a'.repeat(64), oldLink='b'.repeat(64), link='c'.repeat(64);
  const old={sub:'previous',link:oldLink,grant:'d'.repeat(32)};
  const state={enrolled:{current:{id:'2'},previous:{id:'1'}},homeAlerts:{[digest]:old}};
  const ctx=vm.createContext({
    opState:state,opLoad:async()=>{},opRun:fn=>fn(),opRandomBytes:randomBytes,opSave:async()=>{},
    opIssuer:'issuer',opLoginEnabled:true,opSubject:async id=>id===2n?'current':'previous',
    opSessionAllowed:async()=>true,opRPC:async(path,q)=>{
      if(path==='/switch-profile')return {value:link};
      return {value:q.actor===q.peer?'allow':'deny'};
    },isSignInRefused:()=>false,
  });
  vm.runInContext(source+'\nopSwitchReady = true;',ctx);
  const services={
    ssoService:{ssoIdentityRepository:{findUserId:async(_,sub)=>sub==='current'?2n:1n},
      singleCommunityService:{getStockCommunityId:async()=>3n},guildRepository:{getMember:async()=>true}},
    userRepository:{findUnique:async id=>({id}),listPrivateChannels:async()=>[],findGuildSettings:async()=>null},
  };
  const poll=(account,binding)=>ctx.opSwitchSnapshot(services,account,digest,binding);
  const act=(action,challenge)=>ctx.opHomeAlerts({
    header(){},get:key=>({user:{id:2n},authSession:{userId:2n,isExpiredSsoSession:()=>false}})[key],
    req:{header:name=>name==='content-length'?'100':'application/json',json:async()=>({action,challenge,proof:'a.b.c'})},
    body:(_,code)=>code,json:data=>data,
  });
  assert.ok((await poll('previous',oldLink)).startsWith(old.grant+':'));
  assert.equal(await poll('current',link),null);
  const status=await act('status');
  assert.ok(!status.enabled && status.challenge);
  assert.equal((await act('enable',status.challenge)).enabled,true);
  const signal=await poll('current',link);
  assert.ok(signal.endsWith(':0') && !signal.startsWith(old.grant+':'));
  assert.equal(await poll('previous',link),null);
  assert.equal(await poll('current',oldLink),null);
  assert.equal((await act('disable')).enabled,false);
  assert.equal(await poll('current',link),null);
  assert.equal(state.homeAlerts[digest],old);
});
