import {afterEach, beforeEach, expect, it, vi} from "vitest";
import {buildWorkbenchBrowserResponse, buildWorkbenchUpstreamRequest} from "./workbench-proxy";

const item="550e8400-e29b-41d4-a716-446655440001";
const store="550e8400-e29b-41d4-a716-446655440002";
const receipt="550e8400-e29b-41d4-a716-446655440003";
const key="550e8400-e29b-41d4-a716-446655440004";
const id="550e8400-e29b-41d4-a716-446655440005";
const proof="b".repeat(64);
const target=["supply-preparations","collection-items",item,"walmart-us-drafts",store];
const content={title:"Edited case",description:"Edited description."};
const command={expectedRevision:0,receiptId:receipt,originProof:proof,targetProof:proof,content};
const view={itemId:item,storeId:store,market:"walmart-us",language:"en-US",targetProof:proof};
const result={...view,commandKey:key,draft:{id,receiptId:receipt,revision:1,sourceVersion:"2",sourceLanguage:"en-US",state:"pending_completion",outdated:false,
  content,savedAt:"2026-12-17T00:00:00Z"}};

beforeEach(()=>{
  vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL","http://localhost");
  vi.stubEnv("LISTINGKIT_SUPPLY_CHAIN_ENABLED","true");
  vi.stubEnv("LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED","true");
  vi.stubEnv("LISTINGKIT_WALMART_REUSE_DRAFTS_ENABLED","true");
});
afterEach(()=>vi.unstubAllEnvs());

function request(path=target, commandBody?:object, override?:Record<string,string>, query=""){
  const post=commandBody!==undefined;
  return buildWorkbenchUpstreamRequest(new Request(`http://localhost/api/workbench/${path.join("/")}${query}`,{
    method:post?"POST":"GET",body:post?JSON.stringify(commandBody):undefined,headers:{
      cookie:"shuomi_effective_organization=org-a","X-Expected-Organization-ID":"org-a",
      "X-Expected-User-ID":"actor-a",...(post?{origin:"http://localhost","Content-Type":"application/json","Idempotency-Key":key}:{}),...override,
    },
  }),path,"server-token","actor-a");
}

it("gates all routes to the selected normal private composition; scoped save is a mutation",async()=>{
  const p=await request(target,command);
  if(p instanceof Response) throw new Error(`save not enabled: ${p.status}`);
  expect(p.sourceMutation).toBe(true);
  expect(p.expectedStoreId).toBe(`${item}:${store}:${key}`);
  expect((await buildWorkbenchBrowserResponse(Response.json(result),p.responseContract,p.expectedStoreId)).status).toBe(200);
  for(const bad of [{...command,organizationId:"other"},{...command,price:1},{...command,language:"fr-FR"},{...command,expectedRevision:-1},{...command,content:{description:"missing title"}}]){
    expect(await request(target,bad)).toBeInstanceOf(Response);
  }
  expect(await request(target,command,{origin:"http://different.invalid"})).toBeInstanceOf(Response);
  expect(await request(target,command,{"Idempotency-Key":"bad"})).toBeInstanceOf(Response);
  expect(await request(target,command,{"X-Expected-User-ID":"foreign"})).toBeInstanceOf(Response);
  expect(await request(target,undefined,undefined,"?after="+id)).toBeInstanceOf(Response);
  expect(await request(target,undefined,{"Content-Encoding":"gzip"})).toBeInstanceOf(Response);
  vi.stubEnv("LISTINGKIT_CONTROLLED_LOCAL_DRAFT_ENABLED","true");
  expect(await request(target)).toBeInstanceOf(Response);
  vi.stubEnv("LISTINGKIT_CONTROLLED_LOCAL_DRAFT_ENABLED","false");
  vi.stubEnv("LISTINGKIT_WALMART_REUSE_DRAFTS_ENABLED","false");
  for(const r of [request(target),request(target,command),request([...target,"commands",key])]){
    const refused=await r; expect(refused).toBeInstanceOf(Response);expect((refused as Response).status).toBe(404);
  }
});

it("correlates every read and command against its exact item, destination, and key", async()=>{
  const read=await request();
  const recover=await request([...target,"commands",key]);
  if(read instanceof Response || recover instanceof Response) throw new Error("draft routes unavailable");
  expect(read.sourceMutation).toBe(false);
  expect((await buildWorkbenchBrowserResponse(Response.json(view),read.responseContract,read.expectedStoreId)).status).toBe(200);
  expect((await buildWorkbenchBrowserResponse(Response.json(result),recover.responseContract,recover.expectedStoreId)).status).toBe(200);
  for(const changed of [{...result,storeId:id},{...result,itemId:store},{...result,commandKey:id},{...result,draft:undefined},
    {...result,draft:{...result.draft,content:{...content,stock:1}}}]){
    expect((await buildWorkbenchBrowserResponse(Response.json(changed),recover.responseContract,recover.expectedStoreId)).status).toBe(502);
  }
});
