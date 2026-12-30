// SPDX-License-Identifier: AGPL-3.0-or-later
import {test} from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import vm from 'node:vm';

const source = readFileSync(new URL('direct-messages.js',import.meta.url),'utf8');
const actor = 'a'.repeat(43), peer = 'b'.repeat(43);
const snow = '1582536474367098880';
function fixture() {
  const scope = vm.createContext({opIssuer:'openpak',opSubject:id=>id===1n?actor:peer,
    opSessionAllowed:()=>true,isSignInRefused:()=>false,UserFlags:{HAS_SESSION_STARTED:1n},ChannelTypes:{DM:1},
    RelationshipTypes:{FRIEND:1,BLOCKED:2},MessageRequestSchema:{parse:data=>data}});
  vm.runInContext(source,scope);
  const channel = {type:1,id:3n,guildId:null,recipientIds:new Set([1n,2n]),lastMessageId:BigInt(snow)};
  const calls = [];
  const message = {channel_id:'3',id:snow,author:{id:'2'},content:'hi',attachments:[{}],token:'hidden'};
  const services = {
    ssoService:{ssoIdentityRepository:{findUserId:(_,sub)=>sub===actor?1n:2n},
      singleCommunityService:{getStockCommunityId:()=>4n},guildRepository:{getMember:()=>true},hasSecondFactor:()=>false},
    userRepository:{findUnique:id=>({id,flags:1n}),listPrivateChannels:()=>[channel],getRelationship:(_a,_b,type)=>type===1},
    userChannelRequestService:{createPrivateChannel:params=>{calls.push(params);return {id:'3'};}},
    channelRepository:{channelData:{findUnique:()=>channel},messages:{getMessage:()=>({id:BigInt(snow),authorId:2n,channelId:3n})}},
    messageRequestService:{listMessages:params=>{calls.push(params);return [message];},
      sendMessage:params=>{calls.push(params);return {...message,author:{id:'1'},content:params.data.content};}},
    readStateService:{getReadState:()=>null,ackMessage:params=>calls.push(params)}
  };
  return {services,calls,channel,message,scope,run:(action,data={})=>scope.opDirectMessages(services,{},
    {actor,peer,action,body:'hi 👋',nonce:'test',through:snow,...data})};
}

test('same DM channel for inbox, history, sending and read state',async()=>{
  const {run,calls,services}=fixture();
  assert.equal((await run('list')).conversations[0].unread,true);
  const result=await run('history',{before:snow});
  assert.equal(result.messages[0].id,snow);
  assert.equal(result.messages[0].attachment,true);
  assert.equal(result.messages[0].mine,false);
  assert.equal(JSON.stringify(result).includes('hidden'),false);
  assert.equal(calls[0].query.before,BigInt(snow));
  assert.equal((await run('send')).message.mine,true);
  assert.equal(calls[1].user.id,1n);
  assert.equal(calls[1].data.content,'hi 👋');
  await run('read');
  assert.equal(calls[2].messageId,BigInt(snow));
  assert.ok(calls.every(c=>c.channelId===3n));
  services.readStateService.getReadState=()=>({lastMessageId:BigInt(snow)+1n});
  await run('read');
  assert.equal(calls.length,3);
});

test('only explicit send opens a new direct channel',async()=>{
  const {run,calls,services,channel}=fixture();
  services.userRepository.listPrivateChannels=()=>[];
  assert.equal((await run('history')).messages.length,0);
  assert.equal(await run('send',{body:' '}),null);
  assert.equal(calls.length,0);
  await run('send');
  assert.equal(calls[0].data.recipient_id,2n);
  channel.recipientIds.add(5n);
  assert.equal(await run('send'),null);
  assert.equal(calls.length,3);
});

test('reject revoked, blocked, unrelated, second factor and mismatched identities',async()=>{
  for (const change of [
    f=>f.scope.opSessionAllowed=id=>id!==2n,
    f=>f.services.userRepository.getRelationship=(id,_,type)=>type===1||id===2n,
    f=>f.services.userRepository.getRelationship=()=>false,
    f=>f.services.ssoService.hasSecondFactor=()=>true,
    f=>f.scope.opSubject=()=>actor,
    f=>f.services.ssoService.guildRepository.getMember=()=>false
  ]) {
    const f=fixture();
    change(f);
    for(const action of ['history','send','read']) assert.equal(await f.run(action),null);
    assert.equal(f.calls.length,0);
  }
  const f=fixture();
  f.message.channel_id='9';
  await assert.rejects(f.run('history'),/Invalid DM/);
  assert.equal(await f.run('read',{through:'9'}),null);
});

test('first authenticated Companion send runs the normal session lifecycle only for the sender',async()=>{
  const {services,run,calls}=fixture();
  services.userRepository.findUnique=id=>({id,flags:0n});
  let starts=0;
  services.rpcService={
    getUserData:({userId})=>({user:{id:userId,flags:0n}}),
    sessionStartService:{processSessionStart:({userData})=>{
      assert.equal(userData.user.id,1n);
      starts++;
      return {user:{id:1n,flags:1n}};
    }}
  };
  await run('history');
  assert.equal(starts,0);
  await run('send');
  assert.equal(starts,1);
  assert.equal(calls[1].user.flags,1n);
  services.rpcService.getUserData=()=>({user:{id:2n,flags:0n}});
  assert.equal(await run('send'),null);
  assert.equal(starts,1);
});
