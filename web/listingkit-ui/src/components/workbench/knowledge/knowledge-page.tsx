"use client";

import Link from "next/link";
import { useEffect,useId,useLayoutEffect,useMemo,useRef,useState } from "react";
import { useMutation,useQuery,useQueryClient } from "@tanstack/react-query";
import type { z } from "zod";
import { useWorkbenchContext } from "@/components/providers/workbench-context-provider";
import { ConsolePage,ConsoleState } from "@/components/workbench/console/console-page";
import { Card } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { baseSchema,basesSchema,sourcesSchema,previewSchema,resultSchema,knowledgeRequest,KnowledgeError,type KnowledgeScope,type KnowledgeSource } from "@/lib/api/knowledge";
import { notifyKnowledgeDisabled } from "../task-center/knowledge-citations";
import { CreationBlocked, withCreation, hasCreation } from "../resources/pending-creation";
import { OriginalFileRemoval } from "./original-file-removal";
import { UploadRecovery,usePendingUpload,type Upload } from "./upload-recovery";
import { disableDescription, knowledgeIntent, matchesKnowledgeResult, retrySummary, type Intent, type KnowledgeAction } from "./knowledge-intent";
import {workbenchViewPage} from "../console/workbench-view-nav";
import { originalFilesSchema, type OriginalFileSummary, type UploadReceipt } from "@/lib/api/knowledge";
import { KnowledgeNavigation } from "./knowledge-navigation";
import { KnowledgeListLayout, enterpriseKnowledgeDescription as description } from "./knowledge-list-layout";
import "./knowledge.css";

const root="/workbench/ai/knowledge";
const mineBreadcrumbs=[{label:"AI工作台",href:"/workbench/ai"},{label:"知识库",href:root},{label:"我的知识库",href:root+"/mine"}];
// Reserve 4 KiB for bounded source name, escaped filename, MIME and multipart
// boundaries. The server retains the 10 MiB whole-request contract.
const maxUploadFileBytes=10*1024*1024-4096;
export function KnowledgePage({baseId}:{baseId?:string}) {
 const context=useWorkbenchContext();
 const failure=context.error || context.blockingError;
 const state=failure?<ConsoleState kind="error" title="企业上下文不可用"><Button onClick={()=>void context.retry()}>重新确认</Button></ConsoleState>:context.isLoading || context.isSwitching?<ConsoleState kind="loading" title="正在确认当前企业" />:null;
 const showState = (content: React.ReactNode) => baseId ? content : <KnowledgeListLayout view="mine" enterpriseAvailable>{content}</KnowledgeListLayout>;
 if(!context.user || !context.effectiveOrganization)return showState(state ?? <ConsoleState kind="unavailable" title="请先选择企业" />);
 const scope={userId:context.user.id,organizationId:context.effectiveOrganization.id};
 // Switch preparation or context confirmation may fail. Keep the same scope's
 // intent while hiding its content; actual identity/org changes still remount.
 return <>{state && showState(state)}<div hidden={!!state}><KnowledgeContent key={scope.userId+":"+scope.organizationId+":"+(baseId??"list")} scope={scope} baseId={baseId} /></div></>;
}
function errorMessage(error:unknown) {
 const code=error instanceof KnowledgeError?error.code:"KNOWLEDGE_UNAVAILABLE";
 const messages:Record<string,string>={
	STORAGE_LIMIT_EXCEEDED:"企业存储空间不足，请在资源与额度扩容后重试。已有文档不会被删除。",
  KNOWLEDGE_SOURCE_LIMIT_REACHED:"已达到 4 份有效资料上限，请先停用一份资料。",
  KNOWLEDGE_REVISION_IN_PROGRESS:"这份资料已有版本正在处理，请稍后再替换。",
  KNOWLEDGE_CONFLICT:"资料已更新，或相同请求使用了不同内容。请刷新后重试。",
  KNOWLEDGE_DISABLED:"知识库或资料已停用。",
  KNOWLEDGE_NOT_READY:"暂无可预览的正文，请等待处理完成。",
  UPLOAD_NOT_RECORDED:"无法保留上传恢复信息，请先核对待确认的上传和浏览器存储。本次没有提交。",
  UPLOAD_BUSY:"另一页面正在上传，请稍后核对资料。本次没有提交。",
  UPLOAD_CHANGED:"原上传记录已变化，请重新核对资料。本次没有提交。",
  UPLOAD_MISMATCH:"文件或资料名称与原上传不一致，请重新选择。",
  KNOWLEDGE_INVALID_REQUEST:"请检查名称、文件类型及大小，文件与请求总大小须小于 10 MiB。",
  PERMISSION_DENIED:"当前身份没有知识库管理或读取权限。",
  ORGANIZATION_CONTEXT_CHANGED:"企业已变化，请重新确认当前企业。",
  IDENTITY_CONTEXT_CHANGED:"登录身份已变化，请重新登录。",
  OUTCOME_UNKNOWN:"请求结果尚未确认。",
 };
 return messages[code]??"暂时无法读取知识库，请稍后重试。";
}
const stateLabels:Record<string,string>={ADMITTED:"等待保存",OBJECT_STORED:"等待处理",PROCESSING:"处理中",AVAILABLE:"可用",PARTIAL:"部分提取",FAILED:"处理失败"};
const reasons:Record<string,string>={UPLOAD_INCOMPLETE:"上传未完成，请重试原上传。",OBJECT_INTEGRITY_FAILURE:"文件校验失败，请重新上传。",CORRUPT_OR_UNSUPPORTED_DOCUMENT:"文件损坏或无法解析，请重新上传。",DOCUMENT_TYPE_MISMATCH:"文件内容与格式不符。",NO_EXTRACTABLE_TEXT:"未提取到正文；扫描件不支持 OCR。",PARSER_RETRIES_EXHAUSTED:"解析服务多次失败，请重新上传。",PARSER_UNAVAILABLE:"解析服务暂时不可用。",TEXT_TRUNCATED:"正文超过 2 MiB，已保留前部分。",INCOMPLETE_EXTRACTION:"部分内容未能完整提取，请检查预览。"};
function date(value:string){return new Date(value).toLocaleString("zh-CN",{year:"numeric",month:"2-digit",day:"2-digit",hour:"2-digit",minute:"2-digit"});}
type ReplacementTarget = {id:string; version:number; revisionId?:string};
function processingRevision(source:KnowledgeSource) {
 return !!source.latestRevision && ["ADMITTED","OBJECT_STORED","PROCESSING"].includes(source.latestRevision.state);
}
function isAuthorityFailure(error:unknown):error is KnowledgeError{return error instanceof KnowledgeError && ([401,403].includes(error.status) || ["IDENTITY_CONTEXT_CHANGED","ORGANIZATION_CONTEXT_CHANGED"].includes(error.code));}
function KnowledgeContent({scope,baseId}:{scope:KnowledgeScope;baseId?:string}) {
 const client=useQueryClient(),context=useWorkbenchContext();
 // The verified current-organization roles include configured admin overrides.
 // Ordinary controls follow the same admin boundary as KnowledgeManage; the
 // server still authorizes every write with a fresh organization grant.
 const canManage=context.permissions.includes("workbench.knowledge.manage");
 const canRead=context.permissions.includes("workbench.knowledge.read");
 const [page,setPage]=useState(1),[name,setName]=useState(""),[file,setFile]=useState<File|null>(null),[sourceName,setSourceName]=useState(""),[preview,setPreview]=useState<KnowledgeSource|null>(null),[intent,setIntent]=useState<Intent|null>(null),[message,setMessage]=useState("");
 const [editing,setEditing]=useState<"new" | {id:string; version:number} | null>(null);
 const [replacement,setReplacement]=useState<ReplacementTarget|null>(null);
 const {pending,withUpload,forget,verified}=usePendingUpload(scope,baseId);
 const [checkingUpload,setCheckingUpload]=useState(false);
 const createSlot="knowledge-create:"+JSON.stringify([scope.userId,scope.organizationId]);
 const [retained,setRetained]=useState(false);
 const creationAccess=useRef<AbortController|null>(null);
 const fileInput=useRef<HTMLInputElement>(null);
 const clearFile=()=>{setFile(null);if(fileInput.current)fileInput.current.value="";};
 const key=["knowledge",scope.userId,scope.organizationId];
 const [authorityError,setAuthorityError]=useState<KnowledgeError|null>(null),[readAttempt,setReadAttempt]=useState(0);
 const readable=canRead && !authorityError && !context.error && !context.blockingError && !context.isLoading && !context.isSwitching;
 useLayoutEffect(()=>{
  if(!readable||!canManage)return;
  const access=new AbortController();
  creationAccess.current=access;
  if(baseId)return()=>access.abort();
  const refresh=()=>setRetained(hasCreation(createSlot));
  queueMicrotask(refresh);
  window.addEventListener("storage",refresh);
  return()=>{access.abort();window.removeEventListener("storage",refresh);};
 },[readable,canManage,baseId,createSlot,context.effectiveMemberId]);
 const rolesKey=JSON.stringify([...context.permissions].sort());
 const readKey=useMemo(()=>["knowledge",scope.userId,scope.organizationId,"read",rolesKey,readAttempt],[scope.userId,scope.organizationId,rolesKey,readAttempt]);
 // Authorization changes create fresh read observers and cancel old in-flight
 // responses. The write intent remains scoped to the same identity/org.
 useEffect(()=>()=>{void client.cancelQueries({queryKey:readKey});client.removeQueries({queryKey:readKey});},[client,readKey]);
 // A query-key change must not erase an observed authorization failure. Keep
 // the fence until explicit context confirmation starts entirely fresh reads.
 useEffect(()=>{if(!readable){void client.cancelQueries({queryKey:readKey});client.removeQueries({queryKey:readKey});}},[readable,client,readKey]);
 const read=async <T,>(path:string,schema:z.ZodType<T>,signal:AbortSignal)=>{try{return await knowledgeRequest(scope,path,schema,{signal});}catch(error){if(!signal.aborted && isAuthorityFailure(error))setAuthorityError(error);throw error;}};
 const list=useQuery({queryKey:[...readKey,"bases",page],queryFn:({signal})=>read("knowledge-bases?page="+page+"&pageSize=20",basesSchema,signal),enabled:readable && !baseId,retry:false,gcTime:0});
 const base=useQuery({queryKey:[...readKey,"base",baseId],queryFn:async({signal})=>{
  const result=await read("knowledge-bases/"+baseId,baseSchema,signal);
  if(result.id!==baseId)throw new KnowledgeError("INVALID_UPSTREAM_RESPONSE");
  return result;
 },enabled:readable && !!baseId,retry:false,gcTime:0,refetchInterval:5000});
 const sources=useQuery({queryKey:[...readKey,"sources",baseId],queryFn:async({signal})=>{
 const result=await read("knowledge-bases/"+baseId+"/sources",sourcesSchema,signal);
 if(result.items.some(source=>source.knowledgeBaseId!==baseId) || new Set(result.items.map(s=>s.id)).size!==result.items.length)throw new KnowledgeError("INVALID_UPSTREAM_RESPONSE");return result;
 },enabled:readable && !!baseId && base.data?.state==="ACTIVE",retry:false,gcTime:0,refetchInterval:5000});
 const active=base.data?.state==="ACTIVE";
 const currentBase = base.data && base.data.id === baseId && active && !base.error ? base.data : undefined;
 const currentSources=readable && active && !base.error && !sources.error ? sources.data?.items : undefined;
 const uploadSources=useRef(currentSources);
 useLayoutEffect(()=>{uploadSources.current=currentSources;},[currentSources]);
 const currentPreview=preview ? currentSources?.find(s=>s.id===preview.id && s.state==="ACTIVE" && s.currentReadableRevision?.id===preview.currentReadableRevision?.id) : undefined;
 // Keep replacement mode even if the target disappears. A pending retry owns its original request.
 const currentReplacement=replacement && currentSources?.find(source=>
  source.id===replacement.id && source.version===replacement.version &&
  source.latestRevision?.id===replacement.revisionId && source.state==="ACTIVE" && !processingRevision(source)
 );
 const text=useQuery({queryKey:[...readKey,"preview",currentPreview?.id,currentPreview?.currentReadableRevision?.id],queryFn:async({signal})=>{
 const revision=currentPreview!.currentReadableRevision!.id;
 const result=await read("knowledge-sources/"+currentPreview!.id+"/revisions/"+revision+"/preview",previewSchema,signal);
 if(result.revisionId!==revision)throw new KnowledgeError("INVALID_UPSTREAM_RESPONSE");return result;
 },enabled:readable && !!currentPreview && base.data?.state==="ACTIVE",retry:false,gcTime:0,staleTime:0,refetchInterval:5000});
 const mutation=useMutation({mutationKey:[...key,"mutation"],gcTime:0,retry:false,mutationFn:async(command:Intent)=>{
  const result=await knowledgeRequest(scope,command.path,resultSchema,command.init);
  if(!matchesKnowledgeResult(command.action,result))throw new KnowledgeError("OUTCOME_UNKNOWN");
  return result;
 },onSuccess:async(result,command)=>{
 if(command.action.kind==="disableBase" || command.action.kind==="disableSource")notifyKnowledgeDisabled();
 if(command.action.kind==="upload")forget(command.key);
 setIntent(null);setMessage(result.revision?.state==="ADMITTED"?"上传请求已受理，文件保存情况待核实。":"操作已保存。");setEditing(null);setName("");clearFile();setSourceName("");setReplacement(null);setPreview(null);
 if(result.knowledgeBase && baseId)client.setQueryData([...readKey,"base",baseId],result.knowledgeBase);
 await client.invalidateQueries({queryKey:key});
 },onError:async(error,command)=>{
  const deniedRetry=command.unconfirmed && (isAuthorityFailure(error)||error instanceof KnowledgeError&&error.status===429);
  const unknown=deniedRetry || error instanceof KnowledgeError && (error.code==="OUTCOME_UNKNOWN" || error.status>=500);
  if(!unknown&&command.action.kind==="upload")forget(command.key);
  const mismatch=command.unconfirmed&&command.action.kind==="upload"&&error instanceof KnowledgeError&&error.code==="KNOWLEDGE_CONFLICT";
  setMessage(deniedRetry?errorMessage(error)+" 原请求结果仍未确认。":mismatch?"文件或资料版本与原上传不一致，请核对后选择原文件。":errorMessage(unknown?new KnowledgeError("OUTCOME_UNKNOWN"):error));
  setIntent(unknown?{...command,unconfirmed:true}:null);
  // A successful metadata read cannot undo a denied write. Confirm the
  // original identity and organization before exposing any retry details.
  if(isAuthorityFailure(error))setAuthorityError(error);
  else void client.invalidateQueries({queryKey:key});
 }});
 const registerSwitchGuard=context.registerOrganizationSwitchGuard;
 useEffect(()=>registerSwitchGuard(()=>!checkingUpload && !mutation.isPending && !intent),[registerSwitchGuard,checkingUpload,mutation.isPending,intent]);
 const busy=checkingUpload || mutation.isPending || !!intent;
 const submit=(command:Intent)=>{
  if(command.action.kind==="upload"){
   const access=creationAccess.current,input=command.action.input;
   const current=()=>{
    const items=uploadSources.current;
    if(!access||access.signal.aborted||!items)return false;
    if(input.admittedRevision)return items.some(s=>s.latestRevision?.id===input.admittedRevision && s.state==="ACTIVE" && s.updatedBy===scope.userId);
    if(!input.target)return command.unconfirmed || items.filter(s=>s.state==="ACTIVE").length<4;
    const target=items.find(s=>s.id===input.target?.sourceId);
    return target?.state==="ACTIVE" && (command.unconfirmed ||
      target.version===input.target.version && target.latestRevision?.id===replacement?.revisionId && !processingRevision(target));
   };
   setCheckingUpload(true);
   void withUpload(input,command.unconfirmed,current,async()=>{
    setIntent(command);
    await mutation.mutateAsync(command).catch(()=>{}); // The mutation owns receipt handling.
   }).catch(error=>{
    setMessage(errorMessage(error));
    if(error instanceof KnowledgeError&&error.code==="UPLOAD_CHANGED"){
     setIntent(null);clearFile();setSourceName("");setReplacement(null);
    }
   }).finally(()=>setCheckingUpload(false));
   return;
  }
  if(command.action.kind!=="create"){mutation.mutate(command);return;}
  // The original POST checks the receipt under the owner's transaction lock
  // before creating. Never send it on page load or on a storage event.
  const access=creationAccess.current;
  if(!access){setMessage("请重新确认当前权限。");if(!command.unconfirmed)setIntent(null);return;}
  void withCreation(createSlot,command.action.name.trim(),command.key,command.unconfirmed,async marker=>{
   const original={...command,key:marker.key,unconfirmed:marker.replay,
    init:{...command.init,headers:{...command.init.headers,"Idempotency-Key":marker.key}}};
   setIntent(original);
   try{await mutation.mutateAsync(original);}
   catch(error){
    if(!marker.replay&&error instanceof KnowledgeError&&error.status<500&&error.code!=="OUTCOME_UNKNOWN")marker.clear();
    return; // The mutation owns the error and retry UI.
   }
   marker.clear();
  },access.signal).catch(error=>{
   if(error instanceof CreationBlocked){
    setMessage(error.message);
    if(!command.unconfirmed)setIntent(null);
   }else setMessage("请检查浏览器存储，并核对原创建结果。");
  }).finally(()=>setRetained(hasCreation(createSlot)));
 };
 const run=(action:KnowledgeAction,retry=false)=>{
  if(busy || !readable || !canManage)return;
  const command=knowledgeIntent(action,retry);
  if(action.kind!=="upload")setIntent(command);
  setMessage("");submit(command);
 };
 const disable=(source?:KnowledgeSource)=>{
  if(!currentBase)return;
  const action:KnowledgeAction=source ? {kind:"disableSource",base:currentBase,source} : {kind:"disableBase",base:currentBase};
  const content=source?"此资料正文":"库内所有资料正文";
  if(window.confirm(`确认${disableDescription(action)}？停用后将无法读取${content}，且无法恢复。`))run(action);
 };
 const selectedCount=currentSources?.filter(s=>s.state==="ACTIVE").length;
 const canAdd=selectedCount!==undefined && selectedCount<4;
 const uploadName=replacement ? currentReplacement?.name : sourceName;
 const unresolved=!pending.ready||!!pending.command;
 const uploadDisabled=busy || unresolved || uploadName===undefined || (!replacement && !canAdd);
 const sendUpload=(input:Upload,retry=false)=>{
  if(!currentBase||!currentSources)return;
  run({kind:"upload",base:currentBase,input},retry);
 };
 const recovery={
  scope,busy,retry:(input:Upload)=>sendUpload(input,true),
  onReadError:(e:unknown)=>{if(isAuthorityFailure(e))setAuthorityError(e);},
  onVerified:(receipt:UploadReceipt)=>{
   void verified(receipt.key).catch(()=>setMessage(errorMessage(new KnowledgeError("UPLOAD_NOT_RECORDED",400))));
   setMessage(receipt.canRestore?"已核对原请求。请在对应资料下恢复原上传。":"已核对原上传记录，无需再次提交。请查看当前资料状态。");
   void client.invalidateQueries({queryKey:key});
  },
 };
 const upload=()=>{
 if(uploadDisabled || !file || !baseId || file.size===0 || file.size>maxUploadFileBytes)return;
 sendUpload({key:crypto.randomUUID(),file,name:uploadName.trim(),target:replacement?{sourceId:replacement.id,version:replacement.version}:undefined});
 };

 const listError=!baseId && list.error, detailError=baseId && base.error;
 const retryId=useId();
 const refreshAccess=async()=>{const next=await context.retry();if(next?.user.id===scope.userId && next.effectiveOrganizationId===scope.organizationId){setReadAttempt(value=>value+1);setAuthorityError(null);}};
 const checking=baseId ? base.isFetching || sources.isFetching : list.isFetching;
 const authorized=readable && canManage;
 const summary=intent && authorized && !checking && !listError ? retrySummary(intent.action,currentBase,currentSources) : undefined;
 const notice=message?<Card className="knowledge-notice" role={mutation.isError?"alert":"status"}>
   <div className="min-w-0 space-y-1 [overflow-wrap:anywhere]">
    <p>{message}</p>
    {intent && !mutation.isPending && <p id={retryId}>{!authorized?"请恢复原企业的知识库读取和管理权限后再核对。":
      checking?"正在核对原操作。":summary??"暂时无法核对原知识库或资料，已暂停重试。请等待状态更新或联系管理员核对。"}</p>}
   </div>
   {intent && !mutation.isPending && summary?<Button disabled={checkingUpload} aria-describedby={retryId} onClick={()=>submit(intent)}>重试同一次操作</Button>:null}
   {intent && readable && !canManage?<Button variant="outline" onClick={()=>void refreshAccess()}>重新确认权限</Button>:null}
 </Card>:null;
 if(!readable){
  const state = <>{notice}<ConsoleState kind="unavailable" title={canRead?errorMessage(authorityError):"当前身份没有知识库读取权限"}><Button onClick={()=>void refreshAccess()}>重新确认</Button></ConsoleState></>;
  return baseId ? <ConsolePage className={workbenchViewPage} title="我的知识库（当前企业）" description={description} breadcrumbs={mineBreadcrumbs}>
    <KnowledgeNavigation current="mine" enterpriseAvailable/>{state}
  </ConsolePage> : <KnowledgeListLayout view="mine" enterpriseAvailable>{state}</KnowledgeListLayout>;
 }
 const rename = editing && editing !== "new" ? editing : null;
 const stale = !!rename && (!currentBase || currentBase.version !== rename.version || currentBase.id !== rename.id);
 const canSave = !busy && !stale && !!name.trim() && [...name.trim()].length <= 120;
 const actions=canManage?(!baseId?
   <Button onClick={()=>setEditing("new")} disabled={busy}>创建知识库</Button>
   :active?<Button variant="outline" disabled={busy || !!editing || !currentBase} onClick={()=>{
     if (!currentBase) return;
     setName(currentBase.name);
     setEditing({id:currentBase.id, version:currentBase.version});
   }}>编辑名称</Button>:undefined):undefined;
 const content=<>
 {notice}
 {!baseId&&canManage&&retained&&!busy&&<p role="status">有创建请求待核实。请用原名称保存，系统会先核对原结果，尚未创建时将继续创建。</p>}
 {editing && canManage?<Card className="knowledge-form"><form onSubmit={e=>{
   e.preventDefault();
   if(!canSave)return;
   if (editing === "new") run({kind:"create",name});
   else if(currentBase)run({kind:"rename",base:currentBase,name});
 }}>
 <label htmlFor="knowledge-name">知识库名称</label><Input id="knowledge-name" value={name} onChange={e=>setName(e.target.value)} required disabled={busy} placeholder="例如：品牌资料" />
 {stale && !busy && <p className="knowledge-reason break-all" role="alert">
   {currentBase ? "名称已更新为“"+currentBase.name+"”。你的输入已保留，请核对后继续编辑。"
    : base.data && !active ? "知识库已停用，无法保存名称。你的输入已保留。"
    : "暂时无法核对知识库状态。你的输入已保留，请重新读取后再保存。"}
 </p>}
 <div className="knowledge-actions">
  {stale && !busy && currentBase && <Button type="button" variant="outline" onClick={()=>{
    setEditing({id:currentBase.id, version:currentBase.version});
    setMessage("");
  }}>按最新版本继续编辑</Button>}
  <Button type="submit" disabled={!canSave}>保存</Button>
  <Button variant="outline" disabled={busy} onClick={()=>setEditing(null)}>取消</Button>
 </div></form></Card>:null}
 {listError || detailError?<ConsoleState kind="error" title={errorMessage(listError||detailError)}><Button onClick={()=>void (baseId?base.refetch():list.refetch())}>重新读取</Button></ConsoleState>:null}
 {!baseId?<>
 {list.isPending?<ConsoleState kind="loading" title="正在读取知识库" />:null}
 {list.data?.items.length===0?<ConsoleState kind="empty" title="当前企业还没有知识库">{canManage?"创建知识库后上传企业资料，处理完成后即可预览正文。":"管理员创建知识库并上传企业资料后，即可在此预览正文。"}</ConsoleState>:null}
 <div className="knowledge-grid">{list.data?.items.map(item=><Card className="knowledge-base-card" key={item.id}><h2>{item.name}</h2><p className="console-description">更新于 {date(item.updatedAt)}</p><p className="console-description">更新人：{item.updatedBy}</p><div className="knowledge-actions"><span className="knowledge-status" data-state={item.state}>{item.state==="ACTIVE"?"启用中":item.state==="DISABLING"?"正在停用":"已停用"}</span><Button asChild><Link href={root+"/"+item.id} prefetch={false}>打开知识库</Link></Button></div></Card>)}</div>
 {list.data?<div className="knowledge-pagination"><Button variant="outline" disabled={page===1} onClick={()=>setPage(v=>v-1)}>上一页</Button><span>第 {page} 页 · 共 {list.data.pagination.total} 个</span><Button variant="outline" disabled={page*20>=list.data.pagination.total} onClick={()=>setPage(v=>v+1)}>下一页</Button></div>:null}
 </>:<>
 {base.isPending?<ConsoleState kind="loading" title="正在读取知识库" />:null}
 {base.data && !active?<ConsoleState kind="unavailable" title={base.data.state==="DISABLING"?"知识库正在停用":"知识库已停用"}>资料正文已停止读取。</ConsoleState>:null}
 {base.data && canManage?<OriginalFileHistory baseId={baseId} active={active} scope={scope} readKey={readKey}
 onAuthorityError={error=>{if(isAuthorityFailure(error))setAuthorityError(error);}} />:null}
 {active?<Card className="knowledge-sources"><div className="knowledge-panel-header"><div><h2>资料与处理状态</h2><p className="console-description">{selectedCount===undefined?"有效资料数量待确认":`有效资料 ${selectedCount}/4`} · 只预览当前可读版本</p></div>{canManage?<div className="knowledge-actions"><Button variant="outline" disabled={busy || !currentBase} onClick={()=>disable()}>停用知识库</Button><Button disabled={busy || unresolved || !canAdd} onClick={()=>{setReplacement(null);clearFile();setEditing(null);document.getElementById("knowledge-upload")?.focus();}}>上传资料</Button></div>:null}</div>
 {canManage&&pending.error&&<p role="alert">无法读取原上传记录，请恢复浏览器存储后核对。</p>}
 {canManage&&!intent&&!mutation.isPending&&currentSources&&pending.command&&<UploadRecovery key={pending.command.key} {...recovery} baseId={baseId} pending={pending.command}/>}
 {canManage?<div className="knowledge-upload"><label htmlFor="knowledge-upload">{currentReplacement?"替换："+currentReplacement.name:replacement?"替换资料":"上传新资料"}</label><input id="knowledge-upload" ref={fileInput} type="file" accept=".txt,.md,.markdown,.pdf,.docx" disabled={uploadDisabled} onChange={e=>{const selected=e.target.files?.[0]??null;setFile(selected);if(!replacement)setSourceName([...selected?.name??""].slice(0,120).join(""));}} />
 {replacement && !currentReplacement && !busy?<p className="knowledge-reason" role="status">原资料已更新或暂时无法替换。请核对列表后重新选择资料，或取消替换。</p>:null}
 {!replacement?<><label htmlFor="knowledge-source-name">资料名称</label><Input id="knowledge-source-name" disabled={busy} value={sourceName} onChange={e=>setSourceName(e.target.value)} placeholder="最多 120 个字符" /></>:null}
 <span className="console-description">文件与请求总大小不超过 10 MiB，每次一份资料。</span>{file && file.size>maxUploadFileBytes?<p className="knowledge-reason" role="alert">文件接近大小上限，请缩小一点后上传。</p>:null}<div className="knowledge-actions"><Button disabled={uploadDisabled || !file || file.size===0 || file.size>maxUploadFileBytes || !replacement && (!sourceName.trim() || [...sourceName.trim()].length>120)} onClick={upload}>{replacement?"提交新版本":"上传并处理"}</Button>{replacement?<Button variant="outline" disabled={busy} onClick={()=>{setReplacement(null);clearFile();}}>取消替换</Button>:null}</div></div>:null}
 {sources.isPending?<ConsoleState kind="loading" title="正在读取资料" />:sources.error?<ConsoleState kind="error" title={errorMessage(sources.error)}><Button onClick={()=>void sources.refetch()}>重新读取</Button></ConsoleState>:sources.data?.items.length===0?<ConsoleState kind="empty" title="尚未上传资料" />:null}
 <div className="knowledge-source-list">{currentSources?.map(source=>{
 const latest=source.latestRevision,readable=source.currentReadableRevision,isActive=source.state==="ACTIVE";
 const incomplete=latest?.state==="FAILED"&&latest.failure==="UPLOAD_INCOMPLETE";
 const recoverable=incomplete||latest?.state==="ADMITTED";
 return <article className="knowledge-source" key={source.id}><div className="knowledge-source-row"><div className="knowledge-source-copy"><h3>{isActive?source.name:source.state==="DISABLING"?"停用中的资料":"已停用资料"}</h3>{isActive && latest?<><p className="console-description">最新版本 v{latest.number} · {latest.filename} · {date(latest.updatedAt)}</p>{readable && readable.id!==latest.id?<p className="console-description">当前仍可读取 v{readable.number}，新版本尚未替换旧正文。</p>:null}<span className="knowledge-status" data-state={latest.state}>{stateLabels[latest.state]}</span>{latest.failure || latest.warning?<p className="knowledge-reason">{reasons[latest.failure??latest.warning??""]??"文件处理未完成，请检查资料后重试。"}</p>:null}</>:null}</div><div className="knowledge-actions">{isActive?<><Button variant="outline" disabled={!readable} onClick={()=>setPreview(source)}>预览{readable && latest && readable.id!==latest.id?"旧版本":""}</Button>{canManage?<><Button variant="outline" disabled={busy || unresolved || processingRevision(source)} onClick={()=>{setReplacement({id:source.id,version:source.version,revisionId:latest?.id});clearFile();document.getElementById("knowledge-upload")?.focus();}}>{incomplete?"改传新版本":"重新上传"}</Button><Button variant="outline" disabled={busy} onClick={()=>disable(source)}>停用</Button></>:null}</>:<span className="knowledge-status">{source.state==="DISABLING"?"正在停用":"已停用"}</span>}</div></div>
  {canManage&&isActive&&incomplete&&<p className="console-description">请优先恢复原上传。改传新版本后，原版本无法继续上传，已预留的存储空间不会自动释放。</p>}
  {canManage&&isActive&&recoverable&&!unresolved&&source.updatedBy===scope.userId&&<UploadRecovery key={latest.id} {...recovery} baseId={baseId} source={source}/>}
  {canManage&&isActive&&incomplete&&source.updatedBy!==scope.userId&&<p>请联系原上传人恢复原文件。</p>}
 </article>;
 })}</div></Card>:null}
 {active && currentPreview?<Card className="knowledge-preview" role="region" aria-label="资料正文预览"><div className="knowledge-panel-header"><h2>{currentPreview.name} · v{currentPreview.currentReadableRevision!.number}</h2><Button variant="outline" onClick={()=>setPreview(null)}>关闭预览</Button></div>{text.isPending?<p role="status">正在读取正文</p>:text.error?<p role="alert">{errorMessage(text.error)}</p>:text.data?<>{text.data.warning?<p className="knowledge-reason">{reasons[text.data.warning]??"正文部分提取，请检查内容。"}</p>:null}<pre>{text.data.text}</pre></>:null}</Card>:null}
 </>}
 </>;
 if(!baseId)return <KnowledgeListLayout view="mine" enterpriseAvailable actions={actions}>{content}</KnowledgeListLayout>;
 return <ConsolePage className={workbenchViewPage} title={base.data?.name??"知识库"} description={description} breadcrumbs={[...mineBreadcrumbs,{label:base.data?.name??"资料"}]} actions={actions}>
   <KnowledgeNavigation current="mine" enterpriseAvailable/>{content}
 </ConsolePage>;
}


function OriginalFileHistory({baseId,active,scope,readKey,onAuthorityError}:{
 baseId:string; active:boolean; scope:KnowledgeScope; readKey:readonly unknown[]; onAuthorityError:(error:unknown)=>void;
}) {
 const [page,setPage]=useState(1);
 const [selected,setSelected]=useState<OriginalFileSummary|null>(null);
 const size=20;
 const history=useQuery({
  queryKey:[...readKey,"original-files",baseId,page],
  queryFn:async({signal})=>{
   try {
    const result=await knowledgeRequest(scope,"knowledge-bases/"+baseId+"/original-files?page="+page+"&pageSize="+size,originalFilesSchema,{signal});
    if(result.knowledgeBaseId!==baseId || result.pagination.page!==page || result.pagination.pageSize!==size)throw new KnowledgeError("INVALID_UPSTREAM_RESPONSE");
    return result;
   }catch(error){if(!signal.aborted)onAuthorityError(error);throw error;}
  },
  retry:false,gcTime:0,
  refetchInterval:query=>query.state.error instanceof KnowledgeError && query.state.error.status===404?false:5000,
 });
 if(history.error instanceof KnowledgeError && history.error.status===404)return null;
 if(!history.data && !history.error)return null;
 const items=history.data?.items.filter(item=>active || item.operationId)??[];
 // Keep the current operation visible if its receipt moves it off this page.
 const pinned=selected && (active || selected.operationId) && !items.some(item=>item.sourceId===selected.sourceId)?selected:null;
 if(!history.error && !items.length && !pinned && page===1)return null;
 const changePage=(next:number)=>{setSelected(null);setPage(next);};
 return <Card className="knowledge-sources">
  <div className="knowledge-panel-header"><h2>已停用资料的原文件</h2>
    <Button variant="outline" disabled={history.isFetching} onClick={()=>void history.refetch()}>刷新原文件状态</Button>
  </div>
  {history.error?<p role="alert">暂时无法更新原文件状态，请稍后刷新。</p>:null}
  <div className="knowledge-source-list">
   {(pinned?[pinned,...items]:items).map(item=><OriginalFileRemoval key={item.sourceId}
     scope={scope} sourceId={item.sourceId} summary={item===pinned?undefined:item}
     selected={item.sourceId===selected?.sourceId} select={()=>setSelected(item)}
     onAuthorityError={onAuthorityError} refresh={()=>void history.refetch()} />)}
  </div>
  {history.data && (page>1 || history.data.pagination.total>size)?<div className="knowledge-pagination">
   <Button variant="outline" disabled={page===1} onClick={()=>changePage(page-1)}>上一页</Button>
   <span>第 {page} 页 · 共 {history.data.pagination.total} 份</span>
   <Button variant="outline" disabled={page*size>=history.data.pagination.total} onClick={()=>changePage(page+1)}>下一页</Button>
  </div>:null}
 </Card>;
}
