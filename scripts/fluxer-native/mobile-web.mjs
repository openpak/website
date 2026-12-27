// SPDX-License-Identifier: AGPL-3.0-or-later
// Inputs come from the digest-pinned Fluxer image. Re-key the immutable
// chunks and regenerate their integrity references, including the offline shell.
import {installPublisher, checkPublisher} from './publisher.mjs';
import assert from 'node:assert/strict';
import {createHash} from 'node:crypto';
import {readFileSync, writeFileSync, mkdirSync} from 'node:fs';
import {brotliCompressSync, brotliDecompressSync} from 'node:zlib';

const [, , source, output] = process.argv;
const read = name => readFileSync(source + '/' + name, 'utf8');
const sha = data => createHash('sha256').update(data).digest('hex');
const sri = data => 'sha384-' + createHash('sha384').update(data).digest('base64');
const once = (text, before, after) => {
  assert.equal(text.split(before).length, 2, 'Unexpected reference for ' + before);
  return text.replace(before, () => after);
};
mkdirSync(output + '/assets', {recursive:true});
function emit(name, data) {
  const compressed = brotliCompressSync(data);
  assert.equal(brotliDecompressSync(compressed).toString(), data);
  writeFileSync(output + '/' + name, data);
  writeFileSync(output + '/' + name + '.br', compressed);
}

let map = read('module-map.json');
function chunk(name, transform) {
  const original = read(name);
  const updated = transform(original);
  const next = 'assets/' + sha(updated).slice(0,16) + '.js';
  assert.equal(JSON.parse(map).assets[name], sha(original));
  map = once(map.replaceAll(name, next), sha(original), sha(updated));
  assert.equal(JSON.parse(map).assets[next], sha(updated));
  emit(next, updated);
  return text => once(once(text, name, next), sri(original), sri(updated));
}

// Only change the two default entry routes. Account handoff, query strings,
// fragments and all explicit destinations keep their original routing.
const updates = '/channels/1582520607717720065/1582536474367098880';
const rootFile = 'assets/895300cfbb81b3ca.js';
assert.equal(JSON.parse(map).assets[rootFile], '53d1dd68be45a79feecfcad143493289bc44ba8677a894df607368ff8984f7a2');
const updateRoot = chunk(rootFile, text => once(text,
  'let h=(0,l.fS)(()=>new d.r(null===(0,s.B)()?r.B.LOGIN:(0,i.G)()))',
  `let h=(0,l.fS)(({url})=>new d.r(url.search||url.hash?` +
  `(null===(0,s.B)()?r.B.LOGIN:(0,i.G)()):` +
  `(null===(0,s.B)()?r.B.LOGIN+"?redirect_to=${encodeURIComponent(updates)}":"${updates}")))`));
const updateLoader = chunk('assets/819364c4ce267eae.js', text =>
  once(text, 'fluxer://auth/sso/callback', 'org.openpak.community://auth/sso/callback'));
const publisher = installPublisher({chunk, once, output, sha, sri, updates,
  asset: process.argv[4] ?? 'pakka.png'});
const updateShell = chunk('assets/481deb3d19c9d672.js', text => publisher.update(updateRoot(updateLoader(text))));
for (const name of ['index.html', 'auth-index.html', 'sw.js']) {
  const page = publisher.update(updateShell(updateRoot(read(name))));
  emit(name, name === 'sw.js' ? publisher.precache(page) : page);
}
emit('module-map.json', map);
console.log('PASS Updates launch, Community callback, loader, shell integrity and Brotli variants');

// Exercise the actual emitted router with the pinned module's dependencies
// reduced to the route registry, initialization hook and login state.
const checkedMap = JSON.parse(map);
const root = checkedMap.modules['fluxer_app/src/app/router/routes/RootRoutes.tsx'];
const bundled = readFileSync(output + '/' + root.files[0], 'utf8');
assert.equal(sha(bundled), checkedMap.assets[root.files[0]]);
const chunks = [];
const {runInNewContext} = await import('node:vm');
runInNewContext(bundled, {rspackChunkfluxer_app: chunks}, {timeout: 2000});
const routes = new Map();
let signedIn = false;
const deps = {
  738089: {B:{APP:'/app', LOGIN:'/login'}},
  724117: {fS: handler => handler},
  942911: {B: () => signedIn ? {} : null},
  379789: {G: () => '/channels/@me'},
  976788: {un: route => routes.set(route.path, route)},
  685882: {r: class Redirect { constructor(to) { this.to = to; } }},
};
const load = id => deps[id] ?? {};
load.d = () => {};
chunks[0][1][root.id]({}, {}, load);
for (const path of ['/', '/app']) {
  const enter = suffix => routes.get(path).onEnter({url:new URL(path + suffix, 'https://community.openpak.org')}).to;
  signedIn = false;
  assert.equal(enter(''), '/login?redirect_to=' + encodeURIComponent(updates));
  assert.equal(enter('?handoff=1'), '/login');
  signedIn = true;
  assert.equal(enter(''), updates);
  assert.equal(enter('#fragment'), '/channels/@me');
  assert.equal(enter('?account=1'), '/channels/@me');
}
console.log('PASS signed-in launch, OpenPak redirect and existing query and fragment routing');

checkPublisher(checkedMap, output, publisher.avatar);
