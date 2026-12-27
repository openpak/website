// SPDX-License-Identifier: AGPL-3.0-or-later
// Private fixture for a disposable, network-isolated container only.
import {createServer} from 'node:http';
import {createHash} from 'node:crypto';
import {networkInterfaces} from 'node:os';
import {chmodSync,rmSync,existsSync} from 'node:fs';
import assert from 'node:assert/strict';

assert(Object.values(networkInterfaces()).flat().every(i => i.internal));
const path = '/run/fluxer/test-directory.sock';
assert.equal(process.env.FLUXER_NATIVE_SOCKET, path);
assert.equal(process.env.FLUXER_NATIVE_STATE, '/run/fluxer/test-enrollment.json');
rmSync(path, {force:true});
const member = {sub:createHash('sha256').update('isolated-openpak-member-fixture').digest('base64url'), handle:'OpenPakTestTwo', ref:'fixture'};
createServer(async (req,res) => {
  let body = '';
  for await (const part of req) body += part;
  const q = JSON.parse(body);
  res.setHeader('content-type','application/json');
  const denied = existsSync('/run/fluxer/test-denied');
  if (req.url === '/directory')
    return res.end(JSON.stringify({members:denied ? [] : [member],edges:[]}));
  if (req.url === '/access' && q.actor === member.sub && q.peer === member.ref)
    return res.end(JSON.stringify({value:denied ? 'deny' : 'allow'}));
  if (!denied && req.url === '/relationship' && q.actor === member.sub && q.action === 'member')
    return res.end(JSON.stringify({value:member.handle}));
  res.writeHead(403).end();
}).listen(path, () => chmodSync(path, 0o600));
