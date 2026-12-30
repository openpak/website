// SPDX-License-Identifier: AGPL-3.0-or-later
import {test} from 'node:test';
import assert from 'node:assert/strict';
import {createConnection,createServer} from 'node:net';
import {lstatSync,mkdtempSync,readFileSync,rmSync,unlinkSync} from 'node:fs';
import {once} from 'node:events';
import {join} from 'node:path';
import {tmpdir} from 'node:os';
import vm from 'node:vm';

const source = ['switch-alerts.js','community-ingress.js'].map(file =>
  readFileSync(new URL(file,import.meta.url),'utf8')
    .replace(/^import .*$/gm,'').replaceAll('export async function','async function')).join('\n');

test('ingress requires opt-in and an owned private directory', () => {
  const scope = vm.createContext({process,opReadConfig:()=> '{}'});
  vm.runInContext(source,scope);
  scope.opStartCommunityIngress();
  scope.opReadConfig = ()=>'{"communityIngress":true}';
  for (const [directory,uid,mode] of [[false,process.getuid(),0o700],
    [true,process.getuid()+1,0o700],[true,process.getuid(),0o755]]) {
    scope.opStat = ()=>({isDirectory:()=>directory,uid,mode});
    assert.throws(()=>scope.opStartCommunityIngress(),/Invalid Community ingress/);
  }
});

test('dedicated socket relays both directions and survives reconnect', {timeout:10000}, async t => {
  const dir = mkdtempSync(join(tmpdir(),'ingress-'));
  const root = '/run/openpak-community';
  const backend = createServer(client=>client.pipe(client));
  let relay;
  t.after(()=>{
    relay?.close();
    backend.close();
    rmSync(dir,{recursive:true,force:true});
  });
  backend.listen(0,'127.0.0.1');
  await once(backend,'listening');
  const scope = vm.createContext({process,opReadConfig:()=>'{"communityIngress":true}',
    opStartDirectMessages:root=>assert.equal(root,dir),opStat:lstatSync,opSwitchConnect:createConnection,opSwitchUnlink:unlinkSync,
    opIngressServer:cb=>(relay=createServer(cb)),opIngressDial:({host,port})=>{
      assert.equal(host,'127.0.0.1');
      assert.equal(port,8080);
      return createConnection(backend.address().port,host);
    }});
  vm.runInContext(source.replace(root,dir),scope);
  scope.opStartCommunityIngress();
  await once(relay,'listening');
  for (const data of ['first','second']) {
    const client = createConnection(join(dir,'http.sock'));
    client.write(data);
    assert.equal((await once(client,'data'))[0].toString(),data);
    client.destroy();
    await once(client,'close');
  }
});
