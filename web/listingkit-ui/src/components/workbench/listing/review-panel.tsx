"use client";
import {useEffect,useRef,useState} from "react";
import {useWorkbenchContext} from "@/components/providers/workbench-context-provider";
import {reviewDraftIdentity,reviewDraftRevoked,reviewReadProblem,sameReviewVersion,useReviewDraft} from "../task-center/review-draft";
import {canRepeatReviewAction} from "../task-center/content-review-presentation";
import {Button} from "@/components/ui/button";
import {fetchProductTitleProposal,readProductReviewReceipt} from "@/lib/api/product-title-review-client";
import type {ProductTitleProposal} from "@/lib/api/product-title-review";
import {SupplyAPIError} from "@/lib/api/supply-error";
import {readSupplyRecord,type SupplyScope} from "@/lib/api/supply-chain";
import type {SupplyOperationItem,SupplyTarget} from "@/lib/contracts/supply-chain";
import {TitleReviewControls,TitleReviewDetail} from "../task-center/title-review-detail";
import type {ListingCommandState} from "./use-listing-command";
import {validateListingTitleReview} from "./title-review-binding";
function lostAccess(cause:unknown) {
 return reviewDraftRevoked(cause)||cause instanceof SupplyAPIError&&(cause.status===403||cause.status===404);
}
function readProblem(cause:unknown) {
 const status=cause instanceof SupplyAPIError?cause.status:undefined;
 const reason=status===504?"商品资料请求超时。":status===503?"商品资料服务暂不可用。":reviewReadProblem(cause);
 return {message:reason+"无法核对原商品与审核提案，请刷新原提案。",denied:lostAccess(cause)};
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

type ListingReviewProps = {scope:SupplyScope;storeId:string;item:SupplyOperationItem;command:ListingCommandState&{recoveryAllowed?:boolean};saved:number;permissions:readonly string[];roles:readonly string[];onApplied:(p:ProductTitleProposal,r:SupplyTarget)=>void};
export function ListingReviewPanel(props: ListingReviewProps) {
 const {effectiveMemberId}=useWorkbenchContext();
 const {scope,roles,permissions,item}=props;
 const draftId=effectiveMemberId&&item.resultReference
   ?reviewDraftIdentity(scope.userId,scope.organizationId,effectiveMemberId,item.resultReference,roles,permissions):"";
 const identity=JSON.stringify([scope,draftId,props.storeId,item]);
 return <ScopedReview key={identity} draftId={draftId} {...props}/>;
}
function ScopedReview({scope,storeId,item,command,saved,permissions,roles,onApplied,draftId}:ListingReviewProps&{draftId:string}){
 const [proposal,setProposal]=useState<ProductTitleProposal>(),[record,setRecord]=useState<SupplyTarget>(),[error,setError]=useState<{message:string;denied?:boolean}>(),[refresh,setRefresh]=useState(0),[loaded,setLoaded]=useState("");
 const key=JSON.stringify([scope,item,storeId,saved,refresh]);
 const [recheck,setRecheck]=useState(false);
 const [notice,setNotice]=useState("");
 const [checking,setChecking]=useState(false);
 const [missing,setMissing]=useState<string>();
 const lookup=useRef<AbortController|null>(null);
 useEffect(()=>()=>lookup.current?.abort(),[key,command.pending]);
 const blocked=loaded!==key||!!error||recheck||command.busy||!!command.pending||!command.ready||!draftId;
 const editable=proposal&&canRepeatReviewAction(proposal,"edit",permissions,scope.userId);
 const revoked=!!error?.denied||recheck&&(command.error==="NOT_FOUND"||command.error==="PERMISSION_DENIED");
 const draft=useReviewDraft(draftId,!blocked&&editable?proposal:undefined,scope.userId,permissions,revoked);
 const ready=!blocked&&!checking&&!draft.blocked&&draft.ready;
 if(missing&&(blocked||!command.recoveryAllowed||!editable))setMissing(undefined);
 const {discard}=draft;
 useEffect(()=>{let live=true;const c=new AbortController();
  if(!item.recordId||!item.resultReference)return;
  void readPair(scope,item.recordId,item.resultReference,c.signal).then(([r,p])=>{validateListingTitleReview(p,r,item,scope.userId,storeId);if(live){setRecord(r);setProposal(p);setError(undefined);setLoaded(key)}}).catch(cause=>{if(live){setError(readProblem(cause));setLoaded(key)}});return()=>{live=false;c.abort()};
 },[scope,storeId,item,saved,refresh,key]);
 async function submit(route:"review-decision"|"review-apply",input:unknown,editing=false){
   if(!ready||!binding)return;
   const edit=editing?{sent:(listing:string)=>draft.markSent({listing}),rejected:draft.unsent}:undefined;
   const result=await command.execute(route,{...binding,input},undefined,undefined,edit);
   if(result)discard();
   else setRecheck(true);
 }
 async function verifyEdit(){
   if(blocked||!command.recoveryAllowed||lookup.current||!draft.listing||!item.recordId||!item.resultReference)return;
   const controller=new AbortController();
   const {signal}=controller;
   lookup.current=controller;
   setChecking(true);setNotice("");setMissing(undefined);
   try{
     const receipt=await readProductReviewReceipt({...scope,...draft.listing,proposalId:item.resultReference,signal});
     if(signal.aborted)return;
     const [r,p]=await readPair(scope,item.recordId,item.resultReference,signal);
     if(signal.aborted)return;
     validateListingTitleReview(p,r,item,scope.userId,storeId);
     if(!receipt.found){
       if(!proposal||!sameReviewVersion(proposal,p)||!canRepeatReviewAction(p,"edit",permissions,scope.userId)){
         setError({message:"提案修订已变化或编辑权限不可用，请刷新原提案。"});return;
       }
       setMissing(draft.listing.idempotencyKey);
       setNotice("暂未查到原回执，操作可能仍在处理。可稍后再查，或按原编号重新提交。");
       return;
     }
     if(BigInt(p.revision)<=BigInt(draft.listing.input.expected_revision)){
       setNotice("已查到原回执，提案修订尚未更新。请稍后核实。");return;
     }
     discard();setRecord(r);setProposal(p);setNotice("已核实原审核操作，请核对最新提案。");
   }catch(cause){
     if(!signal.aborted)setError(readProblem(cause));
   }finally{
     lookup.current=null;setChecking(false);
   }
 }
 const retryable=!blocked&&!checking&&command.recoveryAllowed&&editable&&draft.listing&&
   missing===draft.listing.idempotencyKey&&"title" in draft.listing.input?draft.listing:undefined;
 async function retryEdit(){
   if(!retryable||!binding)return;
   setMissing(undefined);setNotice("");
   const result=await command.execute("review-decision",{...binding,input:retryable.input},retryable.idempotencyKey);
   if(result)discard();else setRecheck(true);
 }
 const binding=proposal&&record?{proposalId:proposal.proposal_id,sourceId:item.sourceId,recordId:record.id,productKey:proposal.input.product_key,baseVersion:proposal.input.base_version}:undefined;
 return <div className="space-y-4">{!item.recordId||!item.resultReference?<p role="alert">原操作缺少审核绑定</p>:recheck?<p role="status">
   {command.error==="BROWSER_STORAGE_UNAVAILABLE"&&"浏览器无法保存或清除操作记录，请检查存储空间。"}
   请刷新原提案，重新核对当前权限和修订。{command.pending?"操作结果待核实，请关闭窗口后核实原操作。":""}</p>:loaded!==key?<p role="status">正在读取原审核提案</p>:error?<p role="alert">{error.message}</p>:!proposal?<p role="status">正在读取原审核提案</p>:<><TitleReviewDetail key={JSON.stringify([key,roles,permissions])} proposal={proposal} readCitations={async signal=>{
   if(!item.recordId||!item.resultReference)return;
   try {
     const [r,p]=await readPair(scope,item.recordId,item.resultReference,signal);
     if(signal.aborted)return;
     validateListingTitleReview(p,r,item,scope.userId,storeId);
     if(sameReviewVersion(proposal,p))return p.knowledge;
     setError({message:"提案修订已变化，请刷新原提案。"});
   } catch(cause) {
     if(signal.aborted)return;
     setError(readProblem(cause));
   }
 }}/>
 {!blocked&&draft.previous}
 {!blocked&&command.recoveryAllowed&&draft.listing&&<Button variant="outline" disabled={checking} onClick={()=>void verifyEdit()}>核实原刊登审核操作</Button>}
 {!blocked&&notice&&<p role="status">{notice}</p>}
 {retryable&&"title" in retryable.input&&<div className="space-y-2">
  <p className="whitespace-pre-wrap break-words">原编辑标题为 {retryable.input.title}</p>
  <Button onClick={()=>void retryEdit()}>重新提交原编辑</Button>
 </div>}
 {command.pending&&!command.busy&&<p role="status">操作结果待核实，请关闭窗口后核实原操作。</p>}
 {ready&&<TitleReviewControls copyDraft={draft.copyDraft} key={`${proposal.proposal_id}:${proposal.revision}:${proposal.state}`} proposal={proposal} roles={roles} permissions={permissions} userId={scope.userId} pending={blocked} decide={(action,title)=>void submit("review-decision",{action,expected_revision:proposal.revision,...action==="edit"?{title}:{}},action==="edit")}
   apply={()=>void submit("review-apply",{expected_revision:proposal.revision})}/>}
 {proposal.state==="applied"&&record?<Button disabled={!ready} onClick={()=>onApplied(proposal,record)}>使用已应用标题，重新补全平台资料</Button>:null}</>}<Button variant="outline" disabled={command.busy||checking} onClick={()=>{setNotice("");setMissing(undefined);setRecheck(false);setRefresh(n=>n+1)}}>刷新原提案</Button></div>;
}
