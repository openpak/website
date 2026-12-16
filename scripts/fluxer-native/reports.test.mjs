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
  const lobby = {content:'!lobby join 12',id:'79'};
  await send(lobby,lobby);
  scope.opSettings.FLUXER_LOBBY_BOT='55';
  await send({...lobby,attachments:[{}]},lobby);
  await send(lobby,{...lobby,message_reference:{message_id:'10'}});
  assert.equal(calls.length,2);
  await Promise.all([send(lobby,lobby),send(lobby,lobby)]);
  assert.deepEqual(calls.slice(2),[['/lobby','subject',lobby.content]]);
  const list = {content:'!lobbies',id:'80'};
  await send(list,list);
  assert.deepEqual(calls[3],['/lobby','subject','!lobbies']);
  const command={content:'!remind 123456789abc',id:'81'};
  scope.opCalendarCommand=async req=>({value:req.action});
  await send(command,command);
  scope.opSettings.FLUXER_CALENDAR_BOT='55';
  await send(command,{...command,message_reference:{message_id:'10'}});
  assert.equal(replies.length,4);
  await send(command,command);
  assert.equal(replies[4].data.content,command.content);
  const v={id:"82",content:"!visibility nobody"};
  await send(v,v);
  scope.opSettings.FLUXER_PROFILE_BOT="55";
  await send(v,{...v,message_reference:{message_id:"1"}});
  assert.equal(calls.length,4);
  await send(v,v);
  assert.deepEqual(calls[4],["/visibility","subject",v.content]);
  const a={id:'83',content:'!account play'};
  await send(a,a);
  scope.opSettings.FLUXER_ACCOUNT_BOT='55';
  channel.type=0; await send(a,a);
  channel.type=3; await send(a,a);
  channel.type=1; await send({...a,attachments:[{}]},a);
  await send(a,{...a,message_reference:{message_id:'10'}});
  assert.equal(calls.length,5);
  await send(a,a);
  assert.deepEqual(calls[5],['/account','subject',a.content]);
});

test('OpenVerse reads only the stored attachment of the validated DM', async () => {
  const calls = [];
  const scope = vm.createContext({
    opSettings: {}, Config:{s3:{buckets:{cdn:'bucket'}}},
    makeAttachmentCdnKey:(channel,id,name)=>[channel,id,name].join('/'),
    opRPC: async (path,request,bytes)=>{
      calls.push([path,request.actor,...bytes]);
      return {value:'Preview'};
    },
  });
  vm.runInContext(source,scope);
  const ctx={get:key=>{
    assert.equal(key,'storageService');
    return {readObject:async (...args)=>{
      calls.push(args);
      return new Uint8Array([8,9]);
    }};
  }};
  const file={id:'88',filename:'kart.gif',size:2,url:'https://invalid.test/'};
  const upload=(files,action='!verse 7 draft Race')=>scope.opVerseAttachment(ctx,31n,files,{actor:'subject',action});
  await upload([file]);
  scope.opSettings.FLUXER_VERSE_UPLOADS=true;
  await upload([file,file]);
  await upload([file],'!verse publish hello');
  await upload([{...file,filename:'../key'}]);
  await upload([{...file,size:16777217}]);
  assert.equal(calls.length,0);
  assert.equal(await upload([file]),'Preview');
  assert.deepEqual(calls,[['bucket','31/88/kart.gif',2],['/verse-media','subject',8,9]]);
  await upload([{...file,size:4}]);
  assert.equal(calls.length,3);
});

test('inline previews are opt-in, read-only and preserve text on attachment refusal',async()=>{
  const replies=[], paths=[];
  const values={
    user:{id:42n}, authSession:{userId:42n}, authTokenType:'session',
    channelRepository:{channelData:{findUnique:async()=>({type:1,guildId:null,recipientIds:new Set([42n,55n])})}},
    apiContext:{services:{users:{findUnique:async()=>({id:55n,isBot:true})}}},
    messageRequestService:{sendMessage:async msg=>replies.push(msg.data)},
    channelService:{attachments:{
      prepareFormDataUpload:async()=>({maxFileSize:5,assertCanAttachFiles:async()=>{throw Error('disabled');}}),
      storeFormDataFile:async()=>assert.fail('staged despite missing permission'),
    }},
  };
  const ctx={get:key=>values[key]};
  const scope=vm.createContext({
    opSettings:{FLUXER_VERSE_BOT:'55'},opSock:true,opFile:true,
    isSignInRefused:()=>false,opSubject:async()=>'subject',
    opRPC:async path=>{
      paths.push(path);
      return {value:'visible caption',mime:'image/png',bytes:new Uint8Array([0])};
    },
  });
  vm.runInContext(source,scope);
  async function send(content) {
    await scope.opGameReport(ctx,{id:String(paths.length),type:0,author:{id:'42'},channel_id:'31',timestamp:new Date().toISOString(),content},{content});
  }
  await send('!verse 7');
  assert.equal(replies[0].content,'visible caption');
  scope.opSettings.FLUXER_VERSE_PREVIEWS=true;
  await send('!verse 7 thread p2');
  assert.equal(replies[1].content,'visible caption\nAttachment unavailable.');
  assert(!replies[1].attachments);
  await send('!verse 7 draft Hi');
  await send('!verse publish 1234');
  assert.deepEqual(paths,['/verse','/verse-preview','/verse','/verse']);
});

test('private help lists only enabled commands for this bot and cannot act for a player', async () => {
  const sent = [];
  let allowed = false;
  const state = {
    user:{id:42n}, authSession:{userId:42n}, authTokenType:'session',
    channelRepository:{channelData:{findUnique:async () => ({type:1,recipientIds:new Set([42n,55n])})}},
    apiContext:{services:{users:{findUnique:async () => ({id:55n,isBot:true})}}},
    messageRequestService:{sendMessage:async msg => sent.push(msg.data.content)},
  };
  const scope = vm.createContext({
    opSettings:{FLUXER_REPORT_BOT:'55', FLUXER_VERSE_BOT:'56', FLUXER_ACCOUNT_BOT:'55'},
    opSock:true, opFile:true, isSignInRefused:()=>false, opSubject:async ()=>'subject',
    opSessionAllowed:async id=>allowed && id===42n,
  });
  vm.runInContext(source,scope);
  const msg = {type:0,author:{id:'42'},channel_id:'31',timestamp:new Date().toISOString(),content:'!help'};
  const send = (id,patch={})=>scope.opGameReport({get:k=>state[k]},{...msg,id,...patch},{...msg,...patch});
  await send('100');
  allowed = true;
  await send('101',{message_reference:{message_id:'10'}});
  await send('102',{content:'!help !result 42 switch worked'});
  await send('103',{attachments:[{}]});
  await Promise.all([send('104'),send('104')]);
  assert.equal(sent.length,1);
  assert.match(sent[0],/!games mario kart/);
  assert.match(sent[0],/!account play/);
  assert.doesNotMatch(sent[0],/!verse|!events|!lobby|!visibility/);
  for (const key of ['VERSE','CALENDAR','LOBBY','PROFILE']) scope.opSettings['FLUXER_'+key+'_BOT']='55';
  await send('105');
  for (const cmd of ['!verse','!events','!reminders','!lobby','!visibility']) assert.ok(sent[1].includes(cmd));
  assert.ok(sent[1].length < 2000);
});
