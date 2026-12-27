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

const callback = api.match(/var SSO_MOBILE_CALLBACK_URI = "[^"]+";/g);
assert.equal(callback?.length, 1);
const mobileEnd = api.indexOf('function coerceEmailVerified(', end);
assert(mobileEnd > end);
ctx.InputValidationError = {fromCode: () => Error('invalid callback')};
ctx.ValidationErrorCodes = {INVALID_URL_FORMAT: 'invalid'};
vm.runInContext(callback[0] + '\n' + api.slice(end, mobileEnd), ctx);
const web = 'https://community.openpak.org/auth/sso/callback';
assert.equal(ctx.isMobileSsoRedirectUri(web, web), false);
assert.equal(ctx.isMobileSsoRedirectUri('org.openpak.community://auth/sso/callback', web), true);
for (const other of ['fluxer://auth/sso/callback', 'org.openpak.community://auth/sso/callback/extra']) {
  assert.throws(() => ctx.isMobileSsoRedirectUri(other, web), /invalid callback/);
}
console.log('PASS dedicated Community mobile callback');
