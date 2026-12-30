// SPDX-License-Identifier: AGPL-3.0-or-later
import {test} from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {createServer, request} from 'node:http';
import {readFileSync} from 'node:fs';
import {mkdtemp,readFile,writeFile,rename,rm} from 'node:fs/promises';
import {tmpdir} from 'node:os';
import {once} from 'node:events';

const source = ['transport.js','access.js','enrollment.js','erasure.js'].map(file =>
  readFileSync(new URL(file,import.meta.url),'utf8').replace(/^import .*$/gm,'').replace(/^export /gm,'')
).join('\n');
const sub = 'A'.repeat(43), peer = 'B'.repeat(42)+'A';
const initial = () => ({version:1,managed:{},enrolled:{
  [sub]:{id:'42',ref:'sealed',denied:true,revoked:true},[peer]:{id:'43',ref:'peer'}},
  homeAlerts:{first:{sub,grant:'home'},other:{sub:peer,grant:'theirs'}},
  switchAlerts:{first:{sub,grant:'mine'},other:{sub:peer,grant:'other'}},
  switchResume:{first:{sub},other:{sub:peer}}});

async function fixture(t) {
  const dir = await mkdtemp(tmpdir()+'/erase-');
  t.after(() => rm(dir,{recursive:true,force:true}));
  const file = dir+'/state';
  await writeFile(file,JSON.stringify(initial()),{mode:0o600});
  const params = {policy:'deny',uid:42n,reverse:sub,member:null,sessions:[]};
  const services = {ssoService:{
    ssoIdentityRepository:{findUserId:async () => params.uid},
    singleCommunityService:{getStockCommunityId:async () => 1n},
    guildRepository:{getMember:async () => params.member}},
    userRepository:{listAuthSessions:async () => params.sessions}};
  function restart() {
    const ctx = vm.createContext({Buffer,SsoRequiredError:Error,SsoRequiredReasons:{NO_ACCOUNT:"no_account"},opEraseServer:createServer,opRead:readFile,opWrite:writeFile,opRename:rename,
      opReadConfig:()=>JSON.stringify({FLUXER_NATIVE_SOCKET:dir+'/directory.sock',FLUXER_NATIVE_STATE:file}),
      opSwitchHeads:new Map([['mine',1],['other',2],['home',3]]),ssoIdentityRepository:{
        listForUser:async()=>[{provider_id:'https://openpak.org',subject:params.reverse}]}});
    vm.runInContext(source+'\nthis.state = () => opState;',ctx);
    ctx.opRPC = async (path,{actor,peer:ref}) => {
      assert.equal(path,'/access'); assert.equal(actor,sub); assert.equal(ref,'sealed');
      return {value:params.policy};
    };
    return ctx;
  }
  return {dir,services,params,restart,disk:async()=>JSON.parse(await readFile(file))};
}

test('only a revoked, unambiguous binding can enter cleanup',async t=>{
  const {params,services,restart,disk} = await fixture(t);
  const c = restart();
  const bind = () => c.opBindErasure(sub,services);
  assert.equal(await c.opBindErasure(peer,services),409);
  for (const change of [{policy:'allow'},{policy:'excluded'},{policy:''},{uid:null},{uid:43n},
    {reverse:peer},{sessions:[{}]},{member:{}}]) {
    const old = {...params};
    Object.assign(params,change);
    assert.equal(await bind(),409);
    Object.assign(params,old);
  }
  const state = c.state();
  state.enrolled[peer].id='42';
  assert.equal(await bind(),409);
  state.enrolled[peer].id='43';
  state.enrolled[sub].revoked=false;
  assert.equal(await bind(),409);
  state.enrolled[sub].revoked=true;
  c.opRename = async()=>{throw Error('offline')};
  await assert.rejects(bind(),/offline/);
  assert.deepEqual(await disk(),initial());
  assert.deepEqual(JSON.parse(JSON.stringify(c.state())),initial());
  assert.equal(c.opSwitchHeads.size,3);
});

test('socket queues once across retries and restart, preserves peer and never reports completion',async t=>{
  const {dir,services,restart,disk,params} = await fixture(t);
  const c = restart();
  const socketPath=dir+'/test.sock';
  const server=c.opErasureServer(()=>services);
  server.listen(socketPath);
  await once(server,'listening');
  t.after(()=>server.close());
  function send(body=sub,path='/v1/erase') {
    return new Promise((resolve,reject)=>{
      const req=request({socketPath,path,method:'POST',agent:false,
        headers:{'Content-Type':'text/plain','Content-Length':Buffer.byteLength(body)}},res=>{
        res.resume();
        res.on('end',()=>resolve(res.statusCode));
      });
      req.on('error',reject); req.end(body);
    });
  }
  assert.equal(await send(sub,'/access'),400);
  assert.equal(await send(sub+'!'),400);
  assert.equal(await send('B'.repeat(43)),400);
  assert.equal(await send(peer),409);
  assert.deepEqual(await disk(),initial());
  assert.deepEqual(await Promise.all([send(),send()]),[202,202]);
  const expected=initial();
  delete expected.homeAlerts.first; delete expected.switchAlerts.first; delete expected.switchResume.first;
  expected.erasing={[sub]:{id:'42',issuer:'https://openpak.org',phase:'bound'}};
  assert.deepEqual(await disk(),expected);
  assert.deepEqual([...c.opSwitchHeads.keys()],['other']);
  const next=restart();
  await assert.rejects(next.opCheckPendingErasure(sub),/no_account/);
  await next.opCheckPendingErasure(peer);
  next.opWrite=async()=>{throw Error('unexpected write')};
  assert.equal(await next.opBindErasure(sub,services),202);
  await assert.rejects(next.opRemember({sub,ref:'changed'},42n),/erasure pending/);
  await assert.rejects(next.opJoin({},sub,'name'),/erasure pending/);
  params.uid=43n;
  assert.equal(await next.opBindErasure(sub,services),409);
  assert.deepEqual(await disk(),expected);
});
