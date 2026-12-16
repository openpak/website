// SPDX-License-Identifier: AGPL-3.0-or-later
// A per-reader HTTP projection. Do not mutate the profile, guild member,
// request cache or gateway payload. The owner must always edit the real bio.
async function opFriendProfile(ctx, viewer, target, profile, restricted) {
  if (!ctx || opSettings.FLUXER_FRIEND_PROFILES !== true || !opSock || !opFile) return profile;
  ctx.header('Cache-Control', 'private, no-store');
  if (restricted || !target || !profile || target.isBot || target.id === viewer ||
      ctx.get('authTokenType') !== 'session' || ctx.get('authSession')?.userId !== viewer ||
      ctx.get('user')?.id !== viewer || ctx.get('user').isBot) return profile;
  try {
    if (isInteractionTierEnforced() && !canReachOthers(target)) return profile;
    const repo = getUserRepository();
    async function allowed() {
      const [outgoing,incoming,blocked,reverse,settings] = await Promise.all([
        repo.getRelationship(viewer,target.id,RelationshipTypes.FRIEND),
        repo.getRelationship(target.id,viewer,RelationshipTypes.FRIEND),
        repo.getRelationship(viewer,target.id,RelationshipTypes.BLOCKED),
        repo.getRelationship(target.id,viewer,RelationshipTypes.BLOCKED),
        repo.findSettings(target.id),
      ]);
      return outgoing && incoming && !blocked && !reverse && settings?.status === 'online';
    }
    if (!await allowed()) return profile;
    const [actor,peer] = await Promise.all([opSubject(viewer),opSubject(target.id)]);
    if (!actor || !peer || actor === peer) return profile;
    const {value} = await opRPC('/friend-profile',{actor,peer});
    if (typeof value !== 'string' || !value || value.length > 800 || !await allowed()) return profile;
    const original = profile.bio ?? '';
    let bio = original + (original ? '\n\n' : '') + '**Recently played · OpenPak**';
    let count = 0;
    for (const line of value.split('\n').slice(0,5)) {
      if (!line || /[\x00-\x1f`@<>]/.test(line) || bio.length + line.length + 1 > MAX_BIO_LENGTH) break;
      bio += '\n' + line;
      count++;
    }
    return count ? {...profile,bio} : profile;
  } catch {
    return profile;
  }
}
