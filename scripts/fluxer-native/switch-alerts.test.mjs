// SPDX-License-Identifier: AGPL-3.0-or-later
import {test} from 'node:test';
import assert from 'node:assert/strict';
import {createConnection, createServer} from 'node:net';
import {readFileSync, lstatSync, mkdtempSync, rmSync, symlinkSync, unlinkSync, writeFileSync} from 'node:fs';
import {spawn} from 'node:child_process';
import {once} from 'node:events';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import {randomBytes} from 'node:crypto';
import vm from 'node:vm';

const source = readFileSync(new URL('switch-alerts.js',import.meta.url),'utf8')
  .replace(/^import .*$/gm,'').replace('export async function','async function');

test('only live sessions consume slots and a failed save rolls back', async () => {
  const state = {};
  const scope = vm.createContext({opState:state,opLoad:async()=>{},opSave:async()=>{},
    opSubject:async()=>'subject',opSessionAllowed:async()=>true,opRandomBytes:randomBytes,
    opRun:fn=>fn()});
  vm.runInContext(source+'\nopSwitchReady = true;',scope);
  let live=[];
  async function enable(index, sid){
    const session={userId:1n,sessionIdHash:Buffer.from([sid]),isExpiredSsoSession:()=>false};
    live=[session];
    const apiContext={services:{users:{listAuthSessions:async()=>live}}};
    return scope.opSwitchConsent({get:key=>({apiContext,authSession:session,user:{id:1n}})[key],
      body:(_,code)=>code,req:{header:name=>name.endsWith('SHA256')?String(index).padStart(64,'0'):'enable'}});
  }
  for(let i=0;i<8;i++)assert.equal(await enable(i,1),204);
  assert.equal(await enable(8,1),409);
  const old=state.switchAlerts;
  scope.opSave=async()=>{throw Error('offline')};
  await assert.rejects(enable(8,2),/offline/);
  assert.equal(state.switchAlerts,old);
  scope.opSave=async()=>{};
  assert.equal(await enable(8,2),204);
  assert.equal(Object.keys(state.switchAlerts).length,1);
});

function binding(t) {
  const dir = mkdtempSync(join(tmpdir(), 'alerts-'));
  const path = join(dir, 'alerts.sock');
  const server = createServer(socket => socket.end());
  t.after(() => {
    if (server.listening) server.close();
    rmSync(dir,{recursive:true,force:true});
  });
  let warn;
  const refused = new Promise(resolve => {warn = resolve;});
  const scope = vm.createContext({opStat:lstatSync,process,opSwitchConnect:createConnection,
    opSwitchUnlink:unlinkSync,getLogger:()=>({warn})});
  vm.runInContext(source,scope);
  return {path,server,refused,bind:()=>scope.opBindSwitchAlerts(server,path),
    ready:()=>vm.runInContext('opSwitchReady',scope)};
}

test('restart after a killed writer accepts connections and close disables consent', {timeout:5000}, async t => {
  const b = binding(t);
  const writer = spawn(process.execPath,['-e',
    "require('node:net').createServer().listen(process.argv[1],()=>console.log('up'))",b.path]);
  t.after(()=>writer.kill('SIGKILL'));
  await once(writer.stdout,'data');
  const exited = once(writer,'exit');
  writer.kill('SIGKILL');
  await exited;
  assert.ok(lstatSync(b.path).isSocket());
  const listening = once(b.server,'listening');
  b.bind();
  await listening;
  assert.equal(b.ready(),true);
  await once(createConnection(b.path),'close');
  const closed = once(b.server,'close');
  b.server.close();
  await closed;
  assert.equal(b.ready(),false);
});

test('a live socket remains reachable by its original listener', {timeout:5000}, async t => {
  const b = binding(t);
  const other = createServer(socket => socket.end());
  t.after(()=>other.close());
  other.listen(b.path);
  await once(other,'listening');
  b.bind();
  await b.refused;
  assert.equal(b.ready(),false);
  const connected = once(other,'connection');
  const client = createConnection(b.path);
  await Promise.all([connected,once(client,'close')]);
});

for (const kind of ['file','symlink']) {
  test('never replace a '+kind, {timeout:2000}, async t => {
    const b = binding(t);
    if (kind === 'file') writeFileSync(b.path,'keep');
    else symlinkSync('missing',b.path);
    b.bind();
    await b.refused;
    assert.equal(b.ready(),false);
    if (kind === 'file') assert.equal(readFileSync(b.path,'utf8'),'keep');
    else assert.ok(lstatSync(b.path).isSymbolicLink());
  });
}
