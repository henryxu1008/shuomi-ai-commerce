import {createHash} from "node:crypto";
import {encode} from "@auth/core/jwt";
import {expect,test} from "@playwright/test";

const path="/workbench/account/organization/platform-models",org="fixture-maintainer";
test.skip(process.env.PLATFORM_MODELS_BROWSER_FIXTURE !== "1" ||
  process.env.PLATFORM_PROVIDER_FIDELITY_EVIDENCE !== "1" ||
  process.env.AUTH_SECRET !== "registered-platform-models-synthetic-fixture",
  "requires the isolated provider accounts and disposable PostgreSQL");

test("platform account list and add catalog preserve interaction at desktop and mobile widths",async({page,context,baseURL},info)=>{
 const origin=baseURL!,a=process.env.PROVIDER_FIXTURE_A!,b=process.env.PROVIDER_FIXTURE_B!;
 const baseline=process.env.PLATFORM_PROVIDER_SURFACES_BASELINE==="1";
 const salt="shuomi."+createHash("sha256").update(JSON.stringify([origin,"https://registered-platform-models.invalid","registered-platform-models-fixture"])).digest("hex").slice(0,32)+".session-token";
 const token=await encode({secret:"registered-platform-models-synthetic-fixture",salt,maxAge:600,token:{accessToken:"actor",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,identity:{tenantId:org,userId:"actor",userType:"zitadel",roles:[]}}});
 await context.addCookies([{name:salt,value:token,url:origin,httpOnly:true,sameSite:"Lax"},{name:"shuomi_effective_organization",value:org,url:origin,sameSite:"Lax"}]);
 await page.addInitScript(()=>localStorage.setItem("listingkit-theme","light"));
 const external:string[]=[],writes:string[]=[];
 await page.route("**/*",async route=>{
  const req=route.request(),u=new URL(req.url());
  if(u.origin!==origin){external.push(u.host);return route.abort()}
  if(u.pathname==="/api/workbench/context")return route.fulfill({json:{user:{id:"actor"},homeOrganizationId:org,effectiveOrganizationId:org,effectiveMemberId:"fixture-member",selectionRequired:false,aiWorkbenchAvailable:true,aiWorkbenchExecutionKind:"product.content.localize",aiWorkbenchChatTurnsReady:false,aiWorkbenchPlanningReadiness:"AVAILABLE",organizations:[{id:org,name:"隔离平台",roles:["platform_admin"],permissions:["listingkit.platform_admin","listingkit.admin.write"],capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":false}}]}});
  if(req.method()==="POST"&&u.pathname.startsWith("/api/model-route-pricing/"))writes.push(u.pathname);
  return route.continue();
 });
 const screenshot=async(file:string,full=false)=>{
  await page.evaluate(()=>scrollTo(0,0));
  if(!baseline)expect(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1)).toBe(true);
  await page.screenshot({path:info.outputPath((baseline?"before-":"after-")+file+".png"),animations:"disabled",fullPage:full});
 };
 await page.setViewportSize({width:1440,height:900});await page.goto(path);
 await page.getByRole("link",{name:"管理提供方模型"}).click({timeout:70000});
 const accounts=page.getByRole("navigation",{name:"平台提供方账号"});
 const official=accounts.getByRole("button",{name:/^查看 OpenAI 官方/}),backup=accounts.getByRole("button",{name:/^查看 OpenAI 备用/});
 await expect(official).toBeVisible();await expect(backup).toBeVisible();
 await expect(page.getByRole("heading",{name:"Brave Search"})).toBeVisible();
 await screenshot("accounts-1440");
 await page.setViewportSize({width:1827,height:600});await screenshot("accounts-1827");
 await page.setViewportSize({width:390,height:844});await screenshot("accounts-390");
 if(!baseline){
  await page.setViewportSize({width:320,height:740});await screenshot("accounts-320");
  await page.setViewportSize({width:390,height:844});
  const accountSearch=page.getByRole("searchbox",{name:"搜索平台账号"});
  await accountSearch.fill("备用");await expect(official).toHaveCount(0);await expect(backup).toBeVisible();
  await accountSearch.fill("not-a-fixture");await expect(accounts.getByRole("status")).toHaveText("没有匹配的账号。");
  await page.getByRole("button",{name:"清除账号搜索"}).click();await expect(accountSearch).toBeFocused();await expect(official).toBeVisible();
  await backup.focus();await page.keyboard.press("Enter");
  await expect(page).toHaveURL(new RegExp("providerChannel="+b));
  await expect(page.getByRole("heading",{name:"gpt-5.4-mini-2026-03-17"})).toBeVisible();
  await page.getByRole("button",{name:/OpenAI 备用/}).first().click();
  await page.getByRole("dialog").getByRole("button",{name:"管理平台渠道"}).click();await expect(official).toBeVisible();
 }
 await page.setViewportSize({width:1440,height:900});
 await page.getByRole("button",{name:"添加平台渠道"}).click();
 const search=page.getByRole("searchbox",{name:"搜索提供方"}), filters=page.getByRole("group",{name:"按公开能力筛选"});
 const officialProvider=page.getByRole("button",{name:/^OpenAI 官方 使用官方账号/});
 await expect(officialProvider).toBeVisible();await screenshot("add-1440");
 await page.setViewportSize({width:1510,height:686});await screenshot("add-1510");
 await page.setViewportSize({width:390,height:844});await screenshot("add-390");await screenshot("add-full-390",true);
 if(!baseline){
  await expect(page.getByRole("link",{name:"返回平台模型与服务"})).toHaveCount(0);
  await expect(page.getByRole("button",{name:"返回提供方账号"})).toHaveCount(1);
  await expect(page.getByRole("button",{name:/^OpenAI 官方/})).toHaveCount(1);
  const capabilities=await officialProvider.locator("[data-provider-capability]").allTextContents();
  expect(capabilities).toHaveLength(11);
  await filters.getByRole("button",{name:"联网搜索"}).click();
  await search.fill("OpenAI");await expect(page.getByText("没有匹配的提供方")).toBeVisible();
  await page.getByRole("button",{name:"清空筛选"}).click();await expect(officialProvider).toBeVisible();
  await officialProvider.focus();await page.keyboard.press("Enter");await expect(page).toHaveURL(/providerType=openai-official/);await expect(page.getByLabel("服务密钥")).toHaveValue("");
  await expect(page.getByRole("button",{name:"重新选择提供方"})).toBeVisible();await screenshot("setup-390");
  await page.getByRole("button",{name:"重新选择提供方"}).click();await expect(officialProvider).toBeVisible();
  await page.getByRole("button",{name:"显示主题"}).click();await page.getByLabel("明暗模式").selectOption("dark");await page.keyboard.press("Escape");
  await expect(page.locator("html")).toHaveClass(/dark/);await screenshot("add-dark-390");
  await page.getByRole("button",{name:"返回提供方账号"}).click();await expect(official).toBeVisible();await screenshot("accounts-dark-390");
  await official.click();await expect(page).toHaveURL(new RegExp("providerChannel="+a));
  await expect(page.getByRole("heading",{name:"gpt-5.4-mini-2026-03-17"})).toBeVisible();
 }
 expect(writes).toEqual([]);expect(external).toEqual([]);
});