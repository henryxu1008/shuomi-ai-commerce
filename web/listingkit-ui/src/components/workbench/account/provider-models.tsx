"use client";

import {useEffect,useRef,useState,type ReactNode} from "react";
import {Boxes,LayoutGrid,Settings2,ShieldCheck} from "lucide-react";
import {Button} from "@/components/ui/button";
import {ModelRouteError,modelRouteRequest,type ModelRouteScope} from "@/lib/api/model-route-pricing";
import {openAIQueryModel,isPlatformTextSetupTemplate,providerResult,type ManagedConnection,type ProviderOperations,type ProviderResult} from "@/lib/contracts/channel-credentials";
import {documentedProviderServices} from "@/lib/contracts/provider-services";
import {routeFact} from "@/lib/contracts/model-route-pricing";
import {platformTextModelId} from "@/lib/contracts/platform-model-channels";
import {PlatformTextDirectoryPicker,ProviderDirectoryDialog,ProviderDirectoryPicker,useDirectoryRequest,type EnrolledModel} from "./provider-directory";
import {BailianDirectoryPicker} from "./bailian-directory-picker";
import styles from "./model-route-pricing.module.css";
import workspace from "./provider-model-workspace.module.css";

const labels:Record<ProviderResult["status"],string>={
 configured:"已核对启用状态、密钥版本、服务地址与连接方式。", "metadata-only":"已核对启用状态、密钥版本和服务地址。当前用途的适配条件尚未确认。",
 mismatch:"服务地址或渠道与原登记不一致，请检查连接。",disabled:"渠道已停用。","missing-key":"请先保存服务密钥。",
 unsupported:"当前渠道尚未开放型号查询。",denied:"当前密钥没有读取型号目录的权限，请核对服务商账号和授权。",
 throttled:"查询过于频繁，请稍后再试。",unavailable:"暂时无法读取型号，请稍后重试。",timeout:"读取超时，请稍后重试。",
 unconfirmed:"无法确认服务商返回的内容，请稍后重试。",
 partial:"只显示本次返回的部分公开型号，未列出不代表账号没有权限。",
 listed:"仅列出账号可见的公开型号，不会自动启用。",
 empty:"没有可展示的公开型号，已登记的设置保持不变。",
 "directory-authorization-stale":"密钥已更新，请由平台维护人员恢复型号查询权限。已登记的型号不受影响。",
 "directory-authentication-rejected":"OpenAI 未接受当前密钥，请核对该密钥是否仍有效。",
 "directory-permission-denied":"当前密钥无权读取型号目录，请核对 OpenAI 项目的型号读取权限。",
 "directory-network-error":"服务器暂时无法连接 OpenAI，请检查网络后再试。",
};

export function fixedProviderModel(template?:string){
 if(template==="openai-responses-v1")return "gpt-6.2-sol";
 if(template==="bailian-responses-v1")return "qwen4-max";
 if(template==="openai-mini-v1"||template==="openai-compatible-mini-v1")return openAIQueryModel;
}

type Props={
 scope:ModelRouteScope;member:string;connection:ManagedConnection;platform?:boolean;operations:ProviderOperations;
 compact?:boolean;registered:EnrolledModel[];disabled:boolean;
 mode?:"all"|"directory"|"settings"|"account-check"|"picker"|"platform-toolbar"|"toolbar-check";credentialActions?:ReactNode;localRegistration?:boolean;directoryInRegistration?:boolean;
 selected?:ReadonlySet<string>;onChooseModel?:(model:string)=>void;consumeDirectoryRequest?:()=>void;onDirectoryChange?:(state:"loading"|"loaded"|"failed")=>void;
};

export function ProviderTools(props:Props){
 const {scope,connection,member,operations,platform,disabled}=props;
 // The dialog and its request are private to a single settings view. A role,
 // credential or account change must discard both, even on an unchanged URL.
 const session=JSON.stringify([scope.userId,scope.organizationId,member,platform,disabled,
  connection.organizationId,connection.connectionId,connection.revision,connection.registration,connection.enabled,
  connection.keyPresent,connection.channel,connection.provider,connection.baseUrl,connection.region,operations]);
 return <ProviderSession key={session} {...props}/>;
}

function ProviderSession({scope,member,connection,platform,operations,registered,disabled,compact,mode="all",credentialActions,localRegistration,directoryInRegistration,selected,onChooseModel,onDirectoryChange,consumeDirectoryRequest}:Props){
 const [busy,setBusy]=useState<"check"|"list">();
 const [check,setCheck]=useState<ProviderResult>();
 const [page,setPage]=useState<ProviderResult>();
 const [error,setError]=useState("");
 const [open,setOpen]=useState(false);
 const [stale,setStale]=useState(false);
 const trigger=useRef<HTMLButtonElement>(null);
 const request=useRef<AbortController|null>(null);
 useEffect(()=>()=>request.current?.abort(),[]);
 useDirectoryRequest(consumeDirectoryRequest,()=>void inspect(true));
 const reg=connection.registration;
 if(!reg&&mode!=="settings"&&mode!=="account-check"&&mode!=="platform-toolbar"&&mode!=="toolbar-check")return null;
 const profile=documentedProviderServices(reg?.template);
 const owner=platform?"platform-model-channel-owner":scope.organizationId;
 const canCheck=!!operations&&!!member&&scope.organizationId!=="platform-model-channel-owner"&&
  connection.organizationId===owner&&reg?.organizationId===owner&&reg.connectionId===connection.connectionId&&!isPlatformTextSetupTemplate(reg.template);
 const target=operations?.directoryTarget,maintenance=operations?.directoryNeedsMaintenance;
 const official=(reg?.template==="openai-mini-v1"||platform&&reg?.template==="openai-responses-v1")&&
  connection.provider==="openai"&&connection.channel==="openai-direct"&&connection.baseUrl==="https://api.openai.com/v1"&&connection.region==="global";
 const available=canCheck&&official&&connection.enabled&&connection.keyPresent&&
  target?.connectionId===connection.connectionId&&target.revision===connection.revision;
 const reason=!connection.enabled?"渠道已停用，不能查询型号。":!connection.keyPresent?"请先保存服务密钥。":
  !official?(directoryInRegistration?"从「添加型号」打开百炼目录。":"此服务商的账号型号暂不能自动查询。"):!canCheck?"当前账号没有查询型号的权限。":
  platform&&maintenance?.connectionId===connection.connectionId&&maintenance?.revision===connection.revision?
   labels["directory-authorization-stale"]:"当前渠道尚未开放型号查询。";
 function close(){
  request.current?.abort();request.current=null;
  setBusy(undefined);setPage(undefined);setOpen(false);if(!stale)setError("");
 }
 async function inspect(list:boolean){
  if(request.current||disabled||stale||!canCheck||list&&!available)return;
  const controller=new AbortController();request.current=controller;
  setBusy(list?"list":"check");setError("");
  if(list){setPage(undefined);setOpen(true);onDirectoryChange?.("loading")}else setCheck(undefined);
  try{
   const path=(platform?"/platform-channels/":"/managed-channels/")+connection.connectionId+(list?"/model-directory":"/configuration-check");
   const reply=await modelRouteRequest(scope,path,providerResult,{method:"POST",headers:{"Content-Type":"application/json"},
    signal:controller.signal,body:JSON.stringify({expectedMemberId:member,expectedRevision:connection.revision})});
   if(controller.signal.aborted)return;
   if(reply.organizationId!==scope.organizationId||reply.actorId!==scope.userId||reply.memberId!==member||
    reply.connectionId!==connection.connectionId||reply.expectedRevision!==connection.revision)throw new ModelRouteError("CONFLICT",409);
   if(list){
    setPage(reply.result);
    onDirectoryChange?.(reply.result.models?.length?"loaded":"failed");
   }else setCheck(reply.result);
  }catch(err){
   if(controller.signal.aborted)return;
   setPage(undefined);setCheck(undefined);if(list)onDirectoryChange?.("failed");
   const status=err instanceof ModelRouteError?err.status:0;
   setStale([401,403,404,409].includes(status));
   setError(status===401?mode==="picker"?"登录状态已失效，请重新登录后再试。":"权限已变化，请重新打开设置。":
    status===403?list&&(mode==="directory"||mode==="picker")?"当前登录账号没有读取此渠道型号的权限。":"权限已变化，请重新打开设置。":
    status===409||status===404?"渠道或读取权限已变更，请刷新后再试。":"暂时无法读取型号目录，请稍后重试。");
  }finally{
   if(request.current===controller){setBusy(undefined);request.current=null}
  }
 }
 const showCheck=canCheck&&mode!=="directory"&&mode!=="picker",showDirectory=!!profile&&mode!=="settings"&&mode!=="account-check";
 if(!showCheck&&!showDirectory&&!credentialActions&&mode!=="platform-toolbar"&&mode!=="toolbar-check")return null;
 const waiting=busy==="list";
 const supported=available&&!localRegistration?fixedProviderModel(reg?.template):undefined;
 const scopeHint=localRegistration?"仅显示账号可见的公开型号。可添加项以当前页面为准，目录可见不代表可以调用。":
  supported?"仅显示账号可见且有公开资料的型号。硕米在此渠道仅支持配置 "+supported+" 的文本服务。":"";
 const message=waiting?"正在读取当前账号的公开型号…":page?
  (page.status==="listed"&&scopeHint?scopeHint:labels[page.status]+(page.status==="partial"?scopeHint:""))+
  (page.retryAfter?" 请在 "+new Date(page.retryAfter).toLocaleTimeString("zh-CN")+" 后重试。":""):reason;
 const checkAction=showCheck&&<Button type="button" variant="outline" disabled={disabled||stale||!!busy}
  title="只核对已保存的设置，不访问服务商" onClick={()=>void inspect(false)}>
  <ShieldCheck size={15} aria-hidden/>{busy==="check"?"检查中…":mode==="toolbar-check"?"核对连接设置":"配置检查"}</Button>;
 if(mode==="picker"){
  const choose=onChooseModel&&available&&!disabled&&!stale&&!waiting?(name:string)=>{
   if(!page?.models?.includes(name)||!platformTextModelId.safeParse(name).success)return;
   onChooseModel(name);
  }:undefined;
  const unavailableReason=!available||disabled||stale?
   (disabled&&available?"渠道设置正在更新，请稍后再试。":reason):undefined;
  return <ProviderDirectoryPicker busy={waiting} attempted={open} availabilityHint={unavailableReason}
   message={unavailableReason??message} error={error}
   result={page} registered={registered} selected={selected} onChooseModel={choose}
   onLoad={()=>{setOpen(true);if(available&&!disabled&&!stale)void inspect(true);}}/>;
 }
 const feedback=<>{!open&&error&&<p role="alert">{error}</p>}
  {check&&<p role="status">配置检查 · {new Date(check.checkedAt).toLocaleString("zh-CN")} · {labels[check.status]}</p>}</>;
 if(mode==="toolbar-check")return <div className={workspace.checkTool}>
  {showCheck?checkAction:<Button type="button" variant="outline" disabled title="此渠道尚无配置检查入口"><ShieldCheck size={15} aria-hidden/>核对连接设置</Button>}
  {!showCheck&&<small>当前渠道未开放配置检查。</small>}{feedback}</div>;
 if(mode==="platform-toolbar")return <div className={workspace.directoryTool}>
  <Button ref={trigger} type="button" disabled={disabled||!available||stale||!!busy} title={available?"读取当前账号的可见型号，不调用模型":reason}
   aria-haspopup="dialog" onClick={()=>void inspect(true)}><Boxes size={15} aria-hidden/>获取模型列表</Button>
  {!available&&<small>{reason}</small>}{feedback}
  {open&&showDirectory&&profile&&reg&&<ProviderDirectoryDialog trigger={trigger} profile={profile} account={reg.name} registered={registered} supported={supported} result={page} error={error} busy={waiting} message={message}
   onRefresh={available&&!stale?()=>void inspect(true):undefined} onClose={close}
   onChooseModel={onChooseModel&&!disabled&&!stale&&!waiting?name=>{if(!page?.models?.includes(name)||!platformTextModelId.safeParse(name).success)return;close();onChooseModel(name)}:undefined}/>}
 </div>;
 if(mode==="account-check")return <div className={workspace.settingActions}>{checkAction}{feedback}</div>;
 if(mode==="settings")return <details className={workspace.channelSettings}>
  <summary><Settings2 aria-hidden size={15}/>渠道设置</summary>
  <div className={workspace.settingActions}>{checkAction}{credentialActions}</div>{feedback}
 </details>;
 return <section className={compact?workspace.tools:styles.modelCard} aria-label={mode==="directory"?"型号目录":"提供方服务与设置"}>
  <div className={styles.actions}>
   {checkAction}
   {showDirectory&&(available?<Button ref={trigger} type="button" variant={mode==="directory"?"ghost":"outline"} disabled={disabled||stale||!!busy}
    aria-haspopup="dialog" title="用已保存的密钥读取公开型号，不调用模型" onClick={()=>void inspect(true)}>
    <Boxes size={15} aria-hidden/>{mode==="directory"?"查看可见型号":"获取型号"}
   </Button>:<Button ref={trigger} type="button" variant={mode==="directory"?"ghost":"outline"} disabled={disabled||!!busy} aria-haspopup="dialog" onClick={()=>setOpen(true)}>
    <LayoutGrid aria-hidden size={15}/>服务类型
   </Button>)}
  </div>
  {mode==="directory"&&!available&&<p>{reason}</p>}
  {feedback}
  {open&&showDirectory&&profile&&reg&&<ProviderDirectoryDialog trigger={trigger} profile={profile} account={reg.name} registered={registered} supported={supported}
   error={error} message={message} result={page} busy={waiting} onClose={close}
   onChooseModel={onChooseModel&&!disabled&&!stale&&!waiting?name=>{if(!page?.models?.includes(name)||!platformTextModelId.safeParse(name).success)return;close();onChooseModel(name)}:undefined}
   onRefresh={available&&!stale?()=>void inspect(true):undefined}/>}
 </section>;
}

export type RegistrationOutcome={revision:string}|{failure:string};

export function textRegistrationOnlyNotice(template?:string,owner?:"enterprise"|"platform"){
 if(template==="platform-grsai-text-setup-v1")return "GRSai 文本型号仅可登记。尚未核实人民币费率和固定上游服务商，暂时不能测试或向企业开放。";
 if(template==="siliconflow-cn-chat-v1")return "硅基流动文本可查看人民币参考价并登记型号。服务商返回的信息无法确认唯一的上游服务商，暂时不能测试或"+(owner==="enterprise"?"选用。":"向企业开放。");
}

export function DraftRegistration({connection,revision:publicationRevision,existing,disabled,register,refresh,close,availableModel,dynamic=false,initialModel="",reservedModel,directory,bailianDraft=false,bailianDirectory,textDirectory,consumeDirectoryRequest}:{
 connection:ManagedConnection;revision:string;existing:string[];disabled:boolean;availableModel?:string;
 register:(model:string,revision:string)=>Promise<RegistrationOutcome>;refresh:(added?:string)=>Promise<void>;close:()=>void;
 dynamic?:boolean;initialModel?:string;reservedModel?:string;bailianDraft?:boolean;
 directory?:Pick<Props,"scope"|"member"|"operations"|"registered">;
 textDirectory?:{scope:ModelRouteScope;member:string;registered:EnrolledModel[];owner?:"enterprise"|"platform"};
 bailianDirectory?:Pick<Props,"scope"|"member">;consumeDirectoryRequest?:()=>void;
}){
 const fixed=dynamic?undefined:availableModel??fixedProviderModel(connection.registration?.template);
 const textNotice=textRegistrationOnlyNotice(connection.registration?.template,textDirectory?.owner);
 const [selection,setSelection]=useState<string[]>(initialModel?[initialModel]:[]);
 const [loading,setLoading]=useState(false);
 const selected=new Set(selection);
 function onDirectoryChange(state:"loading"|"loaded"|"failed"){
  setLoading(state==="loading");
  if(state==="failed")setSelection([]);
 }
 const [rows,setRows]=useState<string[]>([]);
 const [busy,setBusy]=useState(false);
 const stop=useRef(false);
 const running=useRef(false);
 useEffect(()=>()=>{stop.current=true},[]);
 const remaining=fixed?(existing.includes(fixed)?0:1):32-existing.length;
 function chooseFromDirectory(name:string) {
  if(disabled||running.current||rows.length||existing.includes(name)||name===reservedModel)return;
  setSelection(current=>current.includes(name)||current.length>=remaining?current:[...current,name]);
 }
 const models=fixed?[fixed]:selection;
 async function add(revision:string){
  if(disabled||running.current||loading||!models.length||models.length>remaining)return;
  running.current=true;setBusy(true);stop.current=false;
  const statuses=models.map(()=>"未处理");
  const seen=new Set(reservedModel?[...existing,reservedModel]:existing);
  const report=()=>setRows(models.map((model,i)=>model+" · "+statuses[i]));
  let count=0;
  for(const [i,model] of models.entries()){
   if(stop.current)break;
   if(seen.has(model)){statuses[i]="已存在";continue}
   if(!(dynamic?platformTextModelId:routeFact).safeParse(model).success||new TextEncoder().encode(model).length>128){statuses[i]="无法登记，请检查型号";continue}
   if(count>=remaining){statuses[i]="无法登记，渠道已满";continue}
   statuses[i]="正在添加";report();
   const result=await register(model,revision);
   if("failure" in result){statuses[i]=result.failure;break}
   statuses[i]="已添加";seen.add(model);count++;revision=result.revision;
  }
  report();
  try{await refresh(count===1&&models.length===1?models[0]:undefined)}catch{setRows(previous=>[...previous,"无法读取最新列表，请刷新后核对。"])}
  finally{setBusy(false);running.current=false;}
 }
 return <div className={styles.form}>
  <p>{connection.registration?.name} · 还可添加 {remaining} 个型号</p>
  {textDirectory&&!rows.length&&<PlatformTextDirectoryPicker {...textDirectory} paged={bailianDraft} openAI={connection.registration?.template==="openai-mini-v1"}
   connectionId={connection.connectionId} revision={connection.revision} selected={selected}
   onDirectoryChange={onDirectoryChange} consumeDirectoryRequest={consumeDirectoryRequest}
   disabled={disabled||busy} onChooseModel={selected.size<remaining?chooseFromDirectory:undefined}/>}
  {!textDirectory&&dynamic&&directory&&!rows.length&&<ProviderTools {...directory} connection={connection} platform localRegistration mode="picker"
   disabled={disabled||busy} selected={selected} onDirectoryChange={onDirectoryChange} consumeDirectoryRequest={consumeDirectoryRequest}
   onChooseModel={selected.size<remaining?chooseFromDirectory:undefined}/>}
  {!textDirectory&&bailianDraft&&bailianDirectory&&!rows.length&&<BailianDirectoryPicker {...bailianDirectory}
   connectionId={connection.connectionId} revision={connection.revision} existing={existing} selected={selected} onDirectoryChange={onDirectoryChange} consumeDirectoryRequest={consumeDirectoryRequest}
   disabled={disabled||busy} onChooseModel={selected.size<remaining?chooseFromDirectory:undefined}/>}
  {fixed?<p>型号 {fixed}</p>:!!selection.length&&!rows.length&&<ul className={styles.directory} aria-label="已选择的型号">
   {selection.map(name=><li key={name}>{name} <Button type="button" size="sm" variant="ghost"
    disabled={busy||loading||disabled} aria-label={"移除型号 "+name} onClick={()=>setSelection(current=>current.filter(id=>id!==name))}>移除</Button></li>)}
  </ul>}
  <p>{textDirectory?
   textNotice?<>{textNotice} 可按型号分别测试图片生成和编辑。</>:
   (textDirectory.owner==="enterprise"?"从目录选择型号，再点击「添加型号」。添加不会调用模型。测试通过后，可按业务选用。":"添加后点击「测试模型」。测试通过并关联有效参考价后，可设置开放企业。"):
   bailianDraft?(bailianDirectory?"从目录选择型号。添加只保存草稿，不会调用或启用型号。":"当前账号尚未开放百炼目录，暂时无法添加型号。"):
   availableModel?"使用当前 OpenAI 账号。添加只保存型号，不请求 OpenAI，也不会定价或向企业开放。":
   dynamic?"保存在当前账号，不请求供应商、不会产生费用。之后可以在型号详情补齐核验和参考价，再决定是否向企业开放。":"使用已接入的 Responses 文本服务。添加后不可直接使用，请先核对调用、用量和价格。"}</p>
  {!!rows.length&&<div className={styles.directory} role="status">{rows.map((row,i)=><p key={i}>{row}</p>)}</div>}
  <div className={styles.actions}>
   {!rows.length&&<Button disabled={disabled||busy||remaining<=0||loading||!models.length||models.length>remaining} onClick={()=>void add(publicationRevision)}>{availableModel?"添加为草稿":"添加型号"}</Button>}
   {busy?<Button variant="outline" onClick={()=>{stop.current=true}}>停止后续添加</Button>:<Button variant="outline" onClick={close}>{rows.length?"完成":"取消"}</Button>}
  </div>
 </div>
}
