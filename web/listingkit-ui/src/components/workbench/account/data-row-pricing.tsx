"use client";
import {useEffect,useId,useRef,useState} from "react";
import {useQuery} from "@tanstack/react-query";
import {z} from "zod";
import {useWorkbenchContext} from "@/components/providers/workbench-context-provider";
import {Button} from "@/components/ui/button";
import {Card} from "@/components/ui/card";
import {Input} from "@/components/ui/input";
import {ConsolePage,ConsoleState} from "../console/console-page";
import {useResourcePending} from "../resources/resource-pending";
import {dataRowPriceInput,dataRowPriceOffer,dataRowPriceReceipt,dataRowPriceHistory,dataRowPriceRequest,type PriceScope} from "@/lib/api/data-row-pricing";
import { MaintenanceEntryCard } from "./maintenance-entry-card";
const path="/workbench/account/organization/data-row-pricing";
const intentSchema=z.object({key:z.uuid(),input:dataRowPriceInput}).strict();
const money=(v:string)=>{const n=BigInt(v);return `¥${n/BigInt(100)}.${(n%BigInt(100)).toString().padStart(2,"0")}`};
const impact="影响本部署所有企业的新报价。已有有效报价与订单保留原价格。不会自动发放资源或开始采集。";
function PriceChange({input}:{input:z.infer<typeof dataRowPriceInput>}) {
 return <div className="space-y-2 wrap-anywhere">
  <p>原价格版本：{input.expected_version}</p>
  <p>拟发布单价：<strong>{money(input.unit_price_minor)} / 条</strong></p>
  <p className="whitespace-pre-wrap">调整原因：{input.reason}</p>
  <p>{impact}</p>
  {input.unit_price_minor==="0"?<p className="font-medium">零价发布后，企业可按数量免费领取，仍记录订单和条数。</p>:null}
 </div>;
}
export function DataRowPricingEntry() {
  const context = useWorkbenchContext();
  if (!context.permissions.includes("listingkit.platform_admin")) return null;
  return <MaintenanceEntryCard title="数据条数价格" description="管理企业购买数据条数时使用的价格" action="查看价格" href={path} />;
}
export function DataRowPricingPage({expectedUserId}:{expectedUserId:string}){
 const c=useWorkbenchContext(),org=c.effectiveOrganization;
 const allowed=c.permissions.includes("listingkit.platform_admin");
 async function refreshPermissions() {
  const fresh=await c.retry();
  if(!fresh || fresh.user.id!==expectedUserId || fresh.effectiveOrganizationId!==org?.id || fresh.selectionRequired)return null;
  const permissions=fresh.organizations.find(o=>o.id===org?.id)?.permissions;
  return permissions?.includes("listingkit.platform_admin")?permissions.includes("listingkit.admin.write"):null;
 }
 return <ConsolePage title="数据条数价格" description="平台维护当前部署的 DATA_ROW 售价，企业按报价取得条数" breadcrumbs={[{label:"我的账户",href:"/workbench/account"},{label:"企业空间",href:"/workbench/account/organization"},{label:"数据条数价格"}]}>
 {c.isLoading||c.isSwitching?<ConsoleState kind="loading" title="正在确认平台权限"/>:!allowed||!org||c.user?.id!==expectedUserId||c.error||c.blockingError||c.selectionRequired?<ConsoleState kind="error" title="无平台定价权限或当前企业不可用"/>:<DataRowPriceEditor key={JSON.stringify([expectedUserId,org.id,c.effectiveMemberId,c.permissions,c.roles])} scope={{userId:expectedUserId,organizationId:org.id}} refreshPermissions={refreshPermissions} canWrite={c.permissions.includes("listingkit.admin.write")}/>}
 </ConsolePage>
}
type AccessBlock="login"|"read"|"write"|"unverified"|"identity"|"organization"|"organizationAccess";
function accessBlock(error:unknown, action:"read"|"write"="read"):AccessBlock|null {
 if(!error || typeof error!=="object" || !("status" in error))return null;
 if("code" in error) {
  switch(error.code) {
   case "IDENTITY_CONTEXT_CHANGED": return "identity";
   case "ORGANIZATION_CONTEXT_CHANGED":
   case "ORGANIZATION_SELECTION_REQUIRED": return "organization";
   case "ORGANIZATION_ACCESS_DENIED":
   case "ORGANIZATION_ACCESS_REVOKED":
   case "ORGANIZATION_SUSPENDED": return "organizationAccess";
  }
 }
 return error.status===401?"login":error.status===403?action:null;
}
export function DataRowPriceEditor({scope,canWrite,refreshPermissions}:{scope:PriceScope;canWrite:boolean;refreshPermissions?:()=>Promise<boolean|null>}){
 const [denied,setDenied]=useState<AccessBlock|null>(null);
 const lookupId=useId(),retryId=useId();
 const current=useQuery({queryKey:["data-row-pricing",scope],queryFn:({signal})=>dataRowPriceRequest(scope,"",dataRowPriceOffer,{signal}),retry:false,gcTime:0,staleTime:0});
 const history=useQuery({queryKey:["data-row-price-history",scope],queryFn:({signal})=>dataRowPriceRequest(scope,"/history?limit=20",dataRowPriceHistory,{signal}),retry:false,gcTime:0,staleTime:0});
 const readBlock=accessBlock(current.error)??accessBlock(history.error);
 const blocked=readBlock??denied??(current.isError && history.isError?"unverified":null);
 const writable=canWrite && !blocked;
 const pending=useResourcePending({expectedUserId:scope.userId,expectedOrganizationId:scope.organizationId},["data-row-price"],intentSchema);
 const [amount,setAmount]=useState(""),[reason,setReason]=useState(""),[preview,setPreview]=useState<z.infer<typeof dataRowPriceInput>|null>(null),[message,setMessage]=useState(""),[busy,setBusy]=useState(false);
 const active=useRef<AbortController|null>(null),locked=useRef(false);
 useEffect(()=>()=>active.current?.abort(),[]);
 function prepare(){const v=dataRowPriceInput.safeParse({expected_version:current.data?.pricing_version,unit_price_minor:amount,reason});if(v.success){setPreview(v.data);setMessage("")}else setMessage("请输入有效的非负整数分和调整原因。")}
 async function run(action:(signal:AbortSignal)=>Promise<void>, kind:"read"|"write"="read") {
  if(locked.current)return;
  locked.current=true;setBusy(true);setMessage("");
  const c=new AbortController();active.current=c;
  try {await action(c.signal)}
  catch(error) {
   if(c.signal.aborted)return;
   const rejection=accessBlock(error,kind);
   if(rejection) {setDenied(rejection);setPreview(null);return}
   setMessage(error&&typeof error==="object"&&"code"in error&&error.code==="CONFLICT"?"价格版本或原请求发生冲突，请核对当前版本后重新预览。":"发布结果尚未确认，请按原请求核对；不要重新发布。");
  } finally {locked.current=false;if(!c.signal.aborted)setBusy(false)}
 }
 async function recheck() {
  await run(async signal=>{
   // A transport failure while rechecking cannot turn a denial into access.
   setDenied("unverified");
   const writer=await refreshPermissions?.();
   if(signal.aborted||writer===null)return;
   const [price,records]=await Promise.all([current.refetch(),history.refetch()]);
   if(signal.aborted || !price.isSuccess || !records.isSuccess)return;
   setDenied(writer && canWrite ? null:"write");
  });
 }
 async function finish(receipt:z.infer<typeof dataRowPriceReceipt>,intent:z.infer<typeof intentSchema>,signal:AbortSignal){signal.throwIfAborted();if(receipt.actor_id!==scope.userId||receipt.organization_id!==scope.organizationId||receipt.previous_version!==intent.input.expected_version||receipt.offer.unit_price_minor!==intent.input.unit_price_minor||receipt.reason!==intent.input.reason)throw Error("receipt mismatch");pending.clear(intent);setPreview(null);setMessage(`已发布价格版本 ${receipt.offer.pricing_version}；发布回执 ${receipt.id}`);await Promise.all([current.refetch(),history.refetch()])}
 async function publish(intent?:z.infer<typeof intentSchema>){if(!writable||!pending.ready||!preview&&!intent)return;const command=intent??{key:crypto.randomUUID(),input:preview!};await run(async signal=>{pending.persist(command);try{const receipt=await dataRowPriceRequest(scope,"/publish",dataRowPriceReceipt,{body:command.input,idempotencyKey:command.key,signal});await finish(receipt,command,signal)}catch(error){signal.throwIfAborted();if(error&&typeof error==="object"&&"code"in error&&["CONFLICT","INVALID_REQUEST"].includes(String(error.code))){pending.clear(command);setPreview(null);await current.refetch()}throw error}},"write")}
 async function recover(){const command=pending.command;if(!command||blocked && blocked!=="write")return;await run(async signal=>{const receipt=await dataRowPriceRequest(scope,`/receipts/${encodeURIComponent(command.key)}`,dataRowPriceReceipt,{signal});await finish(receipt,command,signal)})}
 const accessNotice=blocked && <div className="space-y-2">
  <p role="alert">{{
   login:"登录状态失效，请重新登录后核对权限。",
   identity:"登录身份已变化，请恢复原身份后核对权限。",
   organization:"当前企业已变化或尚未选择，请返回原企业后核对权限。",
   organizationAccess:"当前无法访问原企业，请先恢复企业访问权限。",
   read:"平台定价访问被拒绝，请核对当前身份和权限。",
   write:"当前没有发布权限，仍可查询原发布回执。",
   unverified:"尚未确认平台定价权限，请稍后重新核对。",
  }[blocked]}
   {pending.command?"原请求已保留，发布结果仍待核实。":null}</p>
  <Button disabled={busy} onClick={()=>void recheck()}>重新核对权限</Button>
 </div>;
 if(blocked && blocked!=="write")return accessNotice;
 if(!current.isFetchedAfterMount || !history.isFetchedAfterMount)return <p role="status">正在核对平台定价权限…</p>;
 return <div className="space-y-4">
 {accessNotice}
 <Card className="p-5 space-y-3"><h2>当前部署售价</h2>{current.data?<><p>{money(current.data.unit_price_minor)} / 条</p><p>版本：{current.data.pricing_version}</p><p>每单数量：{current.data.min_quantity}–{current.data.max_quantity} 条</p></>:<p role="status">{current.isError?"当前价格不可用；不会按免费处理。":"正在读取当前价格…"}</p>}{!pending.command&&!preview?<p>{impact}</p>:null}</Card>
 {pending.error?<p role="alert">原发布信息不可读，已暂停新发布。</p>:pending.command?
 <Card role="region" aria-label="原发布待确认" className="p-5 space-y-3">
  <h2>原发布待确认</h2>
  <PriceChange input={pending.command.input}/>
  <p className="wrap-anywhere">请求编号：{pending.command.key}</p>
  <p id={lookupId}>只查询原请求的回执，不会发布价格。</p>
  <Button aria-describedby={lookupId} disabled={busy} onClick={()=>void recover()}>核对原发布回执</Button>
  <p id={retryId}>{writable?"如果上次未完成，重试可能按以上原请求发布价格。":"当前没有发布权限，只能核对回执。"}</p>
  <Button aria-describedby={retryId} variant="outline" disabled={busy||!writable} onClick={()=>void publish(pending.command!)}>按原请求重试</Button>
 </Card>:<Card className="p-5 space-y-3"><h2>调整后续报价</h2><label className="block">单价（人民币分）<Input aria-label="单价（人民币分）" inputMode="numeric" maxLength={19} value={amount} disabled={!writable||busy} onChange={e=>{setAmount(e.target.value);setPreview(null)}}/></label><label className="block">调整原因<Input aria-label="调整原因" maxLength={500} value={reason} disabled={!writable||busy} onChange={e=>{setReason(e.target.value);setPreview(null)}}/></label><Button disabled={!writable||busy||!pending.ready||!current.data} onClick={prepare}>预览价格调整</Button>
 {preview?<section aria-label="价格调整预览" className="space-y-3">
  <PriceChange input={preview}/>
  <Button disabled={!writable||busy||current.data?.pricing_version!==preview.expected_version} onClick={()=>void publish()}>确认发布价格</Button>
  <Button variant="outline" disabled={busy} onClick={()=>setPreview(null)}>取消</Button>
 </section>:null}</Card>}
 {message?<p role="status">{message}</p>:null}
 <Card className="p-5 space-y-3"><h2>价格发布记录</h2>{history.data?.items.map(r=><div key={r.id}><p>{money(r.offer.unit_price_minor)} / 条 · {r.offer.pricing_version}</p><p>{r.actor_id} · {r.created_at} · {r.reason}</p></div>)}{history.data?.items.length===0?<p>暂无发布记录</p>:null}{history.isError?<p>发布记录暂不可读</p>:null}<p>显示最近20条发布。发布结果以原回执和当前价格分别核对。</p></Card>
 </div>
}
