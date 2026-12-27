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
