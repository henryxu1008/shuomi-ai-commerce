import {z} from "zod";
import {documentedProviderServices} from "./provider-services";
import {aiPointUnit} from "./ai-points";
export const routeFact=z.string().min(1).max(128).regex(/^[^\s\x00-\x1f\x7f]+$/);
export const executionModelSchema=z.strictObject({
  modelId: routeFact,
  billingMode: z.enum(["platform_points","usage_only"]),
});
export type ExecutionModel=z.infer<typeof executionModelSchema>;
export const automaticFXStatus=z.strictObject({state:z.string().max(64),checkedAt:z.iso.datetime({offset:true}),stopRequested:z.boolean()});

const modelCategory=z.enum(["text","image-generation","multimodal"]);
const nonnegative=z.number().int().min(0).max(1e12);
const positive=nonnegative.refine(v=>v>0);
export const officialRates=z.strictObject({inputText:nonnegative,cachedInputText:nonnegative,inputImage:nonnegative,cachedInputImage:nonnegative,outputText:nonnegative,outputImage:nonnegative,outputImagePerItem:nonnegative.optional()});
export const publishedModelManufacturers=["openai","google","qwen","deepseek","anthropic","grsai","bailian",
 "volcengine","moonshot","zhipu","minimax","siliconflow","openrouter"] as const;
export const presetTextProtocol="platform-text-preset-v1";
const officialPrice=z.strictObject({wireModel:routeFact.optional(),unitVersion:aiPointUnit,priceVersion:routeFact,fxVersion:routeFact,currency:z.string().regex(/^[A-Z]{3}$/),cnyMicrosPerCurrencyUnit:positive,model:routeFact,channel:routeFact,usageVersion:routeFact,rates:officialRates});
export const modelReference=z.strictObject({id:routeFact.max(64),version:routeFact});
const sharedSelection=z.strictObject({schemaVersion:z.literal(1),unitVersion:aiPointUnit,defaultChannel:routeFact,text:modelReference,image:modelReference,multimodal:modelReference});
export const openAIImageTokensVersion="openai-image-low-tokens-v1";
export function isPresetImagePrice(version?:string){
 return version==="preset-image-items-v1"||version==="preset-image-tokens-v1";
}
const modelOptionFields=z.strictObject({category:modelCategory,reference:modelReference,source:z.enum(["platform","enterprise"]).optional(),billingMode:executionModelSchema.shape.billingMode.optional(),quote:routeFact.optional(),channel:routeFact,channelName:z.string().min(1).max(520).optional(),model:routeFact,ready:z.boolean(),plainChatReady:z.boolean().optional(),configurationOnly:z.literal(true).optional(),reason:routeFact.optional(),price:officialPrice.optional()});
// Generation choices pin the registered model. The token tariff also freezes
// the exact provider snapshot, which can differ from that registered alias.
function matchesOptionPrice(option:z.infer<typeof modelOptionFields>){
 const {price,model,channel}=option;
 if(!price)return true;
 if(price.channel!==channel)return false;
 if(isPresetImagePrice(price.usageVersion)){
  const rates=price.rates;
  return option.category==="image-generation"&&option.source==="platform"&&option.billingMode==="platform_points"&&
   (price.currency==="USD"||price.currency==="CNY")&&price.model===model&&!price.wireModel&&
   !rates.cachedInputImage&&!rates.cachedInputText&&(price.usageVersion==="preset-image-items-v1"?
    !!rates.outputImagePerItem&&!rates.inputText&&!rates.outputImage&&!rates.outputText&&
      (!rates.inputImage||channel==="ark-beijing-chat-v1"&&price.currency==="CNY"):
    !!rates.inputText&&!!rates.outputImage&&!rates.outputImagePerItem);
 }
 if(price.usageVersion!==openAIImageTokensVersion)return (price.wireModel??price.model)===model;
 const rates=price.rates;
 return option.category==="image-generation"&&option.source==="platform"&&option.billingMode==="platform_points"&&
  channel==="openai-direct"&&price.currency==="USD"&&price.model===model&&!!price.wireModel&&
  rates.inputText>0&&rates.inputImage>0&&rates.outputImage>0&&!rates.cachedInputText&&!rates.cachedInputImage&&!rates.outputText&&!rates.outputImagePerItem;
}
export const purposeModelOption=modelOptionFields.refine(v=>matchesOptionPrice(v)&&
 (v.billingMode!=="usage_only"||v.source==="enterprise"&&!v.price)&&(v.billingMode!=="platform_points"||v.source==="platform"&&!!v.price)&&
 (!v.plainChatReady||v.category==="text"&&v.ready&&!!v.billingMode)&&
 (!v.configurationOnly||v.category==="text"&&v.ready&&v.source==="enterprise"&&v.billingMode==="usage_only"&&!v.price&&!v.plainChatReady));
// Per-item original-image fees apply only to editing, never to generation.
export function chargesOriginalImage(option?:z.infer<typeof purposeModelOption>){
 return option?.price?.usageVersion==="preset-image-items-v1"&&!!option.price.rates.inputImage;
}
export const modelOption=purposeModelOption.refine(v=>!v.configurationOnly&&!chargesOriginalImage(v));
const defaultOption=modelOption.safeExtend({sourceVersion:routeFact.optional()});
const preview=z.strictObject({ready:z.boolean(),models:z.array(defaultOption).max(3)}).refine(v=>v.ready===(v.models.length===3&&v.models.every(m=>m.ready))&&new Set(v.models.map(m=>m.category)).size===v.models.length);
const date=z.iso.datetime({offset:true}).refine(value=>!/\.\d{10}/.test(value));
const interval={sourceUrl:z.url().max(2048),verifiedAt:date,effectiveFrom:date,effectiveUntil:date};
const referenceImageEstimate=z.strictObject({inputTokens:z.number().int().min(1).max(2**30),outputTokens:z.number().int().min(1).max(2**30),operationScope:z.literal("product-image-effects-v1"),size:z.literal("1024x1024"),quality:z.literal("auto"),allowAutoSize:z.literal(true),maximumPromptBytes:z.number().int().min(1).max(65536),maximumReferenceImages:z.number().int().min(1).max(16),maximumReferenceBytes:z.number().int().min(1).max(64*1024*1024),maximumReferencePixels:z.number().int().min(1).max(2**30)});
const publishedPrice=z.strictObject({platformConnectionId:routeFact.optional(),id:routeFact.max(64),version:routeFact.optional(),region:routeFact.max(64),serviceType:routeFact.max(64),image:z.strictObject({width:z.number().int().positive().max(8192),height:z.number().int().positive().max(8192),quality:routeFact.max(64),referenceEstimate:referenceImageEstimate.optional()}).optional(),provider:z.enum(publishedModelManufacturers),channel:routeFact,model:routeFact,currency:z.string().regex(/^[A-Z]{3}$/),usageVersion:routeFact,rates:officialRates,...interval});
const publishedFX=z.strictObject({version:routeFact.optional(),currency:z.string().regex(/^[A-Z]{3}$/),cnyMicrosPerCurrencyUnit:positive,rateDate:z.string().regex(/^\d{4}-\d{2}-\d{2}$/),...interval});
export const priceInput=z.strictObject({expectedRevision:routeFact,prices:z.array(publishedPrice).max(32),fx:z.array(publishedFX).max(8)}).refine(v=>v.prices.every(p=>!p.version)&&v.fx.every(f=>!f.version));
// Automatic provenance belongs to the server snapshot only. Neither manual
// publication nor preview inputs can supply, edit or transfer it.
const automaticPrice=z.strictObject({
 connectionId:z.string().regex(/^uc-[0-9a-f-]{36}$/),model:routeFact,credentialRevision:z.string().regex(/^[1-9]\d{0,18}$/),modelVersion:routeFact,
 sourceDigest:z.string().regex(/^[0-9a-f]{64}$/),maxInput:z.number().int().positive().max(1_000_000_000),
 priceId:routeFact.max(64).optional(),priceVersion:routeFact.optional(),
 openAIProtocol:z.literal("platform-openai-responses-text-v1").optional(),openAISnapshot:routeFact.max(128).optional(),
 presetProtocol:z.literal(presetTextProtocol).optional(),
 draft:z.strictObject({inputText:positive,outputText:positive,currency:z.enum(["USD","CNY"]),verifiedAt:date,effectiveUntil:date}).optional(),
}).refine(x=>(!x.openAISnapshot||!!x.openAIProtocol)&&!(x.openAIProtocol&&x.presetProtocol)&&
 (x.draft?!x.priceId&&!x.priceVersion&&!x.openAIProtocol&&!x.presetProtocol:!!x.priceId&&!!x.priceVersion));
const priceSnapshot=z.strictObject({schemaVersion:z.literal(1),unitVersion:aiPointUnit,prices:z.array(publishedPrice).max(32),fx:z.array(publishedFX).max(8),
 automatic:z.array(automaticPrice).max(128).refine(rows=>new Set(rows.map(row=>JSON.stringify([row.connectionId,row.model]))).size===rows.length).optional()});
const partialSelection=sharedSelection.extend({schemaVersion:z.literal(2),text:modelReference.optional(),defaultChannel:routeFact.optional(),image:modelReference.optional(),multimodal:modelReference.optional(),textChannelName:z.string().max(512).optional(),textModel:routeFact.optional()});
const choices=z.union([sharedSelection,partialSelection]);
export const productContentPurpose=z.enum([
 "product.content.title","product.content.description","product.content.selling_points","product.content.seo_keywords","product.content.combined",
]);
export const generationPurposes=["image.generation.default"] as const;
// The shared title setting is never a Chat or content execution purpose.
export const modelPurpose=z.enum([...productContentPurpose.options,"product.title","product.content.default","product.image.manual",...generationPurposes,"pod.artwork.generate",
 "product_agent_decision","commerce.goal.decision","listing.materials.decision","product.research.decision","product.selection.decision","shop.operations-diagnosis.decision",
 "product.image.analysis","product.own.intake.generate","aiworkbench_chat_plan","aiworkbench_store_route","aiworkbench_chat_intent",
 "aiworkbench_chat_image_question","aiworkbench_skill_authoring","aiworkbench_project_plan",
]);
export const imageModelPurpose=z.enum(["product.image.planning","product.image.single-fill"]);
export const imagePurposeSelection=z.strictObject({reference:modelReference,model:routeFact,channelName:z.string().max(512).optional()});
const imagePurposes=z.partialRecord(imageModelPurpose,imagePurposeSelection).optional();
const modelPurposes=z.partialRecord(modelPurpose,imagePurposeSelection).optional();
const storedChoices=z.union([sharedSelection.extend({imagePurposes,modelPurposes}),partialSelection.extend({imagePurposes,modelPurposes})]);
export function categorySelection(selection:z.infer<typeof storedChoices>):z.infer<typeof choices> {
 const result={...selection};
 delete result.imagePurposes;
 delete result.modelPurposes;
 return result;
}
const visionQuote=z.string().regex(/^[0-9a-f]{64}$/);
export function dynamicVision(ref?:ModelOption["reference"]){
 return !!ref&&(ref.id.startsWith("um-vision-")||ref.id.startsWith("vision-"))&&ref.version.startsWith("vision-v1-uc-");
}
export function availableVisionQuote(option?:ModelOption){
 if(!option?.ready||option.category!=="multimodal"||!dynamicVision(option.reference))return;
 const own=option.reference.id.startsWith("um-vision-");
 if(own?option.source!=="enterprise"||option.billingMode!=="usage_only"||!option.sourceVersion:
   option.source!=="platform"||option.billingMode!=="platform_points")return;
 return visionQuote.safeParse(option.quote).data;
}
export const routeInput=z.strictObject({expectedRevision:routeFact,selection:choices,visionQuote:visionQuote.optional()})
 .refine(input=>!input.visionQuote||dynamicVision(input.selection.multimodal));
const routePayload=z.strictObject({bindingId:z.literal(""),credentialVersion:z.literal(""),rates:z.strictObject({}),sharedModels:storedChoices.optional(),imagePurposeCommand:imageModelPurpose.optional(),modelPurposeCommand:modelPurpose.optional(),platformPrices:priceSnapshot.optional()}).refine(p=>!!p.sharedModels!==!!p.platformPrices);
const routeScope=z.strictObject({organizationId:routeFact,capability:z.enum(["ai.models.enterprise","ai.models.official-prices"])});
const routeRevision=z.strictObject({id:routeFact,scope:routeScope,parent:routeFact,schemaVersion:z.literal(1),payload:routePayload,digest:routeFact,actorId:routeFact,publishedAt:date,key:routeFact});
export const routeCurrent=z.strictObject({status:z.enum(["READY","NEEDS_CONFIGURATION","UNCONFIGURED"]),revision:routeRevision.nullable(),preview:preview.nullable(),textChoiceEnabled:z.literal(true).optional(),imagePurposeChoiceEnabled:z.literal(true).optional(),modelPurposesEnabled:z.literal(true).optional(),imageDefaultsEnabled:z.literal(true).optional(),registeredChatEnabled:z.literal(true).optional(),platformPriceWriteAllowed:z.boolean().optional()});
export const routeOptions=z.strictObject({organizationId:routeFact,channels:z.array(routeFact).min(1).max(128),models:z.array(defaultOption).max(256)});
export const routeReceipt=z.strictObject({receipt:routeRevision});
export const routePreview=z.strictObject({selection:choices,expectedRevision:routeFact,preview});
export function matchesRoutePreview(input:RouteInput,result:z.infer<typeof routePreview>){
 if(result.expectedRevision!==input.expectedRevision||JSON.stringify(result.selection)!==JSON.stringify(input.selection))return false;
 if(!input.visionQuote)return true;
 const target=input.selection.multimodal;
 const model=result.preview.models.find(m=>m.category==="multimodal");
 return !!model&&model.reference.id===target?.id&&model.reference.version===target.version&&availableVisionQuote(model)===input.visionQuote;
}
export const pricePreview=z.strictObject({expectedRevision:routeFact,snapshot:priceSnapshot});
export const routeHistory=z.strictObject({revisions:z.array(routeRevision).max(50),nextCursor:z.union([routeFact,z.literal("")])});
export const routeCapabilities=z.strictObject({organizationId:routeFact,unitVersion:aiPointUnit,available:z.boolean(),canMaintainPrices:z.boolean()});
export type RouteRevision=z.infer<typeof routeRevision>;
export type RouteInput=z.infer<typeof routeInput>;
export type ModelOption=z.infer<typeof defaultOption>;
export type PriceInput=z.infer<typeof priceInput>;
export const modelLabels={text:"文本模型","image-generation":"商品图片模型",multimodal:"图片理解模型"} as const;
const channelLabels=new Map([
 ["openai-direct","OpenAI 官方"],
 ["openai-compatible","OpenAI 兼容渠道"],
 ["grsai-responses","GRSai 文本"],
 ["grsai-product-image","GRSai 商品图片"],
 ["toapis-product-image","ToAPIs 商品图片"],
 ["bailian-beijing","阿里云百炼（北京）"],
 ["platform-bailian-text-setup-v1","阿里云百炼（北京）"],
 ["bailian-responses","阿里云百炼文本"],
 ["bailian-product-vision","阿里云百炼多图判断"],
]);
export function modelChannelLabel(channel:string,name?:string):string{
 return name||channelLabels.get(channel)||documentedProviderServices(channel)?.name||"渠道名称未设置";
}
export function formatCurrencyMicros(value:number):string{const n=BigInt(value),tail=(n%BigInt(1000000)).toString().padStart(6,"0").replace(/0+$/g,"");return (n/BigInt(1000000)).toString()+(tail?"."+tail:"")}
export function parseCurrencyMicros(value:string):number{if(!/^(0|[1-9]\d*)(\.\d{1,6})?$/.test(value))throw new Error("INVALID");const [a,b=""]=value.split("."),n=BigInt(a)*BigInt(1000000)+BigInt(b.padEnd(6,"0"));if(n>BigInt("1000000000000"))throw new Error("INVALID");return Number(n)}

// Go persists RFC3339 nanoseconds canonically. Compare price facts, not JSON
// timestamp spelling or an omitted zero optional dimension, after publication.
export function canonicalPriceFacts(value:Pick<PriceInput,"prices"|"fx">):string{
 const instant=(value:string)=>{const match=/^(.*T[0-9]{2}:[0-9]{2}:[0-9]{2})(?:\.([0-9]{1,9}))?(Z|[+-][0-9]{2}:[0-9]{2})$/.exec(value);if(!match)throw new Error("INVALID_TIME");const seconds=new Date(match[1]+match[3]).toISOString().replace(/\.000Z$/,""),fraction=(match[2]??"").replace(/0+$/g,"");return seconds+(fraction?"."+fraction:"")+"Z"};
 const interval=<T extends {verifiedAt:string;effectiveFrom:string;effectiveUntil:string}>(entry:T)=>({...entry,verifiedAt:instant(entry.verifiedAt),effectiveFrom:instant(entry.effectiveFrom),effectiveUntil:instant(entry.effectiveUntil)});
 return JSON.stringify({prices:value.prices.map(value=>{const entry=withoutPublicationVersion(value);return interval({...entry,rates:{...entry.rates,outputImagePerItem:entry.rates.outputImagePerItem||undefined}})}),fx:value.fx.map(value=>interval(withoutPublicationVersion(value)))});
}

export function withoutPublicationVersion<T extends {version?:string}>(value:T):Omit<T,"version">{const copy={...value};delete copy.version;return copy}
