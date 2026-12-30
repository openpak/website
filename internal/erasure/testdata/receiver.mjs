// SPDX-License-Identifier: AGPL-3.0-or-later
// Run only as the child of TestFluxerPendingReceiver with synthetic storage.
import vm from 'node:vm';
import {chmodSync, lstatSync, readFileSync, unlinkSync} from 'node:fs';
import {readFile, writeFile, rename} from 'node:fs/promises';
import {createServer} from 'node:http';
import {createConnection} from 'node:net';
import {randomUUID} from 'node:crypto';

const dir = process.argv[2];
const sub = 'A'.repeat(43);
const config = {FLUXER_NATIVE_SOCKET:dir+'/directory.sock',FLUXER_NATIVE_STATE:dir+'/state', erasureBinding:true};
await writeFile(config.FLUXER_NATIVE_STATE,JSON.stringify({version:1,managed:{},enrolled:{
  [sub]:{id:'42',denied:true,revoked:true,ref:'fixture'}
}}),{flag:'wx',mode:0o600});

const scope = vm.createContext({
  Buffer, process:{getuid:()=>process.getuid()}, crypto6:{randomUUID},
  opReadConfig:()=>JSON.stringify(config), opStat:lstatSync, opSwitchUnlink:unlinkSync,
  opSwitchConnect:createConnection, opRead:readFile, opWrite:writeFile, opRename:rename,
  opEraseServer:createServer, opEraseMode:(path,mode)=>{chmodSync(path,mode);console.log('ready');},
  createApiContext:()=>({}), createRequestCache:()=>({}),
  ssoIdentityRepository:{listForUser:async()=>[{provider_id:'https://openpak.org',subject:sub}]},
  RequestServices:class {
    userRepository={listAuthSessions:async()=>[]};
    ssoService={singleCommunityService:{getStockCommunityId:async()=>1n},
      guildRepository:{getMember:async()=>null},ssoIdentityRepository:{findUserId:async()=>42n}};
  },
});
for (const name of ['transport','switch-alerts','erasure']) {
  const path = new URL('../../../scripts/fluxer-native/'+name+'.js', import.meta.url);
  const code = readFileSync(path,'utf8').replace(/^import .*$/gm,'').replace(/^export /gm,'')
    .replace("'/run/openpak-erasure'",()=>JSON.stringify(dir));
  vm.runInContext(code,scope);
}
scope.opRPC=async()=>({value:'deny'});
scope.opStartErasure();
