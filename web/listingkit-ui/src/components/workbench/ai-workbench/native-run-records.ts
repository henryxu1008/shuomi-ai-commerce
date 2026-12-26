import {z} from "zod";
export {nativeRunDestination} from "@/lib/agent-run-destination";
import {configurationRequest,type ConfigurationScope} from "@/lib/api/agent-configuration";
import {recentRunsSchema,type CatalogEntry} from "@/lib/contracts/agent-configuration";
import {imageSetRecentSchema} from "@/lib/contracts/product-image-set";
import {formatMicropoints,sumMicropoints} from "@/lib/contracts/ai-points";
import {artworkRecentSchema} from "@/lib/contracts/pod-artwork";
import {selectionRecentSchema} from "@/lib/contracts/product-selection";
import {diagnosisRecentSchema} from "@/lib/contracts/shop-diagnosis";

export function canDiscoverNativeRuns(permissions:readonly string[]){
 return permissions.includes("workbench.agent.use") && (permissions.includes("workbench.agent.read")||permissions.includes("workbench.agent.configure"));
}
export type NativeRunRecord={
 key:string;runId:string;agentId:string;title:string;caption:string;summary:string;outcome?:string;label:string;state?:string;
 contextKind:string;contextId:string;requestKey?:string;productKey?:string;targetPlatform:string;at:string;
};
export type NativeRunPage={items:NativeRunRecord[];nextCursor:string;unavailableCount?:number};
const contexts:Record<string,string>={own_product:"自有商品",acquisition:"源商品",collection:"商品集合",supply:"供应链商品","pod-artwork-v1":"POD 图案","product-selection-v1":"选品范围","shop-operations-diagnosis-v1":"经营诊断范围","listing-target-record":"上架资料"};
const platforms:Record<string,string>={product:"通用商品",business:"业务范围",sds:"SDS"};

type TextRun=z.infer<typeof recentRunsSchema>["items"][number]|z.infer<typeof selectionRecentSchema>["items"][number]|z.infer<typeof diagnosisRecentSchema>["items"][number];
function textRecord(entry:CatalogEntry,run:TextRun):NativeRunRecord{
 const id=entry.agent.agentId;
 const kind=run.contextKind;
 const label={running:"执行中",interrupted:"已暂停",human_review_required:"建议已生成",stopped:"运行已停止"}[run.phase];
 const state=({running:"RUNNING",interrupted:"PAUSED",stopped:"ERROR"} as Record<string,string>)[run.phase];
 return {key:`${id}:${run.runId}`,runId:run.runId,agentId:id,title:entry.name,caption:run.productKey||contexts[kind]||"原业务上下文",summary:label,label,state,contextKind:kind,contextId:run.operationId,requestKey:run.requestKey,productKey:run.productKey,targetPlatform:run.targetPlatform,at:run.startedAt};
}
type ImageRun=z.infer<typeof imageSetRecentSchema>["items"][number]|z.infer<typeof artworkRecentSchema>["items"][number];
const imagePhases:Record<string,{label:string;state?:string}>={
 planning:{label:"计划准备中",state:"RUNNING"},awaiting_plan_approval:{label:"待确认计划",state:"WAITING_CONFIRMATION"},
 executing:{label:"生成中",state:"RUNNING"},evaluating:{label:"处理结果中",state:"RUNNING"},repairing:{label:"核实原调用中",state:"RUNNING"},
 awaiting_final_approval:{label:"待审核结果",state:"WAITING_CONFIRMATION"},completed:{label:"图片运行已完成",state:"COMPLETED"},
 blocked:{label:"运行受阻",state:"ERROR"},failed:{label:"运行失败",state:"ERROR"},cancelled:{label:"已取消"},
};
// Recovery receipts can cover only some slots. Keep them separate from the workflow phase.
function imageOutcome(run:ImageRun){
 if("releaseSummary" in run&&run.releaseSummary)return `未生成，已释放 ${formatMicropoints(run.releaseSummary.releasedPoints)} 点`;
 if(!("outputRecoverySummary" in run)||!run.outputRecoverySummary)return;
 const {slots,settledPoints,releasedSlots=[]}=run.outputRecoverySummary;
 const parts:string[]=[];
 if(slots.length){
  const unavailable=slots.filter(slot=>slot.unavailable).length;
  parts.push(`已生成 ${slots.length} 张，已结算 ${formatMicropoints(settledPoints)} 点`+(unavailable?`，其中 ${unavailable} 张原结果不可用`:""));
 }
 if(releasedSlots.length){
  const released=sumMicropoints(releasedSlots.map(slot=>slot.points));
  parts.push(`${releasedSlots.length} 张未生成，已释放 ${formatMicropoints(released)} 点`);
 }
 return parts.join(" · ");
}
function imageRecord(entry:CatalogEntry,run:ImageRun):NativeRunRecord{
 const phase=imagePhases[run.status]??{label:"状态未知"};
 return {key:`${entry.agent.agentId}:${run.runId}`,runId:run.runId,agentId:entry.agent.agentId,title:entry.name,caption:contexts[run.contextKind]??"原业务上下文",summary:phase.label,outcome:imageOutcome(run),...phase,contextKind:run.contextKind,contextId:run.contextId,targetPlatform:run.targetPlatform,at:run.createdAt};
}
export async function readNativeRunPage(scope:ConfigurationScope,entry:CatalogEntry,cursor:string,signal:AbortSignal,read:typeof configurationRequest=configurationRequest):Promise<NativeRunPage>{
 const path=`${entry.agent.agentId}/recent-runs?pageSize=20${cursor?`&cursor=${encodeURIComponent(cursor)}`:""}`;
 switch(entry.parameterSchema){
  case "image-config-v1":{const p=await read(scope,path,imageSetRecentSchema,{signal});return {...p,items:p.items.map(r=>imageRecord(entry,r))};}
  case "pod-artwork-config-v1":{const p=await read(scope,path,artworkRecentSchema,{signal});return {...p,items:p.items.map(r=>imageRecord(entry,r))};}
  case "product-selection-config-v1":{const p=await read(scope,path,selectionRecentSchema,{signal});return {...p,items:p.items.map(r=>textRecord(entry,r))};}
  case "shop-operations-diagnosis-config-v1":{const p=await read(scope,path,diagnosisRecentSchema,{signal});return {...p,items:p.items.map(r=>textRecord(entry,r))};}
  default:{const p=await read(scope,path,recentRunsSchema,{signal});return {...p,items:p.items.map(r=>textRecord(entry,r))};}
 }
}
export const nativeContextLabel=(kind:string)=>contexts[kind]??"原业务上下文";
export const nativePlatformLabel=(platform:string)=>platforms[platform]??platform.toUpperCase();
