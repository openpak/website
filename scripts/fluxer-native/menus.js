// SPDX-License-Identifier: AGPL-3.0-or-later
const opReportMenus = new Map();
const opGroupMenus = new Map();
const opHomeMenus = new Map();

function opClearMenus(user) {
  for (const map of [opHomeMenus,opGroupMenus,opReportMenus,opCalendarMenus]) map.delete(user);
}

async function opPrivateControls(ctx, bot, actor, user, channelId, sent, menu) {
  if (!menu || sent?.author?.id !== String(bot.id) || sent.channel_id !== String(channelId) ||
      sent.content !== menu.content || !/^[1-9]\d{0,19}$/.test(sent.id)) return;
  if (!menu.root && opSettings.FLUXER_HOME_ACTIONS===true && opHomeEnabled(String(bot.id))) {
    if (menu.game && opSettings.FLUXER_VERSE_BOT===String(bot.id))
      menu.actions.set('🌐',{nav:'🌐',game:menu.game});
    menu.actions.set('🏠',{nav:'🏠'});
  }
  const menus = menu.home ? opHomeMenus : menu.groups ? opGroupMenus : menu.reports ? opReportMenus : opCalendarMenus;
  const now = Date.now();
  for (const [id, other] of menus) if (now >= other.expires) menus.delete(id);
  if (menus.size >= 4096) return;
  const record = {post:menu.post,search:menu.search,actor, channelId, messageId: BigInt(sent.id), actions:menu.actions, bot:bot.id, expires:now+300000};
  menus.set(user,record);
  for (const emoji of menu.actions.keys()) {
    if (menus.get(user) !== record) break;
    try {
      await ctx.get('channelService').interactions.addReaction({
        viewer:{kind:'user',userId:bot.id,bot:true,capable:true},userId:bot.id,
        channelId,messageId:record.messageId,emoji,requestCache:ctx.get('requestCache'),
      });
    } catch { break; } // Commands in the reply still work.
  }
}

async function opPrivateReaction(ctx, channelId, messageId, emoji, clientIp, attachFiles, ticketViewer) {
  const user = ctx.get('user');
  const home = opHomeMenus.get(user?.id)?.messageId === messageId;
  const groups = opGroupMenus.get(user?.id)?.messageId === messageId;
  const reports = opReportMenus.get(user?.id)?.messageId === messageId;
  const menus = home ? opHomeMenus : groups ? opGroupMenus : reports ? opReportMenus : opCalendarMenus;
  const menu = menus.get(user?.id);
  const id = home ? opSettings.FLUXER_REPORT_BOT : groups ? opSettings.FLUXER_LOBBY_BOT : reports ? opSettings.FLUXER_REPORT_BOT : opSettings.FLUXER_CALENDAR_BOT;
  const enabled = home ? opSettings.FLUXER_HOME_ACTIONS : groups ? opSettings.FLUXER_LOBBY_ACTIONS : reports ? opSettings.FLUXER_REPORT_ACTIONS : opSettings.FLUXER_CALENDAR_ACTIONS;
  if (!menu || menu.channelId !== channelId || menu.messageId !== messageId || user.isBot ||
      ctx.get('authTokenType') !== 'session' || ctx.get('authSession')?.userId !== user.id ||
      String(menu.bot) !== id || enabled !== true ||
      typeof emoji !== 'string') return;
  const keys = [...menu.actions.keys()];
  const key = keys.find(k=>k===emoji || k.replace('\ufe0f','')===emoji);
  const action = menu.actions.get(key);
  if (!action || Date.now() >= menu.expires) return;
  const dm = await ctx.get('channelRepository').channelData.findUnique(channelId);
  if (dm?.type !== 1 || dm.guildId != null || dm.recipientIds?.size !== 2 ||
      !dm.recipientIds.has(user.id) || !dm.recipientIds.has(menu.bot)) return;
  const bot = await ctx.get('apiContext').services.users.findUnique(menu.bot);
  if (!bot?.isBot || bot.id !== menu.bot || isSignInRefused(bot) || await opSubject(user.id) !== menu.actor ||
      Date.now() >= menu.expires || menus.get(user.id) !== menu || !menu.actions.delete(key)) return;
  if (action.nav) {
    menu.actions.clear();
    await opHomeAction(ctx,bot,user,menu,action,menus,clientIp,attachFiles,ticketViewer);
    return;
  }
  if (groups) {
    menu.actions.clear();
    await opGroupAction(ctx,bot,user,menu,action);
    return;
  }
  if (reports) {
    // All choices on a report card are mutually exclusive. Consume before
    // awaiting I/O so competing thumbs cannot record two different votes.
    menu.actions.clear();
    await opReportAction(ctx, bot, user, menu, action);
    return;
  }
  const nonce = String(messageId) + opCalendarKeys.indexOf(key);
  const result = await opCalendarCommand({actor:menu.actor,action},
    {author:{id:String(user.id)},channel_id:String(channelId),id:nonce},String(bot.id));
  const next = opCalendarMenu(result, action);
  const content = next?.content ?? result.value;
  if (typeof content !== 'string' || !content || content.length > 2000) return;
  const sent = await ctx.get('messageRequestService').sendMessage({
    viewer:{kind:'user',userId:bot.id,bot:true,capable:true},user:bot,channelId,requestCache:ctx.get('requestCache'),
    data:{content,allowed_mentions:{parse:[]},nonce:'cal-' + nonce},
  });
  if (!next && menus.get(user.id)===menu && opSettings.FLUXER_HOME_ACTIONS===true && opHomeEnabled(id)) {
    menus.delete(user.id);
    await opPrivateControls(ctx,bot,menu.actor,user.id,channelId,sent,{home:true,content,actions:new Map()});
  }
  if (next && menus.get(user.id)===menu) {
    await opPrivateControls(ctx,bot,menu.actor,user.id,channelId,sent,next);
  }
}
