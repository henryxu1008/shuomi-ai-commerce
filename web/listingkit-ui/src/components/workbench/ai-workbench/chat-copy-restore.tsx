"use client";

import {createContext,useContext,useEffect,useRef,useState,type ReactNode} from "react";
import {z} from "zod";
import {useWorkbenchContext} from "@/components/providers/workbench-context-provider";
import {Button} from "@/components/ui/button";
import {AIWorkbenchError,requestAIWorkbench,type AIScope} from "@/lib/api/ai-workbench";
import {allowsCopyTargets,copyTargetsLabel,sameCopyTargets,type CopySources,type CopyTargets} from "@/lib/contracts/content-selection";
import {restoreCopyBody} from "@/lib/contracts/ai-workbench";
import {productTitleIDSchema,type ProductContentProposal} from "@/lib/api/product-title-review";
import {ProposalSession} from "../task-center/review-session";
import {sameVersion,type RevisionSource} from "./chat-copy-versions";
import type {ChatReviewAnchor} from "./chat-proposal-review";
import styles from "./chat-page.module.css";

const intentSchema=z.strictObject({
  key:productTitleIDSchema,task:productTitleIDSchema,body:restoreCopyBody,child:productTitleIDSchema.optional()
});
type Intent=z.infer<typeof intentSchema>;
type RestoreCopy=(source:RevisionSource,proposal:ProductContentProposal,targets:CopyTargets,sources?:CopySources)=>void;

function linkedSources(body:Intent["body"],root:ChatReviewAnchor,anchors:Map<string,ChatReviewAnchor[]>){
  if(!root.summary||!("versionChange" in root.summary)||!root.summary.versionChange)return false;
  let before=root.summary.versionChange.before;
  for(const ref of [...(body.history??[]),...(body.generated?[body.generated]:[])]){
    const links=anchors.get(ref.assistantMessageId);
    const anchor=links?.length===1?links[0]:undefined;
    const summary=anchor?.summary;
    if(!anchor||anchor.reviewId!==ref.reviewId||anchor.taskId!==ref.taskId||!summary||
      summary.parameters.targetLanguage!==root.summary.parameters.targetLanguage)return false;
    if(ref===body.generated)return !!summary.sellingPointPosition&&summary.sellingPointPosition===ref.targets?.positions?.[0];
    const change="versionChange" in summary?summary.versionChange:undefined;
    if(!change||!sameVersion(change.after,before)||change.before.catalogVersion!==ref.baseVersion||
      change.before.publicationId!==ref.basePublicationId)return false;
    before=change.before;
  }
  return true;
}

const RestoreContext=createContext<RestoreCopy|undefined>(undefined);
export const useRestoreCopy=()=>useContext(RestoreContext);
const noop=()=>{};

// Reloads only read a saved ID. A missing reply is never retried in an effect.
function savedIntent(key:string){
  try{
    const raw=sessionStorage.getItem(key);
    if(raw===null)return;
    return intentSchema.parse(JSON.parse(raw));
  }catch{return null}
}

export function CopyRestoreSlot({scope,conversation,messageId,hint,anchors,locked,onLocked,refresh,children,fresh,historyReadAt,archived}:{
  scope:AIScope;conversation:string;messageId:string;hint:string;anchors:Map<string,ChatReviewAnchor[]>;
  locked:boolean;onLocked:(value:boolean)=>void;refresh:()=>void;children:ReactNode;fresh:boolean;historyReadAt:number;archived:boolean;
}){
  const member=useWorkbenchContext();
  const storage="chat:restore-copy:"+JSON.stringify([scope.organizationId,scope.userId,member.effectiveMemberId,conversation,messageId,hint]);
  const [intent,setIntent]=useState(()=>savedIntent(storage));
  const [busy,setBusy]=useState<"submit"|"check">();
  const [missing,setMissing]=useState<number>();
  const [error,setError]=useState("");
  const writing=useRef(false);
  const live=useRef(true);
  useEffect(()=>{live.current=true;return ()=>{live.current=false}},[]);
  const allowed=member.permissions.includes("workbench.agent.use")&&member.permissions.includes("workbench.chat.use")&&
    (member.permissions.includes("local_agent.write")||member.permissions.includes("listingkit.admin.write"));

  const retryable=!archived && missing===historyReadAt;
  async function submit(request:Intent,check=false){
    if(!fresh||locked||!allowed||writing.current||request.child||(!check&&(archived||intent&&!retryable)))return;
    const encoded=JSON.stringify(request);
    const matches=()=>JSON.stringify(savedIntent(storage))===encoded;
    setMissing(undefined);
    if(intent?!matches():savedIntent(storage)!==undefined){
      setError("原送审记录已变化，请重新打开会话核对。");return;
    }
    if(!intent){
      try{
        sessionStorage.setItem(storage,encoded);
        if(!matches())throw new Error("storage unavailable");
      }catch{
        setError("无法保存本次送审记录，请允许浏览器保存会话后再试。");return;
      }
    }
    setIntent(request);writing.current=true;setBusy(check?"check":"submit");onLocked(true);setError("");
    try{
      const {reviewId}=await requestAIWorkbench({route:check?"task-restore-copy-receipt":"task-restore-copy",
        path:"tasks/"+request.task+(check?"/restore-copy-receipt":"/restore-copy"),method:"POST",scope,key:request.key,body:request.body});
      if(!matches()){
        if(live.current)setError("原送审记录已变化，请重新打开会话核对。");
        return;
      }
      if(check&&reviewId===null){
        if(live.current)setMissing(historyReadAt);
        return;
      }
      if(!reviewId||reviewId===request.body.reviewId||!productTitleIDSchema.safeParse(reviewId).success)throw new AIWorkbenchError("OUTCOME_UNKNOWN");
      const saved={...request,child:reviewId};
      try{sessionStorage.setItem(storage,JSON.stringify(saved))}catch{/* the same key can recover the new ID */}
      if(live.current)setIntent(saved);
    }catch(e){
      if(!live.current)return;
      if(e instanceof AIWorkbenchError&&["PROPOSAL_STALE","INVALID_REQUEST","IDEMPOTENCY_CONFLICT","FORBIDDEN","PERMISSION_DENIED","NOT_FOUND"].includes(e.code)){
        // A rejected first request has no receipt. A previously unknown request
        // must keep its key even if a later permission check fails.
        if(!intent&&matches()){
          try{sessionStorage.removeItem(storage);setIntent(undefined)}catch{/* retain the key */}
        }
        setError(e.code==="FORBIDDEN"||e.code==="PERMISSION_DENIED"?"当前没有送审权限，请重新核对权限。":"无法恢复所选内容。请刷新后核对商品版本、原文和是否有重复卖点。");
      }else if(check)setError("暂时无法核实原送审，已保留原请求，请稍后重新查询。");
    }finally{
      writing.current=false;
      if(live.current){setBusy(undefined);onLocked(false)}
    }
  }

  const start:RestoreCopy=(source,proposal,selected,sources)=>{
    const {anchor,change}=source;
    if(!change||!allowsCopyTargets(hint,selected)||!anchor.reviewId||anchor.reviewId!==proposal.proposal_id)return;
    const request=intentSchema.safeParse({key:crypto.randomUUID(),task:anchor.taskId,
      body:{conversationId:conversation,assistantMessageId:anchor.messageId,reviewId:anchor.reviewId,
        revision:proposal.revision,productVersion:change.after.catalogVersion,publicationId:change.after.publicationId,targets:selected,...sources}});
    if(request.success)void submit(request.data);
  };
  if(intent===undefined)return <RestoreContext.Provider value={allowed&&!locked&&fresh&&!archived?start:undefined}>{children}{error&&<p role="alert">{error}</p>}</RestoreContext.Provider>;
  if(!intent)return <p role="status">无法核对原送审记录，请从待审核列表核实。</p>;
  const {task,body,child}=intent;
  const {targets}=body;
  const onlyPoint=!targets.title&&!targets.description&&targets.positions?.length===1;
  const links=anchors.get(body.assistantMessageId);
  const anchor=links?.length===1?links[0]:undefined;
  const proof=anchor?.summary&&"versionChange" in anchor.summary?anchor.summary.versionChange:undefined;
  const verified=fresh&&anchor?.taskId===task&&anchor.reviewId===body.reviewId&&conversation===body.conversationId&&
    allowsCopyTargets(hint,targets)&&proof?.after.catalogVersion===body.productVersion&&proof.after.publicationId===body.publicationId&&linkedSources(body,anchor,anchors);
  const combined=!!(body.history||body.generated);

  return <section className={styles.messageReview} aria-label={combined?"组合文案建议":onlyPoint?"恢复卖点建议":"恢复文案建议"}>
    <h3 className="mb-2 font-semibold">{combined?"组合":"恢复"}{copyTargetsLabel(targets)}</h3>
    {verified&&combined&&proof&&<p className="text-xs text-muted-foreground">本次组合基于版本 {proof.after.catalogVersion}，上版为版本 {proof.before.catalogVersion}。</p>}
    {!verified&&<p role="status">正在核对会话权限。请确认原消息已加载后再继续。</p>}
    {child?<ProposalSession proposalId={child} organizationId={scope.organizationId} userId={scope.userId}
      roles={member.roles} permissions={member.permissions} scope={JSON.stringify([storage,historyReadAt])} suspended={!verified} interactionLocked={locked||!verified}
      onLocked={onLocked} onChanged={p=>{if(p.state==="applied")refresh()}} onDenied={noop}
      acceptsProposal={p=>{
        if(p.policy!=="product-content-review-v1"||p.proposal_id!==child||p.owner!==scope.userId)return false;
        const src=p.restored_from;
        return !!src&&src.task_id===task&&src.conversation_id===conversation&&src.assistant_message_id===body.assistantMessageId&&
          src.proposal_id===body.reviewId&&src.revision===body.revision&&src.product_version===body.productVersion&&
          src.publication_id===body.publicationId&&sameCopyTargets(src.targets,targets)&&
          JSON.stringify([src.history,src.generated])===JSON.stringify([body.history,body.generated]);
      }}/>:
      !verified?null:busy?<p role="status">{busy==="check"?"正在查询原送审回执，不会提交新建议。":"正在提交新的审核建议，商品尚未变更。"}</p>:
      <>
        {error&&<p role="alert">{error}</p>}
        <p role="status">{missing===historyReadAt?"暂未查到原送审回执，仍可能已受理。":"送审结果待核实。"}核实只查询原回执。</p>
        <Button variant="outline" type="button" disabled={locked||!allowed} onClick={()=>void submit(intent,true)}>核实本次送审</Button>
        {retryable&&allowed&&<>
          <p>重试会按原编号和原选择再次送审，若此前未受理，将新建待审核建议。商品不会自动变更。</p>
          <Button type="button" disabled={locked} onClick={()=>void submit(intent)}>重试原送审</Button>
        </>}
      </>}
  </section>;
}
