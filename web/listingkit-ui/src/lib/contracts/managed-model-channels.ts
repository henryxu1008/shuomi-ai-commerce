import {providerOperations,isPresetRegistrationTemplate,directoryConnectionID} from "./channel-credentials";
import {z} from "zod";
import {routeFact} from "./model-route-pricing";
import {modelAbilities,pendingAbilityPrices} from "./platform-model-channels";
import {channelAPIKey,channelBaseUrl,channelName,channelRegistration,channelTemplate,legacyChannelTemplate,managedConnection,modelQueryTargets,presetRegistrationTemplates,presetRegistrationIntent,hasPresetCreateIdentity,validPresetCreateRequest,isPlatformTextSetupTemplate} from "./channel-credentials";
import {beijingWorkspace,enterpriseBailianCatalogTemplate,enterpriseBailianConnection,enterpriseBailianModelID} from "./enterprise-bailian-catalog";

const connectionID=z.string().regex(/^uc-[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/);
const bindingID=z.string().regex(/^um-[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/);
const revision=z.string().regex(/^[1-9][0-9]{0,18}$/).refine(v=>BigInt(v)<BigInt(2)**BigInt(62));
const member={expectedMemberId:routeFact};
const receipt={actorId:routeFact,organizationId:routeFact,memberId:routeFact,requestKey:routeFact};
const bailianDraft=z.strictObject({model:enterpriseBailianModelID,version:routeFact.refine(v=>v!=="NONE"),credentialRevision:revision});
const bailianDraftView=z.strictObject({revision:routeFact,models:z.array(bailianDraft).max(32),canRegister:z.boolean(),unavailable:z.literal(true).optional()})
 .refine(v=>(v.revision==="NONE"?v.models.length===0:v.models.at(-1)?.version===v.revision)&&
  (!v.canRegister||!v.unavailable&&v.models.length<32)&&new Set(v.models.map(m=>m.model)).size===v.models.length);
export const enterpriseBailianDraftInput=z.strictObject({...member,model:enterpriseBailianModelID,expectedRevision:routeFact,expectedCredentialRevision:revision});
export const enterpriseBailianDraftReceipt=z.strictObject({...receipt,result:bailianDraft.extend({connectionId:enterpriseBailianConnection})});
export type EnterpriseBailianDraftView=z.infer<typeof bailianDraftView>;
const textModel=bailianDraft.extend({
 ready:z.boolean(),textReplyReused:z.literal(true).optional(),reason:routeFact.optional(),abilities:modelAbilities.optional(),
 commerceActionVerified:z.literal(true).optional(),commerceCapacityVerified:z.literal(true).optional(),
 commerceActionCurrent:z.literal(true).optional(),commerceDocumentsPending:z.literal(true).optional(),
}).refine(m=>(!m.textReplyReused||m.ready&&m.commerceActionCurrent)&&
 (m.commerceActionVerified||!(m.commerceActionCurrent||m.commerceCapacityVerified||m.commerceDocumentsPending)));
const textProvider=z.strictObject({
 currency:z.enum(["USD","CNY"]),maxCostMicros:z.number().int().positive(),revision:routeFact,canRegister:z.boolean(),
 commerceActionTestOnly:z.literal(true).optional(),commerceActionTestEnabled:z.literal(true).optional(),
 models:z.array(textModel).max(32),pendingAbilityPrices:pendingAbilityPrices.optional(),
}).refine(v=>(v.revision==="NONE"?v.models.length===0:v.models.at(-1)?.version===v.revision)&&
 (!v.canRegister||v.models.length<32)&&new Set(v.models.map(m=>m.model)).size===v.models.length&&
 (!v.pendingAbilityPrices||v.pendingAbilityPrices.every(row=>v.models.some(m=>m.model===row.model&&m.version===row.modelVersion)))&&
 (!v.commerceActionTestOnly||v.commerceActionTestEnabled)&&
 v.models.every(model=>(!v.commerceActionTestOnly||!model.ready)&&(v.commerceActionTestEnabled||!model.commerceActionVerified)));
export type EnterpriseTextProvider=z.infer<typeof textProvider>;
const inventoryModels=z.array(z.strictObject({model:enterpriseBailianModelID,abilities:modelAbilities})).min(1).max(32)
 .refine(rows=>new Set(rows.map(row=>row.model)).size===rows.length);
export type InventoryModels=z.infer<typeof inventoryModels>;
const binding=z.strictObject({organizationId:routeFact,bindingId:bindingID,connectionId:connectionID,template:legacyChannelTemplate,enabled:z.boolean()});
const registeredConnection=managedConnection.refine(c=>connectionID.safeParse(c.connectionId).success&&c.baseUrl&&
 c.registration?.connectionId===c.connectionId&&c.registration.organizationId===c.organizationId);
export const managedChannels=z.strictObject({
 organizationId:routeFact,channels:z.array(registeredConnection).max(128),bindings:z.array(binding).max(128),
 bindingTemplates:z.array(legacyChannelTemplate).max(2),presetRegistrationTemplates,canSave:z.boolean(),canRename:z.boolean(),canAttach:z.boolean(),
 grsaiImageRegistration:z.boolean().optional(),grsaiGlobalImageRegistration:z.literal(true).optional(),
 toapisImageRegistration:z.boolean().optional(),
 bailianAccountAvailable:z.literal(true).optional(),
 bailianDirectoryTargets:z.array(z.strictObject({connectionId:enterpriseBailianConnection,revision})).max(128).optional(),
 bailianDrafts:z.record(enterpriseBailianConnection,bailianDraftView).optional(),
 textProviders:z.record(directoryConnectionID,textProvider).optional(),
 modelInventory:z.record(directoryConnectionID,inventoryModels).optional(),
 bindingReadiness:z.array(z.strictObject({bindingId:bindingID,ready:z.boolean(),reason:z.string().max(64)})).max(128).optional(),
 providerOperations,modelQueryTargets:modelQueryTargets.nullable(),
}).refine(v=>v.channels.every(c=>c.organizationId===v.organizationId)&&v.bindings.every(b=>b.organizationId===v.organizationId)&&
 (!v.bailianAccountAvailable||v.canSave)&&
 Object.keys(v.modelInventory??{}).every(id=>!v.textProviders?.[id]&&v.channels.some(c=>c.connectionId===id&&
  (c.registration?.template==="openai-mini-v1"||c.registration?.template===enterpriseBailianCatalogTemplate||isPresetRegistrationTemplate(c.registration?.template)||
   c.registration?.template==="grsai-product-image-v1"&&c.provider==="grsai"&&c.channel==="grsai-product-image"&&c.region==="global"&&c.baseUrl==="https://grsaiapi.com")))&&
 Object.entries(v.textProviders??{}).every(([id,p])=>v.channels.some(c=>c.connectionId===id&&
  (c.registration?.template==="openai-mini-v1"||c.registration?.template===enterpriseBailianCatalogTemplate||isPresetRegistrationTemplate(c.registration?.template)||
   c.registration?.template==="grsai-product-image-v1"&&c.provider==="grsai"&&c.channel==="grsai-product-image"&&c.region==="global"&&c.baseUrl==="https://grsaiapi.com"&&p.currency==="CNY")&&
  // credentialRevision belongs to registration. A new test can verify the same draft after rotation.
  c.enabled&&c.keyPresent&&(!p.canRegister||!c.readOnly)&&(!p.commerceActionTestEnabled||
   p.maxCostMicros<=(p.currency==="USD"?10000:70000)&&(
    c.registration?.template==="openai-mini-v1"&&c.provider==="openai"&&p.currency==="USD"||
    c.registration?.template===enterpriseBailianCatalogTemplate&&c.provider==="bailian"&&p.currency==="CNY"||
    isPresetRegistrationTemplate(c.registration?.template)&&c.channel===c.registration.template))&&
  p.models.every(m=>BigInt(m.credentialRevision)<=BigInt(c.revision))))&&
 new Set(v.bailianDirectoryTargets?.map(t=>t.connectionId)).size===(v.bailianDirectoryTargets?.length??0)&&
 (v.bailianDirectoryTargets??[]).every(t=>v.channels.some(c=>c.connectionId===t.connectionId&&c.revision===t.revision&&
  c.channel===enterpriseBailianCatalogTemplate&&c.enabled&&c.keyPresent))&&
 Object.entries(v.bailianDrafts??{}).every(([id,d])=>v.channels.some(c=>c.connectionId===id&&c.channel===enterpriseBailianCatalogTemplate&&
  (!d.canRegister||v.bailianAccountAvailable&&c.enabled&&c.keyPresent&&!c.readOnly)&&d.models.every(m=>BigInt(m.credentialRevision)<=BigInt(c.revision)))));
export const grsaiChinaImageURL="https://grsai.dakka.com.cn";
export const createChannel=z.strictObject({...member,input:z.strictObject({
 template:channelTemplate,name:channelName,baseUrl:channelBaseUrl.optional(),workspace:beijingWorkspace.optional(),account:channelName.optional(),apiKey:channelAPIKey,
}).refine(validPresetCreateRequest).refine(v=>!isPlatformTextSetupTemplate(v.template)).refine(v=>
 v.template===enterpriseBailianCatalogTemplate?!!v.workspace&&!v.baseUrl&&!v.account:
 !v.workspace&&(v.template==="openai-compatible-mini-v1"?!!v.baseUrl:!v.baseUrl||v.template==="grsai-product-image-v1"&&v.baseUrl===grsaiChinaImageURL))});
export const renameChannel=z.strictObject({...member,input:z.strictObject({name:channelName,expectedRevision:revision})});
export const editBinding=z.strictObject({...member,input:z.discriminatedUnion("action",[
 z.strictObject({action:z.literal("attach"),expectedRevision:revision}),
 z.strictObject({action:z.literal("disable"),expectedRevision:revision,bindingId:bindingID}),
])});
export const createChannelReceipt=z.strictObject({...receipt,result:z.strictObject({registration:channelRegistration,connection:registeredConnection})})
 .refine(r=>hasPresetCreateIdentity(r.result)&&r.result.registration.organizationId===r.organizationId&&r.result.connection.organizationId===r.organizationId&&
  r.result.connection.connectionId===r.result.registration.connectionId&&r.result.connection.revision==="1"&&r.result.registration.revision==="1");
export const renameChannelReceipt=z.strictObject({...receipt,result:channelRegistration}).refine(r=>r.result.organizationId===r.organizationId);
export const editBindingReceipt=z.strictObject({...receipt,result:binding}).refine(r=>r.result.organizationId===r.organizationId);

export const managedChannelPending=z.strictObject({
 key:z.uuid(),userId:routeFact,organizationId:routeFact,memberId:routeFact,
 operation:z.enum(["create","name","models","bailian-drafts","text-drafts"]),connectionId:connectionID.optional(),presetRegistration:presetRegistrationIntent.optional(),
 bailianCreate:z.strictObject({name:channelName,workspace:beijingWorkspace}).optional(),
 bailianDraft:enterpriseBailianDraftInput.omit({expectedMemberId:true}).optional(),
}).refine(v=>(v.operation==="create"?!v.connectionId&&!(v.bailianCreate&&v.presetRegistration):!!v.connectionId&&!v.bailianCreate&&!v.presetRegistration)&&
 (v.operation==="bailian-drafts"||v.operation==="text-drafts")===!!v.bailianDraft);
export type ManagedChannelPending=z.infer<typeof managedChannelPending>;
export type ManagedChannelReceipt=z.infer<typeof createChannelReceipt>|z.infer<typeof renameChannelReceipt>|z.infer<typeof editBindingReceipt>|z.infer<typeof enterpriseBailianDraftReceipt>;
export function managedChannelPath(intent:Pick<ManagedChannelPending,"operation"|"connectionId">) {
 return "/managed-channels/"+(intent.operation==="create"?"create":intent.connectionId+"/"+intent.operation);
}
export function managedChannelRoute(path:string,method:string) {
 const parts=path.split("/").slice(2);
 if(method==="GET"&&parts.length===0)return {output:managedChannels};
 const create=parts[0]==="create";
 const operation=create?"create":parts[1];
 const draft=operation==="bailian-drafts"||operation==="text-drafts"&&directoryConnectionID.safeParse(parts[0]).success;
 if(!create&&(!connectionID.safeParse(parts[0]).success||operation!=="models"&&operation!=="name"&&!draft))return null;
 const length=create?1:2;
 const input=create?createChannel:operation==="name"?renameChannel:draft?enterpriseBailianDraftInput:editBinding;
 const output=create?createChannelReceipt:operation==="name"?renameChannelReceipt:draft?enterpriseBailianDraftReceipt:editBindingReceipt;
 if(method==="POST"&&parts.length===length)return {input,output};
 if(method==="GET"&&parts.length===length+2&&parts[length]==="receipts"&&routeFact.safeParse(parts[length+1]).success)return {output,receiptKey:parts[length+1]};
 return null;
}
