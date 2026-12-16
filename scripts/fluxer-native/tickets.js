// SPDX-License-Identifier: AGPL-3.0-or-later
// Private Fluxer tickets stay in Fluxer. No ticket body, staff forum or
// channel chosen from user text is passed to the account bridge.
function opTicketConfig(bot) {
  const {FLUXER_TICKET_GUILD:guild,FLUXER_TICKET_PARENT:parent,FLUXER_TICKET_BOT:id}=opSettings;
  if (id===bot && guild!==parent && [guild,parent,id].every(x=>typeof x==='string' &&
      /^[1-9][0-9]{0,19}$/.test(x) && BigInt(x)<=18446744073709551615n)) return {guild,parent};
}

const opTicketAttempts=new Map();
async function opTicketCard(ctx,user,bot,action,ticketViewer,current) {
  const cfg=opTicketConfig(bot);
  if (!cfg) return;
  const {guild,parent}=cfg, nav='🎫', back={nav};
  const svc=ctx.get('threadService');
  const owner=String(user.id);
  const matches=t=>t?.type===12 && t.guild_id===guild && t.parent_id===parent &&
    typeof t.id==='string' && /^[1-9][0-9]{0,19}$/.test(t.id) &&
    t.thread_metadata?.archived===false && t.thread_metadata.locked===false;
  const cancel=new Map([['↩️',back]]);
  if (action.review) return {home:true,content:'**New private bug report**\nPakka will ask five questions in a new private thread. Staff can read your answers. Leave out passwords, keys and personal details.\n\n✅ Create ticket   ·   ↩️ Cancel',
    actions:new Map([['✅',{nav,create:true}],...cancel])};
  const result=await svc.lists.listGuildActive({userId:user.id,guildId:BigInt(guild)});
  const joined=new Set(result.members.filter(m=>m.user_id===owner).map(m=>m.id));
  const rows=result.threads.filter(t=>matches(t) && joined.has(t.id) &&
    (t.owner_id===owner || t.owner_id===bot)).sort((a,b)=>b.id.length-a.id.length || b.id.localeCompare(a.id));
  if (action.create) {
    const viewer=ticketViewer();
    const auth=await svc.creation.authenticateParent(viewer,user.id,BigInt(parent));
    if (auth.channel.type!==0 || String(auth.channel.guildId)!==guild || String(auth.channel.id)!==parent ||
        !await current()) throw Error('ticket parent unavailable');
    // Keep an uncertain receipt from turning a second confirmation into a duplicate.
    const now=Date.now();
    for (const [id,until] of opTicketAttempts) if (until<=now) opTicketAttempts.delete(id);
    if (opTicketAttempts.has(user.id) || opTicketAttempts.size>=4096)
      return {home:true,content:'Check My tickets and wait a minute before starting another report.\n↩️ My tickets',actions:cancel};
    opTicketAttempts.set(user.id,now+60000);
    const th=await svc.creation.createTextThread({user,parentAuth:auth,type:12,invitable:false,
      input:{name:'Bug report · '+new Date(now).toISOString().slice(0,16).replace('T',' ')+' UTC'},auditLogReason:null});
    if (!matches(th) || th.owner_id!==owner || th.thread_metadata.invitable!==false) throw Error('ticket receipt unavailable');
    return {home:true,content:'**Ticket created**\nOpen <#'+th.id+'> and answer Pakka’s first question there.\n\n↩️ My tickets',actions:cancel};
  }
  const lines=['**My tickets**  ·  '+rows.length+' active','Open a private thread to reply or add a screenshot.'];
  const actions=new Map();
  const index=Math.min(action.index??0,Math.max(0,Math.ceil(rows.length/6)-1));
  if (!rows.length) lines.push('','No active Fluxer tickets.');
  for (const t of rows.slice(index*6,index*6+6)) lines.push('','<#'+t.id+'>');
  if (index>0) actions.set('⬅️',{nav,index:index-1});
  if ((index+1)*6<rows.length) actions.set('➡️',{nav,index:index+1});
  actions.set('➕',{nav,review:true});
  actions.set('🔄',{nav,index});
  lines.push('','➕ New report   ·   🔄 Refresh');
  return {home:true,content:lines.join('\n'),actions};
}
