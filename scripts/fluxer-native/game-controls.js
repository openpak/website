// SPDX-License-Identifier: AGPL-3.0-or-later
// Only typed rows from the private bridge create actions. No parsing of
// starter posts, user messages, arbitrary response text or copied reactions.
const opReportKeys = ['1️⃣','2️⃣','3️⃣','4️⃣','5️⃣','6️⃣','7️⃣','8️⃣'];
function opReportMenu(result,command) {
  const match = /^!game ([1-9]\d{0,18})$/.exec(command);
  const list = /^!games(?: |$)/.test(command);
  const rows = result?.reports;
  if ((!match && !list) || !Array.isArray(rows) || !rows.length || rows.length>opReportKeys.length) return;
  const label = s=>typeof s==='string' && s.length>0 && s.length<=300 && !/[`<>@\r\n]/.test(s);
  const actions = new Map();
  const lines = [list?'**Online play · Choose a game**':'**'+rows[0]?.title+'**',
    list?'Tap a number below for results.':'Choose your setup below. No vote is sent yet.',''];
  const unique = new Set();
  for (const [index,row] of rows.entries()) {
    if (!row || typeof row.game!=='string' || !/^[1-9]\d{0,18}$/.test(row.game) || !label(row.title)) return;
    const key=opReportKeys[index];
    const id=list ? row.game : row.setup;
    if (unique.has(id)) return;
    unique.add(id);
    if (list) {
      if (row.setup || row.device) return;
      actions.set(key,{read:'!game '+row.game});
      lines.push(key+'  '+row.title);
    } else {
      if (row.game!==match[1] || row.title!==rows[0].title || !label(row.device) ||
          typeof row.setup!=='string' || !/^[a-z0-9][a-z0-9-]{0,62}$/.test(row.setup) ||
          ![row.worked,row.failed].every(n=>Number.isSafeInteger(n)&&n>=0)) return;
      actions.set(key,{select:row});
      lines.push(key+'  '+row.device+'   ·   👍 '+row.worked+'    👎 '+row.failed);
    }
  }
  if (list && result.next) {
    if (typeof result.next!=='string' || !/^!games #[1-9]\d{0,5}(?: [^\r\n]{1,140})?$/.test(result.next)) return;
    actions.set('➡️',{read:result.next});
    lines.push('➡️  More games');
  }
  const search=list && opSettings.FLUXER_HOME_ACTIONS===true && opSettings.FLUXER_REPORT_ACTIONS===true;
  if (search) actions.set('🔎',{nav:'🎮',search:true});
  lines.push('',search?'🔎  Search by title or console':list?'Search again with `!games title`.':'These are player reports. OpenVerse · `!verse '+match[1]+'`',
    'Use the latest choices within 5 minutes.');
  const content=lines.join('\n');
  if (content.length<=2000) return {reports:true,actions,content,game:match?.[1]};
}

function opReportBallot(row) {
  const prefix='!result '+row.game+' '+row.setup+' ';
  return {
    reports:true,
    content:'**'+row.title+'**\n'+row.device+' · Did online play work?\n\n'+
      '👍 Worked     👎 Failed\nTap one below to save your report. It replaces your previous vote for this setup.\n'+
      'Removing the reaction does not undo your vote. Choices expire in 5 minutes.',
    actions:new Map([['👍',{vote:prefix+'worked'}],['👎',{vote:prefix+'failed'}]]),
  };
}

async function opReportAction(ctx,bot,user,menu,action) {
  const command=action.read || action.vote;
  let next,content;
  if (action.select) {
    next=opReportBallot(action.select);
  } else {
    if (action.vote ? !/^!result [1-9]\d{0,18} [a-z0-9-]+ (worked|failed)$/.test(command)
      : !/^!game(?: [1-9]\d{0,18}|s #[1-9]\d{0,5}(?: [^\r\n]{1,140})?)$/.test(command)) return;
    try {
      const result=await opRPC('/game-report',{actor:menu.actor,action:command});
      next=opReportMenu(result,command);
      content=action.vote && result.receipt ? result.receipt : result.value;
    } catch {
      content='Could not confirm the result. Check `!games` before trying again.';
    }
  }
  if (opReportMenus.get(user.id)!==menu) return;
  content=next?.content ?? content;
  if (typeof content!=='string' || !content || content.length>2000) return;
  const channelId=menu.channelId;
  const sent=await ctx.get('messageRequestService').sendMessage({
    viewer:{kind:'user',userId:bot.id,bot:true,capable:true},user:bot,channelId,requestCache:ctx.get('requestCache'),
    data:{content,allowed_mentions:{parse:[]},nonce:'game-'+String(menu.messageId)},
  });
  if (opReportMenus.get(user.id)!==menu) return;
  opReportMenus.delete(user.id);
  if (next || (opSettings.FLUXER_HOME_ACTIONS===true && opHomeEnabled(String(bot.id))))
    await opPrivateControls(ctx,bot,menu.actor,user.id,channelId,sent,next ?? {home:true,content,actions:new Map()});
}
