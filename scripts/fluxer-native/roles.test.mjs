// SPDX-License-Identifier: AGPL-3.0-or-later
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import vm from 'node:vm';
const script = readFileSync(new URL('./roles.js', import.meta.url), 'utf8');
const env = {FLUXER_ROLE_GUILD:'10', FLUXER_ROLE_DEVELOPER:'20', FLUXER_ROLE_MODERATOR:'21', FLUXER_ROLE_ADMIN:'22', FLUXER_ROLE_MODE:'sync'};

function fixture() {
  const sub = 'x'.repeat(43);
  const user = {userId:1n,roleIds:new Set([90n])};
  const roles = [
    {id:20n,name:'OpenPak Developer',permissions:0n},
    {id:21n,name:'OpenPak Moderator',permissions:0n},
    {id:22n,name:'OpenPak Admin',permissions:0n},
    {id:90n,name:'Admins',permissions:8n},
  ];
  const ctx=vm.createContext({
    opSettings:env,opIssuer:'issuer',opRun:async f=>f(),opLoad:async()=>{},
    opState:{enrolled:{[sub]:{id:'1'}}},opSubject:async()=>sub,createRequestCache:()=>({}),
    opRPC:async()=>({grants:{[sub]:['developer','moderator','unknown']}}),
  });
  vm.runInContext(script,ctx);
  const service={
    requireReadyConfig:async()=>({providerId:'issuer',groupRoleMappings:[]}),
    singleCommunityService:{getStockCommunityId:async()=>10n},
    guildRepository:{listRoles:async()=>roles,listMembers:async()=>[user]},
    ssoIdentityRepository:{findUserId:async()=>1n},
    guildMemberService:{systemSyncManagedRoles:async args=>{
      assert.equal(args.recordAudit,true);
      assert.equal(args.targetId,1n);
      for(const id of args.managedRoleIds) user.roleIds.delete(id);
      for(const id of args.grantedRoleIds) user.roleIds.add(id);
    }},
  };
  return {ctx,user,roles,service,sub,run:(config=env)=>ctx.opRoleSweep(service,ctx.opRoleConfig(config))};
}

test('sync multiple scopes, revoke a removed role and drain without disrupting manual roles', async()=>{
  const {ctx,user,sub,run}=fixture();
  assert.equal((await run()).changed,1);
  assert.deepEqual(user.roleIds,new Set([90n,20n,21n]));
  assert.equal((await run()).changed,0);
  ctx.opRPC=async()=>({grants:{[sub]:['admin']}});
  await run();
  assert.deepEqual(user.roleIds,new Set([90n,22n]));
  await run({...env,FLUXER_ROLE_MODE:'revoke'});
  assert.deepEqual(user.roleIds,new Set([90n]));
});
test('refuse unsafe roles and ambiguous configuration',async()=>{
  const {ctx,roles,user,run}=fixture();
  for(const id of ['10','21','-1','1e2','18446744073709551616'])
    assert.throws(()=>ctx.opRoleConfig({...env,FLUXER_ROLE_DEVELOPER:id}));
  assert.throws(()=>ctx.opRoleConfig({...env,FLUXER_ROLE_MODE:undefined}));
  assert.equal(ctx.opRoleConfig({}),null);
  await assert.rejects(run({...env,FLUXER_ROLE_GUILD:'11'}));
  roles[0].permissions=8n;
  assert.equal((await run({...env,FLUXER_ROLE_MODERATOR:'90'})).failed,2);
  assert.deepEqual(user.roleIds,new Set([90n]));
});
test('authority failure, denial and both identity mismatches remove mapped roles',async()=>{
  for(const change of [
    ({ctx})=>{ctx.opRPC=async()=>{throw Error('offline')}},
    ({service})=>{service.requireReadyConfig=async()=>({providerId:'issuer',groupRoleMappings:[{roleId:'20'}]})},
    ({ctx})=>{ctx.opSubject=async()=>null},
    ({service})=>{service.ssoIdentityRepository.findUserId=async()=>2n},
    ({ctx,sub})=>{ctx.opState.enrolled[sub].denied=true},
  ]){
    const f=fixture();
    await f.run();
    change(f);
    await f.run();
    assert.deepEqual(f.user.roleIds,new Set([90n]));
  }
});
