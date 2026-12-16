// SPDX-License-Identifier: AGPL-3.0-or-later
// Check LiveKit itself, including sessions that predate a worker restart.
// A policy outage ends media only. It must not be interpreted as a ban.
async function opVoiceSweep(kit) {
  const decisions = new Map();
  let failed = 0,
    removed = 0;
  for (const server of kit.listServers()) {
    const rooms = await kit.listRooms(server);
    if (rooms.status !== 'ok') {
      failed++;
      continue;
    }
    for (const { name: roomName } of rooms.rooms) {
      const params = { ...server, roomName };
      const people = await kit.listParticipants(params);
      if (people.status !== 'ok') {
        failed++;
        continue;
      }
      const queue = people.participants.slice();
      async function worker() {
        while (queue.length) {
          const { identity } = queue.pop();
          const matched = /^user_([1-9][0-9]{0,19})_(.+)$/.exec(identity);
          if (!matched) continue;
          const id = BigInt(matched[1]);
          if (kit.getParticipantIdentity(id, matched[2]) !== identity) continue;
          try {
            if (!decisions.has(id)) decisions.set(id, opSessionAllowed(id, true));
            if (await decisions.get(id)) continue;
            const target = { ...params, identity };
            await kit.removeParticipant(target);
            // The upstream removal routine logs some errors without throwing.
            const result = await kit.getParticipant(target);
            if (result.status !== 'ok' || result.participant !== null) failed++;
            else removed++;
          } catch {
            failed++;
          }
        }
      }
      await Promise.all(Array.from({ length: Math.min(queue.length, 8) }, worker));
    }
  }
  return { failed, removed };
}
async function opVoiceWatch() {
  try {
    const kit = getLiveKitServiceInstance();
    if (kit) {
      const result = await opVoiceSweep(kit);
      if (result.failed) getLogger().warn(result, 'OpenPak voice policy check incomplete');
      else if (result.removed) getLogger().info(result, 'OpenPak voice access ended');
    }
  } catch {
    getLogger().warn('OpenPak voice policy check unavailable');
  }
  setTimeout(opVoiceWatch, 5000).unref();
}
