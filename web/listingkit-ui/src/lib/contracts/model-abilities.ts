import {z} from "zod";
import {directoryConnectionID} from "./channel-credentials";
import {formatCurrencyMicros,routeFact} from "./model-route-pricing";
import {platformTextModelId,catalogRate,modelAbility,mediaAbility,imageTokenRates,presetImagePrice} from "./platform-model-channels";

export const abilityLabels={text:"文本生成",vision:"看图理解",generation:"图片生成",editing:"图片编辑"} as const;
const credentialRevision=z.string().regex(/^[1-9][0-9]{0,18}$/);
const recoveryTarget={model:platformTextModelId,credentialRevision,modelVersion:routeFact};
export const abilityPriceQuery=z.strictObject({...recoveryTarget,recover:modelAbility});
export const recoveredAbilityPrice=z.strictObject({
 organizationId:routeFact,actorId:routeFact,memberId:routeFact,connectionId:directoryConnectionID,...recoveryTarget,
 ability:modelAbility,status:z.enum(["current","pending","changed","blocked"]),
});
export function matchesAbilityPrice(reply:z.infer<typeof recoveredAbilityPrice>,target:z.infer<typeof abilityPriceQuery>){
 return reply.model===target.model&&reply.modelVersion===target.modelVersion&&
  reply.credentialRevision===target.credentialRevision&&reply.ability===target.recover;
}
const organizations=z.array(routeFact).max(128).refine(ids=>new Set(ids).size===ids.length);
const price=z.number().int().positive().optional();
const item=z.strictObject({
 ability:mediaAbility,verified:z.boolean(),organizations,proof:routeFact.optional(),
 publicationBlocked:z.literal(true).optional(),stale:z.literal(true).optional(),pricePending:z.literal(true).optional(),
 currency:z.enum(["USD","CNY"]).optional(),imageMicros:price,inputText:price,outputText:price,
 imageTokens:imageTokenRates.optional(),presetPrice:presetImagePrice.optional(),
 reason:z.enum(["price-missing","over-limit","unsupported-protocol","image-spend-stopped","image-fx-unavailable"]).optional(),
}).refine(row=>(!row.stale||row.organizations.length>0)&&
 (!row.pricePending||!row.verified&&!row.proof&&row.reason==="price-missing")&&
 (row.reason!=="image-fx-unavailable"||row.publicationBlocked)&&
 (!row.presetPrice||row.presetPrice.ability===row.ability&&row.presetPrice.currency===row.currency&&!row.imageTokens&&!row.imageMicros)&&
 (row.ability==="vision"?!row.publicationBlocked&&!row.imageMicros&&!row.imageTokens&&row.reason!=="image-spend-stopped":
  !row.inputText&&!row.outputText&&(!row.imageTokens||row.currency==="USD"&&!row.imageMicros)));
export const abilitiesReply=z.strictObject({
 organizationId:routeFact,actorId:routeFact,memberId:routeFact,connectionId:directoryConnectionID,
 model:platformTextModelId,revision:routeFact,credentialRevision,modelVersion:routeFact,text:z.boolean(),textVerified:z.literal(true).optional(),
 commerceActionTestEnabled:z.literal(true).optional(),commerceActionCurrent:z.literal(true).optional(),commerceDocumentsPending:z.literal(true).optional(),
 availableOrganizations:organizations.optional(),priceUnavailable:z.literal(true).optional(),
 textPricePending:z.literal(true).optional(),textRate:catalogRate.optional(),
 abilities:z.array(item).max(3).refine(rows=>new Set(rows.map(r=>r.ability)).size===rows.length),
}).refine(v=>!(v.textPricePending||v.textRate)||v.text&&!(v.textPricePending&&v.textRate));
export const publishAbility=z.strictObject({
 expectedMemberId:routeFact,expectedRevision:routeFact,model:platformTextModelId,ability:mediaAbility,
 organizations,expectedCredentialRevision:credentialRevision,expectedModelVersion:routeFact,expectedProof:routeFact.or(z.literal("")),
}).refine(v=>v.organizations.length===0||!!v.expectedProof);
export type AbilitiesReply=z.infer<typeof abilitiesReply>;
export type AbilityItem=z.infer<typeof item>;
export type PublishAbility=z.infer<typeof publishAbility>;

export function formatTextRate(rate:z.infer<typeof catalogRate>){
 return rate.currency+" / 百万 token · 输入 "+formatCurrencyMicros(rate.inputText)+" · 输出 "+formatCurrencyMicros(rate.outputText)+
  (rate.cachedInputText!==undefined?" · 缓存输入 "+formatCurrencyMicros(rate.cachedInputText):"");
}

export function formatImageTokenRates(rates:z.infer<typeof imageTokenRates>){
 return "每百万 token · 文字输入 US$"+formatCurrencyMicros(rates.textInput)+
  " · 图片输入 US$"+formatCurrencyMicros(rates.imageInput)+" · 图片输出 US$"+formatCurrencyMicros(rates.imageOutput);
}

export function formatPresetImagePrice(r:z.infer<typeof presetImagePrice>){
 const fee=(n:number)=>(r.currency==="USD"?"US$":"¥")+formatCurrencyMicros(n);
 if(r.imageMicros)return fee(r.imageMicros)+" / 张"+(r.inputImage?" · 原图 "+fee(r.inputImage)+" / 张":"");
 return "每百万 token · "+[r.inputText&&"文字输入 "+fee(r.inputText),r.inputImage&&"图片输入 "+fee(r.inputImage),
  r.outputText&&"文字输出与思考 "+fee(r.outputText),r.outputImage&&"图片输出 "+fee(r.outputImage)].filter(Boolean).join(" · ");
}

export const imageSpendStopped="该账号已暂停生成和编辑。请核对图片预算、服务商账单及用量记录。";

export function isOwnedAbilityReply(reply:AbilitiesReply){
 return !reply.commerceActionTestEnabled&&!reply.commerceActionCurrent&&!reply.commerceDocumentsPending&&
  !reply.availableOrganizations?.length&&reply.abilities.every(row=>!row.organizations.length&&!row.publicationBlocked&&!row.stale);
}

// Check the returned scope even on an idempotent replay. A withdrawal also
// works when the previous proof is no longer valid.
export function matchesPublication(reply:AbilitiesReply,command:PublishAbility){
 const row=reply.abilities.find(r=>r.ability===command.ability);
 return reply.model===command.model&&reply.modelVersion===command.expectedModelVersion&&
  reply.credentialRevision===command.expectedCredentialRevision&&reply.memberId===command.expectedMemberId&&
  !!row&&row.organizations.length===command.organizations.length&&row.organizations.every(org=>command.organizations.includes(org))&&
  (!row.organizations.length||!row.publicationBlocked&&!row.stale&&!row.reason&&row.verified&&row.proof===command.expectedProof);
}
