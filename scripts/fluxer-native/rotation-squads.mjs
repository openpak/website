// SPDX-License-Identifier: AGPL-3.0-or-later
import {randomUUID as opSquadUUID} from 'node:crypto';

// Resolve time and mode from Pakka's public schedule, never from a player.
function rotation(schedule, id, now) {
  const checked = Date.parse(schedule?.checked);
  if (schedule?.complete !== true || !Array.isArray(schedule.events) ||
      !(checked <= now + 60000 && checked > now - 15 * 60000)) return null;
  const matches = schedule.events.filter(e => e?.id === id);
  if (matches.length !== 1) return null;
  const event = matches[0];
  const start = Date.parse(event.start), end = Date.parse(event.end);
  if (event.game !== 'Splatoon 3' || event.title !== 'Stage rotation' ||
      id !== 's3/' + start / 1000 || start % 7200000 !== 0 ||
      end !== start + 7200000 || end <= now || typeof event.detail !== 'string') return null;
  const modes = [];
  for (const [mode, label] of [['regular', 'Regular Battle'], ['open', 'Anarchy (Open)']]) {
    const lines = event.detail.split('\n').filter(line => line.startsWith(label + ' · '));
    if (lines.length === 1) modes.push(mode);
  }
  return {start, end, modes};
}

// One owner per process. Serialize decisions for a slot across asynchronous
// policy checks. Callers supply the authenticated user and trusted schedule.
export function rotationSquads({schedule, eligible, blocked, clock = Date.now}) {
  const slots = new Map(), pending = new Map();
  let queued = 0;
  async function policy(check, ...ids) {
    const verdict = await check(...ids);
    if (typeof verdict !== 'boolean') throw Error('Missing squad policy decision');
    return verdict;
  }
  async function apply(actor, request, context) {
    const {slot, action, room, mode, capacity} = request;
    const rooms = slots.get(slot)?.rooms ?? [];
    const current = rooms.find(r => r.members.includes(actor));
    if (action === 'leave') {
      if (current && current.id === room) {
        if (current.members[0] === actor) rooms.splice(rooms.indexOf(current), 1);
        else current.members.splice(current.members.indexOf(actor), 1);
      }
      return {status:204};
    }
    const source = await schedule();
    const event = rotation(source, slot, clock());
    if (!event) return {status:410};
    const checks = new Map();
    function allowed(id) {
      if (!checks.has(id)) checks.set(id, policy(eligible, id, context));
      return checks.get(id);
    }
    if (!await allowed(actor)) return {status:403};
    const visible = [];
    // Rebuild on every access. Revoked hosts close their room. A block
    // between members closes the squad without exposing who blocked whom.
    const valid = [];
    for (const r of rooms) {
      if (!event.modes.includes(r.mode) || !await allowed(r.members[0])) continue;
      const members = [];
      let conflict = false, hidden = false;
      for (const member of r.members) {
        if (!await allowed(member)) continue;
        for (const other of members) {
          if (await policy(blocked, member, other, context)) conflict = true;
        }
        if (!r.members.includes(actor) && await policy(blocked, actor, member, context)) hidden = true;
        members.push(member);
      }
      if (conflict) continue;
      const updated = {...r, members};
      valid.push(updated);
      if (!hidden) visible.push(updated);
    }
    if (!rotation(source, slot, clock())) return {status:410};
    slots.set(slot, {end:event.end, rooms:valid});
    const mine = valid.find(r => r.members.includes(actor));
    const selected = visible.find(r => r.id === room);
    if (action === 'create') {
      if (!event.modes.includes(mode) || !Number.isInteger(capacity) ||
          capacity < 2 || capacity > 4) return {status:400};
      if (mine && (mine.members[0] !== actor || mine.mode !== mode ||
          mine.capacity !== capacity)) return {status:409};
      if (!mine) {
        if (valid.length >= 32) return {status:429};
        const created = {id:opSquadUUID(), members:[actor], capacity, mode};
        valid.push(created);
        visible.push(created);
      }
    } else if (action === 'join') {
      if (!selected) return {status:404};
      if (!mine && selected.members.length < selected.capacity) selected.members.push(actor);
      else if (mine !== selected) return {status:409};
    } else if (action !== 'list') return {status:400};
    return {status:200, ...event, rooms:visible.map(r => ({
      id:r.id, host:r.members[0], mode:r.mode, capacity:r.capacity, count:r.members.length,
      ...(r.members.includes(actor) ? {members:[...r.members]} : {}),
    }))};
  }
  return async (actor, request, context) => {
    const slot = request?.slot;
    if (typeof slot !== 'string' || !/^s3\/[1-9][0-9]{9}$/.test(slot)) return {status:400};
    if (typeof actor !== 'string' || !actor) return {status:403};
    if (queued >= 64) return {status:429};
    queued++;
    for (const [id, state] of slots) if (state.end <= clock()) slots.delete(id);
    const task = (pending.get(slot) ?? Promise.resolve()).then(() => apply(actor, request, context))
      .catch(() => ({status:503}));
    pending.set(slot, task);
    try { return await task; }
    finally { queued--; if (pending.get(slot) === task) pending.delete(slot); }
  };
}
