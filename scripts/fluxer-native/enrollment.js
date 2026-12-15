// SPDX-License-Identifier: AGPL-3.0-or-later
async function opJoin(service, sub, handle) {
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
// Inputs are resolved native IDs from an authenticated, eligible pair of subjects.
// Do not use staff force-accept: it also deletes blocks.
async function opAccepted(svc, a, b, userCacheService, requestCache) {
  if (a === b) throw Error('self');
  const { BLOCKED, FRIEND, INCOMING_REQUEST, OUTGOING_REQUEST } = RelationshipTypes;
  const read = (x, y, t) => svc.userRepository.getRelationship(x, y, t);
  const [ab, ba, af, bf] = await Promise.all([
    read(a, b, BLOCKED),
    read(b, a, BLOCKED),
    read(a, b, FRIEND),
    read(b, a, FRIEND),
  ]);
  if (ab || ba) return 'blocked';
  if (af && bf) return 'unchanged';
  if (af || bf) throw Error('asymmetric relationship');
  await svc.loadFriendRequestUsers(a, b);
  await svc.validateRelationshipCounts({ userId: a, targetId: b });
  const deletes = [
    [a, b],
    [b, a],
  ].flatMap(([source_user_id, target_user_id]) =>
    [INCOMING_REQUEST, OUTGOING_REQUEST].map((type) => ({ source_user_id, target_user_id, type })),
  );
  const [left, right] = await svc.upsertMutualFriendship(a, b, deletes);
  for (const [userId, relationship] of [
    [a, left],
    [b, right],
  ]) {
    await svc.dispatchRelationshipCreate({ userId, relationship, userCacheService, requestCache });
  }
  return 'created';
}
