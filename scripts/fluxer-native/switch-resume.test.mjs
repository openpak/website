// SPDX-License-Identifier: AGPL-3.0-or-later
import {test} from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import {randomBytes,createHash} from 'node:crypto';
import vm from 'node:vm';
const source = readFileSync(new URL('switch-resume.js',import.meta.url),'utf8')
  .replace(/^import .*$/gm,'').replaceAll('export async function','async function');

function fixture() {
  const state = {enrolled:{member:{id:'3'}}};
  const session={userId:3n,sessionIdHash:Buffer.from([1]),isExpiredSsoSession:()=>false};
  const vars = {authSession:session,user:{id:3n},ssoService:{
    ssoIdentityRepository:{findUserId:async()=>3n},
    singleCommunityService:{getStockCommunityId:async()=>4n},
    guildRepository:{getMember:async()=>true}},
    userRepository:{findUnique:async()=>({}),listAuthSessions:async()=>[session]}};
  const payload = {installation:'b'.repeat(64),proof:'fake.selected.profile'};
  const scope=vm.createContext({opState:state,opLoad:async()=>{},opSave:async()=>{},
    opSubject:async()=>'member',opSessionAllowed:async()=>true,opRandomBytes:randomBytes,
    opIssuer:'https://openpak.org',opResumeEnabled:true,opStarted:true,opSwitchDigest:/^[0-9a-f]{64}$/,opResumeHash:createHash,
    opRPC:async(path,q)=>path==='/switch-profile' && q.actor==='member' && q.peer==='fake.selected.profile'?
      {value:'c'.repeat(64)}:{},isSignInRefused:()=>false,opRun:fn=>fn()});
  vm.runInContext(source,scope);
  function call(bind=false) {
    return scope.opSwitchUnlock({get:k=>vars[k],header:(k,v)=>assert.match(v,/no-store/),
      req:{header:name=>name==='content-length'?'200':'application/json',json:async()=>payload},
      json:data=>data.key,body:(_,code)=>code},bind);
  }
  return {scope,state,session,payload,vars,call};
}
test('resume requires both the original live approval and the same active link',async()=>{
  const {scope,state,session,payload,vars,call}=fixture();
  assert.equal(await call(),403);
  const key=await call(true);
  assert.match(key,/^[0-9a-f]{64}$/);
  assert.equal(await call(true),403);
  assert.ok(!JSON.stringify(state).includes(payload.installation));
  assert.ok(!JSON.stringify(state).includes(payload.proof));
  vars.authSession=vars.user=null;
  assert.equal(await call(),key);
  payload.proof='fake.other.profile';
  assert.equal(await call(),403);
  payload.proof='fake.selected.profile';
  const rpc=scope.opRPC;
  scope.opRPC=async()=>({value:'d'.repeat(64)});
  assert.equal(await call(),403);
  scope.opRPC=rpc;
  session.isExpiredSsoSession=()=>true;
  assert.equal(await call(),403);
  session.isExpiredSsoSession=()=>false;
  vars.userRepository.listAuthSessions=async()=>[];
  assert.equal(await call(),403);
});
test('policy, membership and session mismatch fail closed',async()=>{
  for (const change of [
    f=>f.state.enrolled.member.denied=true,
    f=>f.vars.ssoService.guildRepository.getMember=async()=>false,
    f=>f.scope.isSignInRefused=()=>true,
    f=>f.scope.opSessionAllowed=async()=>false,
    f=>f.scope.opSubject=async()=>'other',
    f=>f.payload.installation='a'.repeat(64),
    f=>f.vars.userRepository.listAuthSessions=async()=>[{...f.session,userId:2n}],
  ]) {
    const f=fixture();
    assert.match(await f.call(true),/^[0-9a-f]{64}$/);
    change(f);
    assert.equal(await f.call(),403);
  }
});
test('disabled configuration, failed write and unauthenticated enrollment never issue keys',async()=>{
  const f=fixture();
  f.scope.opResumeEnabled=false;
  assert.equal(await f.call(true),404);
  f.scope.opResumeEnabled=true;
  f.scope.opSave=async()=>{throw Error('offline')};
  assert.equal(await f.call(true),503);
  assert.equal(await f.call(),403);
  f.vars.authSession=null;
  assert.equal(await f.call(true),403);
});
