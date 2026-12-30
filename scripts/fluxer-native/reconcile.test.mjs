// SPDX-License-Identifier: AGPL-3.0-or-later
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import vm from 'node:vm';

const source = readFileSync(new URL('reconcile.js', import.meta.url), 'utf8')
  .replace('export function opStart()', 'function opStart()');

test('enrolls eligible subjects only, preserves history and rechecks missing accounts', async () => {
  const calls = [];
  const ctx = vm.createContext({
    opSock: true, opFile: true, opLoad: async () => {}, opRun: f => f(),
    opState: { enrolled: { old: {}, current: {} }, managed: { oldPair: {} } },
    opRPC: async () => ({members: ['current', 'new', 'stale'].map(sub => ({sub, handle: sub})), edges: [], recentPictures:['current']}),
    opRelation: async sub => sub === 'stale' ? '' : sub,
    opJoin: async (_, sub) => sub,
    opSyncPictures: async (_, ids, joined, recent) => calls.push([...joined,...recent]),
    opRemember: async (_, id) => { calls.push('enroll ' + id); return id === 'new'; },
    opSuspend: async (_, sub) => calls.push('check ' + sub),
    getLogger: () => ({info: ({members, failed}) => calls.push([members, failed])}),
  });
  vm.runInContext(source, ctx);
  await ctx.opSync({});
  assert.deepEqual(calls, ['check old', 'enroll new', 'enroll current', [2, 1], ['new','current']]);
  assert.deepEqual(ctx.opState.managed, {oldPair: {}});
  ctx.opRPC = async () => { throw Error('offline'); };
  await assert.rejects(() => ctx.opSync({}), /offline/);
  assert.equal(calls.length, 5);
});

test('starts without an interactive request and retries with a fresh context', async () => {
  const timers = [];
  const contexts = [];
  const ctx = vm.createContext({
    opSock: true, opFile: true,
    crypto6: {randomUUID: () => 'directory'},
    createApiContext: options => options,
    createRequestCache: () => ({}),
    opStartReviewers() {},
    opStartErasure() {},
    opStartSwitchAlerts() {},
    opStartCommunityIngress() {},
    RequestServices: class {
      constructor(context, _, cache) {
        this.ssoService = {context, cache};
      }
    },
    setTimeout: (callback, ms) => {
      assert.equal(ms, 60000);
      timers.push(callback);
      return {unref() {}};
    },
    getLogger: () => ({warn() {}}),
  });
  vm.runInContext(source, ctx);
  ctx.opSync = async service => {
    contexts.push(service);
    if (contexts.length === 1) throw Error('directory not ready');
  };
  ctx.opStart();
  ctx.opStart();
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(timers.length, 1);
  await timers.shift()();
  assert.equal(contexts.length, 2);
  assert.notEqual(contexts[0].context, contexts[1].context);
  assert.notEqual(contexts[0].cache, contexts[1].cache);
  assert.equal(timers.length, 1);
});

test('a late signup and reinstatement precede routine checks without skipping revocation or retries', async () => {
  const members = Array.from({length:3000}, (_,i) => ({sub:String(i), handle:'player'+i}));
  const enrolled = Object.fromEntries(members.map(m => [m.sub, {id:m.sub}]));
  enrolled.removed = {id:'removed'};
  enrolled.returning = {id:'returning', denied:true};
  const calls = [], results = [];
  const ctx = vm.createContext({
    opSock:true, opFile:true, opState:{enrolled}, opLoad:async()=>{}, opRun:f=>f(),
    opRPC:async()=>({members, edges:[]}),
    opSuspend:async(_,sub)=>calls.push('suspend '+sub),
    opRelation:async sub=>sub === 'changed' ? '' : 'player'+sub,
    opJoin:async(_,sub)=>{
      calls.push(sub);
      if (sub === 'retry' && !results.length) throw Error('temporary error');
      return sub;
    },
    opRemember:async(m,id)=>{
      if (enrolled[id] && !enrolled[id].denied) return false;
      enrolled[id]={id};
      return true;
    },
    opSyncPictures:async(_,ids,joined)=>results.push([ids.size,[...joined]]),
    getLogger:()=>({info(){}}),
  });
  vm.runInContext(source,ctx);
  for (const sub of ['retry','changed','new','returning']) members.push({sub,handle:'player'+sub});
  await ctx.opSync({});
  assert.deepEqual(calls.splice(0,4),['suspend removed','retry','new','returning']);
  assert.deepEqual(calls,members.slice(0,3000).map(m=>m.sub));
  assert.deepEqual(results[0],[3002,['new','returning']]);
  calls.length=0;
  await ctx.opSync({});
  assert.deepEqual(calls.slice(0,3),['suspend removed','retry','0']);
  assert.equal(calls.length,3004);
  assert.deepEqual(results[1],[3003,['retry']]);
  assert.equal(enrolled.changed,undefined);
});
