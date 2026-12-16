"use client";

import {useEffect,useRef,useState} from "react";
import {Button} from "@/components/ui/button";
import {ModelRouteError,modelRouteRequest,type ModelRouteScope} from "@/lib/api/model-route-pricing";
import {openAIQueryModel,providerResult,type ManagedConnection,type ProviderOperations,type ProviderResult} from "@/lib/contracts/channel-credentials";
import {routeFact} from "@/lib/contracts/model-route-pricing";
import styles from "./model-route-pricing.module.css";

const labels:Record<ProviderResult["status"],string>={
 configured:"已核对启用状态、Key 版本、服务地址与适配器。", "metadata-only":"已核对启用状态、Key 版本和服务地址。当前用途的适配条件尚未确认。",
 mismatch:"服务地址或渠道与原登记不一致，请检查连接。",disabled:"渠道已停用。","missing-key":"请先保存 API Key。",
 unsupported:"当前渠道尚未支持读取目录。",denied:"没有读取目录的权限。",throttled:"目录请求受限，请稍后再试。",
 unavailable:"暂时无法获取目录。",timeout:"本次读取超时，未确认结果。",unconfirmed:"目录格式或大小不符合要求，未导入。",
 partial:"仅显示提供方返回的这一页。",listed:"已读取提供方目录。",empty:"本次目录为空，已登记型号保持不变。",
};

function fixedProviderModel(template?:string){
 if(template==="openai-responses-v1")return "gpt-6.2-sol";
 if(template==="bailian-responses-v1")return "qwen4-max";
 if(template==="openai-mini-v1"||template==="openai-compatible-mini-v1")return openAIQueryModel;
}

type Props={
 scope:ModelRouteScope;member:string;connection:ManagedConnection;platform?:boolean;operations:ProviderOperations;
 registered:string[];disabled:boolean;onPick?:(models:string[])=>void;
};

export function ProviderTools(props:Props){
 const {scope,connection,member,operations,platform}=props;
 const session=JSON.stringify([scope.userId,scope.organizationId,member,platform,connection.connectionId,connection.revision,connection.registration?.revision,operations]);
 return <ProviderSession key={session} {...props}/>;
}

function ProviderSession({scope,member,connection,platform,operations,registered,disabled,onPick}:Props){
 const [busy,setBusy]=useState<"check"|"list">();
 const [check,setCheck]=useState<ProviderResult>();
 const [page,setPage]=useState<ProviderResult>();
 const [error,setError]=useState("");
 const [search,setSearch]=useState("");
 const [picked,setPicked]=useState<string[]>([]);
 const request=useRef<AbortController|null>(null);
 useEffect(()=>()=>request.current?.abort(),[]);
 const template=connection.registration!.template;
 const fixed=fixedProviderModel(template);
 const canRead=!!operations&&!!member;
 const available=canRead&&operations.directoryTemplates.includes(template);
 const reason=!canRead?"当前账号或服务未开放配置检查和目录读取。":
  !connection.enabled?"渠道已停用，不能向提供方发送请求。":!connection.keyPresent?"请先保存 API Key。":
  !available?"当前渠道尚未开放目录读取。":"";
 const chosen=picked.filter(model=>!registered.includes(model));
 async function inspect(list:boolean){
  if(request.current||disabled||!canRead||list&&reason)return;
  const controller=new AbortController();request.current=controller;
  setBusy(list?"list":"check");setError("");
  if(list){setPage(undefined);setPicked([]);setSearch("")}else setCheck(undefined);
  try{
   const path=(platform?"/platform-channels/":"/managed-channels/")+connection.connectionId+(list?"/model-directory":"/configuration-check");
   const reply=await modelRouteRequest(scope,path,providerResult,{method:"POST",headers:{"Content-Type":"application/json"},
    signal:controller.signal,body:JSON.stringify({expectedMemberId:member,expectedRevision:connection.revision})});
   if(controller.signal.aborted)return;
   if(reply.organizationId!==scope.organizationId||reply.actorId!==scope.userId||reply.memberId!==member||
    reply.connectionId!==connection.connectionId||reply.expectedRevision!==connection.revision)throw new Error();
   if(list)setPage(reply.result);else setCheck(reply.result);
  }catch(err){
   if(controller.signal.aborted)return;
   setPage(undefined);setCheck(undefined);
   setError(err instanceof ModelRouteError&&err.status===403?"权限已变化，请重新打开设置。":
    err instanceof ModelRouteError&&err.status===409?"渠道已变更，请刷新后再试。":"暂时无法确认结果，请稍后重试。");
  }finally{if(!controller.signal.aborted)setBusy(undefined);request.current=null}
 }
 const matches=page?.models?.filter(model=>model.toLowerCase().includes(search.trim().toLowerCase()))??[];
 return <section className={styles.modelCard} aria-label="检查连接与读取型号">
  <h3 className={styles.detailTitle}>连接与型号</h3>
  <p>配置检查只核对已保存的设置。读取目录只查询型号，不能证明模型可以回复或已通过用量核验。</p>
  <div className={styles.actions}>
   <Button type="button" variant="outline" disabled={!canRead||disabled||!!busy} onClick={()=>void inspect(false)}>{busy==="check"?"检查中…":"配置检查"}</Button>
   <Button type="button" variant="outline" disabled={!!reason||disabled||!!busy} onClick={()=>void inspect(true)}>{busy==="list"?"读取中…":"获取型号"}</Button>
  </div>
  {reason&&<p>{reason}{onPick&&connection.enabled&&connection.keyPresent?"可手动登记型号。":""}</p>}
  {error&&<p role="alert">{error}</p>}
  {[check,page].map((r,i)=>r&&<p key={i} role="status">{i?"目录":"配置检查"} · {new Date(r.checkedAt).toLocaleString("zh-CN")} · {labels[r.status]}
   {r.retryAfter&&" 请在 "+new Date(r.retryAfter).toLocaleString("zh-CN")+" 后重试。"}</p>)}
  {!!page?.models?.length&&<>
   <label className={styles.field}>搜索本次目录<input type="search" value={search} onChange={event=>setSearch(event.target.value)}/></label>
   <div className={styles.directory}>
    {matches.length===0&&<p>未找到匹配的型号。</p>}
    {matches.map(model=>{
     const reason=registered.includes(model)?"已登记":fixed!==model?"缺少适用的型号模板":!onPick?"当前无法登记":"";
     return <label key={model}><input type="checkbox" disabled={!!reason||disabled||!!busy} checked={chosen.includes(model)}
      onChange={e=>setPicked(e.target.checked?[...chosen,model]:chosen.filter(x=>x!==model))}/>{model} · {reason||"可登记"}</label>
    })}
   </div>
   {onPick&&<Button type="button" disabled={!chosen.length||disabled||!!busy} onClick={()=>onPick(chosen)}>添加勾选项（{chosen.length}）</Button>}
  </>}
 </section>;
}

export type RegistrationOutcome={revision:string}|{failure:string};

export function DraftRegistration({connection,revision:publicationRevision,initial,existing,disabled,register,refresh,close,dynamic=false}:{
 connection:ManagedConnection;revision:string;initial:string[];existing:string[];disabled:boolean;
 register:(model:string,revision:string)=>Promise<RegistrationOutcome>;refresh:(added?:string)=>Promise<void>;close:()=>void;dynamic?:boolean;
}){
 const fixed=dynamic?undefined:fixedProviderModel(connection.registration?.template);
 const [value,setValue]=useState(initial.join("\n"));
 const [rows,setRows]=useState<string[]>([]);
 const [busy,setBusy]=useState(false);
 const stop=useRef(false);
 const running=useRef(false);
 useEffect(()=>()=>{stop.current=true},[]);
 const remaining=(fixed?1:32)-existing.length;
 async function add(revision:string){
  if(disabled||running.current)return;
  running.current=true;setBusy(true);stop.current=false;
  const models=(fixed?[fixed]:value.split(/\r?\n/).map(x=>x.trim()).filter(Boolean));
  const statuses=models.map(()=>"未处理");
  const seen=new Set(existing);
  const report=()=>setRows(models.map((model,i)=>model+" · "+statuses[i]));
  let count=0;
  for(const [i,model] of models.entries()){
   if(stop.current)break;
   if(seen.has(model)){statuses[i]="已存在";continue}
   if(!(dynamic?/^[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}$/.test(model):routeFact.safeParse(model).success&&new TextEncoder().encode(model).length<=128)){statuses[i]="无法登记，请检查型号";continue}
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
  {fixed?<p>型号 {fixed}</p>:<label className={styles.field}>准确型号<textarea rows={4} maxLength={4096} value={value} disabled={busy||!!rows.length} placeholder="每行一个型号，区分大小写" onChange={e=>setValue(e.target.value)}/></label>}
  <p>使用渠道固定的 Responses 文本输入和文本输出。添加后为未开放的草稿，请在型号详情核对能力、价格和用量。</p>
  {!!rows.length&&<div className={styles.directory} role="status">{rows.map((row,i)=><p key={i}>{row}</p>)}</div>}
  <div className={styles.actions}>
   {!rows.length&&<Button disabled={disabled||busy||remaining<=0||!fixed&&!value.trim()} onClick={()=>void add(publicationRevision)}>{dynamic?"添加型号":"添加为草稿"}</Button>}
   {busy?<Button variant="outline" onClick={()=>{stop.current=true}}>停止后续添加</Button>:<Button variant="outline" onClick={close}>{rows.length?"完成":"取消"}</Button>}
  </div>
 </div>
}
