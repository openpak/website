// SPDX-License-Identifier: AGPL-3.0-or-later
// Persist only explicit Fluxer opt-ins. Never import an app user's saved
// reminders into a DM queue. Re-read Chat membership and mutes before send.
function opCalendarTimes(result) {
  return Number.isSafeInteger(result.start) && Number.isSafeInteger(result.end) &&
    result.start > 0 && result.end > result.start && result.end < 253402300800;
}

async function opCalendarCommand(request, response, bot) {
  const result = await opRPC('/calendar', request);
  if (!result.state) return result;
  const token = result.token;
  if (!/^[a-f0-9]{12}$/.test(token) || !opCalendarTimes(result)) throw Error('Invalid event');
  const user = response.author.id;
  const key = user + ':' + token;
  await opRun(async () => {
    await opLoad();
    const alarms = opState.alarms ??= {};
    if (result.state === 'remove') delete alarms[key];
    else if (result.state === 'pending') {
      alarms[key] = {user, bot, channel:response.channel_id, actor:request.actor, token,
        nonce:response.id, start:result.start, end:result.end};
    } else throw Error('Invalid calendar response');
    await opSave();
  });
  return result;
}

const opNextCheck = new WeakMap();
async function opCalendarSweep(service, messages) {
  const entries = await opRun(async () => {
    await opLoad();
    return Object.entries(opState.alarms ?? {});
  });
  async function check() {
    while (entries.length) {
      const [key, record] = entries.pop();
      const now = Math.floor(Date.now()/1000);
      if (opNextCheck.get(record) > now) continue;
      const update = (replacement) => opRun(async () => {
        if (opState.alarms[key] !== record) return false;
        if (replacement) opState.alarms[key] = replacement;
        else delete opState.alarms[key];
        await opSave();
        return true;
      });
      try {
        const {user,bot,actor,channel,token,nonce} = record;
        if (bot !== opSettings.FLUXER_CALENDAR_BOT || !opCalendarTimes(record) ||
            record.end <= now || key !== user + ':' + token) {
          await update(null);
          continue;
        }
        // Recheck long-range events periodically in case of rescheduling.
        opNextCheck.set(record, Math.min(now + 600, record.start));
        if (await opSubject(BigInt(user)) !== actor) {
          await update(null);
          continue;
        }
        const result = await opRPC('/calendar', {actor,action:'check ' + token});
        if (result.token !== token || !opCalendarTimes(result)) continue;
        if (result.state === 'pending') {
          if (record.start !== result.start || record.end !== result.end)
            await update({...record,start:result.start,end:result.end});
          continue;
        }
        if (result.state === 'remove') {
          await update(null);
          continue;
        }
        if (result.state !== 'due' || result.start > now || result.end <= now ||
            typeof result.value !== 'string' || !result.value || result.value.length > 2000) continue;
        const channelId = BigInt(channel);
        const dm = await getChannelRepository().channelData.findUnique(channelId);
        const sender = await service.apiContext.services.users.findUnique(BigInt(bot));
        if (dm?.type !== 1 || dm.guildId != null || dm.recipientIds?.size !== 2 ||
            !dm.recipientIds.has(BigInt(user)) || !dm.recipientIds.has(BigInt(bot)) ||
            !sender?.isBot || sender.id !== BigInt(bot) || isSignInRefused(sender)) {
          await update(null);
          continue;
        }
        // Claim persistently before delivery. A concurrent cancellation or
        // replacement wins. Never retry an ambiguous send and double-notify.
        if (!await update(null)) continue;
        await messages().sendMessage({
          viewer:{kind:'user',userId:sender.id,bot:true,capable:true}, user:sender,
          channelId,requestCache:createRequestCache(),
          data:{content:result.value + (opSettings.FLUXER_LOBBY_BOT === bot && result.value.length < 1900
            ? '\nFind players · `!lobby event ' + token + '`' : ''),allowed_mentions:{parse:[]},nonce:'event-' + nonce},
        });
      } catch {
        opNextCheck.set(record, now + 60);
        getLogger().warn('OpenPak reminder check incomplete');
      }
    }
  }
  await Promise.all(Array.from({length:Math.min(4,entries.length)},check));
}

async function opCalendarWatch(sso, messages) {
  try {
    await opCalendarSweep(sso,messages);
  } catch {
    getLogger().warn('OpenPak reminder queue unavailable');
  }
  setTimeout(() => opCalendarWatch(sso,messages),15000).unref();
}

// Controls exist only on Pakka's private, freshly generated schedule reply.
// Never interpret message text, shared reactions, historical messages or
// reaction removals as consent. Keep a single short-lived menu per user.
const opCalendarMenus = new Map();
const opCalendarKeys = ['1️⃣','2️⃣','3️⃣','4️⃣','➡️'];
function opCalendarMenu(result, command) {
  if (opSettings.FLUXER_CALENDAR_ACTIONS !== true ||
      !/^!(events|reminders)(?: \d+)?$/.test(command) || typeof result.menu !== 'string' ||
      !result.menu || result.menu.length > 2000 || !result.choices) return;
  const actions = new Map();
  for (const key of opCalendarKeys) {
    const action = result.choices[key];
    if (typeof action !== 'string') continue;
    const valid = key === '➡️'
      ? action === command.split(' ')[0] + ' ' + (Number(command.split(' ')[1] || 1) + 1)
      : command.startsWith('!events') ? /^!remind [0-9a-f]{12}$/.test(action) : /^!forget [0-9a-f]{12}$/.test(action);
    if (!valid || !result.menu.includes(key) || !result.menu.includes('`' + action + '`')) return;
    actions.set(key, action);
  }
  if (actions.size) return {content:result.menu, actions};
}

async function opCalendarControls(ctx, bot, actor, user, channelId, sent, menu) {
  if (!menu || sent?.author?.id !== String(bot.id) || sent.channel_id !== String(channelId) ||
      sent.content !== menu.content || !/^[1-9]\d{0,19}$/.test(sent.id)) return;
  const now = Date.now();
  for (const [id, other] of opCalendarMenus) if (now >= other.expires) opCalendarMenus.delete(id);
  if (opCalendarMenus.size >= 4096) return;
  const record = {actor, channelId, messageId: BigInt(sent.id), actions:menu.actions, bot:bot.id, expires:now+300000};
  opCalendarMenus.set(user,record);
  for (const emoji of menu.actions.keys()) {
    if (opCalendarMenus.get(user) !== record) break;
    try {
      await ctx.get('channelService').interactions.addReaction({
        viewer:{kind:'user',userId:bot.id,bot:true,capable:true},userId:bot.id,
        channelId,messageId:record.messageId,emoji,requestCache:ctx.get('requestCache'),
      });
    } catch { break; } // Commands in the reply still work.
  }
}

async function opCalendarReaction(ctx, channelId, messageId, emoji) {
  const user = ctx.get('user');
  const menu = opCalendarMenus.get(user?.id);
  if (!menu || menu.channelId !== channelId || menu.messageId !== messageId || user.isBot ||
      ctx.get('authTokenType') !== 'session' || ctx.get('authSession')?.userId !== user.id ||
      String(menu.bot) !== opSettings.FLUXER_CALENDAR_BOT || opSettings.FLUXER_CALENDAR_ACTIONS !== true ||
      typeof emoji !== 'string') return;
  const key = opCalendarKeys.find(k=>k===emoji || k.replace('\ufe0f','')===emoji);
  const action = menu.actions.get(key);
  if (!action || Date.now() >= menu.expires) return;
  const dm = await ctx.get('channelRepository').channelData.findUnique(channelId);
  if (dm?.type !== 1 || dm.guildId != null || dm.recipientIds?.size !== 2 ||
      !dm.recipientIds.has(user.id) || !dm.recipientIds.has(menu.bot)) return;
  const bot = await ctx.get('apiContext').services.users.findUnique(menu.bot);
  if (!bot?.isBot || bot.id !== menu.bot || isSignInRefused(bot) || await opSubject(user.id) !== menu.actor ||
      Date.now() >= menu.expires || opCalendarMenus.get(user.id) !== menu || !menu.actions.delete(key)) return;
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
  if (next && opCalendarMenus.get(user.id)===menu) {
    await opCalendarControls(ctx,bot,menu.actor,user.id,channelId,sent,next);
  }
}
