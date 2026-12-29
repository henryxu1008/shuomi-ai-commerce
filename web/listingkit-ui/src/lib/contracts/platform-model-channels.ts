import { z } from "zod";
import { providerInput, providerOperations, channelAPIKey, channelBaseUrl, channelName, channelRegistration, channelTemplate, credentialInput, credentialReceipt, managedConnection, presetRegistrationTemplates, platformTextSetupTemplates, isCredentialSetupTemplate, hasPresetCreateIdentity, validPresetCreateRequest } from "./channel-credentials";
import {enterpriseBailianCatalogTemplate} from "./enterprise-bailian-catalog";
import { chargesOriginalImage, generationPurposes, modelPurpose, imageModelPurpose, imagePurposeSelection, modelOption, purposeModelOption, modelReference, routeFact, presetTextProtocol, officialRates, publishedModelManufacturers } from "./model-route-pricing";

const uc = z.string().regex(/^uc-[0-9a-f-]{36}$/);
const platformOwner = "platform-model-channel-owner";
const platformConnection = managedConnection.refine(value => value.organizationId === platformOwner && uc.safeParse(value.connectionId).success);
const organizations = z.array(routeFact).max(128);
const priceId = z.union([routeFact, z.literal("")]);
const textModelInput = z.strictObject({model: routeFact, priceId, organizations});
const textModel = textModelInput.extend({version: routeFact, publicationVersion: routeFact});
const publicationInput = z.strictObject({connectionId: uc, priceId, organizations});
const publication = publicationInput.extend({textModels: z.array(textModel).max(32).optional()});
const registeredTextView=z.strictObject({revision:routeFact,models:z.array(textModel).max(32),unavailable:z.literal(true).optional(),
 enterpriseOrganizations:organizations.optional()})
 .refine(view=>view.revision==="NONE"?view.models.length===0:!view.unavailable&&view.models.length>0);
export const platformTextModelId=z.string().regex(/^[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}$/);
export const officialOpenAIModelDraftProfile="official-openai-model-draft-v1";
const officialOpenAIModelDraftID=z.literal("gpt-6.2-sol");
const platformModelDraft=z.strictObject({connectionId:uc,model:officialOpenAIModelDraftID,version:routeFact.refine(value=>value!=="NONE")});
const platformModelDraftView=z.strictObject({
 revision:routeFact.optional(),availableModel:officialOpenAIModelDraftID.optional(),saved:platformModelDraft.optional(),unavailable:z.literal(true).optional(),
}).refine(value=>value.unavailable?value.saved===undefined&&value.availableModel===undefined&&value.revision===undefined:
 value.saved?value.availableModel===undefined&&value.revision===value.saved.version:
 value.revision==="NONE"&&value.availableModel!==undefined);
const context = {organizationId: routeFact};
export const bailianDirectoryMaxPage=100;
const bailianDirectoryPage=z.number().int().min(1).max(bailianDirectoryMaxPage);
export const platformTextDirectoryInput=providerInput.extend({page:bailianDirectoryPage.optional(),ability:z.enum(["commerce-action-v1","commerce-action-v2"]).optional()}).refine(v=>!v.ability||v.page===undefined);
const textCurrency=z.enum(["USD","CNY"]);
const textProvider=z.strictObject({currency:textCurrency,maxCostMicros:z.number().int().positive()});
export const mediaAbility=z.enum(["vision","generation","editing"]);
export const modelAbility=z.union([z.literal("text"),mediaAbility]);
export const modelAbilities=z.array(modelAbility).max(4).refine(types=>new Set(types).size===types.length);
export const catalogRate=officialRates.pick({inputText:true,outputText:true,cachedInputText:true}).partial({cachedInputText:true}).extend({currency:textCurrency});
const tokenRate=z.number().int().positive();
export const imageTokenRates=z.strictObject({textInput:tokenRate,imageInput:tokenRate,imageOutput:tokenRate});
export const presetImagePrice=z.strictObject({
 ability:z.enum(["generation","editing"]),currency:textCurrency,
 imageMicros:tokenRate.optional(),inputText:tokenRate.optional(),inputImage:tokenRate.optional(),
 outputText:tokenRate.optional(),outputImage:tokenRate.optional(),
}).refine(r=>r.imageMicros?!r.inputText&&!r.outputText&&!r.outputImage:!!r.inputText&&!!r.outputImage);
const catalogModel=z.strictObject({
 model:platformTextModelId,rate:catalogRate.optional(),abilities:modelAbilities.optional(),
 imageMicros:tokenRate.optional(),imageTokens:imageTokenRates.optional(),imagePrices:z.array(presetImagePrice).min(1).max(2).optional(),
}).refine(m=>!m.imageTokens||!m.imageMicros&&m.abilities?.some(a=>a==="generation"||a==="editing"))
 .refine(m=>!m.imagePrices||!m.imageTokens&&!m.imageMicros&&new Set(m.imagePrices.map(r=>r.ability)).size===m.imagePrices.length&&
   m.imagePrices.every(r=>m.abilities?.includes(r.ability)&&r.currency===m.imagePrices?.[0].currency));
export const platformTextDirectoryReply=z.strictObject({...context,actorId:routeFact,memberId:routeFact,connectionId:uc,
 expectedRevision:platformTextDirectoryInput.shape.expectedRevision,
 result:z.strictObject({
  status:z.enum(["listed","partial","empty","permission-denied","invalid-key","unavailable","rate-limited","unsupported","stale"]),
  checkedAt:z.iso.datetime({offset:true}),public:z.literal(true).optional(),truncated:z.literal(true).optional(),
  page:bailianDirectoryPage.optional(),hasMore:z.boolean().optional(),
  models:z.array(catalogModel).max(4096),
 }).refine(r=>(r.page===undefined)===(r.hasMore===undefined)&&(!r.page||r.models.length<=20)&&new Set(r.models.map(m=>m.model)).size===r.models.length&&
  (r.models.length>0)===(r.status==="listed"||r.status==="partial")),
});
export type PlatformTextDirectory=z.infer<typeof platformTextDirectoryReply>["result"];
const receipt = {...context, actorId: routeFact, requestKey: routeFact};
const registeredChatModel=z.string().regex(/^[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}$/);
export const registeredChatProfile=z.strictObject({connectionId:uc,model:registeredChatModel,protocol:z.enum(["chat-completions","responses"])});
const registeredChatOption=registeredChatProfile.extend({ready:z.boolean(),savedLegacyReady:z.literal(true).optional()});
const credentialRevision=z.string().regex(/^[1-9][0-9]{0,18}$/);
export const bailianPlainChatDraftProfile="bailian-plain-chat-draft-v1";
const pendingTextPrice=z.strictObject({model:platformTextModelId,modelVersion:routeFact});
export const pendingAbilityPrices=z.array(pendingTextPrice.extend({abilities:modelAbilities.min(1)}))
 .max(128).refine(rows=>new Set(rows.map(row=>row.model)).size===rows.length);
export const recoverTextPriceInput=pendingTextPrice.extend({credentialRevision,expectedMemberId:routeFact});
export const recoveredTextPrice=z.strictObject({...receipt,result:pendingTextPrice.extend({
 connectionId:uc,credentialRevision,status:z.enum(["linked","pending","changed","conflict","unconfirmed"]),
})});

const bailianChatDraft=z.strictObject({model:platformTextModelId,version:routeFact.refine(v=>v!=="NONE"),credentialRevision});
const bailianChatDraftView=z.strictObject({
 revision:routeFact,models:z.array(bailianChatDraft).max(32),canRegister:z.boolean(),unavailable:z.literal(true).optional(),
 directoryAvailable:z.literal(true).optional(),
}).refine(v=>(v.revision==="NONE"?v.models.length===0:v.models.length>0&&!v.unavailable&&v.models.at(-1)?.version===v.revision)&&
 (!v.canRegister||!v.unavailable&&v.models.length<32)&&(!v.directoryAvailable||v.canRegister)&&
 new Set(v.models.map(m=>m.model)).size===v.models.length&&new Set(v.models.map(m=>m.version)).size===v.models.length);
export const platformBailianChatDraftReceipt=z.strictObject({...receipt,revision:routeFact,result:bailianChatDraft.extend({connectionId:uc})})
 .refine(v=>v.revision===v.result.version);
export const platformBailianDirectoryInput=z.strictObject({expectedMemberId:routeFact,expectedRevision:credentialRevision,page:bailianDirectoryPage});
const platformBailianDirectoryResult=z.strictObject({page:bailianDirectoryPage,
 status:z.enum(["listed","empty","authentication-rejected","permission-denied","unavailable","unconfirmed","timeout","throttled"]),
 hasMore:z.boolean(),models:z.array(platformTextModelId).max(20),retryAfter:z.iso.datetime({offset:true}).optional(),
}).refine(v=>new Set(v.models).size===v.models.length&&(v.status==="listed"?v.models.length>0:v.models.length===0)&&
 (!v.hasMore||v.status==="listed"||v.status==="empty")&&(!v.retryAfter||v.status==="throttled"));
export const platformBailianDirectoryReply=z.strictObject({...context,actorId:routeFact,memberId:routeFact,connectionId:uc,
 expectedRevision:credentialRevision,result:platformBailianDirectoryResult});
export type PlatformBailianDirectoryPage=z.infer<typeof platformBailianDirectoryResult>;
const registeredChatDefault=z.strictObject({useDefault:z.literal(true)});
export const registeredChatSelection=z.union([registeredChatProfile,registeredChatDefault]);
const registeredChatPreconditions={expectedRevision:routeFact,expectedMemberId:routeFact};
const registeredChatInput=z.union([
 registeredChatProfile.extend({expectedCredentialRevision:credentialRevision,...registeredChatPreconditions}),
 registeredChatDefault.extend(registeredChatPreconditions),
]);
export const registeredChatReceipt=z.strictObject({...receipt,memberId:routeFact,revision:routeFact,result:registeredChatSelection});
export function matchesRegisteredChatSelection(expected:unknown,result:z.infer<typeof registeredChatSelection>){
 if(!expected||typeof expected!=="object")return false;
 if("useDefault" in result)return "useDefault" in expected&&expected.useDefault===true;
 return !("useDefault" in expected)&&"connectionId" in expected&&"model" in expected&&"protocol" in expected&&
  result.connectionId===expected.connectionId&&result.model===expected.model&&result.protocol===expected.protocol;
}
export const compatibleDirectoryReply=z.strictObject({...context,actorId:routeFact,memberId:routeFact,connectionId:uc,expectedRevision:credentialRevision,
 result:z.strictObject({
  status:z.enum(["listed","empty","unsupported","denied","throttled","timeout","unconfirmed","unavailable"]),
  models:z.array(registeredChatModel).min(1).max(1024).refine(ids=>new Set(ids).size===ids.length).optional(),
  checkedAt:z.iso.datetime(),retryAfter:z.iso.datetime().optional(),
 }).refine(result=>(result.status==="listed")===!!result.models&&(!result.retryAfter||result.status==="throttled")),
});
export const currentRegisteredChat=z.strictObject({...context,view:z.strictObject({
 revision:routeFact,models:z.array(registeredChatOption).max(32),current:registeredChatOption.optional(),
 channels:z.array(z.strictObject({connectionId:uc,label:channelName,protocol:z.literal("chat-completions"),credentialRevision:credentialRevision,
  officialOpenAI:z.literal(true).optional(),officialDirectory:z.literal(true).optional(),compatibleOpenAI:z.literal(true).optional(),responsesModels:z.array(registeredChatModel).max(32).optional(),chatCompletionsModels:z.array(registeredChatModel).max(32).optional(),
 }).refine(channel=>(!channel.compatibleOpenAI||!channel.officialOpenAI)&&(!channel.officialDirectory||channel.officialOpenAI)&&
  (!(channel.compatibleOpenAI||channel.officialDirectory)||!channel.responsesModels?.length&&!channel.chatCompletionsModels?.length))).max(128),
}).refine(view=>view.revision==="NONE"?view.current===undefined&&view.models.length===0:
 view.models.length>0&&(!view.current||view.models.some(m=>m.connectionId===view.current!.connectionId&&m.model===view.current!.model&&m.protocol===view.current!.protocol&&m.ready===view.current!.ready&&m.savedLegacyReady===view.current!.savedLegacyReady)))});

export const currentTextChoice = z.strictObject({...context, view: z.strictObject({
 revision: routeFact, current: modelOption.optional(), options: z.array(modelOption).max(256),
 purposes: z.array(routeFact).max(128).optional(),
})});
const selectTextChoice = z.strictObject({expectedRevision: routeFact, reference: modelReference, quote: routeFact, expectedMemberId: routeFact});
const textChoiceReceipt = z.strictObject({...receipt, revision: routeFact, reference: modelReference});

export const platformChannelList = z.strictObject({...context, providerOperations, presetRegistrationTemplates, platformTextSetupTemplates, canWrite: z.boolean(), textTestAvailable:z.literal(true).optional(), platformAccountNameAvailable:z.literal(true).optional(), platformGRSaiImageRegistration:z.boolean().optional(), grsaiResponsesRegistration: z.boolean().optional(), grsaiOrganizations: organizations.optional(),
 openAIResponsesRegistration: z.boolean().optional(), openAIResponsesOrganizations: organizations.optional(),
 bailianResponsesRegistration: z.boolean().optional(), bailianResponsesOrganizations: organizations.optional(), bailianVerificationAvailable:z.boolean().optional(), bailianShortTaskVerificationAvailable:z.boolean().optional(),
 bailianEnterpriseOrganizations:organizations.optional(),
 channels: z.array(z.strictObject({connection: platformConnection, textProvider:textProvider.optional(), services:z.strictObject({
  text:z.literal("organizations").optional(), vision:z.literal("platform-default").optional(),
  images:z.enum(["platform-default","platform-option"]).optional(),
 }).optional(), publication: publication.optional(), revision: routeFact, sellingPointsConfigured:z.array(routeFact).max(32).optional(), sellingPointsAvailable:z.array(routeFact).max(32).optional(), planningConfigured:z.array(routeFact).max(32).optional(), planningAvailable:z.array(routeFact).max(32).optional(), verifiedTextModels:z.array(routeFact).max(32).optional(),
 verifiedPurposes:z.array(z.strictObject({model:routeFact,plainChatReady:z.literal(true).optional(),purposes:z.array(routeFact).min(1).max(128)})).max(32).optional(),
 plainChatVerificationAvailable:z.boolean().optional(),
 pendingTextPrices:z.array(pendingTextPrice).max(128).refine(rows=>new Set(rows.map(row=>row.model)).size===rows.length).optional(),
 pendingAbilityPrices:pendingAbilityPrices.refine(rows=>rows.every(row=>!row.abilities.includes("text"))).optional(),
 modelAbilities:z.array(z.strictObject({model:routeFact,abilities:modelAbilities})).max(128).refine(rows=>new Set(rows.map(row=>row.model)).size===rows.length).optional(),
 verifiedOpenAITextProbes:z.array(platformTextModelId).max(32).optional(),modelDraft:platformModelDraftView.optional(),registeredText:registeredTextView.optional(),
 bailianChatDrafts:bailianChatDraftView.optional(),bailianEnterpriseText:z.boolean().optional()})).max(128),
 organizations: z.array(routeFact).max(128),
}).refine(v=>v.channels.every(row=>{
 const {connection:c,modelDraft:entry,registeredText,bailianChatDrafts,bailianEnterpriseText,publication}=row;
 if(bailianEnterpriseText&&(!bailianChatDrafts||publication&&(publication.connectionId!==c.connectionId||
  publication.priceId!==""||publication.organizations.length!==0||!publication.textModels?.every(item=>
   !!item.priceId&&bailianChatDrafts.models.some(d=>d.model===item.model)))))return false;
 if(bailianChatDrafts&&(c.registration?.template!=="platform-bailian-text-setup-v1"||c.provider!=="bailian"||
  c.channel!=="platform-bailian-text-setup-v1"||c.region!=="cn-beijing"||!bailianEnterpriseText&&publication||entry||registeredText||
  row.plainChatVerificationAvailable||bailianChatDrafts.canRegister&&(!v.canWrite||!c.enabled||!c.keyPresent)))return false;
 const official=c.registration?.template==="openai-mini-v1"&&c.provider==="openai"&&c.channel==="openai-direct"&&
  c.region==="global"&&c.baseUrl==="https://api.openai.com/v1";
 const setup=isCredentialSetupTemplate(c.channel)&&c.channel!=="platform-bailian-text-setup-v1";
 // A disabled or expired preset can still have enterprise grants to withdraw.
 const preset=setup&&z.enum(publishedModelManufacturers).safeParse(c.provider).success&&
  (!!row.textProvider||row.services?.text==="organizations"&&!!registeredText?.enterpriseOrganizations);
 if(row.textProvider&&!(official||preset||c.channel==="platform-bailian-text-setup-v1"))return false;
 return (!isCredentialSetupTemplate(c.channel)||!!bailianEnterpriseText||row.publication===undefined&&(preset||registeredText===undefined))&&
  (!registeredText||(official||preset)&&registeredText.models.every(item=>platformTextModelId.safeParse(item.model).success))&&(!entry||
  official&&(entry.unavailable|| (entry.saved?entry.saved.connectionId===c.connectionId:v.canWrite&&c.enabled&&c.keyPresent)));
}));
const platformCreate = z.strictObject({expectedMemberId: routeFact, name: channelName, template: channelTemplate, baseUrl: channelBaseUrl.optional(), apiKey: channelAPIKey}).refine(value=>value.template!==enterpriseBailianCatalogTemplate).refine(validPresetCreateRequest);
const platformCreateReceipt = z.strictObject({...receipt,result:z.strictObject({registration:channelRegistration,connection:platformConnection}).refine(hasPresetCreateIdentity)});
const publishBase=z.strictObject({expectedMemberId:routeFact,expectedRevision:routeFact,channel:publicationInput});
const providerCommand=publishBase.extend({textModel:textModelInput.extend({priceId:z.literal(""),organizations:z.array(routeFact).max(0)}),expectedConnectionRevision:z.string().regex(/^[1-9][0-9]{0,18}$/)});
const registeredTextInput=textModelInput.extend({model:platformTextModelId});
const platformPublish=z.union([publishBase.extend({textModel:textModelInput.optional()}),
 publishBase.extend({channel:publicationInput.extend({priceId:z.literal(""),organizations:organizations.max(0)}),
  expectedConnectionRevision:credentialRevision,textModel:registeredTextInput.extend({priceId:routeFact.max(64)})}),
 publishBase.extend({registeredText:z.literal(true),textModel:registeredTextInput,expectedConnectionRevision:credentialRevision}),
 providerCommand.extend({registeredText:z.literal(true),textModel:providerCommand.shape.textModel.extend({model:platformTextModelId}),modelAction:z.literal("register"),capabilityProfile:z.enum(["openai-responses-v1",presetTextProtocol])}),
 providerCommand.extend({modelAction:z.literal("register"),capabilityProfile:z.enum(["grsai-responses-v1","openai-responses-v1","bailian-responses-v1"])}),
 providerCommand.extend({modelAction:z.literal("register"),capabilityProfile:z.literal(bailianPlainChatDraftProfile),
  textModel:providerCommand.shape.textModel.extend({model:platformTextModelId}),
 }),
 providerCommand.extend({modelAction:z.literal("register"),capabilityProfile:z.literal(officialOpenAIModelDraftProfile),
  textModel:providerCommand.shape.textModel.extend({model:officialOpenAIModelDraftID}),
 }),
 providerCommand.extend({modelAction:z.literal("configure"),capabilityProfile:z.enum(["product-planning","project-selling-points"])})]);
const originalPlatformPublishReceipt = z.strictObject({...receipt,revision:routeFact,result:publication});
const platformRegisteredTextReceipt=originalPlatformPublishReceipt.extend({registeredText:z.literal(true),credentialRevision});
export const platformPublishReceipt=z.union([originalPlatformPublishReceipt,platformRegisteredTextReceipt]);
export const platformRegisteredTextSettingsIntent=z.strictObject({connectionId:uc,
 expectedConnectionRevision:credentialRevision,model:platformTextModelId,priceId,organizations,bailianEnterpriseText:z.literal(true).optional()});
export function matchesPlatformRegisteredTextSettings(receipt:unknown,wanted:z.infer<typeof platformRegisteredTextSettingsIntent>){
 const result=platformPublishReceipt.safeParse(receipt);
 if(!result.success||result.data.result.connectionId!==wanted.connectionId||
  (wanted.bailianEnterpriseText?"registeredText" in result.data:
   !("registeredText" in result.data)||result.data.credentialRevision!==wanted.expectedConnectionRevision))return false;
 const row=result.data.result.textModels?.find(m=>m.model===wanted.model);
 return !!row&&row.priceId===wanted.priceId&&
  JSON.stringify([...row.organizations].sort())===JSON.stringify([...wanted.organizations].sort());
}
export const platformModelDraftReceipt=z.strictObject({...receipt,revision:routeFact,result:platformModelDraft})
 .refine(value=>value.revision===value.result.version);
const platformProductImageDefault = z.discriminatedUnion("enabled",[
 z.strictObject({enabled:z.literal(false)}),
 z.strictObject({enabled:z.literal(true),connectionId:uc,priceId:routeFact,deadlineSeconds:z.number().int().min(1).max(300)}),
]);
export const currentPlatformProductImageDefault = z.strictObject({...context,revision:routeFact,result:platformProductImageDefault});
const platformProductImagePublish = z.strictObject({expectedMemberId:routeFact,expectedRevision:routeFact,default:platformProductImageDefault});
const platformProductImageReceipt = z.strictObject({...receipt,revision:routeFact,result:platformProductImageDefault});
export const storeRouteChoiceApprovalPath = "/platform-store-route-choice";
const approvalTargetVersion = z.string().regex(/^[0-9a-f]{64}$/);
const storeRouteChoiceApproval = z.strictObject({
 enabled:z.literal(true), organizationId:routeFact,
 operation:z.literal("aiworkbench_store_route"), capability:z.literal("decision"),
 model:z.literal("decision-model"), region:z.literal("cn-beijing"), adapter:z.literal("bailian-systemone"), usageVersion:z.literal("bailian-systemone-input-v1"),
 connectionId:uc, credentialVersion:routeFact, endpointDigest:approvalTargetVersion, account:routeFact,
 priceId:routeFact, priceVersion:routeFact, validUntil:z.iso.datetime({offset:true}),
});
const inactiveStoreRouteChoiceApproval = z.strictObject({enabled:z.literal(false),validUntil:z.literal("0001-01-01T00:00:00Z").optional()});
export const currentStoreRouteChoiceApproval = z.strictObject({
 ...context, revision:routeFact,
 result:z.discriminatedUnion("enabled",[storeRouteChoiceApproval,inactiveStoreRouteChoiceApproval]),
 target:z.strictObject({version:approvalTargetVersion,approval:storeRouteChoiceApproval}).nullable(),
});
const purposePublication = z.strictObject({
 expectedRevision:routeFact,expectedTargetVersion:approvalTargetVersion,enabled:z.literal(true),
});
const purposeWithdrawal = z.strictObject({
 expectedRevision:routeFact.refine(value=>value!=="NONE"),enabled:z.literal(false),
});
export const purposeApprovalConfirmation = z.discriminatedUnion("enabled",[
 purposePublication,purposeWithdrawal,
]);
export const publishStoreRouteChoiceApproval = z.discriminatedUnion("enabled",[
 purposePublication.extend({expectedMemberId:routeFact}),purposeWithdrawal.extend({expectedMemberId:routeFact}),
]);
const purposePublicationReceipt = z.strictObject({
 ...receipt,revision:routeFact,targetVersion:approvalTargetVersion,result:storeRouteChoiceApproval,
});
const purposeWithdrawalReceipt = z.strictObject({
 ...receipt,revision:routeFact,parentRevision:purposeWithdrawal.shape.expectedRevision,result:inactiveStoreRouteChoiceApproval,
});
export const storeRouteChoiceApprovalReceipt = z.union([purposePublicationReceipt,purposeWithdrawalReceipt]);
export function matchesStoreRouteChoiceApprovalReceipt(
 result:z.infer<typeof storeRouteChoiceApprovalReceipt>,
 confirmation:z.infer<typeof purposeApprovalConfirmation>,
) {
 return confirmation.enabled
  ? "targetVersion" in result&&result.targetVersion===confirmation.expectedTargetVersion
  : "parentRevision" in result&&result.parentRevision===confirmation.expectedRevision;
}

export const acquisitionTitleApprovalPath = "/platform-acquisition-title";

const activeAcquisitionTitle = z.strictObject({
 enabled:z.literal(true),organizationId:routeFact,validUntil:z.iso.datetime({offset:true}),priceVersion:routeFact,
});
const inactiveAcquisitionTitle = z.strictObject({enabled:z.literal(false),organizationId:z.union([routeFact,z.literal("")])});
const acquisitionTitle = z.discriminatedUnion("enabled",[activeAcquisitionTitle,inactiveAcquisitionTitle]);

// The native record includes payment policy and the complete frozen profile.
// Project only the facts the browser needs to identify and confirm the approval.
const nativeActiveAcquisitionTitle = z.object({
 enabled:z.literal(true),organizationId:routeFact,operation:z.literal("product.content.decision"),
 contextKind:z.literal("acquisition"),targetLanguage:z.literal("en-US"),titleOnly:z.literal(true),
 profile:z.object({ProviderID:z.literal("bailian"),ModelID:z.literal("qwen4-max"),AdapterPolicyVersion:z.literal("bailian-responses-native-title-v1"),
  OfficialTariff:z.object({priceVersion:routeFact})}),
 validUntil:z.iso.datetime({offset:true}),
}).transform(({enabled,organizationId,profile,validUntil})=>({enabled,organizationId,validUntil,priceVersion:profile.OfficialTariff.priceVersion}));
const nativeInactiveAcquisitionTitle = z.object(inactiveAcquisitionTitle.shape);
const nativeAcquisitionTitle = z.discriminatedUnion("enabled",[nativeActiveAcquisitionTitle,nativeInactiveAcquisitionTitle]);
export const currentAcquisitionTitleApproval = z.strictObject({...context,revision:routeFact,result:acquisitionTitle,
 target:z.strictObject({version:approvalTargetVersion,approval:activeAcquisitionTitle}).nullable(),
});
const nativeCurrentAcquisitionTitleApproval = currentAcquisitionTitleApproval.extend({
 result:nativeAcquisitionTitle,target:z.strictObject({version:approvalTargetVersion,approval:nativeActiveAcquisitionTitle}).nullable(),
});

export const publishAcquisitionTitleApproval = z.discriminatedUnion("enabled",[
 purposePublication.extend({expectedMemberId:routeFact}),purposeWithdrawal.extend({expectedMemberId:routeFact}),
]);
const titleApprovalParent = purposeWithdrawal.shape.expectedRevision;
const titlePublishReceipt = z.strictObject({...receipt,revision:titleApprovalParent,parentRevision:titleApprovalParent.optional(),
 targetVersion:approvalTargetVersion,result:activeAcquisitionTitle,
});
const titleWithdrawReceipt = z.strictObject({...receipt,revision:titleApprovalParent,parentRevision:titleApprovalParent,
 result:inactiveAcquisitionTitle,
});
export const acquisitionTitleApprovalReceipt = z.union([titlePublishReceipt,titleWithdrawReceipt]);
const nativeAcquisitionTitleApprovalReceipt = z.union([
 titlePublishReceipt.extend({result:nativeActiveAcquisitionTitle}),
 titleWithdrawReceipt.extend({result:nativeInactiveAcquisitionTitle}),
]);

export function matchesAcquisitionTitleApprovalReceipt(
 result:z.infer<typeof acquisitionTitleApprovalReceipt>,
 confirmation:z.infer<typeof purposeApprovalConfirmation>,
) {
 return (result.parentRevision??"NONE")===confirmation.expectedRevision && (confirmation.enabled
  ? "targetVersion" in result&&result.targetVersion===confirmation.expectedTargetVersion
  : !result.result.enabled);
}

const platformCredential = z.union(credentialInput.options.map(option=>option.extend({expectedMemberId:routeFact})));
const platformAccountNameRevision=z.string().regex(/^[1-9][0-9]{0,18}$/).refine(value=>BigInt(value)<(BigInt(1)<<BigInt(62)));
export const platformAccountNameInput=z.strictObject({expectedMemberId:routeFact,
 input:z.strictObject({name:channelName,expectedRevision:platformAccountNameRevision})});
export const platformAccountNameReceipt=z.strictObject({...receipt,memberId:routeFact,
 result:channelRegistration.refine(value=>value.organizationId===platformOwner&&uc.safeParse(value.connectionId).success&&BigInt(value.revision)>BigInt(1))});
export function matchesPlatformAccountName(input:z.infer<typeof platformAccountNameInput>, value:z.infer<typeof platformAccountNameReceipt>) {
 return value.memberId===input.expectedMemberId&&value.result.name===input.input.name&&BigInt(value.result.revision)===BigInt(input.input.expectedRevision)+BigInt(1);
}
const platformCredentialReceipt = z.strictObject({...receipt,result:credentialReceipt.shape.receipt.refine(r=>r.organizationId===platformOwner)});
const bailianUsage = z.strictObject({inputTokens:z.number().int().nonnegative(),outputTokens:z.number().int().nonnegative(),referenceCostMicros:z.number().int().nonnegative()});
const bailianVerification = z.strictObject({connectionId:uc,status:z.enum(["not-started","checking","verified","not-verified","unconfirmed"]),
 continuation:z.enum(["normal","capped"]).optional(),recoveryAvailable:z.literal(true).optional(),verificationRevision:routeFact.optional(),
 normal:bailianUsage.optional(),capped:bailianUsage.optional(),checkedAt:z.iso.datetime({offset:true}).optional()});
export const currentBailianVerification = z.strictObject({...context,result:bailianVerification});
export const bailianVerificationReceipt = z.strictObject({...receipt,result:bailianVerification});
const bailianShortTaskVerification = bailianVerification.extend({mode:z.literal("short-task")});
export const currentBailianShortTaskVerification = z.strictObject({...context,result:bailianShortTaskVerification});
export const bailianShortTaskVerificationReceipt = z.strictObject({...receipt,result:bailianShortTaskVerification});
const bailianProductPlanningVerification = bailianVerification.omit({capped:true}).extend({
 mode:z.literal("product-planning"),
 evidence:z.strictObject({
  revision:routeFact,probeVersion:z.literal("qwen4-max-responses-product-planning-probe-v1"),schemaSha256:z.string().regex(/^[a-f0-9]{64}$/),
 }).optional(),
}).refine(result=>!result.evidence||result.status==="verified");
export const currentBailianProductPlanningVerification = z.strictObject({...context,result:bailianProductPlanningVerification});
export const bailianProductPlanningVerificationReceipt = z.strictObject({...receipt,result:bailianProductPlanningVerification});
const bailianVerificationInput = z.strictObject({
 expectedMemberId:routeFact,credentialRevision:z.string().regex(/^[1-9][0-9]{0,18}$/),
 intent:z.union([
  z.strictObject({action:z.literal("start")}),
  z.strictObject({action:z.enum(["recover","continue-normal","continue-capped"]),revision:routeFact}),
 ]),
});
export const sellingPointsVerificationReference = z.string().regex(/^ai\.models\.platform-bailian-verification\.[a-f0-9]{64}$/);
export const sellingPointsVerificationVersionHeader = "X-Project-Selling-Points-Verification-Version";
const sellingPointsQuote = z.strictObject({priceId:routeFact,priceVersion:routeFact,maximumOutputTokens:z.union([z.literal(64),z.literal(96)]),
 maximumReferenceCostMicros:z.number().int().nonnegative().max(50000)});
const sellingPointsEvidence = z.strictObject({revision:routeFact,probeVersion:z.enum(["qwen4-max-responses-project-selling-points-plan-v2", "qwen4-max-responses-project-selling-points-plan-v3", "qwen4-max-responses-project-selling-points-plan-v4",
 "qwen4-max-responses-project-selling-points-content-v1"]),schemaSha256:z.string().regex(/^[a-f0-9]{64}$/)});
const sellingPointsVerificationFields = bailianVerification.omit({capped:true}).extend({
 mode:z.enum(["project-selling-points-plan","project-selling-points-content"]),
 verificationReference:sellingPointsVerificationReference,
 quote:sellingPointsQuote.optional(),
 evidence:sellingPointsEvidence.optional(),
});
const sellingPointsVerification = sellingPointsVerificationFields.refine(result=>!result.evidence||result.status==="verified");
export const currentBailianSellingPointsVerification=z.strictObject({...context,result:sellingPointsVerification});
export const bailianSellingPointsVerificationReceipt=z.strictObject({...receipt,result:sellingPointsVerification});
const sellingPointsGenerationVerification=sellingPointsVerificationFields.extend({
 mode:z.literal("project-selling-points-content"),
 quote:sellingPointsQuote.extend({maximumOutputTokens:z.literal(96),verificationVersion:z.literal(2).optional()}).optional(),
 evidence:sellingPointsEvidence.extend({probeVersion:z.enum(["qwen4-max-responses-project-selling-points-content-v1",
  "qwen4-max-responses-project-selling-points-content-v2"])}).optional(),
 previousAttempt:z.strictObject({verificationReference:sellingPointsVerificationReference,status:z.literal("unconfirmed")}).optional(),
}).refine(result=>(!result.evidence||result.status==="verified") &&
 (!result.previousAttempt || result.previousAttempt.verificationReference!==result.verificationReference) &&
 !!result.previousAttempt===(result.quote?.verificationVersion===2));
export const currentBailianSellingPointsGenerationVerification=z.strictObject({...context,result:sellingPointsGenerationVerification});
export const bailianSellingPointsGenerationVerificationReceipt=z.strictObject({...receipt,result:sellingPointsGenerationVerification});
const sellingPointsVerificationInput=bailianVerificationInput.extend({verificationReference:sellingPointsVerificationReference});

// Combined copy remains a business purpose and may occur in historical receipts.
const selectablePurpose=modelPurpose.exclude(["product.content.combined","pod.artwork.generate"]);
const titleSetting = z.strictObject({specified:z.boolean(),current:purposeModelOption.optional()})
 .refine(setting=>(!setting.specified||!!setting.current)&&(!setting.current||setting.current.category==="text"&&!setting.current.configurationOnly));
const separateTitles = z.strictObject({optimization:titleSetting,generation:titleSetting})
 .refine(settings=>settings.optimization.specified||settings.generation.specified);
const purposeRow=z.strictObject({
 purpose:selectablePurpose,category:z.enum(["text","multimodal","image-generation"]),specified:z.boolean(),current:purposeModelOption.optional(),default:purposeModelOption.optional(),
 defaultFromAgent:z.literal(true).optional(),
 separateTitleSettings:separateTitles.optional(),combinedNeedsConfirmation:z.literal(true).optional(),artworkNeedsConfirmation:z.literal(true).optional(),
}).refine(row=>(row.category==="image-generation")===(row.purpose==="product.image.manual"||generationPurposes.some(p=>p===row.purpose))&&
 (row.purpose==="product.image.manual"||!chargesOriginalImage(row.current)&&!chargesOriginalImage(row.default))&&
 (!row.artworkNeedsConfirmation||row.purpose==="image.generation.default")&&
 (!row.combinedNeedsConfirmation||row.purpose==="product.content.default")&&
 (!row.defaultFromAgent||row.category==="text"&&!!row.default&&["product.title","product_agent_decision","product.content.title","product.content.description","product.content.selling_points","product.content.seo_keywords"].includes(row.purpose))&&
 (!["commerce.goal.decision","product.title","product.content.default"].includes(row.purpose)||row.category==="text")&&
 (row.separateTitleSettings?row.purpose==="product.title"&&row.specified&&!row.current:!row.specified||!!row.current)&&
 (!row.current||row.current.category===row.category)&&(!row.default||row.default.category===row.category)&&
 (row.purpose==="commerce.goal.decision"||[row.current,row.default].every(item=>!item?.configurationOnly))&&
 (row.purpose!=="commerce.goal.decision"||[row.current,row.default].every(item=>!item||(item.ready?!!item.billingMode:!!item.reason&&!item.billingMode&&!item.price&&!item.quote))));
export type ModelPurposeRow = z.infer<typeof purposeRow>;
export const currentModelPurposes=z.strictObject({...context,view:z.strictObject({
 revision:routeFact,rows:z.array(purposeRow).max(modelPurpose.options.length),options:z.array(purposeModelOption),
})}).refine(({view})=>new Set(view.rows.map(row=>row.purpose)).size===view.rows.length&&
 view.rows.filter(row=>["product.title","product_agent_decision","product.content.title"].includes(row.purpose)).length<=1&&
 view.options.every(item=>view.rows.length===1&&view.rows[0].category===item.category&&
  (view.rows[0].purpose==="product.image.manual"||!chargesOriginalImage(item))&&(!item.configurationOnly||view.rows[0].purpose==="commerce.goal.decision")&&(item.ready?!!item.quote&&(view.rows[0].purpose!=="commerce.goal.decision"||!!item.billingMode):view.rows[0].purpose==="commerce.goal.decision"&&!!item.reason&&!item.quote&&!item.billingMode&&!item.price)));
const selectModelPurpose=z.strictObject({purpose:selectablePurpose,expectedRevision:routeFact,reference:modelReference.nullable(),
 confirmCombined:z.literal(true).optional(),confirmArtwork:z.literal(true).optional(),
 quote:routeFact.optional(),clear:z.literal(true).optional(),expectedMemberId:routeFact})
 .refine(input=>!input.confirmArtwork||input.purpose==="image.generation.default")
 .refine(input=>!input.confirmCombined||input.purpose==="product.content.default")
 .refine(input=>input.reference===null?input.clear===true&&!input.quote:!input.clear&&!!input.quote);
export const modelPurposeConfirmation=z.object({purpose:modelPurpose,reference:modelReference.nullable()});
export const modelPurposeReceipt=z.strictObject({...receipt,revision:routeFact,...modelPurposeConfirmation.shape});

export const currentImagePurposeChoices=z.strictObject({...context,view:z.strictObject({
 revision:routeFact,
 choices:z.array(z.strictObject({purpose:imageModelPurpose,selected:imagePurposeSelection.optional(),
  option:imagePurposeSelection.optional(),qualification:routeFact.optional(),unavailable:z.boolean()})).max(2),
})});
const selectImagePurpose=z.strictObject({purpose:imageModelPurpose,expectedRevision:routeFact,
 reference:modelReference.nullable(),qualification:routeFact.optional(),clear:z.literal(true).optional(),expectedMemberId:routeFact})
 .refine(input=>input.reference===null?input.clear===true&&!input.qualification:!input.clear&&!!input.qualification);
const imagePurposeReceipt=z.strictObject({...receipt,revision:routeFact,purpose:imageModelPurpose,reference:modelReference.nullable()});

export function selectionEndpoint(parts: string[], method: string) {
 const [family, first, second, third, fourth] = parts;
 const get = method === "GET", post = method === "POST";
 const length = parts.length;
 if (family === "enterprise" && first === "model-purposes") {
  if (get && length === 2) return {output:currentModelPurposes.refine(r=>!r.view.options.length)};
  if (get && length === 4 && second === "options" && selectablePurpose.safeParse(third).success)
   return {output:currentModelPurposes.refine(r=>r.view.rows.length===1&&r.view.rows[0].purpose===third)};
  if (post && length === 3 && second === "select") return {input:selectModelPurpose,output:modelPurposeReceipt};
  if (get && length === 4 && second === "receipts" && routeFact.safeParse(third).success) return {output:modelPurposeReceipt,receiptKey:third};
 }
 if (family === "enterprise" && first === "image-purpose-choices") {
  if (get && length === 2) return {output:currentImagePurposeChoices};
  if (post && length === 3 && second === "select") return {input:selectImagePurpose,output:imagePurposeReceipt};
  if (get && length === 4 && second === "receipts" && routeFact.safeParse(third).success) return {output:imagePurposeReceipt,receiptKey:third};
 }
 if (family === "enterprise" && first === "registered-chat") {
   if (get && length === 2) return {output:currentRegisteredChat};
   if (post && length === 3 && second === "select") return {input:registeredChatInput,output:registeredChatReceipt};
   if (get && length === 4 && second === "receipts" && routeFact.safeParse(third).success) return {output:registeredChatReceipt,receiptKey:third};
  }
  if (family === "enterprise" && first === "text-choice") {
  if (get && length === 2) return {output:currentTextChoice};
  if (post && length === 3 && second === "select") return {input:selectTextChoice,output:textChoiceReceipt};
  if (get && length === 4 && second==="receipts" && routeFact.safeParse(third).success) return {output:textChoiceReceipt,receiptKey:third};
 }
 if ("/"+family === acquisitionTitleApprovalPath) {
  if (get && length===1) return {output:currentAcquisitionTitleApproval,nativeOutput:nativeCurrentAcquisitionTitleApproval};
  if (post && length===2 && first==="publish") return {input:publishAcquisitionTitleApproval,output:acquisitionTitleApprovalReceipt,nativeOutput:nativeAcquisitionTitleApprovalReceipt};
  if (get && length===3 && first==="receipts" && routeFact.safeParse(second).success)
   return {output:acquisitionTitleApprovalReceipt,nativeOutput:nativeAcquisitionTitleApprovalReceipt,receiptKey:second};
 }
 if ("/"+family === storeRouteChoiceApprovalPath) {
  if (get && length===1) return {output:currentStoreRouteChoiceApproval};
  if (post && length===2 && first==="publish") return {input:publishStoreRouteChoiceApproval,output:storeRouteChoiceApprovalReceipt};
  if (get && length===3 && first==="receipts" && routeFact.safeParse(second).success) return {output:storeRouteChoiceApprovalReceipt,receiptKey:second};
 }
 if (family === "platform-product-image-default" || family === "platform-product-image-grsai" || family === "platform-product-image-planning-default") {
  if (get && length === 1) return {output:currentPlatformProductImageDefault};
  if (post && length === 2 && first === "publish") return {input:platformProductImagePublish,output:platformProductImageReceipt};
  if (get && length === 3 && first === "receipts" && routeFact.safeParse(second).success) return {output:platformProductImageReceipt,receiptKey:second};
 }
 if (family !== "platform-channels") return;
 if (get && length === 1) return {output:platformChannelList};
 if (post && length === 2 && first === "create") return {input:platformCreate,output:platformCreateReceipt};
 if (get && length === 4 && first==="create" && second==="receipts" && routeFact.safeParse(third).success) return {output:platformCreateReceipt,receiptKey:third};
 if (!uc.safeParse(first).success) return;
 if (post && length===3 && second==="recover-text-price") return {input:recoverTextPriceInput,output:recoveredTextPrice,connectionId:first};
 if (length === 3 && second === "bailian-verification") {
  if (get) return {output:currentBailianVerification,connectionId:first};
  if (post) return {input:bailianVerificationInput,output:bailianVerificationReceipt,connectionId:first};
 }
 if (length === 3 && second === "bailian-short-task-verification") {
  if (get) return {output:currentBailianShortTaskVerification,connectionId:first};
  if (post) return {input:bailianVerificationInput,output:bailianShortTaskVerificationReceipt,connectionId:first};
 }
 if (length === 3 && second === "bailian-product-planning-verification") {
  if (get) return {output:currentBailianProductPlanningVerification,connectionId:first};
  if (post) return {input:bailianVerificationInput,output:bailianProductPlanningVerificationReceipt,connectionId:first};
 }
 if (length === 3 && (second === "bailian-selling-points-plan-verification" || second === "bailian-selling-points-content-verification")) {
  const sellingPointsMode = second === "bailian-selling-points-plan-verification" ? "project-selling-points-plan" : "project-selling-points-content";
  if (get) return {output:currentBailianSellingPointsVerification,connectionId:first,sellingPointsMode};
  if (post) return {input:sellingPointsVerificationInput,output:bailianSellingPointsVerificationReceipt,connectionId:first,sellingPointsMode};
 }
 if (post && length === 3 && second==="publish") return {input:platformPublish,output:z.union([platformPublishReceipt,platformModelDraftReceipt,platformBailianChatDraftReceipt]),connectionId:first};
 if (get && length === 4 && second==="receipts" && routeFact.safeParse(third).success) return {output:originalPlatformPublishReceipt,receiptKey:third,connectionId:first};
 if (get && length === 4 && second==="registered-text-receipts" && routeFact.safeParse(third).success)
  return {output:platformRegisteredTextReceipt,receiptKey:third,connectionId:first};
 if (get && length === 4 && second==="model-draft-receipts" && routeFact.safeParse(third).success)
  return {output:platformModelDraftReceipt,connectionId:first,receiptKey:third};
 if (get && length === 4 && second==="bailian-chat-draft-receipts" && routeFact.safeParse(third).success)
  return {output:platformBailianChatDraftReceipt,connectionId:first,receiptKey:third};
 if (post && length === 3 && second==="name") return {input:platformAccountNameInput,output:platformAccountNameReceipt,connectionId:first};
 if (get && length === 5 && second==="name" && third==="receipts" && routeFact.safeParse(fourth).success)
  return {output:platformAccountNameReceipt,receiptKey:fourth,connectionId:first};
 if (post && length === 3 && second==="credentials") return {input:platformCredential,output:platformCredentialReceipt,connectionId:first};
 if (get && length === 5 && second==="credentials" && third==="receipts" && routeFact.safeParse(fourth).success)
  return {output:platformCredentialReceipt,receiptKey:fourth,connectionId:first};
}
