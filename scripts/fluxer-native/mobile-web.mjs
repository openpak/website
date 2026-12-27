// SPDX-License-Identifier: AGPL-3.0-or-later
// Inputs come from the digest-pinned Fluxer image. Re-key both immutable
// chunks and regenerate their integrity references, including the offline shell.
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

const updateLoader = chunk('assets/819364c4ce267eae.js', text =>
  once(text, 'fluxer://auth/sso/callback', 'org.openpak.community://auth/sso/callback'));
const updateShell = chunk('assets/481deb3d19c9d672.js', updateLoader);
for (const name of ['index.html', 'auth-index.html', 'sw.js']) {
  emit(name, updateShell(read(name)));
}
emit('module-map.json', map);
console.log('PASS Community callback, loader, shell integrity and Brotli variants');
