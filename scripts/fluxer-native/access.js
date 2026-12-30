// SPDX-License-Identifier: AGPL-3.0-or-later
async function opSessionAllowed(id) {
  try {
    const sub = await opSubject(id);
    if (!sub) return false;
    await opRun(opLoad);
    const entry = opState.enrolled?.[sub];
    if (!entry || entry.denied || entry.id !== String(id)) return false;
    return (await opRPC('/access', { actor: sub, peer: entry.ref })).value === 'allow';
  } catch {
    return false;
  }
}

async function opRemember(m, id) {
  const key = String(id);
  if (!m.ref || !m.sub) throw Error('missing access reference');
  opState.enrolled ??= {};
  const prior = opState.enrolled[m.sub];
  if (opState.erasing?.[m.sub]) throw Error("erasure pending");
  if (prior && prior.id !== key) throw Error('identity changed');
  if (prior && !prior.denied) return false;
  // Missing flags on legacy enrollments mean the greeting is already complete.
  const next = { id: key, ref: m.ref };
  if (!prior || prior.welcome === true) next.welcome = true;
  opState.enrolled[m.sub] = next;
  try {
    await opSave();
  } catch (error) {
    if (prior) opState.enrolled[m.sub] = prior;
    else delete opState.enrolled[m.sub];
    throw error;
  }
  return true;
}

async function opSuspend(service, sub, entry) {
  const { value } = await opRPC('/access', { actor: sub, peer: entry.ref });
  if (value === 'allow' || value === 'excluded') return;
  if (value !== 'deny') throw Error('unknown policy');
  const id = await service.ssoIdentityRepository.findUserId(opIssuer, sub);
  if (!id || entry.id !== String(id) || (await opSubject(id)) !== sub) throw Error('identity changed');
  // Session and push cleanup must not depend on guild availability.
  const disconnect = async () => {
    const services = service.apiContext.services;
    try {
      await revokeAllAuthSessions(services, id);
    } finally {
      await services.gateway.terminateAllSessionsForUser({ userId: id });
    }
  };
  if (!entry.revoked) await disconnect();
  const guildId = await service.singleCommunityService.getStockCommunityId();
  if (!guildId) throw Error('community unavailable');
  const present = await service.guildRepository.getMember(guildId, id);
  if (!entry.denied) {
    for (const [digest,record] of Object.entries(opState.homeAlerts ?? {})) {
      if (record.sub === sub) {
        delete opState.homeAlerts[digest];
        opSwitchHeads.delete(record.grant);
      }
    }
    entry.denied = true;
    entry.restore = !!present;
    await opSave();
  }
  if (!entry.revoked || present) {
    if (entry.revoked) await disconnect();
    if (present) await service.guildMemberService.removeMemberAsSystem({ targetId: id, guildId });
    entry.revoked = true;
    await opSave();
  }
}

export async function opWelcome(ctx) {
  ctx.header('Cache-Control', 'private, no-store');
  const user = ctx.get('user');
  const session = ctx.get('authSession');
  if (!user || !session || session.userId !== user.id || session.isExpiredSsoSession())
    return ctx.body(null, 403);
  const input = await ctx.req.json().catch(() => null);
  if (!input || Object.keys(input).length !== 1 || !['read', 'dismiss'].includes(input.action))
    return ctx.body(null, 400);
  const sub = await opSubject(user.id);
  if (!sub || !await opSessionAllowed(user.id)) return ctx.body(null, 403);
  return opRun(async () => {
    await opLoad();
    const entry = opState.enrolled?.[sub];
    if (!entry || entry.denied || entry.id !== String(user.id)) return ctx.body(null, 403);
    if (input.action === 'dismiss' && entry.welcome === true) {
      delete entry.welcome;
      try {
        await opSave();
      } catch {
        entry.welcome = true;
        return ctx.body(null, 503);
      }
    }
    return ctx.json({ welcome: entry.welcome === true });
  });
}
