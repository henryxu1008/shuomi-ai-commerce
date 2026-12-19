import {z} from "zod";
import {routeFact} from "./model-route-pricing";
import {directoryConnectionID} from "./channel-credentials";

const revision=z.string().regex(/^[1-9][0-9]{0,18}$/).refine(value=>BigInt(value)<BigInt(2)**BigInt(63));
const fields={
 model:z.string().regex(/^[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}$/),
 modelVersion:routeFact,credentialRevision:revision,registrationRevision:revision,
};
const target=z.strictObject(fields);
export type ResponsesPrecheckTarget=z.infer<typeof target>;
export const openAIResponsesPrecheckReply=z.strictObject({organizationId:routeFact,actorId:routeFact,memberId:routeFact,result:z.strictObject({
 ...fields,connectionId:directoryConnectionID,
 modelRegistration:z.enum(["registered","not-registered"]),
 localContract:z.enum(["official-responses","mismatch"]),
 account:z.enum(["configured","disabled","missing-key"]),
 authorization:z.enum(["recorded","not-active","not-checked"]),
 tariffEvidence:z.enum(["recorded","unproven","not-checked"]),
})}).refine(({result:r})=>
 (r.modelVersion==="NONE")===(r.modelRegistration==="not-registered")&&
 (r.modelRegistration==="not-registered"||r.localContract==="mismatch"?
   r.authorization==="not-checked"&&r.tariffEvidence==="not-checked":
   (r.tariffEvidence==="recorded"||r.tariffEvidence==="unproven")&&
   (r.authorization==="not-active"||r.authorization==="recorded"&&r.tariffEvidence==="recorded"&&r.account==="configured")));
export type ResponsesPrecheckReply=z.infer<typeof openAIResponsesPrecheckReply>;

export function parseResponsesPrecheckTarget(params:URLSearchParams){
 const keys=Object.keys(fields) as (keyof ResponsesPrecheckTarget)[];
 if([...params.keys()].length!==keys.length||keys.some(key=>params.getAll(key).length!==1))return;
 const parsed=target.safeParse(Object.fromEntries(keys.map(key=>[key,params.get(key)])));
 return parsed.success?parsed.data:undefined;
}
export function sameResponsesPrecheckTarget(a:ResponsesPrecheckTarget,b:ResponsesPrecheckTarget) {
 return a.model===b.model&&a.modelVersion===b.modelVersion&&a.credentialRevision===b.credentialRevision&&a.registrationRevision===b.registrationRevision;
}
