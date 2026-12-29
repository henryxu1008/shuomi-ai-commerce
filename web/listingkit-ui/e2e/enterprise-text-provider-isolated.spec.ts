import {createHash} from "node:crypto";
import {encode} from "@auth/core/jwt";
import {expect,test} from "@playwright/test";

const secret="codex-chat-compose-synthetic-ui-only";
test.skip(process.env.ENTERPRISE_BUSINESS_MODELS_FIXTURE!=="1"||process.env.AUTH_SECRET!==secret,"isolated synthetic enterprise only");

for(const mode of ["vision","images","text"])for(const width of [1440,390])test((mode==="vision"?"enterprise vision default from verified provider":mode==="images"?"enterprise OpenAI images and spend stop":"enterprise text directory, manual testing and rotation")+", width "+width,async({page,context,baseURL},info)=>{
 const images=mode==="images",vision=mode==="vision";
 const origin=baseURL!,path="/workbench/account/organization/model-route-pricing",api="/api/model-route-pricing";
 expect(new URL(origin).hostname).toBe("127.0.0.1");
 const salt="shuomi."+createHash("sha256").update(JSON.stringify([origin,"https://chat-compose.invalid","chat-compose-fixture"])).digest("hex").slice(0,32)+".session-token";
 const token=await encode({secret,salt,maxAge:600,token:{accessToken:"synthetic",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,identity:{tenantId:"org",userId:"user",userType:"zitadel",roles:[]}}});
 await context.addCookies([{name:salt,value:token,url:origin,httpOnly:true,sameSite:"Lax"}]);
 await page.setViewportSize({width,height:width===390?844:950});
 const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",model=images?"fixture-image-model":"gpt-4.1-2025-04-14",version="draft-1";
 const imageTokens={textInput:1250000,imageInput:5000000,imageOutput:20000000};
 const scope={organizationId:"org",actorId:"user",memberId:"member"};
 const registration={organizationId:"org",connectionId,template:"openai-mini-v1",name:"OpenAI 官方 · 企业样例",revision:"1"};
 const connection={organizationId:"org",connectionId,registration,provider:"openai",channel:"openai-direct",region:"global",
  account:"运营团队",enabled:true,keyPresent:true,revision:"1",models:[],baseUrl:"https://api.openai.com/v1"};
 const managed=api+"/managed-channels",base=managed+"/"+connectionId;
 const directories:string[]=[],offers:string[]=[],tests:string[]=[],unexpected:string[]=[];
 const lookups:string[]=[],plans:string[]=[],allowRecovery=Promise.withResolvers<void>();
 const recover=images?"generation":"text";
 const pending=()=>tests.length===1&&connection.revision==="1"&&!lookups.length;
 const rate={currency:"USD",inputText:2000000,outputText:8000000,cachedInputText:500000};
 let created=vision,added=vision,ready=false,multiple=false;
 const other="fixture-text-only";
 const selected={category:"multimodal",channel:connection.channel,model,channelName:registration.name,ready:true,source:"enterprise",billingMode:"usage_only",sourceVersion:version,quote:"a".repeat(64),
  reference:{id:"um-vision-self",version:"vision-v1-"+connectionId+".media-1234"}};
 const published={...selected,source:"platform",channelName:"平台自营",billingMode:"platform_points",sourceVersion:undefined,quote:"b".repeat(64),
  reference:{id:"vision-platform",version:"vision-v1-uc-11111111-fdb7-8c55-9fa6-c7c16c0048d1.media-555"},
  price:{channel:connection.channel,model,unitVersion:"ai-micropoint-v1",fxVersion:"fx",priceVersion:"rates",currency:"USD",usageVersion:"tokens",
   cnyMicrosPerCurrencyUnit:7000000,rates:{inputText:1000000,cachedInputText:0,inputImage:1000000,cachedInputImage:0,outputText:3000000,outputImage:0}}};
 const previews:string[]=[];
 await page.route("**/*",async route=>{
  const req=route.request(),url=new URL(req.url()),target=url.pathname;
  if(url.origin!==origin)return route.abort();
  if(!target.startsWith("/api/"))return route.continue();
  const json=(data:unknown)=>route.fulfill({json:data});
  const requestKey=req.headers()["idempotency-key"];
  if(target==="/api/workbench/context")return json({user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",selectionRequired:false,
   aiWorkbenchAvailable:true,aiWorkbenchPlanningReadiness:"AVAILABLE",organizations:[{id:"org",name:"企业样例",roles:["listingkit_admin"],
    permissions:["workbench.agent.configure","workbench.ai.credentials.manage","workbench.ai.channels.manage","workbench.ai.connection.test"]}]});
  if(target===api+"/enterprise")return json({status:"UNCONFIGURED",revision:null,preview:null,textChoiceEnabled:true,modelPurposesEnabled:true});
  if(vision&&target===api+"/enterprise/model-purposes")return json({organizationId:"org",view:{revision:"NONE",options:[],
   rows:[{purpose:"aiworkbench_chat_image_question",category:"multimodal",specified:false}]}});
  if(vision&&target===api+"/enterprise/text-choice")return json({organizationId:"org",view:{revision:"NONE",options:[],purposes:["aiworkbench_chat_plan"]}});
  if(vision&&target===api+"/enterprise/options")return json({organizationId:"org",channels:[connection.channel],models:[published,selected]});
  if(vision&&target===api+"/enterprise/validate"){
   const {expectedRevision,selection,visionQuote}=req.postDataJSON();
   const choice=width===390?published:selected;
   expect(req.postDataJSON()).toEqual({expectedRevision:"NONE",selection:{schemaVersion:2,unitVersion:"ai-micropoint-v1",multimodal:choice.reference},visionQuote:choice.quote});
   previews.push(visionQuote);
   return json({expectedRevision,selection,preview:{ready:false,models:[choice]}});
  }
  if(target===api+"/connections")return json({organizationId:"org",canManage:true,connections:created?[connection]:[]});
  if(target===managed)return json({organizationId:"org",channels:created?[connection]:[],bindings:[],bindingTemplates:[],
   canSave:true,canRename:true,canAttach:true,modelQueryTargets:null,textProviders:created?{[connectionId]:{
    pendingAbilityPrices:pending()?[{model,modelVersion:version,abilities:[recover]}]:undefined,
    currency:"USD",maxCostMicros:10000,revision:added?version:"NONE",canRegister:true,models:added?[
     {model,version,credentialRevision:"1",ready:vision||ready,abilities:vision?["text","vision"]:undefined},
     ...(multiple?[{model:other,version,credentialRevision:"1",ready:false,abilities:["text"]}]:[]),
    ]:[]}}:undefined});
  if(target===managed+"/create"){
   expect(req.postDataJSON()).toEqual({expectedMemberId:"member",input:{template:registration.template,name:registration.name,account:connection.account,apiKey:"synthetic-key"}});
   created=true;return json({...scope,requestKey,result:{registration,connection}});
  }
  if(target===base+"/text-directory"){
   directories.push(connection.revision);
   expect(req.postDataJSON()).toEqual({expectedRevision:connection.revision,expectedMemberId:"member"});
   return json({...scope,connectionId,expectedRevision:connection.revision,result:{status:"listed",checkedAt:new Date().toISOString(),
    models:[images?{model,abilities:["generation","editing"],imageTokens}:{model,rate}]}});
  }
  if(target===base+"/abilities"){
   expect(req.method()).toBe("GET");
   if(multiple&&url.searchParams.get("model")===other)
    return json({...scope,connectionId,credentialRevision:connection.revision,model:other,modelVersion:version,text:true,revision:"NONE",abilities:[]});
   expect(url.searchParams.get("model")).toBe(model);
   expect(req.headers()["x-expected-member-id"]).toBe(scope.memberId);
   if(url.searchParams.has("recover")){
    expect(pending()).toBe(true);
    expect(Object.fromEntries(url.searchParams)).toEqual({model,modelVersion:version,credentialRevision:"1",recover});
    await allowRecovery.promise;
    lookups.push(recover);
    return json({...scope,connectionId,model,modelVersion:version,credentialRevision:"1",ability:recover,status:"current"});
   }
   return json({...scope,connectionId,credentialRevision:connection.revision,model,modelVersion:version,text:!images,revision:"NONE",
    ...vision?{textRate:rate}:{},
    ...ready?pending()?{textPricePending:true}:{textRate:rate}:{},
    abilities:vision?[{ability:"vision",currency:"USD",inputText:1000000,outputText:3000000,verified:true,organizations:[]}]:images?["generation","editing"].map(ability=>pending()&&ability==="generation"?
     {ability,verified:false,reason:"price-missing",pricePending:true,organizations:[]}:
     ({ability,verified:tests.length===1&&ability==="generation",
     organizations:[],currency:"USD",imageTokens,reason:tests.length===2?"image-spend-stopped":undefined})):[]});
  }
  if(target===base+"/text-drafts"){
   expect(req.postDataJSON()).toEqual({expectedRevision:"NONE",expectedCredentialRevision:"1",expectedMemberId:"member",model});
   added=true;return json({...scope,requestKey,result:{connectionId,model,version,credentialRevision:"1"}});
  }
  if(target===base+"/text-test"){
   const ability=images?tests.length?"editing":"generation":undefined;
   const result={connectionId,model,modelVersion:version,credentialRevision:connection.revision,ability};
   expect(req.headers()["x-expected-member-id"]).toBe("member");
   if(req.method()==="GET"){
    expect(url.searchParams.get("model")).toBe(model);
    expect(url.searchParams.get("ability")).toBe(ability??null);
    plans.push(ability??"text");
    // The first edit quote loses pricing. It must not dispatch, and a
    // subsequent click must skip the already successful generation.
    if(ability==="editing"&&plans.length===2)return json({...scope,result:{...result,status:"unavailable",reason:"price-missing"}});
    offers.push(url.searchParams.get("offerKey")!);
    return json({...scope,result:{...result,status:"ready",offer:{modelVersion:version,id:"oaip-offer-a2ff6319-fdb7-8c55-9fa6-c7c16c0048d1",
     quoteToken:"1".repeat(19)+"."+"2".repeat(19)+"."+"a".repeat(64),quoteExpires:new Date(Date.now()+30000).toISOString()}}});
   }
   expect(requestKey).toBe(offers.at(-1));
   expect(req.postDataJSON()).toMatchObject({expectedMemberId:"member",model,credentialRevision:connection.revision,modelVersion:version});
   tests.push(requestKey);
   if(images){
    expect(req.postDataJSON().ability).toBe(ability);
    return json({...scope,requestKey,result:{...result,currency:"USD",...tests.length===1?{status:"verified",costMicros:10250,images:1}:
     {status:"failed",costMicros:100001,reason:"probe_image_budget_exceeded"}}});
   }
   ready=true;
   return json({...scope,requestKey,result:{...result,status:"verified",currency:"USD",costMicros:80,usage:{input:17,output:2,total:19},response:"OK"}});
  }
  if(target===api+"/connections/"+connectionId+"/commands"){
   expect(req.postDataJSON()).toEqual({action:"set-key",expectedMemberId:"member",expectedRevision:"1",apiKey:"synthetic-next"});
   connection.revision="2";ready=false;
   return json({receipt:{organizationId:"org",actorId:"user",connectionId,requestKey,expectedRevision:"1",action:"set-key",connection}});
  }
  if(req.method()==="POST")unexpected.push(target);
  return route.fulfill({status:404,json:{code:"NOT_FOUND"}});
 });
 const button=(name:string)=>page.getByRole("button",{name,exact:true});
 const screenshot=async(name:string)=>{
  expect(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1)).toBe(true);
  await page.screenshot({path:info.outputPath(name+".png"),fullPage:true});
 };
 if(vision){
  await page.goto(path+"?view=provider-models&providerChannel="+connectionId);
  const useModel=page.getByRole("link",{name:"设为默认图片理解模型"});
  await expect(useModel).toBeVisible({timeout:45000});
  await screenshot("verified-vision");
  const account=page.getByRole("combobox",{name:"选择企业渠道"});
  const picture=page.getByRole("region",{name:"看图理解"});
  await expect(picture).toBeVisible();
  // The only model should use the entire workspace, not start after an empty list.
  expect((await picture.boundingBox())!.x).toBeLessThan((await account.boundingBox())!.x+40);
  await expect(page.getByText(/固定 Mini 单独关联/)).toHaveCount(0);
  await expect(picture).toContainText("测试通过");
  await expect(picture).toContainText("US$1");
  const text=page.getByRole("region",{name:"文本生成"});
  await expect(text).toContainText("暂不能设为企业默认文本模型");
  await expect(text).toContainText("文字参考价");
  await expect(button("测试模型")).toBeDisabled();
  await expect(page.getByRole("group",{name:"已添加的型号"})).toHaveCount(0);
  await useModel.click();
  const panel=page.getByRole("region",{name:"图片理解"});
  const select=panel.getByRole("combobox");
  await expect(select).toHaveValue(selected.reference.id+"/"+selected.reference.version);
  await expect(panel).toContainText("企业向服务商付费");
  await screenshot("vision-confirm");
  if(width===390){
   await select.selectOption(published.reference.id+"/"+published.reference.version);
   await expect(panel).toContainText("平台自营");
   await expect(panel).toContainText("点数");
  }
  expect(previews).toEqual([]);
  await button("检查并预览").click();
  await expect(button("确认保存图片模型")).toBeEnabled();
  await screenshot("vision-preview");
  await button("取消更改").click();
  await expect(button("确认保存图片模型")).toHaveCount(0);
  await expect(button("检查并预览")).toHaveCount(0);
  expect(previews).toEqual([width===390?published.quote:selected.quote]);

  multiple=true;
  await page.goto(path+"?view=provider-models&providerChannel="+connectionId);
  const list=page.getByRole("group",{name:"已添加的型号"});
  const chooseOther=list.getByRole("button",{name:new RegExp(other)});
  await chooseOther.click();
  await expect(chooseOther).toHaveAttribute("aria-pressed","true");
  const detail=page.getByRole("article",{name:other});
  await expect(detail).toBeVisible();
  await expect(useModel).toHaveCount(0);
  const left=(await list.boundingBox())!,right=(await detail.boundingBox())!;
  if(width===390)expect(left.y+left.height).toBeLessThanOrEqual(right.y+1);
  else expect(left.x+left.width).toBeLessThanOrEqual(right.x+1);
  await screenshot("multiple-models");
  const search=page.getByRole("searchbox",{name:"查找已添加模型"});
  await search.fill(model);
  await expect(chooseOther).toHaveCount(0);
  await expect(useModel).toBeVisible();
  await search.clear();
  await page.getByRole("button",{name:/^看图理解/}).click();
  await expect(chooseOther).toHaveCount(0);
  await expect(useModel).toBeVisible();
  await page.getByRole("link",{name:"管理渠道与密钥"}).click();
  await expect(page.getByText(/固定 Mini 单独关联/)).toBeVisible();
  expect([...unexpected,...offers,...tests,...directories]).toEqual([]);
  return;
 }
 await page.goto(path+"?view=providers");
 await button("添加提供方").click({timeout:60000});
 await page.getByRole("button",{name:/OpenAI 官方/}).click();
 await page.getByLabel("账号备注（选填）").fill(connection.account);
 await page.getByLabel("服务密钥",{exact:true}).fill("synthetic-key");
 await button("保存并继续").click();
 await expect(page.getByText(images?/文字输入 US\$1\.25.*图片输入 US\$5.*图片输出 US\$20/:/USD \/ 百万 token/)).toBeVisible();
 await screenshot("directory");
 await button("选择型号 "+model).click();
 await button("添加型号").click();
 const testButton=button("测试模型");
 await expect(testButton).toHaveCount(1);
 await expect(page.getByRole("button",{name:/^测试(图片生成|图片编辑|看图理解)$/})).toHaveCount(0);
 if(images){
  await expect(testButton).toBeEnabled();
  await expect(testButton).toHaveAccessibleDescription(/企业直接.*不扣企业点数.*图片生成.*low.*单次预算 US\$0\.1。.*图片编辑.*low.*单次预算 US\$0\.1。/);
  await expect(page.getByRole("button",{name:/开放企业/})).toHaveCount(0);
  expect(offers).toEqual([]);
  await testButton.click();
  await expect(page.getByText(/测试成功.*图片生成/)).toBeVisible();
  await expect(page.getByText(/图片编辑.*未发送/)).toBeVisible();
  await expect(page.getByText(/测试通过.*待恢复参考价/)).toBeVisible();
  await expect(page.getByText(/本企业.*原创图案.*选用/)).toHaveCount(0);
  expect(plans).toEqual(["generation","editing"]);
  expect(tests).toHaveLength(1);
  allowRecovery.resolve();
  await expect(page.getByText(/本企业.*原创图案.*选用/)).toBeVisible();
  await expect(page.getByText(/本企业.*商品图.*选用/)).toHaveCount(0);
  await expect(testButton).toHaveAccessibleDescription(/编辑 1 张测试图/);
  await expect(testButton).not.toHaveAccessibleDescription(/生成 1 张测试图/);
  expect(lookups).toEqual(["generation"]);
  await screenshot("owned-generation");
  await testButton.click();
  await expect(page.getByText(/测试失败.*超.*US\$0\.100001/)).toBeVisible();
  await expect(testButton).toBeDisabled();
  await expect(testButton).toHaveAccessibleDescription(/图片生成.*暂停.*图片编辑.*暂停/);
  await screenshot("owned-stopped");
  await page.reload();
  await expect(testButton).toBeDisabled();
  await expect(testButton).toHaveAccessibleDescription(/图片生成.*暂停.*图片编辑.*暂停/);
  await expect(page.getByText(/本企业.*原创图案.*选用/)).toHaveCount(0);
  expect(directories).toEqual(["1"]);
  expect(tests).toHaveLength(2);
  expect(plans).toEqual(["generation","editing","editing"]);
  expect(lookups).toEqual(["generation"]);
  expect(tests).toEqual(offers);
  expect(unexpected).toEqual([]);
  return;
 }
 await expect(button("测试模型")).toBeEnabled();
 const useModel=page.getByRole("link",{name:"按业务选用"});
 await expect(useModel).toHaveCount(0);
 expect(offers).toEqual([]);
 await button("测试模型").click();
 await expect(page.getByText(/测试成功/)).toBeVisible();
 const textSection=page.getByRole("region",{name:"文本生成"});
 await expect(textSection.getByText("已验证",{exact:true})).toBeVisible();
 await expect(textSection.getByText(/文字参考价待更新/)).toBeVisible();
 await expect(testButton).toBeDisabled();
 allowRecovery.resolve();
 await expect(page.getByText(/文字参考价.*USD.*输入 2.*输出 8.*缓存输入 0\.5/)).toBeVisible();
 expect(lookups).toEqual(["text"]);
 await expect(useModel).toHaveAttribute("href",/view=purposes/);
 await screenshot("verified");
 await page.reload();
 await expect(useModel).toBeVisible();
 expect(directories).toEqual(["1"]);
 await button("更换服务密钥").click();
 await page.getByLabel("新的服务密钥").fill("synthetic-next");
 await button("确认保存密钥").click();
 await expect(page.getByText("密钥已变更，请重新测试。")).toBeVisible();
 await expect(page.getByText(/USD \/ 百万 token/)).toBeVisible();
 await expect(useModel).toHaveCount(0);
 await expect(page.getByText(connection.account,{exact:true})).toBeVisible();
 await screenshot("rotated");
 expect(directories).toEqual(["1","2"]);
 expect(tests).toHaveLength(1);
 expect(tests).toEqual(offers);
 await button("测试模型").click();
 await expect(useModel).toBeVisible();
 expect(tests).toHaveLength(2);
 expect(tests).toEqual(offers);
 expect(tests[0]).not.toBe(tests[1]);
 expect(lookups).toEqual(["text"]);
 expect(unexpected).toEqual([]);
});
