// SPDX-License-Identifier: AGPL-3.0-or-later
import {test} from 'node:test';
import assert from 'node:assert/strict';
import {rotationSquads} from './rotation-squads.mjs';

const slot = 's3/1798524000', start = '2026-12-29T06:00:00Z', end = '2026-12-29T08:00:00Z';
const create = {slot, action:'create', capacity:2, mode:'open'};
const list = {slot, action:'list'};
function fixture() {
  const state = {
    now:Date.parse(start), denied:new Set(), blocks:new Set(),
    feed:{checked:start, complete:true, events:[{id:slot, start, end, game:'Splatoon 3',
      title:'Stage rotation', detail:'Regular Battle · Turf War\nAnarchy (Open) · Rainmaker\nX Battle · Clams'}]},
  };
  state.call = rotationSquads({
    clock:() => state.now, schedule:async () => state.feed,
    eligible:async id => {
      await new Promise(resolve => setImmediate(resolve));
      return !state.denied.has(id);
    },
    blocked:async (a,b) => state.blocks.has(a+b) || state.blocks.has(b+a),
  });
  return state;
}
async function host(f) {
  const reply = await f.call('a', create);
  assert.equal(reply.status, 200);
  return {...list, action:'join', room:reply.rooms[0].id};
}

test('one place left, retries, roster visibility and no identity injection', async () => {
  const f = fixture(), join = await host(f);
  assert.equal((await host(f)).room, join.room);
  const responses = await Promise.all(['b','c'].map(id => f.call(id, {...join, actor:'z', capacity:4})));
  assert.deepEqual(responses.map(r => r.status), [200,409]);
  responses[0].rooms[0].members.push('d');
  assert.deepEqual((await f.call('b',join)).rooms[0].members, ['a','b']);
  const stranger = (await f.call('c',list)).rooms[0];
  assert.equal(stranger.count, 2);
  assert.equal(stranger.members, undefined);
  assert.equal((await f.call('b',create)).status,409);
});
test('leave frees a place, old leave cannot close a new room, host can leave offline', async () => {
  const f = fixture(), join = await host(f), leave = {...join, action:'leave'};
  await f.call('b',join);
  await f.call('b',leave);
  assert.equal((await f.call('c',join)).status,200);
  const feed = f.feed;
  f.feed = null;
  assert.equal((await f.call('a',leave)).status,204);
  f.feed = feed;
  const newer = await host(f);
  await f.call('a',leave);
  assert.notEqual(newer.room,join.room);
  assert.equal((await f.call('c',join)).status,404);
  assert.equal((await f.call('c',newer)).status,200);
});
test('access changes and blocks hide rooms and invalidate membership', async () => {
  const f = fixture(), join = await host(f);
  f.blocks.add('ab');
  assert.deepEqual((await f.call('b',list)).rooms,[]);
  assert.equal((await f.call('b',join)).status,404);
  await f.call('c',join);
  f.denied.add('c');
  assert.equal((await f.call('c',list)).status,403);
  assert.equal((await f.call('a',list)).rooms[0].count,1);
  await f.call('d',join);
  f.blocks.add('da');
  assert.deepEqual((await f.call('a',list)).rooms,[]);
  await host(f);
  f.denied.add('a');
  assert.deepEqual((await f.call('e',list)).rooms,[]);
});
test('stale, duplicate, malformed and unsupported schedule entries fail closed', async () => {
  const f = fixture();
  for (const change of [{mode:'series'}, {mode:'x'}, {capacity:1}, {capacity:5}, {capacity:2.5}])
    assert.equal((await f.call('a',{...create,...change})).status,400);
  f.feed.complete = false;
  assert.equal((await f.call('a',create)).status,410);
  f.feed.complete = true;
  f.feed.events.push(f.feed.events[0]);
  assert.equal((await f.call('a',create)).status,410);
  f.feed.events.pop();
  f.now += 1800000;
  assert.equal((await f.call('a',create)).status,410);
  f.feed.checked = new Date(f.now).toISOString();
  f.feed.events[0].end = 'invalid';
  assert.equal((await f.call('a',create)).status,410);
});
test('slot expires during asynchronous access checks', async () => {
  const f = fixture(), join = await host(f);
  f.now = Date.parse(end)-1;
  f.feed.checked = new Date(f.now).toISOString();
  const joining = f.call('b',join);
  await new Promise(resolve => setImmediate(resolve));
  f.now++;
  assert.equal((await joining).status,410);
  assert.equal((await f.call('a',list)).status,410);
});
test('policy outage cannot reveal or destroy a squad, queue recovers', async () => {
  const f = fixture();
  let verdict = false;
  const call = rotationSquads({schedule:async()=>f.feed, clock:()=>f.now,
    eligible:async()=>true, blocked:async()=>verdict});
  const room = (await call('a',create)).rooms[0].id;
  verdict = undefined;
  assert.deepEqual(await call('b',list),{status:503});
  verdict = false;
  assert.equal((await call('b',list)).rooms[0].id,room);
  assert.equal((await call(null,list)).status,403);
});
