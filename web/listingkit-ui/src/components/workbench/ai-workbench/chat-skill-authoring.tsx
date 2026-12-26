"use client";

import Link from "next/link";
import { useEffect, useId, useMemo, useRef, useState } from "react";
import { useInfiniteQuery, useQuery, useQueryClient } from "@tanstack/react-query";
import { ChevronRight, Layers3, SquarePen } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { AIWorkbenchError, requestAIWorkbench, type AIScope } from "@/lib/api/ai-workbench";
import { aiAuthoringStart, type AIAuthoringStart, type AISkillAuthoringChoice, type AISkillAuthoringJob, type AITextSkillRef, type AITitleSkillDraft } from "@/lib/contracts/ai-workbench";
import { skillRequest } from "@/lib/api/skill";
import { skillPageSchema, skillProjectionSchema } from "@/lib/contracts/skill";
import { isAcquisitionUUID } from "@/lib/contracts/product-acquisition";
import { AccountDialog } from "../account/account-dialog";
import styles from "./chat-skill-authoring.module.css";
import type {SkillCategory} from "../skills/skill-library-page";
import type {SkillVersion} from "@/lib/contracts/skill";
import {ChatLibrarySkillOptions,matchesSkill} from "./chat-library-skill";

function useCatalog(scope: AIScope, authorizationKey: string, enabled: boolean) {
  return useQuery({
    queryKey: ["chat-skill-authoring-catalog", scope.userId, scope.organizationId, authorizationKey],
    queryFn: ({ signal }) => requestAIWorkbench({ route: "skill-authoring-catalog", method: "GET", path: "chat/conversations/skill-authoring", scope, signal }),
    enabled, retry: false, staleTime: 0,
  });
}

export type SelectedTextSkill = AITextSkillRef & { name: string };
const generalAuthoringVersion = 3;
const ownedModelUsageNotice = "企业自有模型 · 硕米只记录用量";

export function ContinueTextSkill({scope,authorizationKey,onContinue}:{scope:AIScope;authorizationKey:string;onContinue:(choice:AISkillAuthoringChoice)=>void}) {
  const catalog=useCatalog(scope,authorizationKey,true);
  const choice=catalog.data?.skill;
  if (!catalog.isSuccess || !catalog.data.ready || choice?.version!==generalAuthoringVersion) return null;
  return <Button type="button" variant="outline" onClick={()=>onContinue(choice)}>用这段需求创建通用文字技能</Button>;
}

type ResourceTab="data"|"knowledge"|"skills";
type Resources={
 skillConflict:boolean;
 checking:boolean;
 data:React.ReactNode;
 knowledge:React.ReactNode;
 onKnowledgeOpen:()=>void;
};
export function ChatSkillDrawer({ resources,scope, authorizationKey, disabled, onSelect, onResume, onResumeText, onUseTextSkill, onSelectLibrary }: {
  resources?:Resources;
  scope: AIScope;
  authorizationKey: string;
  disabled?: boolean;
  onSelect?: () => void;
  onResume?: () => void;
  onResumeText?: () => void;
  onUseTextSkill?: (skill: SelectedTextSkill) => void;
  onSelectLibrary?: (v:SkillVersion) => void;
}) {
  const [open, setOpen] = useState(false);
  const [tab,setTab]=useState<ResourceTab>("data");
  const selectingSkills=open&&!resources?.skillConflict&&(!resources||tab==="skills");
  const title=resources?"资源与能力":"选择技能";
  const [category,setCategory]=useState<"all"|SkillCategory>("all");
  const [query,setQuery]=useState("");
  const search=query.trim().toLocaleLowerCase();
  const mine=category==="all"||category==="mine";
  const official=category==="all"||category==="official";
  const catalog = useCatalog(scope, authorizationKey, selectingSkills && Boolean(onSelect));
  const trigger = useRef<HTMLButtonElement>(null);
  const skill = catalog.isSuccess ? catalog.data.skill : null;
  const textReady=catalog.isSuccess&&!catalog.isFetching&&catalog.data.textReady;
  const personal = useInfiniteQuery({
    queryKey: ["chat-personal-text-skills", scope.userId, scope.organizationId, authorizationKey],
    enabled: selectingSkills && mine && Boolean(onUseTextSkill && textReady),
    initialPageParam: "",
    queryFn: ({ pageParam, signal }) => skillRequest(scope, "personal?limit=50" + (pageParam ? "&cursor=" + encodeURIComponent(pageParam) : ""), skillPageSchema, {signal}),
    getNextPageParam: page => page.nextCursor || undefined,
    retry: false,
  });
  const textSkills=personal.isSuccess&&!personal.isRefetching?
    personal.data.pages.flatMap(page=>page.items).filter(({canUse,version:v})=>
      canUse&&v.visibility==="PRIVATE"&&v.state==="ENABLED"&&v.skill.owner.kind==="USER"&&v.skill.owner.id===scope.userId&&
      v.package.target==="chat-text"&&matchesSkill(v,search)):[];

  return <>
    <Button ref={trigger} variant="outline" disabled={disabled} aria-haspopup="dialog" aria-expanded={open} onClick={() => {setTab("data");setQuery("");setOpen(true)}}><Layers3 aria-hidden/>{title}</Button>
    {open ? <AccountDialog title={title} drawer className={styles.skillDrawer} onClose={() => {if(!resources?.checking)setOpen(false)}} returnFocusRef={trigger}>
      <div className={styles.drawerContent}>
        {resources&&<div role="group" aria-label="资源分类" className="flex flex-wrap gap-2">
          {([["data","我的数据"],["knowledge","模板与知识库"],["skills","技能"]] as const).map(([key,name])=>
            <Button type="button" key={key} disabled={resources.checking} size="sm" variant={tab===key?"default":"outline"} aria-pressed={key===tab}
              onClick={()=>{setTab(key);if(key==="knowledge")resources.onKnowledgeOpen()}}>{name}</Button>)}
        </div>}
        {resources&&tab!=="skills"?<>
          {tab==="data"?resources.data:resources.knowledge}
          <div className={styles.drawerFooter}>
            <Button type="button" disabled={resources.checking} onClick={()=>setOpen(false)}>返回对话</Button>
          </div>
        </>:resources?.skillConflict?<p>技能不会使用商品任务的模板或知识库，请先移除这些引用再选择技能。</p>:<>
        <p className={styles.drawerIntro}>{onSelect?"选择已有技能处理商品，或在 Chat 中创建新技能。":"选择已有技能处理商品。"}</p>
        <div role="group" aria-label="技能分类" className="flex flex-wrap gap-2">{([["all","全部"],["official","官方模板"],["mine","我的技能"],["team","团队技能"]] as const).map(([value,label])=><Button key={value} size="sm" variant={category===value?"default":"outline"} aria-pressed={category===value} onClick={()=>setCategory(value)}>{label}</Button>)}</div>
        {official && onSelect && <>{catalog.isFetching ? <p role="status">正在读取可用技能…</p>
          : catalog.isError ? <><p role="alert">技能暂不可用，请重试。</p><Button variant="outline" onClick={() => void catalog.refetch()}>重新读取</Button></>
          : skill ? <><Button variant="outline" className={styles.skillChoice}
            disabled={!catalog.data?.ready} onClick={() => { onSelect(); setOpen(false); }}>
            <span className={styles.skillIcon}><SquarePen size={20} aria-hidden="true" /></span>
            <span className={styles.skillChoiceText}><span><strong>创建技能</strong><small>官方 v{skill.version}</small></span><span>在 Chat 里描述你想创建的技能。</span></span>
            <ChevronRight size={16} aria-hidden="true" />
          </Button>{!catalog.data?.ready && <p role="status">当前企业的技能创作模型尚未就绪。</p>}</>
          : <p>当前没有可用的创作技能。</p>}</>}
        {(onSelectLibrary||onUseTextSkill)&&<>
          <label className={styles.field}>查找已有技能<Input value={query} type="search" maxLength={100} onChange={e=>setQuery(e.target.value)} placeholder="按技能名称或用途查找"/></label>
          <p className={styles.drawerIntro}>只显示当前可用的版本。商品技能还需获得企业使用许可。</p>
        </>}
        {mine&&!onUseTextSkill&&onSelectLibrary&&<p className={styles.drawerIntro}>
          个人文字技能请在未关联商品、店铺或项目的普通会话中选择。
          <Button asChild variant="link"><Link prefetch={false} href="/workbench/ai/chat/recent">前往最近会话</Link></Button>
        </p>}
        {mine && onUseTextSkill && textReady && <section aria-label="我的文字技能">
          <h3>我的文字技能</h3>
          {personal.isPending||personal.isRefetching ? <p role="status">正在读取我的技能…</p> : null}
          {personal.isError ? <Button variant="outline" onClick={() => void personal.refetch()}>重新读取我的技能</Button> : null}
          {personal.isSuccess&&!personal.isRefetching&&!textSkills.length&&
            <p>{search?"已加载的文字技能中没有匹配项。":personal.hasNextPage?"本页暂无可用的文字技能。":"还没有可以选用的文字技能。"}</p>}
          {textSkills.map(({version}) => {
            const name = version.package.displayName || version.package.name;
            return <Button className={styles.skillChoice} variant="outline" key={version.skill.id} onClick={() => {onUseTextSkill({id:version.skill.id, version:version.version, digest:version.package.digest, name}); setOpen(false);}}>{name}</Button>;
          })}
          {personal.isSuccess&&personal.hasNextPage&&<>
            <p className={styles.drawerIntro}>仅搜索已加载的文字技能，可继续加载。</p>
            <Button variant="outline" disabled={personal.isFetching} onClick={() => void personal.fetchNextPage()}>加载更多技能</Button>
          </>}
        </section>}
        {onSelectLibrary && <ChatLibrarySkillOptions category={category} search={search} scope={scope} authorizationKey={authorizationKey} onSelect={v=>{onSelectLibrary(v);setOpen(false);}}/>}
        <div className={styles.drawerFooter}>
          {onResume && <Button variant="outline" onClick={() => { onResume(); setOpen(false); }}>查看本会话的标题技能草稿</Button>}
          {onResumeText && <Button variant="outline" onClick={() => {onResumeText(); setOpen(false);}}>查看本会话的文字技能草稿</Button>}
          <Button asChild variant="link"><Link href="/workbench/agents/skills/mine">管理我的技能</Link></Button>
        </div>
        </>}
      </div>
    </AccountDialog> : null}
  </>;
}


const editorFields = [["displayName","技能名称"],["name","技能标识（小写英文字母、数字和连字符）"],["description","用途"],["instructions","正文"]] as const;
const generationStatus={QUOTED:"尚未开始生成",READY:"生成结果待核实",COMPLETE:"已生成草稿",FAILED:"本次未能生成草稿，请稍后再试。",INVALID:"草稿格式未通过，请修改需求后再试。",UNKNOWN:"本次生成结果未能确认。"} as const;
function authoringError(error:unknown){
 const code=error instanceof AIWorkbenchError?error.code:"";
 if(code==="PROPOSAL_STALE"||code==="IDEMPOTENCY_CONFLICT")return "草稿已在其他页面更新，请读取原结果后再操作。";
 if(code==="INVALID_REQUEST")return "请检查填写内容和格式后重试。";
 return "本次操作暂未确认，请核实原请求。";
}
export type ChatSkillRevision={skill:{version:1|2;digest:string};revision:{root:string;baseRevision:string;snapshot:AITitleSkillDraft}};

// A history item already has a generation. A missing lookup can never stand
// in for that item, nor does history hold a request that can be started.
async function checkExistingGeneration(scope:AIScope,conversation:string,job:AISkillAuthoringJob,signal:AbortSignal){
 const key=job.generationKey??job.key;
 const result=await requestAIWorkbench({route:"skill-authoring-recover-generation",method:"POST",scope,
  path:`chat/conversations/${conversation}/skill-authoring/${key}/recover-generation`,signal});
 if("missing" in result||(result.generationKey??result.key)!==key)throw new AIWorkbenchError("NOT_FOUND");
 return result;
}

export function TitleSkillDraftFields({draft,disabled,editable,onChange}:{draft:AITitleSkillDraft;disabled?:boolean;editable:boolean;onChange:(draft:AITitleSkillDraft)=>void}){
 return <>
  <div className={styles.editorFields}>{editorFields.map(([key,label])=><label className={key==="displayName"||key==="name"?styles.halfField:styles.field} key={key}>{label}{key==="instructions"?<Textarea rows={7} value={draft[key]} disabled={disabled||!editable} onChange={event=>onChange({...draft,[key]:event.target.value})}/>:<Input value={draft[key]} disabled={disabled||!editable} onChange={event=>onChange({...draft,[key]:event.target.value})}/>}</label>)}</div>
  {draft.script&&<div className={styles.scriptPanel}><div className={styles.scriptHeader}><p>包含 Python 脚本</p>{editable&&<Button variant="ghost" disabled={disabled} onClick={()=>onChange({...draft,script:undefined})}>移除脚本</Button>}</div><details><summary>查看代码</summary><label className={styles.field}>脚本用途<Input value={draft.script.description} disabled={disabled||!editable} onChange={event=>{if(draft.script)onChange({...draft,script:{...draft.script,description:event.target.value}});}}/></label><label className={styles.field}>Python 代码<Textarea className={styles.codeInput} rows={7} spellCheck={false} value={draft.script.source} disabled={disabled||!editable} onChange={event=>{if(draft.script)onChange({...draft,script:{...draft.script,source:event.target.value}});}}/></label></details></div>}
 </>;
}

export function ChatSkillTurn({scope,authorizationKey,conversation,turnKey,readOnly,onRevise,onRecover}:{scope:AIScope;authorizationKey:string;conversation:string;turnKey:string;readOnly?:boolean;onRevise:(revision:ChatSkillRevision)=>void;onRecover?:()=>Promise<void>}){
 const path=`chat/conversations/${conversation}/turns/${turnKey}`;
 const result=useQuery({queryKey:["chat-turn",scope.userId,scope.organizationId,authorizationKey,conversation,turnKey],queryFn:({signal})=>requestAIWorkbench({route:"chat-turn-read",method:"GET",scope,path,signal}),retry:false,staleTime:0});
 const [busy,setBusy]=useState(false),[notice,setNotice]=useState("");
 const action=useRef<AbortController|null>(null);
 useEffect(()=>()=>action.current?.abort(),[]);
 const description=useId();
 const turn=result.isSuccess?result.data:undefined;
 const job=turn?.authoring,skill=turn?.skill;
 const unresolved=turn?.kind==="CREATE_TITLE_SKILL"&&(turn.state==="PROCESSING"||turn.state==="UNKNOWN");
 const requirement=job?.requirement??turn?.requirement;
 const canContinue=!readOnly&&turn?.kind==="CREATE_TITLE_SKILL"&&turn.state==="PROCESSING"&&skill&&requirement?.trim()&&
  (!job||job.state==="READY"&&job.billing==="pending"&&!job.purpose);
 async function recover(proceed:boolean){
  if(action.current||result.isFetching||!unresolved||proceed&&!canContinue)return;
  const controller=new AbortController();action.current=controller;setBusy(true);setNotice("");
  try{
   if(proceed){
    if(onRecover)await onRecover();
    else await requestAIWorkbench({route:"chat-turn-recover",method:"POST",scope,path:path+"/recover",signal:controller.signal});
   }else if(!readOnly&&job&&(job.state==="UNKNOWN"||job.state==="READY"&&job.billing!=="pending")){
    // The original draft owner can reconcile a late settlement without
    // binding a child or dispatching a model. Never replay the composer here.
    await checkExistingGeneration(scope,conversation,job,controller.signal);
   }
   if(!controller.signal.aborted)await result.refetch();
  }
  catch(error){if(!controller.signal.aborted)setNotice(authoringError(error));}
  finally{action.current=null;if(!controller.signal.aborted)setBusy(false);}
 }
 return <div>
  {result.isFetching&&!result.data?<p role="status">正在读取技能草稿…</p>:null}
  {result.isError?<p role="status">暂时无法读取原请求。 <Button variant="outline" onClick={()=>void result.refetch()}>重新读取草稿</Button></p>:null}
  {notice&&<p role="status">{notice}</p>}
  {turn&&turn.state!=="COMPLETE"&&!job?<p role="status">{turn.state==="NOT_STARTED"?"本次尚未开始生成，请核对技能后重新提出需求。":turn.state==="FAILED"?"本次未能生成草稿。":"生成结果暂时无法确认。"}</p>:null}
  {unresolved&&<>
   <div id={description}>
    {requirement&&<p className="whitespace-pre-wrap wrap-anywhere">原需求：{requirement}</p>}
    <p>核实只检查原请求，不会启动生成。</p>
    {canContinue&&<p>继续时，如果原请求尚未开始且原授权和报价仍有效，将首次调用模型生成标题技能草稿。平台模型可能扣点，企业自有模型只记录用量。已开始的请求只核实原结果。</p>}
   </div>
   <div className={styles.draftHistory}>
    <Button variant="outline" disabled={busy||result.isFetching} onClick={()=>void recover(false)}>核实原生成请求</Button>
    {canContinue&&<Button variant="outline" aria-describedby={description} disabled={busy||result.isFetching} onClick={()=>void recover(true)}>继续原生成</Button>}
   </div>
  </>}
  {job?<ChatSkillAuthoring scope={scope} authorizationKey={authorizationKey} conversation={conversation} initialJob={job} readOnly={readOnly} onRevise={skill?.version===2?draft=>onRevise({skill,revision:{root:job.key,baseRevision:job.revision??job.key,snapshot:draft}}):undefined}/>:null}
 </div>;
}

// The editor and original save/recovery endpoints remain shared by history and
// a message card. Creation and revisions use the one Chat composer.
function useDraftHistory(scope: AIScope, authorizationKey: string, path: string, purpose: "product-title" | "chat-text", memberId: string, enabled: boolean) {
  const list = useInfiniteQuery({
    queryKey: ["chat-skill-authoring-list", scope.userId, scope.organizationId, memberId, authorizationKey, path, purpose],
    initialPageParam: "", enabled, retry: false, gcTime: 0,
    queryFn: ({signal, pageParam}) => requestAIWorkbench({
      route: "skill-authoring-list", method: "GET", scope, signal,
      path: path + "?purpose=" + purpose + (pageParam ? "&after=" + pageParam : ""),
    }),
    getNextPageParam: page => page.next || undefined,
  });
  // Keep unresolved operations easy to find without making a changing state the page boundary.
  const priority = (item: AISkillAuthoringJob) => Number(item.savePending || item.state === "READY" || item.state === "UNKNOWN");
  const drafts = list.data?.pages.flatMap(page => page.drafts)
    .filter(item => item.state !== "QUOTED" && (item.purpose ?? "product-title") === purpose)
    .sort((a,b) => priority(b) - priority(a)) ?? [];
  return {list, drafts};
}

function UnappliedDraft({draft, request, generation, busy, onClear}: {
  draft: AITitleSkillDraft; request?: string; generation?: boolean; busy: boolean; onClear: () => void;
}) {
  return <div className={styles.draftEditor}>
    <p role="status">{generation ? "原草稿已在其他页面更新或保存。你可以复制这次未保存的编辑。" : "原草稿已更新或已有保存记录。请核对本页编辑，先复制需要保留的内容。"}</p>
    <label className={styles.field}>未应用的编辑<Textarea readOnly rows={8} value={[
      ...editorFields.map(([key, label]) => label + "\n" + draft[key]),
      ...(request ? ["修改要求\n" + request] : []),
      ...(draft.script ? ["脚本用途\n" + draft.script.description, "Python 代码\n" + draft.script.source] : []),
    ].join("\n\n")} /></label>
    <Button variant="outline" disabled={busy} onClick={onClear}>已取回编辑，清除这份副本</Button>
  </div>;
}

export function ChatSkillAuthoring({scope,authorizationKey,conversation,initialJob,readOnly,onRevise,onClose}:{scope:AIScope;authorizationKey:string;conversation:string;initialJob?:AISkillAuthoringJob;readOnly?:boolean;onRevise?:(draft:AITitleSkillDraft)=>void;onClose?:()=>void}){
 const queryClient=useQueryClient();
 const path=`chat/conversations/${conversation}/skill-authoring`;
 const [job,setJob]=useState(initialJob),[draft,setDraft]=useState(initialJob?.draft??undefined);
 const [busy,setBusy]=useState(false),[notice,setNotice]=useState(""),[saveCheck,setSaveCheck]=useState(initialJob?.savePending??false);
 const [recoveredRevision,setRecoveredRevision]=useState<{job:AISkillAuthoringJob;observedRevision?:string;observedGeneration?:string}>();
 const [validation,setValidation]=useState<{draft:AITitleSkillDraft;valid:boolean;unavailable?:boolean}>(),[validationRetry,setValidationRetry]=useState(0);
 const action=useRef<AbortController|null>(null);
 const dirty=useRef(false);
 const [edited,setEdited]=useState(false);
 const {list,drafts}=useDraftHistory(scope,authorizationKey,path,"product-title","",!initialJob);
 useEffect(()=>()=>action.current?.abort(),[]);
 const editable=Boolean(draft&&job?.state==="COMPLETE"&&!readOnly&&!job.savedSkillId&&!job.savePending&&!saveCheck);
 const latest=!initialJob?.savedSkillId && recoveredRevision && recoveredRevision.job.key===job?.key
  && recoveredRevision.observedRevision===initialJob?.revision
  && recoveredRevision.observedGeneration===initialJob?.generationKey
  ? recoveredRevision.job : initialJob;
 const stale=Boolean(latest&&job&&(latest.revision!==job.revision||latest.generationKey!==job.generationKey));
 useEffect(()=>{
  if(!initialJob||!latest)return;let live=true;
  queueMicrotask(()=>{
   if(!live)return;
   if(!dirty.current){setJob(latest);setDraft(latest.draft??undefined);setValidation(undefined);}
   else if(initialJob.savedSkillId){setJob(initialJob);}
   setSaveCheck(current=>Boolean(initialJob.savedSkillId)?false:current||initialJob.savePending||latest.savePending);
  });
  return()=>{live=false;};
 },[initialJob,latest]);
 function updateDraft(next:AITitleSkillDraft){dirty.current=true;setEdited(true);setDraft(next);}

 useEffect(()=>{
  if(!editable||!draft||busy)return;const controller=new AbortController();
  const timer=window.setTimeout(()=>{void requestAIWorkbench({route:"skill-authoring-validate",method:"POST",scope,path:path+"/validate",body:draft,signal:controller.signal}).then(()=>{if(!controller.signal.aborted)setValidation({draft,valid:true});}).catch(error=>{if(!controller.signal.aborted)setValidation({draft,valid:false,unavailable:!(error instanceof AIWorkbenchError)||error.code!=="INVALID_REQUEST"});});},250);
  return()=>{window.clearTimeout(timer);controller.abort();};
 },[editable,draft,busy,scope,path,validationRetry]);
 function display(result:AISkillAuthoringJob){if(result.key!==job?.key)setRecoveredRevision(undefined);dirty.current=false;setEdited(false);setJob(result);setDraft(result.draft??undefined);setValidation(undefined);setSaveCheck(result.savePending);}
 async function perform(run:(signal:AbortSignal)=>Promise<AISkillAuthoringJob>,mode?:"save"|"recover-save"){
  if(action.current)return;const controller=new AbortController();action.current=controller;setBusy(true);setNotice("");
  try{
   const result=await run(controller.signal);
   if(!controller.signal.aborted){
    if(mode==="recover-save"&&dirty.current&&result.key===job?.key&&result.state==="COMPLETE"){
     setSaveCheck(result.savePending);
     if(result.savedSkillId||result.savePending)setJob(result);
     else if(result.revision!==job.revision||result.generationKey!==job.generationKey)setRecoveredRevision({job:result,observedRevision:initialJob?.revision,observedGeneration:initialJob?.generationKey});
    }else display(result);
    if(!initialJob)void list.refetch();
    void queryClient.invalidateQueries({queryKey:["chat-turn",scope.userId,scope.organizationId]});
   }
  }
  catch(error){if(!controller.signal.aborted){setNotice(authoringError(error));if(mode==="save"&&(!(error instanceof AIWorkbenchError)||!["INVALID_REQUEST","NOT_FOUND"].includes(error.code)))setSaveCheck(true);}}
  finally{action.current=null;if(!controller.signal.aborted)setBusy(false);}
 }
 const checked=Boolean(validation&&validation.draft===draft&&validation.valid);
 const reviewSave=edited&&draft&&(job?.savedSkillId||job?.savePending);
 return <Card className={styles.authoringCard}>
  <header className={styles.authoringHeader}><div><h2>技能草稿</h2><p>编辑后确认保存到我的技能。</p></div>{onClose&&<Button variant="ghost" onClick={onClose}>收起</Button>}</header>
  {notice&&<p role="status">{notice}</p>}
  {!initialJob && <>
  {list.isError&&<p role="status">暂时无法读取原草稿。 <Button variant="outline" onClick={()=>void list.refetch()}>重新读取</Button></p>}
  {drafts.map(item=><Button key={item.generationKey??item.key} variant="outline" disabled={busy||saveCheck||!!reviewSave} onClick={()=>display(item)}>{item.draft?.displayName||generationStatus[item.state]}</Button>)}
  {list.hasNextPage && <Button variant="outline" disabled={busy || list.isFetching} onClick={()=>void list.fetchNextPage()}>查看更多草稿</Button>}
  {!job&&list.isSuccess&&!drafts.length?<p>暂无草稿。可以直接在聊天中描述要创建的标题技能。</p>:null}
  </>}
  {job&&<div className={styles.jobContent}>
   <p role="status">{job.superseded?"这次修改未覆盖当前草稿。":generationStatus[job.state]}</p>
   {job.billing === "usage_only" && <p>{ownedModelUsageNotice}</p>}
   {reviewSave&&draft&&<UnappliedDraft draft={draft} busy={busy} onClear={()=>display(job)}/>}
   {!readOnly&&(job.state==="READY"||job.state==="UNKNOWN")&&!initialJob?<Button variant="outline" disabled={busy} onClick={()=>void perform(signal=>checkExistingGeneration(scope,conversation,job,signal))}>核实原生成请求</Button>:null}
   {job.savedSkillId?<p className={styles.savedNotice}>已保存到我的技能。 <Link href={"/workbench/agents/skills/mine?skillId="+job.savedSkillId}>查看我的技能</Link></p>:!readOnly&&(saveCheck||job.savePending)?<Button variant="outline" disabled={busy} onClick={()=>void perform(signal=>requestAIWorkbench({route:"skill-authoring-save-recover",method:"POST",scope,path:path+"/"+job.key+"/recover-save",signal}),"recover-save")}>核实原保存</Button>:draft&&<div className={styles.draftEditor}>
    <TitleSkillDraftFields draft={draft} disabled={busy} editable={editable} onChange={updateDraft}/>
    {stale&&edited?<p role="status">当前草稿已更新，你的人工编辑仍保留。 <Button variant="outline" disabled={busy} onClick={()=>{if(latest)display(latest);}}>使用最新草稿并替换当前编辑</Button></p>:null}
    {editable&&onRevise&&<Button variant="outline" disabled={busy||stale} onClick={()=>onRevise(draft)}>让 Chat 修改</Button>}
    {validation?.draft===draft&&!validation.valid?<p role="status">{validation.unavailable?"暂时无法检查格式。":"格式未通过，请检查名称、正文或脚本长度。"}{validation.unavailable&&<Button variant="outline" onClick={()=>setValidationRetry(value=>value+1)}>重新检查</Button>}</p>:null}
    {editable&&<footer className={styles.saveFooter}><p>确认后保存为个人私有草稿。</p><Button disabled={busy||!checked||stale} onClick={()=>void perform(signal=>requestAIWorkbench({route:"skill-authoring-save-package",method:"POST",scope,path:path+"/"+job.key+"/save-package",body:{revision:job.revision??job.key,draft},key:crypto.randomUUID(),signal}),"save")}>保存到我的技能</Button></footer>}
   </div>}
  </div>}
 </Card>;
}

type PendingGeneration = {key: string; input?: AIAuthoringStart; editsToReview?: boolean};
function SavedTextSkillAction({scope, authorizationKey, saved, confirmedName, onUse}: {
  scope: AIScope; authorizationKey: string; saved: AITextSkillRef; confirmedName?: string; onUse: (skill: SelectedTextSkill) => void;
}) {
  // Only a successful direct save confirms the submitted package. History and
  // recovery still project the generated draft, including its original name.
  const label = useQuery({
    queryKey:["chat-saved-text-skill-name", scope.userId, scope.organizationId, authorizationKey, saved],
    enabled:!confirmedName, retry:false, gcTime:0,
    queryFn: async ({signal}) => {
      const {version:v} = await skillRequest(scope, `personal/${saved.id}/versions/${saved.version}`, skillProjectionSchema, {signal});
      if (v.skill.owner.kind !== "USER" || v.skill.owner.id !== scope.userId || v.visibility !== "PRIVATE" ||
          v.skill.id !== saved.id || v.version !== saved.version || v.package.digest !== saved.digest || v.package.target !== "chat-text") return null;
      return v.package.displayName || v.package.name;
    },
  });
  const name = confirmedName || (label.isSuccess && label.data) || "个人文字技能";
  return <Button type="button" disabled={label.isFetching} onClick={() => onUse({...saved, name})}>在 Chat 中使用</Button>;
}
const generalGenerationStatus = {
  QUOTED: "原生成请求已失效", READY: "生成结果待核实", COMPLETE: "已生成草稿",
  FAILED: "本次未能生成草稿，请检查模型设置或可用点数后重试。",
  INVALID: "草稿格式未通过，可以修改需求后重试。",
  UNKNOWN: "本次生成结果未能确认。",
} as const;

function generalAuthoringError(error: unknown) {
  const code = error instanceof AIWorkbenchError ? error.code : "";
  if (code === "NOT_FOUND") return "暂时无法核实原请求，请检查会话和权限后重试。";
  if (code === "PROPOSAL_STALE") return "原生成请求已失效，请重新发起。";
  if (code === "INVALID_REQUEST") return "请检查填写内容和格式后重试。";
  if (code === "IDEMPOTENCY_CONFLICT") return "草稿已在其他页面更新或保存，请读取原结果。";
  return "本次操作暂未确认，请核实原请求。";
}

function readGenerationPointer(pointer: string): PendingGeneration | undefined {
  const raw = sessionStorage.getItem(pointer);
  if (!raw || isAcquisitionUUID(raw)) return;
  const value = JSON.parse(raw);
  const input = aiAuthoringStart.safeParse(value?.input);
  if (isAcquisitionUUID(value?.key) && input.success) {
    return {key: value.key, input: input.data, editsToReview: value.editsToReview === true && !!input.data.snapshot};
  }
}

export function GeneralSkillAuthoring({ scope, memberId, authorizationKey, conversation, selected, initialRequirement, expectedVersion, expectedDigest, onClose, onUseTextSkill }: {
  scope: AIScope;
  memberId: string;
  authorizationKey: string;
  conversation: string;
  selected?: AISkillAuthoringChoice;
  expectedVersion: string | null;
  expectedDigest: string | null;
  initialRequirement: string;
  onClose: () => void;
  onUseTextSkill?: (skill: SelectedTextSkill) => void;
}) {
  const catalog = useCatalog(scope, authorizationKey, true);
  const choices = catalog.data?.ready ? [catalog.data.skill, catalog.data.titleSkill] : [];
  const candidate = !expectedVersion && !expectedDigest ? choices[0] : choices.find(choice => choice && String(choice.version) === expectedVersion && choice.digest === expectedDigest);
  const path = "chat/conversations/" + conversation + "/skill-authoring";
  const memberScope = useMemo(() => ({userId: scope.userId, organizationId: scope.organizationId}), [scope.userId, scope.organizationId]);
  const pointer = "ai-workbench:skill-generation:" + JSON.stringify([scope.userId, scope.organizationId, memberId, conversation]);
  const [requirement, setRequirement] = useState(initialRequirement);
  const [revisionRequest, setRevisionRequest] = useState("");
  const [missing, setMissing] = useState<{request: PendingGeneration; pointer: string; authorizationKey: string}>();
  const [original, setOriginal] = useState<PendingGeneration>();
  const [pointerReady, setPointerReady] = useState(false);
  const [job, setJob] = useState<AISkillAuthoringJob & {confirmedName?: string}>();
  const startingSkill = selected ?? (candidate?.version === generalAuthoringVersion ? candidate : undefined);
  const matchingVersion = job?.purpose === "chat-text" ? generalAuthoringVersion : 2;
  const skill = !job || startingSkill?.version === matchingVersion ? startingSkill : choices.find(choice => choice?.version === matchingVersion);
  const general = job ? job.purpose === "chat-text" : !skill || skill.version === generalAuthoringVersion;
  const [draft, setDraft] = useState<AITitleSkillDraft>();
  const [validation, setValidation] = useState<{draft: AITitleSkillDraft; valid: boolean; unavailable?: boolean}>();
  const [validationRetry, setValidationRetry] = useState(0);
  const [saveCheck, setSaveCheck] = useState(false);
  const [reviewSave, setReviewSave] = useState(false);
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState("");
  const action = useRef<AbortController | null>(null);
  const {list, drafts} = useDraftHistory(scope, authorizationKey, path, "chat-text", memberId, true);

  useEffect(() => {
    let live = true;
    queueMicrotask(() => {
      if (!live) return;
      setMissing(undefined);
      setBusy(false);
      try { setOriginal(readGenerationPointer(pointer)); }
      catch { setNotice("当前浏览器无法读取原生成请求。"); }
      setPointerReady(true);
    });
    return () => { live = false; action.current?.abort(); };
  }, [pointer, authorizationKey]);

  const pending = useMemo(() => original ?? (job?.state === "READY" ? {key: job.generationKey ?? job.key} : undefined), [original, job]);
  const unapplied = reviewSave ? draft : original?.editsToReview ? original.input?.snapshot : undefined;
  const continuationId = useId();
  const continuation = missing && missing.request === original && missing.pointer === pointer &&
    missing.authorizationKey === authorizationKey && !unapplied ? original?.input : undefined;
  const originalPurpose = continuation?.skillVersion === generalAuthoringVersion ? "通用文字技能" : "商品标题技能";
  const originalDraft = continuation?.snapshot;
  const recheck = unapplied ? undefined : pending ?? (job?.state === "UNKNOWN" ? {key: job.generationKey ?? job.key} : undefined);
  const editable = Boolean(draft && job && !job.savedSkillId && !job.savePending && !saveCheck && !pending && !reviewSave);
  const input = useMemo<AIAuthoringStart | undefined>(() => {
    if (!skill || !pointerReady || pending || saveCheck || job?.savePending || job?.savedSkillId) return;
    const text = (job && draft ? revisionRequest : requirement).trim();
    if (!text || new TextEncoder().encode(text).length > 8192) return;
    const next = {requirement: text, skillVersion: skill.version, skillDigest: skill.digest};
    if (!job) return next;
    if (skill.version < 2 || !draft) return;
    return {...next, root: job.key, baseRevision: job.revision ?? job.key, snapshot: draft};
  }, [skill, pointerReady, pending, saveCheck, job, draft, revisionRequest, requirement]);

  useEffect(() => {
    if (!editable || !draft || busy) return;
    const controller = new AbortController();
    const timer = window.setTimeout(() => {
      void requestAIWorkbench({route: "skill-authoring-validate", method: "POST", scope: memberScope,
        path: path + "/validate", body: general ? {...draft,skillVersion:generalAuthoringVersion} : draft, signal: controller.signal})
        .then(() => { if (!controller.signal.aborted) setValidation({draft, valid: true}); })
        .catch(error => {
          if (!controller.signal.aborted) setValidation({draft, valid: false, unavailable: !(error instanceof AIWorkbenchError) || error.code !== "INVALID_REQUEST"});
        });
    }, 250);
    return () => { window.clearTimeout(timer); controller.abort(); };
  }, [draft, editable, busy, general, memberScope, path, validationRetry]);

  function clearGeneration(key: string) {
    try { if (readGenerationPointer(pointer)?.key === key) sessionStorage.removeItem(pointer); } catch { /* original server result remains readable */ }
    setOriginal(current => current?.key === key ? undefined : current);
    setMissing(undefined);
  }

  function displayJob(result: AISkillAuthoringJob, request?: PendingGeneration, confirmedName?: string) {
    if (result.state === "FAILED") {
      const submitted = request?.input;
      if (request && submitted?.snapshot) {
        if (result.key !== submitted.root || result.revision !== submitted.baseRevision ||
          !result.draft || result.savedSkillId || result.savePending) {
          const retained = {...request, editsToReview: true};
          try { sessionStorage.setItem(pointer, JSON.stringify(retained)); }
          catch { /* The original pointer still retains the edits for recovery. */ }
          setOriginal(retained);
          return;
        }
        if (!job) {
          setJob(result);
          setDraft(submitted.snapshot);
          setRevisionRequest(submitted.requirement);
        }
      } else if (!job && submitted && !submitted.root) {
        setRequirement(submitted.requirement);
      }
      clearGeneration(result.generationKey ?? result.key);
      setNotice(generalGenerationStatus.FAILED);
      return;
    }
    setJob({...result, confirmedName});
    setReviewSave(false);
    setDraft(result.draft ?? undefined);
    setRevisionRequest("");
    setValidation(undefined);
    setSaveCheck(result.savePending);
    if (result.state !== "READY" && result.state !== "QUOTED") clearGeneration(result.generationKey ?? result.key);
  }

  async function perform(run: (signal: AbortSignal) => Promise<void>, failed?: (error: unknown) => void) {
    if (action.current) return;
    const controller = new AbortController();
    action.current = controller;
    setBusy(true);
    setNotice("");
    try { await run(controller.signal); }
    catch (error) {
      if (!controller.signal.aborted) {
        setNotice(generalAuthoringError(error));
        failed?.(error);
      }
    } finally {
      if (action.current === controller) action.current = null;
      if (!controller.signal.aborted) setBusy(false);
    }
  }

  function startGeneration(nextInput: AIAuthoringStart) {
    if (action.current) return;
    const next = {key: crypto.randomUUID(), input: nextInput};
    try { sessionStorage.setItem(pointer, JSON.stringify(next)); }
    catch { setNotice("浏览器无法保存恢复位置，请检查存储后重试。"); return; }
    setOriginal(next);
    generate(next, true);
  }

  function generate(request: PendingGeneration, start = false) {
    void perform(async signal => {
      setMissing(undefined);
      const unchanged = () => {
        const retained = readGenerationPointer(pointer);
        const expected = aiAuthoringStart.safeParse(request.input);
        return retained?.key === request.key && !retained.editsToReview &&
          expected.success && JSON.stringify(retained.input) === JSON.stringify(expected.data);
      };
      if (request.input && !unchanged()) throw new AIWorkbenchError("IDEMPOTENCY_CONFLICT");
      const endpoint = path + "/" + request.key;
      const result = start && request.input
        ? await requestAIWorkbench({route: "skill-authoring-start", method: "POST", scope, path: endpoint + "/start", signal,
            body: request.input, key: request.key})
        : await requestAIWorkbench({route: "skill-authoring-recover-generation", method: "POST", scope, path: endpoint + "/recover-generation", signal});
      if (signal.aborted) return;
      if ("missing" in result) {
        if (start || !request.input || result.generationKey !== request.key || !unchanged()) throw new AIWorkbenchError("NOT_FOUND");
        setMissing({request, pointer, authorizationKey});
        return;
      }
      if ((result.generationKey ?? result.key) !== request.key) throw new AIWorkbenchError("IDEMPOTENCY_CONFLICT");
      displayJob(result, request);
      void list.refetch();
    }, error => {
      if (!(error instanceof AIWorkbenchError)) return;
      if (error.code === "PROPOSAL_STALE" || start && error.code === "INVALID_REQUEST") {
        clearGeneration(request.key);
        void catalog.refetch();
        void list.refetch();
      }
    });
  }

  const checked = validation?.draft === draft && validation?.valid;
  function save(recovery: boolean) {
    if (!job || (!recovery && (!draft || !checked))) return;
    void perform(async signal => {
      const result = recovery
        ? await requestAIWorkbench({route: "skill-authoring-save-recover", method: "POST", scope, path: path + "/" + job.key + "/recover-save", signal})
        : await requestAIWorkbench({route: "skill-authoring-save-package", method: "POST", scope, path: path + "/" + job.key + "/save-package",
            body: {revision: job.revision ?? job.key, draft}, key: crypto.randomUUID(), signal});
      if (!signal.aborted) {
        if (recovery && !result.savePending && !result.savedSkillId && (result.revision ?? result.key) === (job.revision ?? job.key)) {
          setJob(result);
          setSaveCheck(false);
          setNotice("尚无保存记录，请核对内容后确认保存。");
        } else if (recovery && draft && (draft !== job.draft || revisionRequest || reviewSave)) {
          // A read by root can return another tab's save or a newer revision.
          // Keep the local editor separate until the user has taken a copy.
          setJob(result);
          setSaveCheck(result.savePending);
          setReviewSave(true);
        } else {
          displayJob(result, undefined, !recovery && result.savedSkill ? draft?.displayName : undefined);
        }
        void list.refetch();
      }
    }, error => {
      if (!(error instanceof AIWorkbenchError) || !["INVALID_REQUEST", "NOT_FOUND"].includes(error.code)) setSaveCheck(true);
      void list.refetch();
    });
  }

  const others = drafts.filter(item => (item.generationKey ?? item.key) !== (job?.generationKey ?? job?.key));
  const genButton = (label: string) => <Button disabled={busy || !input} onClick={() => {
    if (input) startGeneration(input);
  }}>{label}</Button>;
  return <Card className={styles.authoringCard}>
    <header className={styles.authoringHeader}>
      {continuation ? <h2>继续{originalDraft ? "修改" : "创建"}{originalPurpose}</h2> :
        <div><h2>{general ? "创建技能" : "创建商品标题技能"}</h2><p>{general ? "描述一套文字处理规则，编辑后保存到 Chat。" : "生成一份个人商品标题技能，编辑后确认保存。"}</p></div>}
      <Button variant="ghost" onClick={onClose}>收起</Button>
    </header>
    {notice && <p role="status">{notice}</p>}
    {list.isError && <p role="status">暂时无法读取本会话的技能草稿。 <Button variant="outline" onClick={() => void list.refetch()}>重新读取</Button></p>}
    {others?.length ? <div className={styles.draftHistory}>{others.map(item =>
      <Button key={item.generationKey ?? item.key} variant="outline" disabled={busy || Boolean(pending) || saveCheck || reviewSave} onClick={() => displayJob(item)}>
        {item.state === "READY" || item.state === "UNKNOWN" ? "查看待核实的生成" : item.draft?.displayName || generalGenerationStatus[item.state]}
      </Button>)}</div> : null}
    {list.hasNextPage && <Button variant="outline" disabled={busy || list.isFetching} onClick={() => void list.fetchNextPage()}>查看更多草稿</Button>}
    {unapplied && <UnappliedDraft draft={unapplied} generation={!reviewSave} busy={busy}
      request={reviewSave ? revisionRequest : original?.input?.requirement} onClear={() => {
        if (reviewSave && job) displayJob(job);
        else if (original) clearGeneration(original.key);
      }}/>}
    {recheck && <Button variant="outline" disabled={busy} onClick={() => generate(recheck)}>核实原生成请求</Button>}
    {continuation && original && <>
      <div id={continuationId} className="space-y-2 wrap-anywhere">
        <p>暂未查到原生成记录。可以继续原请求。</p>
        <p>{originalDraft ? "修改" : "创建"}{originalPurpose} · 官方 v{continuation.skillVersion}</p>
        {originalDraft && <p>将使用原草稿「{originalDraft.displayName || originalDraft.name}」及提交时的编辑{originalDraft.script ? "，包括 Python 代码" : ""}。</p>}
        <p className="whitespace-pre-wrap">{originalDraft ? "原修改要求" : "原需求"}：{continuation.requirement}</p>
        <p>继续会按原请求提交，尚未开始时可能首次调用模型。平台模型可能扣点，使用企业自有模型时硕米只记录用量。生成后仍需确认保存。</p>
      </div>
      {originalDraft && <details className="wrap-anywhere">
        <summary>查看将提交的原草稿</summary>
        <dl>{editorFields.map(([key,label])=><div key={key}><dt>{label}</dt><dd className="whitespace-pre-wrap">{originalDraft[key]}</dd></div>)}
          {originalDraft.script && <><div><dt>脚本用途</dt><dd>{originalDraft.script.description}</dd></div><div><dt>Python 代码</dt><dd className="whitespace-pre-wrap">{originalDraft.script.source}</dd></div></>}
        </dl>
      </details>}
      <Button aria-describedby={continuationId} disabled={busy} onClick={() => generate(original, true)}>继续原生成</Button>
    </>}
    {job && <div className={styles.jobContent}>
      <p className={styles.generationStatus} role="status">{job.superseded ? "这次修改未覆盖当前草稿。" : generalGenerationStatus[job.state]}</p>
      {job.billing === "usage_only" && <p>{ownedModelUsageNotice}</p>}
      {job.savedSkillId ? <div className={styles.savedNotice}><p>已保存到我的技能。 <Link className="underline" href={"/workbench/agents/skills/mine?skillId=" + job.savedSkillId}>查看我的技能</Link></p>
        {!reviewSave && job.savedSkill?.id === job.savedSkillId && onUseTextSkill &&
          <SavedTextSkillAction scope={scope} authorizationKey={authorizationKey} saved={job.savedSkill} confirmedName={job.confirmedName} onUse={onUseTextSkill}/>}</div>
        : saveCheck || job.savePending ? <Button variant="outline" disabled={busy} onClick={() => save(true)}>核实原保存</Button>
        : editable && draft && <div className={styles.draftEditor}>
          <div className={styles.editorFields}>{editorFields.map(([key, label]) => <label className={key === "displayName" || key === "name" ? styles.halfField : styles.field} key={key}>{label}
            {key === "instructions" ? <Textarea rows={7} value={draft[key]} disabled={busy} onChange={event => setDraft({...draft, [key]: event.target.value})} />
              : <Input value={draft[key]} disabled={busy} onChange={event => setDraft({...draft, [key]: event.target.value})} />}
          </label>)}</div>
          {draft.script && <div className={styles.scriptPanel}>
            <div className={styles.scriptHeader}><p>包含 Python 脚本</p><Button variant="ghost" disabled={busy} onClick={() => setDraft({...draft, script: undefined})}>移除脚本</Button></div>
            {draft.script.description && <p>{draft.script.description}</p>}
            <details>
              <summary>查看代码</summary>
              <label className={styles.field}>脚本用途<Input value={draft.script.description} disabled={busy}
                onChange={event => {if (draft.script) setDraft({...draft, script: {...draft.script, description: event.target.value}});}} /></label>
              <label className={styles.field}>Python 代码<Textarea className={styles.codeInput} rows={7} spellCheck={false} value={draft.script.source} disabled={busy}
                onChange={event => setDraft({...draft, script: {source: event.target.value, description: ""}})} /></label>
            </details>
          </div>}
          {skill && skill.version >= 2 && <div className={styles.revisionPanel}>
            <label className={styles.field}>让 Chat 修改<Textarea rows={2} placeholder={general ? "例如：缺少负责人时标记待确认" : "例如：也保留商品型号，并缩短正文规则"} value={revisionRequest} disabled={busy} onChange={event => setRevisionRequest(event.target.value)} /></label>
            {revisionRequest.trim() && <p>本次修改会使用当前草稿{draft.script ? "和其中的 Python 代码" : ""}。</p>}
            {genButton("生成修改")}
          </div>}
          {validation && validation.draft === draft && !validation.valid && <p role="status">
            {validation.unavailable ? "暂时无法检查格式。" : "格式未通过，请检查名称、正文或脚本长度。"}
            {validation.unavailable && <Button variant="outline" onClick={() => setValidationRetry(value => value + 1)}>重新检查</Button>}
          </p>}
          <footer className={styles.saveFooter}>
            <p>{general ? "保存后仅本人可见，可在 Chat 中选用。" : "确认后保存为个人私有草稿。"}{draft.script ? "包含 Python 脚本。" : ""}</p>
            <Button disabled={busy || !checked} onClick={() => save(false)}>{general ? "保存并在 Chat 启用" : "保存到我的技能"}</Button>
          </footer>
        </div>}
    </div>}
    {!pending && !job && <div className={styles.requirementForm}>
      {skill ? <p className={styles.sourceVersion}>{skill.name} · 官方 v{skill.version}</p> : <p>当前没有可用的创作技能，可以查看原草稿。</p>}
      <label className={styles.field}>技能需求<Textarea rows={5} placeholder={general ? "例如：把交接笔记整理成待办表，缺少负责人的标记为待确认。" : "例如：保留商品品牌和型号，用 Python 合并标题中的连续空格。"} value={requirement} disabled={busy || !skill} onChange={event => setRequirement(event.target.value)} /></label>
      {genButton("生成草稿")}
    </div>}
    {job && !pending && !saveCheck && !job.savePending && !reviewSave && <Button variant="ghost" disabled={busy} onClick={() => {
      setJob(undefined); setDraft(undefined); setValidation(undefined); setRevisionRequest("");
    }}>准备另一个草稿</Button>}
  </Card>;
}
