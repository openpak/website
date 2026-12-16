// SPDX-License-Identifier: AGPL-3.0-or-later
// Navigation only. Actions originate here or from validated catalogue IDs,
// never from a message, title, preview, player post or bridge response text.
function opHomeEnabled(id) {
  return opSettings.FLUXER_HOME_ACTIONS === true && opSettings.FLUXER_REPORT_BOT === id;
}

function opHomeRoutes(id) {
  const routes=new Map();
  if (opSettings.FLUXER_LOBBY_BOT===id) routes.set('👥',['Groups','/lobby','!lobbies']);
  if (opSettings.FLUXER_CALENDAR_BOT===id) {
    routes.set('📅',['Events','/calendar','!events']);
    routes.set('🔔',['My reminders','/calendar','!reminders']);
  }
  routes.set('🎮',['Game reports','/game-report','!games']);
  if (opSettings.FLUXER_VERSE_BOT===id) routes.set('🌐',['OpenVerse','/game-report','!games']);
  if (opSettings.FLUXER_ACCOUNT_BOT===id) {
    routes.set('🕒',['Play history','/account','!account play']);
    routes.set('🏆',['PS3 trophies','/account','!account trophies']);
  }
  if (opSettings.FLUXER_PROFILE_BOT===id) routes.set('🔒',['Game sharing','/visibility','!visibility']);
  return routes;
}

function opHomeCard(id) {
  const lines=['**OpenPak  ·  Pakka**','Choose a reaction below. 🏠 returns here.',''];
  const actions=new Map();
  for (const [icon,[label]] of opHomeRoutes(id)) {
    if (icon==='🕒' || (icon==='🔒' && !actions.has('🕒'))) lines.push('','**My account**  ·  Replies stay in this DM');
    lines.push(icon+'  **'+label+'**');
    actions.set(icon,{nav:icon});
  }
  lines.push('','After 5 minutes, send 👋 to start again.',
    'Use Reply only for tickets. Never send passwords or verification codes.');
  return {home:true,root:true,actions,content:lines.join('\n')};
}

function opVersePicker(result,command) {
  // Reuse the report catalogue validator, replacing setup links with reads.
  const grid=opReportMenu(result,command);
  if (!grid) return;
  const actions=new Map();
  const lines=['**OpenVerse · Choose a game**','Read the latest posts. Nothing will be published.',''];
  for (const [key,choice] of grid.actions) {
    if (key==='🔎') continue;
    if (key==='➡️') {
      actions.set(key,{nav:'🌐',page:choice.read});
      lines.push('➡️  More games');
    } else {
      const game=choice.read.slice('!game '.length);
      actions.set(key,{nav:'🌐',game});
      lines.push(key+'  '+result.reports[actions.size-1].title);
    }
  }
  lines.push('','🔎  Search by title or console');
  actions.set('🔎',{nav:'🌐',search:true});
  return {home:true,actions,content:lines.join('\n')};
}

async function opHomeAction(ctx,bot,user,menu,action,menus) {
  const id=String(bot.id);
  if (!opHomeEnabled(id) || !(await opSessionAllowed(user.id)) ||
      menus.get(user.id)!==menu || Date.now()>=menu.expires) return;
  let next,content;
  if (action.nav==='🏠') next=opHomeCard(id);
  else {
    const route=opHomeRoutes(id).get(action.nav);
    if (!route) return;
    let [,path,command]=route;
    const verse=action.nav==='🌐';
    if (action.search && (verse || action.nav==='🎮')) {
      next={home:true,search:action.nav,actions:new Map(),
        content:'**🔎  '+(verse?'OpenVerse':'Game reports')+'**\nSend a game title or console as a new message within 5 minutes. Try **Mario Kart Switch**.\n\n🏠  Cancel search'};
    } else {
      if (verse && action.game) {
        if (!/^[1-9]\d{0,18}$/.test(action.game)) return;
        path='/verse';
        command='!verse '+action.game+(action.popular?' popular':'');
      } else if (verse && action.page) {
        if (!/^!games #[1-9]\d{0,5}(?: [^\r\n]{1,140})?$/.test(action.page)) return;
        command=action.page;
      }
      try {
        const result=await opRPC(path,{actor:menu.actor,action:command});
        content=result.value;
        if (path==='/verse') {
          const icon=action.popular?'🕒':'⭐';
          const label=action.popular?'Latest':'Popular';
          const footer='\n\n'+icon+' '+label+'   ·   🌐 Games   ·   `!verse '+action.game+' draft Hello` to preview a post';
          if (typeof content==='string' && content && content.length+footer.length<=2000)
            next={home:true,content:content+footer,actions:new Map([
              [icon,{nav:'🌐',game:action.game,popular:!action.popular}],['🌐',{nav:'🌐'}],
            ])};
        } else if (verse) next=opVersePicker(result,command);
        else if (path==='/game-report' && opSettings.FLUXER_REPORT_ACTIONS===true) next=opReportMenu(result,command);
        else if (path==='/lobby' && opSettings.FLUXER_LOBBY_ACTIONS===true) next=opGroupMenu(result);
        else if (path==='/calendar') next=opCalendarMenu(result,command);
      } catch { content='This view is unavailable. Try again from 🏠.'; }
    }
  }
  if (menus.get(user.id)!==menu) return;
  content=next?.content ?? content;
  if (!content || typeof content!=='string' || content.length>2000) return;
  const channelId=menu.channelId;
  const sent=await ctx.get('messageRequestService').sendMessage({
    viewer:{kind:'user',userId:bot.id,bot:true,capable:true},user:bot,channelId,requestCache:ctx.get('requestCache'),
    data:{content,allowed_mentions:{parse:[]},nonce:'home-'+String(menu.messageId)},
  });
  if (menus.get(user.id)!==menu) return;
  opClearMenus(user.id);
  await opPrivateControls(ctx,bot,menu.actor,user.id,channelId,sent,next ?? {home:true,content,actions:new Map()});
}
