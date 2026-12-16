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
  if (opSettings.FLUXER_LOBBY_BOT===id && opSettings.FLUXER_LOBBY_ACTIONS===true) routes.set('🕹️',['Game servers','/lobby','!lobby servers']);
  if (opSettings.FLUXER_ACCOUNT_BOT===id) {
    if (opSettings.FLUXER_GAME_INVITES===true) routes.set('📨',['Game invitations','/account','!account invites']);
    if (opSettings.FLUXER_SAVE_BROWSER===true) routes.set('💾',['Cloud saves','/account','!account saves']);
    if (opSettings.FLUXER_AVATAR_REFRESH===true) routes.set('🖼️',['OpenPak avatar','/account','!account avatar']);
    routes.set('🕒',['Play history','/account','!account play']);
    if (opSettings.FLUXER_REWARD_ACTIONS===true) routes.set('🎁',['Rewards','/account','!account rewards']);
    routes.set('📊',['Rankings','/account','!account rankings']);
    routes.set('🏆',['PS3 trophies','/account','!account trophies']);
  }
  if (opSettings.FLUXER_PROFILE_BOT===id) routes.set('🔒',['Game sharing','/visibility','!visibility']);
  if (opTicketConfig(id)) routes.set('🎫',['My tickets']);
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

async function opHomeAction(ctx,bot,user,menu,action,menus,clientIp,attachFiles,ticketViewer) {
  const id=String(bot.id);
  if (!opHomeEnabled(id) || !(await opSessionAllowed(user.id)) ||
      menus.get(user.id)!==menu || Date.now()>=menu.expires) return;
  let next,content,preview;
  if (action.nav==='🏠') next=opHomeCard(id);
  else if (action.nav==='🎫') {
    const current=async()=>await opSessionAllowed(user.id) && await opSubject(user.id)===menu.actor &&
      menus.get(user.id)===menu && Date.now()<menu.expires;
    try {
      next=await opTicketCard(ctx,user,id,action,ticketViewer,current);
    } catch {
      content='Could not verify your tickets. Refresh My tickets before trying again.';
    }
    if (!await current()) return;
  }
  else {
    const route=opHomeRoutes(id).get(action.nav);
    if (!route) return;
    let [,path,command]=route;
    if (path==='/account') {
      const page=action.accountPage??1;
      if (!Number.isInteger(page) || page<1 || page>65535) return;
      if (action.nav==='💾') {
        command='menu '+command+' '+page;
        if (action.backup!==undefined) {
          if (typeof action.backup!=='string' || !/^[a-f0-9]{24}$/.test(action.backup)) return;
          command+=' '+action.backup;
        }
      } else if (action.nav==='📊') {
        const keys=action.rankPath??[];
        if (!opRankPath(keys)) return;
        command=['menu',command,page,...keys].join(' ');
        if (!keys.length && action.filter) command+=' find '+action.filter;
      } else command='menu '+command+(page===1?'':' '+page);
    }
    if (action.nav==='🎮' && action.game!==undefined) {
      if (opSettings.FLUXER_REPORT_ACTIONS!==true || typeof action.game!=='string' || !/^[1-9]\d{0,18}$/.test(action.game)) return;
      command='!game '+action.game;
    }
    if (action.sharing) {
      const {from,target,challenge}=action.sharing;
      const card=opSettings.FLUXER_FRIEND_PROFILES===true && from!=='nobody' && (target==='on'||target==='off');
      if (path!=='/visibility' || !opAudiences.has(from) || (!card && !opAudiences.has(target)) || from===target) return;
      command=(card?'card-review ':'preview ')+from+' '+target;
      if (challenge!==undefined) {
        if (typeof challenge!=='string' || !/^[a-f0-9]{24}$/.test(challenge)) return;
        command=(card?'card-save ':'apply ')+from+' '+target+' '+challenge;
      }
    }
    const verse=action.nav==='🌐';
    if (action.nav==='🖼️') {
      const current=async()=>await opSessionAllowed(user.id) && await opSubject(user.id)===menu.actor &&
        menus.get(user.id)===menu && Date.now()<menu.expires;
      try {
        next=await opAvatarCard(ctx,user,menu.actor,action,current);
        preview=next?.preview;
      } catch {
        next={home:true,content:'Could not verify the avatar update. Check your profile before trying again.',actions:new Map()};
      }
      if (!next || !await current()) return;
    } else if (action.nav==='📨') {
      next=await opInvitations(menu,action,async()=>menus.get(user.id)===menu &&
        Date.now()<menu.expires && await opSessionAllowed(user.id) && await opSubject(user.id)===menu.actor);
      if (!next) return;
    } else if (action.nav==='🎁' && action.mission) {
      const offer=action.mission;
      if (!opMissionValid(offer)) return;
      const back={nav:'🎁',accountPage:action.accountPage};
      if (Date.now()>=offer.until) {
        next={home:true,content:'Offer expired. Tap 🎁 to refresh missions.',actions:new Map([['🎁',back]])};
      } else if (action.confirm===true) {
        if (await opSubject(user.id)!==menu.actor || menus.get(user.id)!==menu ||
            Date.now()>=Math.min(offer.until,menu.expires)) return;
        try {
          content=(await opRPC('/account',{actor:menu.actor,action:'!account claim '+offer.code})).value;
        } catch {
          content='Could not confirm the claim. Check your balance before trying again.';
        }
        if (!(await opSessionAllowed(user.id)) || await opSubject(user.id)!==menu.actor) return;
        next={home:true,content:content+'\n\n🎁 My rewards',actions:new Map([['🎁',{nav:'🎁'}]])};
      } else {
        const warning=offer.item?'\nBadge activity follows your OpenVerse sharing setting.':'';
        next={home:true,root:true,content:'**Claim this mission?**\n'+offer.label+warning+
          '\n\n✅ Claim reward   ·   ↩️ Cancel\nOffers expire five minutes after the list was requested.',
          actions:new Map([['✅',{...action,confirm:true}],['↩️',back]])};
      }
    } else if (verse && action.reaction) {
      next=await opVerseReaction(menu.actor,action);
    } else if (verse && action.compose) {
      const {game,spoiler}=action.compose;
      if (!/^[1-9]\d{0,18}$/.test(game) || typeof spoiler!=='boolean') return;
      if (action.compose.thread!==undefined && !opThreadRef(action.compose.thread)) return;
      next=opPostPrompt(game,spoiler,action.compose.name,action.compose.thread);
    } else if (verse && action.draft) {
      if (!/^[0-9a-f]{16}$/.test(action.draft) || !['publish','cancel'].includes(action.operation)) return;
      try {
        content=(await opRPC('/verse',{actor:menu.actor,action:'!verse '+action.operation+' '+action.draft})).value;
      } catch {
        content='Could not confirm the result. Check the game feed before trying again.';
      }
      next={home:true,content,actions:new Map([['🌐',{nav:'🌐',game:action.game,thread:action.thread}]])};
    } else if (action.nav==='🕹️' && action.search) {
      next={home:true,search:action.nav,actions:new Map(),
        content:'**🔎 Game servers**\nSend a game title within 5 minutes. Try **Mario Kart**.\n\n🏠 Cancel search'};
    } else if (action.search && (verse || action.nav==='🎮' || action.nav==='📊')) {
      next={home:true,search:action.nav,actions:new Map(),
        content:'**🔎  '+(verse?'OpenVerse':action.nav==='📊'?'Rankings':'Game reports')+'**\nSend a game title or console as a new message within 5 minutes. Try **Mario Kart Switch**.\n\n🏠  Cancel search'};
    } else {
      if (verse && action.game) {
        if (!/^[1-9]\d{0,18}$/.test(action.game)) return;
        path='/verse';
        if (action.thread!==undefined && !opThreadRef(action.thread)) return;
        if (action.cursor!==undefined && !opVerseCursor(action.cursor)) return;
        const mode=action.thread ? (action.reveal?' reveal ':' thread ')+action.thread :
          action.popular?' popular':action.cursor?' fresh':'';
        const read='!verse '+action.game+mode+(action.cursor?' '+action.cursor:'');
        if (action.file!==undefined) {
          if (!action.thread || !opThreadRef(action.file) || opSettings.FLUXER_VERSE_PREVIEWS!==true) return;
          path='/verse-preview';
          command='file '+action.file+' '+read;
        } else command='menu '+read;
      } else if (verse && action.page) {
        if (!/^!games #[1-9]\d{0,5}(?: [^\r\n]{1,140})?$/.test(action.page)) return;
        command=action.page;
      }
      try {
        const result=await opRPC(path,{actor:menu.actor,action:command});
        content=result.value;
        if (path==='/account') {
          if (!(await opSessionAllowed(user.id)) || await opSubject(user.id)!==menu.actor || Date.now()>=menu.expires) return;
          next=action.nav==='💾'?opSaveCard(result,action):action.nav==='📊'?opRankCard(result,action):opHistoryCard(result,action,id);
        } else if (path==='/visibility') {
          next=opSharingCard(result,action.sharing);
          if (!next && action.sharing) content='Check Game sharing again. The change could not be verified.';
        } else if (path==='/verse-preview') {
          preview=result;
          next={home:true,content:content+'\n↩️ Discussion',actions:new Map([
            ['↩️',{nav:'🌐',game:action.game,thread:action.thread,cursor:action.cursor,popular:action.popular}],
          ])};
        } else if (path==='/verse') {
          next=opDiscussionCard(result,action);
        } else if (verse) next=opVersePicker(result,command);
        else if (path==='/game-report' && opSettings.FLUXER_REPORT_ACTIONS===true) next=opReportMenu(result,command);
        else if (action.nav==='🕹️') next=opServerCard(result,action);
        else if (path==='/lobby' && opSettings.FLUXER_LOBBY_ACTIONS===true) next=opGroupMenu(result);
        else if (path==='/calendar') next=opCalendarMenu(result,command);
      } catch { content='This view is unavailable. Try again from 🏠.'; }
    }
  }
  if (menus.get(user.id)!==menu) return;
  content=next?.content ?? content;
  if (!content || typeof content!=='string' || content.length>2000) return;
  const channelId=menu.channelId;
  const viewer={kind:'user',userId:bot.id,bot:true,capable:true};
  const data={content,allowed_mentions:{parse:[]},nonce:'home-'+String(menu.messageId)};
  let staged,sent;
  try {
    if (preview?.bytes?.length) {
      try {
        staged=await opAttachPreview(ctx,bot,channelId,viewer,preview,data,clientIp,attachFiles);
      } catch {
        delete data.attachments;
        if (preview.avatar) {
          next={home:true,content:'Avatar preview unavailable. Your picture was not changed.',actions:new Map()};
          data.content=next.content;
        } else data.content=next.content='Attachment unavailable.\n↩️ Discussion';
      }
      if (!(await opSessionAllowed(user.id)) || await opSubject(user.id)!==menu.actor ||
          Date.now()>=menu.expires || menus.get(user.id)!==menu) return;
    }
    sent=await ctx.get('messageRequestService').sendMessage({
      viewer,user:bot,channelId,requestCache:ctx.get('requestCache'),data,
    });
  } finally {
    if (!sent && staged) await staged();
  }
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
  const available=opSettings.FLUXER_FRIEND_PROFILES===true && typeof result.card==='boolean' && from!=='nobody';
  const card=available && (request?.target==='on'||request?.target==='off');
  if (request?.target && !request.challenge) {
    const target=request.target;
    if (from!==request.from || (!card && !opAudiences.has(target)) || target===from ||
        result.target!==target || typeof result.challenge!=='string' ||
        !/^[a-f0-9]{24}$/.test(result.challenge) || result.saved) return;
    if (card) {
      if (result.card===(target==='on')) return;
      lines.push('',target==='on'?'**Show games on your Fluxer profile?**':'**Hide games on your Fluxer profile?**',
        target==='on'?'Friends on both services can see your current game when available, plus up to five recent games, consoles and playtimes.':'Your OpenPak audience stays the same.',
        'Open profiles may keep the previous view for about a minute.');
    } else {
      const [,label,description]=opAudiences.get(target);
      lines.push('','**Change to '+label+'?**',description);
      if (target!=='nobody') lines.push('Only eligible friends can see shared game details on Fluxer.');
      if (target==='nobody' && result.card) lines.push('This also switches off your Fluxer game card until you turn it on again.');
    }
    lines.push('','✅  Confirm within 5 minutes','↩️  Cancel');
    actions.set('✅',{nav:'🔒',sharing:{from,target,challenge:result.challenge}});
    actions.set('↩️',{nav:'🔒'});
  } else {
    if (result.target || result.challenge || (request?.challenge &&
        (result.saved!==true || (card ? from!==request.from || result.card!==(request.target==='on') : from!==request.target)))) return;
    if (result.saved) lines.push('Saved.');
    lines.push('','**Who can see your current game?**');
    for (const [target,[icon,label]] of opAudiences) {
      lines.push(icon+'  '+label+(target===from?'  ·  Current':''));
      if (target!==from) actions.set(icon,{nav:'🔒',sharing:{from,target}});
    }
    if (available) {
      lines.push('','🪪  **Fluxer game card**  ·  '+(result.card?'On':'Off'),'Friends only · Tap to review');
      actions.set('🪪',{nav:'🔒',sharing:{from,target:result.card?'off':'on'}});
    }
    lines.push('','Choose a different audience to review it. Your online status stays the same.');
  }
  return {home:true,actions,content:lines.join('\n')};
}

// A post can only start from a writable game. Never parse controls or
// confirmation codes from feed text, DM content or the rendered preview.
function opThreadRef(id) {
  return typeof id==='string' && /^[a-zA-Z0-9_-]{1,128}$/.test(id);
}

function opVerseCursor(cursor) {
  return typeof cursor==='string' && /^(?:[1-9]\d{0,3}|10000)(?:\.(?:[1-9]\d{0,3}|10000))?$/.test(cursor);
}

function opDiscussionCard(result,action) {
  const {game,thread,popular,cursor}=action;
  if (result.game!==game || result.thread!==thread || typeof result.value!=='string' || !result.value) return;
  const actions=new Map(), labels=[];
  const base={nav:'🌐',game,popular};
  function add(icon,label,target) {
    actions.set(icon,target);
    labels.push(icon+' '+label);
  }
  if (thread) {
    add('↩️','Feed',base);
    if (Array.isArray(result.targets) && result.targets.length && result.targets.length<=5 &&
        result.targets.every(t=>opThreadRef(t?.id) && typeof t.label==='string' && t.label.length<=300)) {
      result.targets.forEach((reaction,i)=>actions.set(opReportKeys[i],{
        ...base,thread,cursor,reveal:action.reveal===true,reaction,
      }));
      labels.push('Tap a number to choose a reaction');
    }
    if (opSettings.FLUXER_VERSE_PREVIEWS===true && opThreadRef(result.file))
      add('📎',result.video?'Copy video to DM':'Copy image to DM',{...base,thread,cursor,reveal:action.reveal===true,file:result.file});
    if (result.hidden===true) add('👁️','Show spoilers on this page',{...base,thread,cursor,reveal:true});
  } else {
    add(popular?'🕒':'⭐',popular?'Latest':'Popular',{...base,popular:!popular});
    add('🌐','Games',{nav:'🌐'});
    if (opSettings.FLUXER_REPORT_ACTIONS===true) add('🎮','Game reports',{nav:'🎮',game});
  }
  if (result.writable===true)
    add('📝',thread?'Reply':'New post',{nav:'🌐',compose:{game,thread,spoiler:false,name:result.name}});
  if (!thread && Array.isArray(result.posts) && result.posts.length && result.posts.length<=5 && result.posts.every(opThreadRef)) {
    result.posts.forEach((id,i)=>actions.set(opReportKeys[i],{...base,thread:id}));
    labels.push('Tap a number to read replies');
  }
  if (opVerseCursor(result.next)) add('➡️','Next',{...base,thread,cursor:result.next});
  const content=(thread?'**Discussion**\n':'')+result.value+'\n\n'+labels.join('   ·   ');
  if (content.length<=2000) return {home:true,content,actions};
}

function opPostPrompt(game, spoiler, name, thread) {
  const post={game,spoiler,name,thread};
  const destination=typeof name==='string' && name && !/[`\r\n]/.test(name)?'`'+name+'`':'Game '+game;
  const media=opSettings.FLUXER_VERSE_UPLOADS===true?' You can attach one image, GIF or MP4.':'';
  return {home:true,post,content:(thread?'**Reply in OpenVerse** · ':'**New OpenVerse post** · ')+destination+
    (spoiler?' · Spoiler on':' · Spoiler off')+
    '\nSend one line of up to 280 characters as a new message within 5 minutes.'+media+
    '\nYou’ll see a private preview before publishing.\n\n🙈  Turn spoilers '+(spoiler?'off':'on')+'   ·   🏠  Cancel',
    actions:new Map([['🙈',{nav:'🌐',compose:{...post,spoiler:!spoiler}}]])};
}

function opPostReview(result, post) {
  if (!result || typeof result.value!=='string' || !result.value || result.game!==post.game || result.thread!==post.thread ||
      Boolean(result.spoiler)!==post.spoiler || typeof result.draft!=='string' ||
      !/^[0-9a-f]{16}$/.test(result.draft)) return;
  const content=result.value+'\n✅  Publish publicly under your OpenPak account\n❌  Discard draft\n\nChoose within 5 minutes. Editing the DM does not change this preview.';
  if (content.length>2000) return;
  const decision={nav:'🌐',game:post.game,thread:post.thread,draft:result.draft};
  return {home:true,root:true,content,actions:new Map([
    ['✅',{...decision,operation:'publish'}],['❌',{...decision,operation:'cancel'}],
  ])};
}

// Only server-provided catalogue matches produce game actions. Never infer
// a game or an account command from the rendered history or trophy text.
function opHistoryCard(result,action,id) {
  const section=action.nav==='🕒'?'play':action.nav==='🏆'?'trophies':action.nav==='🎁'?'rewards':null;
  const {value,page,pages,games=[]}=result;
  if (!section || result.section!==section || typeof value!=='string' || !value ||
      page!==(action.accountPage??1) || !Number.isInteger(page) || page<1 ||
      !Number.isInteger(pages) || pages<page || pages>65535) return;
  const actions=new Map(),labels=[];
  const verse=opSettings.FLUXER_VERSE_BOT===id;
  if (section==='rewards' && opSettings.FLUXER_REWARD_ACTIONS===true && opSettings.FLUXER_ACCOUNT_BOT===id &&
      Array.isArray(result.missions) && result.missions.length && result.missions.length<=opReportKeys.length) {
    const offers=result.missions.map(m=>({...m,until:Date.now()+300000}));
    if (offers.every(opMissionValid) && new Set(offers.map(m=>m.code)).size===offers.length) {
      offers.forEach((mission,i)=>actions.set(opReportKeys[i],{nav:'🎁',mission,accountPage:page}));
      labels.push('Tap a number to review a reward');
    }
  }
  if (section==='play' && (verse || opSettings.FLUXER_REPORT_ACTIONS===true) &&
      Array.isArray(games) && games.length && games.length<=opReportKeys.length &&
      games.every(game=>typeof game==='string' && /^[1-9]\d{0,18}$/.test(game))) {
    games.forEach((game,i)=>actions.set(opReportKeys[i],{nav:verse?'🌐':'🎮',game}));
    labels.push('Tap a number for '+(verse?'OpenVerse':'game reports'));
  }
  if (page>1) {
    actions.set('⬅️',{nav:action.nav,accountPage:page-1});
    labels.push('⬅️ Previous');
  }
  if (page<pages) {
    actions.set('➡️',{nav:action.nav,accountPage:page+1});
    labels.push('➡️ Next');
  }
  const content=value+(labels.length?'\n\n'+labels.join('   ·   '):'');
  if (content.length<=2000) return {home:true,content,actions};
}

function opMissionValid(m) {
  return typeof m.code==='string' && /^[a-f0-9]{32}$/.test(m.code) &&
    typeof m.label==='string' && m.label.length>0 && m.label.length<=220 &&
    !/[\r\n<>@]/.test(m.label) && !m.label.includes(String.fromCharCode(96)) &&
    (m.item===undefined || typeof m.item==='boolean') && Number.isSafeInteger(m.until);
}

// Every action reads the same public-only snapshot. A title or search term
// never becomes a command, upstream slug or destination.
function opServerCard(result,action) {
  const snapshot=result?.servers;
  const nav='🕹️';
  const actions=new Map();
  const lines=['**Game servers**'];
  const filter=action.filter||'';
  const title=action.title;
  const current={nav,filter,title,index:action.index||0};
  const pageSize=8;
  if (!snapshot || !Number.isSafeInteger(snapshot.total) || snapshot.total<1 ||
      !Number.isSafeInteger(snapshot.responding) || snapshot.responding<0 ||
      snapshot.responding>snapshot.total || !Number.isSafeInteger(snapshot.checked) ||
      !Array.isArray(snapshot.games) || snapshot.games.length>snapshot.responding) {
    lines.push('Game directory unavailable. Try again shortly.');
  } else {
    lines.push(snapshot.responding+'/'+snapshot.total+' servers responding · <t:'+snapshot.checked+':R>','');
    const words=filter.toLowerCase().split(/\s+/);
    const games=snapshot.games.filter(g=>typeof g?.title==='string' && g.title.length>0 &&
      g.title.length<=142 && !/[\r\n<>@]/.test(g.title) && !g.title.includes(String.fromCharCode(96)) &&
      Array.isArray(g.seats) && g.seats.length && g.seats.every(pair=>Array.isArray(pair) &&
        pair.length===2 && pair.every(Number.isInteger) && pair[0]>0 && pair[0]<=pair[1] && pair[1]<=65535) &&
      words.every(word=>g.title.toLowerCase().includes(word)));
    const matches=games.filter(g=>g.title===title);
    const rows=title ? (matches.length===1 ? matches[0].seats : []) : games;
    const pages=Math.ceil(rows.length/pageSize);
    const index=Math.max(0,Math.min(current.index,pages-1));
    if (title) lines.push('**'+title+'**');
    if (!snapshot.responding) lines.push('No servers answered. Occupancy is unknown.');
    else if (!rows.length) lines.push(title?'Room list changed. Return to games for the latest list.':
      filter?'No matching games with public rooms.':'No occupied public rooms reported by responding servers.');
    rows.slice(index*pageSize,(index+1)*pageSize).forEach((row,i)=>{
      if (title) {
        const [used,capacity]=row;
        lines.push('Room '+(index*pageSize+i+1)+'   ·   '+used+'/'+capacity+' seats   ·   '+
          (used===capacity?'Full':(capacity-used)+' free'));
      } else {
        const key=opReportKeys[i];
        let players=0,space=0;
        for (const [used,capacity] of row.seats) { players+=used;space+=capacity-used; }
        lines.push(key+'  **'+row.title+'**\n'+row.seats.length+(row.seats.length===1?' room':' rooms')+
          '   ·   '+players+' playing   ·   '+(space?space+' free seats':'Full'));
        actions.set(key,{nav,title:row.title,filter});
      }
    });
    if (pages>1) lines.push('','Page '+(index+1)+' of '+pages);
    if (index>0) actions.set('⬅️',{...current,index:index-1});
    if (index+1<pages) actions.set('➡️',{...current,index:index+1});
    if (!title && rows.length) lines.push('','Tap a number for room sizes.');
  }
  if (title || filter) actions.set('↩️',{nav,filter:title?filter:''});
  actions.set('🔄',current);
  actions.set('🔎',{nav,search:true});
  actions.set('👥',{nav:'👥'});
  lines.push('',(title||filter?'↩️ Games   ·   ':'')+'🔄 Refresh   ·   🔎 Search   ·   👥 Groups',
    'Public rooms only. Join in your game. Free seats do not guarantee entry.');
  const content=lines.join('\n');
  if (content.length<=2000) return {home:true,actions,content};
}

const opVerseEmoji=['👍','🔥','😂','🎮','🎉','😮'];

async function opVerseReaction(actor,action) {
  const {reaction,choice,...back}=action;
  if (!/^[1-9]\d{0,18}$/.test(back.game) || !opThreadRef(back.thread) || !opThreadRef(reaction.id)) return;
  const actions=new Map();
  const lines=['**Public OpenVerse reaction**','`'+reaction.label+'`',''];
  if (choice===undefined) {
    lines.push('Tap an emoji below to add or remove your public reaction.','');
    for (const emoji of opVerseEmoji) {
      const count=reaction.counts?.[emoji]??0;
      if (!Number.isSafeInteger(count) || count<0) continue;
      const mine=reaction.mine?.[emoji]===true;
      lines.push(emoji+'  '+(mine?'Remove yours':'Add')+'   ·   '+count);
      actions.set(emoji,{...action,choice:emoji});
    }
  } else {
    if (!opVerseEmoji.includes(choice)) return;
    const remove=reaction.mine?.[choice]===true;
    const command='!verse '+back.game+(remove?' unreact ':' react ')+reaction.id+' '+choice;
    let saved=false;
    try {
      saved=(await opRPC('/verse',{actor,action:command})).value==='Reaction updated.';
    } catch { /* Never retry a write with an unknown outcome. */ }
    lines.push(saved?choice+(remove?'  Removed':'  Added'):'Could not confirm the change. Reopen the discussion to check.');
  }
  actions.set('↩️',back);
  lines.push('','↩️ Discussion');
  return {home:true,content:lines.join('\n'),actions};
}

function opRankPath(keys) {
  return Array.isArray(keys) && keys.length<=2 &&
    keys.every(k=>typeof k==='string' && /^[0-9a-f]{24}$/.test(k));
}

function opRankCard(result,action) {
  const {section,value,page,pages,rank_choices:choices=[]}=result;
  const keys=action.rankPath??[];
  if (section!=='rankings' || !opRankPath(keys) || typeof value!=='string' || !value ||
      page!==(action.accountPage??1) || !Number.isInteger(page) || page<1 ||
      !Number.isInteger(pages) || pages<page || pages>65535 ||
      !Array.isArray(choices) || choices.length>opReportKeys.length ||
      new Set(choices).size!==choices.length || !choices.every(k=>opRankPath([...keys,k]))) return;
  const actions=new Map(), hints=[];
  const nav=(rankPath,accountPage)=>({nav:'📊',rankPath,accountPage,filter:action.filter,parents:action.parents??[]});
  choices.forEach((key,i)=>actions.set(opReportKeys[i],{
    ...nav([...keys,key],1),parents:[...(action.parents??[]),page],
  }));
  if (!keys.length) {
    actions.set('🔎',{nav:'📊',search:true});
    hints.push('🔎 Search');
    if (action.filter) {
      actions.set('↩️',{nav:'📊'});
      hints.push('↩️ All games');
    }
  }
  if (choices.length) hints.push(keys.length?'Choose a board':'Choose a game');
  if (page>1) actions.set('⬅️',nav(keys,page-1));
  if (page<pages) actions.set('➡️',nav(keys,page+1));
  if (keys.length) {
    actions.set('↩️',{...nav(keys.slice(0,-1),action.parents.at(-1)),parents:action.parents.slice(0,-1)});
    hints.push(keys.length===2?'↩️ Boards':'↩️ Games');
  }
  const content=value+(hints.length?'\n\n'+hints.join('   ·   '):'');
  if (content.length<=2000) return {home:true,content,actions};
}

// The private bridge owns each confirmation. The client never sees a core
// invitation ID, and the standalone text parser cannot submit this operation.
async function opInvitations(menu,action,current) {
  const nav='📨', page=action.accountPage??1;
  const {invite,challenge}=action;
  if (!Number.isInteger(page) || page<1 || page>65535) return;
  if (invite!==undefined && (typeof invite!=='string' || !/^[0-9a-f]{32}$/.test(invite))) return;
  if (challenge!==undefined && (!invite || typeof challenge!=='string' || !/^[0-9a-f]{24}$/.test(challenge))) return;
  const op=challenge?'decline '+invite+' '+challenge:invite?'review '+invite:String(page);
  if (!await current()) return;
  let result;
  try {
    result=await opRPC('/account',{actor:menu.actor,action:'menu !account invites '+op});
  } catch {
    result={section:'invites',value:'Could not verify the current invitation status. Refresh or check your console.'};
  }
  if (!await current() || result?.section!=='invites' || typeof result.value!=='string' ||
      !result.value || result.value.length>1800) return;
  const back={nav,accountPage:page};
  const code=result.decline_challenge;
  if (code!==undefined) {
    if (!invite || challenge || typeof code!=='string' || !/^[0-9a-f]{24}$/.test(code)) return;
    return {home:true,root:true,content:result.value+
      '\n\nDeclining removes it from your console inbox.\n✅ Decline   ·   ↩️ Keep invitation',
      actions:new Map([['✅',{...back,invite,challenge:code}],['↩️',back]])};
  }
  const actions=new Map();
  if (!invite && result.page!==undefined) {
    const {page:n,pages,invitations:keys=[]}=result;
    if (!Number.isInteger(n) || !Number.isInteger(pages) || n<1 || n>page || n>pages || pages>65535 ||
        !Array.isArray(keys) || keys.length>5 || new Set(keys).size!==keys.length ||
        !keys.every(key=>typeof key==='string' && /^[0-9a-f]{32}$/.test(key))) return;
    keys.forEach((key,i)=>actions.set(opReportKeys[i],{nav,accountPage:n,invite:key}));
    if (n>1) actions.set('⬅️',{nav,accountPage:n-1});
    if (n<pages) actions.set('➡️',{nav,accountPage:n+1});
  }
  actions.set('🔄',back);
  return {home:true,content:result.value+'\n\n🔄 Refresh invitations',actions};
}

// Navigation can only read the account's backup list. Never interpret
// game text, device labels or message contents as an operation.
function opSaveCard(result,action) {
  const {section,page,pages,value,backups=[]}=result;
  if (section!=='saves' || typeof value!=='string' || !value || value.length>1800) return;
  const nav='💾', actions=new Map(), hints=[];
  if (pages!==undefined) {
    if (!Number.isInteger(page) || !Number.isInteger(pages) || page<1 || page>pages || pages>65535 ||
        page>(action.accountPage??1) || !Array.isArray(backups) || backups.length>6 ||
        new Set(backups).size!==backups.length || (action.backup && backups.length) ||
        !backups.every(key=>typeof key==='string' && /^[a-f0-9]{24}$/.test(key))) return;
    backups.forEach((key,i)=>actions.set(opReportKeys[i],{nav,backup:key,backPage:page}));
    if (backups.length) hints.push('Choose a game to see versions');
    if (page>1) actions.set('⬅️',{...action,accountPage:page-1});
    if (page<pages) actions.set('➡️',{...action,accountPage:page+1});
  }
  if (action.backup) {
    actions.set('↩️',{nav,accountPage:action.backPage});
    hints.push('↩️ Games');
  }
  actions.set('🔄',{...action,accountPage:page??1});
  hints.push('🔄 Refresh');
  return {home:true,actions,content:value+'\n\n'+hints.join('   ·   ')};
}

// A one-time copy. No image bytes or auth session are held in a reaction.
async function opAvatarCard(ctx,user,actor,action,current) {
  const nav='🖼️', cancel={nav:'🏠'};
  if (action.stage===undefined) return {home:true,root:true,
    content:'**OpenPak avatar**\nPreview your current OpenPak picture here? The image will stay in this DM. You can decide whether to use it on Fluxer after you see it.\n\n🖼️ Preview   ·   ↩️ Cancel',
    actions:new Map([[nav,{nav,stage:'preview'}],['↩️',cancel]])};
  if (!['preview','apply'].includes(action.stage) || !await current()) return;
  const {png,digest}=await opRPC('/account',{actor,action:'menu !account avatar'});
  if (typeof png!=='string' || png.length>409600 || !png.startsWith('iVBORw0KGgo') ||
      typeof digest!=='string' || !/^[0-9a-f]{64}$/.test(digest) || !await current()) return;
  const fresh=await ctx.get('apiContext').services.users.findUnique(user.id);
  if (!fresh || fresh.id!==user.id || fresh.isBot || isSignInRefused(fresh)) return;
  const previous=fresh.avatarHash??null;
  if (action.stage==='preview') {
    return {home:true,root:true,preview:{bytes:Buffer.from(png,'base64'),mime:'image/png',avatar:true},
      content:'**Use this picture on Fluxer?**\n'+(previous?'This replaces your current Fluxer avatar. ':'')+
        'Your OpenPak picture stays the same. Later changes are not synced.\n\n✅ Use picture   ·   ↩️ Cancel',
      actions:new Map([['✅',{nav,stage:'apply',previous,digest}],['↩️',cancel]])};
  }
  if (digest!==action.digest || previous!==action.previous) return {home:true,
    content:'A picture changed since the preview. Preview it again before copying.',actions:new Map([[nav,{nav}]])};
  const authSession=ctx.get('authSession');
  if (ctx.get('authTokenType')!=='session' || authSession?.userId!==fresh.id || !await current()) return;
  const updated=await ctx.get('userAccountRequestService').updateCurrentUser({
    ctx,user:fresh,authSession,body:{avatar:'data:image/png;base64,'+png},
  });
  const ok=updated?.id===String(fresh.id) && typeof updated.avatar==='string' && updated.avatar.length>0;
  return {home:true,content:ok?'Fluxer avatar updated.':'Check your profile. The update could not be verified.',actions:new Map()};
}
