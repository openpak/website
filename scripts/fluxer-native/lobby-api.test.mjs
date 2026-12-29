import test from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
test('dashboard binds viewer and hides blocked or unlinked friends and private fields',async()=>{
 const source=readFileSync(new URL('./lobby-api.js',import.meta.url),'utf8');
 const {opLobbyRequest}=await import('data:text/javascript,'+encodeURIComponent(source+`
 const opSessionAllowed=()=>true, opSubject=id=>id===1n?'viewer':id===2n?'friend':'blocked',
 opState={enrolled:{friend:{id:'2'},blocked:{id:'3'}}},RelationshipTypes={BLOCKED:2},isSignInRefused=()=>false;
 const opRPC=(path,{actor})=>{if(actor!=='viewer'||path!=='/lobbies')throw Error();
 return {online:2,rooms:[{title:'Kart',private:true,players:4,capacity:8,code:'secret',friends:['friend','blocked','other']}]};};
 `));
 const state={user:{id:1n},authSession:{userId:1n,isExpiredSsoSession:()=>false},
 ssoService:{singleCommunityService:{getStockCommunityId:()=>1},guildRepository:{getMember:()=>true}},
 userRepository:{getRelationship:(a,b)=>a===3n&&b===1n,findUnique:()=>({username:'Racer'})}};
 const call=()=>opLobbyRequest({get:k=>state[k],header:(_,v)=>assert.match(v,/no-store/),body:(_,code)=>code,json:x=>x});
 assert.deepEqual((await call()).rooms,[{title:'Kart',players:4,capacity:8,private:true,friends:['Racer']}]);
 state.authSession.userId=2n;assert.equal(await call(),403);
});
