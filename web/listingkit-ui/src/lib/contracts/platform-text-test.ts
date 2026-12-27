import {z} from "zod";
import {routeFact} from "./model-route-pricing";
import {miniInput,miniKey,miniReply} from "./platform-fixed-mini";
import {mediaAbility,platformTextModelId} from "./platform-model-channels";

const testAbility=z.union([mediaAbility,z.enum(["commerce-action-v1","commerce-action-v2"])]);
export type TestAbility=z.infer<typeof testAbility>;
export const textTestInput=miniInput.extend({model:platformTextModelId,ability:testAbility.optional()});
const {connectionId,credentialRevision,usage,response,reason}=miniReply.shape.result.shape;
const offer=z.strictObject({
 id:textTestInput.shape.offerId,modelVersion:routeFact,quoteToken:textTestInput.shape.quoteToken,quoteExpires:z.iso.datetime({offset:true}),
});
const refused=new Set(["probe_authentication","probe_permission","probe_model_not_accessible","probe_invalid_request","probe_rate_limit","probe_quota"]);
const result=z.strictObject({
 ability:testAbility.optional(),images:z.literal(1).optional(),
 connectionId,credentialRevision,model:platformTextModelId,modelVersion:routeFact,
 status:z.enum(["ready","verified","failed","unknown","unavailable"]),
 nextModelVersion:routeFact.optional(),
 reason:reason.unwrap().or(z.enum(["already-verified","probe_truncated","unsupported-protocol","account-changed","not-configured","price-missing","price-unavailable","price-expired","over-limit","not-recorded","probe_image_budget_exceeded","image-spend-stopped"])).optional(),
 newTestAfter:z.iso.datetime({offset:true}).optional(),
 offer:offer.optional(),response,usage,latencyMs:z.number().int().nonnegative().optional(),
 currency:z.enum(["USD","CNY"]).optional(),costMicros:z.number().int().nonnegative().optional(),
 enterprisePrice:z.enum(["automatic","manual","draft","pending"]).optional(),
}).refine(v=>(v.status==="ready")===!!v.offer&&(!v.offer||!v.reason&&v.offer.modelVersion===v.modelVersion)&&
 (!v.newTestAfter||!v.images&&!v.usage&&!v.currency&&v.costMicros===undefined&&(
  v.status==="unknown"&&(v.reason==="probe_usage_unverified"||v.reason==="probe_provider_error")||
  v.status==="failed"&&!!v.reason&&refused.has(v.reason)))&&
 (v.reason!=="already-verified"||v.status==="unavailable"&&!v.usage&&!v.images&&!v.currency&&v.costMicros===undefined&&v.latencyMs===undefined)&&
 (!v.nextModelVersion||v.status==="verified"&&!v.ability&&v.enterprisePrice==="automatic"&&v.nextModelVersion!==v.modelVersion)&&
 (!(v.response||v.enterprisePrice)||v.status==="verified")&&
 (!v.ability||!v.enterprisePrice&&!v.response)&&
 (v.ability==="generation"||v.ability==="editing"?
  !v.usage&&(v.currency==="CNY"||!v.images||v.status==="verified")&&
  (v.reason!=="image-spend-stopped"||v.status==="unavailable")&&
  (v.reason==="probe_image_budget_exceeded"?v.status==="failed"&&!!v.costMicros&&
   (v.currency==="USD"&&v.costMicros>100000||v.currency==="CNY"&&v.costMicros>700000):
   v.costMicros===undefined||!!v.currency&&v.costMicros>0&&v.costMicros<=(v.currency==="USD"?100000:700000)):
  !v.images&&v.reason!=="probe_image_budget_exceeded"&&v.reason!=="image-spend-stopped")&&
 (v.status!=="verified"||!v.reason&&!!v.currency&&v.costMicros!==undefined&&
  (v.images===1||!!v.usage&&v.usage.input>0&&v.usage.output>0)));
export const textTestReply=z.strictObject({...miniReply.shape,result}).refine(v=>!(v.result.newTestAfter||v.result.nextModelVersion)||!!v.requestKey);
export type TextTestResult=z.infer<typeof result>;

export function textTestSearch(params:URLSearchParams){
 const offerKey=params.get("offerKey"),requestKey=params.get("requestKey");
 const ability=params.get("ability");
 return (ability===null?params.size===2:testAbility.safeParse(ability).success&&params.size===3)&&platformTextModelId.safeParse(params.get("model")).success&&
  (offerKey===null)!==(requestKey===null)&&miniKey.safeParse(offerKey??requestKey).success;
}
