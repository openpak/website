// SPDX-License-Identifier: AGPL-3.0-or-later
let opSquadFeed;
async function opSquadCalendar() {
  if (opSquadFeed?.until > Date.now()) return opSquadFeed.data;
  const data = (async () => {
    const res = await fetch('https://openpak.org/static/announce/community/calendar.json', {
      redirect:'error', signal:AbortSignal.timeout(4000), credentials:'omit',
    });
    if (!res.ok) throw Error('Calendar unavailable');
    return res.json();
  })();
  opSquadFeed = {until:Date.now()+15000, data};
  return data;
}

function opSquadService(services) {
  const sso = services.ssoService;
  const users = services.userRepository;
  return rotationSquads({
    schedule:opSquadCalendar,
    async eligible(key, names) {
      const id = BigInt(key);
      const guild = await sso.singleCommunityService.getStockCommunityId();
      if (!guild) throw Error('Community unavailable');
      const user = await users.findUnique(id);
      if (!user || isSignInRefused(user) || !await sso.guildRepository.getMember(guild,id)) return false;
      names.set(key,user.username);
      const sub = await opSubject(id);
      await opRun(opLoad);
      const entry = sub && opState.enrolled?.[sub];
      if (!entry || entry.denied || entry.id !== key) return false;
      const {value} = await opRPC('/access',{actor:sub,peer:entry.ref});
      if (value === 'deny' || value === 'excluded') return false;
      if (value !== 'allow') throw Error('Missing access decision');
      return true;
    },
    async blocked(left,right) {
      const a = BigInt(left), b = BigInt(right);
      const [forward,reverse] = await Promise.all([
        users.getRelationship(a,b,RelationshipTypes.BLOCKED),
        users.getRelationship(b,a,RelationshipTypes.BLOCKED),
      ]);
      if (forward || reverse) return true;
      const [actor,peer] = await Promise.all([opSubject(a),opSubject(b)]);
      if (!actor || !peer) throw Error('Missing identity');
      const {value} = await opRPC('/squad-pair',{actor,peer});
      if (value !== 'deny' && value !== 'allow') throw Error('Missing pair decision');
      return value !== 'allow';
    },
  });
}

let opSquadRooms;
export async function opSquadRequest(ctx) {
  ctx.header('Cache-Control', 'private, no-store');
  const user = ctx.get('user'), session = ctx.get('authSession');
  if (!user || !session || session.userId !== user.id || session.isExpiredSsoSession())
    return ctx.body(null,403);
  const input = await ctx.req.json().catch(() => null);
  const fields = {list:['slot','action'], create:['slot','action','mode','capacity'],
    join:['slot','action','room'], leave:['slot','action','room']};
  if (typeof input?.action !== 'string' || !Object.hasOwn(fields,input.action) ||
      Object.keys(input).length !== fields[input.action].length ||
      !fields[input.action].every(k => Object.hasOwn(input,k)) ||
      ('room' in input && (typeof input.room !== 'string' || !/^[a-f0-9-]{36}$/.test(input.room))))
    return ctx.body(null,400);
  if (!await opSessionAllowed(user.id)) return ctx.body(null,403);
  opSquadRooms ??= opSquadService(ctx.get('apiContext').services);
  const actor = String(user.id);
  const names = new Map();
  const {status,...body} = await opSquadRooms(actor,input,names);
  if (status === 200) {
    body.rooms = body.rooms.map(r => ({
      id:r.id, host:names.get(r.host), hosting:r.host === actor, mode:r.mode,
      capacity:r.capacity, count:r.count,
      ...(r.members ? {members:r.members.map(id => names.get(id))} : {}),
    }));
  }
  return status === 200 ? ctx.json(body) : ctx.body(null,status);
}
