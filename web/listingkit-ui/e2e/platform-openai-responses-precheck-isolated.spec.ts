import {createHash} from "node:crypto";
import {encode} from "@auth/core/jwt";
import {expect,test} from "@playwright/test";

const secret="registered-platform-models-synthetic-fixture";
test.skip(process.env.PLATFORM_MODELS_BROWSER_FIXTURE!=="1"||process.env.PLATFORM_MODELS_FIXTURE_OPENAI_PRECHECK!=="1"||process.env.AUTH_SECRET!==secret,
 "requires locally enrolled test values, real Gin/BFF on loopback, and a throw-on-touch supplier/credential");
test("shows exact Responses precheck conditions without a supplier, key access, or writes",async({page,context,baseURL},info)=>{
 await page.addInitScript(()=>localStorage.setItem("listingkit-theme","light"));
 const origin=baseURL!,org="sol-fixture-org",actor="sol-fixture-actor",member="sol-fixture-member",model="gpt-6.2-sol",id=process.env.PLATFORM_MODELS_FIXTURE_CONNECTION!;
 const salt="shuomi."+createHash("sha256").update(JSON.stringify([origin,"https://registered-platform-models.invalid","registered-platform-models-fixture"])).digest("hex").slice(0,32)+".session-token";
 const jwt=await encode({secret,salt,maxAge:600,token:{accessToken:"sol-fixture",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,
  identity:{tenantId:org,userId:actor,userType:"zitadel",roles:[]}}});
 await context.addCookies([{name:salt,value:jwt,url:origin,httpOnly:true,sameSite:"Lax"},{name:"shuomi_effective_organization",value:org,url:origin,sameSite:"Lax"}]);
 const writes:string[]=[],outside:string[]=[],checks:string[]=[];
 await page.route("**/*",async route=>{
  const request=route.request(),url=new URL(request.url());
  if(url.origin!==origin){outside.push(url.origin);return route.abort()}
  if(url.pathname==="/api/workbench/context")return route.fulfill({json:{
   user:{id:actor},homeOrganizationId:org,effectiveOrganizationId:org,effectiveMemberId:member,selectionRequired:false,aiWorkbenchAvailable:true,
   aiWorkbenchExecutionKind:"product.content.localize",aiWorkbenchChatTurnsReady:false,aiWorkbenchPlanningReadiness:"AVAILABLE",
   organizations:[{id:org,name:"隔离平台",roles:["platform_admin"],permissions:["listingkit.platform_admin","listingkit.admin.write"],
    capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":false}}]}});
  if(url.pathname.startsWith("/api/")&&request.method()!=="GET"){writes.push(url.pathname);return route.abort()}
  if(url.pathname.endsWith("/openai-responses-precheck")){
   expect(request.method()).toBe("GET");
   expect((await request.allHeaders())["x-expected-member-id"]).toBe(member);
   expect(url.pathname.split("/").at(-2)).toBe(id);
   expect(Object.fromEntries(url.searchParams)).toMatchObject({model,credentialRevision:"1",registrationRevision:"1"});
   checks.push(url.href);
  }
  return route.continue();
 });
 const path="/workbench/account/organization/platform-models?section=providers&providerStep=detail&providerChannel="+id;
 for(const width of [1440,390]){
  await page.setViewportSize({width,height:width===390?844:900});
  await page.goto(path);
  await page.getByRole("button").filter({hasText:model}).first().click();
  await page.getByRole("button",{name:"测试模型",exact:true}).click();
  const dialog=page.getByRole("dialog",{name:"测试模型 · "+model});
  await expect(dialog.getByText("尚未核定该型号测试的输入与费用上限，不能发起新测试。",{exact:true})).toBeVisible();
  await dialog.getByRole("button",{name:"检查本地配置",exact:true}).click();
  await expect(dialog.getByText("型号：已正式登记。",{exact:true})).toBeVisible();
  await expect(dialog.getByText("接口：已配置 OpenAI 官方 Responses。",{exact:true})).toBeVisible();
  await expect(dialog.getByText("测试授权：当前账号和型号没有有效授权。",{exact:true})).toBeVisible();
  await expect(dialog.getByText("费用：尚不能核定服务商固定版本和单次费用上限。",{exact:true})).toBeVisible();
  await expect(dialog.getByText("本次只查本地记录，未请求服务商、未验证密钥，也没有收费。",{exact:true})).toBeVisible();
  await expect(dialog.getByRole("button",{name:"确认并测试",exact:true})).toHaveCount(0);
  expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBe(width);
  await page.screenshot({path:info.outputPath("responses-readonly-precheck-"+width+".png"),animations:"disabled"});
 }
 expect(checks.length).toBe(2);
 expect(writes).toEqual([]);
 expect(outside).toEqual([]);
});
