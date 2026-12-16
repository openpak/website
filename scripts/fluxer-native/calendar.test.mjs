// SPDX-License-Identifier: AGPL-3.0-or-later
import {test} from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import vm from 'node:vm';
const source=readFileSync(new URL('./calendar.js',import.meta.url),'utf8');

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
