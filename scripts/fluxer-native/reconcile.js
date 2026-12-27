// SPDX-License-Identifier: AGPL-3.0-or-later
async function opSync(service) {
  if (!opSock || !opFile) return;
  const snap = await opRPC('/directory');
  if (!Array.isArray(snap.members) || !Array.isArray(snap.edges)) throw Error('invalid directory');
  await opRun(opLoad);
  const ids = new Map();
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
  getLogger().info({ members: ids.size, failed }, 'OpenPak member directory checked');
}
let opStarted = false;
function opStart(sso) {
  if (opStarted || !opSock || !opFile) return;
  opStarted = true;
  async function tick() {
    try {
      await opSync(sso);
    } catch {
      getLogger().warn('OpenPak native directory unavailable');
    }
    setTimeout(tick, 60000).unref();
  }
  void tick();
}
