// SPDX-License-Identifier: AGPL-3.0-or-later
import assert from 'node:assert/strict';
import {createHash} from 'node:crypto';
import {readFileSync, readdirSync, writeFileSync, unlinkSync} from 'node:fs';
import {brotliCompressSync, constants} from 'node:zlib';
import path from 'node:path';

const [, , directory, version, mode] = process.argv;
assert.match(version, /^\d{4}\.\d{4}\.\d{6}$/);
const base = path.resolve(directory);
function file(name) {
  const resolved = path.resolve(base, name);
  assert(resolved.startsWith(base + path.sep));
  return resolved;
}
const read = name => readFileSync(file(name));
const text = name => read(name).toString();
const digest = (name, algorithm, format) => createHash(algorithm).update(read(name)).digest(format);
const map = JSON.parse(text('module-map.json'));
assert.equal(map.build.version, version);
assert.equal(map.build.channel, 'stable');
assert.equal(map.build.desktopRenderer, false);
assert.equal(JSON.parse(text('version.json')).version, version);
assert.equal(JSON.parse(text('manifest.json')).name, 'OpenPak Community');
assert.deepEqual(read('assets/openpak-community.png'), readFileSync(new URL('./assets/images/tray/stable/openpak-community.png', import.meta.url)));
// Fluxer rebuilds sw.js after Rspack writes its module map.
if (mode === "--prepare") {
  map.assets["sw.js"] = digest("sw.js", "sha256", "hex");
  writeFileSync(file("module-map.json"), JSON.stringify(map));
}
for (const [asset, hash] of Object.entries(map.assets)) {
  assert.equal(digest(asset, 'sha256', 'hex'), hash, asset);
}
function feature(name, match) {
  const entry = map.modules['fluxer_app/src/features/' + name];
  assert.ok(entry, name);
  // Rspack gives concatenated children the containing module's ID and no files.
  const owner = entry.concatenatedInto == null ? entry :
    Object.values(map.modules).find(module => module.id === entry.concatenatedInto && module.files?.length);
  assert.ok(owner?.files?.length, name);
  assert.match(owner.files.map(text).join(''), match, name);
}
feature('openpak/Views.tsx', /openpak\.org/);
feature('openpak/Views.tsx', /Share to OpenVerse/);
feature('openpak/Views.tsx', /data-has-events/);
feature('openpak/BoardView.tsx', /Open private support/);
feature('openpak/AccountSecurity.tsx', /openpak\.org\/account#/);
feature('openpak/Welcome.tsx', /data-openpak-welcome/);
feature('openpak/Welcome.tsx', /openpak\/welcome/);
feature('openpak/community.ts', /1582532041214263297/);
feature('channel/components/MessageUsername.tsx', /data-openpak-publisher/);
const scripts = Object.keys(map.assets).filter(name => name.endsWith('.js'));
assert(scripts.some(name => text(name).includes('org.openpak.community://auth/sso/callback')));
assert(scripts.some(name => text(name).includes('maker.openpak.org/browse') &&
  text(name).includes('Browse OpenMaker') && text(name).includes('Course history (browse only)')));
const integrity = name => 'sha384-' + digest(name, 'sha384', 'base64');
for (const page of ['index.html', 'auth-index.html']) {
  const html = text(page);
  assert(html.includes('{{CSP_NONCE_PLACEHOLDER}}'));
  const tags = html.match(/<(?:script|link)\b[^>]*integrity="sha384-[^>]+>/g);
  assert(tags?.length > 10);
  for (const tag of tags) {
    const name = tag.match(/(?:src|href)="(?:\{\{STATIC_CDN_ENDPOINT\}\})?\/([^"]+)"/)?.[1];
    assert.ok(name, tag);
    assert(tag.includes('integrity="' + integrity(name) + '"'), name);
  }
}
const entries = [...text('sw.js').matchAll(/\{url:"\/([^"]+)",integrity:"([^"]+)"/g)];
assert(entries.length > 10);
for (const [, name, hash] of entries) assert.equal(integrity(name), hash, name);
if (mode === '--prepare') {
  // Replace all mutable .br siblings inherited from the pinned server.
  for (const name of readdirSync(base, {recursive:true})) {
    if (name.endsWith('.map')) unlinkSync(file(name));
    if (!/\.(?:html|css|js|json|xml|txt|svg|wasm)$/.test(name)) continue;
    const compressed = brotliCompressSync(read(name), {params:{[constants.BROTLI_PARAM_QUALITY]:5}});
    writeFileSync(file(name + '.br'), compressed);
  }
}
console.log('PASS Community version, views, callback, identity and asset integrity', version);
