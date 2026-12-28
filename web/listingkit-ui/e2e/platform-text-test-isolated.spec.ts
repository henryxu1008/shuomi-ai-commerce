import {createHash} from "node:crypto";
import {encode} from "@auth/core/jwt";
import {expect,test} from "@playwright/test";

const secret="registered-platform-models-synthetic-fixture";
test.skip(process.env.PLATFORM_MODELS_BROWSER_FIXTURE!=="1"||process.env.AUTH_SECRET!==secret,"isolated UI with synthetic platform data only");

for(const provider of ["Bailian images","OpenAI images","Bailian","OpenAI","Moonshot"])for(const width of [1440,390])test(
 provider+(provider.endsWith(" images")?" capability-specific tests and enterprise grants":" text test, read-only recovery and enterprise access across both entries")+", width "+width,async({page,context,baseURL},info)=>{
 const images=provider.endsWith(" images");
 const openAI=provider.startsWith("OpenAI"),preset=provider==="Moonshot",registered=openAI||preset;
 const origin=baseURL!,organizationId="fixture-maintainer",actorId="actor",memberId="fixture-member";
 expect(["127.0.0.1","localhost"]).toContain(new URL(origin).hostname);
 const salt="shuomi."+createHash("sha256").update(JSON.stringify([origin,"https://registered-platform-models.invalid","registered-platform-models-fixture"])).digest("hex").slice(0,32)+".session-token";
 const token=await encode({secret,salt,maxAge:600,token:{accessToken:"synthetic-fixture",expiresAt:Math.floor(Date.now()/1000)+600,
  identityVersion:3,identity:{tenantId:organizationId,userId:actorId,userType:"zitadel",roles:[]}}});
 await context.addCookies([{name:salt,value:token,url:origin,httpOnly:true,sameSite:"Lax"},
  {name:"shuomi_effective_organization",value:organizationId,url:origin,httpOnly:true,sameSite:"Lax"}]);
 const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",template=preset?"moonshot-cn-chat-v1":openAI?"openai-mini-v1":"platform-bailian-text-setup-v1";
 const model=images?"fixture-image-model":preset?"kimi-fixture-2":openAI?"future-text-2028":"qwen-future-47",currency=openAI?"USD":"CNY";
 const owner="platform-model-channel-owner",credentialRevision=preset?"1":"2",modelVersion="saved-v1";
 const connection={organizationId:owner,connectionId,account:"default",revision:credentialRevision,enabled:true,keyPresent:true,models:[],
  registration:{organizationId:owner,connectionId,template,name:preset?"月之暗面":openAI?"OpenAI 合成账号":"百炼合成账号",revision:"1"},
  ...preset?{provider:"moonshot",channel:template,region:"cn",baseUrl:"https://api.moonshot.cn/v1"}:
   openAI?{provider:"openai",channel:"openai-direct",region:"global",baseUrl:"https://api.openai.com/v1"}:
   {provider:"bailian",channel:template,region:"cn-beijing",baseUrl:"https://isolated.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"}};
 const row={connection,revision:"NONE",textProvider:{currency,maxCostMicros:70000},
  bailianChatDrafts:{revision:modelVersion,canRegister:true,models:[{model,version:modelVersion,credentialRevision}]}};
 const target={connectionId,model,modelVersion,credentialRevision},scope={organizationId,actorId,memberId};
 const writes:string[]=[],quotes:string[]=[],reads:string[]=[];
 const tenant="org-target",priceId="auto-price",priceVersion="price-v2",changes:string[][]=[];
 let finished=false,linked=false,created=false,enrolled=false,directories=0;
 // A prior estimate is already present. The current Bailian test uses
 // enterprise terms; only its own failed price write can be resumed.
 const awaitingLink=()=>!registered&&!images&&finished&&reads.length===2&&!linked;
 const selectedModels:string[]=[],tested:string[]=[];
 const lookups:string[]=[],allowRecovery=Promise.withResolvers<void>();
 const awaitingEdit=()=>images&&tested.includes("editing")&&!lookups.length;
 const pendingImages=()=>awaitingEdit()?[{model,modelVersion,abilities:["editing"]}]:undefined;
 const imageTokens={textInput:1250000,imageInput:5000000,imageOutput:20000000};
 const imageView=()=>({...scope,...target,text:false,revision:"image-"+changes.length,availableOrganizations:[tenant],
  abilities:["generation","editing"].map(ability=>ability==="editing"&&awaitingEdit()?
   {ability,verified:false,pricePending:true,reason:"price-missing",organizations:[]}:({
   ability,currency,...openAI?{imageTokens,reason:ability==="generation"?"image-fx-unavailable":undefined}:{imageMicros:120000},
   verified:tested.includes(ability),proof:tested.includes(ability)?"proof-"+ability:undefined,
   publicationBlocked:ability==="generation"||undefined,organizations:ability==="editing"?changes.at(-1)??[]:[],
  }))});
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
  if(preset&&url.pathname.endsWith("/platform-channels"))return json({organizationId,canWrite:true,textTestAvailable:true,organizations:["outside-scope"],
   presetRegistrationTemplates:[{template,baseUrl:connection.baseUrl}],channels:created?[{connection,revision:"NONE",services:{text:"organizations"},
    textProvider:{currency,maxCostMicros:70000},verifiedTextModels:linked?[model]:[],registeredText:{
     revision:enrolled?"head-"+changes.length:"NONE",enterpriseOrganizations:[tenant],models:linked?publication().textModels:enrolled?[
      {model,version:modelVersion,priceId:"",publicationVersion:"head-0",organizations:[]}]:[]}}]:[]});
  if(preset&&url.pathname.endsWith("/platform-channels/create")){
   expect(req.postDataJSON()).toEqual({template,name:connection.registration.name,apiKey:"synthetic-only",expectedMemberId:memberId});
   created=true;
   return json({organizationId,actorId,requestKey:req.headers()["idempotency-key"],result:{registration:connection.registration,connection}});
  }
  if(openAI&&images&&url.pathname.endsWith("/platform-channels/"+connectionId+"/text-directory")){
   directories++;
   expect(req.postDataJSON()).toEqual({expectedMemberId:memberId,expectedRevision:credentialRevision});
   return json({...scope,connectionId,expectedRevision:credentialRevision,result:{status:"listed",checkedAt:new Date().toISOString(),models:[
    {model,abilities:["generation","editing"],imageTokens}]}});
  }
  if(preset&&url.pathname.endsWith("/platform-channels/"+connectionId+"/text-directory")){
   expect(created).toBe(true);directories++;
   expect(req.postDataJSON()).toEqual({expectedMemberId:memberId,expectedRevision:credentialRevision});
   return json({...scope,connectionId,expectedRevision:credentialRevision,result:{status:"partial",checkedAt:new Date().toISOString(),models:[
    {model,rate:{currency,inputText:1500000,outputText:6000000}},{model:"unpriced-fixture"}]}});
  }
  if(openAI&&url.pathname.endsWith("/platform-channels"))return json({organizationId,canWrite:true,textTestAvailable:true,organizations:["outside-scope"],
   openAIResponsesOrganizations:["outside-scope"],channels:[{connection,revision:"mini-price-head",verifiedTextModels:linked?[model]:[],
    pendingAbilityPrices:pendingImages(),
    textProvider:{currency,maxCostMicros:10000},publication:{connectionId,priceId:"fixed-price",organizations:["fixed-tenant"]},
    registeredText:{revision:"head-"+changes.length,enterpriseOrganizations:[tenant],models:linked?publication().textModels:[
     {model,version:modelVersion,priceId:"",publicationVersion:"head-0",organizations:[]}]}}]});
  if(url.pathname.endsWith("/platform-channels"))return json({organizationId,canWrite:true,textTestAvailable:true,organizations:["outside-scope"],
   bailianEnterpriseOrganizations:[tenant],channels:[{...row,bailianEnterpriseText:true,
    pendingAbilityPrices:pendingImages(),pendingTextPrices:awaitingLink()?[{model,modelVersion}]:undefined,
    ...linked?{revision:"head-"+changes.length,publication:publication(),verifiedTextModels:[model]}:{}}]});
  if(url.pathname.endsWith("/platform-channels/"+connectionId+"/recover-text-price")){
   expect(req.method()).toBe("POST");
   expect(awaitingLink()).toBe(true);
   expect(req.postDataJSON()).toEqual({model,modelVersion,credentialRevision,expectedMemberId:memberId});
   expect(req.headers()["x-expected-member-id"]).toBe(memberId);
   const requestKey=req.headers()["idempotency-key"];
   expect(requestKey).toBeTruthy();expect(writes).not.toContain(requestKey);
   await allowRecovery.promise;
   lookups.push("text");linked=true;
   return json({organizationId,actorId,requestKey,result:{...target,status:"linked"}});
  }
  if(url.pathname.endsWith("/platform-channels/"+connectionId+"/abilities")){
   expect(req.method()).toBe("GET");
   expect(req.headers()["x-expected-member-id"]).toBe(memberId);
   const current=url.searchParams.get("model")!;
   if(url.searchParams.has("recover")){
    expect(awaitingEdit()).toBe(true);
    expect(Object.fromEntries(url.searchParams)).toEqual({model,modelVersion,credentialRevision,recover:"editing"});
    await allowRecovery.promise;
    lookups.push("editing");
    return json({...scope,...target,ability:"editing",status:"current"});
   }
   expect(openAI?[model,"gpt-5.4-mini-2026-03-17"]:[model]).toContain(current);
   selectedModels.push(current);
   if(images&&current===model)return json(imageView());
   return json({...scope,...target,model:current,text:true,textVerified:current===model&&finished||undefined,revision:"NONE",availableOrganizations:[tenant],
    modelVersion:current!==model?"mini-price-head":registered&&linked?"linked-model-v1":modelVersion,
    abilities:openAI?[{ability:"vision",verified:false,currency,inputText:1500000,outputText:6000000,organizations:[]}]:[]});
  }
  if(images&&url.pathname.endsWith("/platform-channels/"+connectionId+"/abilities/publish")){
   expect(req.method()).toBe("POST");
   expect(req.headers()["x-expected-member-id"]).toBe(memberId);
   expect(req.headers()["idempotency-key"]).toBeTruthy();
   const organizations=changes.length?[]:[tenant];
   expect(req.postDataJSON()).toEqual({expectedMemberId:memberId,expectedRevision:"image-"+changes.length,model,ability:"editing",
    expectedModelVersion:modelVersion,expectedCredentialRevision:credentialRevision,expectedProof:"proof-editing",organizations});
   changes.push(organizations);
   return json(imageView());
  }
  if(url.pathname.endsWith("/platform-channels/"+connectionId+"/publish")){
   if(preset&&!enrolled){
    expect(req.postDataJSON()).toEqual({expectedMemberId:memberId,expectedRevision:"NONE",expectedConnectionRevision:credentialRevision,
     modelAction:"register",capabilityProfile:"platform-text-preset-v1",registeredText:true,channel:{connectionId,priceId:"",organizations:[]},
     textModel:{model,priceId:"",organizations:[]}});
    enrolled=true;
    return json({organizationId,actorId,requestKey:req.headers()["idempotency-key"],registeredText:true,credentialRevision,revision:modelVersion,
     result:{connectionId,priceId:"",organizations:[],textModels:[{model,version:modelVersion,publicationVersion:modelVersion,priceId:"",organizations:[]}]}});
   }
   expect(linked).toBe(true);
   const organizations=changes.length?[]:[tenant];
   expect(req.postDataJSON()).toEqual({expectedMemberId:memberId,expectedRevision:"head-"+changes.length,expectedConnectionRevision:credentialRevision,
    channel:{connectionId,priceId:"",organizations:[]},textModel:{model,priceId,organizations},...registered?{registeredText:true}:{}});
   changes.push(organizations);
   return json({organizationId,actorId,requestKey:req.headers()["idempotency-key"],revision:"head-"+changes.length,result:publication(),
    ...registered?{registeredText:true,credentialRevision}:{}});
  }
  if(url.pathname.endsWith("/platform-prices")){
   if(!linked&&(registered||images))return json({status:"UNCONFIGURED",revision:null,preview:null});
   const verifiedAt="2026-12-19T00:00:00Z";
   const draft={inputText:1500000,outputText:6000000,currency:"CNY",verifiedAt,effectiveUntil:"2099-01-01T00:00:00Z"};
   const fx=openAI?[{currency,version:"fx-v1",rateDate:"2026-12-19",cnyMicrosPerCurrencyUnit:7000000,verifiedAt,
    effectiveFrom:verifiedAt,effectiveUntil:draft.effectiveUntil,sourceUrl:"https://example.invalid/fx"}]:[];
   const price={platformConnectionId:connectionId,region:connection.region,serviceType:"standard-sync",id:priceId,version:priceVersion,provider:preset?"moonshot":openAI?"openai":"qwen",
    channel:connection.channel,model,currency,usageVersion:openAI?"openai-text-v1":"reference-text-totals-v1",sourceUrl:preset?"https://example.invalid/rates":openAI?"https://developers.openai.com/api/docs/pricing.md":"https://help.aliyun.com/",
    verifiedAt,effectiveFrom:verifiedAt,effectiveUntil:draft.effectiveUntil,
    rates:{inputText:draft.inputText,outputText:draft.outputText,cachedInputText:openAI?75000:0,inputImage:0,outputImage:0,cachedInputImage:0}};
   return json({status:"READY",preview:null,revision:{id:"r2",scope:{organizationId:"platform-ai-models",capability:"ai.models.official-prices"},
    parent:"r1",schemaVersion:1,digest:"document",actorId,publishedAt:verifiedAt,key:"key",
    payload:{bindingId:"",credentialVersion:"",rates:{},platformPrices:{schemaVersion:1,unitVersion:"ai-micropoint-v1",prices:linked?[price]:[],fx,
     automatic:[{...target,maxInput:16384,sourceDigest:"a".repeat(64),...linked?{priceId,priceVersion}:{draft},
      ...preset?{presetProtocol:"platform-text-preset-v1",modelVersion:"linked-model-v1"}:
       openAI?{openAIProtocol:"platform-openai-responses-text-v1",modelVersion:"linked-model-v1"}:{}}]}}}});
  }
  if(url.pathname.endsWith("/platform-channels/"+connectionId+"/text-test")){
   expect(req.headers()["x-expected-member-id"]).toBe(memberId);
   if(req.method()==="POST"){
    const key=req.headers()["idempotency-key"];writes.push(key);
    expect(req.postDataJSON()).toMatchObject({model,modelVersion,credentialRevision,expectedMemberId:memberId});
    expect(key).toBe(quotes.at(-1));
    if(images){
     const ability=req.postDataJSON().ability;
     expect(ability).toBe(tested.length?"editing":"generation");
     tested.push(ability);
     return json({...scope,requestKey:key,result:{...target,ability,status:"verified",currency,images:1,costMicros:openAI?14500:120000,latencyMs:180}});
    }
    expect(req.postDataJSON()).not.toHaveProperty("ability");
    linked=registered;
    return route.abort("failed");
   }
   expect(url.searchParams.get("model")).toBe(model);
   const requestKey=url.searchParams.get("requestKey");
   if(requestKey){
    reads.push(requestKey);
    return json({...scope,requestKey,result:finished?{...target,status:"verified",response:"OK",currency,enterprisePrice:linked?"automatic":"pending",
     usage:{input:17,output:2,total:19},costMicros:80,latencyMs:80}:{...target,status:"unknown",reason:"not-recorded"}});
   }
   quotes.push(url.searchParams.get("offerKey")!);
   const ability=images?tested.length?"editing":"generation":null;
   expect(url.searchParams.get("ability")).toBe(ability);
   return json({...scope,result:{...target,ability:ability??undefined,status:"ready",offer:{modelVersion,id:"oaip-offer-a2ff6319-fdb7-8c55-9fa6-c7c16c0048d1",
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
 if(preset){
  await page.goto(path+"?section=providers");
  await page.getByRole("button",{name:"添加平台渠道"}).click();
  await page.getByRole("button",{name:/月之暗面/}).click();
  await page.getByLabel("服务密钥").fill("synthetic-only");
  expect(directories).toBe(0);
  await page.getByRole("button",{name:"保存并查看渠道"}).click();
  const picker=page.getByRole("dialog",{name:"添加型号"});
  await expect(picker.getByText(/CNY.*1\.5.*输出 6/)).toBeVisible();
  await expect(picker.getByText(/暂无公开参考价/)).toBeVisible();
  await picker.getByRole("button",{name:"选择型号 "+model}).click();
  await picker.getByRole("button",{name:"添加型号",exact:true}).click();
  await picker.getByRole("button",{name:"完成"}).click();
  expect(directories).toBe(1);
 }else await navigate(true);
 const testButton=page.getByRole("button",{name:"测试模型",exact:true});
 await expect(testButton).toHaveCount(1);
 await expect(page.getByRole("button",{name:/^测试(图片编辑|图片生成|看图理解)$/})).toHaveCount(0);
 if(images){
  const edit=page.getByRole("region",{name:"图片编辑"}),generate=page.getByRole("region",{name:"图片生成"});
  await expect(testButton).toBeEnabled();
  await expect(testButton).toHaveAccessibleDescription(/按项计费.*单次和每分钟限额.*图片生成.*生成 1 张测试图.*图片编辑.*编辑 1 张测试图/);
  const blocked=openAI?/汇率.*70 点/:/尚未设置平台图片业务费用上限/;
  await expect(generate.getByText(blocked)).toBeVisible();
  if(openAI){
   const rates=/文字输入 US\$1\.25.*图片输入 US\$5.*图片输出 US\$20/;
   await expect(edit.getByText(rates)).toBeVisible();
   await expect(testButton).toHaveAccessibleDescription(/low.*单次预算 US\$0\.1。.*low.*单次预算 US\$0\.1。/);
   await page.getByRole("button",{name:"获取模型列表"}).click();
   const directory=page.getByRole("dialog");
   await expect(directory.getByText(rates)).toBeVisible();
   await page.keyboard.press("Escape");
   await expect(directory).toHaveCount(0);
   expect(directories).toBe(1);
  }else await expect(testButton).toHaveAccessibleDescription(/单次预算 ¥0\.7。.*单次预算 ¥0\.7。/);
  // Dev-mode remounts may repeat a read, only the selected model may be queried.
  expect(selectedModels).toContain(model);
  expect(quotes).toEqual([]);expect(writes).toEqual([]);
  await testButton.click();
  await expect(page.getByText(/测试成功.*图片生成/)).toBeVisible();
  await expect(page.getByText(/测试成功.*图片编辑/)).toBeVisible();
  await expect(generate.getByText("测试通过",{exact:true})).toBeVisible();
  await expect(edit.getByText(/测试通过.*待恢复参考价/)).toBeVisible();
  await expect(testButton).toBeDisabled();
  await expect(edit.getByRole("button",{name:/开放企业/})).toHaveCount(0);
  expect(tested).toEqual(["generation","editing"]);
  allowRecovery.resolve();
  await expect(edit.getByText("测试通过",{exact:true})).toBeVisible();
  expect(lookups).toEqual(["editing"]);
  expect(changes).toEqual([]);
  await edit.getByRole("button",{name:/设置开放企业/}).click();
  const selected=page.getByRole("checkbox",{name:/org-target/});
  await expect(page.getByRole("checkbox",{name:/outside-scope/})).toHaveCount(0);
  await selected.check();
  await page.getByRole("button",{name:"保存开放范围"}).click();
  await expect(edit.getByText(/已设置开放 1 家/)).toBeVisible();
  await expect(testButton).toBeDisabled();
  await expect(generate.getByRole("button",{name:/开放企业/})).toHaveCount(0);
  await expect(generate.getByText(blocked)).toBeVisible();
  expect(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth+1)).toBe(true);
  await page.screenshot({path:info.outputPath("image-capabilities-"+width+".png"),animations:"disabled",fullPage:true});
  await navigate();
  await edit.getByRole("button",{name:/调整开放企业/}).click();
  await expect(selected).toBeChecked();
  await selected.uncheck();
  await page.getByRole("button",{name:"保存开放范围"}).click();
  await expect(edit.getByRole("button",{name:/设置开放企业/})).toBeEnabled();
  expect(tested).toEqual(["generation","editing"]);expect(new Set(writes).size).toBe(2);
  expect(changes).toEqual([[tenant],[]]);expect(quotes).toEqual(writes);
  return;
 }
 await expect(testButton).toBeEnabled();
 expect(selectedModels).toContain(model);
 if(!registered)await expect(page.getByText(/参考价草稿.*输入 1\.5.*输出 6/)).toBeVisible();
 if(openAI)await expect(testButton).toHaveAccessibleDescription(/回复 OK.*看图理解.*识别 1 张测试图/);
 expect(quotes).toEqual([]);expect(writes).toEqual([]);
 await testButton.click();
 await expect(page.getByText(/结果待核实/)).toBeVisible();
 if(openAI)await expect(page.getByText(/看图理解未发送/)).toBeVisible();
 await expect(page.getByRole("dialog")).toHaveCount(0);
 expect(writes).toHaveLength(1);expect(reads).toEqual(writes);
 finished=true;
 await navigate();
 const recover=page.getByRole("button",{name:"查看测试结果",exact:true});
 await expect(recover).toBeVisible();
 await recover.click();
 await expect(page.getByText(/测试成功.*OK/)).toBeVisible();
 if(openAI){
  await expect(testButton).toHaveAccessibleDescription(/看图理解.*识别 1 张测试图/);
  await expect(testButton).not.toHaveAccessibleDescription(/测试会请模型回复 OK/);
 }else await expect(testButton).toBeDisabled();
 await expect(page.getByText(preset?/自动跟随官方参考价/:openAI?/缓存输入.*0\.075/:/参考价草稿.*输入 1\.5.*输出 6/)).toBeVisible();
 await expect(page.getByRole("button",{name:"选择开放企业"})).toHaveCount(0);
 expect(quotes).toEqual(writes);expect(reads).toEqual([writes[0],writes[0]]);
 expect(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth+1)).toBe(true);
 await page.screenshot({path:info.outputPath("platform-test-"+width+".png"),animations:"disabled"});
 if(!registered){
  await expect(page.getByRole("button",{name:"设置开放企业"})).toHaveCount(0);
  allowRecovery.resolve();
  await expect(page.getByText(/自动跟随官方参考价/)).toBeVisible();
  expect(lookups).toEqual(["text"]);
  await expect(testButton).toBeDisabled();
 }
 await navigate(true);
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
 expect(changes).toEqual([[tenant],[]]);expect(writes).toHaveLength(1);expect(quotes).toEqual(writes);
 expect(lookups).toEqual(registered?[]:["text"]);
 expect(directories).toBe(preset?1:0);
 expect(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth+1)).toBe(true);
 await page.screenshot({path:info.outputPath("platform-enterprise-"+width+".png"),animations:"disabled"});
});
