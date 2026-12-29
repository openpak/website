// SPDX-License-Identifier: AGPL-3.0-or-later
import {test} from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
import {rotationSquads} from './rotation-squads.mjs';

const source = readFileSync(new URL('squad-api.js',import.meta.url),'utf8').replace('export async','async');
test('native squad route enforces sessions, membership, both block sources and roster privacy', async () => {
  const start = Math.floor(Date.now()/7200000)*7200000;
  const slot = 's3/'+start/1000;
  const feed = {checked:new Date().toISOString(), complete:true, events:[{id:slot,
    start:new Date(start).toISOString(),end:new Date(start+7200000).toISOString(),
    game:'Splatoon 3',title:'Stage rotation',detail:'Regular Battle · Turf War'}]};
  let block = '', member = true, expired = false;
  const services = {ssoService:{singleCommunityService:{getStockCommunityId:async()=>8n},
    guildRepository:{getMember:async(_,id)=>id===1n || member}},
    userRepository:{findUnique:async id=>({username:id===1n?'host':'player'}),
      getRelationship:async(a,b,type)=>type===2 && block===String(a)+String(b)}};
  const scope=vm.createContext({rotationSquads, AbortSignal,
    fetch:async(url,opts)=>{
      assert.equal(url,'https://openpak.org/static/announce/community/calendar.json');
      assert.equal(opts.redirect,'error');
      return {ok:true,json:async()=>feed};
    },
    opState:{enrolled:{s1:{id:'1',ref:'r1'},s2:{id:'2',ref:'r2'}}},
    opRun:f=>f(),opLoad:async()=>{},opSubject:async id=>'s'+id,opSessionAllowed:async()=>true,
    isSignInRefused:()=>false, RelationshipTypes:{BLOCKED:2},
    opRPC:async(path,q)=>{
      if(path==='/access') return {value:'allow'};
      assert.equal(path,'/squad-pair');
      assert.deepEqual([q.actor,q.peer].sort(),['s1','s2']);
      return {value:block==='account'?'deny':'allow'};
    }});
  vm.runInContext(source,scope);
  function call(id,input,uid=id) {
    const data={user:{id},authSession:{userId:uid,isExpiredSsoSession:()=>expired},apiContext:{services}};
    return scope.opSquadRequest({get:k=>data[k],header:(_,v)=>assert.match(v,/no-store/),
      req:{json:async()=>input},body:(_,status)=>({status}),json:body=>JSON.parse(JSON.stringify(body))});
  }
  const list={slot,action:'list'};
  assert.equal((await call(1n,list,2n)).status,403);
  expired=true;
  assert.equal((await call(1n,list)).status,403);
  expired=false;
  assert.equal((await call(1n,{...list,actor:'2'})).status,400);
  const created=await call(1n,{slot,action:'create',mode:'regular',capacity:2});
  const join={slot,action:'join',room:created.rooms[0].id};
  assert.equal(created.rooms[0].hosting,true);
  member=false;
  assert.equal((await call(2n,list)).status,403);
  member=true;
  for(block of ['12','21','account']) {
    assert.deepEqual((await call(2n,list)).rooms,[]);
    assert.equal((await call(2n,join)).status,404);
  }
  block='';
  const preview=(await call(2n,list)).rooms[0];
  assert.equal(preview.host,'host');
  assert.equal(preview.members,undefined);
  assert.deepEqual((await call(2n,join)).rooms[0].members,['host','player']);
  assert.equal((await call(2n,{...join,action:'leave'})).status,204);
  assert.equal((await call(1n,list)).rooms[0].count,1);
});
