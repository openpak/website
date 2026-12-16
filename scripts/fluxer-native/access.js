// SPDX-License-Identifier: AGPL-3.0-or-later
async function opSessionAllowed(id, voice = false) {
  try {
    const sub = await opSubject(id);
    if (!sub) return true;
    if (!opState) await opRun(opLoad);
    const entry = opState.enrolled?.[sub];
    if (!entry) throw Error('directory not ready');
    if (entry.denied || entry.id !== String(id)) return false;
    const { value } = await opRPC('/access', { actor: sub, peer: entry.ref });
    if (!['allow', 'chat', 'deny'].includes(value)) throw Error('unknown policy');
    return value === 'allow' || (!voice && value === 'chat');
  } catch {
    // Voice must stop on uncertainty. For HTTP authentication, distinguish
    // policy service failure from an invalid token without granting access.
    if (!voice) throw new ServiceUnavailableError();
    return false;
  }
}

async function opRemember(m, id) {
  const key = String(id);
  if (!m.ref || !m.sub) throw Error('missing access reference');
  opState.enrolled ??= {};
  const prior = opState.enrolled[m.sub];
  if (prior && prior.id !== key) throw Error('identity changed');
  if (prior && !prior.denied) return;
  opState.enrolled[m.sub] = { id: key, ref: m.ref };
  await opSave();
}

async function opSuspend(service, sub, entry) {
  const { value } = await opRPC('/access', { actor: sub, peer: entry.ref }).catch(() => ({
    value: 'unavailable',
  }));
  return opRun(() => opApplyPolicy(service, sub, entry, value));
}
async function opApplyPolicy(service, sub, entry, value) {
  if (value === 'allow' || value === 'chat') return;

  const id = await service.ssoIdentityRepository.findUserId(opIssuer, sub);
  if (!id || entry.id !== String(id) || (await opSubject(id)) !== sub) throw Error('identity changed');
  if (value !== 'deny') {
    // Drop live connections on an inconclusive recheck. Keep membership,
    // push settings, credentials and friendships unchanged.
    await service.apiContext.services.gateway.terminateAllSessionsForUser({ userId: id });
    throw Error('policy unavailable');
  }
  const guildId = await service.singleCommunityService.getStockCommunityId();
  if (!guildId) throw Error('community unavailable');
  const present = await service.guildRepository.getMember(guildId, id);
  if (!entry.denied) {
    entry.denied = true;
    entry.restore = !!present;
    await opSave();
  }
  if (!entry.revoked || present) {
    const services = service.apiContext.services;
    await revokeAllAuthSessions(services, id);
    await services.gateway.terminateAllSessionsForUser({ userId: id });
    if (present) await service.guildMemberService.removeMemberAsSystem({ targetId: id, guildId });
    entry.revoked = true;
    await opSave();
  }
}
