"use client";

import {createContext,useContext,useEffect,useRef,useState,type ReactNode} from "react";
import {z} from "zod";
import {useWorkbenchContext} from "@/components/providers/workbench-context-provider";
import {Button} from "@/components/ui/button";
import {AIWorkbenchError,requestAIWorkbench,type AIScope} from "@/lib/api/ai-workbench";
import {restorePointBody} from "@/lib/contracts/ai-workbench";
import {productTitleIDSchema,type ProductContentProposal} from "@/lib/api/product-title-review";
import {ProposalSession} from "../task-center/review-session";
import type {RevisionSource} from "./chat-copy-versions";
import type {ChatReviewAnchor} from "./chat-proposal-review";
import styles from "./chat-page.module.css";

const intentSchema=z.strictObject({
  key:productTitleIDSchema,task:productTitleIDSchema,body:restorePointBody,child:productTitleIDSchema.optional()
});
type Intent=z.infer<typeof intentSchema>;
type RestorePoint=(source:RevisionSource,proposal:ProductContentProposal,position:number)=>void;

const RestoreContext=createContext<RestorePoint|undefined>(undefined);
export const useRestorePoint=()=>useContext(RestoreContext);
const noop=()=>{};

// Reloads only read a saved ID. A missing reply is never retried in an effect.
function savedIntent(key:string){
  try{
    const raw=sessionStorage.getItem(key);
    if(raw===null)return;
    return intentSchema.parse(JSON.parse(raw));
  }catch{return null}
}

export function PointRestoreSlot({scope,conversation,messageId,position,anchors,locked,onLocked,refresh,children,fresh,historyReadAt,archived}:{
  scope:AIScope;conversation:string;messageId:string;position:number;anchors:Map<string,ChatReviewAnchor[]>;
  locked:boolean;onLocked:(value:boolean)=>void;refresh:()=>void;children:ReactNode;fresh:boolean;historyReadAt:number;archived:boolean;
}){
  const member=useWorkbenchContext();
  const storage="chat:restore-point:"+JSON.stringify([scope.organizationId,scope.userId,member.effectiveMemberId,conversation,messageId]);
  const [intent,setIntent]=useState(()=>savedIntent(storage));
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState("");
  const writing=useRef(false);
  const live=useRef(true);
  useEffect(()=>{live.current=true;return ()=>{live.current=false}},[]);
  const allowed=member.permissions.includes("workbench.agent.use")&&member.permissions.includes("workbench.chat.use")&&
    (member.permissions.includes("local_agent.write")||member.permissions.includes("listingkit.admin.write"));

  async function submit(request:Intent){
    if(!fresh||locked||!allowed||writing.current||request.child)return;
    try{sessionStorage.setItem(storage,JSON.stringify(request))}catch{
      setError("无法保存本次送审记录，请允许浏览器保存会话后再试。");return;
    }
    setIntent(request);writing.current=true;setBusy(true);onLocked(true);setError("");
    try{
      const {reviewId}=await requestAIWorkbench({route:"task-restore-point",path:"tasks/"+request.task+"/restore-point",
        method:"POST",scope,key:request.key,body:request.body});
      if(reviewId===request.body.reviewId||!productTitleIDSchema.safeParse(reviewId).success)throw new AIWorkbenchError("OUTCOME_UNKNOWN");
      const saved={...request,child:reviewId};
      try{sessionStorage.setItem(storage,JSON.stringify(saved))}catch{/* the same key can recover the new ID */}
      if(live.current)setIntent(saved);
    }catch(e){
      if(!live.current)return;
      if(e instanceof AIWorkbenchError&&["PROPOSAL_STALE","INVALID_REQUEST","IDEMPOTENCY_CONFLICT","FORBIDDEN","PERMISSION_DENIED","NOT_FOUND"].includes(e.code)){
        // A rejected first request has no receipt. A previously unknown request
        // must keep its key even if a later permission check fails.
        if(!intent){
          try{sessionStorage.removeItem(storage);setIntent(undefined)}catch{/* retain the key */}
        }
        setError(e.code==="FORBIDDEN"||e.code==="PERMISSION_DENIED"?"当前没有送审权限，请重新核对权限。":"无法恢复这条卖点。请刷新后核对商品版本、原文和是否有重复卖点。");
      }
    }finally{
      writing.current=false;
      if(live.current){setBusy(false);onLocked(false)}
    }
  }

  const start:RestorePoint=(source,proposal,selected)=>{
    const {anchor,change}=source;
    if(!change||selected!==position||!anchor.reviewId||anchor.reviewId!==proposal.proposal_id)return;
    const request=intentSchema.safeParse({key:crypto.randomUUID(),task:anchor.taskId,
      body:{conversationId:conversation,assistantMessageId:anchor.messageId,reviewId:anchor.reviewId,
        revision:proposal.revision,productVersion:change.after.catalogVersion,publicationId:change.after.publicationId,position}});
    if(request.success)void submit(request.data);
  };
  if(intent===undefined)return <RestoreContext.Provider value={allowed&&!locked&&fresh&&!archived?start:undefined}>{children}{error&&<p role="alert">{error}</p>}</RestoreContext.Provider>;
  if(!intent)return <p role="status">无法核对原送审记录，请从待审核列表核实。</p>;
  const {task,body,child}=intent;
  const links=anchors.get(body.assistantMessageId);
  const anchor=links?.length===1?links[0]:undefined;
  const proof=anchor?.summary&&"versionChange" in anchor.summary?anchor.summary.versionChange:undefined;
  const verified=fresh&&anchor?.taskId===task&&anchor.reviewId===body.reviewId&&conversation===body.conversationId&&
    body.position===position&&proof?.after.catalogVersion===body.productVersion&&proof.after.publicationId===body.publicationId;

  return <section className={styles.messageReview} aria-label="恢复卖点建议">
    <h3 className="mb-2 font-semibold">恢复第 {position} 条卖点</h3>
    {!verified&&<p role="status">正在核对会话权限。请确认原消息已加载后再继续。</p>}
    {child?<ProposalSession proposalId={child} organizationId={scope.organizationId} userId={scope.userId}
      roles={member.roles} permissions={member.permissions} scope={JSON.stringify([storage,historyReadAt])} suspended={!verified} interactionLocked={locked||!verified}
      onLocked={onLocked} onChanged={p=>{if(p.state==="applied")refresh()}} onDenied={noop}
      acceptsProposal={p=>{
        if(p.policy!=="product-content-review-v1"||p.proposal_id!==child||p.owner!==scope.userId)return false;
        const src=p.restored_from;
        return !!src&&src.task_id===task&&src.conversation_id===conversation&&src.assistant_message_id===body.assistantMessageId&&
          src.proposal_id===body.reviewId&&src.revision===body.revision&&src.product_version===body.productVersion&&
          src.publication_id===body.publicationId&&src.position===position;
      }}/>:
      !verified?null:busy?<p role="status">正在提交新的审核建议，商品尚未变更。</p>:
      <>
        {error&&<p role="alert">{error}</p>}
        <p role="status">送审结果待核实。请核对原请求，避免重复提交。</p>
        <Button variant="outline" type="button" disabled={locked||!allowed} onClick={()=>void submit(intent)}>核实本次送审</Button>
      </>}
  </section>;
}
