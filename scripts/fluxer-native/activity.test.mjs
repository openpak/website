// SPDX-License-Identifier: AGPL-3.0-or-later
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import vm from 'node:vm';
const source = readFileSync(new URL('./activity.js', import.meta.url), 'utf8');
const env = { FLUXER_ACTIVITY_BOT:'55', FLUXER_ACTIVITY_GUILD:'22', FLUXER_ACTIVITY_LOGS:'33' };
const marker = Object.freeze({id:'33',channel_id:'11',author:{id:'55',bot:true},type:0,content:'Requires access'});
function fixture(settings=env) {
  const values = {
    user: {id: 42n}, authSession: {userId: 42n}, authTokenType:'session',
    channelRepository:{channelData:{findUnique:async () => ({guildId:22n,type:0,name:'logs'})}},
  };
  const ctx = {get:(k)=>values[k],header:(k,v)=>{values[k]=v}};
  let calls = 0;
  const scope = vm.createContext({
    opSettings:settings, opSock:true, opFile:true, opSubject:async ()=>'actor',
    opRPC: async (path, params) => {
      calls++;
      assert.equal(path, '/activity');
      assert.equal(params.actor,'actor');
      assert.equal(params.action,'logs');
      return {value:'Private row'};
    },
  });
  vm.runInContext(source,scope);
  return {values,scope,calls:()=>calls,read:(result,mode)=>scope.opActivityResponse(ctx,result,mode)};
}

test('activity is private to the authorized HTTP response, including bulk reads',async ()=>{
  const {values,scope,read,calls}=fixture();
  const bulk = Object.freeze({channels:[{channel_id:'11',messages:[marker]}]});
  assert.equal((await read(bulk,'bulk')).channels[0].messages[0].content,'Private row');
  assert.equal((await read([marker],'list'))[0].content,'Private row');
  assert.equal((await read(marker,'one')).content,'Private row');
  assert.equal(calls(),3);
  assert.equal(values['Cache-Control'],'private, no-store');
  assert.equal(bulk.channels[0].messages[0].content,'Requires access');
  scope.opRPC=async()=>{throw Error('access lost')};
  assert.equal(await read(marker,'one'),marker);
});

test('reject delegated credentials, mismatched channels, wrong authors and unlinked accounts',async ()=>{
  const {values,scope,read,calls}=fixture();
  for (const token of ['admin_api_key','operator','bearer','attachment_media','bot']){
    values.authTokenType=token;
    assert.equal(await read(marker,'one'),marker);
  }
  values.authTokenType='session';
  for(const delta of [{author:{id:'1',bot:true}},{webhook_id:'1'},{type:1},{id:'12'}]){
    const other={...marker,...delta};
    assert.equal(await read(other,'one'),other);
  }
  scope.opSubject=async()=>null;
  assert.equal(await read(marker,'one'),marker);
  scope.opSubject=async()=>'actor';
  for(const channel of [{guildId:20n,name:'logs',type:0},{guildId:22n,name:'other',type:0}]){
    values.channelRepository.channelData.findUnique=async()=>channel;
    assert.equal(await read(marker,'one'),marker);
  }
  assert.equal(scope.opActivityConfig({...env,FLUXER_ACTIVITY_ADMIN_LOG:'33'}),null);
  assert.equal(calls(),0);
});

test('game starter is personalized only on open in the configured forum', async () => {
  const {scope,values,read}=fixture({FLUXER_GAMES_GUILD:'22',FLUXER_GAMES_BOT:'55',FLUXER_GAMES_FORUM:'99'});
  const channel={type:11,guildId:22n,parentId:99n,ownerId:55n};
  values.channelRepository.channelData.findUnique=async()=>channel;
  const post=Object.freeze({...marker,id:'44',channel_id:'44',content:'OpenPak game · 7\nPublic'});
  let count=0;
  scope.opRPC=async(path,q)=>{
    count++;
    assert.equal(path,'/game');
    assert.equal(q.action,'7');
    assert.equal(q.actor,'actor');
    return {value:'Viewer only'};
  };
  assert.equal((await read([post],'list'))[0].content,'Viewer only');
  assert.equal(values['Cache-Control'],'private, no-store');
  assert.equal((await read({channels:[{messages:[post]}]},'bulk')).channels[0].messages[0],post);
  for(const other of [{id:'45'},{webhook_id:'1'},{author:{id:'77',bot:true}},{content:'OpenPak game · 7 !result\n'}]){
    const fake={...post,...other};
    assert.equal(await read(fake,'one'),fake);
  }
  channel.parentId=88n;
  assert.equal(await read(post,'one'),post);
  assert.equal(count,1);
});
