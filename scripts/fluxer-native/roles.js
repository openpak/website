// SPDX-License-Identifier: AGPL-3.0-or-later
// These dedicated roles are owned by the directory. All other roles,
// especially the server's manual administrator role, are out of scope.
function opRoleConfig(settings) {
  const valid = (value) => typeof value === 'string' && /^[1-9][0-9]{0,19}$/.test(value) &&
    BigInt(value) <= 18446744073709551615n;
  const guild = settings.FLUXER_ROLE_GUILD;
  const roles = new Map();
  for (const [key, name] of [['developer','OpenPak Developer'], ['moderator','OpenPak Moderator'], ['admin','OpenPak Admin']]) {
    const id = settings['FLUXER_ROLE_' + key.toUpperCase()];
    if (id === undefined) continue;
    if (!valid(guild) || !valid(id) || id === guild || roles.has(id))
      throw Error('Invalid OpenPak role mapping');
    roles.set(id, { key, name });
  }
  if (!roles.size) return null;
  const mode = settings.FLUXER_ROLE_MODE;
  if (mode !== 'sync' && mode !== 'revoke') throw Error('Invalid OpenPak role mode');
  return { guild, roles, mode };
}
const opRoleSettings = opRoleConfig(opSettings);

function opDirectoryRole(guildId, roleId) {
  return opRoleSettings?.guild === String(guildId) && opRoleSettings.roles.has(String(roleId));
}

async function opRoleSweep(service, settings) {
  const guildId = await service.singleCommunityService.getStockCommunityId();
  if (!guildId || String(guildId) !== settings.guild) throw Error('Role guild mismatch');
  const repo = service.guildRepository;
  const roles = await repo.listRoles(guildId);
  await opRun(opLoad);
  // A name alone cannot identify a renamed role after a restart. Remember
  // only IDs that passed the initial checks in this specific community.
  const verified = opState.staffRoles?.[settings.guild] ?? {};
  const newlyVerified = {};
  const managed = new Set();
  const safe = new Map();
  let failed = 0, changed = 0;
  let selectable;
  try {
    const guild = await repo.findUnique(guildId);
    selectable = new Set(guild.selfAssignableRoleSections.flatMap(
      section => section.roles.map(role => String(role.roleId))));
  } catch {
    // No new grants when the self-assignment configuration is unavailable.
    failed++;
  }
  for (const [id, spec] of settings.roles) {
    const role = roles.find((r) => String(r.id) === id);
    const known = verified[id] === spec.key;
    if (!role || role.name !== spec.name) {
      if (role && known) managed.add(role.id);
      failed++;
      continue;
    }
    managed.add(role.id);
    // Permission drift must not elevate the next recipient.
    if (role.permissions !== 0n || !selectable || selectable.has(id)) {
      failed++;
      continue;
    }
    safe.set(spec.key, role.id);
    if (!known) newlyVerified[id] = spec.key;
  }
  if (!managed.size) throw Error('No matching dedicated roles');
  if (Object.keys(newlyVerified).length) {
    try {
      await opRun(async () => {
        const previous = opState.staffRoles;
        opState.staffRoles = {...previous, [settings.guild]: {...verified, ...newlyVerified}};
        try { await opSave(); }
        catch (error) {
          opState.staffRoles = previous;
          throw error;
        }
      });
    } catch {
      safe.clear();
      failed++;
    }
  }
  const wanted = new Map();
  if (settings.mode === 'sync') {
    try {
      const config = await service.requireReadyConfig();
      if (config.providerId !== opIssuer ||
          config.groupRoleMappings.some(({roleId}) => settings.roles.has(String(roleId))))
        throw Error('Conflicting staff role authority');
      const {grants} = await opRPC('/staff-roles');
      if (!grants || typeof grants !== 'object' || Array.isArray(grants)) throw Error('Invalid grants');
      for (const [sub, keys] of Object.entries(grants)) {
        const entry = opState.enrolled?.[sub];
        if (!entry || entry.denied || !Array.isArray(keys) || !/^[a-zA-Z0-9_-]{43}$/.test(sub)) continue;
        const ids = new Set(keys.filter((key) => safe.has(key)).map((key) => safe.get(key)));
        if (ids.size) wanted.set(entry.id, {sub, ids});
      }
    } catch {
      // Losing the authority must never extend staff access.
      wanted.clear();
      failed++;
    }
  }
  const members = await repo.listMembers(guildId);
  for (const member of members) {
    const targetId = member.userId;
    const grant = wanted.get(String(targetId));
    const current = [...member.roleIds].filter((id) => managed.has(id));
    if (!current.length && !grant) continue;
    let desired = new Set();
    if (grant) {
      try {
        if (await opSubject(targetId) === grant.sub &&
            await service.ssoIdentityRepository.findUserId(opIssuer, grant.sub) === targetId &&
            opState.enrolled[grant.sub]?.id === String(targetId) && !opState.enrolled[grant.sub].denied) desired = grant.ids;
      } catch {
        failed++;
      }
    }
    if (current.length === desired.size && current.every((id) => desired.has(id))) continue;
    try {
      await service.guildMemberService.systemSyncManagedRoles({
        guildId, targetId, managedRoleIds: managed, grantedRoleIds: desired,
        recordAudit: true, requestCache: createRequestCache(),
      });
      changed++;
    } catch {
      failed++;
      if (current.some((id) => !desired.has(id))) {
        await service.apiContext.services.gateway.terminateAllSessionsForUser({userId:targetId}).catch(() => {});
      }
    }
  }
  return {changed, failed};
}

async function opRoleWatch(service) {
  if (!opRoleSettings) return;
  try {
    const result = await opRoleSweep(service, opRoleSettings);
    if (result.failed) getLogger().warn(result, 'OpenPak role check incomplete');
    else if (result.changed) getLogger().info(result, 'OpenPak roles synchronized');
  } catch {
    getLogger().warn('OpenPak role check unavailable');
  }
  setTimeout(() => opRoleWatch(service), 30000).unref();
}
