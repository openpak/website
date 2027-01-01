// SPDX-License-Identifier: AGPL-3.0-or-later
// Exercise the generated middleware with synthetic credentials and repositories.
import { readFileSync } from 'node:fs';
import vm from 'node:vm';
import assert from 'node:assert/strict';
const entry = readFileSync(process.argv[2], 'utf8');
const importLine = entry.split('\n').find((line) => line.includes('getAuthSessionByToken,'));
assert(importLine, 'missing chunk-SDOHEAL7 import line');
const imported = new Set(importLine.match(/\bop[A-Z][A-Za-z0-9_]*\b/g) ?? []);
const routeMatches = [...entry.matchAll(/app\.(?:get|post|put|patch|delete)\(\s*"[^"]*\/openpak\/[^"]*"[\s\S]*?\);/g)];
assert(routeMatches.length > 0, 'missing injected OpenPak routes');
for (const [block] of routeMatches) {
  for (const handler of block.match(/\bop[A-Z][A-Za-z0-9_]*\b/g) ?? []) {
    assert(imported.has(handler), `injected handler ${handler} missing from AppEntrypoint import`);
  }
}
for (const required of ['opStart', 'opCredentialAllowed']) {
  assert(imported.has(required), `${required} missing from AppEntrypoint import`);
}
const start = entry.indexOf('async function authenticateAttachmentMediaToken(ctx)');
const end = entry.indexOf('// src/api/middleware/NetworkBlockExemptionMiddleware.ts', start);
assert(start >= 0 && end > start);
const middleware = entry.slice(start, end);
for (const type of ['attachment_media', 'bearer', 'admin_api_key']) {
  for (const allow of [false, true]) {
    const user = { id: 42n };
    const users = {
      findUnique: async (id) => (id === user.id ? user : null),
      getAuthSessionByToken: async () => ({ userId: user.id, isExpiredSsoSession: () => false }),
    };
    const services = {
      apiContext: { services: { users } },
      oauth2TokenRepository: { getAccessToken: async () => ({ userId: user.id, applicationId: 1 }) },
      adminApiKeyService: { validateApiKey: async () => ({ createdById: user.id }) },
    };
    const ctx = {
      req: {
        path: '/admin/test',
        method: 'GET',
        header: () => (type === 'attachment_media' ? null : 'test'),
        query: () => 'test',
      },
      get: (key) => services[key],
      set: (key, value) => {
        ctx[key] = value;
      },
    };
    let assigned,
      checks = 0;
    const env = vm.createContext({
      Buffer,
      createMiddleware24: (fn) => fn,
      stripApiPrefix: (x) => x,
      SKIP_PATHS: new Set(),
      parseAuthHeader: (token) => (token ? { token, type } : null),
      isOperatorRequest: () => false,
      getApplicationRepository: () => ({ getApplication: async () => ({}) }),
      isAttachmentMediaRequest: () => true,
      openAttachmentMediaToken: () => ({ s: 'AA', u: '42', f: [] }),
      isSignInRefused: () => false,
      recordRefusedCredential: () => {},
      setUserInContext: (_, u) => {
        assigned = u;
      },
      opCredentialAllowed: async (id) => {
        checks++;
        assert.equal(id, user.id);
        return allow;
      },
    });
    vm.runInContext(middleware, env);
    await env.UserMiddleware(ctx, async () => {});
    assert.equal(checks, 1);
    assert.equal(assigned, allow ? user : undefined);
    assert.equal(ctx.authTokenType, allow ? type : undefined);
  }
  console.log(type, 'allow and deny passed');
}
