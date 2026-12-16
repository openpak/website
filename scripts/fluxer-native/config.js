// SPDX-License-Identifier: AGPL-3.0-or-later
import { readFileSync as opReadConfig } from 'node:fs';

// The bundled supervisor supplies only recognized environment variables to
// its API child. An operator-mounted file is authoritative when present.
function opConfig(read, env) {
  let raw;
  try {
    raw = read('/etc/fluxer/openpak-native.json', 'utf8');
  } catch (error) {
    if (error.code !== 'ENOENT') throw error;
  }
  const cfg = raw === undefined ? env : JSON.parse(raw);
  if (!cfg || Array.isArray(cfg) || typeof cfg !== 'object') throw Error('Invalid OpenPak configuration');
  const socket = cfg.FLUXER_NATIVE_SOCKET;
  const state = cfg.FLUXER_NATIVE_STATE;
  if (raw === undefined && !socket && !state) return {};
  if (![socket, state].every((v) => typeof v === 'string' && v.startsWith('/') && !v.includes('\0')) ||
      socket === state || socket === state + '.next') throw Error('Invalid OpenPak native paths');
  return cfg;
}
const opSettings = opConfig(opReadConfig, process.env);
const opSock = opSettings.FLUXER_NATIVE_SOCKET;
const opFile = opSettings.FLUXER_NATIVE_STATE;
