import { z } from "zod";
const id=z.string().uuid().refine(v=>v===v.toLowerCase() && v!=="00000000-0000-0000-0000-000000000000");
const revision=z.number().int().positive().max(Number.MAX_SAFE_INTEGER);
export const kinds={STORE_OPERATIONS:"店铺经营",PRODUCT_DEVELOPMENT:"商品开发",PRODUCT_RESEARCH:"选品分析",BRAND_BUILDING:"品牌建设",OPC:"OPC创业",OTHER:"其他项目"} as const;
const kind=z.enum(["STORE_OPERATIONS","PRODUCT_DEVELOPMENT","PRODUCT_RESEARCH","BRAND_BUILDING","OPC","OTHER"]);
const text=(max:number)=>z.string().min(1).refine(v=>new TextEncoder().encode(v).length<=max && v.trim().length>0 && !/[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f]/.test(v));
const due=z.string().refine(v=>v==="" || /^\d{4}-\d{2}-\d{2}$/.test(v) && Number.isFinite(Date.parse(v+"T00:00:00Z")) && new Date(v+"T00:00:00Z").toISOString().slice(0,10)===v);
const fields={title:text(256),goal:text(4096),kind,dueDate:due};
const planStage=z.strictObject({title:text(256),description:text(1024),outcome:text(1024).optional()});
const projectPlan=z.strictObject({
 version:z.literal(1),stages:z.array(planStage).min(1).max(10),unverified:z.array(text(512)).max(10).optional(),
}).refine(value=>{
 const wire=JSON.stringify(value).replace(/[<>&\u2028\u2029]/g, char=>"\\u"+char.charCodeAt(0).toString(16).padStart(4,"0"));
 return new TextEncoder().encode(wire).length<=16384;
});
export const projectPlanDraft=z.strictObject({...fields,plan:projectPlan});
export const projectPlanRequirement=z.strictObject({requirement:text(8192)});
export const createFromProjectPlan=z.strictObject({...fields,plan:projectPlan,
 storeId:z.string().regex(/^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$/).optional(),
 references:z.array(z.strictObject({kind:z.enum(["PRODUCT","KNOWLEDGE_BASE","KNOWLEDGE_SOURCE"]),targetId:id})).max(10).optional(),
});
export type ProjectPlanDraft=z.infer<typeof projectPlanDraft>;
export type CreateFromProjectPlan=z.infer<typeof createFromProjectPlan>;
export const projectBody=z.strictObject({...fields,storeId:z.string().regex(/^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$|^$/).optional()});
const referenceKind=z.enum(["CONVERSATION","BUSINESS_TASK","PRODUCT","KNOWLEDGE_BASE","KNOWLEDGE_SOURCE"]);
const href=z.string().regex(/^\/workbench\/[A-Za-z0-9/_?=.-]+$/).max(256);
const reference=z.strictObject({slotId:id.or(z.literal("")),kind:referenceKind.or(z.literal("STORE")),available:z.boolean(),targetId:z.string().max(128).optional(),title:text(512).optional(),href:href.optional(),taskState:z.string().max(64).optional(),resultHref:href.optional()}).superRefine((v,c)=>{
 if(!v.available && (v.targetId || v.title || v.href || v.taskState || v.resultHref))c.addIssue({code:"custom",message:"Unavailable references must not expose protected data"});
 if(v.available && (!v.targetId || !v.title || !v.href))c.addIssue({code:"custom",message:"Incomplete reference"});
});
export const executionStatusLabel = {
 READY:"待启动", ACTIVE:"进行中", WAITING_CONFIRMATION:"待确认", ISSUE:"异常", PAUSED:"已暂停",
 STOPPING:"正在停止", STOPPED:"已停止", COMPLETED:"已完成", ARCHIVED:"已归档",
} as const;
const executionStatus=z.enum(["READY","ACTIVE","WAITING_CONFIRMATION","ISSUE","PAUSED","STOPPING","STOPPED","COMPLETED","ARCHIVED"]);
const executionStep=planStage.extend({id,description:planStage.shape.description.or(z.literal("")),state:z.enum(["WAITING","CURRENT","SUBMITTED","COMPLETE","UNAVAILABLE"]),taskState:z.string().max(64).optional(),taskHref:href.optional(),resultHref:href.optional(),canEdit:z.literal(true).optional(),canRetry:z.literal(true).optional()});
const execution=z.strictObject({roundId:id.optional(),status:executionStatus,currentStepId:id.optional(),startedAt:z.string().datetime({offset:true}).optional(),completed:z.number().int().min(0).max(10),steps:z.array(executionStep).max(10),canRestart:z.literal(true).optional(),needsConfirmation:z.literal(true).optional(),historical:z.literal(true).optional(),priorRoundId:id.optional()});
const executionControl=z.strictObject({action:z.enum(["evaluate","start","open","pause","resume","stop","edit","reconfirm","retry"]),roundId:id.optional(),stageIndexes:z.array(z.number().int().min(0).max(9)).min(1).max(10).optional(),stepId:id.optional(),edits:z.array(planStage.extend({id})).min(1).max(10).optional()});
export type ProjectExecutionControl=z.infer<typeof executionControl>;
export const projectRoundID=id;
export const project=z.strictObject({id,...fields,archived:z.boolean(),revision,createdAt:z.string().datetime({offset:true}),updatedAt:z.string().datetime({offset:true}),storeScope:z.boolean(),store:reference.optional(),references:z.array(reference).max(100),tasks:z.array(reference).max(110).optional(),taskTotal:z.number().int().min(0).max(110),taskCompleted:z.number().int().min(0).max(110),taskPending:z.number().int().min(0).max(110),taskSummaryAvailable:z.boolean(),planSaved:z.literal(true).optional(),plan:projectPlan.optional(),execution:execution.optional()});
const template=z.strictObject({id,name:text(256),...fields,revision,archived:z.boolean(),createdAt:z.string().datetime({offset:true})});
export const receipt=z.strictObject({id,revision,replayed:z.boolean()});
export const executionReceipt=receipt.extend({href:href.optional()});
export const page=z.strictObject({projects:z.array(project).max(20),next:z.string().max(256)});
export const templates=z.strictObject({templates:z.array(template).max(20),next:z.string().max(256)});
const count=z.number().int().nonnegative().max(Number.MAX_SAFE_INTEGER);
export const overview=z.strictObject({activeProjects:count,todayUpdatedProjects:count,storeProjects:count,generalProjects:count,waitingTasks:z.number().int().min(0).max(200).nullable(),timeZone:z.string().min(1).max(128),today:due.refine(v=>v!==""),stores:z.array(z.strictObject({id:z.string().regex(/^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$/),name:text(512)})).max(100),storesAvailable:z.boolean()}).refine(v=>v.storeProjects+v.generalProjects===v.activeProjects && v.todayUpdatedProjects<=v.activeProjects);
export type Overview=z.infer<typeof overview>;
export type Project=z.infer<typeof project>;
export type Template=z.infer<typeof template>;
export type Reference=z.infer<typeof reference>;
export type ProjectBody=z.infer<typeof projectBody>;
const empty=z.strictObject({});
export function projectEndpoint(url:URL,method:string){
 const prefix="/api/workbench/projects",p=url.pathname;
 if(p!==prefix && !p.startsWith(prefix+"/"))return null;
 const path=p.slice(prefix.length);let input:z.ZodType|undefined, output:z.ZodType;let expected=true;
 const uuid="[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}";
 if(path==="" && method==="GET")output=page;
 else if(path==="/overview" && method==="GET")output=overview;
 else if(path==="" && method==="POST"){input=projectBody;output=receipt;expected=false;}
 else if(new RegExp("^/from-chat/"+uuid+"/"+uuid+"$").test(path)){
  if(method==="POST"){input=createFromProjectPlan;output=receipt;expected=false;}
  else if(method==="GET")output=receipt;
  else return null;
 }
 else if(path==="/templates" && method==="GET")output=templates;
 else if(path==="/templates" && method==="POST"){input=z.strictObject({projectId:id,name:text(256)});output=receipt;}
 else if(new RegExp("^/"+uuid+"$").test(path) && method==="GET")output=project;
 else if(new RegExp("^/"+uuid+"$").test(path) && method==="PATCH"){input=projectBody;output=receipt;}
 else if(new RegExp("^/"+uuid+"/execution$").test(path) && method==="POST"){input=executionControl;output=executionReceipt;}
 else if(new RegExp("^/"+uuid+"/references$").test(path) && method==="POST"){input=z.strictObject({kind:referenceKind,targetId:id});output=receipt;}
 else if(new RegExp("^(/"+uuid+"/(archive|restore|visit|copy)|/"+uuid+"/references/"+uuid+"/remove|/templates/"+uuid+"/archive)$").test(path) && method==="POST"){input=empty;output=receipt;expected=!path.endsWith("/visit");}
 else return null;
 const allowed=path==="" && method==="GET"?["mode","search","kind","workScope","storeId","after","status"]:path==="/overview" && method==="GET"?["mode","timeZone"]:path==="/templates" && method==="GET"?["after"]:method==="GET" && new RegExp("^/"+uuid+"$").test(path)?["roundId"]:[];
 for(const [key,v] of url.searchParams){if(!allowed.includes(key) || url.searchParams.getAll(key).length!==1 || v.length>256)return null;}
 if(url.searchParams.has("roundId") && !id.safeParse(url.searchParams.get("roundId")).success)return null;
 if(path==="/overview"){const mode=url.searchParams.get("mode"),zone=url.searchParams.get("timeZone");if(mode && !["active","recent","archived"].includes(mode) || zone && (zone.length>128 || zone==="Local"))return null;if(zone){try{new Intl.DateTimeFormat("en",{timeZone:zone});}catch{return null;}}}
 return {path,input,output,expected};
}
export function referenceFromLink(value:string){
 try{const u=new URL(value,window.location.origin);if(u.origin!==window.location.origin || u.hash)return null;
  const routes:[RegExp,z.infer<typeof referenceKind>][]=[[/^\/workbench\/ai\/chat\/([^/]+)$/,"CONVERSATION"],[/^\/workbench\/ai\/tasks\/([^/]+)$/,"BUSINESS_TASK"],[/^\/workbench\/supply\/acquisition\/operation\/([^/]+)$/,"PRODUCT"],[/^\/workbench\/ai\/knowledge\/([^/]+)$/,"KNOWLEDGE_BASE"]];
  for(const [pattern,kind] of routes){const m=u.pathname.match(pattern);if(m && id.safeParse(m[1]).success && !u.search)return {kind,targetId:m[1]};}
 }catch{}return null;
}
