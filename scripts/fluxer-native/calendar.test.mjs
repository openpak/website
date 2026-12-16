// SPDX-License-Identifier: AGPL-3.0-or-later
import {test} from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import vm from 'node:vm';
const source=['menus','calendar'].map(n=>readFileSync(new URL('./'+n+'.js',import.meta.url),'utf8')).join('\n');

function fixture(){
  const sent=[];
  const now=Math.floor(Date.now()/1000);
  const event={token:'123456789abc',start:now-5,end:now+600,state:'due',value:'Live'};
  const service={apiContext:{services:{users:{findUnique:async id=>({isBot:true,id})}}}};
  const messages=()=>({sendMessage:async msg=>sent.push(msg)});
  const dm={type:1,recipientIds:new Set([42n,55n])};
  const scope=vm.createContext({
    opSettings:{FLUXER_CALENDAR_BOT:'55'},opState:{},opRun:task=>task(),opLoad:async()=>{},
    opSubject:async()=> 'actor',opSave:async()=>{},isSignInRefused:()=>false,
    getChannelRepository:()=>({channelData:{findUnique:async()=>dm}}),
    opRPC:async (_,req)=>req.action.startsWith('check ')?event:{...event,state:'pending'},
    getLogger:()=>({warn(){}}),createRequestCache:()=>({}),
  });
  vm.runInContext(source,scope);
  const register=()=>scope.opCalendarCommand({actor:'actor',action:'!remind '+event.token},
    {author:{id:'42'},channel_id:'70',id:'90'},'55');
  return {scope,event,sent,dm,register,run:()=>scope.opCalendarSweep(service,messages)};
}

test('reminders survive reload and only one concurrent sweep claims a DM',async()=>{
  const f=fixture();
  f.scope.opSettings.FLUXER_LOBBY_BOT='55';
  await f.register();
  f.scope.opState=structuredClone(f.scope.opState);
  await Promise.all([f.run(),f.run()]);
  await f.run();
  assert.equal(f.sent.length,1);
  assert.equal(f.sent[0].channelId,70n);
  assert.match(f.sent[0].data.content,/!lobby event 123456789abc/);
  assert.equal(f.sent[0].user.id,55n);
  assert.equal(f.sent[0].data.allowed_mentions.parse.length,0);
});
test('muted, revoked, expired, wrong recipient and ambiguous sends never retry delivery',async()=>{
  for(const change of [
    f=>{f.event.state='remove'},
    f=>{f.scope.opSubject=async()=>null},
    f=>{f.event.end=1},
    f=>{f.dm.recipientIds.add(66n)},
    f=>{f.scope.opRPC=async()=>{throw Error('offline')}},
    f=>{f.scope.opSave=async()=>{throw Error('disk error')}},
  ]){
    const f=fixture();
    await f.register();
    change(f);
    await f.run();
    assert.equal(f.sent.length,0);
  }
});
test('a concurrent cancellation takes priority over an in-flight check',async()=>{
  const f=fixture();
  await f.register();
  f.scope.opRPC=async(_,req)=>{
    if(req.action==='cancel')return {...f.event,state:'remove'};
    await f.scope.opCalendarCommand({action:'cancel'},{author:{id:'42'}},'55');
    return f.event;
  };
  await f.run();
  assert.equal(f.sent.length,0);
});

test('number controls consume only one private, current, eligible calendar action', async()=>{
  const {scope,dm}=fixture();
  const calls=[],sent=[],seeded=[];
  const bot={id:55n,isBot:true};
  let now=Date.now();
  scope.Date={now:()=>now};
  scope.opSettings.FLUXER_CALENDAR_ACTIONS=true;
  const state={user:{id:42n},authSession:{userId:42n},authTokenType:'session',
    channelRepository:{channelData:{findUnique:async()=>dm}},
    apiContext:{services:{users:{findUnique:async()=>bot}}},
    channelService:{interactions:{addReaction:async req=>seeded.push(req.emoji)}},
    messageRequestService:{sendMessage:async req=>{sent.push(req);return {id:'92',channel_id:'70',author:{id:'55'},content:req.data.content};}},
  };
  const ctx={get:key=>state[key]};
  const action='!remind 123456789abc';
  const page={menu:'1️⃣ Calendar · `'+action+'`\n➡️ Next · `!events 2`',choices:{'1️⃣':action,'➡️':'!events 2'}};
  const menu=()=>scope.opCalendarMenu(page,'!events');
  const issue=id=>scope.opPrivateControls(ctx,bot,'actor',42n,70n,
    {id,channel_id:'70',author:{id:'55'},content:page.menu},menu());
  const press=(id=91n,key='1️⃣',channel=70n)=>scope.opPrivateReaction(ctx,channel,id,key);
  scope.opRPC=async (path,req)=>{
    calls.push([path,req.actor,req.action]);
    return {value:'Saved',token:'123456789abc',state:'pending',start:100,end:200};
  };
  assert.equal(scope.opCalendarMenu(page,'!reminders'),undefined);
  assert.equal(scope.opCalendarMenu({...page,choices:{'1️⃣':'!forget 123456789abc'}},'!events'),undefined);
  assert.equal(scope.opCalendarMenu({...page,menu:'replaced'},'!events'),undefined);
  await issue('90');
  await issue('91');
  assert.deepEqual(seeded,['1️⃣','➡️','1️⃣','➡️']);
  await press(90n);await press(91n,'2️⃣');await press(91n,'1️⃣',80n);
  state.user.id=43n;await press();state.user.id=42n;
  dm.type=0;await press();dm.type=1;
  dm.recipientIds.add(43n);await press();dm.recipientIds.delete(43n);
  state.authTokenType='bearer';await press();state.authTokenType='session';
  scope.opSubject=async()=> 'other';await press();scope.opSubject=async()=> 'actor';
  assert.equal(calls.length,0);
  await Promise.all([press(),press(),press(91n,'1⃣')]);
  assert.deepEqual(calls,[['/calendar','actor',action]]);
  assert.equal(sent[0].channelId,70n);
  assert.equal(sent[0].data.allowed_mentions.parse.length,0);
  assert.equal(scope.opState.alarms['42:123456789abc'].actor,'actor');
  await press(91n,'➡');
  assert.deepEqual(calls[1],['/calendar','actor','!events 2']);
  await issue('94');
  now+=300001;await press(94n);
  assert.equal(calls.length,2);
  scope.opSettings.FLUXER_CALENDAR_ACTIONS=false;
  assert.equal(menu(),undefined);
});
