# SPDX-License-Identifier: AGPL-3.0-or-later
"""Apply only to the official Fluxer 2026.1215.203449 API build."""

from pathlib import Path
import sys
import hashlib

raw = Path(sys.argv[1]).read_bytes()
if (
    hashlib.sha256(raw).hexdigest()
    != "d71a6df2995e69ae774f61f9e6cfd149454a1af36cfe7d1d5f5fdd2c18a0ee99"
):
    raise SystemExit("unexpected Fluxer API build")
s = raw.decode()
# The stock report service snapshots adjacent messages and their media.
# Only a guild channel may use that window. DMs require explicit selection.
report = "this.gatherMessageContext(channelId, messageId, author, authChannel)"
if s.count(report) != 1:
    raise SystemExit("unexpected Fluxer message reporting path")
s = s.replace(
    report,
    'this.gatherMessageContext(channelId, messageId, author, authChannel, channel.guildId ? "window" : "target")',
)
mobile = 'var SSO_MOBILE_CALLBACK_URI = "fluxer://auth/sso/callback";'
if s.count(mobile) != 1:
    raise SystemExit("unexpected mobile SSO callback")
s = s.replace(mobile, mobile.replace("fluxer://", "org.openpak.community://"))
# Our client sends the binding on both mobile login and reauthentication.
# Enforce the same account protections as browser sign-in.
for flag in ("MOBILE_REQUIRES_CLIENT_BINDING", "MOBILE_REQUIRES_SSO_SECOND_FACTOR"):
    setting = f"var {flag} = false;"
    if s.count(setting) != 1:
        raise SystemExit("unexpected mobile SSO policy")
    s = s.replace(setting, f"var {flag} = true;")
needle = "  if (!session?.isExpiredSsoSession()) return session;"
assert s.count(needle) == 1
s = s.replace(
    needle,
    "  if (session && opSock && opFile && !await opSessionAllowed(session.userId)) return null;\n"
    + needle,
)
# Directory reconciliation and interactive SSO are independent. Check the
# subject before provisioning, on pending MFA links, and before rejoining
# or issuing a session. Pin each insertion to the reviewed upstream code.
for anchor, subject in [
    ("    const claims = await this.resolveClaims(tokenResponse, config, statePayload.nonce);", "claims.sub"),
    ("  async bindSsoIdentity(user, sub, config) {", "sub"),
    ("  async joinCommunityAndSyncRoles(user, claims, config, requestCache) {", "claims.sub"),
    ("    await this.joinCommunityAndSyncRoles(user, claims, config, requestCache);", "claims.sub"),
]:
    if s.count(anchor) != 1:
        raise SystemExit("unexpected Community SSO boundary")
    s = s.replace(anchor, anchor + f"\n    await opCheckPendingErasure({subject});")
needle = "  async unlinkSignedInUser(user) {"
assert s.count(needle) == 1
s = s.replace(
    needle,
    needle
    + "\n    if (opSock && opFile && await opSubject(user.id)) throw new SsoRequiredError(SsoRequiredReasons.NO_ACCOUNT);",
)
if s.count("await sendProviderRequest({") != 3:
    raise SystemExit("unexpected OIDC provider calls")
s = s.replace("await sendProviderRequest({", "await opProvider({")


# Use the same post-verification hook for direct and second-factor logins.
def patch_avatar(old, new):
    global s
    if s.count(old) != 1:
        raise SystemExit("unexpected Fluxer avatar integration point")
    s = s.replace(old, new)


needle = '      preferredUsername: readTrimmedClaim(claims, "preferred_username")'
patch_avatar(needle, "      openpakAvatar: opAvatarClaim(config, idTokenSub, userInfo),\n" + needle)
needle = """      this.guildService.members,
      {
        userCacheService: getUserCacheService(),"""
patch_avatar(needle, needle + "\n        openpakAccount: () => this.userService.accountService,")
needle = """      await this.syncProviderUsername(user, claims);
    }"""
patch_avatar(needle, needle + "\n    await opImportAvatar(this, user, claims, config);")
# Recheck ownership and the empty slot after media processing. Avoid
# resubmitting the old banner alongside an avatar-only change.
needle = """  async update(params) {
    const { user, oldAuthSession, data, request, sudoContext, emailVerifiedViaToken = false } = params;"""
patch_avatar(needle, """  async update(params) {
    if (params.openpakEmptyProfile || (params.openpakSelf && params.data.avatar !== void 0 && !params.user.isBot)) {
      return opPictureWrite(params.user.id, async () => {
        const user = await this.apiContext.services.users.findUniqueAssert(params.user.id);
        if (user.id !== params.user.id || user.isBot) throw Error("Profile unavailable");
        if (params.openpakEmptyProfile && !await params.openpakEmptyProfile()) throw Error("Profile changed");
        if (params.openpakSelf && params.data.avatar === null) {
          const avatar = await opPresetPicture(user.id);
          return this.openpakUpdate({ ...params, user, data: { ...params.data, avatar }, openpakReset: true });
        }
        return this.openpakUpdate({ ...params, user });
      });
    }
    return this.openpakUpdate(params);
  }
  async openpakUpdate(params) {
    const { user, oldAuthSession, data, request, sudoContext, emailVerifiedViaToken = false } = params;""")
needle = "    const profileResult = await this.profileService.processProfileUpdates({ user, data });"
patch_avatar(needle, needle + """
    if (params.openpakEmptyProfile) {
      try {
        if (!await params.openpakEmptyProfile()) throw Error("Profile changed");
        delete profileResult.updates.banner_hash;
      } catch (error) {
        await this.profileService.rollbackAssetUploads(profileResult);
        throw error;
      }
    }""")
# Only an authenticated self-edit writes back. Internal picture imports,
# bots and guild-specific profile changes never enter this path.
needle = "    const { user: updatedUser, authSessionReplacement } = await this.userAccountService.update({"
patch_avatar(needle, needle + "\n      openpakSelf: authSession?.userId === user.id,")
needle = "      updatedUser = await this.userAccountRepository.patchUpsert(user.id, updates, user.toRow());"
patch_avatar(needle, """      if (params.openpakSelf && data.avatar !== void 0 && !user.isBot) {
        try {
          await opSavePicture(user.id, params.openpakReset ? null : data.avatar);
        } catch {
          await this.profileService.rollbackAssetUploads(profileResult);
          throw InputValidationError.fromCode("avatar", ValidationErrorCodes.INVALID_FORMAT);
        }
      }
""" + needle)
# The stock send service returns a cached message on a nonce retry. Mark
# only the fresh path, and respect Fluxer's own recipient suppression.
send_raw = Path(sys.argv[5]).read_bytes()
if hashlib.sha256(send_raw).hexdigest() != "6d3389ee5cbbc5106584e50a7b3ec723764c69fdd5ab12d9bebfae26f845bb6e":
    raise SystemExit("unexpected Fluxer message service build")
send = send_raw.decode()
fresh = """        return { message, authChannel };
      })
    });"""
if send.count(fresh) != 1 or send.count("existing: (message) => ({ message, authChannel }),") != 1:
    raise SystemExit("unexpected Fluxer message replay path")
send = send.replace(fresh, fresh.replace("authChannel }", "authChannel, openpakNotify: !suppressDelivery }"))
receive = """const { message, authChannel } = await this.channelService.messages.send.sendMessage({
      viewer: params.viewer,
      user: params.user,
      channelId: params.channelId,
      data: params.data,"""
if s.count(receive) != 1:
    raise SystemExit("unexpected Fluxer message response")
s = s.replace(receive, receive.replace("authChannel }", "authChannel, openpakNotify }"))
# Only hook the authenticated send path, after persistence and response shaping.
needle = """    const [shaped] = maskThreadArtifactsFor(params.viewer, authChannel.channel.guildId, [response]);
    return shaped ?? response;
  }
  async crosspostMessage(params) {"""
if s.count(needle) != 1:
    raise SystemExit("unexpected Fluxer DM send path")
s = s.replace(needle, needle.replace("    return shaped", """    if (openpakNotify === true && (shaped ?? response)) {
      opRememberRoom(authChannel.channel, params.user.id, message);
      void opCompanionDM(authChannel.channel, params.user.id, message).catch(() => {});
    }
    return shaped"""))
for module in ["transport.js", "provider.js", "access.js", "enrollment.js", "reconcile.js", "erasure.js", "reviewer.js", "switch-alerts.js", "switch-resume.js", "community-ingress.js", "direct-messages.js", "rotation-squads.mjs", "squad-api.js", "lobby-api.js"]:
    s += "\n" + Path(__file__).with_name(module).read_text()
# The entry point validates attachment tokens, OAuth and administrative keys
# separately from the normal user session and gateway authentication path.
entry = Path(sys.argv[3]).read_bytes()
if (
    hashlib.sha256(entry).hexdigest()
    != "724c20506dbf61e063e93a953d7057e1ac16a51bd03d8baa9d062e1372167860"
):
    raise SystemExit("unexpected API entry point")
entry = entry.decode()


def inject(old, new):
    global entry
    if entry.count(old) != 1:
        raise SystemExit("unexpected credential handler")
    entry = entry.replace(old, new)


inject("  getAuthSessionByToken,", "  getAuthSessionByToken, opCredentialAllowed, opStart, opWelcome, opLobbyRequest, opSquadRequest, opSwitchConsent, opSwitchHomeAlerts, opSwitchReadStates, opBindSwitchProfile, opResumeSwitchProfile, opSwitchLogin,")
subscribe = '  app.post(\n    "/users/@me/push/subscribe",'
inject(subscribe, """  app.post(
    "/auth/openpak/switch-login",
    RateLimitMiddleware(RateLimitConfigs.AUTH_HANDOFF_INITIATE),
    opSwitchLogin
  );
  app.post(
    "/auth/openpak/switch-resume",
    RateLimitMiddleware(RateLimitConfigs.AUTH_HANDOFF_INITIATE),
    opResumeSwitchProfile
  );
  app.post(
    "/users/@me/openpak/lobbies",
    RateLimitMiddleware(RateLimitConfigs.USER_PUSH_SUBSCRIBE),
    LoginRequired,
    DefaultUserOnly,
    opLobbyRequest
  );
  app.post(
    "/users/@me/openpak/squads",
    RateLimitMiddleware(RateLimitConfigs.USER_PUSH_SUBSCRIBE),
    LoginRequired,
    DefaultUserOnly,
    opSquadRequest
  );
  app.post(
    "/users/@me/openpak/welcome",
    RateLimitMiddleware(RateLimitConfigs.USER_PUSH_SUBSCRIBE),
    LoginRequired,
    DefaultUserOnly,
    opWelcome
  );
  app.post(
    "/users/@me/openpak/switch-resume",
    RateLimitMiddleware(RateLimitConfigs.USER_PUSH_SUBSCRIBE),
    LoginRequired,
    DefaultUserOnly,
    opBindSwitchProfile
  );
  app.post(
    "/users/@me/openpak/switch-alerts",
    RateLimitMiddleware(RateLimitConfigs.USER_PUSH_SUBSCRIBE),
    LoginRequired,
    DefaultUserOnly,
    opSwitchConsent
  );
  app.post(
    "/users/@me/openpak/switch-home-alerts",
    RateLimitMiddleware(RateLimitConfigs.USER_PUSH_SUBSCRIBE),
    LoginRequired,
    DefaultUserOnly,
    opSwitchHomeAlerts
  );
  app.get(
    "/users/@me/openpak/read-states",
    RateLimitMiddleware(RateLimitConfigs.USER_PUSH_SUBSCRIBE),
    LoginRequired,
    DefaultUserOnly,
    opSwitchReadStates
  );
""" + subscribe)
ready = '      logger3.info("API service initialization complete");'
inject(ready, ready + "\n      opStart();")
inject(
    "if (!user || isSignInRefused(user)) return;",
    "if (!user || isSignInRefused(user) || !await opCredentialAllowed(user.id)) return;",
)
inject(
    "if (accessToken && application && !(tokenUser && isSignInRefused(tokenUser)))",
    "if (accessToken && application && !(tokenUser && isSignInRefused(tokenUser)) && await opCredentialAllowed(accessToken.userId))",
)
inject(
    'if (apiKey) {\n      const user = await ctx.get("apiContext").services.users.findUnique(apiKey.createdById);',
    'if (apiKey && await opCredentialAllowed(apiKey.createdById)) {\n      const user = await ctx.get("apiContext").services.users.findUnique(apiKey.createdById);',
)
s += "\nexport async function opCredentialAllowed(id){return !opSock || !opFile || await opSessionAllowed(id);}\n"
Path(sys.argv[2]).write_text(s)
Path(sys.argv[4]).write_text(entry)
Path(sys.argv[6]).write_text(send)
