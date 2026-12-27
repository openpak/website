// SPDX-License-Identifier: AGPL-3.0-or-later
import { Readable as opReadable } from 'node:stream';

// Keep the public issuer and signature checks with no outbound network access.
async function opProvider({ url, method, headers, body }) {
  const path = new Map([
    ['GET https://openpak.org/oidc/jwks', '/oidc/jwks'],
    ['GET https://openpak.org/oidc/userinfo', '/oidc/userinfo'],
    ['POST https://openpak.org/oidc/token', '/oidc/token'],
  ]).get(method + ' ' + url);
  if (!path) throw Error('Unsupported OpenPak provider endpoint');
  return new Promise((resolve, reject) => {
    const req = opRequest({
      socketPath: opSock, path, method, headers, agent: false,
      signal: AbortSignal.timeout(15000),
    }, res => resolve({
      status: res.statusCode,
      headers: new Headers(res.headers),
      stream: opReadable.toWeb(res),
    }));
    req.on('error', reject);
    req.end(body?.toString());
  });
}
