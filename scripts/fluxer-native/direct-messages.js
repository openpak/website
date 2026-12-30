// SPDX-License-Identifier: AGPL-3.0-or-later
// Private website adapter. Never register these handlers on the public router.
// HOME Chat and Companion can be a player's first messaging client. Both
// use HTTP without opening the gateway that normally starts this session.
async function opMessagingUser(user, sso, rpc, requestCache) {
  if (user.flags & UserFlags.HAS_SESSION_STARTED) return user;
  const id = user.id;
  const userData = await rpc.getUserData({userId:id,includePrivateChannels:false,
    favoritesCapable:false,timingSteps:{}});
  async function allowed(candidate) {
    return candidate?.id === id && !candidate.isBot && !isSignInRefused(candidate) &&
      !await sso.hasSecondFactor(candidate);
  }
  if (!await allowed(userData?.user)) return null;
  const session = await rpc.sessionStartService.processSessionStart({userData,requestCache,clientIp:null});
  const started = session?.user;
  if (!await allowed(started) || !(started.flags & UserFlags.HAS_SESSION_STARTED)) return null;
  return started;
}

async function opDMUser(services, sub, actor) {
  if (typeof sub !== 'string' || !/^[A-Za-z0-9_-]{43}$/.test(sub)) return null;
  const sso = services.ssoService;
  const id = await sso.ssoIdentityRepository.findUserId(opIssuer, sub);
  if (!id || await opSubject(id) !== sub || !await opSessionAllowed(id)) return null;
  const guild = await sso.singleCommunityService.getStockCommunityId();
  if (!guild || !await sso.guildRepository.getMember(guild,id)) return null;
  const user = await services.userRepository.findUnique(id);
  if (!user || user.id !== id || user.isBot || isSignInRefused(user) ||
      (actor && await sso.hasSecondFactor(user))) return null;
  return user;
}

function opDirectPair(channel, id, peer) {
  return channel?.type === ChannelTypes.DM && channel.guildId == null &&
    channel.recipientIds?.size === 2 && id !== peer &&
    channel.recipientIds.has(id) && channel.recipientIds.has(peer);
}

async function opDMPermitted(users,id,peer) {
  return await users.getRelationship(id,peer,RelationshipTypes.FRIEND) &&
    !await users.getRelationship(id,peer,RelationshipTypes.BLOCKED) &&
    !await users.getRelationship(peer,id,RelationshipTypes.BLOCKED);
}

async function opDirectMessages(services, requestCache, input) {
  const {actor,peer,action,body,nonce,before,through} = input;
  let user = await opDMUser(services, actor, true);
  if (!user) return null;
  const id = user.id;
  const users = services.userRepository;
  const channels = await users.listPrivateChannels(id);
  if (action === 'list') {
    const conversations = [];
    for (const ch of channels) {
      if (!ch.lastMessageId || ch.type !== ChannelTypes.DM) continue;
      const other = [...ch.recipientIds].find(x => x !== id);
      if (!opDirectPair(ch,id,other) || !await opDMPermitted(users,id,other)) continue;
      const subject = await opSubject(other);
      if (!subject) continue;
      const read = await services.readStateService.getReadState(id,ch.id);
      conversations.push({subject,last:String(ch.lastMessageId),
        unread:(read?.lastMessageId ?? 0n) < ch.lastMessageId});
    }
    return {conversations};
  }
  const recipient = await opDMUser(services, peer, false);
  if (!recipient || recipient.id === id || !await opDMPermitted(users,id,recipient.id)) return null;
  const other = recipient.id;
  const snowflake = x => typeof x === 'string' && /^[1-9][0-9]{0,18}$/.test(x) && BigInt(x) <= 9223372036854775807n;
  const viewer = {kind:'user',userId:id,bot:false,capable:false};
  let channel = channels.find(ch => opDirectPair(ch,id,other));
  function project(m) {
    if (m.channel_id !== String(channel.id) || !snowflake(m.id) ||
        ![String(id),String(other)].includes(m.author?.id)) throw Error('Invalid DM response');
    return {id:m.id,mine:m.author.id === String(id),body:m.content ?? '',
      timestamp:m.timestamp,attachment:!!m.attachments?.length};
  }
  if (action === 'history') {
    if (before && !snowflake(before)) return null;
    if (!channel) return {messages:[]};
    const rows = await services.messageRequestService.listMessages({viewer,userId:id,
      channelId:channel.id,query:{limit:30,before:before ? BigInt(before) : undefined},
      requestCache,includeSaved:false});
    return {messages:rows.map(project)};
  }
  if (action === 'send') {
    if (typeof body !== 'string' || !body.trim() || body.length > 2000 ||
        typeof nonce !== 'string' || !/^[a-zA-Z0-9_-]{1,32}$/.test(nonce)) return null;
    const data = MessageRequestSchema.parse({content:body,nonce,allowed_mentions:{parse:[]}});
    user = await opMessagingUser(user,services.ssoService,services.rpcService,requestCache);
    if (!user) return null;
    if (!channel) {
      const opened = await services.userChannelRequestService.createPrivateChannel({
        userId:id,data:{recipient_id:other},requestCache});
      channel = await services.channelRepository.channelData.findUnique(BigInt(opened.id));
      if (!opDirectPair(channel,id,other)) return null;
    }
    const message = await services.messageRequestService.sendMessage({viewer,user,
      channelId:channel.id,data,requestCache});
    return {message:project(message)};
  }
  if (action !== 'read' || !channel || !snowflake(through)) return null;
  const messageId = BigInt(through);
  const msg = await services.channelRepository.messages.getMessage(channel.id,messageId);
  if (msg?.id !== messageId || msg.channelId !== channel.id ||
      (msg.authorId !== id && msg.authorId !== other)) return null;
  const read = await services.readStateService.getReadState(id,channel.id);
  if ((read?.lastMessageId ?? 0n) < messageId)
    await services.readStateService.ackMessage({userId:id,channelId:channel.id,messageId,
      mentionCount:0,capable:false,channel:{type:channel.type,guildId:channel.guildId}});
  return {ok:true};
}

function opStartDirectMessages(dir) {
  const server = opReviewerServer({maxHeaderSize:1024,requestTimeout:5000}, async (req,res) => {
    res.setHeader('Cache-Control','no-store');
    res.statusCode = 403;
    try {
      if (req.method !== 'POST' || req.url !== '/v1/dms' ||
          !(Number(req.headers['content-length']) <= 16384)) return;
      let body = '';
      for await (const chunk of req.setEncoding('utf8')) body += chunk;
      const context = createApiContext({requestId:crypto6.randomUUID(),clientIp:'127.0.0.1',
        userAgent:null,locale:null,blockedNetworkSignIn:null});
      const cache = createRequestCache();
      const value = await opDirectMessages(new RequestServices(context,null,cache), cache, JSON.parse(body));
      if (value) {
        const payload = JSON.stringify(value);
        res.statusCode = 200;
        res.write(payload);
      }
    } catch { res.statusCode = 503; }
    finally { res.end(); }
  });
  opBindRuntimeSocket(server,dir + '/dms.sock','Community messages',()=>{});
}
