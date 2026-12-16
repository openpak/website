// SPDX-License-Identifier: AGPL-3.0-or-later
// Run the actual generated token and webhook methods against fixed room data.
import { readFileSync } from 'node:fs';
import vm from 'node:vm';
import assert from 'node:assert/strict';
const src = readFileSync(process.argv[2], 'utf8');
const env = vm.createContext({
  opCredentialAllowed: async (id, voice) => !voice || id !== 2n,
  MissingPermissionsError: class extends Error {},
  ChannelTypes: { GUILD_STAGE_VOICE: 13 },
  guildHasStageChannels: () => true,
  isStageRelayMetadata: () => false,
  parseParticipantMetadataWithRaw: () => ({ context: { userId: 2n } }),
});
function method(name) {
  const start = src.indexOf('  async ' + name + '(');
  assert(start >= 0);
  const end = src.indexOf('\n  }', start);
  assert(end > start);
  return vm.runInContext('({' + src.slice(start, end + 4) + '})', env)[name];
}
await assert.rejects(method('getVoiceToken')({ userId: 2n, p2p: true }), env.MissingPermissionsError);
const fake = {
  channelRepository: { channelData: { findUnique: async () => ({ type: 13, guildId: 1n }) } },
  guildRepository: { findUnique: async () => ({}) },
  userRepository: { listUsers: async () => [{ id: 2n }] },
  stageRoomAssigner: {},
};
const [listener] = await method('getStageListenerTokens').call(fake, {
  guildId: 1n,
  channelId: 3n,
  requests: [{ userId: 2n, connectionId: 'test' }],
});
assert.equal(listener.error, 'token_failed');
let removed = 0;
await method('handleParticipantJoined').call(
  {
    locateJoinedParticipant: async () => ['test'],
    removeJoinedParticipant: async (located) => {
      assert.equal(located[0], 'test');
      removed++;
    },
  },
  { event: 'participant_joined', participant: { metadata: 'test' } },
);
assert.equal(removed, 1);
console.log('Restricted voice, listener and pre-issued token checks passed');
