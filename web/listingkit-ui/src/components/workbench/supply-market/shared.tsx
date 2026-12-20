"use client";
import {useEffect,useRef,useState,type ReactNode} from "react";
import {useQueryClient} from "@tanstack/react-query";
import Link from "next/link";
import {useWorkbenchContext} from "@/components/providers/workbench-context-provider";
import {useResourcePending} from "@/components/workbench/resources/resource-pending";
import {ConsoleState} from "@/components/workbench/console/console-page";
import {Button} from "@/components/ui/button";
import {Card} from "@/components/ui/card";
import {CommandRecovery,type RecheckRelease} from "./command-recovery";
import {MarketAPIError,marketIntentSchema,platformMarketPendingSchema,writeMarket,resolveMarket,type MarketScope,type MarketIntent,type PriorMarketIntent} from "@/lib/api/supply-market";
import type {MarketCommand,MarketReceipt} from "@/lib/contracts/supply-market";
import {marketPendingLimit,marketPendingSchema,selectedReceipt,type MarketPending} from "./selected-batch-intent";
export const marketStages={DRAFT:"待发布",SUBMITTED:"已提交",EVALUATING:"人工评估中",SUPPLEMENT_REQUIRED:"待补充资料",APPROVED:"审核通过",REJECTED:"未通过",PLAN_CONFIRMED:"对接方案已确认",CLOSED:"已结束"};
export function marketError(e:unknown){const code=e instanceof MarketAPIError?e.code:"";return ({ORIGINAL_REPLACED:"原操作已在其他页面更新，请核对当前记录。",RECEIPT_UNCONFIRMED:"尚未查到原操作结果，请先核对原商品或申请。",PERMISSION_DENIED:"当前身份没有这项权限。",NOT_FOUND:"记录不存在、已撤销或不属于当前成员。",PRIOR_MARKET_OPERATION_NOT_FOUND:"未找到原操作结果，请核对商品或申请后重新提交。",REVISION_CONFLICT:"资料已变化，请重新确认。",CATEGORY_CHANGED:"所选类目已变化或停用，请重新选择。",CATEGORY_NAME_TAKEN:"同一级下已有这个类目名称，请换一个名称。",INVALID_REQUEST:"请检查商品、供货声明和附件。",OUTCOME_UNKNOWN:"结果尚未确认，已保留原操作。请先核实。",IDENTITY_CONTEXT_CHANGED:"登录身份已变化，请重新登录。",ORGANIZATION_CONTEXT_CHANGED:"企业已变化，请重新确认。"} as Record<string,string>)[code]??"供应市场暂时不可用，请稍后重新读取。"}
export function MarketBoundary({children,admin=false,expectedUserId}:{children:(scope:MarketScope)=>ReactNode;admin?:boolean;expectedUserId?:string}){
 const c=useWorkbenchContext();
 if(admin)return <PlatformMarketBoundary expectedUserId={expectedUserId}>{children}</PlatformMarketBoundary>;
 if(c.isLoading||c.isSwitching||c.error||c.blockingError)return <ConsoleState kind="loading" title="正在确认当前身份"/>;
 if(!c.user||!admin&&!c.effectiveOrganization)return <ConsoleState kind="unavailable" title="请先登录并选择企业"><Button onClick={()=>void c.retry()}>重新确认</Button></ConsoleState>;
 const scope={userId:c.user.id,organizationId:admin?"":c.effectiveOrganization!.id};return <div key={JSON.stringify(scope)}>{children(scope)}</div>;
}
function PlatformMarketBoundary({children,expectedUserId}:{children:(scope:MarketScope)=>ReactNode;expectedUserId?:string}){
 const c=useWorkbenchContext();
 // Server session bootstrap is independent of customer enterprise grants.
 // Every BFF request verifies this expected actor and the live platform gate.
 if(!expectedUserId || [c.error,c.blockingError].some(e=>e?.code==="AUTHENTICATION_REQUIRED") || c.user && c.user.id!==expectedUserId)return <ConsoleState kind="unavailable" title="请重新登录平台专员身份"/>;
 const scope={userId:expectedUserId,organizationId:""};return <div key={JSON.stringify(scope)}>{children(scope)}</div>;
}
function canSelect(permissions?:readonly string[]) {
 return !!permissions?.includes("workbench.supply-market.select") && permissions.includes("workbench.collection.manage");
}
function maySubmit(intent:MarketIntent|PriorMarketIntent, permissions?:readonly string[]) {
 if(intent.admin)return true; // The platform boundary uses a separate session.
 if(intent.command.action==="select_release")return canSelect(permissions);
 return !!permissions?.includes("workbench.supply-market.apply") &&
   (!("selection" in intent.command)||permissions.includes("workbench.collection.manage"));
}
export function useMarketCommands(scope:MarketScope,admin=false){
 const context=useWorkbenchContext(),client=useQueryClient();const live=useRef(context),active=useRef(false),controller=useRef<AbortController|null>(null),alive=useRef(true);
 useEffect(()=>{live.current=context},[context]);useEffect(()=>{alive.current=true;return()=>{alive.current=false;controller.current?.abort()}},[]);
 const pending=useResourcePending<MarketPending|PriorMarketIntent>({expectedUserId:scope.userId,expectedOrganizationId:scope.organizationId},["supply-market",admin?"platform":"member"],admin?platformMarketPendingSchema:marketPendingSchema,{storage:"local",maxLength:admin?131072:marketPendingLimit});
 const [busy,setBusy]=useState(false),[error,setError]=useState<unknown>(null),[saved,setSaved]=useState<MarketReceipt|null>(null),[savedAction,setSavedAction]=useState<MarketCommand["action"]>();
 const register=context.registerOrganizationSwitchGuard;useEffect(()=>register(()=>!active.current&&!pending.command&&!pending.error),[register,pending.command,pending.error]);
 function current(){const c=live.current;if(admin){if(c.user&&c.user.id!==scope.userId||[c.error,c.blockingError].some(e=>e?.code==="AUTHENTICATION_REQUIRED"))throw new MarketAPIError("IDENTITY_CONTEXT_CHANGED",409);return}if(c.user?.id!==scope.userId)throw new MarketAPIError("IDENTITY_CONTEXT_CHANGED",409);if(c.isLoading||c.isSwitching||c.error||c.blockingError||c.effectiveOrganization?.id!==scope.organizationId)throw new MarketAPIError("ORGANIZATION_CONTEXT_CHANGED",409)}
 async function dispatch(i:MarketIntent|PriorMarketIntent,verify:boolean,recheck?:RecheckRelease){
  const writable=marketIntentSchema.safeParse(i);
  if(!verify&&!writable.success)return;
  if(!alive.current||active.current||!pending.ready)return;const abort=new AbortController();controller.current=abort;active.current=true;setBusy(true);setError(null);
  try{current();if(i.admin!==admin)throw new MarketAPIError("INVALID_REQUEST",400);
   if(!verify){
    if(pending.command&&i.command.action==="select_release"){
     const eligible=await recheck?.();
     if(!alive.current)return;
     current();
     if(JSON.stringify(pending.read())!==JSON.stringify(i))throw new MarketAPIError("ORIGINAL_REPLACED",409);
     if(!eligible)return;
    }
    if(!maySubmit(i,live.current.permissions))throw new MarketAPIError("PERMISSION_DENIED",403);
    pending.persist(i);
   }
   const result=await(verify?resolveMarket(scope,i,abort.signal):writeMarket(scope,writable.data!,abort.signal));
   if(i.command.action==="submit_selected")selectedReceipt(result);
   if(i.command.action==="select_release"&&(result.releaseId!==i.command.id||result.revision!==i.command.expectedRevision||!result.collection?.itemId)){
    throw new MarketAPIError("OUTCOME_UNKNOWN",502);
   }
   if(!alive.current)return;current();pending.clear(i);setSaved(result);setSavedAction(i.command.action);void client.invalidateQueries({queryKey:["supply-market",scope.userId,scope.organizationId]});return result;
  }catch(e){if(alive.current){
   if(verify&&!writable.success&&e instanceof MarketAPIError&&e.status===404&&e.code==="NOT_FOUND"){
    try{current();pending.clear(i);setError(new MarketAPIError("PRIOR_MARKET_OPERATION_NOT_FOUND",404));void client.invalidateQueries({queryKey:["supply-market",scope.userId,scope.organizationId]});}
    catch{setError(new MarketAPIError("OUTCOME_UNKNOWN",409));}
    return;
   }
   if(verify&&e instanceof MarketAPIError&&e.status===404&&e.code==="NOT_FOUND"){
    setError(new MarketAPIError("RECEIPT_UNCONFIRMED",404));return;
   }
   setError(e);if(!verify&&e instanceof MarketAPIError&&((e.code==="INVALID_REQUEST"&&e.status===400)||(["REVISION_CONFLICT","CATEGORY_CHANGED","CATEGORY_NAME_TAKEN"].includes(e.code)&&e.status===409)||(e.code==="NOT_FOUND"&&e.status===404))){try{pending.clear(i);if(e.code==="CATEGORY_CHANGED"||e.code==="REVISION_CONFLICT")void client.invalidateQueries({queryKey:["supply-market",scope.userId,scope.organizationId]})}catch{setError(new MarketAPIError("OUTCOME_UNKNOWN",409))}}}}
  finally{active.current=false;if(alive.current)setBusy(false);if(controller.current===abort)controller.current=null}
 }
 async function execute(command:MarketCommand){if(pending.command||active.current||!pending.ready)return;const parsed=marketIntentSchema.safeParse({key:crypto.randomUUID(),command,admin});if(!parsed.success){setError(new MarketAPIError("INVALID_REQUEST",400));return}if(!navigator.locks){setError(new MarketAPIError("DEPENDENCY_UNAVAILABLE",503));return}try{return await navigator.locks.request(pending.storageKey,{ifAvailable:true},async lock=>{if(!lock||pending.read())return;return dispatch(parsed.data,false)})}catch{setError(new MarketAPIError("OUTCOME_UNKNOWN",409))}}
 async function original(verify:boolean,recheck?:RecheckRelease){const captured=pending.command;if(!captured||"kind" in captured||active.current)return;if(!navigator.locks){setError(new MarketAPIError("DEPENDENCY_UNAVAILABLE",503));return}try{return await navigator.locks.request(pending.storageKey,{ifAvailable:true},async lock=>{if(!lock||JSON.stringify(pending.read())!==JSON.stringify(captured))throw new MarketAPIError("OUTCOME_UNKNOWN",409);return dispatch(captured,verify,recheck)})}catch{setError(new MarketAPIError("OUTCOME_UNKNOWN",409))}}
 const verify=()=>original(true);
 const intent=pending.command;
 const notice=pending.error||intent||error?<Card className="space-y-3 p-4" role="status">
  {pending.error?<p>无法读取原操作，已暂停新提交。请保留浏览器数据。</p>:<>
   {error?<p>{marketError(error)}</p>:null}
   {intent&&("kind" in intent?<><p>多商品申请结果待确认，请返回原申请页核实。</p>
    <Link href="/workbench/supply/applications/new" prefetch={false}>返回多商品申请</Link></>
    :intent.admin===admin?<CommandRecovery scope={scope} intent={intent} busy={busy} verifyOnly={!marketIntentSchema.safeParse(intent).success||!maySubmit(intent,context.permissions)}
      verify={()=>void verify()} retry={recheck=>void original(false,recheck)}/>
    :<p>原操作与当前身份不一致，请返回原入口核实。</p>)}
  </>}
 </Card>:null;
 return {execute,verify,busy,error,saved,savedAction,notice,canSelect:canSelect(context.permissions),locked:!pending.ready||!!pending.command||busy||pending.error};
}
export function MarketReadError({error,retry}:{error:unknown;retry:()=>void}){return <ConsoleState kind="error" title={marketError(error)}><Button variant="outline" onClick={retry}>重新读取</Button></ConsoleState>}
export function MarketLinks(){return <nav className="flex flex-wrap gap-4" aria-label="供应市场"><Link href="/workbench/supply/official" prefetch={false}>硕米自营</Link><Link href="/workbench/supply/selected" prefetch={false}>硕米优选</Link><Link href="/workbench/supply/catalogs" prefetch={false}>货盘集成</Link><Link href="/workbench/supply/applications" prefetch={false}>优选申请</Link></nav>}
export function CursorButtons({after,next,total,onAfter}:{after?:string;next?:string;total:number;onAfter:(s?:string)=>void}){return <div className="flex items-center gap-4"><span>共 {total} 项</span>{after?<Button variant="outline" onClick={()=>onAfter(undefined)}>回到首页</Button>:null}<Button variant="outline" disabled={!next} onClick={()=>onAfter(next)}>下一页</Button></div>}
