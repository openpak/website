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
    if (action.sharing) {
      const {from,target,challenge}=action.sharing;
      if (path!=='/visibility' || !opAudiences.has(from) || !opAudiences.has(target) || from===target) return;
      command='preview '+from+' '+target;
      if (challenge!==undefined) {
        if (typeof challenge!=='string' || !/^[a-f0-9]{24}$/.test(challenge)) return;
        command='apply '+from+' '+target+' '+challenge;
      }
    }
    const verse=action.nav==='🌐';
    if (verse && action.compose) {
      const {game,spoiler}=action.compose;
      if (!/^[1-9]\d{0,18}$/.test(game) || typeof spoiler!=='boolean') return;
      next=opPostPrompt(game,spoiler,action.compose.name);
    } else if (verse && action.draft) {
      if (!/^[0-9a-f]{16}$/.test(action.draft) || !['publish','cancel'].includes(action.operation)) return;
      try {
        content=(await opRPC('/verse',{actor:menu.actor,action:'!verse '+action.operation+' '+action.draft})).value;
      } catch {
        content='Could not confirm the result. Check the game feed before trying again.';
      }
      next={home:true,content,actions:new Map([['🌐',{nav:'🌐',game:action.game}]])};
    } else if (action.search && (verse || action.nav==='🎮')) {
      next={home:true,search:action.nav,actions:new Map(),
        content:'**🔎  '+(verse?'OpenVerse':'Game reports')+'**\nSend a game title or console as a new message within 5 minutes. Try **Mario Kart Switch**.\n\n🏠  Cancel search'};
    } else {
      if (verse && action.game) {
        if (!/^[1-9]\d{0,18}$/.test(action.game)) return;
        path='/verse';
        command='menu !verse '+action.game+(action.popular?' popular':'');
      } else if (verse && action.page) {
        if (!/^!games #[1-9]\d{0,5}(?: [^\r\n]{1,140})?$/.test(action.page)) return;
        command=action.page;
      }
      try {
        const result=await opRPC(path,{actor:menu.actor,action:command});
        content=result.value;
        if (path==='/visibility') {
          next=opSharingCard(result,action.sharing);
          if (!next && action.sharing) content='Check Game sharing again. The change could not be verified.';
        } else if (path==='/verse') {
          const icon=action.popular?'🕒':'⭐';
          const label=action.popular?'Latest':'Popular';
          const writable=result.game===action.game && result.writable===true;
          const footer='\n\n'+icon+' '+label+'   ·   🌐 Games'+(writable?'   ·   📝 New post':'');
          if (typeof content==='string' && content && content.length+footer.length<=2000) {
            next={home:true,content:content+footer,actions:new Map([
              [icon,{nav:'🌐',game:action.game,popular:!action.popular}],['🌐',{nav:'🌐'}],
            ])};
            if (writable) next.actions.set('📝',{nav:'🌐',compose:{game:action.game,spoiler:false,name:result.name}});
          }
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

// Audience and challenge come from the private bridge, never from DM text.
// Selecting an audience only prepares a change. The latest confirmation
// owns the sole action that can submit it.
const opAudiences = new Map([
  ['nobody',['🔒','Nobody','Hide your live game and the games section on your Fluxer profile.']],
  ['friends',['👥','Friends','Share your current game with eligible OpenPak friends.']],
  ['community',['🌐','Community','Share your live game with eligible OpenPak members, including non-friends in the OpenPak roster.']],
]);
function opSharingCard(result, request) {
  const from = result?.audience;
  if (!opAudiences.has(from)) return;
  const actions=new Map();
  const lines=['**OpenPak game sharing**  ·  '+opAudiences.get(from)[1]];
  if (request?.target && !request.challenge) {
    const target=request.target;
    if (from!==request.from || !opAudiences.has(target) || target===from ||
        result.target!==target || typeof result.challenge!=='string' ||
        !/^[a-f0-9]{24}$/.test(result.challenge) || result.saved) return;
    const [,label,description]=opAudiences.get(target);
    lines.push('','**Change to '+label+'?**',description);
    if (target!=='nobody') lines.push('Only eligible friends can see shared game details on Fluxer.');
    lines.push('','✅  Confirm within 5 minutes','↩️  Cancel');
    actions.set('✅',{nav:'🔒',sharing:{from,target,challenge:result.challenge}});
    actions.set('↩️',{nav:'🔒'});
  } else {
    if (result.target || result.challenge || (request?.challenge &&
        (result.saved!==true || from!==request.target))) return;
    if (result.saved) lines.push('Saved.');
    lines.push('','**Who can see your current game?**');
    for (const [target,[icon,label]] of opAudiences) {
      lines.push(icon+'  '+label+(target===from?'  ·  Current':''));
      if (target!==from) actions.set(icon,{nav:'🔒',sharing:{from,target}});
    }
    lines.push('','Choose a different audience to review it. Your online status stays the same.');
  }
  return {home:true,actions,content:lines.join('\n')};
}

// A post can only start from a writable game. Never parse controls or
// confirmation codes from feed text, DM content or the rendered preview.
function opPostPrompt(game, spoiler, name) {
  const post={game,spoiler,name};
  const destination=typeof name==='string' && name && !/[`\r\n]/.test(name)?'`'+name+'`':'Game '+game;
  const media=opSettings.FLUXER_VERSE_UPLOADS===true?' You can attach one image, GIF or MP4.':'';
  return {home:true,post,content:'**New OpenVerse post** · '+destination+
    (spoiler?' · Spoiler on':' · Spoiler off')+
    '\nSend one line of up to 280 characters as a new message within 5 minutes.'+media+
    '\nYou’ll see a private preview before publishing.\n\n🙈  Turn spoilers '+(spoiler?'off':'on')+'   ·   🏠  Cancel',
    actions:new Map([['🙈',{nav:'🌐',compose:{game,spoiler:!spoiler,name}}]])};
}

function opPostReview(result, post) {
  if (!result || typeof result.value!=='string' || !result.value || result.game!==post.game ||
      Boolean(result.spoiler)!==post.spoiler || typeof result.draft!=='string' ||
      !/^[0-9a-f]{16}$/.test(result.draft)) return;
  const content=result.value+'\n✅  Publish publicly under your OpenPak account\n❌  Discard draft\n\nChoose within 5 minutes. Editing the DM does not change this preview.';
  if (content.length>2000) return;
  const decision={nav:'🌐',game:post.game,draft:result.draft};
  return {home:true,root:true,content,actions:new Map([
    ['✅',{...decision,operation:'publish'}],['❌',{...decision,operation:'cancel'}],
  ])};
}
