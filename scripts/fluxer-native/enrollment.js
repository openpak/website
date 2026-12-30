// SPDX-License-Identifier: AGPL-3.0-or-later
async function opJoin(service, sub, handle) {
  if (opState.erasing?.[sub]) throw Error("erasure pending");
  if (!/^[A-Za-z0-9_-]{43}$/.test(sub) || typeof handle !== 'string' || !handle.trim())
    throw Error('invalid identity');
  const config = await service.requireReadyConfig();
  const guild = await service.singleCommunityService.getStockCommunityId();
  const identity = await service.instanceConfigRepository.getAccountIdentity();
  if (
    !guild ||
    config.providerId !== opIssuer ||
    !config.autoProvision ||
    identity.mode !== AccountIdentityModes.USERNAME ||
    config.allowedEmailDomains.length
  )
    throw Error('unsupported configuration');
  const cache = createRequestCache();
  const mapped = await service.ssoIdentityRepository.findUserId(config.providerId, sub);
  let user;
  if (mapped) user = await service.apiContext.services.users.findUniqueAssert(mapped);
  else {
    const resolved = await service.resolveUserFromClaims(
      {
        sub,
        preferredUsername: handle,
        name: null,
        email: null,
        emailVerified: false,
        groups: null,
        groupsOverage: false,
      },
      config,
      cache,
      '127.0.0.1',
      true,
    );
    if (resolved.secondFactorRequired) throw Error('interactive sign-in required');
    user = resolved.user;
  }
  if (!canJoinSingleCommunity(user) || (await opSubject(user.id)) !== sub) throw Error('inactive identity');
  if (!(await service.guildRepository.getMember(guild, user.id))) {
    const prior = opState.enrolled?.[sub];
    if (mapped && !(prior?.denied && prior.restore && prior.id === String(mapped)))
      throw Error('existing nonmember');
    if (await service.guildRepository.getBan(guild, user.id)) throw Error('banned');
    if (
      (await service.singleCommunityService.joinStockCommunity(user.id, cache)) !== guild ||
      !(await service.guildRepository.getMember(guild, user.id))
    )
      throw Error('join failed');
  }
  return user.id;
}
