import {suggestedExpansion} from "./gallery-expansion";
import {z} from "zod";
import {mediaHashSchema as sha, mediaImageSchema} from "./product-collection";
import {descriptionReferences} from "./product-description";
const str=z.string();
const fields=z.record(str,str);
const ids=z.array(str).max(40);
const image=mediaImageSchema.shape;
export const ownIntakeImage=z.strictObject({hash:image.hash,bytes:image.bytes,url:image.url});
const row=z.strictObject({id:str,attributes:fields,sku:str,currency:str,price:str,stock:str,images:ids,packaging:fields.optional()});
const form=z.strictObject({
 title:str,brand:str,description:str,descriptionFormat:z.literal("html-v1").optional(),
 mode:z.enum(["single","multiple"]),single:row,rows:z.array(row).max(256),images:ids,commonImages:ids,
 specs:z.array(z.strictObject({id:str,name:str,values:str})),generated:str,
 attributes:z.array(z.strictObject({id:str,name:str,value:str})),removed:z.array(str),
 bulk:z.strictObject({prefix:str,currency:str,price:str,stock:str}),
});
const input=z.strictObject({notes:str,goal:str,style:str,answers:str,photos:z.array(ownIntakeImage).max(40)});
const privateImage=z.strictObject({sha256:sha,mime:str,bytes:z.int().positive(),w:z.int().positive(),h:z.int().positive()});
export const draftCopy=z.strictObject({
 input,form,references:z.strictObject({key:z.uuid().optional(),images:z.array(privateImage).max(4).optional()}),
}).refine(({form:f,input})=>{
 const pool=new Set(input.photos.map(photo=>photo.url));
 if(pool.size!==f.images.length||new Set(f.images).size!==pool.size)return false;
 const refs=f.descriptionFormat?descriptionReferences(f.description,f.descriptionFormat):[];
 return !!refs&&[...f.images,...f.commonImages,...f.single.images,...f.rows.flatMap(v=>v.images),...refs].every(url=>pool.has(url));
});
const evidence={sources:z.array(sha).optional(),quote:str.optional()};
const suggestion=z.strictObject({value:str,...evidence});
const variant=z.strictObject({attributes:fields,sku:str.optional(),...evidence,
 priceSuggestion:z.strictObject({amount:z.number().nonnegative(),currency:str.optional(),evidence:str}).optional(),
 stockSuggestion:z.strictObject({quantity:z.int().nonnegative(),evidence:str}).optional(),
});
const result=z.strictObject({
 expansion:suggestedExpansion.optional(),
 gallery:z.record(z.string(),z.strictObject({decision:z.enum(["covered","recommend","unnecessary","unsure","photograph"]),id:sha,value:str})).optional(),
 sceneReview:z.strictObject({decision:z.enum(["covered","unnecessary","unsure","photograph"]),id:sha,value:str}).optional(),
 scene:z.strictObject({value:str,id:sha}).optional(),title:suggestion.optional(),brand:suggestion.optional(),description:suggestion.optional(),
 attributes:z.record(str,suggestion).optional(),variants:z.array(variant).max(256).optional(),
 photos:z.array(z.strictObject({id:sha,use:z.enum(["common","variant","skip"]),variant:z.int().positive().optional(),reason:str})),
 questions:z.array(suggestion).optional(),gaps:z.array(suggestion).optional(),
});
export const proposalProtocol="own-product-intake-proposal-v2";
export const draftView=z.strictObject({
 canRetryOnce:z.boolean().optional(),retried:z.boolean().optional(),
 canReanalyze:z.boolean().optional(),reanalyzed:z.boolean().optional(),reason:z.string().optional(),
 outcome:z.enum(["invalid","not_sent"]).optional(),photosPending:z.boolean().optional(),available:z.boolean().optional(),canAnalyze:z.boolean().optional(),referencesPending:z.boolean().optional(),revision:z.int().nonnegative(),copy:draftCopy.optional(),request:z.uuid().optional(),lastAction:z.uuid().optional(),
 proposal:z.strictObject({run:str,invocation:str,digest:sha,result}).optional(),adopted:z.array(str).optional(),
});
export const proposalAction=z.strictObject({retryOnce:z.literal(true).optional(),protocol:z.literal(proposalProtocol).optional(),previous:z.uuid().optional(),kind:z.enum(["claim","edit","reference","adopt"]),expected:z.int().nonnegative(),input:input.optional(),form:form.optional(),
 files:z.array(z.base64()).min(1).max(4).optional(),removeReferences:z.literal(true).optional(),
 select:z.strictObject({digest:sha,fields:z.array(str).min(1)}).optional(),
});
export type DraftCopy=z.infer<typeof draftCopy>;
export type DraftView=z.infer<typeof draftView>;
export type Proposal=z.infer<typeof result>;
