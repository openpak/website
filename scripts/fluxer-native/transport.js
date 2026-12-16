// SPDX-License-Identifier: AGPL-3.0-or-later
// Loaded into the pinned Fluxer API build. Only server-owned paths are used.
import { request as opRequest } from 'node:http';
import { readFile as opRead, writeFile as opWrite, rename as opRename } from 'node:fs/promises';
const opIssuer = 'https://openpak.org';
async function opSubject(id) {
  const linked = (await ssoIdentityRepository.listForUser(id)).filter((x) => x.provider_id === opIssuer);
  return linked.length === 1 ? linked[0].subject : null;
}
function opRPC(path, data = {}, media) {
  return new Promise((resolve, reject) => {
    const req = opRequest(
      {
        socketPath: opSock,
        path,
        method: 'POST',
        agent: false,
        headers: media ? {
          'Content-Type': 'application/octet-stream',
          'Content-Length': media.length,
          'X-OpenPak-Command': Buffer.from(JSON.stringify(data)).toString('base64'),
        } : undefined,
        signal: AbortSignal.timeout(path === '/directory' ? 95000 : path.startsWith('/verse') ? 85000 : path === '/game' ? 14000 : 8000),
      },
      (res) => {
        if (res.statusCode !== 200) {
          res.resume();
          reject(Error('directory refused'));
          return;
        }
        const preview = path === '/verse-preview' && res.headers['x-openpak-preview'];
        const chunks = [];
        let size = 0;
        res.on('data', (part) => {
          size += part.length;
          if (size > (preview && res.headers['content-type'] === 'video/mp4' ? 16777216 : 8388608)) res.destroy(Error('response too large'));
          else chunks.push(part);
        });
        res.on('error', reject);
        res.on('end', () => {
          try {
            const bytes = Buffer.concat(chunks);
            if (preview) {
              resolve({value:Buffer.from(preview,'base64').toString('utf8'), bytes, mime:res.headers['content-type']});
            } else {
              resolve(JSON.parse(bytes.toString()));
            }
          } catch {
            reject(Error('invalid response'));
          }
        });
      },
    );
    req.on('error', reject);
    req.end(media ?? JSON.stringify(data));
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
