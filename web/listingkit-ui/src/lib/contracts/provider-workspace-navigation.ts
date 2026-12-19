import {platformModelServicesPath} from "./model-services-navigation";

export type ProviderWorkspaceLocation =
 | {step:"list"}
 | {step:"unavailable"}
 | {step:"brave-search"}
 | {step:"detail";connectionId:string};

const registered=/^uc-[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;

export function selectedProviderChannel(value: unknown){return typeof value==="string"&&registered.test(value)?value:undefined;}

export function providerWorkspaceLocationFromQuery(query:Record<string,string|string[]|undefined>):ProviderWorkspaceLocation{
 if(query.section!=="providers")return {step:"list"};
 if(query.providerStep===undefined&&query.providerChannel===undefined)return {step:"list"};
 if(query.providerStep==="brave-search"&&query.providerChannel===undefined)return {step:"brave-search"};
 if(query.providerStep==="detail"&&typeof query.providerChannel==="string"&&registered.test(query.providerChannel))return {step:"detail",connectionId:query.providerChannel};
 return {step:"unavailable"};
}

export function providerWorkspaceLocationFromSearch(params:Pick<URLSearchParams,"getAll">){
 function read(key:string){
  const values=params.getAll(key);
  return values.length>1?values:values[0];
 }
 return providerWorkspaceLocationFromQuery({section:read("section"),providerStep:read("providerStep"),providerChannel:read("providerChannel")});
}

export function platformProviderHref(location:ProviderWorkspaceLocation){
 const query=new URLSearchParams({section:"providers"});
 if(location.step==="detail"&&registered.test(location.connectionId)){
  query.set("providerStep","detail");
  query.set("providerChannel",location.connectionId);
 }else if(location.step!=="list"){
  query.set("providerStep",location.step==="brave-search"?"brave-search":"unavailable");
 }
 return platformModelServicesPath+"?"+query;
}
