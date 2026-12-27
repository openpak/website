// SPDX-License-Identifier: AGPL-3.0-or-later
import assert from 'node:assert/strict';
import {readFileSync, writeFileSync} from 'node:fs';
import {runInNewContext} from 'node:vm';

const pakka = '1582532041214263297';
const authors = 'assets/a87c3330340a0383.js';
const groups = 'assets/357c7b836591e56b.js';

// Injected into both pinned author components, after their hooks. Use the
// message record and resolved user together. Neither a nickname nor a
// preview can grant an official label.
function official(message, user, guild, preview, channel, publisher, server) {
  return !preview && guild === server && message.channelId === channel &&
    message.author?.id === publisher && message.author.bot === true &&
    user.id === publisher && user.bot === true && !user.system && !message.author.system &&
    message.type === 0 && message.state === 'SENT' && message.webhookId == null &&
    !message.isCrosspostCopy && message.messageReference == null && !message.messageSnapshots?.length;
}

export function installPublisher({chunk, once, output, sha, sri, updates, asset}) {
  const [, , guild, channel] = updates.split('/');
  const bytes = readFileSync(asset);
  assert.equal(sha(bytes), 'f9a1df94085acd4368fc3ec76fa21f57e2fc828dbfa67f8cf811bce853732b17');
  const avatar = '/assets/' + sha(bytes).slice(0, 16) + '.png';
  writeFileSync(output + avatar, bytes);
  const check = id => `(${official})(t,e,${id},openpakPreview,"${channel}","${pakka}","${guild}")`;
  const updateAuthors = chunk(authors, text => {
    assert.equal(sha(text), '41d3d0c08c6783f103ef614672125cf4989fb9ea78132e146eaaa3b14047692d');
    const oldAvatar = '(0,n.jsx)(r.e,{user:e,size:d,className:m,forceAnimate:h,guildId:a,"data-user-id":e.id,"data-guild-id":a,"data-flx":"channel.message-avatar.avatar"})';
    const image = `(0,n.jsx)("img",{src:"${avatar}",className:m,width:d,height:d,style:{borderRadius:"50%"},alt:"","data-user-id":e.id,"data-guild-id":a})`;
    text = once(text, 'className:m,isHovering:h})=>{let u=(0,l.VK)', 'className:m,isHovering:h,isPreview:openpakPreview})=>{let u=(0,l.VK)');
    text = once(text, oldAvatar, check('a') + '?' + image + ':' + oldAvatar);
    text = once(text, 'previewColor:x,previewName:b})=>{let v=(0,p.useRef)', 'previewColor:x,previewName:b,isPreview:openpakPreview})=>{let v=(0,p.useRef)');
    const name = '"data-flx":"channel.message-username.context-menu-underline.key-down",children:';
    const badge = '(0,n.jsx)("span",{"data-openpak-publisher":"pakka",style:{fontSize:"0.8em",border:"1px solid currentColor",borderRadius:"4px",padding:"0 4px",whiteSpace:"nowrap"},children:"✓ OpenPak"},"publisher")';
    return once(text, name + 'w', name + check('a?.id') + '?["Pakka ", ' + badge + ']:w');
  });
  const updateGroups = chunk(groups, text => {
    assert.equal(sha(text), '8d8d98efe67867dbc9090542b623961201cd38375b760b81702ed83bf6e07ea2');
    const before = 'function c(e,t,n){if(!t||n.type===l.lA.REPLY||n.isCrosspostCopy)';
    return once(text, before, before.replace('!t||', `!t||n.channelId==="${channel}"||`));
  });
  return {
    avatar,
    update: text => updateGroups(updateAuthors(text)),
    precache: text => {
      const start = 'PRECACHE_MANIFEST_default = [';
      return once(text, start, start + `{ url: "${avatar}", integrity: "${sri(bytes)}" }, `);
    },
  };
}

// Exercise the emitted modules with only the React runtime, hooks and
// unrelated Fluxer stores stubbed. Fail the image build on upstream drift.
export function checkPublisher(map, output, avatar) {
  function component(path, deps) {
    const entry = map.modules['fluxer_app/src/features/' + path];
    const chunks = [];
    runInNewContext(readFileSync(output + '/' + entry.files[0], 'utf8'),
      {rspackChunkfluxer_app: chunks}, {timeout: 2000});
    const load = id => deps[id] ?? {};
    load.d = (target, fields) => Object.assign(target, fields);
    const exports = {};
    chunks[0][1][entry.id]({}, exports, load);
    return exports;
  }
  const deps = {
    384387: {jsx: (type, props) => ({type, props})},
    968594: {PA: fn => fn}, 470523: {VK: () => null},
    757923: {useCallback: fn => fn, useRef: () => ({})},
    714336: {L: () => false}, 347208: {tJ: user => user.name},
    538984: {A: {}}, 723372: {$: () => 'name'}, 509078: {e:'user-avatar'},
  };
  const picture = component('channel/components/MessageAvatar.tsx', deps).T();
  const username = component('channel/components/MessageUsername.tsx', deps).e();
  const group = component('messaging/utils/MessageGroupingUtils.ts', {
    86117: {lA:{DEFAULT:0, REPLY:19}, pr:{}}, 577861: {r: () => true},
  }).dv();
  const user = {id:pakka, bot:true, name:'Pakka'};
  const guild = {id:'1582520607717720065'};
  const message = {channelId:'1582536474367098880', author:user, type:0, state:'SENT',
    timestamp:new Date(), isUserMessage:()=>true, hasFlag:()=>false};
  const props = {user, message, guild, guildId:guild.id, size:40};
  function verify(input, expected) {
    const child = result => result.props.children.props.children;
    const icon = child(picture(input));
    const label = child(username(input)).props.children;
    assert.equal(icon.type === 'img' && icon.props.src === avatar, expected);
    assert.equal(Array.isArray(label) && label[1].props['data-openpak-publisher'] === 'pakka', expected);
  }
  verify(props, true);
  verify({...props, size:16, user:{...user, name:'Alias'}}, true);
  verify({...props, guild:{id:'other'}, guildId:'other'}, false);
  verify({...props, isPreview:true}, false);
  verify({...props, user:{...user, id:'other'}}, false);
  for (const change of [{author:{...user,id:'other'}}, {author:{...user,bot:false}},
    {channelId:'dm'}, {webhookId:'1'}, {state:'SENDING'}, {type:19}, {isCrosspostCopy:true},
    {messageReference:{}}, {messageSnapshots:[{}]}]) {
    verify({...props, message:{...message, ...change}}, false);
  }
  assert.equal(group(null, message, message), true);
  const dm = {...message, channelId:'dm'};
  assert.equal(group(null, dm, dm), false);
  console.log('PASS official avatar, badge, publisher exclusions and independent Updates headers');
}
