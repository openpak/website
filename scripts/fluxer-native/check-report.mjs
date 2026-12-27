// SPDX-License-Identifier: AGPL-3.0-or-later
// Run the generated context selection through the real repository read paths.
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import vm from 'node:vm';

const api = readFileSync(process.argv[2], 'utf8');
const calls = [...api.matchAll(/this\.gatherMessageContext\(channelId, messageId, author, authChannel[^\n]*\),/g)];
assert.equal(calls.length, 1);
const start = api.indexOf('async gatherMessageContext(');
const end = api.indexOf('const contextAuthor =', start);
assert(start > 0 && end > start);
const service = vm.runInNewContext(`({
  read(channel, channelId, messageId, author, authChannel) {
    return ${calls[0][0].slice(0, -1)};
  },
  ${api.slice(start, end)}
    return allMessages;
  }
})`, {MESSAGE_CONTEXT_WINDOW: 25});
service.filterReportableContextMessages = rows => rows;
for (const guildId of [null, undefined, 77n]) {
  const reads = [];
  service.channelRepository = {messages: {
    async listMessages(channelId, before) {
      assert.equal(channelId, 42n);
      reads.push(before);
      return [before ? 10n : 12n];
    },
    async getMessage(channelId, id) {
      assert.equal(channelId, 42n);
      assert.equal(id, 11n);
      return id;
    },
  }};
  const result = await service.read({guildId}, 42n, 11n, {}, {});
  assert.deepEqual([...result], guildId ? [10n, 11n, 12n] : [11n]);
  assert.deepEqual(reads, guildId ? [11n, undefined] : []);
}
console.log('PASS DM reports read only the selected message');
