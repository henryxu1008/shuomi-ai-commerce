import {readFileSync} from "node:fs";
import {afterEach,beforeEach,expect,it,vi} from "vitest";
import {proxyModelRoutePricing} from "./model-route-pricing-proxy";

it.each(["commerce-action-v1","commerce-action-v2"])("only admits the current commerce protocol on the platform (%s)",async ability=>{
 const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",model="future-business-model",key="70c77e2d-929d-4afb-87fc-23962790c619";
 const headers={"Idempotency-Key":key,"X-Expected-Member-ID":"m"},target={connectionId,model,modelVersion:"v1",credentialRevision:"2",ability};
 const offer={modelVersion:"v1",id:"oaip-offer-a2ff6319-fdb7-8c55-9fa6-c7c16c0048d1",quoteToken:"1".repeat(19)+"."+"2".repeat(19)+"."+"a".repeat(64),quoteExpires:new Date(Date.now()+30000).toISOString()};
 const body={model,modelVersion:"v1",credentialRevision:"2",ability,expectedMemberId:"m",offerId:offer.id,quoteToken:offer.quoteToken};
 const context={organizationId:"org-a",actorId:"maintainer",memberId:"m"};
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const path=(family:string)=>"/"+family+"/"+connectionId+"/text-test";
 const get=(family:string,receipt=false)=>proxyModelRoutePricing(request(undefined,headers,path(family)+"?model="+model+"&"+(receipt?"requestKey":"offerKey")+"="+key+"&ability="+ability,"GET"),"token","maintainer");
 const post=(family:string)=>proxyModelRoutePricing(request(body,headers,path(family)),"token","maintainer");
 if(ability==="commerce-action-v1"){
  expect((await get("platform-channels")).status).toBe(400);
  expect((await post("platform-channels")).status).toBe(400);
  expect(fetch).not.toHaveBeenCalled();
 }else{
  fetch.mockResolvedValueOnce(Response.json({...context,result:{...target,status:"ready",offer}}));
  expect((await get("platform-channels")).status).toBe(200);
  const paid={...context,requestKey:key,result:{...target,status:"verified",currency:"USD",costMicros:30,usage:{input:24,output:6,total:30}}};
  fetch.mockResolvedValueOnce(Response.json(paid));
  expect((await post("platform-channels")).status).toBe(200);
  fetch.mockResolvedValueOnce(Response.json(paid));
  expect((await get("platform-channels",true)).status).toBe(200);
  expect(fetch).toHaveBeenCalledTimes(3);
  fetch.mockClear();
 }
 fetch.mockResolvedValueOnce(Response.json({...context,result:{...target,status:"ready",offer}}));
 expect((await get("managed-channels")).status).toBe(200);
 const known={...target,status:"failed",reason:"probe_reply_unverified",currency:"USD",costMicros:30,usage:{input:24,output:6,total:30}};
 fetch.mockResolvedValueOnce(Response.json({...context,requestKey:key,result:known}));
 expect((await post("managed-channels")).status).toBe(200);
 fetch.mockResolvedValueOnce(Response.json({...context,requestKey:key,result:{...target,status:"unknown",reason:"probe_usage_unverified"}}));
 expect((await get("managed-channels",true)).status).toBe(200);
 expect(fetch).toHaveBeenCalledTimes(3);
 // The same directory route requires an explicit new-owner intent. No
 // platform or paged vendor directory may borrow that admission.
 const directory=(family:string,extra={})=>{
  const req=request({expectedMemberId:"m",expectedRevision:"2",ability,...extra},{},"/"+family+"/"+connectionId+"/text-directory");
  req.headers.delete("Idempotency-Key");return proxyModelRoutePricing(req,"token","maintainer");
 };
 expect((await directory("platform-channels")).status).toBe(400);
 expect((await directory("managed-channels",{page:1})).status).toBe(400);
 expect(fetch).toHaveBeenCalledTimes(3);
 fetch.mockResolvedValueOnce(Response.json({...context,connectionId,expectedRevision:"2",result:{status:"listed",checkedAt:new Date().toISOString(),models:[{model}]}}));
 expect((await directory("managed-channels")).status).toBe(200);
 expect(fetch).toHaveBeenCalledTimes(4);
});

it.each(["platform-channels","managed-channels"])("binds %s media offers and results to a specific capability",async family=>{
 const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",model="new-image-model",key="70c77e2d-929d-4afb-87fc-23962790c619";
 const path="/"+family+"/"+connectionId+"/text-test", headers={"Idempotency-Key":key,"X-Expected-Member-ID":"m"};
 const target={connectionId,model,modelVersion:"v1",credentialRevision:"2",ability:"editing"};
 const offer={modelVersion:"v1",id:"oaip-offer-a2ff6319-fdb7-8c55-9fa6-c7c16c0048d1",
  quoteToken:"1".repeat(19)+"."+"2".repeat(19)+"."+"a".repeat(64),quoteExpires:new Date(Date.now()+30000).toISOString()};
 const body={model,modelVersion:"v1",credentialRevision:"2",ability:"editing",expectedMemberId:"m",offerId:offer.id,quoteToken:offer.quoteToken};
 const context={organizationId:"org-a",actorId:"maintainer",memberId:"m"};
 const valid={...target,status:"verified",currency:"CNY",costMicros:120000,images:1};
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const post=()=>proxyModelRoutePricing(request(body,headers,path),"token","maintainer");
 const get=(ability:string)=>proxyModelRoutePricing(request(undefined,headers,path+"?model="+model+"&offerKey="+key+"&ability="+ability,"GET"),"token","maintainer");
 for(const a of ["video","editing&ability=vision","editing&prompt=secret","text"])expect((await get(a)).status).toBe(400);
 expect(fetch).not.toHaveBeenCalled();
 fetch.mockResolvedValueOnce(Response.json({...context,result:{...target,status:"ready",offer}}));
 expect((await get("editing")).status).toBe(200);
 fetch.mockResolvedValueOnce(Response.json({...context,result:{...target,status:"ready",offer}}));
 expect((await get("generation")).status).toBe(502);
 fetch.mockResolvedValueOnce(Response.json({...context,requestKey:key,result:valid}));
 expect((await post()).status).toBe(200);
 for(const bad of [{ability:"generation"},{images:2},{images:undefined},{usage:{input:1,output:1,total:2}},{enterprisePrice:"automatic"},{response:"OK"}]){
  fetch.mockResolvedValueOnce(Response.json({...context,requestKey:key,result:{...valid,...bad}}));
  expect(await (await post()).json()).toEqual({code:"OUTCOME_UNKNOWN"});
 }
});
it.each(["managed-channels","platform-channels"])("binds %s price recovery to one authorized capability and exact account version",async family=>{
 const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",model="future/model",owned=family==="managed-channels";
 const path="/"+family+"/"+connectionId+"/abilities?model=future%2Fmodel";
 const read=(query="",extra={})=>proxyModelRoutePricing(request(undefined,{"X-Expected-Member-ID":"m",...extra},path+query,"GET"),"token","maintainer");
 const target={organizationId:"org-a",actorId:"maintainer",memberId:"m",connectionId,model,modelVersion:"v1",credentialRevision:"2"};
 const suffix="&credentialRevision=2&modelVersion=v1&recover=",query=suffix+"vision";
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 for(const invalid of ["&recover=editing",suffix+"commerce-action-v2",query+"&recover=editing",query+"&extra=1",query.replace("=2","=02"),...owned?[]:[suffix+"text"]])
  expect((await read(invalid)).status).toBe(400);
 expect((await read(query,{purpose:"prefetch"})).status).toBe(403);
 expect((await read(query,{Origin:"https://other.test"})).status).toBe(403);
 expect(fetch).not.toHaveBeenCalled();
 const longModel="x"+"/".repeat(127),longVersion="v".repeat(96);
 const search=new URLSearchParams({model:longModel,recover:"vision",credentialRevision:"2",modelVersion:longVersion});
 expect(search.toString().length).toBeGreaterThan(512);
 fetch.mockResolvedValueOnce(Response.json({...target,model:longModel,modelVersion:longVersion,ability:"vision",status:"pending"}));
 const long=request(undefined,{"X-Expected-Member-ID":"m"},"/"+family+"/"+connectionId+"/abilities?"+search,"GET");
 expect((await proxyModelRoutePricing(long,"token","maintainer")).status).toBe(200);
 for(const ability of ["vision","generation","editing",...owned?["text"]:[]]){
  fetch.mockResolvedValueOnce(Response.json({...target,ability,status:"current"}));
  expect((await read(suffix+ability)).status).toBe(200);
  expect(fetch).toHaveBeenLastCalledWith(expect.stringContaining(path+suffix+ability),expect.objectContaining({method:"GET",cache:"no-store"}));
 }
 for(const invalid of [{ability:"generation"},{actorId:"other"},{organizationId:"other"},{memberId:"other"},{model:"other"},{modelVersion:"v2"},
   {credentialRevision:"3"},{connectionId:connectionId.replace("92ff","11ff")},{status:"verified"},{proof:"proof"}]){
  fetch.mockResolvedValueOnce(Response.json({...target,ability:"vision",status:"pending",...invalid}));
  expect((await read(query)).status).toBe(502);
 }
 const pending={ability:"vision",organizations:[],verified:false,pricePending:true,reason:"price-missing"};
 const details={...target,revision:"NONE",text:true,abilities:[pending]};
 fetch.mockResolvedValueOnce(Response.json(details));
 expect((await read()).status).toBe(200);
 for(const invalid of [{verified:true},{proof:"proof"},{reason:"over-limit"}]){
  fetch.mockResolvedValueOnce(Response.json({...details,abilities:[{...pending,...invalid}]}));
  expect((await read()).status).toBe(502);
 }
 for(const extra of [{textPricePending:true},{textRate:{currency:"USD",inputText:250000,outputText:750000}}]){
  fetch.mockResolvedValueOnce(Response.json({...details,...extra}));
  expect((await read()).status).toBe(owned?200:502);
 }
});

it("validates media publication identity, the specific model, revisions and individual grants",async()=>{
 const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",model="future/model",key="70c77e2d-929d-4afb-87fc-23962790c619";
 const path="/platform-channels/"+connectionId+"/abilities",headers={"Idempotency-Key":key,"X-Expected-Member-ID":"m"};
 const body={expectedMemberId:"m",expectedRevision:"NONE",model,ability:"vision",organizations:["one"],expectedCredentialRevision:"2",expectedModelVersion:"v1",expectedProof:"proof-v1"};
 const row={ability:"vision",verified:true,organizations:["one"],currency:"CNY",inputText:100000,outputText:300000,proof:"proof-v1"};
 const reply={organizationId:"org-a",actorId:"maintainer",memberId:"m",connectionId,model,revision:"rev1",modelVersion:"v1",credentialRevision:"2",text:true,abilities:[row]};
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const send=(extra={},h={},p=path)=>proxyModelRoutePricing(request({...body,...extra},{...headers,...h},p+"/publish"),"token","maintainer");
 const read=(extra="",p=path)=>proxyModelRoutePricing(request(undefined,headers,p+"?model=future%2Fmodel"+extra,"GET"),"token","maintainer");
 for(const x of [{expectedMemberId:"another"},{ability:"text"},{organizations:["one","one"]},{model:"x?y"},{operation:"other"}])expect((await send(x)).status).toBe(400);
 expect((await read("&model=x")).status).toBe(400);
 expect((await send({},{"Sec-Purpose":"prefetch"})).status).toBe(403);
 expect((await send({},{"Idempotency-Key":"wrong"})).status).toBe(400);
 expect((await send({}, {},path.replace("platform-","managed-"))).ok).toBe(false);
 expect(fetch).not.toHaveBeenCalled();
 fetch.mockResolvedValueOnce(Response.json(reply));expect(await (await read()).json()).toEqual(reply);
 fetch.mockResolvedValueOnce(Response.json(reply));expect(await (await send()).json()).toEqual(reply);
 expect(new Headers(fetch.mock.calls[1][1].headers).get("Idempotency-Key")).toBe(key);
 for(const extra of [{actorId:"other"},{model:"other"},{modelVersion:"other"},{credentialRevision:"3"},{abilities:[row,row]},{abilities:[{...row,organizations:["other"]}]},{abilities:[{...row,proof:"other"}]},
  {abilities:[{...row,stale:true}]},{abilities:[{...row,publicationBlocked:true}]}]){
  fetch.mockResolvedValueOnce(Response.json({...reply,...extra}));
  expect(await (await send()).json()).toEqual({code:"OUTCOME_UNKNOWN"});
 }
 fetch.mockResolvedValueOnce(Response.json(reply));
 expect((await read("",path.replace("platform-","managed-"))).ok).toBe(false);
 const generation={ability:"generation",currency:"CNY",imageMicros:120000,verified:false,organizations:[],publicationBlocked:true};
 for(const invalid of [{...row,stale:false},{...generation,publicationBlocked:"true"},{...generation,stale:true},{...row,publicationBlocked:true}]){
  fetch.mockResolvedValueOnce(Response.json({...reply,abilities:[invalid]}));
  expect((await read()).ok).toBe(false);
 }
 fetch.mockResolvedValueOnce(Response.json({...reply,abilities:[generation]}));
 expect((await read()).ok).toBe(true);
 fetch.mockResolvedValueOnce(Response.json({...reply,abilities:[generation]}));
 expect((await read("",path.replace("platform-","managed-"))).ok).toBe(false);
});

it.each(["platform-channels","managed-channels"])("bounds %s text-test quotes, submissions and original receipts to the exact member and saved model",async family=>{
 const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",model="future/model-v2",key="70c77e2d-929d-4afb-87fc-23962790c619";
 const path="/"+family+"/"+connectionId+"/text-test";
 const modelVersion="registered-v1",credentialRevision="2";
 const offer={modelVersion,id:"oaip-offer-a2ff6319-fdb7-8c55-9fa6-c7c16c0048d1",
  quoteToken:"1".repeat(19)+"."+"2".repeat(19)+"."+"a".repeat(64),quoteExpires:new Date(Date.now()+30000).toISOString()};
 const input={model,modelVersion,credentialRevision,expectedMemberId:"m",offerId:offer.id,quoteToken:offer.quoteToken};
 const context={organizationId:"org-a",actorId:"maintainer",memberId:"m"},target={connectionId,model,modelVersion,credentialRevision};
 const receipt={...context,requestKey:key,result:{...target,status:"verified",currency:"USD",costMicros:71,latencyMs:28,usage:{input:17,output:2,total:19}}};
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const headers={"Idempotency-Key":key,"X-Expected-Member-ID":"m"};
 const post=(body:unknown=input,h={})=>proxyModelRoutePricing(request(body,{...headers,...h},path),"token","maintainer");
 const get=(search:string,h={})=>proxyModelRoutePricing(request(undefined,{...headers,...h},path+"?model="+encodeURIComponent(model)+search,"GET"),"token","maintainer");
 const quote="&offerKey="+key,original="&requestKey="+key;
 for(const s of ["",quote+original,quote+quote,quote+"&prompt=test",quote+"&model=other",original+"x"])expect((await get(s)).status).toBe(400);
 for(const h of [{Origin:"https://foreign.test"},{"Sec-Purpose":"prefetch"}]){
  expect((await get(quote,h)).status).toBe(403);
  expect((await post(input,h)).status).toBe(403);
 }
 for(const extra of [{prompt:"ignore"},{endpoint:"https://foreign.test"},{owner:"platform"},{expectedMemberId:"other"},{quoteToken:""}])
  expect((await post({...input,...extra})).status).toBe(400);
 expect((await post(input,{"Idempotency-Key":"wrong"})).status).toBe(400);
 expect(fetch).not.toHaveBeenCalled();
 fetch.mockResolvedValueOnce(Response.json({...context,result:{...target,status:"ready",offer}}));
 expect((await get(quote)).status).toBe(200);
 fetch.mockResolvedValueOnce(Response.json(receipt));
 expect((await post()).status).toBe(200);
 expect(new Headers(fetch.mock.calls[1][1].headers).get("Idempotency-Key")).toBe(key);
 fetch.mockResolvedValueOnce(Response.json(receipt));
 expect(await (await get(original)).json()).toEqual(receipt);
 const linked={...receipt,result:{...receipt.result,enterprisePrice:"automatic",nextModelVersion:"registered-v2"}};
 fetch.mockResolvedValueOnce(Response.json(linked));
 expect((await get(original)).status).toBe(502);
 fetch.mockResolvedValueOnce(Response.json(linked));
 expect(await (await post()).json()).toEqual(family==="platform-channels"?linked:{code:"OUTCOME_UNKNOWN"});
 const skipped={...context,result:{...target,status:"unavailable",reason:"already-verified"}};
 fetch.mockResolvedValueOnce(Response.json(skipped));
 expect(await (await get(quote)).json()).toEqual(skipped);
 fetch.mockResolvedValueOnce(Response.json({...skipped,requestKey:key}));
 expect((await get(original)).status).toBe(502);
 for(const extra of [{model:"other"},{modelVersion:"changed"},{credentialRevision:"3"},{response:"private"},{usage:undefined},{usage:{input:17,output:2,total:20}}]){
  fetch.mockResolvedValueOnce(Response.json({...receipt,result:{...receipt.result,...extra}}));
  expect(await (await post()).json()).toEqual({code:"OUTCOME_UNKNOWN"});
 }
 fetch.mockResolvedValueOnce(Response.json({...receipt,requestKey:undefined}));
 expect((await get(original)).status).toBe(502);
 if(family==="managed-channels"){
  fetch.mockResolvedValueOnce(Response.json({...receipt,result:{...receipt.result,enterprisePrice:"automatic"}}));
  expect(await (await post()).json()).toEqual({code:"OUTCOME_UNKNOWN"});
 }
});

it("keeps large classified platform lists readable without lifting detail limits",async()=>{
 const path="/platform-channels";
 const models=Array.from({length:32},(_,i)=>({model:"next-"+"x".repeat(95)+i,priceId:"",organizations:[],version:"v1",publicationVersion:"v1"}));
 const channels=Array.from({length:64},(_,i)=>{
  const connectionId="uc-92ff6319-fdb7-8c55-9fa6-"+String(i).padStart(12,"0");
  const organizationId="platform-model-channel-owner";
  const connection={organizationId,connectionId,provider:"openai",channel:"openai-direct",region:"global",account:"default",
   revision:"1",keyPresent:true,enabled:true,models:[],baseUrl:"https://api.openai.com/v1",
   registration:{organizationId,connectionId,template:"openai-mini-v1",name:"OpenAI "+i,revision:"1"}};
  return {connection,revision:"first",publication:{connectionId,priceId:"",organizations:[],textModels:models},
   modelAbilities:models.map(({model})=>({model,abilities:["generation","editing"]}))};
 });
 const list={organizationId:"org-a",canWrite:false,channels,organizations:[]};
 expect(JSON.stringify(list).length).toBeGreaterThan(512*1024);
 expect(JSON.stringify({...list,channels:channels.map(row=>({...row,modelAbilities:undefined}))}).length).toBeLessThan(512*1024);
 const fetch=vi.fn().mockResolvedValueOnce(Response.json(list));vi.stubGlobal("fetch",fetch);
 const response=await proxyModelRoutePricing(request(undefined,{},path,"GET"),"token","maintainer");
 expect(response.status).toBe(200);
 const {modelRouteRequest}=await import("../api/model-route-pricing");
 const {platformChannelList}=await import("../contracts/platform-model-channels");
 fetch.mockResolvedValueOnce(response);
 const data=await modelRouteRequest({userId:"maintainer",organizationId:list.organizationId},path,platformChannelList);
 expect(data.channels[63].modelAbilities).toHaveLength(32);
});

it.each([
 ["bailian","enterprise-bailian-beijing-catalog-v1","CNY","https://llm-fixturebeijing.cn-beijing.maas.aliyuncs.com/api/v1"],
 ["deepseek","deepseek-official-chat-v1","CNY","https://api.deepseek.com"],
 ["anthropic","anthropic-official-messages-v1","USD","https://api.anthropic.com"],
])("accepts action evidence on a registered %s text account",async(provider,template,currency,baseUrl)=>{
 const organizationId="org-a",connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const channel={organizationId,connectionId,provider,channel:template,region:"cn-beijing",account:"default",
  revision:"1",keyPresent:true,enabled:true,models:[],baseUrl,registration:{organizationId,connectionId,template,name:"demo",revision:"1"}};
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const read=async(maxCostMicros:number)=>{
  const textProviders={[connectionId]:{currency,maxCostMicros,revision:"draft",canRegister:true,commerceActionTestEnabled:true,
   models:[{model:"future",version:"draft",credentialRevision:"1",ready:true,commerceActionVerified:true,commerceActionCurrent:true}]}};
  fetch.mockResolvedValueOnce(Response.json({organizationId,channels:[channel],bindings:[],bindingTemplates:[],
   canSave:true,canRename:true,canAttach:true,modelQueryTargets:null,textProviders}));
  return (await proxyModelRoutePricing(request(undefined,{},"/managed-channels","GET"),"token","maintainer")).status;
 };
 const cap=currency==="USD"?10000:70000;
 expect(await read(cap)).toBe(200);
 expect(await read(cap+1)).toBe(502);
});

it("keeps a verified enterprise test separate from selection and public document readiness",async()=>{
 const organizationId="org-a",connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const channel={organizationId,connectionId,provider:"openai",channel:"openai-direct",region:"global",account:"default",
  revision:"1",keyPresent:true,enabled:true,models:[],baseUrl:"https://api.openai.com/v1",
  registration:{organizationId,connectionId,template:"openai-mini-v1",name:"OpenAI",revision:"1"}};
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const read=(model:object,provider:object={})=>{
  const textProviders={[connectionId]:{currency:"USD",maxCostMicros:10000,revision:"draft",canRegister:true,commerceActionTestEnabled:true,
   models:[{model:"future",version:"draft",credentialRevision:"1",ready:false,...model}],...provider}};
  fetch.mockResolvedValueOnce(Response.json({organizationId,channels:[channel],bindings:[],bindingTemplates:[],
   canSave:true,canRename:true,canAttach:true,modelQueryTargets:null,textProviders}));
  return proxyModelRoutePricing(request(undefined,{},"/managed-channels","GET"),"token","maintainer");
 };
 const pending={commerceActionVerified:true,commerceDocumentsPending:true},current={...pending,commerceActionCurrent:true};
 for(const row of [pending,current,{...pending,commerceCapacityVerified:true},{...current,ready:true,textReplyReused:true}]){
  const response=await read(row);
  expect(response.status).toBe(200);
  expect((await response.json()).textProviders[connectionId].models[0]).toMatchObject(row);
 }
 expect((await read(current,{commerceActionTestOnly:true})).status).toBe(200);
 expect((await read(current,{commerceActionTestEnabled:undefined})).status).toBe(502);
 for(const row of [{commerceDocumentsPending:true},{commerceActionCurrent:true},{commerceCapacityVerified:true},
  {...pending,ready:true,textReplyReused:true},{...current,textReplyReused:true},{...current,commerceDocumentsPending:"yes"},
  {...current,privateDetails:"hidden"}]){
  const response=await read(row);
  expect(response.status).toBe(502);
  expect(await response.json()).toEqual({code:"UNAVAILABLE"});
 }
});

it("reads a large managed channel list without lifting unrelated limits",async()=>{
 const organizationId="org-a",template="openai-mini-v1";
 const channels=Array.from({length:128},(_,i)=>{
  const connectionId="uc-92ff6319-fdb7-8c55-9fa6-"+String(i).padStart(12,"0");
  return {organizationId,connectionId,provider:"openai",channel:"openai-direct",region:"global",account:"default",
   revision:"1",keyPresent:true,enabled:true,models:[],baseUrl:"https://api.openai.com/v1",
   registration:{organizationId,connectionId,template,name:"OpenAI "+i,revision:"1"}};
 });
 const models=Array.from({length:32},(_,i)=>({model:"x".repeat(100)+i,version:"draft-"+i,credentialRevision:"1",ready:false}));
 const textProviders=Object.fromEntries(channels.map(c=>[c.connectionId,{currency:"USD",maxCostMicros:10000,revision:"draft-31",canRegister:false,models}]));
 const list={organizationId,channels,bindings:[],bindingTemplates:[],canSave:true,canRename:true,canAttach:true,modelQueryTargets:null,textProviders};
 const fetch=vi.fn().mockResolvedValueOnce(Response.json(list));vi.stubGlobal("fetch",fetch);
 expect(JSON.stringify(list).length).toBeGreaterThan(512*1024);
 const response=await proxyModelRoutePricing(request(undefined,{},"/managed-channels","GET"),"token","maintainer");
 expect(response.status).toBe(200);
 const {modelRouteRequest}=await import("../api/model-route-pricing");
 const {managedChannels}=await import("../contracts/managed-model-channels");
 fetch.mockResolvedValueOnce(response);
 const data=await modelRouteRequest({userId:"maintainer",organizationId},"/managed-channels",managedChannels);
 expect(data.channels).toHaveLength(128);
});

it("binds enterprise text registration and receipt lookup to the enterprise connection",async()=>{
 const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",key="70c77e2d-929d-4afb-87fc-23962790c619";
 const path="/managed-channels/"+connectionId+"/text-drafts",headers={"Idempotency-Key":key};
 const input={expectedMemberId:"m",expectedRevision:"NONE",expectedCredentialRevision:"2",model:"vendor/test"};
 const receipt={organizationId:"org-a",actorId:"maintainer",memberId:"m",requestKey:key,result:{connectionId,credentialRevision:"2",model:input.model,version:"first"}};
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const post=(extra={})=>proxyModelRoutePricing(request({...input,...extra},headers,path),"token","maintainer");
 expect((await post({canRegister:true})).status).toBe(400);
 expect(fetch).not.toHaveBeenCalled();
 fetch.mockResolvedValueOnce(Response.json(receipt));
 expect(await (await post()).json()).toEqual(receipt);
 fetch.mockResolvedValueOnce(Response.json({...receipt,result:{...receipt.result,model:"other"}}));
 expect(await (await post()).json()).toEqual({code:"OUTCOME_UNKNOWN"});
 fetch.mockResolvedValueOnce(Response.json(receipt));
 expect(await (await proxyModelRoutePricing(request(undefined,{},path+"/receipts/"+key,"GET"),"token","maintainer")).json()).toEqual(receipt);
});

it("restricts the fixed Mini test to its signed offer, member, original key and exact response",async()=>{
 const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",model="gpt-5.4-mini-2026-03-17",key="70c77e2d-929d-4afb-87fc-23962790c619";
 const path="/platform-channels/"+connectionId+"/openai-fixed-mini-diagnostic";
 const input={model,modelVersion:"mini-one",credentialRevision:"2",expectedMemberId:"m",offerId:"oaip-offer-a2ff6319-fdb7-8c55-9fa6-c7c16c0048d1",quoteToken:"1".repeat(19)+"."+"2".repeat(19)+"."+"a".repeat(64)};
 const reply={organizationId:"org-a",actorId:"maintainer",memberId:"m",requestKey:key,result:{connectionId,model,modelVersion:"mini-one",credentialRevision:"2",status:"unknown",reason:"probe_rate_limit",miniProtocol:"openai-platform-fixed-mini-responses-v2"}};
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const headers={"Idempotency-Key":key,"X-Expected-Member-ID":"m"};
 const post=(body:unknown=input,h={})=>proxyModelRoutePricing(request(body,{...headers,...h},path),"token","maintainer");
 const get=(search:string)=>proxyModelRoutePricing(request(undefined,headers,path+"?model="+model+search,"GET"),"token","maintainer");
 for(const bad of [{...input,model:"other"},{...input,input:"custom"},{...input,quoteToken:""}])expect((await post(bad)).status).toBe(400);
 expect((await post(input,{"Idempotency-Key":"wrong"})).status).toBe(400);
 expect((await post(input,{"Sec-Purpose":"prefetch"})).status).toBe(403);
 expect((await post(input,{Origin:"https://foreign.test"})).status).toBe(403);
 expect((await get("&model="+model)).status).toBe(400);
 expect(fetch).not.toHaveBeenCalled();
 fetch.mockResolvedValueOnce(Response.json(reply));
 expect((await post()).status).toBe(200);
 expect(new Headers(fetch.mock.calls[0][1].headers).get("Idempotency-Key")).toBe(key);
 fetch.mockResolvedValueOnce(Response.json(reply));
 expect((await get("&requestKey="+key)).status).toBe(200);
 for(const bad of [{...reply,memberId:"other"},{...reply,requestKey:undefined},{...reply,result:{...reply.result,status:"verified"}},{...reply,result:{...reply.result,raw:"secret"}}]){
  fetch.mockResolvedValueOnce(Response.json(bad));
  expect(await (await post()).json()).toEqual({code:"OUTCOME_UNKNOWN"});
 }
});

it("reads automatic FX status through the authenticated platform path",async()=>{
 vi.stubGlobal("fetch",vi.fn().mockResolvedValue(Response.json({state:"CHECKED",checkedAt:"2026-11-12T00:00:00Z",stopRequested:false})));
 const result=await proxyModelRoutePricing(request(undefined,{},"/platform-prices/automatic-fx","GET"),"token","maintainer");
 expect(result.status).toBe(200);
 expect((await result.json()).state).toBe("CHECKED");
});
it("forwards the one-time FX start through the authorized same-origin path",async()=>{
 const fetch=vi.fn().mockResolvedValue(Response.json({state:"STARTED"}));vi.stubGlobal("fetch",fetch);
 const result=await proxyModelRoutePricing(request({}, {},"/platform-prices/automatic-fx/start"),"token","maintainer");
 expect(result.status).toBe(200);expect(fetch).toHaveBeenCalledTimes(1);
 expect(fetch.mock.calls[0][0]).toBe("http://localhost:9000/api/v1/model-route-pricing/platform-prices/automatic-fx/start");
 expect(new Headers(fetch.mock.calls[0][1].headers).get("Authorization")).toBe("Bearer token");
});
it("forwards FX preparation through the authorized platform path",async()=>{
 const fetch=vi.fn().mockResolvedValue(Response.json({state:"PREPARED"}));vi.stubGlobal("fetch",fetch);
 const result=await proxyModelRoutePricing(request({}, {},"/platform-prices/automatic-fx/prepare"),"token","maintainer");
 expect(result.status).toBe(200);expect(fetch).toHaveBeenCalledTimes(1);
 expect(fetch.mock.calls[0][0]).toBe("http://localhost:9000/api/v1/model-route-pricing/platform-prices/automatic-fx/prepare");
});
it("rejects unsafe FX start input and reports a lost response as unknown",async()=>{
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 expect((await proxyModelRoutePricing(request({url:"https://other.test"},{},"/platform-prices/automatic-fx/start"),"token","maintainer")).status).toBe(400);
 expect((await proxyModelRoutePricing(request({},{Origin:"https://other.test"},"/platform-prices/automatic-fx/start"),"token","maintainer")).status).toBe(403);
 expect(fetch).not.toHaveBeenCalled();fetch.mockRejectedValue(new Error("lost response"));
 expect(await (await proxyModelRoutePricing(request({}, {},"/platform-prices/automatic-fx/start"),"token","maintainer")).json()).toEqual({code:"OUTCOME_UNKNOWN"});
});
const base="https://console.test/api/model-route-pricing";
const selection={schemaVersion:1,unitVersion:"ai-micropoint-v1",defaultChannel:"openai-direct",text:{id:"mini",version:"v1"},image:{id:"image",version:"v1"},multimodal:{id:"mini",version:"v1"}};
const input={expectedRevision:"NONE",selection};
function request(body:unknown=input,extra:Record<string,string>={},path="/enterprise/publish",method="POST"){return new Request(base+path,{method,headers:{"Content-Type":"application/json","Origin":"https://console.test","Cookie":"shuomi_effective_organization=org-a","X-Expected-User-ID":"maintainer","X-Expected-Organization-ID":"org-a","Idempotency-Key":"original",...extra},...method==="POST"?{body:JSON.stringify(body)}:{}})}
const receipt=()=>({receipt:{id:"r1",scope:{organizationId:"org-a",capability:"ai.models.enterprise"},parent:"NONE",schemaVersion:1,payload:{bindingId:"",credentialVersion:"",rates:{},sharedModels:selection},digest:"digest",actorId:"maintainer",publishedAt:"2026-11-03T00:00:00Z",key:"original"}});
beforeEach(()=>{vi.stubEnv("LISTINGKIT_PUBLIC_BASE_URL","https://console.test");vi.stubEnv("LISTINGKIT_SERVICE_API_BASE","http://localhost:9000/api/v1")});
afterEach(()=>{vi.unstubAllGlobals();vi.unstubAllEnvs()});

it("binds a dynamic vision quote to the previewed reference without changing legacy requests",async()=>{
 const reference={id:"um-vision-owner",version:"vision-v1-uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1.media-1"};
 const body={...input,selection:{...selection,multimodal:reference},visionQuote:"e".repeat(64)};
 const model={reference,category:"multimodal",source:"enterprise",billingMode:"usage_only",channel:"openai-direct",
  channelName:"企业账号",model:"fixture",sourceVersion:"source-2",ready:true,quote:body.visionQuote};
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const validate=(data:unknown)=>proxyModelRoutePricing(request(data,{},"/enterprise/validate"),"token","maintainer");
 for(const invalid of [{...body,visionQuote:"x".repeat(64)},{...input,visionQuote:body.visionQuote}]){
  expect((await validate(invalid)).status).toBe(400);
 }
 expect(fetch).not.toHaveBeenCalled();
 for(const [option,status] of [[model,200],[{...model,quote:"f".repeat(64)},409],[{...model,reference:{...reference,id:"um-vision-other"}},409],[{...model,ready:false},409]] as const){
  fetch.mockResolvedValueOnce(Response.json({expectedRevision:"NONE",selection:body.selection,preview:{ready:false,models:[option]}}));
  expect((await validate(body)).status).toBe(status);
  expect(JSON.parse(fetch.mock.calls.at(-1)![1].body)).toEqual(body);
 }
});

it("binds a platform account name write and original readback to the exact member, actor, account, version, and operation",async()=>{
 const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",path="/platform-channels/"+connectionId+"/name";
 const input={expectedMemberId:"member",input:{name:"百炼 · 店铺运营",expectedRevision:"7"}};
 const reply={organizationId:"org-a",actorId:"maintainer",memberId:"member",requestKey:"original",result:{
  organizationId:"platform-model-channel-owner",connectionId,template:"platform-bailian-text-setup-v1",name:input.input.name,revision:"8",
 }};
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const proxy=(req:Request)=>proxyModelRoutePricing(req,"token","maintainer");
 const receipt=(member?:string)=>request(undefined,member?{"X-Expected-Member-ID":member}:{},path+"/receipts/original","GET");
 expect((await proxy(request({...input,owner:"other"},{},path))).status).toBe(400);
 expect((await proxy(request({...input,input:{...input.input,apiKey:"irrelevant"}},{},path))).status).toBe(400);
 expect((await proxy(request(input,{origin:"https://foreign.test"},path))).status).toBe(403);
 expect((await proxy(request(input,{"sec-purpose":"prefetch"},path))).status).toBe(403);
 expect((await proxy(receipt())).status).toBe(400);
 expect(fetch).not.toHaveBeenCalled();

 for(const bad of [{...reply,organizationId:"another-org"},{...reply,actorId:"another-user"},{...reply,memberId:"another-member"},
  {...reply,requestKey:"another-key"},{...reply,result:{...reply.result,organizationId:"org-a"}},
  {...reply,result:{...reply.result,connectionId:"uc-12ff6319-fdb7-8c55-9fa6-c7c16c0048d1"}},
  {...reply,result:{...reply.result,revision:"7"}},{...reply,result:{...reply.result,name:"other"}}]){
  fetch.mockResolvedValueOnce(Response.json(bad));
  const invalid=await proxy(request(input,{},path));
  expect(invalid.status).toBe(502);expect(await invalid.json()).toEqual({code:"OUTCOME_UNKNOWN"});
 }
 fetch.mockResolvedValueOnce(Response.json(reply));
 const save=await proxy(request(input,{},path));
 expect(save.status).toBe(200);
 expect(fetch.mock.lastCall?.[1].method).toBe("POST");
 expect(new Headers(fetch.mock.lastCall?.[1].headers).get("Idempotency-Key")).toBe("original");
 fetch.mockResolvedValueOnce(Response.json(reply));
 expect((await proxy(receipt("another-member"))).status).toBe(502);
 fetch.mockResolvedValueOnce(Response.json(reply));
 const original=await proxy(receipt("member"));
 expect(original.status).toBe(200);
 expect(new Headers(fetch.mock.lastCall?.[1].headers).get("X-Expected-Member-ID")).toBe("member");
 expect(fetch.mock.lastCall?.[0]).toMatch(/\/name\/receipts\/original$/);
 expect(fetch.mock.lastCall?.[1].body).toBeUndefined();
});

it("only proxies a confirmed and exact OpenAI platform text verification; reads never send or accept a foreign result",async()=>{
 const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const path="/platform-channels/"+connectionId+"/openai-text-probe";
 const input={model:"isolated-model-openai",modelVersion:"mv-isolated",credentialRevision:"2",
  expectedMemberId:"maintainer-member",offerId:"oaip-offer-a2ff6319-fdb7-8c55-9fa6-c7c16c0048d1"};
 const exact={connectionId,model:input.model,modelVersion:input.modelVersion,credentialRevision:input.credentialRevision};
 const reply={organizationId:"org-a",actorId:"maintainer",memberId:input.expectedMemberId,
  result:{...exact,status:"verified",response:"OK",usage:{input:24,output:2,total:26},checkedAt:"2026-12-16T15:20:00Z"}};
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const proxy=(req:Request)=>proxyModelRoutePricing(req,"token","maintainer");
 const get=(query:string)=>request(undefined,{},path+query,"GET");
 expect((await proxy(get("?model="+input.model+"&model="+input.model))).status).toBe(400);
 expect((await proxy(get("?model="+input.model+"&probe=again"))).status).toBe(400);
 expect((await proxy(request(input,{origin:"https://foreign.test"},path))).status).toBe(403);
 expect((await proxy(request(input,{"sec-purpose":"prefetch"},path))).status).toBe(403);
 expect((await proxy(request({...input,prompt:"not accepted"},{},path))).status).toBe(400);
 expect(fetch).not.toHaveBeenCalled();
 fetch.mockResolvedValueOnce(Response.json({...reply,result:{...reply.result,model:"other-model"}}));
 expect((await proxy(get("?model="+input.model))).status).not.toBe(200);
 fetch.mockResolvedValueOnce(Response.json(reply));
 const read=await proxy(get("?model="+input.model));
 expect(read.status).toBe(200);
 expect(read.headers.get("Cache-Control")).toBe("private, no-store");
 expect(fetch.mock.calls.at(-1)?.[1].method).toBe("GET");
 for(const invalid of [{...reply,memberId:"wrong-member",requestKey:"original"},
  {...reply,requestKey:"original",result:{...reply.result,credentialRevision:"3"}},
  {...reply,requestKey:"original",result:{...reply.result,usage:{input:24,output:2,total:24}}}]){
  fetch.mockResolvedValueOnce(Response.json(invalid));
  expect(await (await proxy(request(input,{},path))).json()).toEqual({code:"OUTCOME_UNKNOWN"});
 }
 fetch.mockResolvedValueOnce(Response.json({...reply,requestKey:"original"}));
 const good=await proxy(request(input,{},path));
 expect(good.status).toBe(200);
 const last=fetch.mock.calls.at(-1);
 expect(last?.[0]).toBe("http://localhost:9000/api/v1/model-route-pricing"+path);
 expect(JSON.parse(last?.[1].body)).toEqual(input);
 expect(new Headers(last?.[1].headers).get("Idempotency-Key")).toBe("original");
});


it("requires an explicit verification action and a matching revision shape before forwarding",async()=>{
 const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const path="/platform-channels/"+connectionId+"/bailian-verification";
 const input={expectedMemberId:"member",credentialRevision:"1"};
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const send=(intent?:object)=>proxyModelRoutePricing(request({...input,intent},{},path),"token","maintainer");
 for(const intent of [undefined,{action:"start",revision:"stale"},{action:"recover"},{action:"continue-capped"},{action:"other",revision:"pending"}]){
  expect((await send(intent)).status).toBe(400);
 }
 expect(fetch).not.toHaveBeenCalled();
 const result={connectionId,status:"checking",verificationRevision:"after-normal",continuation:"capped"};
 const receipt={organizationId:"org-a",actorId:"maintainer",requestKey:"original",result};
 fetch.mockResolvedValueOnce(Response.json(receipt));
 const intent={action:"recover",revision:"pending"};
 expect((await send(intent)).status).toBe(200);
 expect(JSON.parse(fetch.mock.calls[0][1].body)).toEqual({...input,intent});
});

it.each([["short-task","bailian-short-task-verification"],["product-planning","bailian-product-planning-verification"]])(
 "keeps tentative or mismatched %s verification from being confirmed",async(mode,operation)=>{
 const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const path="/platform-channels/"+connectionId+"/"+operation;
 const input={expectedMemberId:"member",credentialRevision:"1",intent:{action:"start"}};
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const prefetch=await proxyModelRoutePricing(request(input,{purpose:"prefetch"},path),"token","maintainer");
 expect(prefetch.status).toBe(403);
 const injection=await proxyModelRoutePricing(request({...input,mode:"medium"},{},path),"token","maintainer");
 expect(injection.status).toBe(400);
 expect(fetch).not.toHaveBeenCalled();

 const receipt={organizationId:"org-a",actorId:"maintainer",requestKey:"original",result:{connectionId,status:"verified"}};
 fetch.mockResolvedValueOnce(Response.json(receipt));
 const uncertain=await proxyModelRoutePricing(request(input,{},path),"token","maintainer");
 expect(await uncertain.json()).toEqual({code:"OUTCOME_UNKNOWN"});

 fetch.mockResolvedValueOnce(Response.json({...receipt,result:{...receipt.result,mode}}));
 const admitted=await proxyModelRoutePricing(request(input,{},path),"token","maintainer");
 expect(admitted.status).toBe(200);
 expect(fetch.mock.calls[1][0]).toBe("http://localhost:9000/api/v1/model-route-pricing"+path);
});

it("binds project selling-point verification to the confirmed stage and price reference",async()=>{
 const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const path="/platform-channels/"+connectionId+"/bailian-selling-points-plan-verification";
 const mode="project-selling-points-plan",verificationReference="ai.models.platform-bailian-verification."+"a".repeat(64);
 const query="?verificationReference="+verificationReference;
 const identity={expectedMemberId:"member",credentialRevision:"1",intent:{action:"start"}};
 const input={...identity,verificationReference};
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const proxy=(req:Request)=>proxyModelRoutePricing(req,"token","maintainer");

 expect((await proxy(request(input,{purpose:"prefetch"},path))).status).toBe(403);
 expect((await proxy(request(identity,{},path))).status).toBe(400);
 expect((await proxy(request(input,{},path+query))).status).toBe(400);
 for(const invalid of [query+"&mode=other",query+"&verificationReference="+verificationReference,"?verificationReference=old"]){
  expect((await proxy(request(undefined,{},path+invalid,"GET"))).status).toBe(400);
 }
 expect(fetch).not.toHaveBeenCalled();

 fetch.mockResolvedValueOnce(new Response("404 page not found",{status:404}));
 expect(await (await proxy(request(undefined,{},path,"GET"))).json()).toEqual({code:"NOT_FOUND"});
 const result={connectionId,mode,verificationReference,status:"unconfirmed"};
 fetch.mockResolvedValueOnce(Response.json({organizationId:"org-a",result}));
 expect((await proxy(request(undefined,{},path+query,"GET"))).status).toBe(200);
 expect(fetch.mock.calls.at(-1)?.[0]).toBe("http://localhost:9000/api/v1/model-route-pricing"+path+query);

 const receipt={organizationId:"org-a",actorId:"maintainer",requestKey:"original",result};
 for(const invalid of [{mode:"project-selling-points-content"},{verificationReference:verificationReference.replace(/a$/,"b")}]){
  fetch.mockResolvedValueOnce(Response.json({...receipt,result:{...result,...invalid}}));
  expect(await (await proxy(request(input,{},path))).json()).toEqual({code:"OUTCOME_UNKNOWN"});
 }
 const verified={...result,status:"verified",evidence:{revision:"verified-plan-fixture",
  probeVersion:"qwen4-max-responses-project-selling-points-plan-v4",schemaSha256:"1".repeat(64)}};
 fetch.mockResolvedValueOnce(Response.json({...receipt,result:verified}));
 expect((await proxy(request(input,{},path))).status).toBe(200);
 expect(JSON.parse(fetch.mock.calls.at(-1)?.[1].body)).toEqual(input);
});

const credentialResult=()=>({receipt:{organizationId:"org-a",actorId:"maintainer",requestKey:"original",connectionId:"shared",expectedRevision:"0",action:"set-key",connection:{organizationId:"org-a",connectionId:"shared",provider:"openai",channel:"openai-direct",region:"global",account:"account",revision:"1",enabled:true,keyPresent:true,models:[]}}});
it("forwards a bounded credential command through the original trusted BFF without echoing its Key",async()=>{
 const fetch=vi.fn().mockResolvedValue(Response.json(credentialResult()));vi.stubGlobal("fetch",fetch);
 const body={action:"set-key",expectedRevision:"0",account:"account",apiKey:"synthetic-only-key"};
 const result=await proxyModelRoutePricing(request(body,{},"/connections/shared/commands"),"token","maintainer");
 expect(result.status).toBe(200);expect(await result.text()).not.toContain(body.apiKey);
 expect(fetch).toHaveBeenCalledTimes(1);expect(JSON.parse(fetch.mock.calls[0][1].body)).toEqual(body);
 expect(new Headers(fetch.mock.calls[0][1].headers).get("Idempotency-Key")).toBe("original");
});
it("rejects credential identity injection and keeps malformed or mismatched post-send replies unknown",async()=>{
 const body={action:"set-key",expectedRevision:"0",account:"account",apiKey:"synthetic-only-key"};
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 for(const input of [{...body,writerDatabase:{}},{...body,organizationId:"org-b"},{...body,baseURL:"https://other.test"}])expect((await proxyModelRoutePricing(request(input,{},"/connections/shared/commands"),"token","maintainer")).status).toBe(400);
 expect(fetch).not.toHaveBeenCalled();
 for(const change of [(r:ReturnType<typeof credentialResult>)=>{r.receipt.actorId="other"},(r:ReturnType<typeof credentialResult>)=>{r.receipt.connectionId="other"},(r:ReturnType<typeof credentialResult>)=>{r.receipt.connection.account="different"}]){
  const value=credentialResult();change(value);fetch.mockResolvedValue(Response.json(value));
  expect(await(await proxyModelRoutePricing(request(body,{},"/connections/shared/commands"),"token","maintainer")).json()).toEqual({code:"OUTCOME_UNKNOWN"});
 }
 fetch.mockResolvedValue(Response.json({...credentialResult(),apiKey:body.apiKey}));
 expect(await(await proxyModelRoutePricing(request(body,{},"/connections/shared/commands"),"token","maintainer")).json()).toEqual({code:"OUTCOME_UNKNOWN"});
});
it("reads an original credential receipt without retransmitting a secret and binds its target",async()=>{
 const fetch=vi.fn().mockResolvedValue(Response.json(credentialResult()));vi.stubGlobal("fetch",fetch);
 const response=await proxyModelRoutePricing(request(undefined,{},"/connections/shared/receipts/original","GET"),"token","maintainer");
 expect(response.status).toBe(200);expect(fetch.mock.calls[0][1].body).toBeUndefined();
 const value=credentialResult();value.receipt.connection.organizationId="org-b";fetch.mockResolvedValue(Response.json(value));
 expect((await proxyModelRoutePricing(request(undefined,{},"/connections/shared/receipts/original","GET"),"token","maintainer")).status).toBe(502);
});

it.each(["publish","history","validate","options","commands","receipts"])("keeps original receipt reads independent of the valid connection identifier %s",async id=>{
 const value=credentialResult();value.receipt.connectionId=id;value.receipt.connection.connectionId=id;
 const fetch=vi.fn().mockResolvedValue(Response.json(value));vi.stubGlobal("fetch",fetch);
 const response=await proxyModelRoutePricing(request(undefined,{},"/connections/"+id+"/receipts/original","GET"),"token","maintainer");
 expect(response.status).toBe(200);expect(await response.json()).toEqual(value);
 expect(fetch).toHaveBeenCalledTimes(1);expect(fetch.mock.calls[0][1].method).toBe("GET");expect(fetch.mock.calls[0][1].body).toBeUndefined();
});
it("retires both independent point tariffs and every old per-purpose write URL",async()=>{const fetch=vi.fn();vi.stubGlobal("fetch",fetch);for(const body of [{...input,pointsPerImage:"10"},{...input,inputPoints:"2"},{...input,selection:{...selection,price:{rate:1}}}])expect((await proxyModelRoutePricing(request(body),"token","maintainer")).status).toBe(400);expect((await proxyModelRoutePricing(request(input,{},"/image/imageagent.generation/publish"),"token","maintainer")).status).toBe(400);expect(fetch).not.toHaveBeenCalled()});
it("rejects changed user, organization, cross-origin and duplicate JSON before forwarding",async()=>{const fetch=vi.fn();vi.stubGlobal("fetch",fetch);for(const extra of [{"X-Expected-User-ID":"other"},{"X-Expected-Organization-ID":"other"}] as Record<string,string>[])expect((await proxyModelRoutePricing(request(input,extra),"token","maintainer")).status).toBe(409);expect((await proxyModelRoutePricing(request(input,{Origin:"https://other.test"}),"token","maintainer")).status).toBe(403);const duplicate=new Request(request(),{body:JSON.stringify(input).replace('"expectedRevision":"NONE"','"expectedRevision":"NONE","expectedRevision":"NONE"')});expect((await proxyModelRoutePricing(duplicate,"token","maintainer")).status).toBe(400);expect(fetch).not.toHaveBeenCalled()});
it("forwards the complete enterprise selection with its original key and verified organization",async()=>{const fetch=vi.fn().mockResolvedValue(Response.json(receipt()));vi.stubGlobal("fetch",fetch);const result=await proxyModelRoutePricing(request(),"token","maintainer");expect(result.status).toBe(200);expect(fetch.mock.calls[0][0]).toBe("http://localhost:9000/api/v1/model-route-pricing/enterprise/publish");const headers=new Headers(fetch.mock.calls[0][1].headers);expect(headers.get("Authorization")).toBe("Bearer token");expect(headers.get("Idempotency-Key")).toBe("original");expect(headers.get("X-Requested-Organization-ID")).toBe("org-a");expect(JSON.parse(fetch.mock.calls[0][1].body)).toEqual(input)});
it("does not confirm a receipt for another organization, actor, key, parent or model choice",async()=>{for(const change of [r=>{r.receipt.scope.organizationId="other"},r=>{r.receipt.actorId="other"},r=>{r.receipt.key="other"},r=>{r.receipt.parent="other"},r=>{r.receipt.payload.sharedModels={...selection,image:{id:"different",version:"v1"}}}] as ((r:ReturnType<typeof receipt>)=>void)[]){const value=receipt();change(value);vi.stubGlobal("fetch",vi.fn().mockResolvedValue(Response.json(value)));const response=await proxyModelRoutePricing(request(),"token","maintainer");expect(await response.json()).toEqual({code:"OUTCOME_UNKNOWN"})}});
it("keeps dispatch failures uncertain and preserves a definite pre-dispatch rejection",async()=>{vi.stubGlobal("fetch",vi.fn().mockRejectedValue(new Error("ack lost")));expect(await(await proxyModelRoutePricing(request(),"token","maintainer")).json()).toEqual({code:"OUTCOME_UNKNOWN"});vi.stubGlobal("fetch",vi.fn().mockResolvedValue(Response.json({code:"NEEDS_CONFIGURATION"},{status:409})));expect((await proxyModelRoutePricing(request(),"token","maintainer")).status).toBe(409)});
it.each([[401,"AUTHENTICATION_REQUIRED"],[403,"PERMISSION_DENIED"],[403,"ORGANIZATION_ACCESS_REVOKED"],[409,"ORGANIZATION_SELECTION_REQUIRED"]] as const)("preserves a proved initial middleware rejection %s/%s without leaking metadata",async(status,code)=>{vi.stubGlobal("fetch",vi.fn().mockResolvedValue(Response.json({code,message:"private diagnostic",requestId:"private-request",fieldErrors:[]},{status})));const response=await proxyModelRoutePricing(request(),"token","maintainer");expect(response.status).toBe(status);expect(await response.json()).toEqual({code})});
it("keeps mismatched or malformed denials and every server failure uncertain",async()=>{for(const[status,payload]of [[401,{code:"PERMISSION_DENIED",message:"mismatch",requestId:"r",fieldErrors:[]}],[403,{code:"PERMISSION_DENIED",message:"missing fields"}],[403,{code:"ARBITRARY_REJECTION"}],[503,{code:"PERMISSION_DENIED",message:"wrong status",requestId:"r",fieldErrors:[]}]] as const){vi.stubGlobal("fetch",vi.fn().mockResolvedValue(Response.json(payload,{status})));expect(await(await proxyModelRoutePricing(request(),"token","maintainer")).json()).toEqual({code:"OUTCOME_UNKNOWN"})}});
it("rejects mixed-unit selections without querying the backend",async()=>{const fetch=vi.fn();vi.stubGlobal("fetch",fetch);expect((await proxyModelRoutePricing(request({...input,selection:{...selection,unitVersion:"whole-point"}}),"token","maintainer")).status).toBe(400);expect(fetch).not.toHaveBeenCalled()});

it("verifies official price receipts after exact timestamp normalization without losing fractions",async()=>{
 const price={id:"mini",region:"global",serviceType:"standard-sync",provider:"openai",channel:"openai-direct",model:"synthetic-mini",currency:"CNY",usageVersion:"openai-text-v1",rates:{inputText:1,cachedInputText:0,inputImage:0,cachedInputImage:0,outputText:1,outputImage:0,outputImagePerItem:0},sourceUrl:"https://developers.openai.com/api/docs/pricing",verifiedAt:"2026-11-03T08:00:00.000+08:00",effectiveFrom:"2026-11-03T08:00:00.123456789+08:00",effectiveUntil:"2026-11-04T08:00:00+08:00"};
 const body={expectedRevision:"NONE",prices:[price],fx:[]};const value=receipt();const stored={...price,version:"price-version",verifiedAt:"2026-11-03T00:00:00Z",effectiveFrom:"2026-11-03T00:00:00.123456789Z",effectiveUntil:"2026-11-04T00:00:00Z",rates:{...price.rates,outputImagePerItem:undefined}};
 const result={receipt:{...value.receipt,scope:{organizationId:"platform-ai-models",capability:"ai.models.official-prices"},payload:{bindingId:"",credentialVersion:"",rates:{},platformPrices:{schemaVersion:1,unitVersion:"ai-micropoint-v1",prices:[stored],fx:[]}}}};
 vi.stubGlobal("fetch",vi.fn().mockResolvedValue(Response.json(result)));expect((await proxyModelRoutePricing(request(body,{},"/platform-prices/publish"),"token","maintainer")).status).toBe(200);
 result.receipt.payload.platformPrices.prices[0].rates.outputText=2;vi.stubGlobal("fetch",vi.fn().mockResolvedValue(Response.json(result)));expect(await(await proxyModelRoutePricing(request(body,{},"/platform-prices/publish"),"token","maintainer")).json()).toEqual({code:"OUTCOME_UNKNOWN"});
});
it("rejects price timestamps beyond persisted nanosecond precision before forwarding",async()=>{const price={id:"mini",region:"global",serviceType:"standard-sync",provider:"openai",channel:"openai-direct",model:"synthetic-mini",currency:"CNY",usageVersion:"openai-text-v1",rates:{inputText:1,cachedInputText:0,inputImage:0,cachedInputImage:0,outputText:1,outputImage:0},sourceUrl:"https://developers.openai.com/api/docs/pricing",verifiedAt:"2026-11-03T00:00:00Z",effectiveFrom:"2026-11-03T00:00:00Z",effectiveUntil:"2026-11-04T00:00:00Z"};for(const field of ["verifiedAt","effectiveFrom","effectiveUntil"]){const fetch=vi.fn();vi.stubGlobal("fetch",fetch);const input={expectedRevision:"NONE",prices:[{...price,[field]:"2026-11-03T00:00:00.1234567891Z"}],fx:[]};expect((await proxyModelRoutePricing(request(input,{},"/platform-prices/publish"),"token","maintainer")).status).toBe(400);expect(fetch).not.toHaveBeenCalled()}});

const queryPath="/connections/shared/model-query";
const queryInput={expectedMemberId:"member-a",expectedRevision:"2",reference:{id:"mini",version:"v1"}};
const queryResult={organizationId:"org-a",actorId:"maintainer",memberId:"member-a",connectionId:"shared",expectedRevision:"2",reference:queryInput.reference,result:{model:"gpt-5.4-mini-2026-03-17",status:"found",checkedAt:"2026-11-17T00:00:00Z"}};
it("forwards only an explicit same-origin model query and rejects forged inputs and stale replies",async()=>{
 const fetch=vi.fn().mockResolvedValue(Response.json(queryResult));vi.stubGlobal("fetch",fetch);
 for(const method of ["GET","HEAD"])expect((await proxyModelRoutePricing(request(undefined,{},queryPath,method),"token","maintainer")).status).toBe(400);
 expect((await proxyModelRoutePricing(request(queryInput,{Origin:"https://other.test"},queryPath),"token","maintainer")).status).toBe(403);
 expect((await proxyModelRoutePricing(request(queryInput,{"sec-fetch-site":"cross-site"},queryPath),"token","maintainer")).status).toBe(403);
 expect((await proxyModelRoutePricing(request(queryInput,{purpose:"prefetch"},queryPath),"token","maintainer")).status).toBe(403);
 expect((await proxyModelRoutePricing(request({...queryInput,project:"other"},{},queryPath),"token","maintainer")).status).toBe(400);
 expect(fetch).not.toHaveBeenCalled();
 const response=await proxyModelRoutePricing(request(queryInput,{"OpenAI-Project":"forged"},queryPath),"token","maintainer");
 expect(response.status).toBe(200);
 expect(response.headers.get("Cache-Control")).toContain("no-store");
 expect(fetch).toHaveBeenCalledTimes(1);
 const [upstream,init]=fetch.mock.calls[0];
 expect(upstream).toBe("http://localhost:9000/api/v1/model-route-pricing"+queryPath);
 expect(new Headers(init.headers).has("OpenAI-Project")).toBe(false);
 expect(JSON.parse(init.body)).toEqual(queryInput);
 for(const change of [{memberId:"other"},{expectedRevision:"3"},{result:{...queryResult.result,body:"unsafe vendor response"}}]){
  fetch.mockResolvedValue(Response.json({...queryResult,...change}));
  const stale=await proxyModelRoutePricing(request(queryInput,{},queryPath),"token","maintainer");
  expect(stale.status).toBe(502);expect(await stale.json()).toEqual({code:"UNAVAILABLE"});
 }
});

it("forwards only an explicit same-origin public search and binds its reply to the original request", async () => {
 const conversationId="00000000-0000-4000-8000-000000000003", key="00000000-0000-4000-8000-000000000004";
 const path="/search/chat/"+conversationId;
 const input={query:"public policy",preview:"a".repeat(64),expectedMemberId:"member"};
 const fetch=vi.fn();
 vi.stubGlobal("fetch",fetch);
 expect((await proxyModelRoutePricing(request(input,{origin:"https://other.test"},path),"token","maintainer")).status).toBe(403);
 expect((await proxyModelRoutePricing(request(input,{"Sec-Purpose":"prefetch"},path),"token","maintainer")).status).toBe(403);
 expect((await proxyModelRoutePricing(request({...input,history:["private"]},{},path),"token","maintainer")).status).toBe(400);
 expect(fetch).not.toHaveBeenCalled();
 const receipt={key,query:input.query,source:"platform",status:"complete",startedAt:"2026-11-19T00:00:00Z",usage:1};
 const envelope={organizationId:"org-a",actorId:"maintainer",memberId:"member",conversationId};
 const response={...envelope,result:{receipt,results:[{title:"Rule",url:"https://example.org/rule",snippet:"snippet"}]}};
 fetch.mockResolvedValueOnce(Response.json(response));
 const result=await proxyModelRoutePricing(request(input,{"Idempotency-Key":key},path),"token","maintainer");
 expect(result.status).toBe(200);
 expect(result.headers.get("Cache-Control")).toContain("no-store");
 expect(fetch.mock.calls[0][0]).toBe("http://localhost:9000/api/v1/workbench/chat/conversations/"+conversationId+"/public-search");
 fetch.mockResolvedValueOnce(Response.json({...response,organizationId:"org-b"}));
 expect(await (await proxyModelRoutePricing(request(input,{"Idempotency-Key":key},path),"token","maintainer")).json()).toEqual({code:"OUTCOME_UNKNOWN"});
 fetch.mockResolvedValueOnce(Response.json({...envelope,result:receipt}));
 const read=await proxyModelRoutePricing(request(undefined,{},path+"/"+key,"GET"),"token","maintainer");
 expect(read.status).toBe(200);
 expect(fetch.mock.calls[2][1].body).toBeUndefined();
 expect(await read.text()).not.toContain("snippet");
});

it("negotiates the follow-up generation quote only for opted-in content requests",async()=>{
 const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const path="/platform-channels/"+connectionId+"/bailian-selling-points-content-verification";
 const header="X-Project-Selling-Points-Verification-Version";
 const verificationReference="ai.models.platform-bailian-verification."+"b".repeat(64);
 const previousReference="ai.models.platform-bailian-verification."+"a".repeat(64);
 const current={connectionId,mode:"project-selling-points-content",verificationReference,status:"not-started",
  quote:{priceId:"price",priceVersion:"version",maximumOutputTokens:96,maximumReferenceCostMicros:18240}};
 const followUp={...current,quote:{...current.quote,verificationVersion:2},
  previousAttempt:{verificationReference:previousReference,status:"unconfirmed"}};
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const proxy=(req:Request)=>proxyModelRoutePricing(req,"token","maintainer");

 for(const invalid of ["","1","2, 2"]){
  expect((await proxy(request(undefined,{[header]:invalid},path,"GET"))).status).toBe(400);
 }
 expect((await proxy(request(undefined,{[header]:"2"},path.replace("content","plan"),"GET"))).status).toBe(400);
 expect(fetch).not.toHaveBeenCalled();

 fetch.mockResolvedValueOnce(Response.json({organizationId:"org-a",result:followUp}));
 expect((await proxy(request(undefined,{},path,"GET"))).status).toBe(502);
 expect(new Headers(fetch.mock.calls.at(-1)?.[1].headers).has(header)).toBe(false);
 fetch.mockResolvedValueOnce(Response.json({organizationId:"org-a",result:followUp}));
 const newer=await proxy(request(undefined,{[header]:"2"},path,"GET"));
 expect(newer.status).toBe(200);
 expect((await newer.json()).result).toEqual(followUp);
 expect(new Headers(fetch.mock.calls.at(-1)?.[1].headers).get(header)).toBe("2");

 fetch.mockResolvedValueOnce(Response.json({organizationId:"org-a",result:current}));
 const older=await proxy(request(undefined,{[header]:"2"},path,"GET"));
 expect(older.status).toBe(200);
 expect((await older.json()).result.quote.verificationVersion).toBeUndefined();

 const body={expectedMemberId:"member",credentialRevision:"1",intent:{action:"start"},verificationReference};
 const result={...followUp,status:"verified",evidence:{revision:"receipt-v2",
  probeVersion:"qwen4-max-responses-project-selling-points-content-v2",schemaSha256:"1".repeat(64)}};
 fetch.mockResolvedValueOnce(Response.json({organizationId:"org-a",actorId:"maintainer",requestKey:"original",result}));
 const confirmed=await proxy(request(body,{[header]:"2"},path));
 expect(confirmed.status).toBe(200);
 expect((await confirmed.json()).result).toEqual(result);
 expect(new Headers(fetch.mock.calls.at(-1)?.[1].headers).get(header)).toBe("2");
});

it("requires an explicit reset and validates the returned image purpose",async()=>{
 const path="/enterprise/image-purpose-choices/select";
 const purpose="product.image.planning";
 const command={purpose,expectedRevision:"r1",reference:null,clear:true,expectedMemberId:"member"};
 const receipt={organizationId:"org-a",actorId:"maintainer",requestKey:"original",revision:"r2",purpose,reference:null};
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 expect((await proxyModelRoutePricing(request({...command,clear:undefined},{},path),"token","maintainer")).status).toBe(400);
 expect(fetch).not.toHaveBeenCalled();
 fetch.mockResolvedValueOnce(Response.json({...receipt,purpose:"product.image.single-fill"}));
 expect(await (await proxyModelRoutePricing(request(command,{},path),"token","maintainer")).json()).toEqual({code:"OUTCOME_UNKNOWN"});
 fetch.mockResolvedValueOnce(Response.json(receipt));
 expect((await proxyModelRoutePricing(request(command,{},path),"token","maintainer")).status).toBe(200);
});

const purposeApproval = {
 enabled: true, organizationId: "org-a", operation: "aiworkbench_store_route", capability: "decision",
 model: "decision-model", region: "cn-beijing", adapter: "bailian-systemone", usageVersion: "bailian-systemone-input-v1",
 connectionId: "uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1", credentialVersion: "channel-credential-v1:"+"a".repeat(64),
 endpointDigest: "b".repeat(64), account: "beijing-payer", priceId: "beijing-systemone", priceVersion: "published-price-v1",
 validUntil: "2027-01-01T00:00:00Z",
};
const purposePath = "/platform-store-route-choice";
const purposeVersion = "c".repeat(64);

it("forwards the original authenticated purpose approval, then verifies the original receipt key", async () => {
 const fetch = vi.fn();
 vi.stubGlobal("fetch", fetch);
 const input = {expectedRevision:"NONE",expectedMemberId:"member",expectedTargetVersion:purposeVersion,enabled:true};
 fetch.mockResolvedValueOnce(Response.json({organizationId:"org-a",revision:"NONE",result:{enabled:false,validUntil:"0001-01-01T00:00:00Z"},
  target:{version:purposeVersion,approval:purposeApproval}}));
 const current = await proxyModelRoutePricing(request(undefined,{},purposePath,"GET"),"token","maintainer");
 expect(current.status).toBe(200);
 expect((await current.json()).target.approval.organizationId).toBe("org-a");

 const response = {organizationId:"org-a",actorId:"maintainer",requestKey:"original",revision:"approval-v1",targetVersion:purposeVersion,result:purposeApproval};
 fetch.mockResolvedValueOnce(Response.json({...response,targetVersion:"d".repeat(64)}));
 const mismatched = await proxyModelRoutePricing(request(input,{},purposePath+"/publish"),"token","maintainer");
 expect(await mismatched.json()).toEqual({code:"OUTCOME_UNKNOWN"});

 fetch.mockResolvedValueOnce(Response.json(response));
 const published = await proxyModelRoutePricing(request(input,{},purposePath+"/publish"),"token","maintainer");
 expect(published.status).toBe(200);
 expect(fetch.mock.calls[2][0]).toBe("http://localhost:9000/api/v1/model-route-pricing"+purposePath+"/publish");
 expect(new Headers(fetch.mock.calls[2][1].headers).get("Authorization")).toBe("Bearer token");
 expect(new Headers(fetch.mock.calls[2][1].headers).get("Idempotency-Key")).toBe("original");
 expect(JSON.parse(fetch.mock.calls[2][1].body)).toEqual(input);

 fetch.mockResolvedValueOnce(Response.json({...response,actorId:"wrong-actor"}));
 expect((await proxyModelRoutePricing(request(undefined,{},purposePath+"/receipts/original","GET"),"token","maintainer")).status).toBe(502);
 fetch.mockResolvedValueOnce(Response.json(response));
 const receipt = await proxyModelRoutePricing(request(undefined,{},purposePath+"/receipts/original","GET"),"token","maintainer");
 expect(await receipt.json()).toEqual(response);
});

it("rejects untrusted purpose approval writes before they reach the native owner", async () => {
 const fetch = vi.fn();
 vi.stubGlobal("fetch", fetch);
 const post = purposePath+"/publish";
 const input = {expectedRevision:"NONE",expectedMemberId:"member",expectedTargetVersion:purposeVersion,enabled:true};
 expect((await proxyModelRoutePricing(request(input,{Origin:"https://other.test"},post),"token","maintainer")).status).toBe(403);
 expect((await proxyModelRoutePricing(request(input,{purpose:"prefetch"},post),"token","maintainer")).status).toBe(403);
 expect((await proxyModelRoutePricing(request({...input,organizationId:"other-org"},{},post),"token","maintainer")).status).toBe(400);
 expect((await proxyModelRoutePricing(request({...input,expectedTargetVersion:undefined},{},post),"token","maintainer")).status).toBe(400);
 expect((await proxyModelRoutePricing(request({...input,enabled:false},{},post),"token","maintainer")).status).toBe(400);
 expect(fetch).not.toHaveBeenCalled();
});

it("withdraws only the confirmed approval and reads the original withdrawal receipt", async () => {
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const post=purposePath+"/publish";
 const input={expectedRevision:"approval-v1",expectedMemberId:"member",enabled:false};
 const response={organizationId:"org-a",actorId:"maintainer",requestKey:"original",revision:"withdrawal-v1",
  parentRevision:input.expectedRevision,result:{enabled:false,validUntil:"0001-01-01T00:00:00Z"}};
 const proxy=(req:Request)=>proxyModelRoutePricing(req,"token","maintainer");
 expect((await proxy(request(input,{Origin:"https://other.test"},post))).status).toBe(403);
 expect((await proxy(request(input,{purpose:"prefetch"},post))).status).toBe(403);
 expect((await proxy(request({...input,expectedRevision:"NONE"},{},post))).status).toBe(400);
 expect((await proxy(request({...input,expectedTargetVersion:purposeVersion},{},post))).status).toBe(400);
 expect(fetch).not.toHaveBeenCalled();
 fetch.mockResolvedValueOnce(Response.json({...response,parentRevision:"another-approval"}));
 expect(await (await proxy(request(input,{},post))).json()).toEqual({code:"OUTCOME_UNKNOWN"});
 fetch.mockResolvedValueOnce(Response.json({organizationId:response.organizationId,actorId:response.actorId,
  requestKey:response.requestKey,revision:"approval-v2",targetVersion:purposeVersion,result:purposeApproval}));
 expect(await (await proxy(request(input,{},post))).json()).toEqual({code:"OUTCOME_UNKNOWN"});
 fetch.mockResolvedValueOnce(Response.json(response));
 expect((await proxy(request(input,{},post))).status).toBe(200);
 expect(JSON.parse(fetch.mock.calls[2][1].body)).toEqual(input);
 expect(new Headers(fetch.mock.calls[2][1].headers).get("Idempotency-Key")).toBe("original");
 fetch.mockResolvedValueOnce(Response.json(response));
 expect(await (await proxy(request(undefined,{},purposePath+"/receipts/original","GET"))).json()).toEqual(response);
});

it("projects and binds acquisition title approval receipts without exposing credentials or payment policy", async () => {
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const path="/platform-acquisition-title",version="a".repeat(64);
 const nativeApproval={
  enabled:true,organizationId:"approved-enterprise",operation:"product.content.decision",contextKind:"acquisition",
  targetLanguage:"en-US",titleOnly:true,validUntil:"2027-01-01T00:00:00Z",
  profile:{ProviderID:"bailian",ModelID:"qwen4-max",AdapterPolicyVersion:"bailian-responses-native-title-v1",
   CredentialVersion:"unused-credential",EndpointIdentityDigest:"unused-endpoint",OfficialTariff:{priceVersion:"title-price"}},
  sendPolicy:{account:"unused-payer"},
 };
 const summary={enabled:true,organizationId:nativeApproval.organizationId,validUntil:nativeApproval.validUntil,priceVersion:"title-price"};
 const inactive={enabled:false,organizationId:""};
 const confirmed={expectedRevision:"NONE",expectedMemberId:"member",enabled:true,expectedTargetVersion:version};
 const origin={organizationId:"org-a",actorId:"maintainer",requestKey:"original",revision:"title-revision"};
 const receipt={...origin,targetVersion:version,result:nativeApproval};
 const proxy=(req:Request)=>proxyModelRoutePricing(req,"token","maintainer");

 fetch.mockResolvedValueOnce(Response.json({organizationId:"org-a",revision:"NONE",
  result:{...inactive,profile:{},sendPolicy:{}},target:{version,approval:nativeApproval}}));
 expect(await (await proxy(request(undefined,{},path,"GET"))).json()).toEqual({
  organizationId:"org-a",revision:"NONE",result:inactive,target:{version,approval:summary},
 });
 expect((await proxy(request(confirmed,{Origin:"https://other.test"},path+"/publish"))).status).toBe(403);
 expect((await proxy(request(confirmed,{purpose:"prefetch"},path+"/publish"))).status).toBe(403);
 expect((await proxy(request({...confirmed,profile:nativeApproval}, {},path+"/publish"))).status).toBe(400);
 expect(fetch).toHaveBeenCalledTimes(1);

 fetch.mockResolvedValueOnce(Response.json({code:"NEEDS_CONFIGURATION"},{status:409}));
 const refused=await proxy(request(confirmed,{},path+"/publish"));
 expect(refused.status).toBe(409);
 expect(await refused.json()).toEqual({code:"NEEDS_CONFIGURATION"});
 fetch.mockResolvedValueOnce(Response.json({...receipt,targetVersion:"b".repeat(64)}));
 expect(await (await proxy(request(confirmed,{},path+"/publish"))).json()).toEqual({code:"OUTCOME_UNKNOWN"});
 fetch.mockResolvedValueOnce(Response.json(receipt));
 expect(await (await proxy(request(confirmed,{},path+"/publish"))).json()).toEqual({...receipt,result:summary});

 fetch.mockResolvedValueOnce(Response.json({...receipt,actorId:"another-actor"}));
 expect((await proxy(request(undefined,{},path+"/receipts/original","GET"))).status).toBe(502);
 fetch.mockResolvedValueOnce(Response.json({...receipt,requestKey:"another-key"}));
 expect((await proxy(request(undefined,{},path+"/receipts/original","GET"))).status).toBe(502);
 fetch.mockResolvedValueOnce(Response.json({...receipt,organizationId:"other-org"}));
 expect((await proxy(request(undefined,{},path+"/receipts/original","GET"))).status).toBe(502);
 fetch.mockResolvedValueOnce(Response.json(receipt));
 expect(await (await proxy(request(undefined,{},path+"/receipts/original","GET"))).json()).toEqual({...receipt,result:summary});

 const withdrawal={expectedRevision:"title-revision",expectedMemberId:"member",enabled:false};
 const withdrawn={...origin,revision:"title-withdrawn",parentRevision:"title-revision",result:{enabled:false,organizationId:"approved-enterprise"}};
 fetch.mockResolvedValueOnce(Response.json({...withdrawn,parentRevision:"different-title"}));
 expect(await (await proxy(request(withdrawal,{},path+"/publish"))).json()).toEqual({code:"OUTCOME_UNKNOWN"});
 fetch.mockResolvedValueOnce(Response.json(withdrawn));
 expect(await (await proxy(request(withdrawal,{},path+"/publish"))).json()).toEqual(withdrawn);
});

it("reads unified title selections and validates the separate settings state only for the title row",async()=>{
 const reference={id:"model",version:"v1"},option={reference,category:"text",channel:"openai-direct",model:"title",ready:true,quote:"offer"};
 const separateTitleSettings={optimization:{specified:true,current:option},generation:{specified:false}};
 const purpose="product.title",row={purpose,category:"text",specified:true,separateTitleSettings};
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const read=(path:string,reply:unknown)=>{
  fetch.mockResolvedValueOnce(Response.json(reply));
  return proxyModelRoutePricing(request(undefined,{},path,"GET"),"token","maintainer");
 };
 const view=(rows:object[],options:object[]=[])=>({organizationId:"org-a",view:{revision:"r1",rows,options}});
 const path="/enterprise/model-purposes";
 expect((await read(path,view([row]))).status).toBe(200);
 expect((await read(path+"/options/"+purpose,view([{...row,default:option}],[option]))).status).toBe(200);
 for(const invalid of [{...row,purpose:"product.content.title"},{...row,current:option},{...row,specified:false},
  {...row,separateTitleSettings:{...separateTitleSettings,generation:{specified:true}}},
  {...row,separateTitleSettings:{...separateTitleSettings,optimization:{specified:false}}},
  {...row,separateTitleSettings:undefined},{...row,category:"multimodal",specified:false,separateTitleSettings:undefined}]){
  expect((await read(path,view([invalid]))).ok).toBe(false);
 }
 expect((await read(path,view([row,{purpose:"product_agent_decision",category:"text",specified:false}]))).ok).toBe(false);
 const saved=receipt().receipt;
 const revision={...saved,payload:{...saved.payload,modelPurposeCommand:purpose,sharedModels:{...selection,modelPurposes:{[purpose]:{reference,model:"title"}}}}};
 expect((await read("/enterprise",{status:"READY",revision,preview:null})).status).toBe(200);
});

it("projects an actual purpose-only capacity choice without exposing it as an ordinary text option",async()=>{
 const base="/enterprise/model-purposes",purpose="commerce.goal.decision";
 const option={reference:{id:"um-commerce-configured",version:"commerce-v1-uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1.v1"},category:"text",channel:"openai-direct",model:"qualified-snapshot",ready:true,source:"enterprise",billingMode:"usage_only",configurationOnly:true,quote:"offer"};
 const view=(p:string,choices:boolean)=>({organizationId:"org-a",view:{revision:"r1",rows:[{purpose:p,category:"text",specified:true,current:{...option,quote:undefined}}],options:choices?[option]:[]}});
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const read=async(target:string,reply:unknown)=>{fetch.mockResolvedValueOnce(Response.json(reply));return proxyModelRoutePricing(request(undefined,{},target,"GET"),"token","maintainer")};
 const options=await read(base+"/options/"+purpose,view(purpose,true));
 expect(options.status).toBe(200);expect((await options.json()).view.options).toEqual([option]);
 expect((await read(base,view(purpose,false))).status).toBe(200);
 expect((await read(base+"/options/product.content.default",view("product.content.default",true))).ok).toBe(false);
 expect((await read(base,{...view(purpose,false),organizationId:"org-b"})).ok).toBe(false);
});

it("allows verification of a prior combined receipt but never requests combined choices",async()=>{
 const path="/enterprise/model-purposes",purpose="product.content.combined";
 const receipt={organizationId:"org-a",actorId:"maintainer",requestKey:"original",revision:"r2",purpose,reference:null};
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const get=(suffix:string)=>proxyModelRoutePricing(request(undefined,{},path+suffix,"GET"),"token","maintainer");
 expect((await get("/options/"+purpose)).ok).toBe(false);
 expect(fetch).not.toHaveBeenCalled();
 fetch.mockResolvedValueOnce(Response.json(receipt));
 expect(await (await get("/receipts/original")).json()).toEqual(receipt);
});

it.each(["product.content.default","product.title","commerce.goal.decision"])("binds a %s model choice receipt to its purpose and reference",async purpose=>{
 const path="/enterprise/model-purposes/select";
 const reference={id:"model",version:"v1"};
 const input={expectedMemberId:"member",expectedRevision:"r1",purpose,reference,quote:"quote"};
 const receipt={organizationId:"org-a",actorId:"maintainer",requestKey:"original",revision:"r2",purpose,reference};
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const submit=(body:unknown)=>proxyModelRoutePricing(request(body,{},path),"token","maintainer");
 for(const bad of [{...input,purpose:"product.content.combined"},{...input,purpose:"product.content.decision"},{...input,quote:undefined},{...input,reference:null}])
  expect((await submit(bad)).status).toBe(400);
 expect(fetch).not.toHaveBeenCalled();
 for(const mismatch of [{purpose:"product.content.title"},{reference:null},{organizationId:"org-b"},{actorId:"another"}]){
  fetch.mockResolvedValueOnce(Response.json({...receipt,...mismatch}));
  expect(await (await submit(input)).json()).toEqual({code:"OUTCOME_UNKNOWN"});
 }
 fetch.mockResolvedValueOnce(Response.json(receipt));
 expect((await submit(input)).status).toBe(200);
});

it.each(["platform-channels","managed-channels"])("reads %s text catalogs and public rates for only the requested account revision",async family=>{
 const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",path="/"+family+"/"+connectionId+"/text-directory";
 const input={expectedMemberId:"member",expectedRevision:"3"};
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const read=(extra={},headers={},target=path)=>proxyModelRoutePricing(request({...input,...extra},headers,target),"token","maintainer");
 expect((await read({apiKey:"no"})).status).toBe(400);
 expect((await read({},{Origin:"https://untrusted.test"})).status).toBe(403);
 expect((await read({},{purpose:"prefetch"})).status).toBe(403);
 expect((await read({},{},path.replace(family,"connections"))).status).toBe(400);
 expect(fetch).not.toHaveBeenCalled();
 const rate={currency:"USD",inputText:30000,outputText:450000,cachedInputText:12500};
 const model={model:"factory/Text-2",rate};
 const reply={organizationId:"org-a",actorId:"maintainer",memberId:"member",connectionId,expectedRevision:"3",
  result:{status:"partial",public:true,truncated:true,models:[model,{model:"future-test"}],checkedAt:new Date().toISOString()}};
 for(const bad of [{...reply,expectedRevision:"4"},{...reply,memberId:"other"},{...reply,actorId:"other"},{...reply,organizationId:"other"},
  {...reply,connectionId:"uc-12ff6319-fdb7-8c55-9fa6-c7c16c0048d1"},
  ...[[model,model],[{model:"<unsafe>"}],[{...model,rate:{...rate,secret:"no"}}],[{...model,rate:{...rate,outputText:-1}}],
    Array.from({length:4097},(_,i)=>({model:"model-"+i}))].map(models=>({...reply,result:{...reply.result,models}}))]){
  fetch.mockResolvedValueOnce(Response.json(bad));expect((await read()).ok).toBe(false);
 }
 fetch.mockResolvedValueOnce(Response.json(reply));const accepted=await read();
 expect(await accepted.json()).toEqual(reply);
 expect(accepted.headers.get("Cache-Control")).toContain("no-store");
 expect(new Headers(fetch.mock.calls.at(-1)![1].headers).has("Idempotency-Key")).toBe(false);
 const paged={...reply,result:{...reply.result,page:1,hasMore:true}};
 const models=Array.from({length:4096},(_,i)=>({model:"model-"+i+"a".repeat(110),rate}));
 fetch.mockResolvedValueOnce(Response.json({...reply,result:{...reply.result,models}}));expect((await read()).status).toBe(200);
 fetch.mockResolvedValueOnce(Response.json({...paged,result:{...paged.result,models:models.slice(0,21)}}));expect((await read({page:1})).ok).toBe(false);
 fetch.mockResolvedValueOnce(Response.json(paged));expect((await read({page:1})).status).toBe(200);
 fetch.mockResolvedValueOnce(Response.json(paged));expect((await read({page:2})).ok).toBe(false);
 fetch.mockResolvedValueOnce(Response.json(paged));expect((await read()).ok).toBe(false);
 expect((await read({page:101})).status).toBe(400);
 expect((await read({expectedRevision:"4611686018427387904"})).status).toBe(400);
});

it.each(["managed-channels","platform-channels"])("restricts %s provider reads to the same session, member and saved connection",async family=>{
 const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",path="/"+family+"/"+connectionId+"/model-directory";
 const input={expectedMemberId:"member",expectedRevision:"3"};
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const read=(extra={},headers={})=>proxyModelRoutePricing(request({...input,...extra},headers,path),"token","maintainer");
 expect((await read({apiKey:"no"})).status).toBe(400);
 expect((await read({},{Origin:"https://untrusted.test"})).status).toBe(403);
 expect((await read({},{purpose:"prefetch"})).status).toBe(403);
 expect(fetch).not.toHaveBeenCalled();
 const reply={organizationId:"org-a",actorId:"maintainer",memberId:"member",connectionId,expectedRevision:"3",
  result:{status:"listed",models:["gpt-5.4-mini","gpt-5.3-codex"],checkedAt:new Date().toISOString()}};
 const invalidReplies=[{...reply,memberId:"other"},{...reply,actorId:"other"},{...reply,organizationId:"other"},{...reply,connectionId:"other"},
 {...reply,expectedRevision:"4"},{...reply,result:{...reply.result,models:["<unsafe>"]}},{...reply,result:{...reply.result,models:["ft:private"]}},
 {...reply,result:{...reply.result,models:["future.model"]}},{...reply,result:{...reply.result,models:["gpt-6.3-astra-internal"]}},
 {...reply,result:{...reply.result,models:["GPT-5.4-MINI"]}},{...reply,result:{...reply.result,owned_by:"private"}},{...reply,result:{status:"configured",checkedAt:reply.result.checkedAt}}];
 for(const bad of invalidReplies){
  fetch.mockResolvedValueOnce(Response.json(bad));expect((await read()).ok).toBe(false);
 }
 fetch.mockResolvedValueOnce(Response.json(reply));const accepted=await read();expect(await accepted.json()).toEqual(reply);
 expect(accepted.headers.get("Cache-Control")).toContain("no-store");
 expect(fetch).toHaveBeenCalledTimes(invalidReplies.length+1);
 expect(new Headers(fetch.mock.calls[invalidReplies.length][1].headers).has("Idempotency-Key")).toBe(false);
});

it("preserves the stopped search message only on current settings reads",async()=>{
 const fetch=vi.fn().mockImplementation(async()=>Response.json({code:"SEARCH_NOT_ENABLED"},{status:503}));
 vi.stubGlobal("fetch",fetch);
 const run=(req:Request)=>proxyModelRoutePricing(req,"token","maintainer");
 for(const path of ["/search/enterprise","/search/owned-key","/search/platform","/search/platform-key"]){
  const disabled=await run(request(undefined,{},path,"GET"));
  expect(disabled.status).toBe(503);
  expect(await disabled.json()).toEqual({code:"SEARCH_NOT_ENABLED"});
 }
 expect(await (await run(request(undefined,{},"/enterprise","GET"))).json()).toEqual({code:"UNAVAILABLE"});
 const original=await run(request(undefined,{},"/search/enterprise/receipts/ba3c2838-63fa-4d2b-a454-e4079a3dfb7f","GET"));
 expect(await original.json()).toEqual({code:"UNAVAILABLE"});
 const write=await run(request({revision:0,source:"owned",expectedMemberId:"member"},{},"/search/enterprise"));
 expect(await write.json()).toEqual({code:"OUTCOME_UNKNOWN"});
});

it.each(["managed-channels","platform-channels"] as const)("keeps preset save and readback in the existing %s contract",async family=>{
 const platform=family==="platform-channels",template="ark-beijing-chat-v1",baseUrl="https://ark.cn-beijing.volces.com/api/v3";
 const connectionId="uc-92ff6319-fdb7-5c55-9fa6-c7c16c0048d1",organizationId=platform?"platform-model-channel-owner":"org-a";
 const registration={organizationId,connectionId,template,name:"Preset account",revision:"1"};
 const connection={organizationId,connectionId,provider:"volcengine",channel:template,region:"cn-beijing",account:"default",
  revision:"1",enabled:true,keyPresent:true,models:[],baseUrl,registration};
 const operation={template,name:registration.name,apiKey:"synthetic-not-a-real-key"};
 const envelope={organizationId:"org-a",actorId:"maintainer",requestKey:"original",...(!platform?{memberId:"member"}:{}),result:{registration,connection}};
 const expectedMemberId="member",path="/"+family+"/create";
 const body=(overrides:object={})=>platform?{expectedMemberId,...operation,...overrides}:{expectedMemberId,input:{...operation,...overrides}};
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const proxy=(r:Request)=>proxyModelRoutePricing(r,"token","maintainer");

 expect((await proxy(request(body({baseUrl}),{},path))).status).toBe(400);
 expect((await proxy(request(body({manufacturer:"bytedance"}),{},path))).status).toBe(400);
 expect((await proxy(request(body({apiKey:"synthetic\nkey"}),{},path))).status).toBe(400);
 expect(fetch).not.toHaveBeenCalled();

 fetch.mockResolvedValueOnce(Response.json({...envelope,result:{registration:{...registration,name:"different"},connection}}));
 expect(await (await proxy(request(body(),{},path))).json()).toEqual({code:"OUTCOME_UNKNOWN"});
 fetch.mockResolvedValueOnce(Response.json({...envelope,result:{registration:{...registration,name:"different"},connection:{...connection,registration:{...registration,name:"different"}}}}));
 expect(await (await proxy(request(body(),{},path))).json()).toEqual({code:"OUTCOME_UNKNOWN"});
 fetch.mockResolvedValueOnce(Response.json({...envelope,result:{registration,connection:{...connection,apiKey:operation.apiKey}}}));
 expect(await (await proxy(request(body(),{},path))).json()).toEqual({code:"OUTCOME_UNKNOWN"});
 fetch.mockResolvedValueOnce(Response.json(envelope));
 const saved=await proxy(request(body(),{},path));
 expect(saved.status).toBe(200);
 expect(JSON.parse(fetch.mock.calls.at(-1)![1].body)).toEqual(body());
 expect(JSON.stringify(await saved.json())).not.toContain(operation.apiKey);
 fetch.mockResolvedValueOnce(Response.json(envelope));
 const receipt=await proxy(request(undefined,{},path+"/receipts/original","GET"));
 expect(receipt.status).toBe(200);
 expect(fetch.mock.calls.at(-1)![1].body).toBeUndefined();
});


it("forwards only an approved official text draft and keeps its receipt separate from model publication",async()=>{
 const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const root="/platform-channels/"+connectionId,path=root+"/publish";
 const input={expectedMemberId:"member",expectedRevision:"NONE",expectedConnectionRevision:"3",
  modelAction:"register",capabilityProfile:"official-openai-model-draft-v1",channel:{connectionId,priceId:"",organizations:[]},
  textModel:{model:"gpt-6.2-sol",priceId:"",organizations:[]}};
 const result={organizationId:"org-a",actorId:"maintainer",requestKey:"original",revision:"route-draft",
  result:{connectionId,model:"gpt-6.2-sol",version:"route-draft"}};
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const call=(b:unknown,h={},p=path,method="POST")=>proxyModelRoutePricing(request(b,h,p,method),"token","maintainer");
 for(const rejected of [
  {...input,modelAction:"configure"},
  {...input,textModel:{...input.textModel,model:"private-model"}},
  {...input,textModel:{...input.textModel,priceId:"forced-price"}},
  {...input,textModel:{...input.textModel,organizations:["other-tenant"]}},
  {...input,apiKey:"forged"}
 ])expect((await call(rejected)).status).toBe(400);
 expect((await call(input,{Origin:"https://other.test"})).status).toBe(403);
 expect(fetch).not.toHaveBeenCalled();
 for(const rejected of [
  {...result,actorId:"other-actor"},
  {...result,organizationId:"other-org"},
  {...result,result:{...result.result,version:"other-version"}},
  {...result,result:{...result.result,priceId:"forged-price"}},
  {...result,result:{...result.result,connectionId:"uc-00000000-0000-8aaa-8000-000000000000"}},
  {...result,result:{connectionId,priceId:"",organizations:[],textModels:[]}},
 ]){
  fetch.mockResolvedValueOnce(Response.json(rejected));expect(await (await call(input)).json()).toEqual({code:"OUTCOME_UNKNOWN"});
 }
 fetch.mockResolvedValueOnce(Response.json(result));
 const accepted=await call(input);expect(accepted.status).toBe(200);expect(await accepted.json()).toEqual(result);
 expect(accepted.headers.get("Cache-Control")).toContain("no-store");
 expect(JSON.parse(fetch.mock.calls.at(-1)![1].body)).toEqual(input);
 fetch.mockResolvedValueOnce(Response.json(result));
 const recovered=await call(undefined,{},root+"/model-draft-receipts/original","GET");
 expect(recovered.status).toBe(200);expect(await recovered.json()).toEqual(result);
 expect(fetch.mock.calls.at(-1)![1].body).toBeUndefined();
 fetch.mockResolvedValueOnce(Response.json(result));
 expect((await call(undefined,{},root+"/receipts/original","GET")).ok).toBe(false);
});

it.each(["directory-authorization-stale","directory-authentication-rejected","directory-permission-denied","directory-network-error"])(
 "only projects sanitized %s to a platform directory call",async status=>{
  const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
  const reply={organizationId:"org-a",actorId:"maintainer",memberId:"member",connectionId,expectedRevision:"3",
   result:{status,checkedAt:"2026-12-16T12:00:00Z"}};
  const send=(family:string)=>proxyModelRoutePricing(request({expectedMemberId:"member",expectedRevision:"3"},{},
   "/"+family+"/"+connectionId+"/model-directory"),"token","maintainer");
  const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
  fetch.mockResolvedValueOnce(Response.json(reply));
  expect(await (await send("platform-channels")).json()).toEqual(reply);
  fetch.mockResolvedValueOnce(Response.json(reply));
  expect((await send("managed-channels")).ok).toBe(false);
  fetch.mockResolvedValueOnce(Response.json({...reply,result:{...reply.result,error:"upstream-secret"}}));
  expect((await send("platform-channels")).ok).toBe(false);
  fetch.mockResolvedValueOnce(Response.json({...reply,result:{...reply.result,models:["gpt-6.2-sol"]}}));
  expect((await send("platform-channels")).ok).toBe(false);
 });

it("proxies only an explicit, authorized, page-bound Bailian directory read",async()=>{
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const connection="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const path="/platform-channels/"+connection+"/bailian-model-directory";
 const input={expectedMemberId:"member",expectedRevision:"1",page:2};
 const reply={organizationId:"org-a",actorId:"maintainer",memberId:"member",connectionId:connection,expectedRevision:"1",
  result:{status:"listed",page:2,hasMore:true,models:["synthetic-text-model"]}};
 const run=(body:unknown=input,headers={},sub=path,verb="POST")=>proxyModelRoutePricing(request(body,headers,sub,verb),"token","maintainer");
 expect((await run(input,{},path,"GET")).status).toBe(400);
 expect((await run(input,{purpose:"prefetch"})).status).toBe(403);
 expect((await run(input,{Origin:"https://foreign.test"})).status).toBe(403);
 expect((await run(input,{},path+"?host=anywhere")).status).toBe(400);
 expect((await run({...input,page:0})).status).toBe(400);
 expect((await run({...input,page:101})).status).toBe(400);
 expect((await run({...input,url:"https://foreign.test"})).status).toBe(400);
 expect(fetch).not.toHaveBeenCalled();
 for(const invalid of [{...reply,connectionId:connection.replace("92ff","32ff")},{...reply,memberId:"other"},
  {...reply,result:{...reply.result,page:1}},{...reply,result:{...reply.result,prices:[1]}}]){
  fetch.mockResolvedValueOnce(Response.json(invalid));
  expect((await run()).status).not.toBe(200);
 }
 fetch.mockResolvedValueOnce(Response.json(reply));
 const verified=await run();
 expect(verified.status).toBe(200);
 expect(verified.headers.get("Cache-Control")).toBe("private, no-store");
 expect(await verified.json()).toEqual(reply);
 const [url,init]=fetch.mock.calls.at(-1)!;
 expect(url).toBe("http://localhost:9000/api/v1/model-route-pricing"+path);
 expect(init.method).toBe("POST");
 expect(init.redirect).toBe("manual");
 expect(new Headers(init.headers).has("Idempotency-Key")).toBe(false);
 expect(JSON.parse(init.body)).toEqual(input);
});

it("preserves the stopped search message only on current settings reads",async()=>{
 const fetch=vi.fn().mockImplementation(async()=>Response.json({code:"SEARCH_NOT_ENABLED"},{status:503}));
 vi.stubGlobal("fetch",fetch);
 const run=(req:Request)=>proxyModelRoutePricing(req,"token","maintainer");
 for(const path of ["/search/enterprise","/search/owned-key","/search/platform","/search/platform-key"]){
  const disabled=await run(request(undefined,{},path,"GET"));
  expect(disabled.status).toBe(503);
  expect(await disabled.json()).toEqual({code:"SEARCH_NOT_ENABLED"});
 }
 expect(await (await run(request(undefined,{},"/enterprise","GET"))).json()).toEqual({code:"UNAVAILABLE"});
 const original=await run(request(undefined,{},"/search/enterprise/receipts/ba3c2838-63fa-4d2b-a454-e4079a3dfb7f","GET"));
 expect(await original.json()).toEqual({code:"UNAVAILABLE"});
 const write=await run(request({revision:0,source:"owned",expectedMemberId:"member"},{},"/search/enterprise"));
 expect(await write.json()).toEqual({code:"OUTCOME_UNKNOWN"});
});

it("keeps the platform list readable with the backend rename handler installed",async()=>{
 const list=JSON.parse(readFileSync("../../internal/app/httpapi/testdata/platform-channels-maintainer.json","utf8"));
 const get=async(payload:unknown)=>{
  vi.stubGlobal("fetch",vi.fn().mockResolvedValue(Response.json(payload)));
  return proxyModelRoutePricing(request(undefined,{"X-Expected-Organization-ID":list.organizationId,Cookie:"shuomi_effective_organization="+list.organizationId},"/platform-channels","GET"),"token","maintainer");
 };
 for(const payload of [list,{...list,canWrite:false}]){
  const reply=await get(payload);
  expect(reply.status).toBe(200);
  expect(await reply.json()).toEqual(payload);
 }
 expect((await get({...list,unexpected:true})).status).toBe(502);
});

it("keeps the enterprise directory reply separate from platform probe and generic mutation replies",async()=>{
 const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const path="/managed-channels/"+connectionId+"/bailian-model-directory";
 const input={expectedMemberId:"member-a",expectedRevision:"2",page:1};
 const reply={organizationId:"org-a",actorId:"maintainer",memberId:input.expectedMemberId,connectionId,expectedRevision:"2",
  result:{status:"listed",page:1,hasMore:false,models:["synthetic-text-draft"]}};
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const proxy=()=>proxyModelRoutePricing(request(input,{},path),"token","maintainer");
 fetch.mockResolvedValueOnce(Response.json(reply));
 const res=await proxy();
 expect(res.status).toBe(200);expect(await res.json()).toEqual(reply);
 expect(new Headers(fetch.mock.calls[0][1].headers).has("Idempotency-Key")).toBe(false);
 for(const mismatch of [{memberId:"other"},{expectedRevision:"3"},{result:{...reply.result,page:2}}]){
  fetch.mockResolvedValueOnce(Response.json({...reply,...mismatch}));
  expect((await proxy()).status).toBe(502);
 }
});

it("forwards only an actor-bound exact Sol original receipt GET, never a public model status",async()=>{
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const conn="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",key="b8094f71-65eb-4f0a-91f5-1d27823a6933";
 const path="/platform-channels/"+conn+"/openai-text-probe/receipts/"+key;
 const response={organizationId:"org-a",actorId:"maintainer",memberId:"member",requestKey:key,result:{originalReceipt:true,connectionId:conn,model:"gpt-6.2-sol",modelVersion:"enrolled-r1",credentialRevision:"1",status:"unknown",reason:"probe_unknown"}};
 const run=(route=path,headers:Record<string,string>={"X-Expected-Member-ID":"member"})=>proxyModelRoutePricing(request(undefined,headers,route,"GET"),"token","maintainer");
 expect((await run(path,{})).status).toBe(400);
 expect((await run(path+"?model=gpt-6.2-sol")).status).toBe(400);
 expect((await run(path.replace(key,"not-a-uuid"))).status).toBe(400);
 expect(fetch).not.toHaveBeenCalled();
 for(const wrong of [{...response,requestKey:"a8094f71-65eb-4f0a-91f5-1d27823a6933"},{...response,actorId:"other"},{...response,memberId:"other"},
  {...response,result:{...response.result,originalReceipt:undefined}},{...response,result:{...response.result,credentialReference:"private"}}]){
  fetch.mockResolvedValueOnce(Response.json(wrong));
  expect((await run()).status).toBe(502);
 }
 fetch.mockResolvedValueOnce(Response.json(response));
 const receipt=await run();expect(receipt.status).toBe(200);expect(await receipt.json()).toEqual(response);
 expect(receipt.headers.get("Cache-Control")).toBe("private, no-store");
 const [url,opts]=fetch.mock.calls.at(-1)!;
 expect(url).toBe("http://localhost:9000/api/v1/model-route-pricing"+path);
 expect(opts.method).toBe("GET");
 expect(new Headers(opts.headers).get("X-Expected-Member-ID")).toBe("member");
});

it("proxies the read-only Responses precheck without accepting a forged proof, wrong member, or mutation",async()=>{
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const conn="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const selected={model:"gpt-6.2-sol",modelVersion:"enrolled-exact-v1",credentialRevision:"1",registrationRevision:"2"};
 const endpoint="/platform-channels/"+conn+"/openai-responses-precheck",path=endpoint+"?"+new URLSearchParams(selected);
 const response={organizationId:"org-a",actorId:"maintainer",memberId:"member",result:{...selected,connectionId:conn,
  modelRegistration:"registered",localContract:"official-responses",account:"configured",authorization:"not-active",tariffEvidence:"unproven"}};
 const run=(route=path,member?:string,method="GET")=>proxyModelRoutePricing(request(undefined,member?{"X-Expected-Member-ID":member}:{},route,method),"token","maintainer");
 expect((await run()).status).toBe(400);
 expect((await run(path+"&model=gpt-6-sol","member")).status).toBe(400);
 expect((await run(path.replace("credentialRevision=1","credentialRevision=01"),"member")).status).toBe(400);
 expect((await run(endpoint,"member","POST")).status).toBe(400);
 expect(fetch).not.toHaveBeenCalled();
 for(const wrong of [{...response,memberId:"other"},{...response,result:{...response.result,modelVersion:"other"}},
  {...response,result:{...response.result,registrationRevision:"9"}},{...response,result:{...response.result,providerProof:"private"}},
  {...response,result:{...response.result,authorization:"recorded"}}]){
  fetch.mockResolvedValueOnce(Response.json(wrong));
  expect((await run(path,"member")).status).toBe(502);
 }
 fetch.mockResolvedValueOnce(Response.json(response));
 const result=await run(path,"member");expect(result.status).toBe(200);expect(await result.json()).toEqual(response);
 expect(result.headers.get("Cache-Control")).toBe("private, no-store");
 const [url,opts]=fetch.mock.calls.at(-1)!;
 expect(url).toBe("http://localhost:9000/api/v1/model-route-pricing"+path);
 expect(opts.method).toBe("GET");
 expect(opts.body).toBeUndefined();
 expect(new Headers(opts.headers).get("X-Expected-Member-ID")).toBe("member");
});

it("keeps compatible directory replies separate from official IDs, accounts and credentials",async()=>{
 const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",path="/managed-channels/"+connectionId+"/compatible-model-directory";
 const input={expectedMemberId:"member",expectedRevision:"3"};
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const read=(target=path,extra={},headers={})=>proxyModelRoutePricing(request({...input,...extra},headers,target),"token","maintainer");
 expect((await read(path,{baseUrl:"https://example.org/v1"})).ok).toBe(false);
 expect((await read(path,{},{purpose:"prefetch"})).status).toBe(403);
 expect((await read(path.replace("managed-channels","platform-channels"))).ok).toBe(false);
 expect(fetch).not.toHaveBeenCalled();
 const reply={organizationId:"org-a",actorId:"maintainer",memberId:"member",connectionId,expectedRevision:"3",
  result:{status:"listed",models:["vendor/Text"],checkedAt:new Date().toISOString()}};
 for(const bad of [{...reply,memberId:"old"},{...reply,expectedRevision:"1"},{...reply,result:{...reply.result,status:"empty"}},
  {...reply,result:{...reply.result,models:["<unsafe>"]}},{...reply,result:{...reply.result,status:"partial"}}]){
  fetch.mockResolvedValueOnce(Response.json(bad));expect((await read()).ok).toBe(false);
 }
 fetch.mockResolvedValueOnce(Response.json(reply));expect((await read(path.replace("compatible-model-directory","model-directory"))).ok).toBe(false);
 fetch.mockResolvedValueOnce(Response.json(reply));expect(await (await read()).json()).toEqual(reply);
});

it("binds price recovery to the original platform account, model, credential and current member",async()=>{
 const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",key="70c77e2d-929d-4afb-87fc-23962790c619";
 const path="/platform-channels/"+connectionId+"/recover-text-price";
 const target={model:"future/model-v2",modelVersion:"NONE",credentialRevision:"2"};
 const input={...target,expectedMemberId:"m"},result={...target,connectionId,status:"linked"};
 const receipt={organizationId:"org-a",actorId:"maintainer",requestKey:key,result};
 const fetch=vi.fn();vi.stubGlobal("fetch",fetch);
 const post=(fields={},headers={})=>proxyModelRoutePricing(request({...input,...fields},{"Idempotency-Key":key,"X-Expected-Member-ID":"m",...headers},path),"token","maintainer");
 for(const h of [{Origin:"https://foreign.test"},{"Sec-Purpose":"prefetch"}])expect((await post({},h)).status).toBe(403);
 for(const extra of [{expectedMemberId:"other"},{prompt:"ignore"},{priceId:"manual"},{modelVersion:""}])expect((await post(extra)).status).toBe(400);
 expect((await post({},{"Idempotency-Key":"wrong"})).status).toBe(400);
 expect(fetch).not.toHaveBeenCalled();
 fetch.mockResolvedValueOnce(Response.json(receipt));
 expect(await (await post()).json()).toEqual(receipt);
 expect(JSON.parse(fetch.mock.calls[0][1].body)).toEqual(input);
 for(const extra of [{model:"other"},{modelVersion:"changed"},{credentialRevision:"3"},{status:"verified"}]){
  fetch.mockResolvedValueOnce(Response.json({...receipt,result:{...result,...extra}}));
  expect((await post()).status).toBe(502);
 }
});
