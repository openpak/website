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
    vm.runInContext(readFileSync(new URL(file, import.meta.url), 'utf8').replace('export async function opWelcome', 'async function opWelcome'), ctx);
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
  ctx.opState.homeAlerts = {mine:{sub,grant:'mine'},other:{sub:'peer',grant:'other'}};
  ctx.opSwitchHeads = new Map([['mine',1],['other',2]]);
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
  assert.deepEqual(Object.keys(ctx.opState.homeAlerts),['other']);
  assert.deepEqual([...ctx.opSwitchHeads.keys()],['other']);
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

function welcomeFixture() {
  const { ctx, entry } = fixture();
  ctx.opRPC = async () => ({ value: 'allow' });
  const session = { userId: 42n, isExpiredSsoSession: () => false };
  const request = (action, extra = {}) => ctx.opWelcome({
    get: name => name === 'user' ? { id: 42n } : session,
    req: { json: async () => ({ action, ...extra }) },
    header: (k,v) => assert.deepEqual([k,v], ['Cache-Control','private, no-store']),
    body: (_, status) => status,
    json: body => JSON.parse(JSON.stringify(body)),
  });
  return { ctx, entry, session, request };
}

test('welcome is private to new enrollments and dismissal survives restart and restoration', async () => {
  const { ctx, request } = welcomeFixture();
  const member = { sub: 'sub', ref: 'ref' };
  const remember = () => ctx.opRemember(member, 42n);
  await remember();
  assert.deepEqual(await request('read'), { welcome: false });
  delete ctx.opState.enrolled.sub;
  let disk;
  ctx.opSave = async () => { disk = JSON.stringify(ctx.opState); };
  await remember();
  await remember();
  assert.deepEqual(await request('read'), { welcome: true });
  ctx.opState.enrolled.sub.denied = true;
  await remember();
  assert.deepEqual(await request('read'), { welcome: true });
  assert.deepEqual(await request('dismiss'), { welcome: false });
  const restarted = welcomeFixture();
  restarted.ctx.opState = JSON.parse(disk);
  restarted.ctx.opState.enrolled.sub.denied = true;
  await restarted.ctx.opRemember(member, 42n);
  restarted.ctx.opSave = assert.fail;
  assert.deepEqual(await restarted.request('read'), { welcome: false });
  assert.deepEqual(await restarted.request('dismiss'), { welcome: false });
});

test('welcome rejects other targets, inactive accounts and stale sessions', async () => {
  const { ctx, entry, request, session } = welcomeFixture();
  entry.welcome = true;
  assert.equal(await request('dismiss', { user: 43 }), 400);
  assert.equal(await request('reset'), 400);
  session.userId = 43n;
  assert.equal(await request('dismiss'), 403);
  session.userId = 42n;
  session.isExpiredSsoSession = () => true;
  assert.equal(await request('read'), 403);
  session.isExpiredSsoSession = () => false;
  entry.denied = true;
  assert.equal(await request('dismiss'), 403);
  delete entry.denied;
  ctx.opRPC = async () => ({ value: 'deny' });
  assert.equal(await request('dismiss'), 403);
  assert.equal(entry.welcome, true);
});

test('failed writes leave enrollment and welcome retryable', async () => {
  const { ctx, entry, request } = welcomeFixture();
  ctx.opSave = async () => { throw Error('disk'); };
  await assert.rejects(ctx.opRemember({ sub: 'new', ref: 'ref' }, 43n), /disk/);
  assert.equal(ctx.opState.enrolled.new, undefined);
  entry.welcome = true;
  assert.equal(await request('dismiss'), 503);
  assert.deepEqual(await request('read'), { welcome: true });
});

test('denial revokes before membership lookup and retries removal after recovery', async () => {
  for (const [part, method] of [['singleCommunityService', 'getStockCommunityId'], ['guildRepository', 'getMember']]) {
    const {ctx, service, entry, calls} = fixture();
    const lookup = service[part][method];
    service[part][method] = async () => { throw Error('directory offline'); };
    await assert.rejects(ctx.opSuspend(service, 'sub', entry), /directory offline/);
    assert.deepEqual(calls, ['sessions', 'gateway']);
    assert.equal(entry.revoked, undefined);
    service[part][method] = lookup;
    await ctx.opSuspend(service, 'sub', entry);
    assert.equal(entry.restore, true);
    assert.equal(entry.revoked, true);
    assert.deepEqual(calls, ['sessions', 'gateway', 'sessions', 'gateway', 'kick']);
  }
});

test('failed subscription cleanup still disconnects live clients and retries on denial', async () => {
  const {ctx, service, entry, calls} = fixture();
  const revoke = ctx.revokeAllAuthSessions;
  ctx.revokeAllAuthSessions = async () => { throw Error('retry subscription cleanup'); };
  await assert.rejects(ctx.opSuspend(service, 'sub', entry), /retry subscription cleanup/);
  assert.deepEqual(calls, ['gateway']);
  assert.equal(entry.revoked, undefined);
  ctx.revokeAllAuthSessions = revoke;
  await ctx.opSuspend(service, 'sub', entry);
  assert.deepEqual(calls, ['gateway', 'sessions', 'gateway', 'kick']);
});

test('denial still revokes a member who returned after an earlier removal', async () => {
  const {ctx, service, entry, calls} = fixture();
  Object.assign(entry, {denied: true, revoked: true, restore: false});
  await ctx.opSuspend(service, 'sub', entry);
  assert.deepEqual(calls, ['sessions', 'gateway', 'kick']);
  assert.equal(entry.restore, false);
});
