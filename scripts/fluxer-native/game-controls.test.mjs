// SPDX-License-Identifier: AGPL-3.0-or-later
import {test} from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import vm from 'node:vm';
const source=['menus','calendar','game-controls','reports'].map(n=>readFileSync(new URL('./'+n+'.js',import.meta.url),'utf8')).join('\n');
const game={game:'17',title:'Kart · Switch'};
const setup={...game,device:'Harbor · Linux',setup:'harbor-linux',worked:3,failed:1};
function fixture(){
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
  const scope=vm.createContext({
    opSettings:{FLUXER_REPORT_ACTIONS:true,FLUXER_REPORT_BOT:'55'},opSock:true,opFile:true,
    isSignInRefused:()=>false,opSubject:async()=>'subject',
    opRPC:async(route,req)=>{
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
  const press=(id,key)=>scope.opPrivateReaction(ctx,70n,BigInt(id),key);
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
