import {z} from "zod";
import {readBoundedStrictJSON} from "./strict-json-response";
export type ModelRouteScope={userId:string;organizationId:string};
// Both owner lists can contain 128 accounts, each with 32 enrolled models and capability sets.
export const channelListResponseBytes=2*1024*1024;
export function isChannelList(method:string,path:string){
 return method==="GET"&&(path==="/managed-channels"||path==="/platform-channels");
}
// Only the non-paginated text catalog can contain 4096 model IDs
// with rates. Keep the existing bounds for page reads and all other routes.
export function textDirectoryResponseBytes(body:BodyInit|null|undefined,otherwise:number){
 return typeof body==="string"&&!("page" in JSON.parse(body))?1536*1024:otherwise;
}
export class ModelRouteError extends Error{constructor(public code:string,public status=500){super(code)}}
export async function modelRouteRequest<T>(scope:ModelRouteScope,path:string,schema:z.ZodType<T>,init:RequestInit={}):Promise<T>{
 const publish=(init.method??"GET").toUpperCase()==="POST"&&(path.endsWith("/model-settings-draft/save")||path.endsWith("/publish")||path.endsWith("/commands")||path.endsWith("/select")||path.endsWith("/credentials")||path.endsWith("/name")||path.endsWith("/create")||path.startsWith("/search/")||path.endsWith("/text-test")||path.endsWith("/recover-text-price")||path.endsWith("/openai-fixed-mini-diagnostic")||path.endsWith("/openai-text-probe")||path.endsWith("/openai-plain-chat-verification")||path.endsWith("/bailian-plain-chat-verification")),headers=new Headers(init.headers);headers.set("X-Expected-User-ID",scope.userId);headers.set("X-Expected-Organization-ID",scope.organizationId);headers.set("Accept","application/json");
 try{
  const r=await fetch("/api/model-route-pricing"+path,{...init,headers,credentials:"same-origin",cache:"no-store",redirect:"error"});
  const textDirectory=init.method==="POST"&&/^\/(platform|managed)-channels\/uc-[0-9a-f-]{36}\/text-directory$/.test(path);
  const list=isChannelList(init.method??"GET",path);
  const raw=await readBoundedStrictJSON(r,textDirectory?textDirectoryResponseBytes(init.body,512*1024):list?channelListResponseBytes:512*1024,init.signal??undefined);
  if(!r.ok){const e=z.strictObject({code:z.string()}).safeParse(raw);throw new ModelRouteError(e.success?e.data.code:publish?"OUTCOME_UNKNOWN":"UNAVAILABLE",r.status)}
  const parsed=schema.safeParse(raw);if(r.status!==200||!parsed.success)throw new Error();return parsed.data;
 }catch(e){if(e instanceof ModelRouteError)throw e;throw new ModelRouteError(publish?"OUTCOME_UNKNOWN":"UNAVAILABLE")}
}
