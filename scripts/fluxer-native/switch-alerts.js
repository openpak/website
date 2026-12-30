// SPDX-License-Identifier: AGPL-3.0-or-later
import {randomBytes as opRandomBytes} from 'node:crypto';

import {createConnection as opSwitchConnect} from 'node:net';
import {unlinkSync as opSwitchUnlink} from 'node:fs';

let opSwitchReady = false;
const opSwitchDigest = /^[0-9a-f]{64}$/;
const opSwitchHeads = new Map();

export async function opSwitchConsent(ctx) {
  const session = ctx.get('authSession');
  const user = ctx.get('user');
  const digest = ctx.req.header('X-OpenPak-Installation-SHA256');
  const action = ctx.req.header('X-OpenPak-Alerts');
  if (!opSwitchReady || !session || session.userId !== user.id || session.isExpiredSsoSession() ||
      !opSwitchDigest.test(digest) || !['enable','disable'].includes(action)) return ctx.body(null, 403);
  const sub = await opSubject(user.id);
  if (!sub || !await opSessionAllowed(user.id)) return ctx.body(null, 403);
  const sid = session.sessionIdHash.toString('base64url');
  return opRun(async () => {
    await opLoad();
    if (opState.erasing?.[sub]) return ctx.body(null, 403);
    const grants = opState.switchAlerts ?? {};
    const old = grants[digest];
    if (old && old.sub !== sub) return ctx.body(null, 403);
    const next = {...grants};
    delete next[digest];
    if (action === 'enable') {
      const sessions = await ctx.get('apiContext').services.users.listAuthSessions(user.id);
      const live = new Set(sessions.filter(s => s.userId === user.id && !s.isExpiredSsoSession())
        .map(s => s.sessionIdHash.toString('base64url')));
      if (!live.has(sid)) return ctx.body(null, 403);
      let active = 0;
      for (const [key, record] of Object.entries(next)) {
        if (record.sub !== sub) continue;
        if (!live.has(record.sid)) delete next[key];
        else active++;
      }
      if (active >= 8) return ctx.body(null, 409);
      next[digest] = {sub, sid, grant:opRandomBytes(16).toString('hex')};
    }
    opState.switchAlerts = next;
    try {
      await opSave();
    } catch (error) {
      opState.switchAlerts = grants;
      throw error;
    }
    for (const [key, record] of Object.entries(grants)) {
      if (next[key] !== record) opSwitchHeads.delete(record.grant);
    }
    return ctx.body(null, 204);
  });
}

// Fluxer retains muted=true after a timed mute expires. A late poll must
// also skip messages sent during the mute. Unknown expiry stays muted.
function opDMMuted(settings, messageId) {
  if (!settings?.muted) return false;
  const end = settings.muteConfig?.endTime;
  if (typeof end?.getTime !== 'function') return true;
  const until = end.getTime();
  return !(Number.isFinite(until) && until <= Date.now() &&
    until <= snowflakeToDate(messageId).getTime());
}

// Check both ends of a delayed poll while Fluxer retains the timed status.
// A missing settings row uses Fluxer's normal online default.
function opDMQuiet(profile, messageId) {
  if (!profile) return false;
  const quiet = profile.status === 'dnd';
  const reset = profile.statusResetsAt;
  if (reset == null) return quiet;
  const until = reset.getTime();
  if (!Number.isFinite(until)) return true;
  if (Date.now() < until) return quiet;
  return profile.statusResetsTo === 'dnd' ||
    (quiet && snowflakeToDate(messageId).getTime() < until);
}

// A receipt can arrive on another device during membership and session checks.
async function opDMStillUnread(services, id, channel) {
  try {
    const read = await services.readStateService.getReadState(id, channel.id);
    return (read?.lastMessageId ?? 0n) < channel.lastMessageId;
  } catch {
    return false;
  }
}

async function opSwitchUnread(services, id, channel, settings) {
  const users = services.userRepository;
  const override = settings?.channelOverrides?.get(channel.id);
  if (opDMMuted(settings, channel.lastMessageId) || opDMMuted(override, channel.lastMessageId) ||
      override?.messageNotifications === 2 ||
      settings?.messageNotifications === 2 || channel.recipientIds?.size !== 2 ||
      !channel.recipientIds.has(id)) return false;
  const peer = [...channel.recipientIds].find(x => x !== id);
  const [unread, message, blocked, reverse, friend] = await Promise.all([
    opDMStillUnread(services, id, channel),
    services.channelRepository.messages.getMessage(channel.id, channel.lastMessageId),
    users.getRelationship(id, peer, RelationshipTypes.BLOCKED),
    users.getRelationship(peer, id, RelationshipTypes.BLOCKED),
    users.getRelationship(id, peer, RelationshipTypes.FRIEND),
  ]);
  if (!friend || blocked || reverse || message?.authorId !== peer ||
      message.channelId !== channel.id || message.id !== channel.lastMessageId || !unread) return false;

  // A Community friendship can outlive an OpenPak block or removal.
  // Check only otherwise deliverable messages. A failed check must not
  // delay another conversation or replay this message after an unblock.
  try {
    if (opDMQuiet(await users.findSettings(id), channel.lastMessageId)) return false;
    const sso = services.ssoService;
    const guild = await sso.singleCommunityService.getStockCommunityId();
    if (!guild) return false;
    const [recipient, sender, user, actor, subject] = await Promise.all([
      sso.guildRepository.getMember(guild,id),
      sso.guildRepository.getMember(guild,peer),
      users.findUnique(peer), opSubject(id), opSubject(peer),
    ]);
    if (!recipient || !sender || !user || user.isBot || isSignInRefused(user) ||
        !actor || !subject || actor === subject) return false;
    // The existing pair bridge checks both accounts and both block directions.
    const decision = await opRPC('/squad-pair',{actor,peer:subject});
    return decision.value === 'allow';
  } catch {
    return false;
  }
}

// The installation key follows the console profile across OpenPak relinks.
// Accept older installation-only grants exclusively for their original link.
function opHomeGrant(grants,link,digest) {
  const grant = grants?.[link + ':' + digest] ?? grants?.[digest];
  return grant?.link === link ? grant : null;
}

// Only the private device-poll socket advertises candidates. The browser
// sees a short-lived challenge, never a device key, account or link digest.
const opHomeCandidates = new Map();
function opHomeCandidate(link, digest) {
  const now = Date.now();
  for (const [key,item] of opHomeCandidates) {
    if (item.until <= now) opHomeCandidates.delete(key);
  }
  if (digest && opHomeCandidates.size < 1024) {
    const key = link + ':' + digest;
    const candidate = opHomeCandidates.get(key) ??
      {link,digest,challenge:opRandomBytes(16).toString('hex')};
    candidate.until = now + 90000;
    opHomeCandidates.set(key,candidate);
  }
  const matches = [...opHomeCandidates.values()].filter(item => item.link === link);
  return matches.length === 1 ? matches[0] : null;
}

export async function opHomeAlerts(ctx) {
  ctx.header('Cache-Control','private, no-store');
  const deny = () => ctx.body(null,403);
  const session = ctx.get('authSession'), user = ctx.get('user');
  if (!opSwitchReady || !opLoginEnabled || !user || !session || session.userId !== user.id ||
      session.isExpiredSsoSession() || user.isBot || isSignInRefused(user)) return deny();
  const size = Number(ctx.req.header('content-length'));
  if (!Number.isInteger(size) || size <= 0 || size > 17408 ||
      ctx.req.header('content-type') !== 'application/json') return deny();
  const data = await ctx.req.json().catch(() => null);
  if (!data || !['status','enable','disable'].includes(data.action) ||
      typeof data.proof !== 'string' || data.proof.length > 16384 ||
      !/^[\w-]+\.[\w-]+\.[\w-]+$/.test(data.proof)) return deny();
  const sub = await opSubject(user.id);
  if (!sub || !await opSessionAllowed(user.id)) return deny();
  const {value:link} = await opRPC('/switch-profile',{actor:sub,peer:data.proof,action:'home-alerts'});
  if (typeof link !== 'string' || !opSwitchDigest.test(link)) return deny();
  return opRun(async () => {
    await opLoad();
    const entry = opState.enrolled?.[sub];
    if (!entry || entry.denied || entry.id !== String(user.id) || opState.erasing?.[sub] ||
        session.isExpiredSsoSession()) return deny();
    const prior = opState.homeAlerts ?? {};
    const existing = Object.values(prior).find(record => record.sub === sub);
    const enabled = existing?.link === link;
    const candidate = opHomeCandidate(link);
    if (data.action === 'status') return ctx.json({enabled,challenge:enabled ? null : candidate?.challenge ?? null});
    if (data.action === 'enable' && (enabled || !candidate || data.challenge !== candidate.challenge ||
        opHomeGrant(prior,link,candidate.digest))) return deny();
    const next = Object.fromEntries(Object.entries(prior).filter(([,v]) => v.sub !== sub));
    if (data.action === 'enable') {
      next[link + ':' + candidate.digest] = {sub,link,grant:opRandomBytes(16).toString('hex')};
    }
    opState.homeAlerts = next;
    try {
      await opSave();
    } catch (error) {
      opState.homeAlerts = prior;
      throw error;
    }
    if (existing) opSwitchHeads.delete(existing.grant);
    for (const [key,item] of opHomeCandidates) if (item.link === link) opHomeCandidates.delete(key);
    return ctx.json({enabled:data.action === 'enable'});
  });
}

async function opSwitchSnapshot(services, account, digest, homeLink = null) {
  if (typeof digest !== 'string' || !opSwitchDigest.test(digest) ||
      typeof account !== 'string' || !account.length || account.length > 128) return null;
  await opRun(opLoad);
  const home = homeLink !== null;
  if (home) {
    if (typeof homeLink !== 'string' || !opSwitchDigest.test(homeLink)) return null;
    opHomeCandidate(homeLink,digest);
  }
  const current = () => home ? opHomeGrant(opState.homeAlerts,homeLink,digest) : opState.switchAlerts?.[digest];
  const record = current();
  if (!record) return null;
  const {sub, sid, grant} = record;
  const sso = services.ssoService;
  const id = await sso.ssoIdentityRepository.findUserId(opIssuer, sub);
  const entry = opState.enrolled?.[sub];
  if (!id || !entry || entry.denied || entry.id !== String(id) || await opSubject(id) !== sub ||
      (await opRPC('/switch-match',{actor:sub,peer:account})).value !== 'allow') return null;
  const guild = await sso.singleCommunityService.getStockCommunityId();
  if (!guild || !await sso.guildRepository.getMember(guild,id)) return null;
  const users = services.userRepository;
  const user = await users.findUnique(id);
  if (!user || isSignInRefused(user)) return null;
  const previous = opSwitchHeads.get(grant);
  const [channels, settings] = await Promise.all([users.listPrivateChannels(id), users.findGuildSettings(id,null)]);
  let head = previous ?? 0n;
  const fresh = [];
  for (const channel of channels) {
    if (channel.type !== ChannelTypes.DM || channel.guildId != null || !channel.lastMessageId) continue;
    if (channel.lastMessageId > head) head = channel.lastMessageId;
    if (previous !== undefined && channel.lastMessageId > previous) fresh.push(channel);
  }
  async function sessionActive() {
    if (home) return await opSessionAllowed(id);
    const sessions = await users.listAuthSessions(id);
    return sessions.some(s => s.userId === id && s.sessionIdHash.toString('base64url') === sid &&
      !s.isExpiredSsoSession());
  }
  let notify = false;
  for (const channel of fresh) {
    if (!await opSwitchUnread(services,id,channel,settings)) continue;
    if (!await sessionActive()) return null;
    if (await opDMStillUnread(services,id,channel)) { notify = true; break; }
  }
  if (!notify && !await sessionActive()) return null;
  if (current() !== record || entry.denied ||
      opSwitchHeads.get(grant) !== previous) return null;
  opSwitchHeads.set(grant, head);
  return grant + ':' + head.toString(16).padStart(16,'0') + ':' + (notify ? '1' : '0');
}

// A killed API process can leave its socket in the shared runtime directory.
// Only reclaim an unchanged, owned socket after a definitive connection refusal.
function opBindSwitchAlerts(server, path) {
  opBindRuntimeSocket(server, path, 'Switch alert', ready => {opSwitchReady = ready;});
}

function opBindRuntimeSocket(server, path, label, setReady) {
  const bind = () => server.listen(path, () => setReady(true));
  const unavailable = () => {
    setReady(false);
    getLogger().warn(label + ' socket unavailable');
  };
  server.on('error', unavailable);
  server.on('close', () => setReady(false));
  try {
    const old = opStat(path, {throwIfNoEntry:false});
    if (!old) return bind();
    if (!old.isSocket() || old.uid !== process.getuid()) return unavailable();
    const probe = opSwitchConnect({path});
    probe.setTimeout(500);
    probe.once('connect', () => {probe.destroy(); unavailable();});
    probe.once('timeout', () => {probe.destroy(); unavailable();});
    probe.once('error', error => {
      if (error.code !== 'ECONNREFUSED') return unavailable();
      try {
        const current = opStat(path);
        if (!current.isSocket() || current.uid !== old.uid || current.dev !== old.dev ||
            current.ino !== old.ino || current.ctimeMs !== old.ctimeMs) return unavailable();
        opSwitchUnlink(path);
        bind();
      } catch { unavailable(); }
    });
  } catch { unavailable(); }
}

function opStartSwitchAlerts() {
  if (JSON.parse(opReadConfig('/etc/fluxer/openpak-native.json','utf8')).switchAlerts !== true) return;
  const dir = '/run/openpak-switch';
  const info = opStat(dir);
  if (!info.isDirectory() || info.uid !== process.getuid() || (info.mode & 0o777) !== 0o700)
    throw Error('Invalid Switch socket directory');
  const server = opReviewerServer({maxHeaderSize:1024,requestTimeout:3000}, async (req,res) => {
    res.setHeader('Cache-Control','no-store');
    res.statusCode = 204;
    try {
      const home = req.url === '/v1/switch/home';
      if (req.method !== 'POST' || (!home && req.url !== '/v1/switch/snapshot') ||
          !(Number(req.headers['content-length']) <= 512)) return;
      let body = '';
      for await (const chunk of req) body += chunk;
      const data = JSON.parse(body);
      const context = createApiContext({requestId:crypto6.randomUUID(),clientIp:'127.0.0.1',
        userAgent:null,locale:null,blockedNetworkSignIn:null});
      const services = new RequestServices(context,null,createRequestCache());
      const value = await opSwitchSnapshot(services,data.account,data.installation_sha256,home ? (data.link_sha256 ?? '') : null);
      if (value) {res.statusCode = 200; res.write(value);}
    } catch { res.statusCode = 503; }
    finally { res.end(); }
  });
  opBindSwitchAlerts(server, dir + '/alerts.sock');
}

// Companion and Switch share unread policy, never device credentials.
// Bound in-flight work and coalesce concurrent sends to the same recipient.
const opCompanionPending = new Map();
async function opCompanionDM(channel, sender, message) {
  if (!opCompanionEnabled || channel.type !== ChannelTypes.DM || channel.guildId != null ||
      channel.recipientIds?.size !== 2 || !channel.recipientIds.has(sender) ||
      !message?.id || message.authorId !== sender || message.channelId !== channel.id) return;
  const id = [...channel.recipientIds].find(x => x !== sender);
  if (!id) return;
  // Retain only identifiers. A muted or already-read first DM must not
  // suppress an unread message from a different conversation.
  const dm = {id:channel.id,recipientIds:new Set([id,sender]),lastMessageId:message.id};
  const pending = opCompanionPending.get(id);
  if (pending) {
    const prior = pending.queue.get(dm.id) ?? (pending.current.id === dm.id ? pending.current : null);
    if (prior && prior.lastMessageId >= dm.lastMessageId) return;
    if (pending.queue.has(dm.id) || pending.queue.size < 8) pending.queue.set(dm.id,dm);
    return;
  }
  if (opCompanionPending.size >= 32) return;
  const batch = {current:dm,queue:new Map()};
  opCompanionPending.set(id,batch);
  try {
    // Limit both memory and work, even during a continuous stream of sends.
    for (let count = 0; count < 9 && opCompanionEnabled; count++) {
      let actor;
      try {
        actor = await opCompanionRecipient(id,batch.current);
      } catch {
        // A failed lookup must not block other conversations in this burst.
      }
      if (actor && opCompanionEnabled) {
        // Never repeat the signal if the bridge accepted it but lost its reply.
        await opRPC('/companion-alert',{actor});
        break;
      }
      const next = batch.queue.values().next().value;
      if (!next) break;
      batch.queue.delete(next.id);
      batch.current = next;
    }
  } finally {
    opCompanionPending.delete(id);
  }
}

async function opCompanionRecipient(id, dm) {
  const context = createApiContext({requestId:crypto6.randomUUID(),clientIp:'127.0.0.1',
    userAgent:null,locale:null,blockedNetworkSignIn:null});
  const services = new RequestServices(context,null,createRequestCache());
  const sub = await opSubject(id);
  if (!sub || !await opSessionAllowed(id)) return;
  const user = await services.userRepository.findUnique(id);
  if (!user || user.isBot || isSignInRefused(user)) return;
  const settings = await services.userRepository.findGuildSettings(id,null);
  if (!await opSwitchUnread(services,id,dm,settings)) return;
  if (await opSubject(id) !== sub || !await opSessionAllowed(id)) return;
  if (!await opDMStillUnread(services,id,dm)) return;
  return sub;
}
