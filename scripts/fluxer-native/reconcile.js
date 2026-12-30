// SPDX-License-Identifier: AGPL-3.0-or-later
let opCompanionEnabled = false;
async function opSync(service) {
  if (!opSock || !opFile) return;
  const snap = await opRPC('/directory');
  if (!Array.isArray(snap.members) || !Array.isArray(snap.edges)) throw Error('invalid directory');
  opCompanionEnabled = snap.companionAlerts === true;
  await opRun(opLoad);
  const ids = new Map();
  const joined = new Set();
  let failed = 0;
  const current = new Set(snap.members.map((m) => m.sub));
  for (const [sub, entry] of Object.entries(opState.enrolled ?? {})) {
    if (current.has(sub)) continue;
    try {
      await opRun(() => opSuspend(service, sub, entry));
    } catch {
      failed++;
    }
  }
  // Finish removals first. Do not make a new player wait for thousands of
  // routine membership checks. Snapshot the order before opRemember mutates it.
  const pending = [], existing = [];
  for (const m of snap.members) {
    const prior = opState.enrolled?.[m.sub];
    if (!prior || prior.denied) pending.push(m);
    else existing.push(m);
  }
  for (const m of pending.concat(existing)) {
    try {
      if ((await opRelation(m.sub, '', 'member')) !== m.handle) throw Error('eligibility changed');
      const id = await opJoin(service, m.sub, m.handle);
      if (await opRun(() => opRemember(m, id))) joined.add(m.sub);
      ids.set(m.sub, id);
    } catch {
      failed++;
    }
  }
  getLogger().info({ members: ids.size, failed }, 'OpenPak member directory checked');
  await opSyncPictures(service, ids, joined, snap.recentPictures);
}
let opStarted = false;
export function opStart() {
  if (opStarted || !opSock || !opFile) return;
  opStarted = true;
  opStartReviewers();
  opStartErasure();
  opStartSwitchAlerts();
  opStartCommunityIngress();
  async function tick() {
    try {
      // Never retain an interactive request or its cache between directory passes.
      const context = createApiContext({
        requestId: crypto6.randomUUID(), clientIp: '127.0.0.1',
        userAgent: null, locale: null, blockedNetworkSignIn: null,
      });
      const services = new RequestServices(context, null, createRequestCache());
      await opSync(services.ssoService);
    } catch {
      getLogger().warn('OpenPak native directory unavailable');
    }
    setTimeout(tick, 60000).unref();
  }
  void tick();
}
