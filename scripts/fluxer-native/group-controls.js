// SPDX-License-Identifier: AGPL-3.0-or-later
// A group name, plan or chat message is never a command. Only typed fields
// from the authorized snapshot can create a menu or confirmation.
function opGroupCard(content, actions) {
  content += '\nUse the latest group choices within 5 minutes.';
  if (content.length<=2000 && actions.size) return {groups:true,content,actions};
}

function opGroupMenu(result) {
  if (result?.draft && /^[a-f0-9]{32}$/.test(result.draft) && typeof result.value==='string') {
    return opGroupCard(result.value+'\n\n✅ Publish publicly   ·   ❌ Cancel',new Map([
      ['✅',{commit:'!lobby confirm '+result.draft}],['❌',{commit:'!lobby cancel '+result.draft}],
    ]));
  }
  const rows=result?.groups || [];
  if (!result?.heading || !Array.isArray(rows) || rows.length>6) return;
  const lines=['**'+result.heading+'**'];
  const actions=new Map();
  if (!rows.length) lines.push('No active groups on this page.');
  for (const row of rows) {
    if (typeof row?.label!=='string' || /[\r\n`]/.test(row.label) || typeof row.action!=='string') return;
    const membership=/^!lobby (join|leave|close) [1-9]\d{0,18}$/.exec(row.action);
    const host=/^!lobby (host [1-9]\d{0,18}|event [a-f0-9]{12}) 4$/.exec(row.action);
    const entry='`'+row.label+'`'+(row.detail?'\n'+row.detail:'');
    if (!row.action) { lines.push('','Full · '+entry);continue; }
    const key=opReportKeys[actions.size];
    let label;
    if (membership) {
      label={join:'Join',leave:'Leave',close:'Close for everyone'}[membership[1]];
      actions.set(key,{confirm:row.action,label,entry});
    } else if (host) {
      label='Host';
      actions.set(key,{size:host[1],title:row.label});
    } else if (/^!lobby event [a-f0-9]{12}$/.test(row.action)) {
      label='Find players';
      actions.set(key,{read:row.action});
    } else return;
    lines.push('',key+'  '+label+' · '+entry+'  ·  `'+row.action+'`');
  }
  if (result.next) {
    if (!/^!(?:lobbies |lobby (?:events |event [a-f0-9]{12} page ))[1-9]\d?$|^!lobby games page=[1-9]\d{0,4}(?: [^\r\n]{1,180})?$/.test(result.next)) return;
    actions.set('➡️',{read:result.next});
    lines.push('➡️ More');
  }
  lines.push('','🔄 Groups   ·   🎮 Host   ·   📅 Live events','Search with `!lobby games title`. Join the match in your game.');
  actions.set('🔄',{read:'!lobbies'});
  actions.set('🎮',{read:'!lobby games'});
  actions.set('📅',{read:'!lobby events'});
  return opGroupCard(lines.join('\n'),actions);
}

async function opGroupAction(ctx,bot,user,menu,action) {
  let next,content;
  if (action.confirm) {
    next=opGroupCard('**'+action.label+'?**\n'+action.entry+
      '\nPublic group · Members are visible in the app.\n\n✅ '+action.label+'   ·   ❌ Cancel',
      new Map([['✅',{commit:action.confirm}],['❌',{cancel:true}]]));
  } else if (action.size) {
    const choices=new Map();
    const lines=['**Choose group size** · `'+action.title+'`','Including you. Review before publishing.',''];
    for (const [i,n] of [2,4,8,12].entries()) {
      choices.set(opReportKeys[i],{read:'!lobby '+action.size+' '+n});
      lines.push(opReportKeys[i]+'  '+n+' players');
    }
    lines.push('','Custom size or plan · `!lobby '+action.size+' 4 Friendly race`');
    next=opGroupCard(lines.join('\n'),choices);
  } else if (action.cancel) {
    content='Cancelled. No membership change.';
  } else {
    const command=action.read || action.commit;
    if (!command) return;
    try {
      const result=await opRPC('/lobby',{actor:menu.actor,action:command});
      next=opGroupMenu(result);
      content=result.value;
    } catch { content='Could not verify the group. Check `!lobbies` before trying again.'; }
  }
  if (opGroupMenus.get(user.id)!==menu) return;
  if (!next && typeof content==='string' && content) {
    next=opGroupCard(content+'\n🔄 View groups',new Map([['🔄',{read:'!lobbies'}]]));
  }
  if (!next) return;
  const channelId=menu.channelId;
  const sent=await ctx.get('messageRequestService').sendMessage({
    viewer:{kind:'user',userId:bot.id,bot:true,capable:true},user:bot,channelId,requestCache:ctx.get('requestCache'),
    data:{content:next.content,allowed_mentions:{parse:[]},nonce:'group-'+String(menu.messageId)},
  });
  if (opGroupMenus.get(user.id)===menu) await opPrivateControls(ctx,bot,menu.actor,user.id,channelId,sent,next);
}
