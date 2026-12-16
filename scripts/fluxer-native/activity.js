// SPDX-License-Identifier: AGPL-3.0-or-later
// Called only after Fluxer has authorized and shaped the ordinary response.
// No personalized payload is stored, indexed, sent through the gateway or
// written into a shared response object.
function opActivityConfig(env) {
  const valid = (id) => typeof id === 'string' && /^[1-9][0-9]{0,19}$/.test(id);
  const guild = env.FLUXER_ACTIVITY_GUILD;
  const bot = env.FLUXER_ACTIVITY_BOT;
  if (!valid(guild) || !valid(bot)) return null;
  const messages = new Map();
  for (const view of ['logs', 'moderation', 'admin-log']) {
    const id = env['FLUXER_ACTIVITY_' + view.replace('-', '_').toUpperCase()];
    if (!id) continue;
    if (!valid(id) || messages.has(id)) return null;
    messages.set(id, view);
  }
  return messages.size ? { guild, bot, messages } : null;
}
function opGamesConfig(env) {
  const guild = env.FLUXER_GAMES_GUILD;
  const forum = env.FLUXER_GAMES_FORUM;
  const bot = env.FLUXER_GAMES_BOT;
  if (![guild,forum,bot].every(v => typeof v === 'string' && /^[1-9]\d{0,19}$/.test(v))) return null;
  return {guild,forum,bot};
}
const opGamesSettings = opGamesConfig(opSettings);
const opActivitySettings = opActivityConfig(opSettings);
async function opActivityResponse(ctx, result, mode) {
  const settings = opActivitySettings;
  if ((!settings && !opGamesSettings) || !opSock || !opFile) return result;
  const user = ctx.get('user');
  if (ctx.get('authTokenType') !== 'session' || !user || user.isBot ||
      ctx.get('authSession')?.userId !== user.id) return result;
  const values = new Map();
  async function render(message) {
    const games = opGamesSettings;
    // Keep search and bulk forum previews neutral. Only a native bot-owned
    // starter in the exact configured game forum is eligible on open.
    if (games && mode !== 'bulk' && message?.id && message.id === message.channel_id &&
        message.author?.id === games.bot && message.author.bot && !message.webhook_id &&
        message.type === 0 && typeof message.content === 'string') {
      const match = /^OpenPak game · ([1-9]\d{0,18})\n/.exec(message.content);
      if (!match) return message;
      ctx.header('Cache-Control', 'private, no-store');
      try {
        const channel = await ctx.get('channelRepository').channelData.findUnique(BigInt(message.id));
        if (channel?.type !== 11 || String(channel.guildId) !== games.guild ||
            String(channel.parentId) !== games.forum || String(channel.ownerId) !== games.bot) return message;
        const sub = await opSubject(user.id);
        if (!sub) return message;
        const {value} = await opRPC('/game', {actor:sub, action:match[1]});
        if (typeof value !== 'string' || !value || value.length > 2000) return message;
        return {...message,content:value};
      } catch {
        return message;
      }
    }
    const view = settings?.messages.get(message?.id);
    if (!view || message.author?.id !== settings.bot || !message.author.bot ||
        message.webhook_id || message.type !== 0 || !message.channel_id) return message;
    ctx.header('Cache-Control', 'private, no-store');
    try {
      const channel = await ctx.get('channelRepository').channelData.findUnique(BigInt(message.channel_id));
      if (String(channel?.guildId) !== settings.guild || channel.type !== 0 || channel.name !== view)
        return message;
      if (!values.has(view)) {
        values.set(view, (async () => {
          const sub = await opSubject(user.id);
          if (!sub) return null;
          const { value } = await opRPC('/activity', { actor: sub, action: view });
          return typeof value === 'string' && value.length && value.length <= 2000 ? value : null;
        })());
      }
      const content = await values.get(view);
      return content ? { ...message, content } : message;
    } catch {
      return message;
    }
  }
  if (mode === 'one') return render(result);
  const list = (items) => Promise.all(items.map(render));
  if (mode === 'bulk') return {
    ...result,
    channels: await Promise.all(result.channels.map(async (ch) => ({
      ...ch, messages: await list(ch.messages),
    }))),
  };
  return list(result);
}
