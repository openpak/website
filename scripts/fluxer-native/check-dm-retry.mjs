// SPDX-License-Identifier: AGPL-3.0-or-later
// Exercise both return paths and the request handler from the generated build.
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import vm from 'node:vm';

const api = readFileSync(process.argv[2], 'utf8');
const send = readFileSync(process.argv[3], 'utf8');
const message = {id: 42n}, authChannel = {channel: {id: 7n}};
const cached = send.match(/existing: \(message\) => \((\{ message, authChannel \})\),/);
const fresh = send.match(/return (\{ message, authChannel, openpakNotify: !suppressDelivery \});/);
assert(cached && fresh);
const end = api.indexOf('  async crosspostMessage(params) {');
const start = api.lastIndexOf('  async sendMessage(params) {',end);
assert(start >= 0 && end > start);
for (const [result, suppressed, expected] of [[cached,false,0],[fresh,true,0],[fresh,false,1]]) {
  const calls = [], rooms = [];
  const sent = vm.runInNewContext('('+result[1]+')',{message,authChannel,suppressDelivery:suppressed});
  const service = vm.runInNewContext('({'+api.slice(start,end)+'})',{
    isPersonalNotesChannelId:()=>false, assertTierAllows(){}, TierGatedActions:{}, NO_TIER_CONTEXT:{},
    maskThreadArtifactsFor:(_viewer,_guild,rows)=>rows,
    opRememberRoom:(...args)=>rooms.push(args),
    opCompanionDM:async (...args)=>calls.push(args),
  });
  service.channelService = {messages:{
    send:{sendMessage:async()=>sent},retrieval:{getResponseAccessContext:async()=>({})},
  }};
  service.responseDataService = {buildMessage:async({message})=>message};
  assert.equal(await service.sendMessage({user:{id:5n},channelId:7n,data:{}}),message);
  assert.equal(calls.length,expected);
  assert.deepEqual(rooms,calls);
  if (expected) assert.deepEqual(calls[0],[authChannel.channel,5n,message]);
}
console.log('PASS Companion signals only on fresh recipient delivery');
