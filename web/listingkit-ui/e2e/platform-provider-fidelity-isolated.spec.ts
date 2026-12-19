import {createHash} from "node:crypto";
import {encode} from "@auth/core/jwt";
import {expect,test} from "@playwright/test";
const path="/workbench/account/organization/platform-models",mini="gpt-5.4-mini-2026-03-17",org="fixture-maintainer";
test.skip(process.env.PLATFORM_MODELS_BROWSER_FIXTURE !== "1" ||
  process.env.PLATFORM_PROVIDER_FIDELITY_EVIDENCE !== "1" ||
  process.env.AUTH_SECRET !== "registered-platform-models-synthetic-fixture",
  "requires the isolated provider accounts and disposable PostgreSQL");

test("platform provider model: durable saved preferences, exact account and registration, safe unavailable actions",async({page,context,baseURL},info)=>{
 const origin=baseURL!,a=process.env.PROVIDER_FIXTURE_A!,b=process.env.PROVIDER_FIXTURE_B!;
 const salt="shuomi."+createHash("sha256").update(JSON.stringify([origin,"https://registered-platform-models.invalid","registered-platform-models-fixture"])).digest("hex").slice(0,32)+".session-token";
 const jwt=await encode({secret:"registered-platform-models-synthetic-fixture",salt,maxAge:600,token:{accessToken:"actor",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,identity:{tenantId:org,userId:"actor",userType:"zitadel",roles:[]}}});
 await context.addCookies([{name:salt,value:jwt,url:origin,httpOnly:true,sameSite:"Lax"},{name:"shuomi_effective_organization",value:org,url:origin,sameSite:"Lax"}]);
 await page.addInitScript(()=>localStorage.setItem("listingkit-theme","light"));
 const writes:string[]=[],receipts:string[]=[],external:string[]=[],other:string[]=[],probeReads:string[]=[],prechecks:URL[]=[];let drop=false,readOnlyList=false;
 await page.route("**/*",async route=>{const req=route.request(),u=new URL(req.url());
  if(u.origin!==origin){external.push(u.host);return route.abort()}
  if(u.pathname==="/api/workbench/context")return route.fulfill({json:{user:{id:"actor"},homeOrganizationId:org,effectiveOrganizationId:org,effectiveMemberId:"fixture-member",selectionRequired:false,aiWorkbenchAvailable:true,aiWorkbenchExecutionKind:"product.content.localize",aiWorkbenchChatTurnsReady:false,aiWorkbenchPlanningReadiness:"AVAILABLE",organizations:[{id:org,name:"隔离平台",roles:["platform_admin"],permissions:["listingkit.platform_admin","listingkit.admin.write"],capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":false}}]}});
  if(readOnlyList&&req.method()==="GET"&&u.pathname==="/api/model-route-pricing/platform-channels"){
   const response=await route.fetch();expect(response.status()).toBe(200);
   return route.fulfill({response,json:{...await response.json(),canWrite:false}});
  }
  if(u.pathname.includes("/model-settings-draft/receipts/"))receipts.push(u.pathname.split("/").at(-1)!);
  if(req.method()==="GET"&&u.pathname.endsWith("/openai-responses-precheck"))prechecks.push(u);
  if(req.method()==="GET"&&u.pathname.endsWith("/openai-text-probe"))probeReads.push(u.pathname+"?"+u.searchParams.get("model"));
  if(req.method()==="POST"&&u.pathname.startsWith("/api/")){
   if(u.pathname.endsWith("/model-settings-draft/save")){
    writes.push((await req.allHeaders())["idempotency-key"]);
    if(drop){drop=false;const r=await route.fetch();expect(r.status()).toBe(200);return route.abort("connectionreset")}
   }else other.push(u.pathname);
  }
  return route.continue();
 });
 const fixture=(id:string)=>path+"?section=providers&providerStep=detail&providerChannel="+id;
 const region=page.getByRole("region",{name:"型号能力配置草稿"}),tools=region.getByRole("group",{name:"工具调用"});
 const auto=tools.getByRole("button",{name:"自动",exact:true}),yes=tools.getByRole("button",{name:"支持",exact:true}),save=region.getByRole("button",{name:"保存配置"});
 const model=(n:string)=>page.getByRole("button",{name:new RegExp(n.replaceAll(".","\\."))}).first();
 const capture=async(file:string)=>{await page.evaluate(()=>scrollTo(0,0));await page.screenshot({path:info.outputPath(file),animations:"disabled"})};
 await page.setViewportSize({width:1440,height:900});await page.goto(path);
 await page.getByRole("link",{name:"管理提供方模型"}).click({timeout:70000});
 await page.getByRole("button",{name:/^查看 OpenAI 官方/}).click();
 await expect(page).toHaveURL(origin+fixture(a));await expect(auto).toBeEnabled();await expect(save).toBeDisabled();await expect(region.getByText("未保存草稿，当前显示自动")).toBeVisible();
 await expect(page.getByRole("heading",{name:mini})).toBeVisible();await expect(page.getByRole("heading",{name:"图片服务"})).toHaveCount(0);
 const miniTest=page.getByRole("button",{name:"测试模型",exact:true});
 await expect(miniTest).toBeDisabled();
 await expect(miniTest).toHaveAccessibleDescription("请先关联该型号的参考价。");
 await expect(page.getByRole("button",{name:"获取模型列表"})).toBeEnabled();
 await capture("implementation-provider-1440.png");
 await page.setViewportSize({width:390,height:844});
 await capture("implementation-provider-390.png");await page.screenshot({path:info.outputPath("implementation-provider-full-390.png"),fullPage:true,animations:"disabled"});
 await region.scrollIntoViewIfNeeded();await page.screenshot({path:info.outputPath("implementation-provider-detail-390.png"),animations:"disabled"});
 await page.setViewportSize({width:1440,height:900});
 await page.getByRole("button",{name:"核对连接设置"}).click();await expect(page.getByText(/配置检查 ·.+已核对启用状态/)).toBeVisible();
 await page.getByRole("button",{name:"获取模型列表"}).click();const directory=page.getByRole("dialog",{name:"型号与服务"});await expect(directory.getByText("gpt-4.1-2025-04-14",{exact:true})).toBeVisible();await page.keyboard.press("Escape");await expect(page.getByRole("button",{name:"获取模型列表"})).toBeFocused();
 await yes.focus();await page.keyboard.press("Space");await expect(yes).toHaveAttribute("aria-pressed","true");expect(writes).toHaveLength(0);
 drop=true;await save.click();await region.getByRole("button",{name:"查询原回执"}).click();await expect(save).toBeDisabled();expect(writes).toHaveLength(1);expect(receipts).toContain(writes[0]);
 await page.reload();await expect(yes).toBeEnabled();await expect(yes).toHaveAttribute("aria-pressed","true");
 await page.setViewportSize({width:390,height:844});
 await page.getByRole("button",{name:"获取模型列表"}).click();
 await directory.getByRole("button",{name:"选择型号 gpt-6.2-sol",exact:true}).click();
 const modal=page.getByRole("dialog",{name:"添加文本型号"});
 await expect(modal.getByRole("button",{name:"移除型号 gpt-6.2-sol"})).toBeVisible();
 await expect(modal.getByRole("textbox")).toHaveCount(0);
 await modal.getByRole("button",{name:"添加型号",exact:true}).click();await expect(modal.getByText("gpt-6.2-sol · 已添加",{exact:true})).toBeVisible();await modal.getByRole("button",{name:"完成"}).click();
 await model("gpt-6.2-sol").click();await expect(page.getByRole("heading",{name:"gpt-6.2-sol"})).toBeVisible();
 const trigger=page.getByRole("button",{name:"测试模型",exact:true});
 await expect(trigger).toHaveAccessibleDescription("Responses 文本：缺少有效测试授权或服务商费率。");
 expect(probeReads).toContain("/api/model-route-pricing/platform-channels/"+a+"/openai-text-probe?gpt-6.2-sol");
 expect(other.some(url=>url.endsWith("/openai-text-probe"))).toBe(false);
 await capture("selected-model-test-inline-390.png");
 await page.setViewportSize({width:1440,height:900});await capture("selected-model-test-inline-1440.png");
 await page.setViewportSize({width:390,height:844});await trigger.focus();await page.keyboard.press("Enter");
 const diagnostics=page.getByRole("dialog",{name:"测试模型 · gpt-6.2-sol"});
 async function centered(){
  await expect.poll(()=>diagnostics.evaluate(el=>{
   const r=el.getBoundingClientRect();
   return Math.max(Math.abs(r.x+r.width/2-innerWidth/2),Math.abs(r.y+r.height/2-innerHeight/2));
  })).toBeLessThan(4);
 }
 await centered();
 await expect(diagnostics.getByText("服务账号：OpenAI 官方")).toBeVisible();
 await expect(diagnostics.getByRole("heading",{name:"Responses 文本核验"})).toBeVisible();
 await expect(diagnostics.getByText(/缺少有效的测试授权或服务商费率，不能发起新测试/)).toBeVisible();
 const order=await diagnostics.locator("p").allTextContents();
 const unavailable=order.findIndex(line=>line.includes("暂不能测试"));
 expect(unavailable).toBeGreaterThanOrEqual(0);
 expect(order.findIndex(line=>line.includes("查看登记、接口与测试条件，不请求服务商。"))).toBeGreaterThan(unavailable);
 await expect(diagnostics.getByText("此型号尚未关联参考价；参考价不等于测试授权。")).toBeVisible();

 await expect(diagnostics.getByRole("button",{name:"测试能否使用"})).toHaveCount(0);
 expect(other.filter(url=>url.endsWith("/configuration-check"))).toHaveLength(1);
 expect(prechecks).toHaveLength(0);
 await diagnostics.getByRole("button",{name:"检查本地配置"}).click();
 await expect(diagnostics.getByText("型号：已正式登记。",{exact:true})).toBeVisible();
 await expect(diagnostics.getByText("本次只查本地记录，未请求服务商、未验证密钥，也没有收费。")).toBeVisible();
 expect(prechecks).toHaveLength(1);
 expect(prechecks[0].pathname).toBe("/api/model-route-pricing/platform-channels/"+a+"/openai-responses-precheck");
 expect(prechecks[0].searchParams.get("model")).toBe("gpt-6.2-sol");
 for(const key of ["registrationRevision","credentialRevision","modelVersion"])expect(prechecks[0].searchParams.get(key)).toBeTruthy();
 await capture("selected-model-local-check-390.png");
 await page.setViewportSize({width:1440,height:900});
 await centered();await capture("selected-model-local-check-1440.png");
 await page.setViewportSize({width:390,height:320});await centered();
 expect(await diagnostics.evaluate(el=>el.scrollHeight>el.clientHeight&&getComputedStyle(el).overflowY==="auto")).toBe(true);
 await page.setViewportSize({width:390,height:844});
 await page.keyboard.press("Escape");await expect(trigger).toBeFocused();
 await expect(auto).toBeEnabled();await expect(region.getByText("未保存草稿，当前显示自动")).toBeVisible();await expect(auto).toHaveAttribute("aria-pressed","true");
 await model(mini).click();await expect(yes).toHaveAttribute("aria-pressed","true");
 await page.getByRole("button",{name:/OpenAI 官方/}).first().click();await page.getByRole("dialog").getByRole("button",{name:/OpenAI 备用/}).click();await expect(page).toHaveURL(origin+fixture(b));await expect(auto).toBeEnabled();await expect(auto).toHaveAttribute("aria-pressed","true");
 await page.goto(fixture(a));await expect(yes).toBeEnabled();await expect(yes).toHaveAttribute("aria-pressed","true");
 await page.setViewportSize({width:390,height:844});await region.getByRole("button",{name:"恢复自动"}).click();await expect(save).toBeEnabled();expect(writes).toHaveLength(1);await save.click();await expect(save).toBeDisabled();await page.reload();await expect(auto).toBeEnabled();await expect(auto).toHaveAttribute("aria-pressed","true");
 expect(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1)).toBe(true);
 await expect(region.getByText("未保存草稿，当前显示自动")).toBeVisible();
 await page.getByRole("button",{name:"显示主题"}).click();await page.getByLabel("明暗模式").selectOption("dark");await page.keyboard.press("Escape");await expect(page.locator("html")).toHaveClass(/dark/);await expect(auto).toBeEnabled();await capture("implementation-provider-dark-390.png");
 const authorizedReads=probeReads.length;
 readOnlyList=true;await page.reload();await model("gpt-6.2-sol").click();
 await expect(trigger).toHaveAccessibleDescription("当前账号没有查看测试状态的权限。");
 expect(probeReads).toHaveLength(authorizedReads);expect(prechecks).toHaveLength(1);
 expect(writes).toHaveLength(2);expect(new Set(writes).size).toBe(2);expect(other).toEqual(["/api/model-route-pricing/platform-channels/"+a+"/configuration-check","/api/model-route-pricing/platform-channels/"+a+"/model-directory","/api/model-route-pricing/platform-channels/"+a+"/model-directory","/api/model-route-pricing/platform-channels/"+a+"/publish"]);expect(external).toEqual([]);
});
