// SPDX-License-Identifier: AGPL-3.0-or-later
import { test } from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import { readFileSync } from 'node:fs';
const source = readFileSync(new URL('voice.js', import.meta.url), 'utf8');
test('voice checks include calls and stage rooms, isolate errors and verify removal', async () => {
  const checks = [],
    removed = [];
  const ctx = vm.createContext({
    opSessionAllowed: async (id, voice) => {
      assert.equal(voice, true);
      checks.push(id);
      return id === 1n;
    },
  });
  vm.runInContext(source, ctx);
  const kit = {
    listServers: () => [{ regionId: 'a' }, { regionId: 'b' }],
    listRooms: async (s) =>
      s.regionId === 'a'
        ? { status: 'error' }
        : { status: 'ok', rooms: [{ name: 'dm_channel_2' }, { name: 'stage' }] },
    listParticipants: async () => ({
      status: 'ok',
      participants: ['user_1_allowed', 'user_2_restricted', 'relay', 'user_bad'].map((identity) => ({
        identity,
      })),
    }),
    getParticipantIdentity: (id, connection) => 'user_' + id + '_' + connection,
    removeParticipant: async (target) => removed.push(target),
    getParticipant: async (target) => ({
      status: 'ok',
      participant: target.roomName === 'stage' ? {} : null,
    }),
  };
  const result = await ctx.opVoiceSweep(kit);
  assert.deepEqual(checks.sort(), [1n, 2n]);
  assert.deepEqual(
    removed.map((x) => [x.roomName, x.identity]),
    [
      ['dm_channel_2', 'user_2_restricted'],
      ['stage', 'user_2_restricted'],
    ],
  );
  assert.equal(result.failed, 2);
  assert.equal(result.removed, 1);
});
