import {z} from "zod";
import {routeFact} from "./model-route-pricing";
import {miniInput,miniKey,miniReply} from "./platform-fixed-mini";
import {platformTextModelId} from "./platform-model-channels";

export const textTestInput=miniInput.extend({model:platformTextModelId});
const {connectionId,credentialRevision,usage,response,reason}=miniReply.shape.result.shape;
const offer=z.strictObject({
 id:textTestInput.shape.offerId,modelVersion:routeFact,quoteToken:textTestInput.shape.quoteToken,quoteExpires:z.iso.datetime({offset:true}),
});
const result=z.strictObject({
 connectionId,credentialRevision,model:platformTextModelId,modelVersion:routeFact,
 status:z.enum(["ready","verified","failed","unknown","unavailable"]),
 reason:reason.unwrap().or(z.enum(["probe_truncated","unsupported-protocol","account-changed","not-configured","price-missing","price-unavailable","price-expired","over-limit","not-recorded"])).optional(),
 offer:offer.optional(),response,usage,latencyMs:z.number().int().nonnegative().optional(),
 currency:z.enum(["USD","CNY"]).optional(),costMicros:z.number().int().nonnegative().optional(),
 enterprisePrice:z.enum(["automatic","manual","draft","pending"]).optional(),
}).refine(v=>(v.status==="ready")===!!v.offer&&(!v.offer||!v.reason&&v.offer.modelVersion===v.modelVersion)&&
 (!(v.response||v.enterprisePrice)||v.status==="verified")&&
 (v.status!=="verified"||!v.reason&&!!v.usage&&v.usage.input>0&&v.usage.output>0&&!!v.currency&&v.costMicros!==undefined));
export const textTestReply=miniReply.extend({result});
export type TextTestResult=z.infer<typeof result>;

export function textTestSearch(params:URLSearchParams){
 const offerKey=params.get("offerKey"),requestKey=params.get("requestKey");
 return params.size===2&&platformTextModelId.safeParse(params.get("model")).success&&
  (offerKey===null)!==(requestKey===null)&&miniKey.safeParse(offerKey??requestKey).success;
}
