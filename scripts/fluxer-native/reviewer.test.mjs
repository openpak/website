// SPDX-License-Identifier: AGPL-3.0-or-later
import {test} from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import vm from 'node:vm';

const source = readFileSync(new URL('reviewer.js', import.meta.url), 'utf8').replace(/^import .*$/gm, '');
test('review requires current identity, role and both private channel grants', async () => {
  const permissions = {VIEW_CHANNEL:1n, READ_MESSAGE_HISTORY:2n, MANAGE_CHANNELS:4n};
  const context = vm.createContext({Permissions:permissions, opIssuer:'issuer',
    opSubject:async ()=>'subject', opSessionAllowed:async ()=>true});
  vm.runInContext(source, context);
  const member = {roleIds:new Set([7n])};
  const channels = new Map([3n,4n].map(id=>[id,{guildId:1n,type:0,
    permissionOverwrites:new Map([[1n,{deny:1n,allow:0n}]])}]));
  const services = {
    ssoService:{
      singleCommunityService:{getStockCommunityId:async ()=>1n},
      ssoIdentityRepository:{findUserId:async ()=>2n},
      guildRepository:{getMember:async ()=>member,getRole:async id=>({id,guildId:1n})},
    },
    channelRepository:{channelData:{findUnique:async id=>channels.get(id)}},
    gatewayService:{checkPermission:async ()=>true},
  };
  const check = () => context.opMayReview(services,'subject',{roles:['7'],logs:'3',moderation:'4'});
  assert.equal(await check(),true);
  member.roleIds.clear();
  assert.equal(await check(),false);
  member.roleIds.add(7n);
  for (const [id,channel] of channels) {
    for (const bit of Object.values(permissions)) {
      channel.permissionOverwrites.set(2n,{deny:bit});
      assert.equal(await check(),false);
      channel.permissionOverwrites.delete(2n);
      services.gatewayService.checkPermission=async q=>q.channelId!==id || q.permission!==bit;
      assert.equal(await check(),false);
      services.gatewayService.checkPermission=async ()=>true;
    }
    channel.permissionOverwrites.get(1n).deny=0n;
    assert.equal(await check(),false);
    channel.permissionOverwrites.get(1n).deny=1n;
  }
  assert.equal(await check(),true);
  context.opSessionAllowed=async ()=>false;
  assert.equal(await check(),false);
  context.opSessionAllowed=async ()=>true;
  context.opSubject=async ()=>'different';
  assert.equal(await check(),false);
});
