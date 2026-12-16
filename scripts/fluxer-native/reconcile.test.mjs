// SPDX-License-Identifier: AGPL-3.0-or-later
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import vm from 'node:vm';
const script = readFileSync(new URL('reconcile.js', import.meta.url), 'utf8');
function pair({ local, remote, managed = false, blocked = false }) {
  const calls = [];
  const state = { managed: managed ? { 'a:b': { from: 'a', to: 'b' } } : {} };
  const ctx = vm.createContext({
    RelationshipTypes: { BLOCKED: 2, FRIEND: 1, INCOMING_REQUEST: 3, OUTGOING_REQUEST: 4 },
    opState: state,
    opKey: () => 'a:b',
    opRelation: async () => remote,
    getUserCacheService: () => ({}),
    createRequestCache: () => ({}),
    opSave: async () => calls.push('save'),
    opAccepted: async () => calls.push('accept'),
  });
  vm.runInContext(script, ctx);
  const svc = {
    userRepository: {
      getRelationship: async (x, y, t) => {
        if (blocked && x === 2 && t === 2) return {};
        if (local === 'friend' && t === 1) return {};
        if (local === 'outgoing' && t === (x === 1 ? 4 : 3)) return {};
      },
    },
    endFriendship: async () => calls.push('remove'),
    deleteFriendRequest: async () => calls.push('cancel'),
    dispatchRelationshipRemove: async () => calls.push('event'),
    sendFriendRequest: async ({ userId, targetId }) => calls.push([userId, targetId]),
  };
  return ctx
    .opPair(
      svc,
      new Map([
        ['a', 1],
        ['b', 2],
      ]),
      'a',
      'b',
    )
    .then(() => calls);
}
test('verified direction, repeat, acceptance and removal', async () => {
  assert.deepEqual(await pair({ remote: 'incoming' }), ['save', [2, 1]]);
  assert.deepEqual(await pair({ remote: 'outgoing', local: 'outgoing', managed: true }), []);
  assert.deepEqual(await pair({ remote: 'friend', local: 'outgoing', managed: true }), ['accept']);
  assert.deepEqual(await pair({ remote: 'none', local: 'friend', managed: true }), [
    'remove',
    'event',
    'event',
    'save',
  ]);
  assert.deepEqual(await pair({ remote: 'blocked', local: 'outgoing', managed: true }), [
    'cancel',
    'event',
    'event',
    'save',
  ]);
});
test('unmanaged and blocked relationships survive reconciliation', async () => {
  assert.deepEqual(await pair({ remote: 'none', local: 'friend' }), []);
  assert.deepEqual(await pair({ remote: 'friend', blocked: true }), []);
  await assert.rejects(pair({ remote: 'error', local: 'friend', managed: true }));
});

test('completed managed removal stops further tracking without another write to Fluxer',async()=>{
  assert.deepEqual(await pair({local:'none',remote:'none',managed:true}),['save']);
  assert.deepEqual(await pair({local:'none',remote:'none'}),[]);
});

test('friend hints can only trigger authoritative reads of current linked pairs',async()=>{
  const applied=[], batch={ready:true,pairs:[{from:'a',to:'b',action:'accept'}]};
  const enrolled={a:{id:'1'},b:{id:'2'}};
  const ctx=vm.createContext({
    opRPC:async path=>{assert.equal(path,'/friend-changes');return batch;},
    opSubject:async id=>id===1?'a':'b',opState:{enrolled},opRun:fn=>fn(),
    getLogger:()=>({info(){}}),
  });
  vm.runInContext(script+";opCurrentMembers=new Map([['a',1],['b',2]])",ctx);
  ctx.opPair=async(_svc,ids,from,to)=>applied.push([ids.get(from),ids.get(to)]);
  await ctx.opFriendChanges({});
  assert.deepEqual(applied,[[1,2]]);
  enrolled.a.denied=true;
  await ctx.opFriendChanges({});
  enrolled.a.denied=false;
  enrolled.b.id='3';
  await ctx.opFriendChanges({});
  enrolled.b.id='2';
  ctx.opSubject=async()=>'wrong';
  await ctx.opFriendChanges({});
  batch.pairs=Array(65).fill({});
  await assert.rejects(ctx.opFriendChanges({}));
  assert.equal(applied.length,1);
});
