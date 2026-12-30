"use client";
import {useEffect,useState} from "react";
import {useWorkbenchContext} from "@/components/providers/workbench-context-provider";
import {inaccessible,useReviewDraft} from "../task-center/review-draft";
import {Button} from "@/components/ui/button";
import {fetchProductTitleProposal} from "@/lib/api/product-title-review-client";
import type {ProductTitleProposal} from "@/lib/api/product-title-review";
import {supplyAccessChanged,SupplyAPIError} from "@/lib/api/supply-error";
import {readSupplyRecord,type SupplyScope} from "@/lib/api/supply-chain";
import type {SupplyOperationItem,SupplyTarget} from "@/lib/contracts/supply-chain";
import {TitleReviewControls,TitleReviewDetail} from "../task-center/title-review-detail";
import type {ListingCommandState} from "./use-listing-command";
import {validateListingTitleReview} from "./title-review-binding";
type ListingReviewProps = {scope:SupplyScope;storeId:string;item:SupplyOperationItem;command:ListingCommandState;saved:number;permissions:readonly string[];roles:readonly string[];onApplied:(p:ProductTitleProposal,r:SupplyTarget)=>void};
export function ListingReviewPanel(props: ListingReviewProps) {
 const {effectiveMemberId}=useWorkbenchContext();
 const identity=JSON.stringify([props.scope,effectiveMemberId,props.roles,props.permissions,props.storeId,props.item]);
 return <ScopedReview key={identity} {...props}/>;
}
function ScopedReview({scope,storeId,item,command,saved,permissions,roles,onApplied}:ListingReviewProps){
 const [proposal,setProposal]=useState<ProductTitleProposal>(),[record,setRecord]=useState<SupplyTarget>(),[error,setError]=useState<string>(),[refresh,setRefresh]=useState(0),[loaded,setLoaded]=useState("");
 const key=JSON.stringify([scope,item,storeId,saved,refresh]);
 const draft=useReviewDraft("listing",loaded===key&&!error?proposal:undefined,scope.userId,permissions);
 const {discard}=draft;
 useEffect(()=>{let live=true;const c=new AbortController();
  if(!item.recordId||!item.resultReference)return;
  void Promise.all([readSupplyRecord(scope,item.recordId,c.signal),fetchProductTitleProposal({...scope,proposalId:item.resultReference,signal:c.signal})]).then(([r,p])=>{validateListingTitleReview(p,r,item,scope.userId,storeId);if(live){setRecord(r);setProposal(p);setError(undefined);setLoaded(key)}}).catch(cause=>{if(live){if(inaccessible(cause)||supplyAccessChanged(cause)||cause instanceof SupplyAPIError&&cause.status===404)discard();setError("无法核对原商品与审核提案，请刷新原操作。");setLoaded(key)}});return()=>{live=false;c.abort()};
 },[scope,storeId,item,saved,refresh,key,discard]);
 const blocked=loaded!==key||command.busy||!!command.pending||!command.ready;
 const binding=proposal&&record?{proposalId:proposal.proposal_id,sourceId:item.sourceId,recordId:record.id,productKey:proposal.input.product_key,baseVersion:proposal.input.base_version}:undefined;
 return <div className="space-y-4">{!item.recordId||!item.resultReference?<p role="alert">原操作缺少审核绑定</p>:loaded!==key?<p role="status">正在读取原审核提案</p>:error?<p role="alert">{error}</p>:!proposal?<p role="status">正在读取原审核提案</p>:<><TitleReviewDetail key={JSON.stringify([key,roles,permissions])} proposal={proposal} readCitations={async signal=>{
   if(!item.recordId||!item.resultReference)return;
   const [r,p]=await Promise.all([readSupplyRecord(scope,item.recordId,signal),fetchProductTitleProposal({...scope,proposalId:item.resultReference,signal})]);
   validateListingTitleReview(p,r,item,scope.userId,storeId);
   return p.revision===proposal.revision?p.knowledge:undefined;
 }}/>{draft.previous}<TitleReviewControls copyDraft={draft.copyDraft} key={`${proposal.proposal_id}:${proposal.revision}:${proposal.state}`} proposal={proposal} roles={roles} permissions={permissions} userId={scope.userId} pending={blocked} decide={async (action,title)=>{
   const result=await command.execute("review-decision",{...binding,input:{action,expected_revision:proposal.revision,...action==="edit"?{title}:{}}});
   if(result)discard();
 }} apply={()=>command.execute("review-apply",{...binding,input:{expected_revision:proposal.revision}})}/>{proposal.state==="applied"&&record?<Button disabled={blocked} onClick={()=>onApplied(proposal,record)}>使用已应用标题，重新补全平台资料</Button>:null}</>}<Button variant="outline" disabled={command.busy} onClick={()=>setRefresh(n=>n+1)}>刷新原提案</Button></div>;
}
