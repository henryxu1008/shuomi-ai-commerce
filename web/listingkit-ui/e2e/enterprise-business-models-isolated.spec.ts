import {createHash} from "node:crypto";
import {encode} from "@auth/core/jwt";
import {expect,test} from "@playwright/test";

const secret="codex-chat-compose-synthetic-ui-only";
test.skip(process.env.ENTERPRISE_BUSINESS_MODELS_FIXTURE!=="1"||process.env.AUTH_SECRET!==secret,"loopback synthetic enterprise settings only");

for(const mode of ["desktop","mobile","shared-chat"])test("separates enterprise model sources and keeps each use scoped: "+mode,async({page,context,baseURL},info)=>{
 const origin=baseURL!,path="/workbench/account/organization/model-route-pricing",api="/api/model-route-pricing";
 const salt="shuomi."+createHash("sha256").update(JSON.stringify([origin,"https://chat-compose.invalid","chat-compose-fixture"])).digest("hex").slice(0,32)+".session-token";
 const token=await encode({secret,salt,maxAge:600,token:{accessToken:"synthetic",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,identity:{tenantId:"org",userId:"user",userType:"zitadel",roles:[]}}});
 await context.addCookies([{name:salt,value:token,url:origin,httpOnly:true,sameSite:"Lax"}]);
 await page.setViewportSize(mode==="desktop"?{width:1440,height:950}:{width:390,height:844});

 const platformRef={id:"platform-model-test",version:"v10"},ownedRef={id:"enterprise-model-test",version:"v20"};
 const channel="openai-direct",model="same-model-v1";
 const price={unitVersion:"ai-micropoint-v1",priceVersion:"price-v1",fxVersion:"fx-v1",currency:"USD",cnyMicrosPerCurrencyUnit:7000000,model,channel,
  usageVersion:"test-units",rates:{inputText:1000000,cachedInputText:500000,inputImage:0,cachedInputImage:0,outputText:2000000,outputImage:0}};
 const platform={category:"text",reference:platformRef,channel,channelName:"平台 OpenAI",model,ready:true,source:"platform",billingMode:"platform_points",quote:"quote-platform",price};
 const own={category:"text",reference:ownedRef,channel,channelName:"团队 OpenAI",model,ready:true,source:"enterprise",billingMode:"usage_only",quote:"quote-owned"};
 const gaze=mode==="shared-chat"
  ?{category:"multimodal",reference:{id:"openai-mini",version:"approved-default-v1"},channel,model:"gpt-5.4-mini-2026-03-17",ready:false,reason:"VISION_CONSUMER_NOT_IMPLEMENTED"}
  :{category:"multimodal",reference:{id:"original-vision",version:"v1"},channel,channelName:"原图片账号",model:"original-vision-id",source:"platform",ready:false,reason:"PLATFORM_ACCESS_WITHDRAWN"};
 const draft={category:"image-generation",reference:{id:"image-test",version:"v1"},channel:"image-service",channelName:"插画服务",model:"image-test-id",source:"platform",ready:true,
  price:{...price,model:"image-test-id",channel:"image-service"}};
 const secondImage={...draft,reference:{id:"second-owned-image",version:"v2"},model:"enterprise-image-id",
  source:"enterprise",channelName:"企业图片账号",price:undefined};
 const selection={schemaVersion:2,unitVersion:"ai-micropoint-v1",text:platformRef,image:draft.reference,multimodal:gaze.reference};
 const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",channelInfo={connectionId,label:"团队 OpenAI",protocol:"chat-completions",credentialRevision:"1"};
 const chatProfile={connectionId,model:"chat-only-model",protocol:"chat-completions",ready:true};
 const channelRow={organizationId:"org",connectionId,provider:"openai",channel,region:"global",account:"default",revision:"1",enabled:true,keyPresent:true,
  registration:{organizationId:"org",connectionId,template:"openai-mini-v1",name:"团队 OpenAI",revision:"1"},
  models:[{id:ownedRef.id,version:ownedRef.version,model,category:"text"}],baseUrl:"https://api.openai.com/v1"};
 const writes:{name:string;body:unknown}[]=[];
 let imagePreviews=0;
 let current: typeof platform|typeof own=platform;
 let enterpriseRevision="r1",failDefault=false,limited=false,wrongSearch=false,searchChoice="platform",searchRevision=2;
 let purposeChoice:typeof platform|undefined;
 const shared={...own,model:"gpt-6-luna",configurationOnly:true};
 const chatPurpose={purpose:"commerce.goal.decision",category:"text",specified:true,current:shared,default:shared};
 const chatOptions=[...Array.from({length:4},(_,i)=>({...own,reference:{id:"other-"+i,version:"v1"},
  model:i===0?shared.model:"other-model-"+i,ready:false,quote:undefined,billingMode:undefined,reason:"OPEN_CONSUMER_MISSING"})),shared];
 const advisory=["product.research.decision","product.selection.decision"].map(purpose=>({purpose,category:"text",specified:false,current:own,default:own}));
 const purposes=()=>[
  ...(mode==="shared-chat"?[chatPurpose,...advisory]:[]),
  {purpose:"aiworkbench_chat_plan",category:"text",specified:false,current,default:current},
  {purpose:"product.title",category:"text",specified:!!purposeChoice,current:purposeChoice??current,default:current},
  {purpose:"product.content.default",category:"text",specified:true,current:own,default:current},
 ];
 const readContext={organizationId:"org",actorId:"user",memberId:"member",requestKey:""};
 const searchReads:string[]=[];
 await page.route("**/*",async route=>{
  const req=route.request(),url=new URL(req.url()),scope=url.pathname;
  if(url.origin!==origin)return route.abort();
  if(!scope.startsWith("/api/"))return route.continue();
  const json=(data:unknown,status=200)=>route.fulfill({status,contentType:"application/json",body:JSON.stringify(data)});
  if(mode==="shared-chat"&&req.method()==="GET"&&scope.startsWith(api+"/search/")){
   searchReads.push(scope);
   return json({code:"SEARCH_NOT_ENABLED"},503);
  }
  const key=req.headers()["idempotency-key"];
  if(scope==="/api/workbench/context")return json({user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",selectionRequired:false,
   aiWorkbenchAvailable:true,aiWorkbenchCommerceRouteState:mode==="shared-chat"?"SELECTED":undefined,aiWorkbenchPlanningReadiness:"AVAILABLE",organizations:[{id:"org",name:"企业模型验收样例",roles:["listingkit_admin"],permissions:limited?["workbench.ai.channels.manage","workbench.ai.credentials.manage"]:["workbench.agent.configure","workbench.ai.credentials.manage","workbench.ai.channels.manage","workbench.ai.connection.test","listingkit.platform_admin","listingkit.admin.write"]}]});
  if(req.method()==="POST"){
   const body=req.postDataJSON();
   if(scope.endsWith("/enterprise/validate")){
    imagePreviews++;
    expect(body).toEqual({selection:{...selection,text:ownedRef,image:secondImage.reference},expectedRevision:enterpriseRevision});
    return json({...body,preview:{ready:false,models:[current,gaze,secondImage]}});
   }
   writes.push({name:scope.slice(api.length),body});
   expect(key).toMatch(/^[a-f0-9-]{36}$/);
   expect(body.expectedMemberId).toBe("member");
   if(scope.endsWith("/enterprise/text-choice/select")){
    if(failDefault)return json({code:"CONFLICT"},409);
    expect(body.expectedRevision).toBe(enterpriseRevision);
    expect(body).toMatchObject({reference:ownedRef,quote:"quote-owned"});
    current=own;enterpriseRevision="r2";
    return json({...readContext,requestKey:key,revision:enterpriseRevision,reference:ownedRef,memberId:undefined});
   }
   if(scope.endsWith("/enterprise/model-purposes/select")){
    expect(body).toEqual({purpose:"product.title",expectedMemberId:"member",expectedRevision:enterpriseRevision,reference:platformRef,quote:"quote-platform"});
    purposeChoice=platform;enterpriseRevision="p2";
    return json({organizationId:"org",actorId:"user",requestKey:key,revision:enterpriseRevision,reference:platformRef,purpose:"product.title"});
   }
   if(scope.endsWith("/search/enterprise")){
    expect(body).toEqual({revision:searchRevision,source:"owned",expectedMemberId:"member"});
    searchChoice="owned";searchRevision++;
    return json({...readContext,requestKey:key,result:{revision:searchRevision,source:searchChoice}});
   }
   return json({code:"READ_ONLY"},403);
  }
  if(scope===api+"/enterprise")return json({status:"NEEDS_CONFIGURATION",revision:{id:enterpriseRevision,scope:{organizationId:"org",capability:"ai.models.enterprise"},
   parent:"NONE",schemaVersion:1,payload:{bindingId:"",credentialVersion:"",rates:{},sharedModels:{...selection,text:current.reference}},digest:"test-digest",
   actorId:"user",publishedAt:"2026-12-17T00:00:00Z",key:"test-fixture"},
   preview:{ready:false,models:[current,gaze,draft]},textChoiceEnabled:true,registeredChatEnabled:true,modelPurposesEnabled:true});
  if(scope.endsWith("/enterprise/text-choice"))return json({organizationId:"org",view:{revision:enterpriseRevision,current,options:[platform,own],purposes:purposeChoice?["aiworkbench_chat_plan"]:["product.title","aiworkbench_chat_plan"]}});
  if(scope.endsWith("/enterprise/registered-chat"))return json({organizationId:"org",view:{revision:"registered-1",current:chatProfile,models:[chatProfile],channels:[channelInfo]}});
  if(scope.endsWith("/enterprise/model-purposes"))return json({organizationId:"org",view:{revision:enterpriseRevision,rows:purposes(),options:[]}});
  if(scope.endsWith("/enterprise/model-purposes/options/commerce.goal.decision"))return json({organizationId:"org",view:{revision:enterpriseRevision,rows:[chatPurpose],options:chatOptions}});
  const decision=advisory.find(row=>scope.endsWith("/enterprise/model-purposes/options/"+row.purpose));
  if(decision)return json({organizationId:"org",view:{revision:enterpriseRevision,rows:[decision],options:[platform,own]}});
  if(scope.endsWith("/enterprise/model-purposes/options/product.title"))return json({organizationId:"org",view:{revision:enterpriseRevision,rows:[purposes()[1]],options:[platform,own]}});
  if(scope.endsWith("/enterprise/options"))return json({organizationId:"org",channels:[channel],models:[platform,own,gaze,draft,secondImage]});
  if(scope.endsWith("/search/enterprise"))return json({...readContext,organizationId:wrongSearch?"other":"org",result:{selection:{source:searchChoice,revision:searchRevision},options:[
   {source:"platform",name:"平台 Brave",available:true,limit:10},{source:"owned",name:"企业 Brave",available:true,limit:30},
  ]}});
  if(scope.endsWith("/search/owned-key"))return json({...readContext,result:{revision:1,keyPresent:true,enabled:true,updatedAt:"2026-12-17T00:00:00Z"}});
  if(scope.endsWith("/connections"))return json({organizationId:"org",canManage:false,connections:[]});
  if(scope.endsWith("/managed-channels"))return json({organizationId:"org",channels:[channelRow],bindings:[],bindingTemplates:[],
   canSave:true,canRename:true,canAttach:false,grsaiImageRegistration:false,toapisImageRegistration:false,modelQueryTargets:null,
   providerOperations:{directoryTemplates:[],directoryTarget:{connectionId,revision:"1"}}});
  return json({code:"NOT_FOUND"},404);
 });
 const row=(title:string)=>page.getByRole("row").filter({has:page.getByRole("rowheader",{name:new RegExp("^"+title)})});
 const fits=()=>expect.poll(()=>page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).toBe(true);
 if(mode==="shared-chat"){
  await page.goto(path+"?view=purposes");
  const vision=page.getByRole("button",{name:"修改图片理解模型"});
  for(const width of [1440,390]){
   await page.setViewportSize({width,height:844});
   await expect(vision).toContainText("尚未配置可用模型",{timeout:45000});
   await expect(vision).not.toContainText(/来源待确认|gpt-5|改选/);
   await vision.click();
   const editor=page.getByRole("dialog",{name:"更换默认图片理解模型"});
   await expect(editor).toContainText("请联系管理员");
   await expect(editor).not.toContainText(/来源待确认|费用待确认|原配置/);
   await fits();
   await page.keyboard.press("Escape");
   await expect(vision).toBeFocused();
   await expect(page.getByRole("button",{name:"全部 5"})).toBeVisible();
   await expect(page.getByRole("button",{name:/Chat 专项设置|设置任务规划/})).toHaveCount(0);
   await expect(page.getByRole("region",{name:"Chat · 普通聊天与经营任务"})).toContainText("文字技能跟随 Chat 模型");
   for(const title of ["市场调研","商品选品"]){
    const decision=page.getByRole("button",{name:"设置"+title});
    await decision.click();
    const detail=page.getByRole("dialog",{name:title+" · 选择模型"});
    await expect(detail.getByRole("radio",{name:/平台 OpenAI.*硕米点数扣除/})).toBeEnabled();
    await expect(detail.getByRole("radio",{name:/^团队 OpenAI.*不扣硕米点数/})).toBeEnabled();
    await fits();
    await detail.getByRole("button",{name:"取消",exact:true}).click();
    await expect(decision).toBeFocused();
   }
  }
  const open=page.getByRole("button",{name:/设置Chat/});
  await expect(open).toBeVisible({timeout:45000});
  await open.click();
  const modal=page.getByRole("dialog"),current=modal.getByRole("radio",{name:/当前指定/});
  await expect(current).toBeChecked();
  await expect(current).toHaveAccessibleName(/同名选项 2 · 可选/);
  await expect(modal.getByRole("radio",{name:/同名选项 1 · 仅有文本资格/})).toBeDisabled();
  await expect(modal.getByRole("radio",{disabled:true})).toHaveCount(4);
  const checkActions=async()=>{
   const cancel=modal.getByRole("button",{name:"取消",exact:true});
   await expect(cancel).toBeInViewport({ratio:1});
   // The controls can be in view while scrolling candidates still paint behind them.
   await expect.poll(()=>cancel.evaluate(button=>{
    const rect=button.getBoundingClientRect();
    return document.elementsFromPoint(rect.left+rect.width/2,rect.top+rect.height/2).some(el=>el.closest("fieldset"));
   })).toBe(false);
   await expect(modal.getByRole("button",{name:/^(恢复跟随企业文本模型|确认选择)$/})).toBeInViewport({ratio:1});
  };
  await modal.getByRole("radio",{name:/跟随企业文本模型.*gpt-6-luna/}).check();
  await expect(modal.getByRole("button",{name:"恢复跟随企业文本模型"})).toBeEnabled();
  await checkActions();
  await current.check();
  await expect(modal.getByText(/保存后将使用企业自有/)).toBeInViewport({ratio:1});
  await expect(modal.getByRole("button",{name:"确认选择"})).toBeDisabled();
  await checkActions();
  await modal.getByRole("button",{name:"取消",exact:true}).click();
  await expect(open).toBeFocused();
  await page.reload();
  await expect(open).toBeVisible();
  expect(searchReads).toEqual([]);
  await page.getByRole("navigation",{name:"默认模型设置"}).getByRole("link",{name:"联网搜索"}).click();
  await expect(page.getByText(/当前环境还没开通联网搜索。聊天/)).toBeVisible();
  await expect(page.getByRole("textbox",{name:/搜索密钥/})).toHaveCount(0);
  expect(writes).toEqual([]);
  return;
 }
 await page.goto(path);
 await expect(page.getByRole("heading",{name:"模型配置",exact:true})).toBeVisible({timeout:45000});
 const chat=row("普通聊天"),text=row("任务与文案"),vision=row("看图分析"),image=row("生图与图片编辑"),search=row("联网搜索");
 await expect(chat).toContainText("企业自有");
 await expect(chat).toContainText("企业向服务商付费，不扣硕米点数");
 await expect(text).toContainText("平台提供");
 await expect(text).toContainText("从企业的硕米点数扣除");
 await expect(vision).toContainText("原配置");
 await expect(vision).not.toContainText("已配置");
 await expect(image).toContainText("费用待确认");
 await expect(search).toContainText("平台提供");
 await expect(search).toContainText("费用待确认");
 await fits();
 await page.screenshot({path:info.outputPath("business-use.png"),animations:"disabled"});

 await chat.getByRole("button",{name:"选择普通聊天模型"}).click();
 let dialog=page.getByRole("dialog",{name:"选择普通聊天模型"});
 await expect(dialog).toContainText("单独指定自有账号后，普通聊天优先使用该账号");
 await expect(dialog).not.toContainText(model);
 await dialog.getByRole("button",{name:"取消"}).click();

 const textButton=text.getByRole("button",{name:"切换文本模型"});
 await textButton.click();
 dialog=page.getByRole("dialog",{name:"切换企业文本模型"});
 const found=dialog.getByRole("radio");
 await expect(found).toHaveCount(2);
 const inPlatform=dialog.getByRole("region",{name:"平台已开放"}).getByRole("radio");
 const inOwn=dialog.getByRole("region",{name:"企业自有"}).getByRole("radio");
 await inPlatform.check();
 await expect(dialog).toContainText("从企业的硕米点数扣除");
 await inOwn.check();
 await expect(inPlatform).not.toBeChecked();
 await expect(dialog).toContainText("跟随默认的用途会随之切换，单独指定的用途不变");
 await expect(dialog).toContainText("只影响该业务");
 await page.screenshot({path:info.outputPath("choose-source.png"),animations:"disabled"});
 await dialog.getByRole("button",{name:"取消"}).click();
 await expect(textButton).toBeFocused();
 expect(writes).toHaveLength(0);
 await textButton.click();
 await inOwn.check();
 failDefault=true;
 await dialog.getByRole("button",{name:"确认切换"}).click();
 await expect(dialog.getByRole("status")).toContainText(/变化|重新读取/);
 expect(writes).toHaveLength(1);
 expect(current).toBe(platform);
 await dialog.getByRole("button",{name:"重新读取可选渠道"}).click();
 failDefault=false;
 await textButton.click();
 await inOwn.check();
 await dialog.getByRole("button",{name:"确认切换"}).click();
 await expect(dialog).toHaveCount(0);
 await expect(text).toContainText("企业向服务商付费，不扣硕米点数");
 await page.reload();
 await expect(text).toContainText("团队 OpenAI");
 await expect(chat).toContainText("chat-only-model");
 const shortcut=page.locator("#console-main").getByRole("link",{name:"按业务选模型",exact:true});
 await expect(shortcut).toContainText("2 项跟随默认 · 2 项单独指定");
 await expect(page.getByRole("heading",{name:/企业自有渠道/})).toBeVisible();
 await shortcut.click();
 await expect(page.getByRole("heading",{name:"默认模型",exact:true})).toBeVisible();
 const changeDefault=page.getByRole("button",{name:"修改企业默认文本模型"});
 await changeDefault.click();
 await dialog.getByRole("button",{name:"取消"}).click();
 await expect(changeDefault).toBeFocused();
 await fits();
 await page.screenshot({path:info.outputPath("purposes.png"),animations:"disabled"});
 const findPurpose=page.getByRole("searchbox",{name:"搜索业务用途或模型"});
 await findPurpose.fill("no-such-purpose");
 await page.getByRole("button",{name:"查看全部用途"}).click();
 await expect(findPurpose).toHaveValue("");
 await expect(page.getByRole("searchbox",{name:"搜索业务用途或模型"})).toBeVisible();
 await expect(page.getByRole("button",{name:/^设置(商品标题优化|商品处理|生成商品标题)$/})).toHaveCount(0);
 const product=page.getByRole("button",{name:"设置商品标题",exact:true});
 await expect(product).toContainText("跟随");
 await product.click();
 dialog=page.getByRole("dialog",{name:"商品标题 · 选择模型"});
 await expect(dialog.getByRole("radio",{name:/跟随企业设置.*团队 OpenAI/})).toBeChecked();
 await dialog.getByRole("region",{name:"平台已开放"}).getByRole("radio").check();
 await expect(dialog.getByRole("button",{name:"确认指定"})).toBeEnabled();
 await fits();
 await dialog.getByRole("button",{name:"取消"}).click();
 await expect(product).toBeFocused();
 await product.click();
 dialog=page.getByRole("dialog",{name:/标题.*选择模型/});
 await dialog.getByRole("region",{name:"平台已开放"}).getByRole("radio").check();
 await expect(dialog).toContainText("标题优化和单独生成标题共用此设置");
 await dialog.getByRole("button",{name:"确认指定"}).click();
 await expect(dialog).toHaveCount(0);
 await expect(product).toContainText("单独指定");
 await expect(page.getByRole("region",{name:"组合生成商品文案"})).toHaveCount(0);
 await expect(page.getByRole("region",{name:"商品内容智能体默认模型"})).toContainText("团队 OpenAI");
 await page.goto(path);
 await expect(text).toContainText("企业自有");
 expect(purposeChoice).toBe(platform);
 expect(writes.map(item=>item.name)).toEqual(["/enterprise/text-choice/select","/enterprise/text-choice/select","/enterprise/model-purposes/select"]);

 await search.getByRole("button",{name:"选择搜索服务"}).click();
 dialog=page.getByRole("dialog",{name:"选择搜索服务"});
 await dialog.getByRole("combobox").selectOption("owned");
 await expect(dialog).toContainText("只更改联网搜索。企业自有 · 费用待确认。");
 await dialog.getByRole("button",{name:"保存选择"}).click();
 await expect(dialog).toHaveCount(0);
 await expect(search).toContainText("企业 Brave");

 await image.getByRole("button",{name:"更换默认商品图片模型"}).click();
 const imageDialog=page.getByRole("dialog",{name:"更换默认商品图片模型"});
 const imageSelector=imageDialog.getByRole("combobox",{name:"商品图片模型"});
 await expect(imageSelector.locator('optgroup[label="企业自有"]')).toHaveCount(1);
 await imageSelector.selectOption(secondImage.reference.id+"/"+secondImage.reference.version);
 await imageDialog.getByRole("button",{name:"检查并预览"}).click();
 await expect(imageDialog.getByRole("heading",{name:"确认企业模型配置"})).toBeVisible();
 await expect(imageDialog.getByText("企业自有 · 费用待确认",{exact:true}).last()).toBeVisible();
 await imageDialog.getByRole("button",{name:"取消更改"}).click();
 await expect(imageDialog.getByRole("heading",{name:"确认企业模型配置"})).toHaveCount(0);
 await imageDialog.getByRole("button",{name:"关闭更换默认商品图片模型"}).click();
 expect(imagePreviews).toBe(1);
 await expect(image).toContainText("image-test-id");
 wrongSearch=true;
 await page.reload();
 await expect(search).not.toContainText("企业 Brave");
 await expect(search).toContainText("待确认");
 wrongSearch=false;

 await page.goto(path+"?view=providers");
 await expect(page.getByRole("heading",{name:"提供方",exact:true})).toBeVisible();
 await expect(page.getByRole("link",{name:"管理模型",exact:true})).toHaveCount(0);
 await page.getByRole("button",{name:/团队 OpenAI/}).click();
 await expect(page.getByRole("heading",{name:"团队 OpenAI",exact:true})).toBeVisible();
 await expect(page.getByRole("button",{name:"获取型号",exact:true})).toBeVisible();
 await expect(page.getByRole("button",{name:"配置检查",exact:true})).toBeVisible();
 await expect(page.getByRole("link",{name:"管理型号与能力",exact:true})).toHaveCount(0);
 await page.screenshot({path:info.outputPath("service-account.png"),animations:"disabled"});
 await page.getByRole("button",{name:"返回提供方",exact:true}).click();
 await page.getByRole("link",{name:"管理企业 Brave 搜索账号"}).click();
 await expect(page.getByRole("heading",{name:"企业 Brave 搜索账号",exact:true})).toBeVisible();
 await expect(page.getByRole("button",{name:"选择搜索服务"})).toHaveCount(0);
 limited=true;
 await page.goto(path);
 await expect(page.getByRole("heading",{name:"模型配置",exact:true})).toHaveCount(0);
 await expect(page.getByRole("heading",{name:/企业自有渠道/})).toBeVisible();
 await fits();
 expect(writes.map(item=>item.name)).toEqual(["/enterprise/text-choice/select","/enterprise/text-choice/select","/enterprise/model-purposes/select","/search/enterprise"]);
});
