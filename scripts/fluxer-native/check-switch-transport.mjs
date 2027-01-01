// SPDX-License-Identifier: AGPL-3.0-or-later
// Run via TestSwitchTransport. Only synthetic accounts are used.
import {readFileSync} from "node:fs";
import {request} from "node:http";
import assert from "node:assert/strict";
import vm from "node:vm";
const read = file=>readFileSync(file+".js","utf8").replace(/^import .*$/gm,"").replaceAll("export async function","async function");
const scope=vm.createContext({
  opReadConfig:()=>JSON.stringify({FLUXER_NATIVE_SOCKET:process.argv[2],FLUXER_NATIVE_STATE:"/fixture",switchLogin:true}),
  opRequest:request,AbortSignal,Buffer,opStarted:true,getLogger:()=>({warn(){}}),
  UserFlags:{HAS_SESSION_STARTED:1n},
  isSignInRefused:()=>false,resolveSessionOrigin:()=>({}),
  createAuthSession:async(_,params)=>{assert.equal(params.user.id,3n);return ["fixture"]},
});
vm.runInContext(read("transport")+"\n"+read("access")+"\n"+read("direct-messages")+"\n"+read("switch-resume"),scope);
const snap=await scope.opRPC("/directory");
const m=snap.members.find(m=>m.handle==="testerA");
scope.member=m;
vm.runInContext("opState={enrolled:{[member.sub]:{id:'3',ref:member.ref}}}",scope);
const issuer="https://openpak.org";
const repo={listForUser:async()=>[{provider_id:issuer,subject:m.sub}],findUserId:async(_,sub)=>sub===m.sub?3n:null};
scope.ssoIdentityRepository=repo;
const services={userRepository:{findUnique:async id=>({id,flags:1n})},ssoService:{
 apiContext:{},requireReadyConfig:async()=>({providerId:issuer,allowedEmailDomains:[]}),
 ssoIdentityRepository:repo,singleCommunityService:{getStockCommunityId:async()=>4n},
 guildRepository:{getMember:async()=>true},hasSecondFactor:async()=>false}};
const login=proof=>scope.opSwitchLogin({header(){},get:key=>services[key],
 req:{header:name=>name==="content-length"?"50":"application/json",json:async()=>({proof})},
 json:data=>data.user_id,body:(_,code)=>code});
assert.equal(await login("sample.selected.profile"),"3");
assert.equal(await login("sample.other.profile"),403);
services.ssoService.guildRepository.getMember=async()=>null;
assert.equal(await login("sample.selected.profile"),403);
