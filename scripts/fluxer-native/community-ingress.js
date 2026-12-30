// SPDX-License-Identifier: AGPL-3.0-or-later
import {createServer as opIngressServer, createConnection as opIngressDial} from 'node:net';

// Keep the bundled frontend on loopback. Only the dedicated HTTP socket
// directory is shared with the website, never the enrollment or alert state.
function opStartCommunityIngress() {
  const config = JSON.parse(opReadConfig('/etc/fluxer/openpak-native.json', 'utf8'));
  if (config.communityIngress !== true) return;
  const dir = '/run/openpak-community';
  const info = opStat(dir);
  if (!info.isDirectory() || info.uid !== process.getuid() || (info.mode & 0o777) !== 0o700)
    throw Error('Invalid Community ingress directory');
  const relay = opIngressServer(client => {
    const frontend = opIngressDial({host:'127.0.0.1', port:8080});
    const close = () => { client.destroy(); frontend.destroy(); };
    for (const socket of [client, frontend]) {
      socket.on('error', close);
      socket.on('close', close);
    }
    client.pipe(frontend).pipe(client);
  });
  opBindRuntimeSocket(relay, dir + '/http.sock', 'Community ingress', () => {});
  opStartDirectMessages(dir);
}
