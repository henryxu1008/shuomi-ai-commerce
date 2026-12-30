"use client";

import {useEffect,useRef,useState} from "react";
import {Button} from "@/components/ui/button";
import {Input} from "@/components/ui/input";
import {Select} from "@/components/ui/select";
import {useWorkbenchContext} from "@/components/providers/workbench-context-provider";
import {ProductAgentPanel,type StartIntent} from "./product-agent-panel";
import {readOwnContentSource} from "@/lib/api/product-agent";
import {contentAgentStartRequestSchema,ownContentStartRequestSchema,type OwnSourceSelection} from "@/lib/contracts/product-agent";
import type {ImageTextSelection,ImageSetRun} from "@/lib/contracts/product-image-set";
import type {ImageSetScope} from "@/lib/api/product-image-set";
import {useImageTextReview} from "./use-image-text-review";
import {type ProductTitleDecisionInput,type ContentValue} from "@/lib/api/product-title-review";
import {reviewDraftIdentity,useReviewDraft} from "../task-center/review-draft";
import {TitleReviewControls} from "../task-center/title-review-detail";
import {canRepeatReviewAction,ContentChanges,ContentComparison} from "../task-center/content-review-presentation";
import {isAcquisitionUUID} from "@/lib/contracts/product-acquisition";

export const imageTextLanguageNames:Record<string,string>={en:"英语",zh:"中文",es:"西班牙语",fr:"法语",de:"德语",ja:"日语"};
type Props={scope:ImageSetScope;source:ImageSetRun["plan"]["Source"];language:string;templateKey:string;taskIds:string[];taskLabels?:Record<string,string>;ownItemId?:string;initialMode?:"none"|"reviewed";disabled:boolean;onChange:(value:ImageTextSelection|null)=>void};
type Original={key:string;start:StartIntent};

const retryLabels={accept:"重试接受译文",reject:"重试拒绝译文",edit:"重试保存原编辑"};
const stateLabels={pending:"待审核",accepted:"已接受",rejected:"已拒绝",applied:"已应用到商品"};

function imageTextLines(values:ContentValue[]):string[]{
 const title=values.find(v=>v.field==="title")?.value;
 const points=values.find(v=>v.field==="selling_points")?.value;
 let list:unknown=[];try{if(points)list=JSON.parse(points)}catch{return []}
 return [...(title?[title]:[]),...(Array.isArray(list)&&typeof list[0]==="string"?[list[0]]:[])];
}

export function ImageTextCopy(props:Props){
 const {scope,source,language,templateKey}=props;
 const {permissions,effectiveMemberId,roles}=useWorkbenchContext();
 const storage=`image-text:${scope.userId}:${scope.organizationId}:${scope.kind}:${scope.contextId}:${source.EffectiveVersion}:${templateKey}:${language}`;
 return <ScopedCopy key={JSON.stringify([storage,source,effectiveMemberId,roles,permissions])} {...props} storage={storage}/>;
}

function ScopedCopy(props:Props&{storage:string}){
 const {scope,source,language,taskIds,ownItemId,disabled,onChange,storage}=props;
 const context=useWorkbenchContext();
 const review=useImageTextReview({storage,scope,source,language,disabled,permissions:context.permissions,memberId:context.effectiveMemberId});
 const {proposal,id:proposalId,pending,matches}=review;
 const reviewing=review.raw!==null;
 const draftId=reviewDraftIdentity(scope.userId,scope.organizationId,context.effectiveMemberId,proposalId,context.roles,context.permissions);
 const verified=matches&&review.writable&&!reviewing&&!review.busy&&!disabled;
 const editable=verified&&proposal&&canRepeatReviewAction(proposal,"edit",context.permissions,scope.userId);
 const draft=useReviewDraft(draftId,editable?proposal:undefined,scope.userId,context.permissions,review.inaccessible);
 const originalRaw=useRef<string|null>(null);
 const [mode,setMode]=useState<"none"|"reviewed">(props.initialMode??"none"),[expanded,setExpanded]=useState(false),[ready,setReady]=useState(false);
 const [original,setOriginal]=useState<Original>(),[ownSource,setOwnSource]=useState<OwnSourceSelection>();
 const [starting,setBusy]=useState(false),[error,setError]=useState("");
 const busy=starting||review.busy;
 const [textTasks,setTextTasks]=useState(taskIds);
 const selectedTextTasks=textTasks.filter(id=>taskIds.includes(id));
 const [confirmedTasks,setConfirmed]=useState<string|null>(null);
 const taskKey=JSON.stringify([taskIds,selectedTextTasks]),confirmed=confirmedTasks===taskKey;
 useEffect(()=>{
  let active=true;queueMicrotask(()=>{if(!active)return;
  try{
   const raw=localStorage.getItem(storage+":request");originalRaw.current=raw;
   if(raw){const v=JSON.parse(raw);const parsed=(scope.kind==="supply"?ownContentStartRequestSchema:contentAgentStartRequestSchema).safeParse(v.start);if(!isAcquisitionUUID(v.key)||!parsed.success||!parsed.data.manualReviewOnly||parsed.data.contentSelection.targetLanguage!==language)throw Error("原翻译请求无法核实，已保留原文");setOriginal({key:v.key,start:parsed.data});if(scope.kind==="supply")setOwnSource(ownContentStartRequestSchema.parse(parsed.data).ownSource);setExpanded(true);setMode("reviewed");onChange(null)}
   const id=localStorage.getItem(storage+":proposal");if(id&&isAcquisitionUUID(id)&&!reviewing)review.select(id);
  }catch(e){setError(e instanceof Error?e.message:"原请求无法读取")}finally{setReady(true)}
  });return()=>{active=false};
 // This scope is immutable; the parent remounts on source/template/language changes.
 // eslint-disable-next-line react-hooks/exhaustive-deps
 },[storage]);
 useEffect(()=>{
  if(!reviewing&&!draft.blocked)return;
  let active=true;
  queueMicrotask(()=>{if(active){if(reviewing)setMode("reviewed");setConfirmed(null);onChange(null)}});
  return()=>{active=false};
 // Invalidate confirmation once for each changed command, not on parent renders.
 // eslint-disable-next-line react-hooks/exhaustive-deps
 },[reviewing,review.raw,draft.blocked]);
 function invalidate(){
  setError("");setConfirmed(null);onChange(null);
 }
 async function begin(){
  if(disabled||busy||!ready)return;setError("");
  if(scope.kind==="supply"&&!original){
   if(!ownItemId){setError("此来源暂未提供对应的商品翻译入口；可读取已有审核译文或选择不加文字。");return}
   setBusy(true);try{const s=await readOwnContentSource(ownItemId,scope,new AbortController().signal);if(s.productKey!==source.ProductID||s.catalogVersion!==source.EffectiveVersion||source.OriginalVersion===source.EffectiveVersion&&s.publicationId!==source.OriginalPublicationID)throw Error("source mismatch");setOwnSource({catalogVersion:s.catalogVersion,publicationId:s.publicationId})}catch{setError("商品翻译来源与当前图片来源不一致，未开始翻译。");return}finally{setBusy(false)}
  }
  setExpanded(true);
 }
 function checkTranslation(){
  if(disabled||!context.permissions.includes("local_agent.write")||localStorage.getItem(storage+":review")!==null||
    localStorage.getItem(storage+":request")!==originalRaw.current)throw Error("原翻译或审核请求已变化");
 }
 function remember(key:string,start:StartIntent){
  checkTranslation();
  const parsed=(scope.kind==="supply"?ownContentStartRequestSchema:contentAgentStartRequestSchema).parse(start);
  if(!isAcquisitionUUID(key)||!parsed.manualReviewOnly||parsed.contentSelection.targetLanguage!==language)throw Error("原翻译请求无法核实");
  const raw=JSON.stringify({key,start:parsed});
  if(originalRaw.current!==null){
   if(!original||JSON.stringify(original)!==raw)throw Error("原翻译请求尚未收束");
   return;
  }
  localStorage.setItem(storage+":request",raw);
  if(localStorage.getItem(storage+":request")!==raw)throw Error("请求未保留");
  originalRaw.current=raw;setOriginal({key,start:parsed});
 }
 function resetRejectedRequest(){
  checkTranslation();
  const key=storage+":request",raw=originalRaw.current;
  if(!raw||!original)throw Error("原翻译请求尚未核实");
  const history=storage+":request-history:"+original.key;localStorage.setItem(history,raw);
  if(localStorage.getItem(history)!==raw||localStorage.getItem(key)!==raw)throw Error("原请求未保留");
  localStorage.removeItem(key);originalRaw.current=null;setOriginal(undefined);
 }
 function onReview(id:string){
  if(reviewing||review.busy||localStorage.getItem(storage+":review")!==null||localStorage.getItem(storage+":request")!==originalRaw.current)return;
  invalidate();review.select(id);localStorage.setItem(storage+":proposal",id);
 }
 const edit=pending&&"content" in pending.body&&review.retryable?pending.body.content:undefined;
 const lines=proposal?.policy==="product-content-review-v1"?imageTextLines(edit??proposal.content.after):[];
 const imageTranslation={storageKey:storage+":request",language,original,persist:remember,reset:resetRejectedRequest,onReview};
 const usable=matches&&proposal?.state==="accepted"&&lines.length>0&&lines.every(line=>[...line].length<=32)&&!reviewing&&draft.ready&&!draft.blocked;
 function confirm(value:boolean){setConfirmed(value?taskKey:null);onChange(value&&usable&&proposal&&selectedTextTasks.length?{mode:"reviewed",review:{proposalId:proposal.proposal_id,revision:proposal.revision},taskIds:selectedTextTasks}:null)}
 return <section aria-label="图片文字语言" className="space-y-4 rounded-xl border border-border p-4">
  <h3 className="font-semibold">目标语言：{imageTextLanguageNames[language]??language}（{language}）</h3>
  <p className="text-sm text-muted-foreground">来自所选模板版本。翻译、人工审核和图片生成分别确认；旧任务保留原文案与语言。</p>
  <label className="block space-y-2 text-sm">图片文字<Select aria-label="图片文字方式" value={reviewing?"reviewed":mode} disabled={disabled||busy||reviewing} onChange={e=>{const next=e.target.value as "none"|"reviewed";setMode(next);setConfirmed(null);onChange(next==="none"?{mode:"none"}:null)}}><option value="none">不加文字</option><option value="reviewed">自动翻译后人工确认</option></Select></label>
  {(reviewing||mode==="reviewed")&&<>
   <fieldset disabled={disabled||busy||reviewing} className="space-y-2"><legend className="text-sm font-medium">哪些图片使用这些文案</legend>{taskIds.map(id=><label key={id} className="flex items-start gap-2 text-sm"><input type="checkbox" aria-label={`使用文字 ${props.taskLabels?.[id]??id}`} checked={selectedTextTasks.includes(id)} onChange={e=>{setTextTasks(old=>e.target.checked?[...old,id]:old.filter(v=>v!==id));setConfirmed(null);onChange(null)}}/>{props.taskLabels?.[id]??id}</label>)}<p className="text-xs text-muted-foreground">未勾选的图片任务不加文字；修改选择后须重新确认文案。</p></fieldset>
   <Button variant="outline" disabled={disabled||busy||!ready||reviewing||!context.permissions.includes("local_agent.write")} onClick={()=>void begin()}>翻译商品文案</Button>
   {!context.permissions.includes("local_agent.write")&&<p>当前身份没有文本执行与审核访问权；可按现有权限选择不加文字，不会自动增加权限。</p>}
   {expanded&&!reviewing&&!disabled&&(scope.kind==="acquisition"||ownSource)&&<ProductAgentPanel enabled operationId={scope.kind==="supply"?ownItemId!:scope.contextId} productKey={source.ProductID} catalogVersion={source.EffectiveVersion} ownSource={ownSource} imageTranslation={imageTranslation}/>}
   <div className="flex flex-wrap items-end gap-2">
    <label className="block min-w-0 text-sm">文案审核编号<Input aria-label="文案审核编号" value={proposalId} disabled={busy||reviewing||disabled} onChange={e=>{review.select(e.target.value);invalidate()}}/></label>
    <Button variant="outline" disabled={busy||review.blocked||!isAcquisitionUUID(proposalId)} onClick={()=>{invalidate();void review.read(draft.imageCommitted)}}>读取审核译文</Button>
   </div>
   {review.blocked&&<p role="alert">原审核记录暂不可读，已暂停提交。请核对原成员身份和浏览器存储权限。</p>}
   {pending&&<div className="space-y-2 wrap-anywhere">
    <p role="status">原操作 · {({accept:"接受",reject:"拒绝",edit:"编辑"})[pending.body.action]}译文 · 审核 {pending.proposalId} · 修订 {pending.body.expected_revision}</p>
    <p>核实只查询原操作回执和当前审核内容，不会再次提交。未看到变更也可能已经受理。</p>
    <Button disabled={busy} variant="outline" onClick={()=>{invalidate();void review.read(draft.imageCommitted)}}>核实原审核操作</Button>
   </div>}
   {review.notice&&<p role="status">{review.notice}</p>}
   {proposal?.policy==="product-content-review-v1"&&<>
    <p>当前审核状态 · {stateLabels[proposal.state]}</p>
    <ContentComparison proposal={proposal}/>
    {edit&&<ContentChanges before={proposal.content.after} after={edit}/>}
    {!review.writable&&matches&&<p role="status">当前只能读取审核译文。提交前请核对审核权限和浏览器是否支持安全提交。</p>}
    {draft.previous}
    {verified&&draft.ready&&!draft.blocked&&<TitleReviewControls copyDraft={draft.copyDraft} key={proposal.proposal_id+":"+proposal.revision} proposal={proposal} roles={context.roles} permissions={context.permissions} userId={scope.userId} pending={busy||disabled} allowApply={false} apply={()=>{}} decide={(action,title,content:ContentValue[]|undefined)=>{
      const body:ProductTitleDecisionInput=action==="edit"?{action,expected_revision:proposal.revision,content:content??[]}:{action,expected_revision:proposal.revision};
      const edit=action==="edit"?{sent:(image:string)=>draft.markSent({image}),rejected:draft.unsent}:undefined;
      invalidate();void review.submit(body,draft.imageCommitted,edit);
    }}/>}
    {!context.permissions.includes("listingkit.admin.write")&&proposal.state==="pending"&&<p>译文须由已有审核权限的成员接受后才能用于图片；本次不改变成员权限。</p>}
    {!matches&&<p role="alert">审核来源、目标语言或人工模式与本次模板不一致，不能带入图片。</p>}
    {lines.some(line=>[...line].length>32)&&<p role="alert">图片文案每条最多32个字符，请在审核中编辑并重新接受；不会截断或换回原文。</p>}
    <section aria-label={edit?"待核实的图片文案":"本次图片文案"} className="space-y-2 rounded-lg bg-accent/30 p-4">
     <h4>{edit?"待核实的图片文案":"本次图片文案"} · 最多两条</h4>
     {lines.map((line,i)=><p key={i} className="break-words">{line}</p>)}
     <p className="wrap-anywhere text-xs text-muted-foreground">审核 {proposal.proposal_id} · 修订 {proposal.revision}</p>
     {pending?<p>原决定仍待核实，暂不能使用这份文案制作图片。</p>:
       proposal.state==="rejected"?<p>这份译文已被拒绝。请读取其他已接受的译文，或选择不加文字。</p>:
       usable&&confirmed&&selectedTextTasks.length>0?<p>已确认使用这份文案，将用于本次勾选的 {selectedTextTasks.length} 项图片任务。</p>:null}
    </section>
    {pending&&review.retryable&&<Button disabled={busy} onClick={()=>{invalidate();void review.submit(undefined,draft.imageCommitted)}}>{retryLabels[pending.body.action]}</Button>}
    <label className="flex items-start gap-2 text-sm"><input type="checkbox" aria-label="确认目标语言图片文案" checked={confirmed} disabled={!usable||busy||disabled||selectedTextTasks.length===0} onChange={e=>confirm(e.target.checked)}/>已核对目标语言、商品事实与单位，确认使用这些文案</label>
   </>}
  </>}
  {error&&<p role="alert">{error}</p>}
 </section>;
}
