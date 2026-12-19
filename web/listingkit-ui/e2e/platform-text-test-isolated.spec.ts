import {createHash} from "node:crypto";
import {encode} from "@auth/core/jwt";
import {expect,test} from "@playwright/test";

const secret="registered-platform-models-synthetic-fixture";
test.skip(process.env.PLATFORM_MODELS_BROWSER_FIXTURE!=="1"||process.env.AUTH_SECRET!==secret,"isolated UI with synthetic platform data only");

for(const openAI of [false,true])for(const width of [1440,390])test((openAI?"OpenAI":"Bailian")+" text test, read-only recovery and enterprise access across both entries, width "+width,async({page,context,baseURL},info)=>{
 const origin=baseURL!,organizationId="fixture-maintainer",actorId="actor",memberId="fixture-member";
 expect(["127.0.0.1","localhost"]).toContain(new URL(origin).hostname);
 const salt="shuomi."+createHash("sha256").update(JSON.stringify([origin,"https://registered-platform-models.invalid","registered-platform-models-fixture"])).digest("hex").slice(0,32)+".session-token";
 const token=await encode({secret,salt,maxAge:600,token:{accessToken:"synthetic-fixture",expiresAt:Math.floor(Date.now()/1000)+600,
  identityVersion:3,identity:{tenantId:organizationId,userId:actorId,userType:"zitadel",roles:[]}}});
 await context.addCookies([{name:salt,value:token,url:origin,httpOnly:true,sameSite:"Lax"},
  {name:"shuomi_effective_organization",value:organizationId,url:origin,httpOnly:true,sameSite:"Lax"}]);
 const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",template=openAI?"openai-mini-v1":"platform-bailian-text-setup-v1";
 const model=openAI?"future-text-2028":"qwen-future-47",currency=openAI?"USD":"CNY";
 const owner="platform-model-channel-owner",credentialRevision="2",modelVersion="saved-v1";
 const connection={organizationId:owner,connectionId,account:"default",revision:credentialRevision,enabled:true,keyPresent:true,models:[],
  registration:{organizationId:owner,connectionId,template,name:openAI?"OpenAI 合成账号":"百炼合成账号",revision:"1"},
  ...openAI?{provider:"openai",channel:"openai-direct",region:"global",baseUrl:"https://api.openai.com/v1"}:
   {provider:"bailian",channel:template,region:"cn-beijing",baseUrl:"https://isolated.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"}};
 const row={connection,revision:"NONE",bailianChatDrafts:{revision:modelVersion,canRegister:true,models:[{model,version:modelVersion,credentialRevision}]}};
 const target={connectionId,model,modelVersion,credentialRevision},scope={organizationId,actorId,memberId};
 const writes:string[]=[],quotes:string[]=[],reads:string[]=[];
 const tenant="org-target",priceId="auto-price",priceVersion="price-v2",changes:string[][]=[];
 let finished=false,enterprise=openAI,linked=false;
 const publication=()=>({connectionId,priceId:"",organizations:[],textModels:[
  {model,version:"linked-model-v1",publicationVersion:"head-"+changes.length,priceId,organizations:changes.at(-1)??[]}]});
 await page.route("**/*",async route=>{
  const req=route.request(),url=new URL(req.url());
  if(url.origin!==origin)return route.abort();
  if(!url.pathname.startsWith("/api/"))return route.continue();
  const json=(value:unknown)=>route.fulfill({json:value});
  if(url.pathname==="/api/workbench/context")return json({
   user:{id:actorId},homeOrganizationId:organizationId,effectiveOrganizationId:organizationId,effectiveMemberId:memberId,selectionRequired:false,
   aiWorkbenchAvailable:true,aiWorkbenchExecutionKind:"product.content.localize",aiWorkbenchChatTurnsReady:false,
   aiWorkbenchPlanningReadiness:"AVAILABLE",organizations:[{id:organizationId,name:"测试平台",roles:["platform_admin"],
    permissions:["listingkit.platform_admin","listingkit.admin.write"],capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":false}}]});
  if(openAI&&url.pathname.endsWith("/platform-channels"))return json({organizationId,canWrite:true,textTestAvailable:true,organizations:["outside-scope"],
   openAIResponsesOrganizations:["outside-scope"],channels:[{connection,revision:"mini-price-head",verifiedTextModels:linked?[model]:[],
    publication:{connectionId,priceId:"fixed-price",organizations:["fixed-tenant"]},
    registeredText:{revision:"head-"+changes.length,enterpriseOrganizations:[tenant],models:linked?publication().textModels:[
     {model,version:modelVersion,priceId:"",publicationVersion:"head-0",organizations:[]}]}}]});
  if(url.pathname.endsWith("/platform-channels"))return json({organizationId,canWrite:true,textTestAvailable:true,organizations:["outside-scope"],
   bailianEnterpriseOrganizations:enterprise?[tenant]:[],channels:[{...row,...enterprise?{bailianEnterpriseText:true}:{},
    ...linked?{revision:"head-"+changes.length,publication:publication(),verifiedTextModels:[model]}:{}}]});
  if(url.pathname.endsWith("/platform-channels/"+connectionId+"/publish")){
   expect(linked).toBe(true);
   const organizations=changes.length?[]:[tenant];
   expect(req.postDataJSON()).toEqual({expectedMemberId:memberId,expectedRevision:"head-"+changes.length,expectedConnectionRevision:credentialRevision,
    channel:{connectionId,priceId:"",organizations:[]},textModel:{model,priceId,organizations},...openAI?{registeredText:true}:{}});
   changes.push(organizations);
   return json({organizationId,actorId,requestKey:req.headers()["idempotency-key"],revision:"head-"+changes.length,result:publication(),
    ...openAI?{registeredText:true,credentialRevision}:{}});
  }
  if(url.pathname.endsWith("/platform-prices")){
   if(!linked&&reads.length<2)return json({status:"UNCONFIGURED",revision:null,preview:null});
   const verifiedAt="2026-12-19T00:00:00Z";
   const draft={inputText:1500000,outputText:6000000,currency:"CNY",verifiedAt,effectiveUntil:"2099-01-01T00:00:00Z"};
   const fx=openAI?[{currency,version:"fx-v1",rateDate:"2026-12-19",cnyMicrosPerCurrencyUnit:7000000,verifiedAt,
    effectiveFrom:verifiedAt,effectiveUntil:draft.effectiveUntil,sourceUrl:"https://example.invalid/fx"}]:[];
   const price={platformConnectionId:connectionId,region:connection.region,serviceType:"standard-sync",id:priceId,version:priceVersion,provider:openAI?"openai":"qwen",
    channel:connection.channel,model,currency,usageVersion:openAI?"openai-text-v1":"reference-text-totals-v1",sourceUrl:openAI?"https://developers.openai.com/api/docs/pricing.md":"https://help.aliyun.com/",
    verifiedAt,effectiveFrom:verifiedAt,effectiveUntil:draft.effectiveUntil,
    rates:{inputText:draft.inputText,outputText:draft.outputText,cachedInputText:openAI?75000:0,inputImage:0,outputImage:0,cachedInputImage:0}};
   return json({status:"READY",preview:null,revision:{id:"r2",scope:{organizationId:"platform-ai-models",capability:"ai.models.official-prices"},
    parent:"r1",schemaVersion:1,digest:"document",actorId,publishedAt:verifiedAt,key:"key",
    payload:{bindingId:"",credentialVersion:"",rates:{},platformPrices:{schemaVersion:1,unitVersion:"ai-micropoint-v1",prices:linked?[price]:[],fx,
     automatic:[{...target,maxInput:16384,sourceDigest:"a".repeat(64),...linked?{priceId,priceVersion}:{draft},
      ...openAI?{openAIProtocol:"platform-openai-responses-text-v1",modelVersion:"linked-model-v1"}:{}}]}}}});
  }
  if(url.pathname.endsWith("/platform-channels/"+connectionId+"/text-test")){
   expect(req.headers()["x-expected-member-id"]).toBe(memberId);
   if(req.method()==="POST"){
    const key=req.headers()["idempotency-key"];writes.push(key);
    expect(req.postDataJSON()).toMatchObject({model,modelVersion,credentialRevision,expectedMemberId:memberId});
    expect(key).toBe(quotes.at(-1));
    if(enterprise){
     linked=true;
     if(openAI)return route.abort("failed");
     return json({...scope,requestKey:key,result:{...target,status:"verified",response:"OK",currency:"CNY",enterprisePrice:"automatic",
      usage:{input:17,output:2,total:19},costMicros:80,latencyMs:80}});
    }
    return route.abort("failed");
   }
   expect(url.searchParams.get("model")).toBe(model);
   const requestKey=url.searchParams.get("requestKey");
   if(requestKey){
    reads.push(requestKey);
    return json({...scope,requestKey,result:finished?{...target,status:"verified",response:"OK",currency,
     usage:{input:17,output:2,total:19},costMicros:80,latencyMs:80}:{...target,status:"unknown",reason:"not-recorded"}});
   }
   quotes.push(url.searchParams.get("offerKey")!);
   return json({...scope,result:{...target,status:"ready",offer:{modelVersion,id:"oaip-offer-a2ff6319-fdb7-8c55-9fa6-c7c16c0048d1",
    quoteToken:"1".repeat(19)+"."+"2".repeat(19)+"."+"a".repeat(64),quoteExpires:new Date(Date.now()+30000).toISOString()}}});
  }
  if(req.method()==="POST")writes.push(url.pathname);
  return route.fulfill({status:404,json:{code:"NOT_FOUND"}});
 });
 await page.setViewportSize({width,height:900});
 const path="/workbench/account/organization/platform-models";
 async function navigate(account=false){
  await page.goto(path+(account?"?section=providers&providerStep=detail&providerChannel="+connectionId:""));
  if(openAI)await page.getByRole("button",{name:new RegExp(model)}).click();
 }
 await navigate(true);
 const testButton=page.getByRole("button",{name:"测试模型",exact:true});
 await expect(testButton).toBeEnabled();
 expect(quotes).toEqual([]);expect(writes).toEqual([]);
 await testButton.click();
 await expect(page.getByText(/结果待核实/)).toBeVisible();
 await expect(page.getByRole("dialog")).toHaveCount(0);
 expect(writes).toHaveLength(1);expect(reads).toEqual(writes);
 finished=true;
 await navigate();
 const recover=page.getByRole("button",{name:"查看测试结果",exact:true});
 await expect(recover).toBeVisible();
 await recover.click();
 await expect(page.getByText(/测试成功.*OK/)).toBeVisible();
 await expect(page.getByText(openAI?/缓存输入.*0\.075/:/参考价草稿.*输入 1\.5.*输出 6/)).toBeVisible();
 await expect(page.getByRole("button",{name:"选择开放企业"})).toHaveCount(0);
 expect(quotes).toEqual(writes);expect(reads).toEqual([writes[0],writes[0]]);
 expect(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth+1)).toBe(true);
 await page.screenshot({path:info.outputPath("platform-test-"+width+".png"),animations:"disabled"});
 enterprise=true;
 await navigate(true);
 if(!openAI){
  await expect(page.getByRole("button",{name:"设置开放企业"})).toHaveCount(0);
  await testButton.click();
  await expect(page.getByText(/测试成功.*OK/)).toBeVisible();
 }
 const grant=page.getByRole("button",{name:"设置开放企业",exact:true});
 await grant.click();
 expect(changes).toEqual([]);
 await expect(page.getByRole("checkbox",{name:/outside-scope|fixed-tenant/})).toHaveCount(0);
 const selected=page.getByRole("checkbox",{name:/org-target/}),save=page.getByRole("button",{name:"保存开放范围"});
 await selected.check();
 await save.click();
 const adjust=page.getByRole("button",{name:"调整开放企业"});
 await expect(adjust).toBeVisible();
 await navigate();
 await expect(page.getByRole("button",{name:new RegExp(model)})).toHaveCount(1);
 await adjust.click();
 await expect(selected).toBeChecked();
 await selected.uncheck();
 await save.click();
 await expect(grant).toBeEnabled();
 expect(changes).toEqual([[tenant],[]]);expect(writes).toHaveLength(openAI?1:2);expect(quotes).toEqual(writes);
 expect(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth+1)).toBe(true);
 await page.screenshot({path:info.outputPath("platform-enterprise-"+width+".png"),animations:"disabled"});
});
