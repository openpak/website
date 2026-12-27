// SPDX-License-Identifier: AGPL-3.0-or-later
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import vm from 'node:vm';

test('enrolls eligible subjects only, preserves history and rechecks missing accounts', async () => {
  const calls = [];
  const ctx = vm.createContext({
    opSock: true, opFile: true, opLoad: async () => {}, opRun: f => f(),
    opState: { enrolled: { old: {}, current: {} }, managed: { oldPair: {} } },
    opRPC: async () => ({members: ['current', 'new', 'stale'].map(sub => ({sub, handle: sub})), edges: []}),
    opRelation: async sub => sub === 'stale' ? '' : sub,
    opJoin: async (_, sub) => sub,
    opRemember: async (_, id) => calls.push('enroll ' + id),
    opSuspend: async (_, sub) => calls.push('check ' + sub),
    getLogger: () => ({info: ({members, failed}) => calls.push([members, failed])}),
  });
  vm.runInContext(readFileSync(new URL('reconcile.js', import.meta.url), 'utf8'), ctx);
  await ctx.opSync({});
  assert.deepEqual(calls, ['check old', 'enroll current', 'enroll new', [2, 1]]);
  assert.deepEqual(ctx.opState.managed, {oldPair: {}});
  ctx.opRPC = async () => { throw Error('offline'); };
  await assert.rejects(() => ctx.opSync({}), /offline/);
  assert.equal(calls.length, 4);
});
