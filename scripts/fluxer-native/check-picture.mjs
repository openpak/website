// SPDX-License-Identifier: AGPL-3.0-or-later
// Exercise the patched account update methods with synthetic storage and RPC.
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import vm from 'node:vm';

const api = readFileSync(process.argv[2], 'utf8');
const start = api.lastIndexOf('async update(params) {', api.indexOf('async openpakUpdate(params)'));
const end = api.indexOf('async reindexGuildMembersForUser(', start);
assert(start > 0 && end > start);
assert(api.includes('openpakSelf: authSession?.userId === user.id'));
const provider = readFileSync(new URL('./provider.js', import.meta.url), 'utf8');
assert(api.includes(provider));
const preset = 'data:image/png;base64,' + Buffer.from('89504e470d0a1a0a0000', 'hex').toString('base64');
const upload = 'data:image/jpeg;base64,/9j/';
const events = [];
let user = {id: 42n, avatarHash:'previous', toRow: () => ({})};
let wrong = false;
const noop = () => {};
const env = {
  Buffer, opSubject: async id => id === user.id && 'subject',
  opSessionAllowed: async () => true,
  opRPC: async (path, {actor, action}) => {
    assert.equal(actor, 'subject');
    events.push(action);
    if (path === '/picture') return {sub:wrong ? 'other' : actor, openpak_avatar_png:preset};
    assert.equal(path, '/set-picture');
    return {saved:true};
  },
  enqueueStripeCustomerEmailSync: noop, propagateUserUpdate: noop,
  runAllInOrder: async steps => { for (const step of steps) await step(); },
};
const service = vm.runInNewContext(provider.replace(/^import .*$/gm, '') +
  '\n(new class { ' + api.slice(start, end) + ' })', env);
Object.assign(service, {
  apiContext: {services:{users:{findUniqueAssert:async () => user}}},
  profileService: {
    processProfileUpdates: async ({data}) => {
      events.push('prepare');
      assert(data.avatar);
      return {updates:{avatar_hash:data.avatar}};
    },
    commitAssetChanges: () => events.push('commit'),
    rollbackAssetUploads: () => events.push('rollback'),
  },
  securityService: {processSecurityUpdates: async () => ({updates:{},metadata:{}})},
  userAccountRepository: {patchUpsert: async (id, updates) => {
    assert.equal(id, user.id);
    events.push('store');
    return user = {...user, avatarHash:updates.avatar_hash};
  }},
  contactChangeLogService:{recordDiff:noop},
});
const edit = avatar => service.update({user, data:{avatar}, openpakSelf:true});
await edit(null);
assert.equal(user.avatarHash, preset);
assert.deepEqual(events.splice(0), ['preset','prepare','reset','store','commit']);
wrong = true;
await assert.rejects(edit(null), /Preset unavailable/);
assert.deepEqual(events.splice(0), ['preset']);
const previous = user;
const changing = edit(upload);
const stale = service.update({user, data:{avatar:preset}, openpakEmptyProfile:async () => user === previous});
await changing;
await assert.rejects(stale, /Profile changed/);
assert.equal(user.avatarHash, upload);
assert.deepEqual(events.splice(0), ['prepare',upload,'store','commit']);
await service.update({user, data:{avatar:preset}, openpakEmptyProfile:async () => true});
assert.deepEqual(events, ['prepare','store','commit']);
console.log('PASS account picture reset, ownership, stale refresh and one-way import');
