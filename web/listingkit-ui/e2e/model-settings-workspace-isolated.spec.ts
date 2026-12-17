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
  if(path.endsWith("/platform-channels"))return json({organizationId:"org",canWrite:false,channels:[{connection,revision:"1"}],organizations:[]});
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
 await expect(page.getByRole("heading",{level:1,name:/^\u5e73\u53f0\u6a21\u578b\u4e0e\u670d\u52a1$/})).toBeVisible();
 const modelUrl=page.url();
 const filter=page.getByRole("searchbox",{name:"搜索型号或渠道"});
 await filter.fill("Fixture OpenAI");
 await page.getByRole("button",{name:"查看平台服务账号"}).click();
 await expect(page.getByRole("heading",{name:"Fixture OpenAI",exact:true})).toBeVisible();
 await page.getByRole("button",{name:"返回文本型号"}).click();
 await expect(filter).toHaveValue("Fixture OpenAI");
 await expect(page).toHaveURL(modelUrl);
 await (await sidebar()).getByRole("link",{name:/^(自有账号可用模型|平台服务账号与模型)$/}).click();
 await expect(page.getByRole("heading",{level:1,name:/^(自有账号可用模型|平台服务账号与模型)$/})).toBeVisible();
 await expect(page.getByRole("button",{name:/Fixture OpenAI/})).toHaveAttribute("aria-pressed","true");
 await expect(page.getByRole("heading",{name:"Fixture OpenAI",exact:true})).toBeVisible();
 await page.screenshot({path:info.outputPath("platform-providers.png"),animations:"disabled"});
 await (await sidebar()).getByRole("link",{name:"Chat 专项能力开通",exact:true}).click();
 await expect(page.getByRole("heading",{level:1,name:"Chat 专项能力开通",exact:true})).toBeVisible();
 await page.reload();
 await expect(page.getByRole("heading",{level:2,name:"聊天中识别店铺",exact:true})).toBeVisible();
 await (await sidebar()).getByRole("link",{name:"联网搜索",exact:true}).click();
 await expect(page.getByText(/还没开通联网搜索/)).toBeVisible();
 await expect(page.getByRole("textbox",{name:/搜索密钥/})).toHaveCount(0);
 expect(writes).toEqual([]);
});
