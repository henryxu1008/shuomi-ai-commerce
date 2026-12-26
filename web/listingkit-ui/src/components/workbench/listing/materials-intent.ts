import {z} from "zod";
import {useResourcePending} from "../resources/resource-pending";
import {pendingPayloadDigest} from "../resources/pending-payload";
import {collectionID} from "@/lib/contracts/product-collection";
import type {MaterialsRun} from "@/lib/contracts/supply-chain";
import {materialsPrepareSchema,materialsPreparedSchema,materialsResumeSchema,materialsAdoptSchema,matchesMaterialsRefs} from "@/lib/contracts/listing-materials";
const identity=z.string().min(1).max(128);
const startSchema=z.strictObject({recordId:collectionID,userId:identity,organizationId:identity,key:collectionID,prepare:materialsPrepareSchema});
const materialsIntentSchema=startSchema.extend({prepared:materialsPreparedSchema.optional()}).superRefine((v,ctx)=>{
 if(v.key!==v.prepare.requestKey||v.prepared&&(v.prepared.recordId!==v.recordId||v.prepared.requestKey!==v.key))ctx.addIssue({code:"custom",message:"Original materials intent binding differs"});
 if(v.prepared&&((v.prepared.purpose==="category-rules")!==!!v.prepare.candidateCategoryId||v.prepared.candidateCategoryId!==v.prepare.candidateCategoryId))ctx.addIssue({code:"custom",message:"Prepared candidate selection differs from original intent"});
});
export type MaterialsIntent=z.infer<typeof materialsIntentSchema>;
const mutationBinding={recordId:collectionID,userId:identity,organizationId:identity,key:collectionID};
const resumeMarkerSchema=z.strictObject({
 ...mutationBinding,action:z.literal("resume"),runId:collectionID,revision:materialsResumeSchema.shape.revision,
 prepared:materialsPreparedSchema,digest:z.string().regex(/^[a-f0-9]{64}$/),
});
export type ResumeMarker=z.infer<typeof resumeMarkerSchema>;
type PendingMaterials=z.infer<typeof startSchema>|ResumeMarker;

// A continuation and a new start contend for the same scoped slot. Only
// the fingerprint of the feedback can leave the original tab in this slot.
export async function resumeMarker(userId:string,organizationId:string,run:MaterialsRun,feedback:string):Promise<ResumeMarker>{
 const {recordId,requestKey,runId,revision,configurationSnapshotRef,modeSnapshotRef,modeRevision,candidateCategoryId}=run;
 const prepared={recordId,requestKey,configurationSnapshotRef,modeSnapshotRef,modeRevision,templateSelection:run.templateSelection??null,
  purpose:run.purpose??"materials-edit",...(candidateCategoryId?{candidateCategoryId}:{})};
 const marker={recordId,userId,organizationId,key:requestKey,action:"resume",runId,revision,prepared};
 return resumeMarkerSchema.parse({...marker,digest:await pendingPayloadDigest(JSON.stringify([marker,feedback]))});
}
export function matchesResumeRun(marker:ResumeMarker,run:MaterialsRun){
 const {prepared}=marker;
 return marker.key===run.requestKey&&marker.runId===run.runId&&marker.recordId===run.recordId&&
  prepared.purpose===(run.purpose??"materials-edit")&&prepared.candidateCategoryId===run.candidateCategoryId&&
  matchesMaterialsRefs(prepared,run)&&prepared.modeRevision===run.modeRevision&&
  prepared.templateSelection?.templateId===run.templateSelection?.templateId&&
  prepared.templateSelection?.revision===run.templateSelection?.revision;
}
export function sameResume(marker:ResumeMarker,current:PendingMaterials|null){
 return !!current&&"action" in current&&JSON.stringify(marker)===JSON.stringify(current);
}
export function storeResumeLocation(marker:ResumeMarker){
 const url=new URL(window.location.href);
 url.searchParams.set("agent_key",marker.key);url.searchParams.set("agent_actor",marker.userId);url.searchParams.set("agent_org",marker.organizationId);
 url.searchParams.set("purpose",marker.prepared.purpose??"materials-edit");
 window.history.replaceState(null,"",url);
}
// Retain the immutable request before prepare. The original tab can reuse its
// prepared receipt directly. On another tab, only an explicit same-key retry
// may ask the owner to return those frozen references again.
export function useMaterialsPending(userId:string,organizationId:string,recordId:string,purpose:"materials-edit"|"category-rules"){
 const scoped=z.union([startSchema,resumeMarkerSchema]).refine(v=>v.userId===userId&&v.organizationId===organizationId&&v.recordId===recordId&&
  ("action" in v
   ? v.prepared.recordId===recordId&&v.prepared.requestKey===v.key&&v.prepared.purpose===purpose
   : v.key===v.prepare.requestKey&&!!v.prepare.candidateCategoryId===(purpose==="category-rules")));
 return useResourcePending({expectedUserId:userId,expectedOrganizationId:organizationId},
  ["listing-materials-start",recordId,purpose],scoped,{storage:"local"});
}
export function sameMaterialsStart(original:MaterialsIntent|null,retained:PendingMaterials|null){
 return !!original&&!!retained&&!("action" in retained)&&JSON.stringify(startSchema.strip().parse(original))===JSON.stringify(retained);
}
export function readMaterialsIntent(raw:string|null):MaterialsIntent|null {
 if(!raw||new TextEncoder().encode(raw).length>8192)return null;
 try{const value=materialsIntentSchema.safeParse(JSON.parse(raw));return value.success?value.data:null}catch{return null}
}
export function storeMaterialsIntent(intent:MaterialsIntent){
 const exact=materialsIntentSchema.parse(intent),url=new URL(window.location.href);
 url.searchParams.set("materials_intent",JSON.stringify(exact));
 url.searchParams.set("agent_key",exact.key);url.searchParams.set("agent_actor",exact.userId);url.searchParams.set("agent_org",exact.organizationId);
 window.history.replaceState(null,"",url);
}
const materialsMutationSchema=z.discriminatedUnion("action",[
 z.strictObject({...mutationBinding,action:z.literal("resume"),input:materialsResumeSchema}),
 z.strictObject({...mutationBinding,action:z.literal("adopt"),input:materialsAdoptSchema}),
]);
export type MaterialsMutation=z.infer<typeof materialsMutationSchema>;
export function readMaterialsMutation(raw:string|null):MaterialsMutation|null {
 if(!raw||new TextEncoder().encode(raw).length>8192)return null;
 try{const value=materialsMutationSchema.safeParse(JSON.parse(raw));return value.success?value.data:null}catch{return null}
}
export function storeMaterialsMutation(value:MaterialsMutation|null){
 const url=new URL(window.location.href);
 if(value)url.searchParams.set("materials_mutation",JSON.stringify(materialsMutationSchema.parse(value)));else url.searchParams.delete("materials_mutation");
 window.history.replaceState(null,"",url);
}
