// SPDX-License-Identifier: AGPL-3.0-or-later
import {createHash as opResumeHash} from 'node:crypto';

// The console stores an encrypted, previously approved Fluxer session. The
// server stores its separate unlock key and a digest of a random installation
// secret. Neither the session nor the console ID token is copied into state.
async function opSwitchUnlock(ctx, bind) {
  ctx.header('Cache-Control', 'private, no-store');
  if (!opStarted || opResumeEnabled !== true) return ctx.body(null, 404);
  const deny = () => ctx.body(null, 403);
  const size = Number(ctx.req.header('content-length'));
  if (!Number.isInteger(size) || size <= 0 || size > 17408 ||
      ctx.req.header('content-type') !== 'application/json') return deny();
  const data = await ctx.req.json().catch(() => null);
  if (!data || typeof data.proof !== 'string' || data.proof.length > 16384 ||
      !/^[\w-]+\.[\w-]+\.[\w-]+$/.test(data.proof) ||
      typeof data.installation !== 'string' || !opSwitchDigest.test(data.installation)) return deny();
  const digest = opResumeHash('sha256').update(data.installation).digest('hex');
  try {
    await opRun(opLoad);
    const prior = opState.switchResume?.[digest];
    if (bind ? !!prior : !prior) return deny();
    const session = ctx.get('authSession');
    const actor = ctx.get('user');
    if (bind && (!session || !actor || session.userId !== actor.id || session.isExpiredSsoSession())) return deny();
    const sub = bind ? await opSubject(actor.id) : prior.sub;
    if (!sub) return deny();
    const sso = ctx.get('ssoService');
    const id = await sso.ssoIdentityRepository.findUserId(opIssuer, sub);
    const entry = opState.enrolled?.[sub];
    if (!id || (bind && id !== actor.id) || !entry || entry.denied || entry.id !== String(id) ||
        await opSubject(id) !== sub || !await opSessionAllowed(id)) return deny();
    const {value:link} = await opRPC('/switch-profile', {actor:sub, peer:data.proof});
    if (typeof link !== 'string' || !opSwitchDigest.test(link) || (!bind && link !== prior.link)) return deny();
    const guild = await sso.singleCommunityService.getStockCommunityId();
    if (!guild || !await sso.guildRepository.getMember(guild,id)) return deny();
    const users = ctx.get('userRepository');
    const user = await users.findUnique(id);
    if (!user || isSignInRefused(user)) return deny();
    const sid = bind ? session.sessionIdHash.toString('base64url') : prior.sid;
    const live = new Set((await users.listAuthSessions(id))
      .filter(s => s.userId === id && !s.isExpiredSsoSession())
      .map(s => s.sessionIdHash.toString('base64url')));
    if (!sid || !live.has(sid)) return deny();
    return await opRun(async () => {
      const grants = opState.switchResume ?? {};
      if (grants[digest] !== prior || opState.enrolled[sub] !== entry || entry.denied) return deny();
      if (!bind) return ctx.json({key:prior.key});
      const next = {...grants};
      let active = 0;
      for (const [k,v] of Object.entries(grants)) {
        if (v.sub !== sub) continue;
        if (!live.has(v.sid) || v.sid === sid) delete next[k];
        else active++;
      }
      if (active >= 8) return ctx.body(null, 409);
      const key = opRandomBytes(32).toString('hex');
      next[digest] = {sub, sid, link, key};
      opState.switchResume = next;
      try { await opSave(); }
      catch (error) { opState.switchResume = grants; throw error; }
      return ctx.json({key});
    });
  } catch { return ctx.body(null, 503); }
}
export async function opBindSwitchProfile(ctx) { return opSwitchUnlock(ctx, true); }
export async function opResumeSwitchProfile(ctx) { return opSwitchUnlock(ctx, false); }

// A Switch player is selected locally. Only the private identity provider
// decides which enrolled subject the signed console proof represents.
export async function opSwitchLogin(ctx) {
  ctx.header('Cache-Control', 'private, no-store');
  if (!opStarted || opLoginEnabled !== true) return ctx.body(null, 404);
  const size = Number(ctx.req.header('content-length'));
  if (!Number.isInteger(size) || size <= 0 || size > 17408 ||
      ctx.req.header('content-type') !== 'application/json') return ctx.body(null, 400);
  const data = await ctx.req.json().catch(() => null);
  if (!data || Object.keys(data).length !== 1 || typeof data.proof !== 'string' ||
      data.proof.length > 16384 || !/^[\w-]+\.[\w-]+\.[\w-]+$/.test(data.proof))
    return ctx.body(null, 400);
  // Use fixed stages only. Never log the request, claims, account or response.
  const refused = stage => {
    getLogger().warn({stage}, 'Community console sign-in refused');
    return ctx.body(null, 403);
  };
  let stage = 'directory';
  try {
    const {value:sub, link, theme} = await opRPC('/switch-login', {peer:data.proof});
    if (typeof sub !== 'string' || !/^[A-Za-z0-9_-]{43}$/.test(sub)) return refused('subject');
    stage = 'configuration';
    const sso = ctx.get('ssoService');
    const config = await sso.requireReadyConfig();
    if (config.providerId !== opIssuer || config.allowedEmailDomains.length) return refused('configuration');
    stage = 'identity';
    const id = await sso.ssoIdentityRepository.findUserId(opIssuer, sub);
    if (!id || await opSubject(id) !== sub) return refused('identity');
    stage = 'access';
    if (!await opSessionAllowed(id)) return refused('access');
    stage = 'membership';
    const guild = await sso.singleCommunityService.getStockCommunityId();
    if (!guild || !await sso.guildRepository.getMember(guild,id)) return refused('membership');
    stage = 'account';
    let user = await ctx.get('userRepository').findUnique(id);
    if (!user || user.id !== id || user.isBot || isSignInRefused(user)) return refused('account');
    stage = 'second-factor';
    if (await sso.hasSecondFactor(user)) return refused('second-factor');
    stage = 'messaging';
    user = await opMessagingUser(user,sso,ctx.get('rpcService'),ctx.get('requestCache'));
    if (!user) return refused(stage);
    stage = 'session';
    const [token] = await createAuthSession(sso.apiContext, {
      user, origin:resolveSessionOrigin(sso.apiContext, ctx.req.raw), authMethod:'sso',
    });
    let switch_alerts = true;
    if (typeof link === 'string' && /^[0-9a-f]{64}$/.test(link) && typeof opState !== 'undefined') {
      switch_alerts = !opState?.switchHomeMuted?.[link];
    }
    const reply = {user_id:String(id),token,switch_alerts};
    if (theme && typeof theme === 'object' && !Array.isArray(theme)) reply.theme = theme;
    return ctx.json(reply);
  } catch (error) {
    return error?.status === 403 ? refused(stage) : ctx.body(null, 503);
  }
}
