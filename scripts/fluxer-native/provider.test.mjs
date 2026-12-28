import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { createServer } from 'node:http';
import { once } from 'node:events';

test('only canonical OpenPak exchanges reach the private socket', async t => {
  const dir = mkdtempSync(tmpdir() + '/oidc-');
  const sock = dir + '/test.sock';
  const calls = [];
  const server = createServer(async (req, res) => {
    let body = '';
    for await (const part of req) body += part;
    calls.push([req.method, req.url, body, req.headers.authorization]);
    res.writeHead(401, {'content-type': 'application/json'});
    res.end('{}');
  });
  t.after(() => { server.close(); rmSync(dir, {recursive: true, force: true}); });
  server.listen(sock);
  await once(server, 'listening');
  const source = readFileSync(new URL('./provider.js', import.meta.url), 'utf8');
  const { opProvider } = await import('data:text/javascript,' + encodeURIComponent(
    source + '\nimport {request as opRequest} from "node:http"; const opSock = ' +
    JSON.stringify(sock) + '; export {opProvider};'));
  const base = 'https://openpak.org/oidc/';
  for (const url of [base+'token', base+'jwks?', base+'userinfo#', 'https://example.org/oidc/jwks']) {
    await assert.rejects(opProvider({url,method:'GET'}), /Unsupported/);
  }
  for (const name of ['token', 'jwks', 'userinfo']) {
    const method = name === 'token' ? 'POST' : 'GET';
    const body = method === 'POST' ? new URLSearchParams({code:'test'}) : undefined;
    const result = await opProvider({url:base+name, method, body, headers:{Authorization:'test'}});
    assert.equal(result.status, 401);
    assert.equal(result.headers.get('content-type'), 'application/json');
    assert.equal(await new Response(result.stream).text(), '{}');
    assert.deepEqual(calls.shift(), [method, '/oidc/'+name, body?.toString() ?? '', 'test']);
  }
  assert.equal(calls.length, 0);
});

test('only verified OpenPak UserInfo can populate an empty profile', async () => {
  const source = readFileSync(new URL('./provider.js', import.meta.url), 'utf8');
  const {opAvatarClaim, opImportAvatar} = await import('data:text/javascript,' + encodeURIComponent(
    source + '\nconst getLogger=()=>({warn(){}}); export {opAvatarClaim,opImportAvatar};'));
  const config = {providerId:'https://openpak.org',issuerForVerification:'https://openpak.org',
    userInfoUrl:'https://openpak.org/oidc/userinfo'};
  const avatar = 'data:image/png;base64,iVBORw0KGgo=';
  const info = {sub:'a',openpak_avatar_png:avatar};
  assert.equal(opAvatarClaim(config, 'a', info), avatar);
  for (const key of Object.keys(config)) {
    assert.equal(opAvatarClaim({...config,[key]:'https://other.invalid'}, 'a', info), null);
  }
  for (const sub of [null,undefined,'','b']) assert.equal(opAvatarClaim(config,sub,info),null);
  for (const value of [undefined,42,'https://other.invalid',avatar+'!',avatar+'A'.repeat(409600)]) {
    assert.equal(opAvatarClaim(config,'a',{sub:'a',openpak_avatar_png:value}),null);
  }
  const user = {id:123n};
  const claims = {sub:'a',openpakAvatar:avatar};
  let current = user, owner = user.id, calls = 0;
  const service = {
    ssoIdentityRepository:{findUserId:async()=>owner},
    apiContext:{services:{users:{findUniqueAssert:async()=>current}}},
    userUpdateDeps:{openpakAccount:()=>({update:async()=>{calls++;throw Error('upload failed');}})},
  };
  const run = () => opImportAvatar(service,user,claims,config);
  current = {...user,avatarHash:'already set'};
  await run();
  current = {...user,isBot:true};
  await run();
  current = user;
  owner = 456n;
  await run();
  assert.equal(calls,0);
  owner = user.id;
  await run();
  assert.equal(calls,1);
});
