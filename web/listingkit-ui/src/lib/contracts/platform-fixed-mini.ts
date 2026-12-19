import {z} from "zod";
import {openAIQueryModel} from "./channel-credentials";
import {routeFact} from "./model-route-pricing";
import {platformOpenAIProbeInput,platformOpenAIProbeResult} from "./platform-openai-text-probe";

export const miniKey=z.uuidv4().refine(v=>v===v.toLowerCase());
const token=z.string().regex(/^[0-9]{19}\.[0-9]{19}\.[a-f0-9]{64}$/);
const model=z.literal(openAIQueryModel);
export const miniInput=platformOpenAIProbeInput.extend({model,quoteToken:token});
const {connectionId,modelVersion,credentialRevision,status,usage,checkedAt,response,reason}=platformOpenAIProbeResult.shape;
const offer=z.strictObject({
 id:miniInput.shape.offerId,modelVersion,credentialRevision,quoteToken:token,quoteExpires:z.iso.datetime({offset:true}),
 worstCaseUsdMicros:z.literal(240),
});
const result=z.strictObject({
 connectionId,model,modelVersion,credentialRevision,status,usage,checkedAt,response,
 miniProtocol:z.literal("openai-platform-fixed-mini-responses-v2").optional(),
 reason:reason.unwrap().or(z.enum(["original-test-record-exists","input-count-failed","input-count-exceeded","input-count-rejected","input-count-unknown","input-count-rate-limit","input-count-authentication","input-count-permission","input-count-model-unavailable","probe_invalid_request","probe_provider_error","probe_quota"])).optional(),
 offer:offer.optional(),
}).refine(v=>(v.status==="ready")===!!v.offer&&(!v.offer||!!v.miniProtocol&&!v.reason&&v.modelVersion===v.offer.modelVersion&&v.credentialRevision===v.offer.credentialRevision)&&
 (v.status==="verified")===!!v.response&&(!v.response||!!v.miniProtocol&&!v.reason&&!!v.checkedAt&&!!v.usage&&v.usage.input>0&&v.usage.input<=128&&v.usage.output>0&&v.usage.output<=32));
export const miniReply=z.strictObject({organizationId:routeFact,actorId:routeFact,memberId:routeFact,requestKey:miniKey.optional(),result});
export type MiniResult=z.infer<typeof result>;
export function miniSearch(query:URLSearchParams){
 const key=query.get("requestKey");
 return query.get("model")===openAIQueryModel&&(key===null?query.size===1:query.size===2&&miniKey.safeParse(key).success);
}
