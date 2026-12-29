import {createHash} from "node:crypto";
import {encode} from "@auth/core/jwt";
import {expect,test} from "@playwright/test";

const secret="codex-chat-compose-synthetic-ui-only";
test.skip(process.env.MODEL_SETTINGS_UI_FIXTURE!=="1"||process.env.AUTH_SECRET!==secret,"requires an isolated synthetic UI fixture");

for (const mode of ["desktop","mobile"]) test("model settings workspace navigation: "+mode,async({page,context,baseURL},info)=>{
 test.setTimeout(90000);
 const origin=baseURL!;
 const name="shuomi."+createHash("sha256").update(JSON.stringify([origin,"https://chat-compose.invalid","chat-compose-fixture"])).digest("hex").slice(0,32)+".session-token";
 const token=await encode({secret,salt:name,maxAge:600,token:{accessToken:"synthetic-model-settings",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,identity:{tenantId:"org",userId:"user",userType:"zitadel",roles:[]}}});
 await context.addCookies([{name,value:token,url:origin,httpOnly:true,sameSite:"Lax"}]);
 await page.setViewportSize(mode==="desktop"?{width:1440,height:960}:{width:390,height:844});
 const path="/workbench/account/organization/model-route-pricing";
 const model={category:"text",reference:{id:"fixture-model",version:"v1"},channel:"openai-direct",channelName:"Fixture OpenAI",model:"fixture-mini",ready:false,reason:"OFFICIAL_PRICE_MISSING"};
 const editor={category:"image-generation",reference:{id:"fixture-edit",version:"v1"},channel:"openai-direct",
  channelName:"Fixture OpenAI",model:"fixture-editor",ready:true,source:"enterprise",billingMode:"usage_only"};
 const editing={purpose:"product.image.manual",category:"image-generation",specified:false,current:editor,default:editor};
 const base={purpose:"product.content.default",category:"text",current:model,default:model,specified:false};
 const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",organizationId="platform-model-channel-owner";
 const connection={organizationId,connectionId,provider:"openai",channel:"openai-direct",region:"global",account:"default",revision:"1",enabled:true,keyPresent:true,models:[],baseUrl:"https://api.openai.com/v1",registration:{organizationId,connectionId,template:"openai-mini-v1",name:"Fixture OpenAI",revision:"1"}};
 const writes:string[]=[];
 let directoryReads=0;
 let providerAdmin=false;
 let limited=false,wrongScope=false,detailCase=false,inspectorOnly=false;
 const bindingId="um-92ff6319-fdb7-5c55-9fa6-c7c16c0048d2";
 const secondId="uc-52ff6319-fdb7-4c55-9fa6-c7c16c0048d2";
 const active={category:"text",reference:{id:bindingId,version:"v1"},channel:"openai-direct",channelName:"运营团队 · OpenAI",
  model:"gpt-5.4-mini-2026-03-17",ready:true,source:"enterprise",billingMode:"usage_only",quote:"only-this-quote"};
 const own={...connection,organizationId:"org",account:"设计团队",registration:{...connection.registration,organizationId:"org",name:"运营团队 · OpenAI"}};
 const image={...own,connectionId:secondId,provider:"grsai",channel:"grsai-product-image",baseUrl:"https://grsaiapi.com",
  registration:{...own.registration,name:"设计团队 · GRSai",template:"grsai-product-image-v1",connectionId:secondId}};
 const setups=[
  ["platform-grsai-text-setup-v1","GRSai 文本","grsai","global","https://grsaiapi.com/v1",secondId],
  ["platform-bailian-text-setup-v1","阿里云百炼","bailian","cn-beijing","https://example-workspace.cn-beijing.maas.aliyuncs.com/compatible-mode/v1",connectionId],
 ].map(([template,label,provider,region,baseUrl,id])=>({revision:"NONE",connection:{...connection,connectionId:id,channel:template,provider,region,baseUrl,
  registration:{...connection.registration,connectionId:id,name:label,template}}}));
 await page.route("**/*",async route=>{
  const req=route.request(),url=new URL(req.url()),path=url.pathname;
  if(url.origin!==origin)return route.abort();
  if(!path.startsWith("/api/"))return route.continue();
  const json=(body:unknown,status=200)=>route.fulfill({status,contentType:"application/json",body:JSON.stringify(body)});
  if(detailCase&&!wrongScope&&!limited&&path==="/api/model-route-pricing/managed-channels/"+connectionId+"/model-directory"&&req.method()==="POST"){
   expect(req.postDataJSON()).toEqual({expectedMemberId:"member",expectedRevision:"1"});
   directoryReads++;
   return json({organizationId:"org",actorId:"user",memberId:"member",connectionId,expectedRevision:"1",
    result:{status:"listed",checkedAt:new Date().toISOString(),models:[active.model,"gpt-image-2.6-flare","gpt-5.3-codex"]}});
  }
  if(req.method()!=="GET"){writes.push(path);return json({code:"READ_ONLY"},403)}
  if(path==="/api/workbench/context")return json({user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",selectionRequired:false,organizations:[{id:"org",name:"Synthetic",roles:["listingkit_admin"],permissions:inspectorOnly?["workbench.ai.credentials.manage","workbench.ai.channels.manage","workbench.ai.connection.test"]:limited?["workbench.agent.configure"]:["workbench.agent.configure","workbench.ai.credentials.manage","workbench.ai.channels.manage","workbench.ai.connection.test","listingkit.platform_admin","listingkit.admin.write"]}]});
  if(path==="/api/model-route-pricing/enterprise")return json({status:"UNCONFIGURED",revision:null,preview:null,modelPurposesEnabled:true,textChoiceEnabled:true,imageDefaultsEnabled:true});
  if(path.endsWith("/enterprise/options"))return json({organizationId:"org",channels:["openai-direct"],models:[model,editor,{...model,category:"multimodal"}]});
  if(path.endsWith("/enterprise/text-choice"))return json({organizationId:"org",view:{revision:"NONE",options:[active]}});
  if(path.endsWith("/enterprise/model-purposes"))return json({organizationId:"org",view:{revision:"NONE",rows:[base,{...base,purpose:"product.content.title",specified:true},
   {purpose:"image.generation.default",category:"image-generation",specified:false},
   editing],options:[]}});
  if(path.endsWith("/enterprise/model-purposes/options/product.image.manual"))return json({organizationId:"org",view:{revision:"NONE",rows:[editing],options:[]}});
  if(path.startsWith("/api/model-route-pricing/search/"))return json({code:"SEARCH_NOT_ENABLED"},503);
  if(path.endsWith("/enterprise/history"))return json({revisions:[],nextCursor:""});
  // Directory-only deployments have no credential writer.
  if(path.endsWith("/connections"))return json({organizationId:"org",canManage:!detailCase,connections:[]});
  if(path.endsWith("/managed-channels"))return json({organizationId:wrongScope?"other":"org",
   channels:wrongScope?[]:detailCase?[{...own,models:[{id:bindingId,version:"v1",model:active.model,category:"text"}]},image]:providerAdmin?[own]:[],
   ...(detailCase&&!wrongScope&&!limited?{bindingReadiness:[{bindingId,ready:true,reason:""}],providerOperations:{directoryTemplates:[],directoryTarget:{connectionId,revision:"1"}}}:{}),
   bindings:detailCase&&!wrongScope?[{organizationId:"org",bindingId,connectionId,enabled:true,template:"openai-mini-v1"}]:[],
   bindingTemplates:[],
   canSave:providerAdmin,canRename:providerAdmin,canAttach:providerAdmin,grsaiImageRegistration:providerAdmin,toapisImageRegistration:providerAdmin,modelQueryTargets:null});
  if(path.endsWith("/platform-channels"))return json({organizationId:"org",canWrite:providerAdmin,
   channels:detailCase?setups:[{connection,revision:"1"}],organizations:[],
   ...(detailCase?{bailianVerificationAvailable:true,platformTextSetupTemplates:setups.map(item=>item.connection.channel)}:{})});
  return json({code:"NOT_FOUND"},404);
 });
 await page.goto(path+"?view=purposes");
 const sidebar=async()=>{
  if(mode==="mobile") {
   const toggle=page.locator('button[aria-controls="workbench-mobile-navigation"]');
   await toggle.click();
   return page.getByRole("navigation",{name:"移动企业模型配置",exact:true});
  }
  return page.getByRole("navigation",{name:"企业模型配置分区",exact:true});
 };
 const initial=await sidebar();
 await expect(initial.getByRole("link",{name:"默认模型",exact:true})).toHaveAttribute("aria-current","page",{timeout:30000});
 await expect(initial.getByRole("link",{name:"平台设置",exact:true})).toHaveCount(0);
 if(mode==="mobile")await page.keyboard.press("Escape");
 const search=page.getByRole("searchbox",{name:/\u641c\u7d22\u4e1a\u52a1\u7528\u9014/});
 await expect(search).toBeVisible();
 await search.fill("unmatched");
 await expect(page.getByText(/\u672a\u627e\u5230\u5339\u914d\u7684\u4e1a\u52a1\u7528\u9014/)).toBeVisible();
 await search.clear();
 await expect(page.getByRole("button",{name:"设置商品内容智能体默认模型"})).toBeVisible();
 await expect(page.getByRole("button",{name:"设置组合生成商品文案"})).toHaveCount(0);
 await expect(page.getByRole("button",{name:"设置图片生成"})).toBeVisible();
 await expect(page.getByRole("button",{name:"设置图片编辑"})).toBeVisible();
 await expect(page.getByRole("button",{name:"设置POD 原创图案"})).toHaveCount(0);
 await search.fill("POD");
 const generation=page.getByRole("region",{name:"图片生成",exact:true});
 await expect(generation).toBeVisible();
 await expect.poll(()=>generation.evaluate(row=>Array.from(row.children).every(cell=>cell.scrollWidth<=cell.clientWidth+1))).toBe(true);
 await generation.scrollIntoViewIfNeeded();
 await page.screenshot({path:info.outputPath("generation.png"),animations:"disabled"});
 await expect(page.getByRole("region",{name:"图片编辑",exact:true})).toHaveCount(0);
 await search.clear();
 await expect.poll(()=>page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).toBe(true);
 await page.screenshot({path:info.outputPath("purposes.png"),animations:"disabled"});
 const verifyDefaults=async()=>{
  await expect(page.getByRole("region",{name:"图片编辑",exact:true})).toContainText("fixture-editor");
  await expect(generation).toBeVisible();
  await expect(page.getByText("企业默认 · 商品图片")).toHaveCount(0);
  await expect(page.getByRole("button",{name:"修改商品图片模型"})).toHaveCount(0);
  await expect.poll(()=>page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).toBe(true);
 };
 await verifyDefaults();
 await page.goto(path+"?view=images");
 await verifyDefaults();
 await expect(page.getByRole("region",{name:"图片理解",exact:true})).toBeVisible();
 await expect(page.getByRole("region",{name:"商品图片模型",exact:true})).toHaveCount(0);
 await page.getByRole("button",{name:"设置图片编辑"}).click();
 const editorDialog=page.getByRole("dialog");
 await expect(editorDialog.getByRole("radio",{name:/沿用原图片编辑模型.*fixture-editor/})).toBeChecked();
 await expect(editorDialog.getByRole("button",{name:"保存图片编辑默认模型"})).toBeDisabled();
 await editorDialog.getByRole("button",{name:"取消"}).click();
 await expect(editorDialog).toHaveCount(0);
 await page.screenshot({path:info.outputPath("defaults.png"),animations:"disabled"});
 await page.goto(path+"?view=text");
 await (await sidebar()).getByRole("link",{name:"模型管理",exact:true}).click();
 await expect(page.getByRole("heading",{level:1,name:"模型管理",exact:true})).toBeVisible();
 await verifyDefaults();
 await page.goto(path+"?view=provider-models");
 await expect(page.getByRole("heading",{level:1,name:/^提供方模型$/})).toBeVisible();
 await expect(page.getByText(/暂无企业自助渠道/)).toBeVisible();
 await (await sidebar()).getByRole("link",{name:"默认模型",exact:true}).click();
 await page.getByRole("navigation",{name:"默认模型设置"}).getByRole("link",{name:"变更记录",exact:true}).click();
 await expect(page.getByText(/暂无发布记录/)).toBeVisible();
 const platformPath="/workbench/account/organization/platform-models?section=providers";
 await page.goto(platformPath);
 await page.getByRole("button",{name:/Fixture OpenAI/}).click();
 await expect(page.getByRole("heading",{name:"Fixture OpenAI",exact:true})).toBeVisible();
 await page.screenshot({path:info.outputPath("platform-providers.png"),animations:"disabled"});
 await page.goto("/workbench/account/organization/platform-models?section=search");
 await expect(page.getByText(/还没开通联网搜索/)).toBeVisible();
 await expect(page.getByRole("textbox",{name:/搜索密钥/})).toHaveCount(0);
 await page.goto(platformPath);
 await expect(page.getByRole("button",{name:/Fixture OpenAI/})).toBeVisible();
 await expect(page.getByRole("button",{name:"添加平台渠道"})).toHaveCount(0);
 providerAdmin=true;
 await page.reload();
 await page.getByRole("button",{name:"添加平台渠道"}).click();
 await page.getByText(/其他提供方 · 仅供查询公开能力/).click();
 await expect(page.getByRole("button",{name:/阿里云百炼/})).toBeDisabled();
 await expect(page.getByRole("button",{name:/ToAPIs/})).toHaveCount(0);
 await page.getByRole("button",{name:/OpenAI 兼容接口/}).click();
 await expect(page.getByLabel("服务基础地址")).toBeEditable();
 await page.getByRole("button",{name:"取消"}).click();
 await expect(page.getByRole("button",{name:/Fixture OpenAI/})).toBeVisible();

 await page.goto(path+"?view=providers");
 const query=page.getByRole("searchbox",{name:"查找渠道"});
 await query.fill("不匹配");
 await expect(page.getByText("没有找到匹配的渠道。")).toBeVisible();
 await query.fill("设计团队");
 await expect(page.getByRole("button",{name:/运营团队/})).toBeVisible();
 await query.clear();
 await page.screenshot({path:info.outputPath("enterprise-providers.png"),animations:"disabled"});
 await page.getByRole("button",{name:"添加提供方"}).click();
 await expect(page.getByRole("heading",{level:1})).toHaveText("添加提供方");
 await expect(page.getByRole("dialog")).toHaveCount(0);
 const official=page.getByRole("button",{name:/OpenAI 官方/});
 const compatible=page.getByRole("button",{name:/OpenAI 兼容接口/});
 const first=await official.boundingBox(),second=await compatible.boundingBox();
 expect(first&&second&&Math.abs(first.y-second.y)<1).toBe(mode==="desktop");
 await expect.poll(()=>page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).toBe(true);
 await page.screenshot({path:info.outputPath("select-provider.png"),animations:"disabled"});
 await page.getByRole("button",{name:"图片生成与编辑",exact:true}).click();
 await expect(official).toContainText("图片生成与编辑");
 await expect(page.getByRole("button",{name:/ToAPIs/})).toBeEnabled();
 const providers=page.getByRole("searchbox",{name:"搜索提供方"});
 await providers.fill("gpt-image-2.5");
 await expect(page.getByRole("button",{name:/ToAPIs/})).toHaveCount(0);
 await page.getByRole("button",{name:/GRSai/}).click();
 await page.getByLabel("服务节点").selectOption({label:"中国大陆 · grsai.dakka.com.cn"});
 await page.getByLabel("服务密钥",{exact:true}).fill("synthetic-key-never-submit");
 await page.getByRole("button",{name:"重新选择提供方"}).click();
 await expect(providers).toHaveValue("gpt-image-2.5");
 await providers.fill("unknown");
 await page.getByRole("button",{name:"清空筛选"}).click();
 await page.getByText(/其他提供方 · 仅供查询公开能力/).click();
 await expect(page.getByRole("button",{name:/DeepSeek/})).toBeDisabled();
 await official.click();
 await expect(page.getByLabel("渠道名称",{exact:true})).toHaveValue("OpenAI 官方 · Synthetic");
 await expect(page.getByLabel("服务密钥",{exact:true})).toHaveValue("");
 await expect(page.getByLabel("服务地址",{exact:true})).not.toBeEditable();
 await expect.poll(()=>page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).toBe(true);
 await page.screenshot({path:info.outputPath("connect-provider.png"),animations:"disabled"});
 await page.getByRole("button",{name:"取消"}).click();
 await page.getByRole("button",{name:/运营团队/}).click();
 await page.getByRole("button",{name:"返回提供方",exact:true}).click();
 await expect(query).toBeVisible();
 // Deep-link through the real navigation and recover choice after reload.
 detailCase=true;
 await page.goto(path);
 await page.getByRole("button",{name:"费用说明",exact:true}).click();
 await expect(page.getByRole("dialog",{name:"费用说明"})).toContainText("不代表免费");
 await page.keyboard.press("Escape");
 await page.goto(path+"?view=providers&providerStep=detail&providerChannel="+connectionId);
 await expect(page.getByRole("heading",{name:"运营团队 · OpenAI",exact:true})).toBeVisible();
 await expect(page.getByRole("link",{name:"管理型号与能力",exact:true})).toHaveCount(0);
 expect(directoryReads).toBe(0);
 const getModels=page.getByRole("button",{name:"获取型号",exact:true});
 await expect(getModels).toBeEnabled();
 await getModels.click();
 const directory=page.getByRole("dialog",{name:"型号与服务"});
 const models=directory.getByRole("list",{name:"账号可见的公开型号"});
 await expect(models.getByRole("listitem")).toHaveCount(3);
 await expect(models.getByRole("listitem").filter({hasText:active.model})).toContainText("可选用");
 await expect(models.getByText("未登记",{exact:true})).toHaveCount(2);
 await expect(directory.getByRole("checkbox")).toHaveCount(0);
 await page.screenshot({path:info.outputPath("account-directory.png"),animations:"disabled"});
 const only=directory.getByRole("button",{name:/仅看已登记/});
 await only.click();await expect(models.getByRole("listitem")).toHaveCount(1);await only.click();
 await directory.getByRole("combobox",{name:"筛选服务类型"}).selectOption("unknown");
 await expect(models).toContainText("gpt-5.3-codex");
 await expect(models).not.toContainText(active.model);
 await page.keyboard.press("Escape");
 await expect(getModels).toBeFocused();
 await page.goto(path+"?view=provider-models&providerChannel="+connectionId);
 const picker=page.getByRole("combobox",{name:"选择企业渠道"});
 await expect(picker).toHaveValue(connectionId);
 await picker.selectOption(secondId);
 await expect(getModels).toHaveCount(0);
 await expect(page.getByText("gpt-5.3-codex")).toHaveCount(0);
 await expect(page).toHaveURL(origin+path+"?view=provider-models&providerChannel="+secondId);
 await page.reload();
 await expect(picker).toHaveValue(secondId);
 await expect(page.getByRole("button",{name:"去选用模型"})).toHaveCount(0);
 await picker.selectOption(connectionId);
 await expect(picker).toHaveValue(connectionId);
 await expect(page.getByRole("button",{name:"去选用模型"})).toHaveCount(0);
 await page.getByRole("link",{name:"管理渠道与密钥"}).click();
 await expect(page.getByRole("heading",{name:"运营团队 · OpenAI",exact:true})).toBeVisible();
 await page.getByRole("button",{name:"去选用模型"}).click();
 const chooser=page.getByRole("dialog",{name:"切换企业文本模型"});
 const mini=chooser.getByRole("radio",{name:active.model});
 await expect(mini).toBeVisible();
 await expect(mini).not.toBeChecked();
 await expect(chooser.getByRole("button",{name:"确认切换"})).toHaveCount(0);
 await mini.check();
 await expect(mini).toBeChecked();
 await expect(chooser.getByRole("button",{name:"确认切换"})).toBeEnabled();
 await chooser.getByRole("button",{name:"取消"}).click();
 await page.getByRole("button",{name:"返回渠道详情"}).click();
 await expect(page.getByRole("heading",{name:"运营团队 · OpenAI",exact:true})).toBeVisible();
 // Neither save-only template may expose test, registration or publication.
 for(const {connection:account} of setups) {
  await page.goto(platformPath+"&providerStep=detail&providerChannel="+account.connectionId);
  await expect(page.getByRole("heading",{level:2,name:account.registration.name,exact:true})).toBeVisible();
  const saveOnly=account.registration.template==="platform-bailian-text-setup-v1"?/百炼账号已保存。当前尚未开放在此账号登记和测试型号/:/只保存密钥，不能添加、测试或使用模型/;
  await expect(page.getByText(saveOnly)).toBeVisible();
  await expect(page.getByRole("button",{name:"核对连接设置",exact:true})).toBeDisabled();
  await expect(page.getByRole("button",{name:"获取模型列表",exact:true})).toBeDisabled();
  await expect(page.getByRole("button",{name:/配置检查|获取型号|核对用量|添加型号|开放企业|测试模型|测试连接/})).toHaveCount(0);
  await expect(page.getByRole("button",{name:"更换服务密钥"})).toBeHidden();
  await page.getByRole("button",{name:"管理账号"}).click();
  const management=page.getByRole("dialog",{name:"账号管理"});
  await expect(management.getByRole("button",{name:"更换服务密钥"})).toBeVisible();
  await management.getByRole("button",{name:"关闭账号管理"}).click();
  await expect.poll(()=>page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).toBe(true);
 }
 wrongScope=true;
 await page.goto(path+"?view=provider-models");
 await expect(page.getByRole("alert").filter({hasText:"暂时无法读取企业渠道"})).toBeVisible();
 wrongScope=false;
 await page.getByRole("button",{name:"重新读取",exact:true}).click();
 await expect(picker).toHaveValue(connectionId);
 inspectorOnly=true;
 await page.reload();
 await expect(picker).toHaveValue(connectionId);
 await expect(page.getByRole("button",{name:"去选用模型"})).toHaveCount(0);
 await getModels.click();
 await expect(models.getByRole("listitem").filter({hasText:active.model})).toContainText("已核验 · 由企业配置人选用");
 await expect(models.getByText("可选用",{exact:true})).toHaveCount(0);
 await expect.poll(()=>directory.evaluate(e=>e.scrollWidth<=e.clientWidth+1)).toBe(true);
 inspectorOnly=false;limited=true;
 await page.reload();
 await expect(directory).toHaveCount(0);
 await expect(page.getByText("当前账号没有此项设置的权限")).toBeVisible();
 await expect(picker).toHaveCount(0);
 await expect(page.getByText("运营团队 · OpenAI",{exact:true})).toHaveCount(0);
 expect(directoryReads).toBe(2);
 expect(writes).toEqual([]);
});
