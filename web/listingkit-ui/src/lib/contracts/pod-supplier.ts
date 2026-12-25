import {z} from "zod";
import {podID} from "./pod";

const text=(max:number)=>z.string().refine(s=>new TextEncoder().encode(s).length<=max&&!s.includes("\0"));
const remote=z.string().regex(/^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$/);
const rev=z.string().regex(/^(0|[1-9][0-9]{0,18})$/).refine(s=>/^\d+$/.test(s)&&BigInt(s)<=BigInt("9223372036854775807"));
const activeRev=rev.refine(s=>s!=="0");
export const supplierProvider=z.enum(["printify","printkk"]);
export type SupplierProvider=z.infer<typeof supplierProvider>;
const secret=z.string().regex(/^[\x21-\x7e]{1,4096}$/);
const empty=z.literal("");
const safeInt=z.number().int().min(0).max(Number.MAX_SAFE_INTEGER);
export const supplierBindingSchema=z.object({
 provider:supplierProvider,accountId:z.union([podID,empty]),revision:rev,configured:z.boolean(),verified:z.boolean(),
 verifiedAt:z.iso.datetime({offset:true}).optional(),configOperationId:podID.optional(),testOperationId:podID.optional(),
 testState:z.enum(["unverified","checking","unknown","failed","verified"]),testGeneration:rev
}).strict().refine(b=>(b.revision==="0")===(b.accountId==="")&&(!b.configured||b.revision!=="0")&&(!b.verified||b.configured)&&!!b.verifiedAt===b.verified&&(b.testState!=="verified"||b.verified));
export type SupplierBinding=z.infer<typeof supplierBindingSchema>;
export const supplierBindingsSchema=z.array(supplierBindingSchema).length(2).refine(items=>new Set(items.map(i=>i.provider)).size===2);
export const supplierConfigureSchema=z.object({
 provider:supplierProvider,accountId:z.union([podID,empty]),expectedRevision:rev,operationId:podID,
 action:z.enum(["save","disconnect"]),token:secret.optional(),apiKey:secret.optional(),secret:secret.optional()
}).strict().refine(c=>{
 if((c.expectedRevision==="0")!==(c.accountId===""))return false;
 if(c.action==="disconnect")return c.expectedRevision!=="0"&&!c.token&&!c.apiKey&&!c.secret;
 return c.provider==="printify"?!!c.token&&!c.apiKey&&!c.secret:!c.token&&!!c.apiKey&&!!c.secret;
});
export type SupplierConfigure=z.infer<typeof supplierConfigureSchema>;
const account=z.object({provider:supplierProvider,accountId:podID,revision:activeRev}).strict();
export const supplierVerifySchema=account.extend({operationId:podID,testGeneration:rev}).strict();
export type SupplierAccount=z.infer<typeof account>;
const connection=account.extend({organizationId:text(128).min(1)}).strict();
const summary=z.object({id:remote,name:text(1024).min(1),description:text(32768),brand:text(512),model:text(256),categoryName:text(512)}).strict();
export const supplierPageSchema=z.object({connection,page:safeInt.min(1).max(10000),size:safeInt.min(1).max(50),total:safeInt,items:z.array(summary).max(50),keyword:text(200),categoryId:z.union([remote,empty]),productType:z.union([z.enum(["template","brand"]),empty])}).strict().refine(d=>d.items.length<=d.size&&new Set(d.items.map(i=>i.id)).size===d.items.length&&d.items.length===Math.min(d.size,Math.max(0,d.total-(d.page-1)*d.size)));
const placement=z.object({code:text(128),name:text(512),position:text(128),decorationMethod:text(128),geometry:z.object({width:safeInt.min(1).max(100000),height:safeInt.min(1).max(100000),unit:z.literal("px")}).strict().optional()}).strict();
const manufacturer=z.object({id:remote,name:text(1024).min(1),country:text(60),region:text(120),city:text(120)}).strict();
const variant=z.object({id:remote,name:text(1024).min(1),options:z.array(z.object({name:text(128).min(1),value:text(512).min(1)}).strict()).max(32),placements:z.array(placement).max(128),decorationMethods:z.array(text(128)).max(32),originalPrice:z.object({amount:z.string().max(80).regex(/^(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?$/),currency:z.string().regex(/^([A-Z]{3})?$/)}).strict().optional()}).strict();
export const supplierDetailSchema=z.object({connection,product:summary,productId:remote,manufacturerId:z.union([remote,empty]),manufacturers:z.array(manufacturer).max(256),variants:z.array(variant).max(1024),variantFilter:z.enum(["","available_subset"]),printGroups:z.array(z.object({whole:z.boolean(),areas:z.array(placement).min(1).max(128)}).strict()).max(128),missing:z.array(text(128)).max(32)}).strict().refine(d=>d.product.id===d.productId&&(!d.manufacturerId||d.manufacturers.some(m=>m.id===d.manufacturerId))&&new Set(d.variants.map(v=>v.id)).size===d.variants.length);
export type SupplierPage=z.infer<typeof supplierPageSchema>;
export type SupplierDetail=z.infer<typeof supplierDetailSchema>;
export type SupplierCategory={id:string;name:string;parentId:string;hasChildren:boolean;children:SupplierCategory[]};
const category:z.ZodType<SupplierCategory>=z.lazy(()=>z.object({id:remote,name:text(1024).min(1),parentId:z.union([remote,empty]),hasChildren:z.boolean(),children:z.array(category).max(2048)}).strict());
export const supplierCategoriesSchema=z.object({connection,productType:z.enum(["template","brand"]),items:z.array(category).max(2048)}).strict();
export const supplierVerifyResultSchema=z.object({binding:supplierBindingSchema,page:supplierPageSchema.optional()}).strict().refine(v=>!v.page||v.binding.verified&&v.page.page===1&&v.page.size===1&&v.page.connection.provider===v.binding.provider&&v.page.connection.accountId===v.binding.accountId&&v.page.connection.revision===v.binding.revision);

export function supplierRouteFamily(url:URL){
 return url.pathname==="/api/workbench/pod/supplier-accounts"||url.pathname.startsWith("/api/workbench/pod/supplier-accounts/")||url.pathname.startsWith("/api/workbench/pod/supplier-catalog/");
}
export function supplierCatalogEndpoint(url:URL,method:string):{path:string;output:z.ZodType;input?:z.ZodType}|null {
 const prefix="/api/workbench/pod/";if(!supplierRouteFamily(url))return null;
 const path=url.pathname.slice(prefix.length);
 if(method==="POST"&&!url.search){
  if(path==="supplier-accounts/configure")return {path,input:supplierConfigureSchema,output:supplierBindingSchema};
  if(path==="supplier-accounts/verify")return {path,input:supplierVerifySchema,output:supplierVerifyResultSchema};
  return null;
 }
 if(method!=="GET")return null;
 if(path==="supplier-accounts"&&!url.search)return {path,output:supplierBindingsSchema};
 const q=url.searchParams,get=(k:string)=>q.get(k)??"";
 const a=account.safeParse({provider:get("provider"),accountId:get("accountId"),revision:get("revision")});if(!a.success||url.search.length>2049)return null;
 const allowed=["provider","accountId","revision"];
 let output:z.ZodType;
 if(path==="supplier-catalog/list"){
  allowed.push("page","size","keyword","categoryId","productType");
  const num=(key:string,max:number)=>/^[1-9][0-9]*$/.test(get(key))&&Number(get(key))<=max;
  if(!num("page",10000)||!num("size",50)||!text(200).safeParse(get("keyword")).success||get("categoryId")&&!remote.safeParse(get("categoryId")).success||get("productType")&&!["template","brand"].includes(get("productType"))||a.data.provider==="printify"&&(get("productType")||get("categoryId")))return null;
  output=supplierPageSchema;
 }else if(path==="supplier-catalog/detail"){
  allowed.push("productId","manufacturerId");if(!remote.safeParse(get("productId")).success||get("manufacturerId")&&!remote.safeParse(get("manufacturerId")).success||a.data.provider==="printkk"&&get("manufacturerId"))return null;
  output=supplierDetailSchema;
 }else if(path==="supplier-catalog/categories"){
  allowed.push("productType");if(a.data.provider!=="printkk"||!["template","brand"].includes(get("productType")))return null;
  output=supplierCategoriesSchema;
 }else return null;
 for(const [k] of q)if(!allowed.includes(k)||q.getAll(k).length!==1)return null;
 return {path,output};
}
export function supplierResponseMatches(url:URL,data:unknown,input:unknown,org:string,key:string|null):boolean{
 const path=url.pathname.split("/").slice(4).join("/");
 if(path==="supplier-accounts")return supplierBindingsSchema.safeParse(data).success;
 if(path==="supplier-accounts/configure"){
  const b=supplierBindingSchema.safeParse(data),c=supplierConfigureSchema.safeParse(input);
  if(!b.success||!c.success)return false;
  return b.data.provider===c.data.provider&&(!c.data.accountId||b.data.accountId===c.data.accountId)&&b.data.revision===(BigInt(c.data.expectedRevision)+BigInt(1)).toString()&&b.data.configOperationId===key&&b.data.configured===(c.data.action==="save");
 }
 if(path==="supplier-accounts/verify"){
  const v=supplierVerifyResultSchema.safeParse(data),c=supplierVerifySchema.safeParse(input);
  if(!v.success||!c.success)return false;
  const b=v.data.binding;
  return b.provider===c.data.provider&&b.accountId===c.data.accountId&&b.revision===c.data.revision&&b.testOperationId===key&&b.testGeneration===(BigInt(c.data.testGeneration)+BigInt(1)).toString()&&(!v.data.page||v.data.page.connection.organizationId===org&&v.data.page.keyword===""&&v.data.page.categoryId===""&&v.data.page.productType==="");
 }
 const q=url.searchParams,get=(k:string)=>q.get(k)??"";
 const match=(c:z.infer<typeof connection>)=>c.organizationId===org&&c.provider===get("provider")&&c.accountId===get("accountId")&&c.revision===get("revision");
 if(path==="supplier-catalog/list"){const p=supplierPageSchema.safeParse(data);return p.success&&match(p.data.connection)&&p.data.page===Number(get("page"))&&p.data.size===Number(get("size"))&&p.data.keyword===get("keyword")&&p.data.categoryId===get("categoryId")&&p.data.productType===get("productType")}
 if(path==="supplier-catalog/detail"){const d=supplierDetailSchema.safeParse(data);return d.success&&match(d.data.connection)&&d.data.productId===get("productId")&&d.data.manufacturerId===get("manufacturerId")}
 if(path==="supplier-catalog/categories"){const d=supplierCategoriesSchema.safeParse(data);return d.success&&match(d.data.connection)&&d.data.productType===get("productType")}
 return false;
}
