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

// Per-Switch-profile notification toggle for HOME/in-game banners.
// Enabled by default; toggling off scopes solely to the verified Switch link
// digest without affecting other profiles or desktop/mobile Community status.
export async function opSwitchHomeAlerts(ctx) {
  ctx.header('Cache-Control', 'private, no-store');
  if (!opSwitchReady) return ctx.body(null, 404);
  const session = ctx.get('authSession');
  const user = ctx.get('user');
  if (!session || !user || session.userId !== user.id || session.isExpiredSsoSession())
    return ctx.body(null, 403);
  const size = Number(ctx.req.header('content-length'));
  if (!Number.isInteger(size) || size <= 0 || size > 17408 ||
      ctx.req.header('content-type') !== 'application/json') return ctx.body(null, 400);
  const data = await ctx.req.json().catch(() => null);
  if (!data || Object.keys(data).length !== 2 || typeof data.enabled !== 'boolean' ||
      typeof data.proof !== 'string' || data.proof.length > 16384 ||
      !/^[\w-]+\.[\w-]+\.[\w-]+$/.test(data.proof)) return ctx.body(null, 400);
  const sub = await opSubject(user.id);
  if (!sub || !await opSessionAllowed(user.id)) return ctx.body(null, 403);
  let link;
  try {
    ({value: link} = await opRPC('/switch-profile', {actor: sub, peer: data.proof, action: 'home-alerts'}));
  } catch (error) {
    return ctx.body(null, error?.status === 403 ? 403 : 503);
  }
  if (typeof link !== 'string' || !opSwitchDigest.test(link)) return ctx.body(null, 403);
  return opRun(async () => {
    await opLoad();
    if (opState.erasing?.[sub]) return ctx.body(null, 403);
    const muted = opState.switchHomeMuted ?? {};
    const next = {...muted};
    if (data.enabled) delete next[link];
    else next[link] = true;
    opState.switchHomeMuted = next;
    try {
      await opSave();
    } catch (error) {
      opState.switchHomeMuted = muted;
      return ctx.body(null, 503);
    }
    return ctx.json({enabled: data.enabled});
  });
}

// Return read-state message IDs and cross-tab unread flags for the signed-in
// user's DMs and shared Switch Chat rooms so chat-lite can mark unread rows.
export async function opSwitchReadStates(ctx) {
  ctx.header('Cache-Control', 'private, no-store');
  const session = ctx.get('authSession');
  const user = ctx.get('user');
  if (!session || !user || session.userId !== user.id || session.isExpiredSsoSession())
    return ctx.body(null, 403);
  const services = new RequestServices(ctx.get('apiContext'), null, createRequestCache());
  const [dms, member] = await Promise.all([
    services.userRepository.listPrivateChannels(user.id).catch(() => []),
    services.ssoService.guildRepository.getMember(opChatGuild, user.id).catch(() => null),
  ]);
  const targets = [];
  for (const ch of dms) {
    if (ch?.type === ChannelTypes.DM && ch.guildId == null && ch.id) {
      targets.push({id: ch.id, last: ch.lastMessageId ?? 0n, dm: true});
    }
  }
  if (member) {
    const rooms = await Promise.all(
      [...opChatRooms].map(room => services.channelRepository.channelData.findUnique(room).catch(() => null))
    );
    for (const ch of rooms) {
      if (ch?.guildId === opChatGuild && ch.type === ChannelTypes.GUILD_TEXT && opChatRooms.has(ch.id)) {
        targets.push({id: ch.id, last: ch.lastMessageId ?? 0n, dm: false});
      }
    }
  }
  const states = await Promise.all(
    targets.map(t => services.readStateService.getReadState(user.id, t.id).catch(() => null))
  );
  const read_states = {};
  let dm_unread = false, room_unread = false;
  for (let i = 0; i < targets.length; i++) {
    const t = targets[i];
    const lastRead = states[i]?.lastMessageId ?? 0n;
    if (lastRead > 0n) read_states[String(t.id)] = String(lastRead);
    if (t.last > 0n && lastRead < t.last) {
      if (t.dm) dm_unread = true;
      else room_unread = true;
    }
  }
  return ctx.json({read_states, dm_unread, room_unread});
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

async function opSwitchUnread(services, id, channel, settings, detail = null, home = false) {
  const users = services.userRepository;
  const override = settings?.channelOverrides?.get(channel.id);
  const muted = opDMMuted(override, channel.lastMessageId);
  if (opDMMuted(settings, channel.lastMessageId) || (muted && !home) ||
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
  // Respect silent sends on every destination. Only HOME follows Community's
  // direct-mention exception for a muted conversation. Never parse the body.
  if ((message.flags & MessageFlags.SUPPRESS_NOTIFICATIONS) ||
      (muted && !message.mentionedUserIds?.has(id))) return false;

  // A Community friendship can outlive an OpenPak block or removal.
  // Check only otherwise deliverable messages. A failed check must not
  // delay another conversation or replay this message after an unblock.
  // Switch HOME alerts ignore desktop/phone DND and use their own per-profile toggle.
  try {
    if (!home && opDMQuiet(await users.findSettings(id), channel.lastMessageId)) return false;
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
    if (decision.value !== 'allow') return false;
    if (detail) {
      const avatar = await opRPC('/switch-avatar',{actor,peer:subject}).catch(()=>null);
      detail.avatar = /^[0-9a-f]{16}$/.test(avatar?.value) ? avatar.value : '0000000000000000';
      detail.name = String(user.globalName || user.username || 'Friend').slice(0,48);
      detail.text = String(message.content || (message.attachments?.length ? '[attachment]' : 'New message')).slice(0,96);
    }
    return true;
  } catch {
    return false;
  }
}

// Match the text channels in the HOME client. Retain only recent IDs, never
// bodies, mentions or player lists. New installations start at the current tip.
const opChatGuild = 1582520607717720065n;
const opChatRooms = new Set([1587104639143116800n,1582521326030028826n,1582521326030028824n,
  1582521326030028828n,1582521326030028830n,1582521679265923072n,
  1582521679265923074n,1587104193372487680n]);
const opRoomEvents = [];
let opRoomSequence = 0;
function opRememberRoom(channel, sender, message) {
  if (channel?.guildId !== opChatGuild || channel.type !== ChannelTypes.GUILD_TEXT ||
      !opChatRooms.has(channel.id) || message?.channelId !== channel.id ||
      typeof message.id !== 'bigint' || message.authorId !== sender ||
      message.flags & MessageFlags.SUPPRESS_NOTIFICATIONS) return;
  opRoomEvents.unshift({room:channel.id,id:message.id,seq:++opRoomSequence});
  if (opRoomEvents.length > 32) opRoomEvents.pop();
}

function opRoomAllows(settings, channel, fallback, messageId, mentioned) {
  const local = settings?.channelOverrides?.get(channel.id);
  const category = settings?.channelOverrides?.get(channel.parentId);
  const rules = [local,category,settings];
  const level = rules.map(value=>value?.messageNotifications)
    .find(value=>value != null && value !== 3) ?? fallback;
  if (level !== 0 && level !== 1) return false;
  return mentioned || (level === 0 && !rules.some(rule=>opDMMuted(rule,messageId)));
}

async function opRoomPreview(services, id, guild, events) {
  if (guild !== opChatGuild || !events.length) return null;
  const users = services.userRepository;
  const repo = services.ssoService.guildRepository;
  const [settings,community] = await Promise.all([
    users.findGuildSettings(id,guild),repo.findUnique(guild),
  ]);
  if (community?.id !== guild) return null;
  const viewer = {kind:'user',userId:id,bot:false,capable:false};
  const requestCache = createRequestCache();
  const checked = new Set();
  for (const {room} of events) {
    if (checked.has(room)) continue;
    checked.add(room);
    try {
      const channel = await services.channelRepository.channelData.findUnique(room);
      if (channel?.guildId !== guild || channel.id !== room || channel.type !== ChannelTypes.GUILD_TEXT) continue;
      // Use the reader's normal authorized history, including visibility and
      // history cutoffs. A room ID alone never authorizes a preview.
      const rows = await services.messageRequestService.listMessages({viewer,userId:id,
        channelId:room,query:{limit:25},requestCache,includeSaved:false});
      for (const event of events) {
        if (event.room !== room) continue;
        const row = rows.find(m=>m.id === String(event.id) && m.channel_id === String(room));
        if (!row || row.author?.bot || !/^[1-9][0-9]{0,18}$/.test(row.author?.id) ||
            row.flags & MessageFlags.SUPPRESS_NOTIFICATIONS ||
            !opRoomAllows(settings,channel,community.defaultMessageNotifications,event.id,
              row.mentions?.some(m=>m.id === String(id)))) continue;
        const peer = BigInt(row.author.id);
        const unread = {id:room,lastMessageId:event.id};
        if (peer === id || !await opDMStillUnread(services,id,unread)) continue;
        const [sender,member,blocked,reverse,actor,subject] = await Promise.all([
          users.findUnique(peer),repo.getMember(guild,peer),
          users.getRelationship(id,peer,RelationshipTypes.BLOCKED),
          users.getRelationship(peer,id,RelationshipTypes.BLOCKED),opSubject(id),opSubject(peer),
        ]);
        if (!sender || sender.isBot || isSignInRefused(sender) || !member || blocked || reverse ||
            !actor || !subject || actor === subject ||
            (await opRPC('/squad-pair',{actor,peer:subject})).value !== 'allow') continue;
        const avatar = await opRPC('/switch-avatar',{actor,peer:subject}).catch(()=>null);
        const body = row.content || (row.attachments?.length ? '[attachment]' : 'New message');
        return {unread,detail:{
          name:String(sender.globalName || sender.username || 'Player').slice(0,48),
          avatar:/^[0-9a-f]{16}$/.test(avatar?.value) ? avatar.value : '0000000000000000',
          text:('#'+String(channel.name || 'chat').slice(0,24)+' '+body).slice(0,96),
        }};
      }
    } catch { continue; }
  }
  return null;
}

// HOME follows the verified active link. Keep only a bounded, volatile
// cursor per link and installation. Eviction or relinking seeds silently.
const opPlaying = new Map();
async function opSwitchSnapshot(services, account, digest, homeLink = null, preview = false) {
  if (typeof digest !== 'string' || !opSwitchDigest.test(digest) ||
      typeof account !== 'string' || !account.length || account.length > 128) return null;
  await opRun(opLoad);
  const home = homeLink !== null;
  const key = home ? homeLink + ':' + digest : '';
  if (home) {
    if (typeof homeLink !== 'string' || !opSwitchDigest.test(homeLink)) return null;
    const {value:sub} = await opRPC('/switch-playing',{peer:account,action:homeLink});
    if (!sub || !opState.enrolled?.[sub] || opState.erasing?.[sub]) return null;
    const prior = opPlaying.get(key);
    if (prior && prior.sub !== sub) return null;
    if (opPlaying.size >= 4096 && !prior) {
      const oldest = opPlaying.keys().next().value;
      opSwitchHeads.delete(opPlaying.get(oldest).grant);
      opPlaying.delete(oldest);
    }
    opPlaying.delete(key);
    opPlaying.set(key,prior ?? {sub,grant:opRandomBytes(16).toString('hex')});
  }
  const current = () => home ? opPlaying.get(key) : opState.switchAlerts?.[digest];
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
  const roomTip = opRoomSequence;
  const lastRoom = record.roomTip;
  const pending = home && preview && lastRoom !== undefined ?
    opRoomEvents.filter(event => event.seq > lastRoom) : [];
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
  const homeMuted = home && opState.switchHomeMuted?.[homeLink] === true;
  const detail = home && preview ? {} : null;
  if (!homeMuted) {
    if (detail) fresh.sort((a,b)=>a.lastMessageId>b.lastMessageId?-1:1);
    for (const channel of fresh) {
      if (!await opSwitchUnread(services,id,channel,settings,detail,home)) continue;
      if (!await sessionActive()) return null;
      if (await opDMStillUnread(services,id,channel)) { notify = true; break; }
    }
    // DMs take priority. One console poll can show at most one banner.
    if (!notify) {
      const candidate = pending.length ?
        await opRoomPreview(services,id,guild,pending).catch(()=>null) : null;
      if (!await sessionActive()) return null;
      if (candidate && await opDMStillUnread(services,id,candidate.unread)) {
        Object.assign(detail,candidate.detail);
        notify = true;
      }
    }
  }
  if (current() !== record || entry.denied || record.roomTip !== lastRoom ||
      opSwitchHeads.get(grant) !== previous) return null;
  opSwitchHeads.set(grant, head);
  // Keep the DM cursor separate. A room send cannot skip a delayed DM,
  // and a denied room must not expose its message ID to a console.
  if (home) {
    record.roomTip = roomTip;
    record.sequence = (record.sequence ?? 0n) + (notify ? 1n : 0n);
  }
  const signal = grant + ':' + (home ? record.sequence : head).toString(16).padStart(16,'0') + ':' + (notify ? '1' : '0');
  return detail && notify ? JSON.stringify({signal,...detail}) : signal;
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
      const value = await opSwitchSnapshot(services,data.account,data.installation_sha256,home ? (data.link_sha256 ?? '') : null, data.preview === '1');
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
