// SPDX-License-Identifier: AGPL-3.0-or-later
import { test } from 'node:test';
import { readFileSync } from 'node:fs';
import vm from 'node:vm';
import assert from 'node:assert/strict';

const source = readFileSync(new URL('./config.js', import.meta.url), 'utf8');
const env = { FLUXER_NATIVE_SOCKET: '/private/bridge.sock', FLUXER_NATIVE_STATE: '/private/state' };
const missing = () => { throw Object.assign(Error(), { code: 'ENOENT' }); };

function config(read, settings = {}) {
  return vm.runInNewContext(source.replace(/^import .*$/m, '') + '\n[opSock,opFile].join("|")',
    { opReadConfig: read, process: { env: settings } });
}

test('supervised API launch reads mounted settings even with filtered environment', () => {
  assert.equal(config(missing), '|');
  assert.equal(config(missing, env), '/private/bridge.sock|/private/state');
  assert.equal(config((path) => {
    assert.equal(path, '/etc/fluxer/openpak-native.json');
    return JSON.stringify(env);
  }, { FLUXER_NATIVE_STATE: '/wrong' }), '/private/bridge.sock|/private/state');
});

test('reject unreadable, malformed, partial and conflicting settings', () => {
  assert.throws(() => config(() => { throw Error('read error'); }, env));
  for (const raw of ['{', '{}', 'null', '[]', JSON.stringify({ ...env, FLUXER_NATIVE_SOCKET: '/private/state.next' })])
    assert.throws(() => config(() => raw, env));
  assert.throws(() => config(missing, { FLUXER_NATIVE_STATE: '/wrong' }));
});
