// SPDX-License-Identifier: AGPL-3.0-or-later
// Only a fresh, standalone direct message accepted by the stock service can
// invoke Pakka. Never consume a ticket reply, edit, forwarded message or group.
const opReportSeen = new Map();
let opUploadCount = 0;

// The stock message service has already accepted the DM. Use its own
// attachment ID and storage path, never a URL or a client-supplied key.
async function opVerseAttachment(ctx, channelId, files, request) {
  if (opSettings.FLUXER_VERSE_UPLOADS !== true) return 'OpenVerse uploads are disabled.';
  if (files.length !== 1 || !/^(?:menu )?!verse [^ ]+ (draft|reply|spoiler|spoiler-reply) /.test(request.action))
    return 'Attach one file to a new OpenVerse draft or reply.';
  const file = files[0];
  const limit = 16 * 1024 * 1024;
  if (!file || !/^[1-9]\d{0,19}$/.test(file.id) || typeof file.filename !== 'string' ||
      !file.filename || file.filename === '.' || file.filename === '..' || /[\/\\\x00-\x1f]/.test(file.filename) ||
      !Number.isSafeInteger(file.size) || file.size < 1 || file.size > limit)
    return 'Choose a PNG, JPEG or GIF up to 8 MiB or an MP4 up to 16 MiB.';
  if (opUploadCount >= 2) return 'Media busy. Please try again shortly.';
  opUploadCount++;
  try {
    const key = makeAttachmentCdnKey(channelId, file.id, file.filename);
    const bytes = await ctx.get('storageService').readObject(Config.s3.buckets.cdn, key, file.size);
    if (bytes.length !== file.size) return 'Attachment unavailable. Please try again.';
    const result=await opRPC('/verse-media', request, bytes);
    return request.action.startsWith('menu ') ? result : result.value;
  } catch {
    return 'Could not preview this attachment. Check the file and try again.';
  } finally {
    opUploadCount--;
  }
}
function opPakkaHelp(id) {
  const lines = ['**Pakka · OpenPak**', 'Send one command per new message here.'];
  if (opSettings.FLUXER_REPORT_BOT === id)
    lines.push('**Games** · Search with `!games mario kart`. Use the number beside a game in place of 42.',
      '**Online play** · `!game 42` shows setups and how to report a result.');
  if (opSettings.FLUXER_VERSE_BOT === id)
    lines.push('**OpenVerse** · `!verse 42` reads a game community. `!verse 42 draft Hello` previews a public post.');
  if (opSettings.FLUXER_CALENDAR_BOT === id)
    lines.push('**Calendar** · `!events` shows events and reminder codes. `!reminders` lists your reminders.');
  if (opSettings.FLUXER_LOBBY_BOT === id)
    lines.push('**Groups** · `!lobbies` finds groups. `!lobby games kart` starts a search to host a public group.');
  if (opSettings.FLUXER_ACCOUNT_BOT === id)
    lines.push('**Account** · `!account play` shows your play history. `!account trophies` shows PS3 trophies.');
  if (opSettings.FLUXER_PROFILE_BOT === id)
    lines.push('**Privacy** · `!visibility` checks who can see your game activity.');
  lines.push('Use Reply for support tickets only. Never send passwords or verification codes.');
  return lines.join('\n');
}

async function opGameReport(ctx, response, data, clientIp, attachFiles) {
  const text = response?.content;
  if (typeof text !== 'string') return;
  const interactive = opSettings.FLUXER_HOME_ACTIONS === true;
  // Only an explicit search prompt can consume the next plain title.
  const pending = interactive && !text.startsWith('!') && opHomeMenus.get(ctx.get('user')?.id);
  const post = pending?.post && Date.now()<pending.expires && String(pending.channelId)===response.channel_id ? pending.post : undefined;
  const help = text === '!help' || (!post && interactive && /^(?:hi|hello|menu|👋[🏻-🏿]?)$/iu.test(text.trim()));
  const search = !help && pending?.search && String(pending.channelId) === response.channel_id ? pending.search : undefined;
  if (search && (!/^[\p{L}\p{N}][\p{L}\p{M}\p{N} .,:&'’()+!?-]{0,79}$/u.test(text.trim()) ||
      text.includes('\n') || text.includes('\r') || Buffer.byteLength(text) > 160)) return;
  const verse = !!post || /^!verse(?: |$)/.test(response?.content);
  const serverSearch = search==='🕹️';
  const lobby = serverSearch || /^!lobb(?:y|ies)(?: |$)/.test(response?.content);
  const calendar = /^!(events|reminders|remind|forget)(?: |$)/.test(response?.content);
  const rankSearch = search==='📊';
  const account = rankSearch || /^!account(?: |$)/.test(response?.content);
  const visibility = /^!visibility(?: |$)/.test(response?.content);
  const id = account ? opSettings.FLUXER_ACCOUNT_BOT : visibility ? opSettings.FLUXER_PROFILE_BOT : calendar ? opSettings.FLUXER_CALENDAR_BOT : lobby ? opSettings.FLUXER_LOBBY_BOT : verse ? opSettings.FLUXER_VERSE_BOT : opSettings.FLUXER_REPORT_BOT;
  if (!opSock || !opFile || typeof id !== 'string' || !/^[1-9]\d{0,19}$/.test(id)) return;
  if (post && post.thread!==undefined && !opThreadRef(post.thread)) return;
  const draftMode = post?.thread ? (post.spoiler?' spoiler-reply ':' reply ')+post.thread+' ' :
    post?.spoiler?' spoiler ':' draft ';
  const command = post ? 'menu !verse '+post.game+draftMode+text : rankSearch ? 'menu !account rankings 1 find '+text.trim() : serverSearch ? '!lobby servers' : search ? '!games ' + text.trim() : text;
  if (typeof command !== 'string' || (!help && !verse && !lobby && !calendar && !account && !visibility && !/^!(games?|result)(?: |$)/.test(command)) ||
      command.length > (verse ? 900 : 240) || /[\r\n]/.test(command) || data.content !== text ||
      response.type !== 0 || data.message_reference || response.message_reference ||
      response.webhook_id || (!verse && response.attachments?.length) || response.edited_timestamp) return;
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
  if (calendar && opSettings.FLUXER_CALENDAR_ACTIONS === true) opCalendarMenus.delete(actor.id);
  const reports = opSettings.FLUXER_REPORT_ACTIONS === true && /^!(games?|result)(?: |$)/.test(command);
  const groups = lobby && opSettings.FLUXER_LOBBY_ACTIONS === true;
  if (groups) opGroupMenus.delete(actor.id);
  if (reports) opReportMenus.delete(actor.id);
  const request = { actor: sub, action: command };
  const preview = verse && opSettings.FLUXER_VERSE_PREVIEWS === true &&
    /^!verse [^ ]+(?: (?:popular|fresh|thread|reveal)(?: |$)|$)/.test(command);
  if ((help || search || post) && !(await opSessionAllowed(actor.id))) return;
  if ((search || post) && (pending.actor !== sub || pending.channelId !== channelId ||
      pending.bot !== botId || Date.now() >= pending.expires || opHomeMenus.get(actor.id) !== pending ||
      ((post || search === '🌐') ? opSettings.FLUXER_VERSE_BOT !== id : rankSearch ? !opHomeEnabled(id) : serverSearch ? !groups || !opHomeEnabled(id) : !reports))) return;
  const navigation=opSettings.FLUXER_HOME_ACTIONS===true && opHomeEnabled(id);
  if (navigation) opClearMenus(actor.id);
  let result = help ? {value: opPakkaHelp(id)}
    : calendar ? await opCalendarCommand(request, response, id)
    : response.attachments?.length
    ? await opVerseAttachment(ctx, channelId, response.attachments, request)
    : await opRPC(account ? '/account' : visibility ? '/visibility' : lobby ? '/lobby' : preview ? '/verse-preview' : verse ? '/verse' : '/game-report', request);
  if (typeof result==='string') result={value:result};
  if (rankSearch && (!(await opSessionAllowed(actor.id)) || await opSubject(actor.id)!==sub || Date.now()>=pending.expires)) return;
  const menu = rankSearch ? opRankCard(result,{filter:text.trim()}) : navigation && groups && command==='!lobby servers'
    ? opServerCard(result,{filter:serverSearch?text.trim():''})
    : post ? opPostReview(result,post) : search ? ((search === '🌐' ? opVersePicker(result,command) : opReportMenu(result,command)) ??
    {home:true,search,actions:new Map(),content:'**No matching games**\nSend a shorter title or console, or tap 🏠 to cancel.'})
    : help && navigation ? opHomeCard(id) : groups ? opGroupMenu(result) : reports ? opReportMenu(result,command) : calendar && opSettings.FLUXER_CALENDAR_ACTIONS === true ? opCalendarMenu(result, command) : undefined;
  const value = menu?.content ?? (reports && result.receipt ? result.receipt : result.value);
  if (typeof value !== 'string' || !value || value.length > 2000) return;
  const viewer = { kind: 'user', userId: bot.id, bot: true, capable: true };
  const reply = { content:value, allowed_mentions:{parse:[]}, nonce:response.id };
  const service = ctx.get('messageRequestService');
  let staged;
  try {
    if (preview && result.bytes?.length) {
      try {
        staged = await opAttachPreview(ctx, bot, channelId, viewer, result, reply, clientIp, attachFiles);
      } catch {
        delete reply.attachments;
        reply.content += '\nAttachment unavailable.';
      }
    }
    const sent = await service.sendMessage({viewer, user:bot, channelId, requestCache:ctx.get('requestCache'), data:reply});
    if (menu || navigation) await opPrivateControls(ctx,bot,sub,actor.id,channelId,sent,
      menu ?? {home:true,content:reply.content,actions:new Map()});
  } catch (error) {
    if (staged) await staged();
    throw error;
  }
}

// Stage through the normal permission, quota and multipart attachment path.
// Only the verified website socket can supply media. Never parse the caption
// or a URL supplied by a player as a file reference.
async function opAttachPreview(ctx, bot, channelId, viewer, result, reply, clientIp, attachFiles) {
  const ext = new Map([['image/png','png'],['image/jpeg','jpg'],['image/gif','gif'],['video/mp4','mp4']]).get(result.mime);
  if (!ext) throw Error('Unsupported media');
  const files = ctx.get('channelService').attachments;
  const upload = await files.prepareFormDataUpload({userId:bot.id, viewer, channelId});
  if (result.bytes.length > upload.maxFileSize) throw Error('Attachment too large');
  await upload.assertCanAttachFiles();
  const filename = result.avatar===true ? 'openpak-avatar.png' : 'openverse.' + ext;
  const { Readable } = await import('node:stream');
  const uploadKey = await files.storeFormDataFile({
    body:Readable.from([result.bytes]), filename,
    holder:{sender:'user:' + bot.id, clientIp:clientIp(ctx)},
  });
  const clean = () => files.deleteFormDataFiles([uploadKey]);
  try {
    await attachFiles(ctx, bot, channelId, reply, [{index:0, filename, uploadKey, size:result.bytes.length}]);
    return clean;
  } catch (error) {
    await clean();
    throw error;
  }
}
