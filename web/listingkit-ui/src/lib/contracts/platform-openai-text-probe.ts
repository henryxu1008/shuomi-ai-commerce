import {z} from "zod";
import {routeFact} from "./model-route-pricing";

const connection=z.string().regex(/^uc-[0-9a-f-]{36}$/);
const model=z.string().regex(/^[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}$/);
const version=z.string().regex(/^[1-9][0-9]{0,18}$/);
const offerId=z.string().regex(/^oaip-offer-[0-9a-f]{8}-[0-9a-f]{4}-8[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/);
const numeric=z.number().int().min(0).max(2**31-1);
export const platformOpenAIProbeInput=z.strictObject({model,modelVersion:routeFact,credentialRevision:version,offerId,expectedMemberId:routeFact});
const platformOpenAIProbeStatus=z.enum(["ready","unavailable","checking","unknown","verified","failed"]);
const platformOpenAIProbeResult=z.strictObject({
 connectionId:connection,model,modelVersion:routeFact,credentialRevision:version,status:platformOpenAIProbeStatus,
 reason:z.enum(["no-priced-approval","unproven-input-bound","previous-evidence-expired","test-budget-exhausted","prior-test-awaits-verification",
  "probe_authentication","probe_permission","probe_model_not_accessible","probe_rate_limit","probe_unknown",
  "probe_usage_unverified","probe_reply_unverified","probe_usage_bound_exceeded","rejected_before_dispatch"]).optional(),
 checkedAt:z.iso.datetime({offset:true}).optional(),
 response:z.literal("OK").optional(),
 offer:z.strictObject({id:offerId,modelVersion:routeFact,credentialRevision:version,worstCaseUsdMicros:z.number().int().min(1).max(100000)}).optional(),
 usage:z.strictObject({input:numeric,output:numeric,total:numeric}).refine(v=>v.input+v.output===v.total).optional(),
}).refine(v=>(v.status==="ready")===!!v.offer&&(!v.offer||v.modelVersion===v.offer.modelVersion&&v.credentialRevision===v.offer.credentialRevision)&&
 (v.status==="verified")===!!v.response&&(!v.response||!!v.usage&&v.usage.total>0&&!!v.checkedAt));
export const platformOpenAIProbeReply=z.strictObject({
 organizationId:routeFact,actorId:routeFact,memberId:routeFact,requestKey:routeFact.optional(),result:platformOpenAIProbeResult,
});
export function openAITextProbeEndpoint(parts:string[],method:string) {
 return parts.length===3&&parts[0]==="platform-channels"&&connection.safeParse(parts[1]).success&&parts[2]==="openai-text-probe"&&
   ["GET","POST"].includes(method)?{connectionId:parts[1],write:method==="POST"}:null;
}
export function parseOpenAIProbeReadModel(params:URLSearchParams) {
 const all=[...params];
 return all.length===1&&all[0][0]==="model"&&model.safeParse(all[0][1]).success?all[0][1]:undefined;
}
