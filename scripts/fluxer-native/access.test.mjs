// SPDX-License-Identifier: AGPL-3.0-or-later
import { test } from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import { readFileSync } from 'node:fs';

function fixture() {
  const calls = [];
  const entry = { id: '42', ref: 'sealed' };
  const state = { enrolled: { sub: entry } };
  const ctx = vm.createContext({
    ServiceUnavailableError: class extends Error {},
    opIssuer: 'issuer',
    opState: state,
    opSave: async () => {},
    opRun: (f) => f(),
    opLoad: async () => {},
    opSubject: async () => 'sub',
    opRPC: async () => ({ value: 'deny' }),
    revokeAllAuthSessions: async () => calls.push('sessions'),
    createRequestCache: () => ({}),
    canJoinSingleCommunity: () => true,
    AccountIdentityModes: { USERNAME: 'username' },
  });
  for (const file of ['access.js', 'enrollment.js'])
    vm.runInContext(readFileSync(new URL(file, import.meta.url), 'utf8'), ctx);
  let member = true;
  const service = {
    requireReadyConfig: async () => ({ providerId: 'issuer', autoProvision: true, allowedEmailDomains: [] }),
    instanceConfigRepository: { getAccountIdentity: async () => ({ mode: 'username' }) },
    apiContext: {
      services: {
        gateway: { terminateAllSessionsForUser: async () => calls.push('gateway') },
        users: { findUniqueAssert: async (id) => ({ id }) },
      },
    },
    ssoIdentityRepository: { findUserId: async () => 42n },
    singleCommunityService: {
      getStockCommunityId: async () => 1n,
      joinStockCommunity: async () => {
        calls.push('join');
        member = true;
        return 1n;
      },
    },
    guildRepository: { getMember: async () => member, getBan: async () => null },
    guildMemberService: {
      removeMemberAsSystem: async () => {
        calls.push('kick');
        member = false;
      },
    },
  };
  return { ctx, service, entry, calls };
}
test('only explicit denial revokes, replay is safe, restored members must still pass ban checks', async () => {
  const { ctx, service, entry, calls } = fixture();
  const sub = 'x'.repeat(43);
  ctx.opState.enrolled[sub] = entry;
  ctx.opSubject = async () => sub;
  const suspend = () => ctx.opSuspend(service, sub, entry);
  const restore = () => ctx.opJoin(service, sub, 'tester');
  ctx.opRPC = async () => ({ value: 'allow' });
  await suspend();
  assert.equal(await ctx.opSessionAllowed(42n), true);
  ctx.opRPC = async () => ({ value: 'unknown' });
  await assert.rejects(suspend);
  await assert.rejects(ctx.opSessionAllowed(42n), ctx.ServiceUnavailableError);
  assert.deepEqual(calls.splice(0), ['gateway']);
  ctx.opRPC = async () => ({ value: 'deny' });
  await suspend();
  await suspend();
  assert.deepEqual(calls, ['sessions', 'gateway', 'kick']);
  ctx.opRPC = async () => ({ value: 'allow' });
  assert.equal(await ctx.opSessionAllowed(42n), false);
  service.guildRepository.getBan = async () => ({});
  await assert.rejects(restore, /banned/);
  service.guildRepository.getBan = async () => null;
  assert.equal(await restore(), 42n);
  await ctx.opRemember({ sub, ref: 'fresh' }, 42n);
  assert.equal(await ctx.opSessionAllowed(42n), true);
});
test('never revoke reassigned identities', async () => {
  const { ctx, service, entry, calls } = fixture();
  service.ssoIdentityRepository.findUserId = async () => 43n;
  await assert.rejects(() => ctx.opSuspend(service, 'sub', entry));
  assert.deepEqual(calls, []);
});
test('failed snapshot rechecks each enrolled account without deleting membership or edges', async () => {
  const { ctx, service, entry, calls } = fixture();
  vm.runInContext(readFileSync(new URL('reconcile.js', import.meta.url), 'utf8'), ctx);
  ctx.opSock = ctx.opFile = true;
  ctx.opState.managed = { 'a:b': { from: 'a', to: 'b' } };
  const original = JSON.stringify(ctx.opState);
  ctx.getLogger = () => ({ warn: () => {} });
  ctx.opRPC = async () => {
    throw Error('offline');
  };
  await ctx.opSync(service, {});
  assert.deepEqual(calls, ['gateway']);
  assert.equal(JSON.stringify(ctx.opState), original);
  ctx.opRPC = async (path) => (path === '/directory' ? null : { value: 'deny' });
  await ctx.opSync(service, {});
  assert.equal(entry.revoked, true);
  assert.deepEqual(calls, ['gateway', 'sessions', 'gateway', 'kick']);
});
test('chat permission preserves membership and sessions without media', async () => {
  const { ctx, service, entry, calls } = fixture();
  ctx.opRPC = async () => ({ value: 'chat' });
  assert.equal(await ctx.opSessionAllowed(42n), true);
  assert.equal(await ctx.opSessionAllowed(42n, true), false);
  await ctx.opSuspend(service, 'sub', entry);
  assert.deepEqual(calls, []);
});
test('a policy outage is a temporary error for credentials and ends voice', async () => {
  const { ctx } = fixture();
  ctx.opRPC = async () => {
    throw Error('offline');
  };
  await assert.rejects(ctx.opSessionAllowed(42n), ctx.ServiceUnavailableError);
  assert.equal(await ctx.opSessionAllowed(42n, true), false);
  ctx.opRPC = async () => ({ value: 'deny' });
  assert.equal(await ctx.opSessionAllowed(42n), false);
  ctx.opRPC = async () => ({ value: 'allow' });
  assert.equal(await ctx.opSessionAllowed(42n), true);
});
