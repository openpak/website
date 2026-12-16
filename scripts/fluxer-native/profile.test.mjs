// SPDX-License-Identifier: AGPL-3.0-or-later
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import vm from 'node:vm';
const source=readFileSync(new URL('./profile.js',import.meta.url),'utf8');

function fixture(){
  const data={authTokenType:'session',authSession:{userId:1n},user:{id:1n}};
  data.apiContext={services:{gateway:{call:async(method,params)=>{
    assert.equal(method,'presence.openpak_game_card');
    assert.equal(params.user_id,'2');
    return {allowed:true};
  }}}};
  const ctx={get:key=>data[key],header:(key,val)=>{data[key]=val}};
  const profile=Object.freeze({bio:'My bio',pronouns:'they'});
  const target={id:2n};
  const repo={
    getRelationship:async(_,__,kind)=>kind==='friend',
    findSettings:async()=>({status:'online'}),
  };
  const calls=[];
  const scope=vm.createContext({
    setTimeout,clearTimeout,
    opSettings:{FLUXER_FRIEND_PROFILES:true},opSock:true,opFile:true,
    isInteractionTierEnforced:()=>false,canReachOthers:()=>false,
    RelationshipTypes:{FRIEND:'friend',BLOCKED:'blocked'},
    getUserRepository:()=>repo,MAX_BIO_LENGTH:320,
    opSubject:async id=>'linked'+id,
    opRPC:async(path,q)=>{
      calls.push([path,q.actor,q.peer]);
      return {value:'Trial Kart · Switch · 1h 25m'};
    },
  });
  vm.runInContext(source,scope);
  return {scope,data,profile,target,repo,calls,read:(restricted=false,p=profile)=>scope.opFriendProfile(ctx,1n,target,p,restricted)};
}

test('recent games are visible on a copy of the mutual friend profile only',async()=>{
  const f=fixture();
  const rendered=await f.read();
  assert.match(rendered.bio,/^My bio\n\n.*Recently played.*\nTrial Kart/);
  assert.equal(rendered.pronouns,'they');
  assert.equal(f.profile.bio,'My bio');
  assert.deepEqual(f.calls,[['/friend-profile','linked1','linked2']]);
  assert.equal(f.data['Cache-Control'],'private, no-store');
  const long={bio:'a'.repeat(310)};
  assert.equal(await f.read(false,long),long);
});

test('non-session, hidden, self, restricted, asymmetric, blocked or unlinked profiles are unchanged',async()=>{
  for(const change of [
    f=>{f.scope.opSettings={}},
    f=>{f.data.authTokenType='bearer'},
    f=>{f.data.authSession.userId=3n},
    f=>{f.data.user.isBot=true},
    f=>{f.target.isBot=true},
    f=>{f.target.id=1n},
    f=>{f.scope.isInteractionTierEnforced=()=>true},
    f=>{f.repo.findSettings=async()=>({status:'invisible'})},
    f=>{f.repo.findSettings=async()=>({status:'dnd'})},
    f=>{f.repo.findSettings=async()=>({status:'idle'})},
    f=>{f.repo.getRelationship=async(id,_,kind)=>kind==='friend'&&id===1n},
    f=>{f.repo.getRelationship=async(id,_,kind)=>kind==='friend'||id===2n},
    f=>{f.scope.opSubject=async()=>null},
  ]){
    const f=fixture();
    change(f);
    assert.equal(await f.read(),f.profile);
    assert.equal(f.calls.length,0);
  }
  const f=fixture();
  assert.equal(await f.read(true),f.profile);
  assert.equal(f.calls.length,0);
});

test('permission loss while loading, malformed text and outages preserve the original',async()=>{
  const f=fixture();
  f.scope.opRPC=async()=>{throw Error('offline')};
  assert.equal(await f.read(),f.profile);
  f.scope.opRPC=async()=>({value:'@everyone'});
  assert.equal(await f.read(),f.profile);
  f.scope.opRPC=async()=>{f.repo.getRelationship=async()=>false;return {value:'Private'}};
  assert.equal(await f.read(),f.profile);
});

test('live game has its own heading even without play history',async()=>{
  const f=fixture();
  for (const label of ['Playing now','Connected','In lobby']) {
    const live=label+' · Stardew Valley · Switch';
    f.scope.opRPC=async()=>({value:live});
    assert.equal((await f.read()).bio,'My bio\n\n**OpenPak**\n'+live);
    f.scope.opRPC=async()=>({value:live+'\nTrial Kart · Switch · 1h 25m'});
    assert.match((await f.read()).bio,/Switch\n\n\*\*Recently played · OpenPak\*\*\nTrial Kart/);
  }
});

test('automatic idle, disconnection, unknown gateway responses and late idle hide the card',async()=>{
  for (const result of [false,undefined,'true',1]) {
    const f=fixture();
    f.data.apiContext.services.gateway.call=async()=>({allowed:result});
    assert.equal(await f.read(),f.profile);
    assert.equal(f.calls.length,0);
  }
  const f=fixture();
  const gateway=f.data.apiContext.services.gateway;
  gateway.call=async()=>{throw Error('unreachable')};
  assert.equal(await f.read(),f.profile);
  let queries=0;
  gateway.call=async()=>({allowed:++queries===1});
  assert.equal(await f.read(),f.profile);
  assert.equal(queries,2);
  assert.equal(f.calls.length,1);
});
