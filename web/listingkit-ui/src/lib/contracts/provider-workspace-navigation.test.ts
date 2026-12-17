import {describe,expect,it} from "vitest";
import {platformProviderHref,providerWorkspaceLocationFromQuery,providerWorkspaceLocationFromSearch} from "./provider-workspace-navigation";

const id="uc-92ff6319-fdb7-5c55-9fa6-c7c16c0048d2";
const base="/workbench/account/organization/platform-models?section=providers";

describe("platform provider URLs",()=>{
 it("restores the existing platform provider account or the fixed Brave account",()=>{
  expect(platformProviderHref({step:"list"})).toBe(base);
  expect(platformProviderHref({step:"brave-search"})).toBe(base+"&providerStep=brave-search");
  expect(platformProviderHref({step:"detail",connectionId:id})).toBe(base+"&providerStep=detail&providerChannel="+id);
  expect(providerWorkspaceLocationFromQuery({section:"providers",providerStep:"detail",providerChannel:id})).toEqual({step:"detail",connectionId:id});
 });
 it("preserves the exact account on history restoration without collapsing duplicate parameters",()=>{
  const search=new URL(platformProviderHref({step:"detail",connectionId:id}),"https://example.invalid").searchParams;
  expect(providerWorkspaceLocationFromSearch(search)).toEqual({step:"detail",connectionId:id});
  search.append("providerChannel",id);
  expect(providerWorkspaceLocationFromSearch(search)).toEqual({step:"unavailable"});
  search.delete("providerChannel");
  expect(providerWorkspaceLocationFromSearch(search)).toEqual({step:"unavailable"});
 });
 it("rejects an identity from another section, arbitrary values, or duplicates",()=>{
  expect(providerWorkspaceLocationFromQuery({section:"search",providerStep:"brave-search"})).toEqual({step:"list"});
  expect(providerWorkspaceLocationFromQuery({section:"providers"})).toEqual({step:"list"});
  expect(providerWorkspaceLocationFromQuery({section:"providers",providerStep:["brave-search","detail"]})).toEqual({step:"unavailable"});
  expect(providerWorkspaceLocationFromQuery({section:"providers",providerStep:"brave-search",providerChannel:id})).toEqual({step:"unavailable"});
  expect(providerWorkspaceLocationFromQuery({section:"providers",providerChannel:id})).toEqual({step:"unavailable"});
  expect(platformProviderHref({step:"detail",connectionId:"not-valid"})).toBe(base+"&providerStep=unavailable");
  for(const providerChannel of [undefined,"",[id,id],"display-name",id+"?extra=1"]){
   const location=providerWorkspaceLocationFromQuery({section:"providers",providerStep:"detail",providerChannel});
   expect(location).toEqual({step:"unavailable"});
   const href=platformProviderHref(location);
   expect(href).toBe(base+"&providerStep=unavailable");
   expect(providerWorkspaceLocationFromQuery(Object.fromEntries(new URL(href,"https://example.invalid").searchParams))).toEqual(location);
  }
 });
});
