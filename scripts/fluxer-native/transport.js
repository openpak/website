// SPDX-License-Identifier: AGPL-3.0-or-later
// Loaded into the pinned Fluxer API build. Only server-owned paths are used.
import { request as opRequest } from 'node:http';
import { readFile as opRead, writeFile as opWrite, rename as opRename } from 'node:fs/promises';
const opIssuer = 'https://openpak.org';
const opSock = process.env.FLUXER_NATIVE_SOCKET;
const opFile = process.env.FLUXER_NATIVE_STATE;
async function opSubject(id) {
  const linked = (await ssoIdentityRepository.listForUser(id)).filter((x) => x.provider_id === opIssuer);
  return linked.length === 1 ? linked[0].subject : null;
}
function opRPC(path, data = {}) {
  return new Promise((resolve, reject) => {
    const req = opRequest(
      {
        socketPath: opSock,
        path,
        method: 'POST',
        agent: false,
        signal: AbortSignal.timeout(path === '/directory' ? 95000 : 8000),
      },
      (res) => {
        if (res.statusCode !== 200) {
          res.resume();
          reject(Error('directory refused'));
          return;
        }
        const chunks = [];
        let size = 0;
        res.on('data', (part) => {
          size += part.length;
          if (size > 8388608) res.destroy(Error('response too large'));
          else chunks.push(part);
        });
        res.on('error', reject);
        res.on('end', () => {
          try {
            resolve(JSON.parse(Buffer.concat(chunks).toString()));
          } catch {
            reject(Error('invalid response'));
          }
        });
      },
    );
    req.on('error', reject);
    req.end(JSON.stringify(data));
  });
}
async function opRelation(actor, peer, action) {
  return (await opRPC('/relationship', { actor, peer, action })).value;
}
let opState,
  opJobs = Promise.resolve();
function opRun(task) {
  const result = opJobs.then(task);
  opJobs = result.catch(() => {});
  return result;
}
async function opLoad() {
  if (opState) return;
  try {
    const v = JSON.parse(await opRead(opFile, 'utf8'));
    if (v.version !== 1 || !v.managed || typeof v.managed !== 'object') throw Error('invalid state');
    opState = v;
  } catch (e) {
    if (e.code !== 'ENOENT') throw e;
    opState = { version: 1, managed: {} };
  }
}
async function opSave() {
  await opWrite(opFile + '.next', JSON.stringify(opState), { mode: 0o600, flush: true });
  await opRename(opFile + '.next', opFile);
}
const opKey = (a, b) => [a, b].sort().join(':');
async function opChange(userId, targetId, action) {
  if (!opSock || !opFile) return;
  const [a, b] = await Promise.all([opSubject(userId), opSubject(targetId)]);
  if (!a || !b) return;
  try {
    await opRun(async () => {
      await opLoad();
      if ((await opRelation(a, b, action)) !== 'ok') throw Error('refused');
      const key = opKey(a, b);
      opState.managed[key] = { from: a, to: b };
      await opSave();
    });
  } catch {
    throw new FriendRequestBlockedError();
  }
}
