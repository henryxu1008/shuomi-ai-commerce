import {describe,expect,it} from "vitest";
import {providerWorkspaceHref,providerWorkspaceLocation,providerWorkspaceLocationFromQuery,providerModelsHref,selectedProviderChannel,providerModelHint,providerPurposeHref} from "./provider-workspace-navigation";

const id="uc-92ff6319-fdb7-5c55-9fa6-c7c16c0048d2";
function from(href:string){return providerWorkspaceLocation(new URL(href,"https://test.invalid").searchParams)}

describe("provider workspace URLs",()=>{
 it("recognizes product content only for a single explicit selection within this organization",()=>{
  const item={model:"owned",version:"revision-1"};
  const query=new URL(providerPurposeHref("alpha",id,item,"content"),"https://test.invalid").searchParams;
  expect(providerModelHint(query,"alpha")).toEqual({...item,connectionId:id,commerce:false,content:true});
  expect(providerModelHint(query,"beta")).toBeUndefined();
  query.append("ability","text");
  expect(providerModelHint(query,"alpha")).toBeUndefined();
 });
 it.each(["vision","generation","editing"] as const)("keeps a %s link separate from text and ignores other enterprises",media=>{
  const item={model:"shared-name",version:"revision-1"};
  const url=new URL(providerPurposeHref("alpha",id,item,media),"https://test.invalid");
  const query=url.searchParams;
  expect(query.get("view")).toBe(media==="vision"?"images":"purposes");
  expect(url.hash).toBe(media==="vision"?"#enterprise-default-multimodal":"#business-models");
  const other=new URLSearchParams(query);
  other.set("view",media==="vision"?"purposes":"images");
  expect(providerModelHint(other,"alpha")).toEqual(media==="vision"?{...item,connectionId:id,commerce:false,media}:undefined);
  expect(providerModelHint(query,"alpha")).toEqual({...item,connectionId:id,commerce:false,media});
  expect(providerModelHint(query,"beta")).toBeUndefined();
  query.append("ability","commerce");
  expect(providerModelHint(query,"alpha")).toBeUndefined();
 });
 it("only marks a single matching model from the same enterprise",()=>{
  const item={model:"model + & 2",version:"revision-1"};
  for(const commerce of [false,true]){
   const query=new URL(providerPurposeHref("alpha",id,item,commerce),"https://test.invalid").searchParams;
   expect(providerModelHint(query,"alpha")).toEqual({...item,connectionId:id,commerce});
   expect(providerModelHint(query,"beta")).toBeUndefined();
   for(const [key,value] of query){
    const duplicate=new URLSearchParams(query);
    duplicate.append(key,value);
    expect(providerModelHint(duplicate,"alpha")).toBeUndefined();
   }
  }
 });
 it("roundtrips only a single opaque channel id on the provider model page",()=>{
  const bare="/workbench/account/organization/model-route-pricing?view=provider-models";
  expect(providerModelsHref(id)).toBe(bare+"&providerChannel="+id);
  for(const value of [null,undefined,[id],[id,id],"name",id+"&name=display",id+"#details"]){
   expect(selectedProviderChannel(value)).toBeUndefined();
   expect(providerModelsHref(selectedProviderChannel(value))).toBe(bare);
  }
 });
 it("roundtrips the four reloadable steps with separate enterprise and platform bases",()=>{
  for(const scope of ["enterprise","platform"] as const){
   for(const route of [{step:"list"},{step:"add"},{step:"setup",template:"deepseek-official-chat-v1"},{step:"detail",connectionId:id,onboarding:true}] as const){
    const href=providerWorkspaceHref(scope,route);
    expect(href).toContain(scope==="enterprise"?"model-route-pricing?view=providers":"platform-models?section=providers");
    expect(from(href)).toEqual(route);
   }
  }
 });
 it("uses a provider-level official OpenAI URL while keeping the credential template and old bookmark",()=>{
  for(const surface of ["platform","enterprise"] as const){
   const route={step:"setup",template:"openai-mini-v1"} as const;
   const href=providerWorkspaceHref(surface,route);
   expect(href).toContain("providerType=openai-official");
   expect(href).not.toContain("openai-mini-v1");
   expect(from(href)).toEqual(route);
   expect(from(href.replace("openai-official","openai-mini-v1"))).toEqual(route);
  }
  expect(providerWorkspaceLocation(new URLSearchParams("providerStep=setup&providerType=openai-official&providerType=openai-mini-v1"))).toEqual({step:"list"});
 });
 it("opens each fixed Brave account only in its authorized workspace route",()=>{
  const route={step:"brave-search"} as const;
  expect(from(providerWorkspaceHref("platform",route))).toEqual(route);
  expect(from(providerWorkspaceHref("enterprise",{step:"brave-search"}))).toEqual({step:"brave-search"});
  expect(providerWorkspaceLocation(new URLSearchParams("view=providers&section=providers&providerStep=brave-search"))).toEqual({step:"list"});
  expect(providerWorkspaceLocation(new URLSearchParams("section=providers&providerStep=brave-search&providerStep=add"))).toEqual({step:"list"});
 });
 it("rejects arbitrary details and unknown or duplicated operations",()=>{
  for(const query of [
   "providerStep=setup&providerType=not-a-supported-template",
   "providerStep=setup&providerType=openai-mini-v1&providerType=deepseek-official-chat-v1",
   "providerStep=setup&providerStep=add&providerType=openai-mini-v1",
   "providerStep=detail&providerChannel=untrusted-name%2Fanything",
   "providerStep=detail&providerChannel="+id+"&providerChannel="+id,
  ])expect(providerWorkspaceLocation(new URLSearchParams(query))).toEqual({step:query.startsWith("providerStep=detail")?"unavailable":"list"});
 });
 it("rebuilds the auth-return link from safe tokens and discards unrelated fields",()=>{
  const safe=providerWorkspaceHref("enterprise",providerWorkspaceLocationFromQuery({
   providerStep:"detail",providerChannel:id,providerFrom:"not-onboarding",name:"display",apiKey:"should-never-be-in-url",other:"https://bad.invalid",
  }));
  expect(new URL(safe,"https://test.invalid").search).toBe("?view=providers&providerStep=detail&providerChannel="+id);
 });
});
