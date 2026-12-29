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

// The website includes this field only for a consented, one-use UserInfo
// response. Never use a URL, a directory entry or an ID token as the image.
function opAvatarClaim(config, idTokenSub, userInfo) {
  if (config.providerId !== 'https://openpak.org' ||
      config.issuerForVerification !== 'https://openpak.org' ||
      config.userInfoUrl !== 'https://openpak.org/oidc/userinfo' ||
      !idTokenSub || userInfo?.sub !== idTokenSub) return null;
  return opPng(userInfo.openpak_avatar_png);
}

function opPng(image) {
  const prefix = 'data:image/png;base64,';
  if (typeof image !== 'string' || image.length > prefix.length + 409600 ||
      !image.startsWith(prefix + 'iVBORw0KGgo')) return null;
  const data = image.slice(prefix.length);
  return Buffer.from(data, 'base64').toString('base64') === data ? image : null;
}

async function opImportAvatar(service, user, claims, config, mirror = false) {
  const avatar = claims.openpakAvatar;
  if (!avatar || user.isBot || (!mirror && user.avatarHash) || config.providerId !== 'https://openpak.org') return;
  try {
    async function emptyProfile() {
      const owner = await service.ssoIdentityRepository.findUserId(config.providerId, claims.sub);
      if (owner !== user.id) return;
      const current = await service.apiContext.services.users.findUniqueAssert(owner);
      if (mirror && (current.avatarHash !== user.avatarHash || !await opSessionAllowed(owner))) return;
      if (current.id === owner && !current.isBot && (mirror || !current.avatarHash)) return current;
    }
    const current = await emptyProfile();
    if (!current) return;
    const result = await service.userUpdateDeps.openpakAccount().update({
      user: current, data: {avatar}, openpakEmptyProfile: emptyProfile,
    });
    return result.user.avatarHash;
  } catch {
    // Never log provider data, identity or image bytes. Login remains usable.
    getLogger().warn('OpenPak avatar import unavailable');
  }
}

import {createHash as opPictureHash} from 'node:crypto';

async function opPresetPicture(id) {
  const sub = await opSubject(id);
  if (!sub || !await opSessionAllowed(id)) throw Error('Profile unavailable');
  const reply = await opRPC('/picture', {actor:sub, action:'preset'});
  const picture = reply.sub === sub && opPng(reply.openpak_avatar_png);
  if (!picture) throw Error('Preset unavailable');
  return picture;
}

async function opSavePicture(id, avatar) {
  const sub = await opSubject(id);
  if (!sub || !await opSessionAllowed(id)) throw Error('Profile unavailable');
  if (avatar !== null && (typeof avatar !== 'string' || avatar.length > 5592432 ||
      !/^data:image\/(png|jpeg);base64,/.test(avatar))) throw Error('Invalid picture');
  const reply = await opRPC('/set-picture', {actor:sub, action:avatar ?? 'reset'});
  if (!reply.saved) throw Error('Picture not saved');
}

// Sample a bounded rotating batch after each directory refresh. Record
// only the source digest and the resulting Fluxer asset hash.
async function opSyncPictures(service, ids, joined = new Set(), recent = []) {
  if (!ids.size) return;
  // A new directory snapshot may be reordered or missing the previous member.
  // Resume by subject, never by position or by a cached authorization decision.
  const members = [...ids].sort(([a],[b]) => a < b ? -1 : a > b ? 1 : 0);
  const after = opState.pictureAfter;
  let offset = typeof after === 'string' ? members.findIndex(([sub]) => sub > after) : 0;
  if (offset < 0) offset = 0;
  // Visit one regular member first so even slow first imports cannot
  // starve the rotation. Priority visits never advance its saved position.
  const priority = [...joined].filter(sub => ids.has(sub)).slice(0, 8);
  // Fill spare priority slots from incomplete imports, including enrollment
  // interrupted by a restart. Rotate independently past persistent failures.
  const retryAfter = opState.pictureRetryAfter;
  const retryStart = typeof retryAfter === 'string' ? members.findIndex(([sub]) => sub > retryAfter) : 0;
  let retryLast = retryAfter;
  for (let i = 0; i < members.length && priority.length < 8; i++) {
    const [sub, id] = members[(Math.max(0, retryStart) + i) % members.length];
    const entry = opState.enrolled?.[sub];
    if (!entry || entry.denied || entry.id !== String(id) || (entry.pictureDigest && entry.pictureHash)) continue;
    if (sub !== members[offset][0] && !priority.includes(sub)) priority.push(sub);
  }
  // Recent edits follow first imports and never move either saved cursor.
  const retries = new Set(priority.filter(sub => !joined.has(sub)));
  if (Array.isArray(recent)) {
    for (const sub of recent.slice(0, 20)) {
      if (ids.has(sub) && !priority.includes(sub)) priority.push(sub);
    }
  }
  const seen = new Set();
  let last = after;
  const done = [];
  const deadline = Date.now() + 15000;
  while (seen.size < Math.min(128, members.length) && Date.now() < deadline) {
    const urgent = seen.size > 0 && priority.length > 0;
    const sub = urgent ? priority.shift() : members[offset++ % members.length][0];
    if (!urgent) last = sub;
    else if (retries.has(sub)) retryLast = sub;
    if (seen.has(sub)) continue;
    seen.add(sub);
    const id = ids.get(sub);
    const entry = opState.enrolled?.[sub];
    if (!entry || entry.denied || entry.id !== String(id)) continue;
    try {
      const user = await service.apiContext.services.users.findUniqueAssert(id);
      if (user.isBot) continue;
      const picture = await opRPC('/picture', {actor: sub});
      const avatar = picture.sub === sub && opPng(picture.openpak_avatar_png);
      if (!avatar) continue;
      const digest = opPictureHash('sha256').update(avatar).digest('hex');
      if (entry.pictureDigest === digest && entry.pictureHash === user.avatarHash) continue;
      const hash = await opImportAvatar(service, user, {sub, openpakAvatar:avatar}, {providerId:opIssuer}, true);
      if (hash) done.push({entry, digest, hash});
    } catch {
      // Retry on a subsequent pass without blocking sign-in or enrollment.
    }
  }
  if (done.length || last !== after || retryLast !== retryAfter) await opRun(async () => {
    opState.pictureAfter = last;
    if (retryLast !== retryAfter) opState.pictureRetryAfter = retryLast;
    for (const {entry,digest,hash} of done) {
      entry.pictureDigest = digest;
      entry.pictureHash = hash;
    }
    await opSave();
  });
}

// Hold the per-member queue through asset finalization and propagation.
// Directory and authorization operations use their own independent queue.
const opPictureWrites = new Map();
async function opPictureWrite(id, operation) {
  const prior = opPictureWrites.get(id);
  const next = Promise.resolve(prior).catch(() => {}).then(operation);
  opPictureWrites.set(id, next);
  try {
    return await next;
  } finally {
    if (opPictureWrites.get(id) === next) opPictureWrites.delete(id);
  }
}
