import {channelTemplate} from "./channel-credentials";
import {modelServicesPath,platformModelServicesPath} from "./model-services-navigation";
import type {z} from "zod";

type ProviderTemplate=z.infer<typeof channelTemplate>;
export type ProviderSurface="enterprise"|"platform";
export type ProviderWorkspaceLocation =
 | {step:"list"}
 | {step:"add"}
 | {step:"brave-search"}
 | {step:"unavailable"}
 | {step:"setup";template:ProviderTemplate}
 | {step:"detail";connectionId:string;onboarding?:true};

const registered=/^uc-[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;
function one(query:Pick<URLSearchParams,"getAll">,key:string){
 const values=query.getAll(key);
 return values.length===1?values[0]:undefined;
}

export function providerWorkspaceLocation(query:Pick<URLSearchParams,"getAll">|null):ProviderWorkspaceLocation{
 if(!query)return {step:"list"};
 const step=one(query,"providerStep");
 if(step==="add")return {step};
 if(step==="brave-search"){
  const section=one(query,"section"),view=one(query,"view");
  if(section==="providers"&&query.getAll("view").length===0||view==="providers"&&query.getAll("section").length===0)return {step};
  return {step:"list"};
 }
 if(step==="setup"){
  const provider=one(query,"providerType");
  const template=channelTemplate.safeParse(provider==="openai-official"?"openai-mini-v1":provider);
  if(template.success)return {step,template:template.data};
 }
 if(step==="detail"){
  const connectionId=one(query,"providerChannel");
  if(connectionId&&registered.test(connectionId))return {step,connectionId,...(one(query,"providerFrom")==="setup"?{onboarding:true}:{})};
  return {step:"unavailable"};
 }
 return {step:"list"};
}

export function providerWorkspaceLocationFromQuery(query:Record<string,string|string[]|undefined>):ProviderWorkspaceLocation{
 return providerWorkspaceLocation({getAll(key){
  const values=query[key];
  return Array.isArray(values)?values:values===undefined?[]:[values];
 }});
}

export function providerWorkspaceHref(surface:ProviderSurface,location:ProviderWorkspaceLocation){
 const platform=surface==="platform";
 const query=new URLSearchParams({[platform?"section":"view"]:"providers"});
 if(location.step!=="list"){
  query.set("providerStep",location.step==="unavailable"?"detail":location.step);
  if(location.step==="setup")query.set("providerType",location.template==="openai-mini-v1"?"openai-official":location.template);
  if(location.step==="detail"&&registered.test(location.connectionId)){
   query.set("providerChannel",location.connectionId);
   if(location.onboarding)query.set("providerFrom","setup");
  }
 }
 return (platform?platformModelServicesPath:modelServicesPath)+"?"+query;
}

export function selectedProviderChannel(value:unknown) {
 return typeof value==="string"&&registered.test(value)?value:undefined;
}

export function providerModelsHref(connectionId?:string) {
 const selected=selectedProviderChannel(connectionId);
 return modelServicesPath+"?view=provider-models"+(selected?"&providerChannel="+selected:"");
}

// Navigation hints only. The destination still reads the current options, permissions and quote.
type ProviderMedia="vision"|"generation"|"editing";
export type ProviderModelHint={connectionId:string;model:string;version:string;commerce:boolean;media?:ProviderMedia;content?:boolean};

export function providerPurposeHref(org:string,connectionId:string,item:{model:string;version:string},target:boolean|ProviderMedia|"content"=false){
 const ability=typeof target==="string"?target:target?"commerce":"text";
 const vision=ability==="vision";
 const query=new URLSearchParams({view:vision?"images":"purposes",org,providerChannel:connectionId,model:item.model,version:item.version,ability});
 return modelServicesPath+"?"+query+(vision?"#enterprise-default-multimodal":"#business-models");
}

export function providerModelHint(query:Pick<URLSearchParams,"getAll">|null,org:string):ProviderModelHint|undefined{
 if(!query||one(query,"org")!==org)return;
 const view=one(query,"view");
 if(view!=="purposes"&&!(view==="images"&&one(query,"ability")==="vision"))return;
 const connectionId=selectedProviderChannel(one(query,"providerChannel")),model=one(query,"model"),version=one(query,"version"),ability=one(query,"ability");
 if(!connectionId||!model||!version||model.length>128||version.length>79)return;
 if(ability==="vision"||ability==="generation"||ability==="editing")return {connectionId,model,version,commerce:false,media:ability};
 if(ability==="content")return {connectionId,model,version,commerce:false,content:true};
 if(ability!=="text"&&ability!=="commerce")return;
 return {connectionId,model,version,commerce:ability==="commerce"};
}
