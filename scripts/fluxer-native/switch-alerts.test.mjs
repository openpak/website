// SPDX-License-Identifier: AGPL-3.0-or-later
import {test} from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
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
