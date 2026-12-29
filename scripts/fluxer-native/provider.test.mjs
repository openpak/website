import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { createServer } from 'node:http';
import { once } from 'node:events';

test('only canonical OpenPak exchanges reach the private socket', async t => {
  const dir = mkdtempSync(tmpdir() + '/oidc-');
  const sock = dir + '/test.sock';
  const calls = [];
  const server = createServer(async (req, res) => {
    let body = '';
    for await (const part of req) body += part;
    calls.push([req.method, req.url, body, req.headers.authorization]);
    res.writeHead(401, {'content-type': 'application/json'});
    res.end('{}');
  });
  t.after(() => { server.close(); rmSync(dir, {recursive: true, force: true}); });
  server.listen(sock);
  await once(server, 'listening');
  const source = readFileSync(new URL('./provider.js', import.meta.url), 'utf8');
  const { opProvider } = await import('data:text/javascript,' + encodeURIComponent(
    source + '\nimport {request as opRequest} from "node:http"; const opSock = ' +
    JSON.stringify(sock) + '; export {opProvider};'));
  const base = 'https://openpak.org/oidc/';
  for (const url of [base+'token', base+'jwks?', base+'userinfo#', 'https://example.org/oidc/jwks']) {
    await assert.rejects(opProvider({url,method:'GET'}), /Unsupported/);
  }
  for (const name of ['token', 'jwks', 'userinfo']) {
    const method = name === 'token' ? 'POST' : 'GET';
    const body = method === 'POST' ? new URLSearchParams({code:'test'}) : undefined;
    const result = await opProvider({url:base+name, method, body, headers:{Authorization:'test'}});
    assert.equal(result.status, 401);
    assert.equal(result.headers.get('content-type'), 'application/json');
    assert.equal(await new Response(result.stream).text(), '{}');
    assert.deepEqual(calls.shift(), [method, '/oidc/'+name, body?.toString() ?? '', 'test']);
  }
  assert.equal(calls.length, 0);
});

test('only verified OpenPak UserInfo can populate an empty profile', async () => {
  const source = readFileSync(new URL('./provider.js', import.meta.url), 'utf8');
  const {opAvatarClaim, opImportAvatar} = await import('data:text/javascript,' + encodeURIComponent(
    source + '\nconst getLogger=()=>({warn(){}}); export {opAvatarClaim,opImportAvatar};'));
  const config = {providerId:'https://openpak.org',issuerForVerification:'https://openpak.org',
    userInfoUrl:'https://openpak.org/oidc/userinfo'};
  const avatar = 'data:image/png;base64,iVBORw0KGgo=';
  const info = {sub:'a',openpak_avatar_png:avatar};
  assert.equal(opAvatarClaim(config, 'a', info), avatar);
  for (const key of Object.keys(config)) {
    assert.equal(opAvatarClaim({...config,[key]:'https://other.invalid'}, 'a', info), null);
  }
  for (const sub of [null,undefined,'','b']) assert.equal(opAvatarClaim(config,sub,info),null);
  for (const value of [undefined,42,'https://other.invalid',avatar+'!',avatar+'A'.repeat(409600)]) {
    assert.equal(opAvatarClaim(config,'a',{sub:'a',openpak_avatar_png:value}),null);
  }
  const user = {id:123n};
  const claims = {sub:'a',openpakAvatar:avatar};
  let current = user, owner = user.id, calls = 0;
  const service = {
    ssoIdentityRepository:{findUserId:async()=>owner},
    apiContext:{services:{users:{findUniqueAssert:async()=>current}}},
    userUpdateDeps:{openpakAccount:()=>({update:async()=>{calls++;throw Error('upload failed');}})},
  };
  const run = () => opImportAvatar(service,user,claims,config);
  current = {...user,avatarHash:'already set'};
  await run();
  current = {...user,isBot:true};
  await run();
  current = user;
  owner = 456n;
  await run();
  assert.equal(calls,0);
  owner = user.id;
  await run();
  assert.equal(calls,1);
});

test('shared pictures follow the linked player in both directions', async () => {
  const source = readFileSync(new URL('./provider.js', import.meta.url), 'utf8');
  const {opSyncPictures,opSavePicture,opState,writes} = await import('data:text/javascript,' + encodeURIComponent(source + `
    const opState = {enrolled:{}, image:'data:image/png;base64,iVBORw0KGgo='}, opIssuer='https://openpak.org', writes=[];
    const opRPC = async (path, {actor,action}) => {
      if (path==='/picture') return {sub:actor==='wrong'?'other':actor,openpak_avatar_png:opState.image};
      if (path==='/set-picture') {writes.push([actor,action]); return {saved:true};}
      throw Error();
    };
    const opRun = fn => fn(), opSave = async () => {}, opSubject = async id => id;
    const opSessionAllowed = async id => id !== 'blocked';
    const getLogger=()=>({warn(){}});
    export {opSyncPictures,opSavePicture,opState,writes};
  `));
  const members = new Map(['new','existing','wrong','blocked','bot','changed'].map(k => [k,k]));
  for (const [sub,id] of members) opState.enrolled[sub] = {id};
  const applied = [], hashes = {existing:'old'};
  const service = {
    apiContext:{services:{users:{findUniqueAssert: async id => ({id,avatarHash:hashes[id],isBot:id==='bot'})}}},
    ssoIdentityRepository:{findUserId:async (_, sub) => sub==='changed'?'other':sub},
    userUpdateDeps:{openpakAccount:()=>({update:async ({user})=>{
      applied.push(user.id);
      hashes[user.id] = String(applied.length);
      return {user:{avatarHash:hashes[user.id]}};
    }})},
  };
  await opSyncPictures(service,members);
  await opSyncPictures(service,members);
  assert.deepEqual(applied,['existing','new']);
  opState.image='data:image/png;base64,iVBORw0KGgoA';
  await opSyncPictures(service,members);
  assert.deepEqual(applied,['existing','new','existing','new']);
  assert.deepEqual(writes,[]);
  await opSavePicture('existing',opState.image);
  await opSavePicture('new',null);
  await assert.rejects(opSavePicture('blocked',null));
  await assert.rejects(opSavePicture('new','https://other.invalid'));
  assert.deepEqual(writes,[['existing',opState.image],['new','reset']]);
});

test('picture writes serialize per player, recheck stale imports and recover from failure', async () => {
  const source = readFileSync(new URL('./provider.js', import.meta.url), 'utf8');
  const {opPictureWrite,opPictureWrites} = await import('data:text/javascript,' + encodeURIComponent(
    source + '\nexport {opPictureWrite,opPictureWrites};'));
  const {promise,resolve} = Promise.withResolvers();
  let hash = 'before';
  const edit = opPictureWrite(1, async () => { await promise; hash = 'after'; });
  const refresh = opPictureWrite(1, () => { if (hash === 'before') hash = 'stale'; else return 'skipped'; });
  await opPictureWrite(2, () => assert.equal(hash, 'before'));
  resolve();
  await edit;
  assert.equal(await refresh, 'skipped');
  assert.equal(hash, 'after');
  const failure = opPictureWrite(1, () => { throw Error('failed upload'); });
  const retry = opPictureWrite(1, () => 'saved');
  await assert.rejects(failure, /failed upload/);
  assert.equal(await retry, 'saved');
  assert.equal(opPictureWrites.size, 0);
});

test('picture scan resumes across restarts, reordered snapshots and removed members', async () => {
  const source = readFileSync(new URL('./provider.js', import.meta.url), 'utf8');
  let saved = {};
  let restart = 0;
  async function pass(keys, joined, recent) {
    const {opSyncPictures,opState,disk} = await import('data:text/javascript,' + encodeURIComponent(source + `
      const disk = ${JSON.stringify(saved)}, opState = {...disk};
      const opRun = fn => fn(), opSave = async () => { disk.pictureAfter = opState.pictureAfter; };
      export {opSyncPictures,opState,disk};
    `) + "#" + ++restart);
    const seen = [];
    opState.enrolled = Object.fromEntries(keys.map(id => [id, {id, pictureDigest:"source", pictureHash:"dest"}]));
    const users = {findUniqueAssert: async id => { seen.push(id); throw Error('temporary'); }};
    await opSyncPictures({apiContext:{services:{users}}},new Map(keys.map(id => [id,id])), joined, recent);
    saved = {...disk};
    return seen;
  }
  const keys = Array.from({length:260}, (_,i) => String(i+1000));
  assert.deepEqual(await pass(keys),keys.slice(0,128));
  assert.equal(saved.pictureAfter,keys[127]);
  const joined = new Set(['removed', keys[128], ...keys.slice(0,10)]);
  const batch = await pass(keys, joined);
  assert.deepEqual(batch, [keys[128], ...keys.slice(0,7), ...keys.slice(129,249)]);
  assert.equal(saved.pictureAfter, keys[248]);
  assert.deepEqual(await pass(keys.slice(249), new Set(keys)), keys.slice(249));
  saved = {pictureAfter:keys[127]};
  assert.deepEqual(await pass([]),[]);
  assert.deepEqual(await pass(keys.filter((_,i) => i !== 127).reverse()),keys.slice(128,256));
  assert.deepEqual(await pass(keys),[...keys.slice(256),...keys.slice(0,124)]);
  saved = {};
  const prioritized = await pass(keys, new Set([keys[245]]),
      ['absent',keys[245],keys[250],keys[250],keys[251]]);
  assert.deepEqual(prioritized, [keys[0],keys[245],keys[250],keys[251],...keys.slice(1,125)]);
  assert.equal(saved.pictureAfter,keys[124]);
  assert.deepEqual(await pass(keys, undefined, 'invalid'),keys.slice(125,253));
});

test('missing first pictures retry across restarts without displacing new members or starving regular checks', async () => {
  const source = readFileSync(new URL('./provider.js', import.meta.url), 'utf8');
  const keys = Array.from({length:600}, (_,i) => String(i+1000));
  const pending = keys.slice(480,500);
  let disk = {enrolled:Object.fromEntries(keys.map(id => [id, {id, pictureDigest:'source', pictureHash:'dest'}]))};
  for (const id of pending) delete disk.enrolled[id].pictureHash;
  disk.enrolled[keys[470]].denied = true;
  delete disk.enrolled[keys[470]].pictureDigest;
  disk.enrolled[keys[471]] = {id:'mismatch'};
  async function run(joined) {
    const {opSyncPictures,opState} = await import('data:text/javascript,' + encodeURIComponent(source + `
      const opState = ${JSON.stringify(disk)};
      const opRun = fn => fn(), opSave = async () => {};
      export {opSyncPictures,opState};
    `));
    const seen = [];
    const users = {findUniqueAssert: async id => { seen.push(id); throw Error('temporary'); }};
    await opSyncPictures({apiContext:{services:{users}}}, new Map(keys.map(id => [id,id])), joined);
    disk = JSON.parse(JSON.stringify(opState));
    assert.equal(new Set(seen).size,128);
    assert.equal(seen.length,128);
    return seen;
  }
  const first = await run(new Set([keys[599]]));
  assert.deepEqual(first.slice(0,9), [keys[0],keys[599],...pending.slice(0,7)]);
  assert.equal(disk.pictureAfter,keys[119]);
  const second = await run();
  assert.deepEqual(second.slice(0,9), [keys[120],...pending.slice(7,15)]);
  const third = await run();
  assert.deepEqual(third.slice(1,6),pending.slice(15));
  assert.equal(disk.pictureAfter,keys[359]);
});
