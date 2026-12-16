# SPDX-License-Identifier: AGPL-3.0-or-later
"""Apply to the published OpenPak avatar overlay, never to a different API version."""

from pathlib import Path
import sys
import hashlib

raw = Path(sys.argv[1]).read_bytes()
if (
    hashlib.sha256(raw).hexdigest()
    != "aa31c16f547f09123fa326327d91693c12cebc4267bf200854476019b853f764"
):
    raise SystemExit("unexpected avatar API build")
s = raw.decode()
a = s.index(
    "  async sendFriendRequest({\n    userId,\n    targetId,\n    staffForceAccept,"
)
b = s.index("  async blockUser({", a)
t = (
    s[a:b]
    .replace("    staffForceAccept,", "    fromSnapshot = false, staffForceAccept,", 1)
    .replace(
        "    targetRequestConfirmed = false",
        "    fromSnapshot = false,targetRequestConfirmed = false",
        1,
    )
)
t = t.replace(
    "    const requestRelationship = await this.createFriendRequest",
    '    if(!fromSnapshot) await opChange(userId,targetId,"request");\n    const requestRelationship = await this.createFriendRequest',
)
t = t.replace(
    "    const [userRelationship, targetRelationship] = await this.upsertMutualFriendship",
    '    if(!fromSnapshot) await opChange(userId,targetId,"accept");\n    const [userRelationship, targetRelationship] = await this.upsertMutualFriendship',
)
assert t.count("opChange(") == 2
pending = "    if (pendingRequestFromTarget) {"
assert t.count(pending) == 1
t = t.replace(
    pending, pending + '\n      if(fromSnapshot) throw Error("concurrent request");'
)
s = s[:a] + t + s[b:]
s = s.replace(
    "    const relationshipType = existingRelationship.type;",
    """    const relationshipType = existingRelationship.type;
    if(relationshipType!==RelationshipTypes.BLOCKED){
      await opChange(userId,targetId,friend?"remove":incoming?"decline":"cancel");
      if(opSock && opFile && incoming && await opSubject(userId) && await opSubject(targetId)){
       await this.deleteFriendRequest(targetId,userId);
       await this.dispatchRelationshipRemove({userId,targetId:targetId.toString()});
       await this.dispatchRelationshipRemove({userId:targetId,targetId:userId.toString()});
       return;
      }
    }""",
    1,
)

needle = "    return this.cachedSsoService;"
assert s.count(needle) == 1
s = s.replace(
    needle,
    "    if(opSock && opFile)opStart(this.cachedSsoService,this.userService.relationshipService,()=>this.messageRequestService);\n"
    + needle,
)
needle = "  if (!session?.isExpiredSsoSession()) return session;"
assert s.count(needle) == 1
s = s.replace(
    needle,
    "  if (session && opSock && opFile && !await opSessionAllowed(session.userId)) return null;\n"
    + needle,
)
needle = "  async unlinkSignedInUser(user) {"
assert s.count(needle) == 1
s = s.replace(
    needle,
    needle
    + "\n    if (opSock && opFile && await opSubject(user.id)) throw new SsoRequiredError(SsoRequiredReasons.NO_ACCOUNT);",
)
needle = '    if (parsed && this.routeStageParticipant("join", participant, parsed, roomName, apiKey)) {'
assert s.count(needle) == 1
s = s.replace(
    needle,
    """    if (parsed && !await opCredentialAllowed(parsed.context.userId,true)) {
      await this.removeJoinedParticipant(
        await this.locateJoinedParticipant({ apiKey, roomName, identity: participant.identity, metadata }),
        "rejected"
      );
      return;
    }
"""
    + needle,
)
needle = "  async getVoiceToken(params) {"
assert s.count(needle) == 1
s = s.replace(
    needle,
    needle
    + "\n    if (!await opCredentialAllowed(params.userId,true)) throw new MissingPermissionsError();",
)
needle = "const p2pDecision = params.p2p && !stage"
assert s.count(needle) == 1
s = s.replace(needle, "const p2pDecision = !(opSock && opFile) && params.p2p && !stage")
needle = 'if (!user) {\n        denied.set(request.connectionId, "token_failed");'
assert s.count(needle) == 1
s = s.replace(
    needle,
    needle.replace("!user", "!user || !await opCredentialAllowed(request.userId,true)"),
)
# Only decorate the authorized HTTP profile, never a partial user or DB row.
needle = "    const guildMemberProfile = mapGuildMemberToProfileResponse(profile.guildMemberDomain ?? null, {"
assert s.count(needle) == 1
at = s.index(needle)
end = s.index("  async previewProfileBadges(", at)
section = s[at:end]
assert section.count("user_profile: userProfile,") == 1
section = section.replace("user_profile: userProfile,", """user_profile: await opFriendProfile(params.openpakContext, params.currentUserId, profileUser,
        userProfile, restrictProfile || hidden),""")
s = s[:at] + section + s[end:]
for module in [
    "config.js",
    "transport.js",
    "access.js",
    "activity.js",
    "profile.js",
    "menus.js",
    "calendar.js",
    "game-controls.js",
    "group-controls.js",
    "tickets.js",
    "home.js",
    "reports.js",
    "roles.js",
    "voice.js",
    "enrollment.js",
    "reconcile.js",
]:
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


# Never expose a directory-owned role in the stock pick-your-roles UI.
add_self = 'await ctx.get("guildService").selfAssignableRoles.addRoleToSelf('
inject(add_self, 'if (opDirectoryRole(guildId, roleId)) throw new MissingPermissionsError();\n      ' + add_self)
update_sections = 'return ctx.json(\n        await ctx.get("guildService").selfAssignableRoles.updateSections('
inject(update_sections, 'if (data.sections.some(section => section.roles.some(role => opDirectoryRole(guildId, role.id)))) throw new MissingPermissionsError();\n      ' + update_sections)
inject("await userAccountRequestService.getUserProfile({", "await userAccountRequestService.getUserProfile({openpakContext:ctx,")
inject("  getAuthSessionByToken,", "  getAuthSessionByToken, opCredentialAllowed, opActivityResponse, opPrivateReaction, opGameReport, opDirectoryRole,")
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
s += "\nexport async function opCredentialAllowed(id,voice=false){return !opSock || !opFile || await opSessionAllowed(id,voice);}\n"
# Wrap the HTTP return value only, after permissions, visibility filtering
# and thread shaping. Internal reads and gateway fan-out remain neutral.
for method, mode in [("listMessages", "list"), ("listMessagesBulk", "bulk"), ("getMessage", "one")]:
    start = 'await messageRequestService.' + method + '({'
    if entry.count(start) != 1:
        raise SystemExit("unexpected activity controller")
    pos = entry.index(start)
    end = entry.index("\n      );", pos)
    expression = entry[pos:end]
    if not expression.endswith("})"):
        raise SystemExit("unexpected activity result")
    inject(expression, 'await opActivityResponse(ctx, ' + expression + ', "' + mode + '")')
start = entry.index("const response = await messageRequestService.sendMessage({")
end = entry.index("return ctx.json(response);", start)
send = entry[start:end]
inject(send, send + """try {
        await opGameReport(ctx, response, validatedData, requireRequestClientIp, attachStoredFiles);
      } catch {
        // The original message has already been accepted. Do not retry it.
        console.warn("OpenPak game report unavailable");
      }
      """)
# Only after the stock service has accepted the current user's own reaction.
at = entry.index('await ctx.get("channelService").interactions.addReaction({')
end = entry.index("      return ctx.body(null, 204);", at)
reaction = entry[at:end]
inject(reaction, reaction + """      try {
        await opPrivateReaction(ctx,channelId,messageId,emoji,requireRequestClientIp,attachStoredFiles, () => {
          assertTierAllows(ctx.get("user"), TierGatedActions.MESSAGE, NO_TIER_CONTEXT);
          return viewerFromCtx(ctx);
        });
      } catch {
        console.warn("OpenPak private action unavailable");
      }
""")
s += "\nexport { opActivityResponse, opPrivateReaction, opGameReport, opDirectoryRole };\n"
Path(sys.argv[2]).write_text(s)
Path(sys.argv[4]).write_text(entry)
