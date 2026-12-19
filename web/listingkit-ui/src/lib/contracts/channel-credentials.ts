import {z} from "zod";
import {routeFact} from "./model-route-pricing";
import {documentedOpenAIModel} from "./official-openai-services";
import {beijingBailianBaseURL,enterpriseBailianCatalogTemplate,enterpriseBailianConnection} from "./enterprise-bailian-catalog";

const credentialRevision=z.string().regex(/^(0|[1-9][0-9]{0,18})$/).refine(v=>BigInt(v)<BigInt(2)**BigInt(63));
const expectedRevision=credentialRevision.refine(v=>BigInt(v)<BigInt(2)**BigInt(62));

export const openAIQueryModel="gpt-5.4-mini-2026-03-17";
const modelQueryReference=z.strictObject({id:routeFact.max(64),version:routeFact});
export const modelQueryTargets=z.array(z.strictObject({connectionId:routeFact,reference:modelQueryReference})).max(128);
export const modelQueryInput=z.strictObject({expectedMemberId:routeFact,expectedRevision:expectedRevision.refine(v=>v!=="0"),reference:modelQueryReference});
export const modelQueryResult=z.strictObject({
 organizationId:routeFact,actorId:routeFact,memberId:routeFact,connectionId:routeFact,expectedRevision,
 reference:modelQueryReference,
 result:z.strictObject({
  model:z.literal(openAIQueryModel),
  status:z.enum(["found","unconfirmed","invalid-key","authentication-rejected","read-forbidden","region-restricted","rejected","not-found","rate-limited","timeout","unavailable"]),
  checkedAt:z.iso.datetime(),retryAfter:z.iso.datetime().optional(),
 }).refine(v=>!v.retryAfter||v.status==="rate-limited"&&Date.parse(v.retryAfter)>Date.parse(v.checkedAt)),
});
export type ModelQueryInput=z.infer<typeof modelQueryInput>;
export type ModelQueryResult=z.infer<typeof modelQueryResult>;
export function matchesModelQuery(result:ModelQueryResult,scope:{userId:string;organizationId:string},connectionId:string,input:ModelQueryInput){
 return result.organizationId===scope.organizationId&&result.actorId===scope.userId&&result.memberId===input.expectedMemberId&&result.connectionId===connectionId&&result.expectedRevision===input.expectedRevision&&result.reference.id===input.reference.id&&result.reference.version===input.reference.version;
}

const secret=z.string().min(1).max(4096).refine(v=>v.trim()===v&&new TextEncoder().encode(v).length<=4096);
const account=z.string().min(1).max(128).regex(/^[^\x00-\x1f\x7f-\x9f]+$/).refine(v=>v.trim()===v&&new TextEncoder().encode(v).length<=128);
export const credentialInput=z.discriminatedUnion("action",[
 z.strictObject({action:z.literal("set-key"),expectedRevision,expectedMemberId:routeFact.optional(),account:account.optional(),apiKey:secret}),
 z.strictObject({action:z.literal("disable"),expectedRevision,expectedMemberId:routeFact.optional()}),
]);
const presetRegistrationTemplate=z.enum(["anthropic-official-messages-v1","ark-beijing-chat-v1","deepseek-official-chat-v1","google-gemini-content-v1","minimax-cn-chat-v1","moonshot-cn-chat-v1","openrouter-chat-v1","siliconflow-cn-chat-v1","zhipu-cn-chat-v1"]);
export type PresetRegistrationTemplate=z.infer<typeof presetRegistrationTemplate>;
export function isPresetRegistrationTemplate(value:unknown):value is PresetRegistrationTemplate{return presetRegistrationTemplate.safeParse(value).success}
export const legacyChannelTemplate=z.enum(["openai-mini-v1","openai-compatible-mini-v1","grsai-product-image-v1","platform-grsai-product-image-v1","toapis-product-image-v1","grsai-responses-v1","openai-responses-v1","bailian-responses-v1"]);
const platformTextSetupTemplate=z.enum(["platform-bailian-text-setup-v1","platform-grsai-text-setup-v1"]);
export type PlatformTextSetupTemplate=z.infer<typeof platformTextSetupTemplate>;
export const platformTextSetupTemplates=z.array(platformTextSetupTemplate).max(2).refine(list=>new Set(list).size===list.length).optional();
export function isPlatformTextSetupTemplate(value:unknown):value is PlatformTextSetupTemplate{return platformTextSetupTemplate.safeParse(value).success}
export function isCredentialSetupTemplate(value:unknown){return isPresetRegistrationTemplate(value)||isPlatformTextSetupTemplate(value)}
export const channelTemplate=z.enum([...legacyChannelTemplate.options,...presetRegistrationTemplate.options,...platformTextSetupTemplate.options,enterpriseBailianCatalogTemplate]);
export const channelName=account;
export const channelBaseUrl=z.url().max(2048).refine(v=>v.startsWith("https://"));
export const channelAPIKey=secret;
// Fixed official addresses come from the server's registry, not from the
// browser. This contract validates their presentation shape only.
const presetDisplayAddress=z.string().max(512).regex(/^https:\/\/(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}(?:\/[a-z0-9-]+)*$/);
const presetRegistrationDescriptor=z.strictObject({template:presetRegistrationTemplate,baseUrl:presetDisplayAddress});
export const presetRegistrationTemplates=z.array(presetRegistrationDescriptor).max(presetRegistrationTemplate.options.length)
 .refine(list=>new Set(list.map(p=>p.template)).size===list.length).optional();
export type PresetRegistrationDescriptor=z.infer<typeof presetRegistrationDescriptor>;
export const platformSetupGRSaiBase="https://grsaiapi.com/v1";
const setupBailianBase=/^https:\/\/[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.cn-beijing\.maas\.aliyuncs\.com(?:\/compatible-mode\/v1)?\/?$/;
export function canonicalSetupBase(template:string,base?:string){
 if(template==="platform-grsai-text-setup-v1")return base===undefined||base===platformSetupGRSaiBase?platformSetupGRSaiBase:undefined;
 if(template!=="platform-bailian-text-setup-v1"||!base||!setupBailianBase.test(base))return undefined;
 return new URL(base).origin+"/compatible-mode/v1";
}
export const presetRegistrationIntent=z.union([presetRegistrationDescriptor.extend({name:channelName}),
 z.strictObject({template:platformTextSetupTemplate,name:channelName,baseUrl:presetDisplayAddress})
 .refine(value=>canonicalSetupBase(value.template,value.baseUrl)===value.baseUrl)]);
export type PresetRegistrationIntent=z.infer<typeof presetRegistrationIntent>;
export function validPresetCreateRequest(input:{template:string;baseUrl?:string;apiKey:string}) {
 if(isPlatformTextSetupTemplate(input.template))return !!canonicalSetupBase(input.template,input.baseUrl)&&
  (input.template!=="platform-grsai-text-setup-v1"||input.baseUrl===undefined)&&!/[\p{Cc}\p{Cs}]/u.test(input.apiKey);
 return !isPresetRegistrationTemplate(input.template)||input.baseUrl===undefined&&!/[\p{Cc}\p{Cs}]/u.test(input.apiKey);
}
export const channelRegistration=z.strictObject({
 organizationId:routeFact,connectionId:routeFact,template:channelTemplate,name:account,revision:credentialRevision,
});
const connectionShape=z.strictObject({
 organizationId:routeFact,connectionId:routeFact,provider:routeFact,channel:routeFact,region:routeFact,
 account:z.union([account,z.literal("")]),revision:credentialRevision,enabled:z.boolean(),keyPresent:z.boolean(),
 models:z.array(z.strictObject({id:routeFact,version:routeFact,model:routeFact,category:z.enum(["text","multimodal","image-generation"])})).max(128),
 registration:channelRegistration.optional(),baseUrl:channelBaseUrl.optional(),readOnly:z.literal(true).optional(),
}).refine(c=>c.revision==="0"?!c.enabled&&!c.keyPresent&&c.account==="":!!c.account&&c.keyPresent);
function setupIdentity(c:z.infer<typeof connectionShape>){
 return c.organizationId==="platform-model-channel-owner"&&c.models.length===0&&
  (c.channel==="platform-bailian-text-setup-v1"?c.provider==="bailian"&&c.region==="cn-beijing":c.provider==="grsai"&&c.region==="global");
}
const enterpriseBailianAccount=(c:z.infer<typeof connectionShape>)=>c.organizationId!=="platform-model-channel-owner"&&
 c.provider==="bailian"&&c.region==="cn-beijing"&&c.models.length===0&&enterpriseBailianConnection.safeParse(c.connectionId).success;
export const managedConnection=connectionShape.refine(c=>{
  if(c.channel===enterpriseBailianCatalogTemplate||c.registration?.template===enterpriseBailianCatalogTemplate)
   return enterpriseBailianAccount(c)&&beijingBailianBaseURL.safeParse(c.baseUrl).success&&c.registration?.template===c.channel&&
    c.organizationId===c.registration.organizationId&&c.connectionId===c.registration.connectionId;
  const registered=c.registration;
  if(!isCredentialSetupTemplate(c.channel)&&!isCredentialSetupTemplate(registered?.template))return true;
  if(isPlatformTextSetupTemplate(c.channel)&&(!setupIdentity(c)||!c.baseUrl||canonicalSetupBase(c.channel,c.baseUrl)!==c.baseUrl))return false;
  return registered!==undefined&&registered.template===c.channel&&registered.organizationId===c.organizationId&&
   registered.connectionId===c.connectionId&&presetDisplayAddress.safeParse(c.baseUrl).success&&c.models.length===0;
 });
const createRegistrationResult=z.strictObject({registration:channelRegistration,connection:managedConnection});
export function hasPresetCreateIdentity(result:z.infer<typeof createRegistrationResult>) {
 const {connection:c,registration:r}=result;
 if(!isCredentialSetupTemplate(r.template)&&!isCredentialSetupTemplate(c.channel))return true;
 const nested=c.registration;
 return nested!==undefined&&nested.template===r.template&&nested.name===r.name&&nested.revision===r.revision&&
  nested.connectionId===r.connectionId&&nested.organizationId===r.organizationId&&c.channel===r.template&&
  c.organizationId===r.organizationId&&c.connectionId===r.connectionId&&c.revision==="1"&&r.revision==="1"&&c.enabled&&c.keyPresent;
}
// The server owns the result. The client compares it with the action it was
// waiting for; the preserved address is never used as an outgoing target.
export function matchesPresetCreateResult(value:unknown,expected:{template:string;name:string;baseUrl?:string}) {
 const parsed=createRegistrationResult.safeParse(value);
 return parsed.success&&hasPresetCreateIdentity(parsed.data)&&parsed.data.registration.template===expected.template&&
  parsed.data.registration.name===expected.name&&
  (isPlatformTextSetupTemplate(expected.template)?parsed.data.connection.baseUrl===canonicalSetupBase(expected.template,expected.baseUrl):
   expected.baseUrl===undefined||parsed.data.connection.baseUrl===expected.baseUrl);
}

export const credentialConnections=z.strictObject({organizationId:routeFact,canManage:z.boolean(),connections:z.array(managedConnection).max(128),modelQueryTargets:modelQueryTargets.optional()}).refine(v=>{
 const connections=new Map(v.connections.map(c=>[c.connectionId,c]));
 const targets=v.modelQueryTargets??[];
 return connections.size===v.connections.length&&v.connections.every(c=>c.organizationId===v.organizationId)&&
  new Set(targets.map(t=>t.connectionId)).size===targets.length&&targets.every(t=>{
   const c=connections.get(t.connectionId);
   return c?.provider==="openai"&&c.channel==="openai-direct"&&c.models.some(m=>m.category==="text"&&m.model===openAIQueryModel&&m.id===t.reference.id&&m.version===t.reference.version);
  });
});
export const credentialReceipt=z.strictObject({receipt:z.strictObject({
 organizationId:routeFact,actorId:routeFact,requestKey:routeFact,connectionId:routeFact,expectedRevision:credentialRevision,
 action:z.enum(["set-key","disable"]),connection:z.union([managedConnection,connectionShape.refine(c=>
  !c.baseUrl&&!c.registration&&(isPlatformTextSetupTemplate(c.channel)&&setupIdentity(c)||
   c.channel===enterpriseBailianCatalogTemplate&&enterpriseBailianAccount(c)))]),
}).refine(r=>r.connection.organizationId===r.organizationId&&r.connection.connectionId===r.connectionId&&BigInt(r.connection.revision)===BigInt(r.expectedRevision)+BigInt(1)&&r.connection.enabled===(r.action==="set-key")&&r.connection.keyPresent)});

// This is the only persisted command shape. In particular it cannot accept an
// input/body/Key, even when the existing generic pending helper is reused.
export const credentialPending=z.strictObject({key:z.uuid(),userId:routeFact,organizationId:routeFact,connectionId:routeFact,expectedRevision:credentialRevision,action:z.enum(["set-key","disable"])});
export type ManagedConnection=z.infer<typeof managedConnection>;
export type CredentialInput=z.infer<typeof credentialInput>;
export type CredentialPending=z.infer<typeof credentialPending>;
export type CredentialReceipt=z.infer<typeof credentialReceipt>["receipt"];
export function matchesCredentialReceipt(receipt:CredentialReceipt,intent:Omit<CredentialPending,"key">&{key:string}){
 return receipt.organizationId===intent.organizationId&&receipt.actorId===intent.userId&&receipt.requestKey===intent.key&&receipt.connectionId===intent.connectionId&&receipt.expectedRevision===intent.expectedRevision&&receipt.action===intent.action;
}

export const directoryConnectionID=routeFact.regex(/^uc-[a-f0-9]{8}-[a-f0-9]{4}-8[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$/);
const directoryAccount=z.strictObject({connectionId:directoryConnectionID,revision:modelQueryInput.shape.expectedRevision});
export const providerOperations=z.strictObject({
 directoryTemplates:z.array(legacyChannelTemplate).max(2),
 directoryTarget:directoryAccount.optional(),
 directoryNeedsMaintenance:directoryAccount.optional(),
}).refine(value=>!value.directoryTarget||!value.directoryNeedsMaintenance).nullish();
export const providerInput=modelQueryInput.omit({reference:true});
export const providerResult=z.strictObject({
 organizationId:routeFact,actorId:routeFact,memberId:routeFact,connectionId:routeFact,expectedRevision,
 result:z.strictObject({
  status:z.enum(["configured","metadata-only","mismatch","disabled","missing-key","unsupported","denied","throttled","unavailable","timeout","unconfirmed","partial","listed","empty",
   "directory-authorization-stale","directory-authentication-rejected","directory-permission-denied","directory-network-error"]),
  checkedAt:z.iso.datetime(),retryAfter:z.iso.datetime().optional(),
  models:z.array(z.string().max(128).refine(documentedOpenAIModel)).max(1024).optional(),
 }).refine(v=>(!v.retryAfter||v.status==="throttled"&&Date.parse(v.retryAfter)>Date.parse(v.checkedAt))&&
  (v.status==="listed"?!!v.models?.length:v.status==="partial"||!v.models)&&(!v.models||new Set(v.models).size===v.models.length)),
});
export type ProviderOperations=z.infer<typeof providerOperations>;
export type ProviderResult=z.infer<typeof providerResult>["result"];
