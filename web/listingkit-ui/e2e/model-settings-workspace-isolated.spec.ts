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
 const base={purpose:"product.content.combined",category:"text",current:model,default:model,specified:false};
 const connectionId="uc-92ff6319-fdb7-5c55-9fa6-c7c16c0048d1",organizationId="platform-model-channel-owner";
 const connection={organizationId,connectionId,provider:"openai",channel:"openai-direct",region:"global",account:"default",revision:"1",enabled:true,keyPresent:true,models:[],baseUrl:"https://api.openai.com/v1",registration:{organizationId,connectionId,template:"openai-mini-v1",name:"Fixture OpenAI",revision:"1"}};
 const secondId="uc-92ff6319-fdb7-5c55-9fa6-c7c16c0048d2";
 const bailian={...connection,connectionId:secondId,provider:"bailian",channel:"bailian-responses",region:"cn-beijing",
  baseUrl:"https://fixture.cn-beijing.maas.aliyuncs.com/compatible-mode/v1",
  registration:{...connection.registration,connectionId:secondId,template:"bailian-responses-v1",name:"Fixture 百炼"}};
 const effectiveFrom=new Date(Date.now()-60_000).toISOString(),effectiveUntil=new Date(Date.now()+3_600_000).toISOString();
 const mini={id:"mini",provider:"openai",channel:"openai-direct",region:"global",model:"gpt-5.4-mini-2026-03-17",
  currency:"USD",serviceType:"standard-sync",usageVersion:"openai-text-v1",sourceUrl:"https://developers.openai.com/api/docs/pricing",
  verifiedAt:effectiveFrom,effectiveFrom,effectiveUntil,rates:{inputText:750000,cachedInputText:0,inputImage:0,cachedInputImage:0,outputText:4500000,outputImage:0}};
 const vision={...mini,id:"qwen-vision",platformConnectionId:secondId,provider:"qwen",channel:"bailian-product-vision",region:"cn-beijing",
  currency:"CNY",model:"qwen3.8-flash",sourceUrl:"https://help.aliyun.com/zh/model-studio/qwen3-8-flash",
  rates:{...mini.rates,inputText:800000,cachedInputText:100000,outputText:2700000}};
 let canWrite=false,hasVision=false;
 const writes:string[]=[];
 await page.route("**/*",async route=>{
  const req=route.request(),url=new URL(req.url()),path=url.pathname;
  if(url.origin!==origin)return route.abort();
  if(!path.startsWith("/api/"))return route.continue();
  const json=(body:unknown,status=200)=>route.fulfill({status,contentType:"application/json",body:JSON.stringify(body)});
  if(req.method()!=="GET"){writes.push(path);return json({code:"READ_ONLY"},403)}
  if(path==="/api/workbench/context")return json({user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",selectionRequired:false,organizations:[{id:"org",name:"Synthetic",roles:["listingkit_admin"],permissions:["workbench.agent.configure","workbench.ai.credentials.manage","workbench.ai.channels.manage","listingkit.platform_admin","listingkit.admin.write"]}]});
  if(path==="/api/model-route-pricing/enterprise")return json({status:"UNCONFIGURED",revision:null,preview:null,modelPurposesEnabled:true});
  if(path.endsWith("/enterprise/model-purposes"))return json({organizationId:"org",view:{revision:"r1",rows:[base,{...base,purpose:"product.content.title",specified:true}],options:[]}});
  if(path.startsWith("/api/model-route-pricing/search/"))return json({code:"SEARCH_NOT_ENABLED"},503);
  if(path.endsWith("/enterprise/history"))return json({revisions:[],nextCursor:""});
  if(path.endsWith("/managed-channels"))return json({organizationId:"org",channels:[],bindings:[],bindingTemplates:[],canSave:false,canRename:false,canAttach:false,modelQueryTargets:null});
  if(path.endsWith("/platform-channels"))return json({organizationId:"org",canWrite,channels:[{connection,revision:"1"},{connection:bailian,revision:"1"}],organizations:[]});
  if(path.endsWith("/platform-prices"))return json({status:"READY",preview:null,revision:{id:"prices",scope:{organizationId,capability:"ai.models.official-prices"},
   parent:"NONE",schemaVersion:1,digest:"digest",actorId:"user",publishedAt:effectiveFrom,key:"price-key",
   payload:{bindingId:"",credentialVersion:"",rates:{},platformPrices:{schemaVersion:1,unitVersion:"ai-micropoint-v1",prices:hasVision?[mini,vision]:[mini],fx:[]}}}});
  if(path.endsWith("/platform-product-image-planning-default"))return json({organizationId:"org",revision:"NONE",result:{enabled:false}});
  if(path.endsWith("/platform-store-route-choice"))return json({organizationId:"org",revision:"NONE",result:{enabled:false,validUntil:"0001-01-01T00:00:00Z"},target:null});
  if(path.endsWith("/platform-acquisition-title"))return json({organizationId:"org",revision:"NONE",result:{enabled:false,organizationId:""},target:null});
  return json({code:"NOT_FOUND"},404);
 });
 await page.goto(path+"?view=purposes");
 const sidebar=async()=>{
  if(mode==="mobile") {
   const toggle=page.locator('button[aria-controls="workbench-mobile-navigation"]');
   await toggle.click();
   return page.getByRole("navigation",{name:/^\u79fb\u52a8\u6a21\u578b\u8bbe\u7f6e$/});
  }
  return page.getByRole("navigation",{name:/^\u6a21\u578b\u8bbe\u7f6e$/});
 };
 const initial=await sidebar();
 await expect(initial.getByRole("link",{name:/\u6309\u4e1a\u52a1\u9009\u6a21\u578b/})).toHaveAttribute("aria-current","page",{timeout:30000});
 if(mode==="mobile")await page.keyboard.press("Escape");
 const search=page.getByRole("searchbox",{name:/\u641c\u7d22\u4e1a\u52a1\u7528\u9014/});
 await expect(search).toBeVisible();
 await search.fill("unmatched");
 await expect(page.getByText(/\u672a\u627e\u5230\u5339\u914d\u7684\u4e1a\u52a1\u7528\u9014/)).toBeVisible();
 await search.clear();
 await expect(page.getByRole("button",{name:/^\u8bbe\u7f6e\u7ec4\u5408/})).toBeVisible();
 await expect.poll(()=>page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).toBe(true);
 await page.screenshot({path:info.outputPath("purposes.png"),animations:"disabled"});
 await (await sidebar()).getByRole("link",{name:"企业文本模型",exact:true}).click();
 await page.getByRole("link",{name:"返回使用概览",exact:true}).click();
 await expect(page.getByRole("heading",{level:2,name:"使用概览",exact:true})).toBeVisible();
 await (await sidebar()).getByRole("link",{name:/^自有账号可用模型$/}).click();
 await expect(page.getByRole("heading",{level:1,name:/^自有账号可用模型$/})).toBeVisible();
 await expect(page.getByText(/暂无企业自助渠道/)).toBeVisible();
 await (await sidebar()).getByRole("link",{name:/^变更记录$/}).click();
 await expect(page.getByText(/暂无发布记录/)).toBeVisible();
 await (await sidebar()).getByRole("link",{name:/^\u5e73\u53f0\u6a21\u578b\u4e0e\u670d\u52a1$/}).click();
 await expect(page.getByRole("heading",{level:1,name:"平台设置",exact:true})).toBeVisible();
 const approvals=page.getByRole("region",{name:"业务用途授权"});
 await expect(approvals.getByRole("button",{name:"管理授权"})).toHaveAttribute("aria-expanded","false");
 await expect(approvals.getByRole("heading",{name:"聊天中识别店铺"})).toHaveCount(0);
 const modelUrl=page.url();
 const filter=page.getByRole("searchbox",{name:"搜索型号或渠道"});
 await filter.fill("Fixture OpenAI");
 await page.getByRole("button",{name:"查看平台服务账号"}).click();
 await expect(page.getByRole("heading",{name:"Fixture OpenAI",exact:true})).toBeVisible();
 await page.getByRole("button",{name:"返回文本型号"}).click();
 await expect(filter).toHaveValue("Fixture OpenAI");
 await expect(page).toHaveURL(modelUrl);
 await (await sidebar()).getByRole("link",{name:"提供方模型",exact:true}).click();
 await expect(page.getByRole("heading",{level:1,name:"提供方模型",exact:true})).toBeVisible();
 await expect(page.getByRole("button",{name:/Fixture OpenAI/})).toHaveAttribute("aria-pressed","true");
 await expect(page.getByRole("heading",{name:"Fixture OpenAI",exact:true})).toBeVisible();
 await page.screenshot({path:info.outputPath("platform-providers.png"),animations:"disabled"});
 const rotate=page.getByRole("button",{name:"更换服务密钥"});
 await expect(rotate).toHaveCount(0);
 const providers="/workbench/account/organization/platform-models?section=providers";
 const account=(id:string)=>providers+"&providerStep=detail&providerChannel="+id;
 canWrite=true;
 await page.goto(account(connectionId));
 await expect(rotate).toBeVisible();
 await page.getByRole("button",{name:/Fixture 百炼/}).click();
 await expect(page).toHaveURL(account(secondId));
 await (await sidebar()).getByRole("link",{name:"服务总览",exact:true}).click();
 await expect(page).toHaveURL("/workbench/account/organization/platform-models");
 await page.goBack();
 await expect(page).toHaveURL(account(secondId));
 await expect(page.getByRole("heading",{name:"Fixture 百炼",exact:true})).toBeVisible();
 await page.reload();
 await expect(page.getByRole("heading",{name:"Fixture 百炼",exact:true})).toBeVisible();
 await expect(rotate).toBeVisible();
 await page.getByRole("button",{name:"配置看图分析"}).click();
 await expect(page.getByText("请先在参考价格与汇率区发布适用的多图判断模型价目。")).toBeVisible();
 await expect(page.getByRole("button",{name:"设置多图判断模型"})).toBeDisabled();
 hasVision=true;
 await page.reload();
 await page.getByRole("button",{name:"配置看图分析"}).click();
 await page.getByRole("button",{name:"设置多图判断模型"}).click();
 const dialog=page.getByRole("dialog",{name:"设置多图判断模型"});
 await expect(dialog.getByRole("combobox",{name:"平台多图判断渠道"})).toHaveValue(secondId);
 await expect(dialog.getByRole("combobox",{name:"适用参考价"})).toHaveValue("qwen-vision");
 await expect(dialog.getByRole("option",{name:/USD/})).toHaveCount(0);
 await expect(dialog.getByRole("button",{name:"发布默认模型"})).toBeEnabled();
 await page.keyboard.press("Escape");
 await page.getByRole("button",{name:"返回提供方账号"}).click();
 await expect(page.getByRole("heading",{name:"Fixture 百炼",exact:true})).toBeVisible();
 await page.goto("/workbench/account/organization/platform-models?section=multimodal");
 await page.getByRole("button",{name:"设置多图判断模型"}).click();
 const chooseAccount=dialog.getByRole("combobox",{name:"平台多图判断渠道"});
 const choosePrice=dialog.getByRole("combobox",{name:"适用参考价"});
 await expect(chooseAccount).toHaveValue("");
 await expect(dialog.getByRole("button",{name:"发布默认模型"})).toBeDisabled();
 await chooseAccount.selectOption(connectionId);
 await expect(choosePrice).toHaveValue("mini");
 await expect(dialog.getByRole("option",{name:/qwen-vision/})).toHaveCount(0);
 await chooseAccount.selectOption(secondId);
 await expect(choosePrice).toHaveValue("qwen-vision");
 await expect(dialog.getByRole("option",{name:/mini/})).toHaveCount(0);
 await page.keyboard.press("Escape");
 for(const id of ["not-valid","uc-92ff6319-fdb7-5c55-9fa6-c7c16c0048d9"]){
  await page.goto(account(id));
  await expect(page.getByText("该提供方账号不存在或无权查看。")).toBeVisible();
  await expect(rotate).toHaveCount(0);
  await expect(page.getByRole("heading",{name:"Fixture OpenAI"})).toHaveCount(0);
  await page.getByRole("link",{name:"返回提供方列表"}).click();
  await expect(page).toHaveURL(providers);
  await expect(page.getByRole("heading",{name:"Fixture OpenAI",exact:true})).toBeVisible();
 }
 canWrite=false;
 const platformNav=await sidebar();
 await expect(platformNav.getByRole("link",{name:"Chat 专项能力开通",exact:true})).toHaveCount(0);
 await platformNav.getByRole("link",{name:"服务总览",exact:true}).click();
 await approvals.getByRole("button",{name:"管理授权"}).click();
 await expect(approvals.getByRole("heading",{name:"聊天中识别店铺",exact:true})).toBeVisible();
 await expect(approvals.getByRole("heading",{name:"聊天中生成英文商品标题",exact:true})).toBeVisible();
 await page.goto("/workbench/account/organization/platform-models?section=chat-features");
 await expect(page.getByRole("heading",{level:1,name:"平台设置",exact:true})).toBeVisible();
 await expect(approvals.getByRole("button",{name:"收起授权"})).toHaveAttribute("aria-expanded","true");
 await page.reload();
 await expect(approvals.getByRole("heading",{name:"聊天中识别店铺",exact:true})).toBeVisible();
 await expect(approvals.getByRole("heading",{name:"聊天中生成英文商品标题",exact:true})).toBeVisible();
 await expect(approvals.getByText("尚未允许识别店铺。", {exact:true})).toBeVisible();
 await expect(approvals.getByText("尚未开放生成英文标题。", {exact:true})).toBeVisible();
 await page.screenshot({path:info.outputPath("business-approvals.png"),animations:"disabled"});
 await (await sidebar()).getByRole("link",{name:"联网搜索",exact:true}).click();
 await expect(page.getByText(/还没开通联网搜索/)).toBeVisible();
 await expect(page.getByRole("textbox",{name:/搜索密钥/})).toHaveCount(0);
 expect(writes).toEqual([]);
});
