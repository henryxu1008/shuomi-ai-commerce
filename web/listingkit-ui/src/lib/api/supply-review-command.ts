import { z } from "zod";
import { collectionID } from "../contracts/product-collection";
import { productTitleApplySchema,productTitleDecisionSchema,productTitleOrganizationSchema,type ProductTitleProposal } from "./product-title-review";
import { applyProductTitleProposal,decideProductTitleProposal,fetchProductTitleProposal,readProductReviewReceipt,ProductTitleReviewError } from "./product-title-review-client";
import type { SupplyIntent } from "./supply-chain";
import { SupplyAPIError } from "./supply-error";

const version=z.string().regex(/^[1-9][0-9]{0,18}$/).refine(v=>BigInt(v)<=BigInt("9223372036854775807"));
const binding={proposalId:collectionID,sourceId:collectionID,recordId:collectionID,productKey:productTitleOrganizationSchema,baseVersion:version};
export const supplyReviewDecisionCommandSchema=z.object({...binding,input:productTitleDecisionSchema}).strict();
export const supplyReviewApplyCommandSchema=z.object({...binding,input:productTitleApplySchema}).strict();
function reviewInput(intent:SupplyIntent,signal?:AbortSignal){
 const schema=intent.route==="review-decision"?supplyReviewDecisionCommandSchema:supplyReviewApplyCommandSchema;
 const input=schema.parse(intent.command);
 const request={organizationId:intent.organizationId,userId:intent.userId,proposalId:input.proposalId,idempotencyKey:collectionID.parse(intent.key),signal};
 return {input,request};
}
function sameReview(p:ProductTitleProposal,input:z.infer<typeof supplyReviewDecisionCommandSchema>|z.infer<typeof supplyReviewApplyCommandSchema>,user:string){
 return p.proposal_id===input.proposalId&&p.owner===user&&p.input.product_key===input.productKey&&p.input.base_version===input.baseVersion;
}

// An original receipt establishes a previous decision. Only current authorized
// proposal details can tell the caller whether that request still applies.
export async function readSupplyReview(intent:SupplyIntent,signal?:AbortSignal){
 const {input,request}=reviewInput(intent,signal);
 try{
  const {found}=await readProductReviewReceipt({...request,input:input.input});
  const proposal=await fetchProductTitleProposal({organizationId:intent.organizationId,userId:intent.userId,proposalId:input.proposalId,signal});
  const revision=BigInt(proposal.revision),expected=BigInt(input.input.expected_revision);
  if(!sameReview(proposal,input,intent.userId)||revision<expected||
     found&&(intent.route==="review-decision"?revision===expected:proposal.state!=="applied"))
   throw new SupplyAPIError("OUTCOME_UNKNOWN",503);
  return {found,proposal};
 }catch(e){
  if(e instanceof ProductTitleReviewError&&[401,403].includes(e.status))
   throw new SupplyAPIError(e.status===401?"AUTHENTICATION_REQUIRED":"PERMISSION_DENIED",e.status);
  // An unavailable receipt or detail (including HTTP 404) never grants retry.
  throw new SupplyAPIError("OUTCOME_UNKNOWN",503);
 }
}
export async function supplyReviewCommand(intent:SupplyIntent,signal?:AbortSignal){
 const {input,request}=reviewInput(intent,signal);
 try{
  const p=intent.route==="review-decision"?await decideProductTitleProposal({...request,input:productTitleDecisionSchema.parse(input.input)}):await applyProductTitleProposal({...request,input:productTitleApplySchema.parse(input.input)});
  let valid=sameReview(p,input,intent.userId);
  if(intent.route==="review-decision"){
   const decision=productTitleDecisionSchema.parse(input.input);
   valid=valid&&BigInt(p.revision)===BigInt(decision.expected_revision)+BigInt(1)&&p.state===(decision.action==="accept"?"accepted":decision.action==="reject"?"rejected":"pending")&&(decision.action!=="edit"||("content" in decision? p.policy==="product-content-review-v1"&&JSON.stringify(p.content.after)===JSON.stringify(decision.content):p.policy==="title-review-v1"&&p.after===decision.title));
  }else valid=valid&&p.state==="applied"&&p.revision===input.input.expected_revision&&p.apply_receipt?.revision===input.input.expected_revision&&BigInt(p.apply_receipt.product_version)===BigInt(input.baseVersion)+BigInt(1);
  if(!valid)throw new SupplyAPIError("OUTCOME_UNKNOWN",503);
  return p;
 }catch(e){
  if(e instanceof SupplyAPIError)throw e;
  if(e instanceof ProductTitleReviewError){
   if(e.outcome==="unknown")throw new SupplyAPIError("OUTCOME_UNKNOWN",e.status);
   if(e.status===409&&["IDENTITY_CONTEXT_CHANGED","ORGANIZATION_CONTEXT_CHANGED","ORGANIZATION_SELECTION_REQUIRED"].includes(e.code)){
    throw new SupplyAPIError(e.code,e.status);
   }
   const codes:Record<number,string>={401:"AUTHENTICATION_REQUIRED",403:"PERMISSION_DENIED",404:"NOT_FOUND",409:"REVISION_CONFLICT",504:"DEADLINE_EXCEEDED"};
   throw new SupplyAPIError(codes[e.status]??(e.status>=500?"DEPENDENCY_UNAVAILABLE":"INVALID_REQUEST"),e.status);
  }
  throw new SupplyAPIError("OUTCOME_UNKNOWN",503);
 }
}
