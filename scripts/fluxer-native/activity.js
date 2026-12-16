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
const opActivitySettings = opActivityConfig(opSettings);
async function opActivityResponse(ctx, result, mode) {
  const settings = opActivitySettings;
  if (!settings || !opSock || !opFile) return result;
  const user = ctx.get('user');
  if (ctx.get('authTokenType') !== 'session' || !user || user.isBot ||
      ctx.get('authSession')?.userId !== user.id) return result;
  const values = new Map();
  async function render(message) {
    const view = settings.messages.get(message?.id);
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
