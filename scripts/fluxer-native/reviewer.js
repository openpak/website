// SPDX-License-Identifier: AGPL-3.0-or-later
import { createServer as opReviewerServer } from 'node:http';
import { lstatSync as opStat } from 'node:fs';

async function opMayReview(services, sub, config) {
  const sso = services.ssoService;
  const guildId = await sso.singleCommunityService.getStockCommunityId();
  const userId = await sso.ssoIdentityRepository.findUserId(opIssuer, sub);
  if (!guildId || !userId || await opSubject(userId) !== sub || !await opSessionAllowed(userId)) return false;
  const member = await sso.guildRepository.getMember(guildId, userId);
  if (!member || member.isTemporary || member.communicationDisabledUntil > new Date()) return false;
  let staff = false;
  for (const id of config.roles) {
    const roleId = BigInt(id);
    if (roleId === guildId || !member.roleIds.has(roleId)) continue;
    const role = await sso.guildRepository.getRole(roleId, guildId);
    if (role?.id === roleId && role.guildId === guildId) staff = true;
  }
  if (!staff) return false;
  for (const id of [config.logs, config.moderation]) {
    const channelId = BigInt(id);
    const channel = await services.channelRepository.channelData.findUnique(channelId);
    if (!channel || channel.guildId !== guildId || channel.type !== 0) return false;
    const everyone = channel.permissionOverwrites.get(guildId);
    if (!everyone || !(everyone.deny & Permissions.VIEW_CHANNEL) || (everyone.allow & Permissions.VIEW_CHANNEL)) return false;
    const personal = channel.permissionOverwrites.get(userId);
    for (const permission of [Permissions.VIEW_CHANNEL, Permissions.READ_MESSAGE_HISTORY, Permissions.MANAGE_CHANNELS]) {
      if (personal && (personal.deny & permission)) return false;
      if (await services.gatewayService.checkPermission({guildId, userId, channelId, permission}) !== true) return false;
    }
  }
  return true;
}

function opStartReviewers() {
  const config = JSON.parse(opReadConfig('/etc/fluxer/openpak-native.json', 'utf8')).reviewers;
  if (!config) return;
  const dir = '/run/openpak-review';
  const info = opStat(dir);
  if (!info.isDirectory() || info.uid !== process.getuid() || (info.mode & 0o777) !== 0o700 ||
      !Array.isArray(config.roles) || !config.roles.length || config.roles.length > 10 ||
      config.logs === config.moderation ||
      ![...config.roles, config.logs, config.moderation].every(id => typeof id === 'string' && /^[1-9][0-9]{0,19}$/.test(id)))
    throw Error('Invalid reviewer configuration');
  const server = opReviewerServer({maxHeaderSize: 1024, requestTimeout: 3000}, async (req, res) => {
    res.setHeader('Cache-Control', 'no-store');
    res.statusCode = 403;
    try {
      if (req.method !== 'POST' || req.url !== '/review' || req.headers['content-length'] !== '43') return;
      let sub = '';
      for await (const chunk of req) sub += chunk;
      if (!/^[A-Za-z0-9_-]{43}$/.test(sub)) return;
      const ctx = createApiContext({requestId: crypto6.randomUUID(), clientIp: '127.0.0.1',
        userAgent: null, locale: null, blockedNetworkSignIn: null});
      const services = new RequestServices(ctx, null, createRequestCache());
      if (await opMayReview(services, sub, config)) res.statusCode = 204;
    } catch { res.statusCode = 503; }
    finally { res.end(); }
  });
  server.on('error', () => getLogger().warn('Reviewer socket unavailable'));
  server.listen(dir + '/review.sock');
}
