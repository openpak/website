// SPDX-License-Identifier: AGPL-3.0-or-later
async function opPair(svc, ids, from, to) {
  const a = ids.get(from),
    b = ids.get(to);
  if (!a || !b || a === b) return;
  const key = opKey(from, to);
  const managed = !!opState.managed[key];
  const R = RelationshipTypes;
  const read = (x, y, t) => svc.userRepository.getRelationship(x, y, t);
  const [ab, ba, af, bf, ao, bi, bo, ai] = await Promise.all([
    read(a, b, R.BLOCKED),
    read(b, a, R.BLOCKED),
    read(a, b, R.FRIEND),
    read(b, a, R.FRIEND),
    read(a, b, R.OUTGOING_REQUEST),
    read(b, a, R.INCOMING_REQUEST),
    read(b, a, R.OUTGOING_REQUEST),
    read(a, b, R.INCOMING_REQUEST),
  ]);
  if (ab || ba) return;
  if (!!af !== !!bf || !!ao !== !!bi || !!ai !== !!bo) throw Error('asymmetric local state');
  const local = af ? 'friend' : ao ? 'outgoing' : ai ? 'incoming' : 'none';
  const remote = await opRelation(from, to, 'state');
  if (!['friend', 'outgoing', 'incoming', 'none', 'blocked'].includes(remote)) throw Error('unknown state');
  if (local !== 'none' && (local === remote || !managed)) return;
  if (local !== 'none' && remote !== 'friend') {
    if (af) await svc.endFriendship(a, b);
    else await svc.deleteFriendRequest(ao ? a : b, ao ? b : a);
    await svc.dispatchRelationshipRemove({ userId: a, targetId: String(b) });
    await svc.dispatchRelationshipRemove({ userId: b, targetId: String(a) });
  }
  if (remote === 'none' || remote === 'blocked') {
    if (managed) {
      delete opState.managed[key];
      await opSave();
    }
    return;
  }
  const cache = getUserCacheService(),
    requestCache = createRequestCache();
  if (!managed) {
    opState.managed[key] = { from, to };
    await opSave();
  }
  if (remote === 'friend') {
    await opAccepted(svc, a, b, cache, requestCache);
  } else {
    const outgoing = remote === 'outgoing';
    await svc.sendFriendRequest({
      userId: outgoing ? a : b,
      targetId: outgoing ? b : a,
      userCacheService: cache,
      requestCache,
      fromSnapshot: true,
    });
  }
}
async function opSync(service, svc) {
  if (!opSock || !opFile) return;
  await opRun(opLoad);
  const snap = await opRPC('/directory').catch(() => null);
  if (!Array.isArray(snap?.members) || !Array.isArray(snap?.edges)) {
    // Even when a friend lookup breaks a full snapshot, check enrolled users
    // independently. Never infer removals from the failure.
    const pending = Object.entries(opState.enrolled ?? {});
    let failed = 0;
    async function recheck() {
      while (pending.length) {
        const [sub, entry] = pending.pop();
        try {
          await opSuspend(service, sub, entry);
        } catch {
          failed++;
        }
      }
    }
    await Promise.all(Array.from({ length: Math.min(8, pending.length) }, recheck));
    getLogger().warn({ failed }, 'OpenPak native directory unavailable');
    return;
  }
  const ids = new Map(),
    edges = new Map();
  let failed = 0;
  const current = new Set(snap.members.map((m) => m.sub));
  for (const [sub, entry] of Object.entries(opState.enrolled ?? {})) {
    if (current.has(sub)) continue;
    try {
      await opSuspend(service, sub, entry);
    } catch {
      failed++;
    }
  }
  for (const m of snap.members) {
    try {
      if ((await opRelation(m.sub, '', 'member')) !== m.handle) throw Error('eligibility changed');
      const id = await opJoin(service, m.sub, m.handle);
      await opRun(() => opRemember(m, id));
      ids.set(m.sub, id);
    } catch {
      failed++;
    }
  }
  for (const edge of snap.edges) edges.set(opKey(edge.from, edge.to), edge);
  for (const [k, v] of Object.entries(opState.managed)) if (!edges.has(k)) edges.set(k, v);
  for (const { from, to } of edges.values()) {
    try {
      await opRun(() => opPair(svc, ids, from, to));
    } catch {
      failed++;
    }
  }
  opCurrentMembers=ids;
  getLogger().info({ members: ids.size, pairs: edges.size, failed }, 'OpenPak native directory checked');
}
// Use the last successful directory, never IDs obtained from a hint.
// The normal worker remains responsible for enrollment, bans and recovery.
let opCurrentMembers=new Map();
async function opFriendChanges(svc) {
  const batch=await opRPC('/friend-changes');
  if (batch?.ready!==true) return false;
  if (!Array.isArray(batch.pairs) || batch.pairs.length>64) throw Error('invalid friend hints');
  let failed=0;
  for (const {from,to} of batch.pairs) {
    try {
      await opRun(async()=>{
        const ids=opCurrentMembers;
        const a=ids.get(from),b=ids.get(to);
        if (!a || !b || a===b) return;
        for (const [sub,id] of [[from,a],[to,b]]) {
          const record=opState.enrolled?.[sub];
          if (!record || record.denied || record.id!==String(id) || await opSubject(id)!==sub) return;
        }
        await opPair(svc,ids,from,to);
      });
    } catch { failed++; }
  }
  if (batch.pairs.length) getLogger().info({pairs:batch.pairs.length,failed},'OpenPak friend changes checked');
  return true;
}
async function opFriendWatch(svc) {
  let healthy=false;
  async function poll() {
    let delay=3000;
    try {
      const ready=await opFriendChanges(svc);
      if (ready && !healthy) getLogger().info('OpenPak friend changes ready');
      healthy=ready;
    } catch {
      if (healthy) getLogger().warn('OpenPak friend changes unavailable');
      healthy=false;
      delay=15000;
    }
    setTimeout(poll,delay).unref();
  }
  await poll();
}
let opStarted = false;
function opStart(sso, svc, messages) {
  if (opStarted || !opSock || !opFile) return;
  opStarted = true;
  async function tick() {
    try {
      await opSync(sso, svc);
    } catch {
      getLogger().warn('OpenPak native directory unavailable');
    }
    setTimeout(tick, 60000).unref();
  }
  if (opSettings.FLUXER_CALENDAR_BOT) void opCalendarWatch(sso, messages);
  void opVoiceWatch();
  void opRoleWatch(sso);
  void opFriendWatch(svc);
  void tick();
}
