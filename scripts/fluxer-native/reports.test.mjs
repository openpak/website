// SPDX-License-Identifier: AGPL-3.0-or-later
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import vm from 'node:vm';
const source = readFileSync(new URL('./reports.js', import.meta.url), 'utf8');

test('only fresh standalone DMs to Pakka invoke reports, once per message', async () => {
  const calls = [], replies = [];
  const channel = {type:1, guildId:null, recipientIds:new Set([42n,55n])};
  const bot = {id:55n,isBot:true};
  const state = {
    user:{id:42n}, authSession:{userId:42n}, authTokenType:'session',
    channelRepository:{channelData:{findUnique:async () => channel}},
    apiContext:{services:{users:{findUnique:async () => bot}}},
    messageRequestService:{sendMessage:async msg => replies.push(msg)},
  };
  const ctx = {get:k=>state[k]};
  const scope = vm.createContext({
    opSettings:{FLUXER_REPORT_BOT:'55'}, opSock:true, opFile:true,
    isSignInRefused:()=>false, opSubject:async ()=>'subject',
    opRPC:async (path,params)=>{calls.push([path,params.actor,params.action]);return {value:'Saved'};},
  });
  vm.runInContext(source,scope);
  const content = '!result 7 switch worked';
  const msg = {id:'77',type:0,author:{id:'42'},channel_id:'31',timestamp:new Date().toISOString(),content};
  const send = (patch={}, data={})=>scope.opGameReport(ctx,{...msg,...patch},{content,...data});
  await send({type:19});
  await send({timestamp:new Date(0).toISOString()});
  await send({author:{id:'55'}});
  await send({}, {message_reference:{message_id:'10'}});
  await send({edited_timestamp:msg.timestamp});
  await send({attachments:[{}]});
  await send({content:'!tickets'}, {content:'!tickets'});
  channel.type=0; await send();
  channel.type=3; await send();
  channel.type=1; channel.recipientIds=new Set([42n,56n]); await send();
  channel.recipientIds=new Set([42n,55n]);
  state.authTokenType='bearer'; await send();
  state.authTokenType='session'; bot.isBot=false; await send();
  bot.isBot=true;
  assert.equal(calls.length,0);
  await Promise.all([send(), send()]);
  assert.deepEqual(calls,[['/game-report','subject',content]]);
  assert.equal(replies.length,1);
  assert.equal(replies[0].channelId,31n);
  assert.equal(replies[0].user,bot);
  assert.equal(replies[0].data.content,'Saved');
  assert.equal(replies[0].data.allowed_mentions.parse.length,0);
  const verse = {content:'!verse 42 draft Hello',id:'78'};
  await send(verse,verse);
  assert.equal(calls.length,1);
  scope.opSettings.FLUXER_VERSE_BOT='55';
  await send(verse,{...verse,message_reference:{message_id:'10'}});
  assert.equal(calls.length,1);
  await send(verse,verse);
  assert.deepEqual(calls[1],['/verse','subject',verse.content]);
});
