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
  const image = userInfo.openpak_avatar_png;
  const prefix = 'data:image/png;base64,';
  if (typeof image !== 'string' || image.length > prefix.length + 409600 ||
      !image.startsWith(prefix + 'iVBORw0KGgo')) return null;
  const data = image.slice(prefix.length);
  return Buffer.from(data, 'base64').toString('base64') === data ? image : null;
}

async function opImportAvatar(service, user, claims, config) {
  const avatar = claims.openpakAvatar;
  if (!avatar || user.isBot || user.avatarHash || config.providerId !== 'https://openpak.org') return;
  try {
    async function emptyProfile() {
      const owner = await service.ssoIdentityRepository.findUserId(config.providerId, claims.sub);
      if (owner !== user.id) return;
      const current = await service.apiContext.services.users.findUniqueAssert(owner);
      if (current.id === owner && !current.isBot && !current.avatarHash) return current;
    }
    const current = await emptyProfile();
    if (!current) return;
    await service.userUpdateDeps.openpakAccount().update({
      user: current, data: {avatar}, openpakEmptyProfile: emptyProfile,
    });
  } catch {
    // Never log provider data, identity or image bytes. Login remains usable.
    getLogger().warn('OpenPak avatar import unavailable');
  }
}
