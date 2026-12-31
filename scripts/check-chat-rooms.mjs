// SPDX-License-Identifier: AGPL-3.0-or-later
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
const read = path => readFileSync(new URL(path,import.meta.url),'utf8');
const page = read('../cmd/website/chat-lite/chat.js');
const alerts = read('./fluxer-native/switch-alerts.js');
assert.equal(page.match(/var guild = '(\d+)'/)[1],alerts.match(/const opChatGuild = (\d+)n/)[1]);
const rooms = text => [...text.matchAll(/\d+/g)].map(m=>m[0]).sort();
const visible = rooms(page.match(/var rooms = \[([^\]]+)\]/)[1]);
assert.ok(visible.length);
assert.deepEqual(rooms(alerts.match(/const opChatRooms = new Set\(\[([^\]]+)\]/)[1]),visible);
console.log('PASS Switch HOME channel allowlist matches Chat');
