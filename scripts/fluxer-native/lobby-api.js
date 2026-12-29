// SPDX-License-Identifier: AGPL-3.0-or-later
export async function opLobbyRequest(ctx) {
  ctx.header('Cache-Control', 'private, no-store');
  const user = ctx.get('user'), session = ctx.get('authSession');
  if (!user || !session || session.userId !== user.id || session.isExpiredSsoSession() ||
      !await opSessionAllowed(user.id)) return ctx.body(null,403);
  try {
    const sso = ctx.get('ssoService'), users = ctx.get('userRepository');
    const guild = await sso.singleCommunityService.getStockCommunityId();
    if (!guild || !await sso.guildRepository.getMember(guild,user.id)) return ctx.body(null,403);
    const actor = await opSubject(user.id);
    const data = await opRPC('/lobbies',{actor});
    const names = new Map();
    async function visible(sub) {
      const entry = opState.enrolled?.[sub];
      if (!entry || entry.denied) return;
      const id = BigInt(entry.id);
      if (id === user.id || await opSubject(id) !== sub ||
          await users.getRelationship(user.id,id,RelationshipTypes.BLOCKED) ||
          await users.getRelationship(id,user.id,RelationshipTypes.BLOCKED)) return;
      const peer = await users.findUnique(id);
      if (peer && !isSignInRefused(peer)) return peer.username;
    }
    const rooms = [];
    for (const {title,players,capacity,private:restricted,friends} of data.rooms) {
      const handles = [];
      for (const sub of new Set(friends)) {
        if (!names.has(sub)) names.set(sub, await visible(sub));
        if (names.get(sub)) handles.push(names.get(sub));
      }
      rooms.push({title,players,capacity,private:restricted,friends:handles});
    }
    const {checked,online,responding,total} = data;
    return ctx.json({checked,online,responding,total,rooms});
  } catch {
    return ctx.body(null,503);
  }
}
