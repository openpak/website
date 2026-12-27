// SPDX-License-Identifier: AGPL-3.0-or-later
// Check the actual generated server function without opening a network session.
import { readFileSync } from 'node:fs';
import { createHash, timingSafeEqual } from 'node:crypto';
import assert from 'node:assert/strict';
import vm from 'node:vm';

const api = readFileSync(process.argv[2], 'utf8');
const start = api.indexOf('function hashClientBinding(');
const end = api.indexOf('function isMobileSsoRedirectUri(', start);
assert(start > 0 && end > start);
const flags = api.match(/var (?:MOBILE_REQUIRES_CLIENT_BINDING|MOBILE_REQUIRES_SSO_SECOND_FACTOR|SSO_MOBILE_STATE_PREFIX) = [^;]+;/g);
assert.equal(flags?.length, 3);
const ctx = vm.createContext({ createHash7: createHash, timingSafeEqual3: timingSafeEqual, Buffer });
vm.runInContext(flags.join('\n') + '\n' + api.slice(start, end), ctx);
assert.equal(ctx.MOBILE_REQUIRES_SSO_SECOND_FACTOR, true);
const binding = 'synthetic-app-binding';
const hash = ctx.hashClientBinding(binding);
for (const state of [ctx.SSO_MOBILE_STATE_PREFIX + 'test', 'web-test']) {
  assert.equal(ctx.isClientBindingValid(state, hash, binding), true);
  assert.equal(ctx.isClientBindingValid(state, hash, undefined), false);
  assert.equal(ctx.isClientBindingValid(state, hash, 'other'), false);
}
console.log('PASS client binding required on mobile and web');
