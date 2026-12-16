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
      if (!outgoing || !incoming || blocked || reverse || settings?.status !== 'online') return false;
      // The persisted preference stays online during automatic idle. Check
      // the gateway's effective status before and after the OpenPak read.
      const gateway = ctx.get('apiContext').services.gateway;
      let timeout;
      try {
        const active = await Promise.race([
          gateway.call('presence.openpak_game_card', {user_id: target.id.toString()}),
          new Promise(resolve => {timeout = setTimeout(resolve, 750);}),
        ]);
        return active?.allowed === true;
      } finally {
        clearTimeout(timeout);
      }
    }
    if (!await allowed()) return profile;
    const [actor,peer] = await Promise.all([opSubject(viewer),opSubject(target.id)]);
    if (!actor || !peer || actor === peer) return profile;
    const {value} = await opRPC('/friend-profile',{actor,peer});
    if (typeof value !== 'string' || !value || value.length > 800 || !await allowed()) return profile;
    const original = profile.bio ?? '';
    let bio = original;
    let count = 0;
    const lines = value.split('\n');
    const live = /^(Playing now|Connected|In lobby) · /.test(lines[0]);
    for (const line of lines.slice(0,live ? 6 : 5)) {
      if (!line || /[\x00-\x1f`@<>]/.test(line)) break;
      const heading = live && count === 0 ? '**OpenPak**' :
        count === (live ? 1 : 0) ? '**Recently played · OpenPak**' : '';
      const next = bio + (bio ? heading ? '\n\n' : '\n' : '') + (heading ? heading + '\n' : '') + line;
      if (next.length > MAX_BIO_LENGTH) break;
      bio = next;
      count++;
    }
    return count ? {...profile,bio} : profile;
  } catch {
    return profile;
  }
}
