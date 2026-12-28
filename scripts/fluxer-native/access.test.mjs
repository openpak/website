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
  assert.equal(await ctx.opSessionAllowed(42n), false);
  assert.deepEqual(calls, []);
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
test('a session without a unique OpenPak identity cannot access pilot history', async () => {
  const { ctx } = fixture();
  ctx.opRPC = async () => ({ value: 'allow' });
  ctx.opSubject = async () => null;
  assert.equal(await ctx.opSessionAllowed(42n), false);
  ctx.opSubject = async () => { throw Error('unavailable'); };
  assert.equal(await ctx.opSessionAllowed(42n), false);
});
test('staging exclusion denies access without removing pilot membership', async () => {
  const { ctx, service, entry, calls } = fixture();
  ctx.opState.enrolled.sub = entry;
  ctx.opRPC = async () => ({ value: 'excluded' });
  assert.equal(await ctx.opSessionAllowed(42n), false);
  await ctx.opSuspend(service, 'sub', entry);
  assert.deepEqual(calls, []);
  assert.equal(entry.denied, undefined);
});

test('only new or restored members need an initial picture check', async () => {
  const {ctx, entry} = fixture();
  const member = {sub:'sub', ref:'current'};
  assert.equal(await ctx.opRemember(member, 42n), false);
  entry.denied = true;
  assert.equal(await ctx.opRemember(member, 42n), true);
  assert.equal(await ctx.opRemember(member, 42n), false);
  assert.equal(await ctx.opRemember({sub:'new', ref:'new'}, 43n), true);
  await assert.rejects(ctx.opRemember(member, 43n), /identity changed/);
});
