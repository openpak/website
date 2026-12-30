// Synthetic Fluxer services for TestDMTransport. Use only a test socket.
import {readFileSync} from 'node:fs';
import {createServer} from 'node:http';
import {randomUUID} from 'node:crypto';
import vm from 'node:vm';

const identities = new Map([[1n,'a'.repeat(43)],[2n,'b'.repeat(43)]]);
const channel = {type:1,id:3n,guildId:null,recipientIds:new Set(identities.keys())};
const messages = [];
const read = new Map();
const services = {
  ssoService:{
    ssoIdentityRepository:{findUserId:(_,sub)=>[...identities].find(([,s])=>sub===s)?.[0]},
    singleCommunityService:{getStockCommunityId:()=>4n},guildRepository:{getMember:()=>true},
    hasSecondFactor:()=>false
  },
  userRepository:{findUnique:id=>({id,flags:1n}),listPrivateChannels:()=>[channel],getRelationship:(_a,_b,type)=>type===1},
  messageRequestService:{
    sendMessage({user,channelId,data}) {
      channel.lastMessageId = 1582536474367098880n + BigInt(messages.length);
      const message = {id:String(channel.lastMessageId),channel_id:String(channelId),
        author:{id:String(user.id)},content:data.content,timestamp:new Date().toISOString()};
      messages.unshift(message);
      return message;
    },
    listMessages:()=>messages
  },
  channelRepository:{messages:{getMessage:(channelId,id)=>{
    const row=messages.find(m=>m.id===String(id));
    return row && {id,channelId,authorId:BigInt(row.author.id)};
  }}},
  readStateService:{getReadState:id=>read.get(id),ackMessage:({userId,messageId})=>read.set(userId,{lastMessageId:messageId})}
};
const scope=vm.createContext({
  opIssuer:'openpak',opSubject:id=>identities.get(id),opSessionAllowed:()=>true,
  isSignInRefused:()=>false,UserFlags:{HAS_SESSION_STARTED:1n},ChannelTypes:{DM:1},RelationshipTypes:{FRIEND:1,BLOCKED:2},
  MessageRequestSchema:{parse:data=>data},opReviewerServer:createServer,crypto6:{randomUUID},
  createApiContext:()=>({}),createRequestCache:()=>({}),RequestServices:function(){return services;},
  opBindRuntimeSocket:(server,path)=>server.listen(path,()=>process.stdout.write('ready\n'))
});
vm.runInContext(readFileSync('../../scripts/fluxer-native/direct-messages.js','utf8'),scope);
scope.opStartDirectMessages(process.argv[2]);
