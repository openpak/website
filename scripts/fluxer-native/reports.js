// SPDX-License-Identifier: AGPL-3.0-or-later
// Only a fresh, standalone direct message accepted by the stock service can
// invoke Pakka. Never consume a ticket reply, edit, forwarded message or group.
const opReportSeen = new Map();
async function opGameReport(ctx, response, data) {
  const verse = /^!verse(?: |$)/.test(response?.content);
  const id = verse ? opSettings.FLUXER_VERSE_BOT : opSettings.FLUXER_REPORT_BOT;
  if (!opSock || !opFile || typeof id !== 'string' || !/^[1-9]\d{0,19}$/.test(id)) return;
  const command = response?.content;
  if (typeof command !== 'string' || (!verse && !/^!(games?|result)(?: |$)/.test(command)) ||
      command.length > (verse ? 900 : 240) || /[\r\n]/.test(command) || data.content !== command ||
      response.type !== 0 || data.message_reference || response.message_reference ||
      response.webhook_id || response.attachments?.length || response.edited_timestamp) return;
  const actor = ctx.get('user');
  if (!actor || actor.isBot || ctx.get('authTokenType') !== 'session' ||
      ctx.get('authSession')?.userId !== actor.id || response.author?.id !== String(actor.id)) return;
  const now = Date.now();
  const created = Date.parse(response.timestamp);
  if (!Number.isFinite(created) || Math.abs(now - created) > 30000 || opReportSeen.has(response.id)) return;
  const channelId = BigInt(response.channel_id);
  const channel = await ctx.get('channelRepository').channelData.findUnique(channelId);
  const botId = BigInt(id);
  if (channel?.type !== 1 || channel.guildId != null || channel.recipientIds?.size !== 2 ||
      !channel.recipientIds.has(actor.id) || !channel.recipientIds.has(botId)) return;
  const bot = await ctx.get('apiContext').services.users.findUnique(botId);
  if (!bot?.isBot || bot.id !== botId || isSignInRefused(bot)) return;
  const sub = await opSubject(actor.id);
  if (!sub || opReportSeen.has(response.id)) return;
  for (const [key, time] of opReportSeen) if (now - time > 65000) opReportSeen.delete(key);
  if (opReportSeen.size >= 4096) return;
  opReportSeen.set(response.id, now);
  const { value } = await opRPC(verse ? '/verse' : '/game-report', { actor: sub, action: command });
  if (typeof value !== 'string' || !value || value.length > 2000) return;
  await ctx.get('messageRequestService').sendMessage({
    viewer: { kind: 'user', userId: bot.id, bot: true, capable: true },
    user: bot, channelId, requestCache: ctx.get('requestCache'),
    data: { content: value, allowed_mentions: { parse: [] }, nonce: response.id },
  });
}
