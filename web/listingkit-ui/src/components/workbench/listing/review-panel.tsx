"use client";
import {useEffect,useState} from "react";
import {useWorkbenchContext} from "@/components/providers/workbench-context-provider";
import {inaccessible,reviewReadProblem,sameReviewVersion,useReviewDraft} from "../task-center/review-draft";
import {Button} from "@/components/ui/button";
import {fetchProductTitleProposal} from "@/lib/api/product-title-review-client";
import type {ProductTitleProposal} from "@/lib/api/product-title-review";
import {supplyAccessChanged,SupplyAPIError} from "@/lib/api/supply-error";
import {readSupplyRecord,type SupplyScope} from "@/lib/api/supply-chain";
import type {SupplyOperationItem,SupplyTarget} from "@/lib/contracts/supply-chain";
import {TitleReviewControls,TitleReviewDetail} from "../task-center/title-review-detail";
import type {ListingCommandState} from "./use-listing-command";
import {validateListingTitleReview} from "./title-review-binding";
const accessCodes = ["NOT_FOUND","AUTHENTICATION_REQUIRED","PERMISSION_DENIED","IDENTITY_CONTEXT_CHANGED",
 "ORGANIZATION_CONTEXT_CHANGED","ORGANIZATION_SELECTION_REQUIRED","ORGANIZATION_ACCESS_REVOKED",
 "ORGANIZATION_ACCESS_DENIED","ORGANIZATION_SUSPENDED"];
function lostAccess(cause:unknown) {
 return inaccessible(cause)||supplyAccessChanged(cause)||cause instanceof SupplyAPIError&&
   (cause.status===404||accessCodes.includes(cause.code));
}
function readProblem(cause:unknown) {
 const status=cause instanceof SupplyAPIError?cause.status:undefined;
 const reason=status===504?"商品资料请求超时。":status===503?"商品资料服务暂不可用。":reviewReadProblem(cause);
 return reason+"无法核对原商品与审核提案，请刷新原提案。";
}

async function readPair(scope:SupplyScope,recordId:string,proposalId:string,signal:AbortSignal) {
 const [record,review]=await Promise.allSettled([
   readSupplyRecord(scope,recordId,signal),
   fetchProductTitleProposal({...scope,proposalId,signal}),
 ]);
 // A faster outage cannot mask lost access on either side of this binding.
 if(review.status==="rejected"&&lostAccess(review.reason))throw review.reason;
 if(record.status==="rejected")throw record.reason;
 if(review.status==="rejected")throw review.reason;
 return [record.value,review.value] as const;
}

type ListingReviewProps = {scope:SupplyScope;storeId:string;item:SupplyOperationItem;command:ListingCommandState;saved:number;permissions:readonly string[];roles:readonly string[];onApplied:(p:ProductTitleProposal,r:SupplyTarget)=>void};
export function ListingReviewPanel(props: ListingReviewProps) {
 const {effectiveMemberId}=useWorkbenchContext();
 const identity=JSON.stringify([props.scope,effectiveMemberId,props.roles,props.permissions,props.storeId,props.item]);
 return <ScopedReview key={identity} {...props}/>;
}
function ScopedReview({scope,storeId,item,command,saved,permissions,roles,onApplied}:ListingReviewProps){
 const [proposal,setProposal]=useState<ProductTitleProposal>(),[record,setRecord]=useState<SupplyTarget>(),[error,setError]=useState<string>(),[refresh,setRefresh]=useState(0),[loaded,setLoaded]=useState("");
 const key=JSON.stringify([scope,item,storeId,saved,refresh]);
 const [recheck,setRecheck]=useState(false);
 const revoked=recheck&&accessCodes.includes(command.error??"");
 const draft=useReviewDraft("listing",loaded===key&&!error&&!recheck?proposal:undefined,scope.userId,permissions,revoked);
 const {discard}=draft;
 useEffect(()=>{let live=true;const c=new AbortController();
  if(!item.recordId||!item.resultReference)return;
  void readPair(scope,item.recordId,item.resultReference,c.signal).then(([r,p])=>{validateListingTitleReview(p,r,item,scope.userId,storeId);if(live){setRecord(r);setProposal(p);setError(undefined);setLoaded(key)}}).catch(cause=>{if(live){if(lostAccess(cause))discard();setError(readProblem(cause));setLoaded(key)}});return()=>{live=false;c.abort()};
 },[scope,storeId,item,saved,refresh,key,discard]);
 const blocked=loaded!==key||command.busy||!!command.pending||!command.ready;
 async function submit(route:"review-decision"|"review-apply",input:unknown){
   if(blocked||recheck||!binding)return;
   const result=await command.execute(route,{...binding,input});
   if(result)discard();
   else setRecheck(true);
 }
 const binding=proposal&&record?{proposalId:proposal.proposal_id,sourceId:item.sourceId,recordId:record.id,productKey:proposal.input.product_key,baseVersion:proposal.input.base_version}:undefined;
 return <div className="space-y-4">{!item.recordId||!item.resultReference?<p role="alert">原操作缺少审核绑定</p>:recheck?<p role="status">请刷新原提案，重新核对当前权限和修订。{command.pending?"操作结果待核实，请关闭窗口后核实原操作。":""}</p>:loaded!==key?<p role="status">正在读取原审核提案</p>:error?<p role="alert">{error}</p>:!proposal?<p role="status">正在读取原审核提案</p>:<><TitleReviewDetail key={JSON.stringify([key,roles,permissions])} proposal={proposal} readCitations={async signal=>{
   if(!item.recordId||!item.resultReference)return;
   try {
     const [r,p]=await readPair(scope,item.recordId,item.resultReference,signal);
     if(signal.aborted)return;
     validateListingTitleReview(p,r,item,scope.userId,storeId);
     if(sameReviewVersion(proposal,p))return p.knowledge;
     setError("提案修订已变化，请刷新原提案。");
   } catch(cause) {
     if(signal.aborted)return;
     if(lostAccess(cause))discard();
     setError(readProblem(cause));
   }
 }}/>{draft.previous}<TitleReviewControls copyDraft={draft.copyDraft} key={`${proposal.proposal_id}:${proposal.revision}:${proposal.state}`} proposal={proposal} roles={roles} permissions={permissions} userId={scope.userId} pending={blocked} decide={(action,title)=>void submit("review-decision",{action,expected_revision:proposal.revision,...action==="edit"?{title}:{}})}
   apply={()=>void submit("review-apply",{expected_revision:proposal.revision})}/>{proposal.state==="applied"&&record?<Button disabled={blocked} onClick={()=>onApplied(proposal,record)}>使用已应用标题，重新补全平台资料</Button>:null}</>}<Button variant="outline" disabled={command.busy} onClick={()=>{setRecheck(false);setRefresh(n=>n+1)}}>刷新原提案</Button></div>;
}
