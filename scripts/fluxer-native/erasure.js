// SPDX-License-Identifier: AGPL-3.0-or-later
import {chmodSync as opEraseMode} from 'node:fs';
import {createServer as opEraseServer} from 'node:http';

// Only the private finaliser can request a binding. A directory omission,
// a failed lookup or an access denial by itself can never enqueue one.
async function opBindErasure(sub, services) {
  await opLoad();
  const entry = opState.enrolled?.[sub];
  if (!entry?.ref || entry.denied !== true || entry.revoked !== true) return 409;
  const sso = services.ssoService;
  const uid = await sso.ssoIdentityRepository.findUserId(opIssuer, sub);
  if (!uid || String(uid) !== entry.id || await opSubject(uid) !== sub ||
      Object.values(opState.enrolled).filter(e => e.id === entry.id).length !== 1) return 409;
  const pending = opState.erasing ?? {};
  if (Object.entries(pending).some(([key, job]) => key !== sub && job.id === entry.id)) return 409;
  const guild = await sso.singleCommunityService.getStockCommunityId();
  if (!guild || await sso.guildRepository.getMember(guild, uid) ||
      (await services.userRepository.listAuthSessions(uid)).length !== 0 ||
      (await opRPC('/access', {actor:sub, peer:entry.ref})).value !== 'deny') return 409;
  const prior = pending[sub];
  if (prior) return prior.id === entry.id && prior.issuer === opIssuer && prior.phase === 'bound' ? 202 : 409;

  // Commit the binding and invalidate the player's installation grants in
  // one state replacement. Do not retain installation identifiers in jobs.
  const before = opState;
  const keep = grants => Object.fromEntries(Object.entries(grants ?? {}).filter(([,v]) => v.sub !== sub));
  opState = {...before, erasing:{...pending, [sub]:{issuer:opIssuer,id:entry.id,phase:'bound'}},
    ...(before.homeAlerts ? {homeAlerts:keep(before.homeAlerts)} : {}),
    switchResume:keep(before.switchResume), switchAlerts:keep(before.switchAlerts)};
  try {
    await opSave();
  } catch (error) {
    opState = before;
    throw error;
  }
  for (const grant of [...Object.values(before.switchAlerts ?? {}), ...Object.values(before.homeAlerts ?? {})]) {
    if (grant.sub === sub) opSwitchHeads.delete(grant.grant);
  }
  // Binding is only the first step. Never issue a completion receipt here.
  return 202;
}

function opErasureServer(services) {
  return opEraseServer({requestTimeout:5000, headersTimeout:5000}, async (req,res) => {
    res.setHeader('Cache-Control','no-store');
    try {
      res.statusCode = 400;
      if (req.method !== 'POST' || req.url !== '/v1/erase' ||
          req.headers['content-type'] !== 'text/plain' || req.headers['content-length'] !== '43') return;
      const parts = [];
      for await (const part of req) parts.push(part);
      const sub = Buffer.concat(parts).toString('latin1');
      if (!/^[A-Za-z0-9_-]{43}$/.test(sub) || Buffer.from(sub,'base64url').toString('base64url') !== sub) return;
      res.statusCode = await opRun(() => opBindErasure(sub, services()));
    } catch {
      res.statusCode = 503;
    } finally {
      res.end();
    }
  });
}

function opStartErasure() {
  const config = JSON.parse(opReadConfig('/etc/fluxer/openpak-native.json','utf8'));
  if (config.erasureBinding !== true) return;
  const dir = '/run/openpak-erasure';
  const info = opStat(dir);
  if (!info.isDirectory() || info.uid !== process.getuid() || (info.mode & 0o777) !== 0o700)
    throw Error('Invalid Community erasure directory');
  const server = opErasureServer(() => {
    const context = createApiContext({requestId:crypto6.randomUUID(),clientIp:'127.0.0.1',
      userAgent:null,locale:null,blockedNetworkSignIn:null});
    return new RequestServices(context, null, createRequestCache());
  });
  const path = dir + '/erasure.sock';
  opBindRuntimeSocket(server,path,'Community erasure',ready => {
    if (!ready) return;
    try { opEraseMode(path,0o600); }
    catch { server.close(); }
  });
}

// A previously issued authorization code or second-factor ticket may still
// arrive after the directory removed this player. Check the durable binding
// before allowing the stock SSO path to create any new membership or session.
async function opCheckPendingErasure(sub) {
  await opRun(opLoad);
  if (opState.erasing?.[sub]) throw new SsoRequiredError(SsoRequiredReasons.NO_ACCOUNT);
}
