import {createHash} from "node:crypto";
import {encode} from "@auth/core/jwt";
import {expect,test,type Browser,type Page} from "@playwright/test";

const secret="registered-platform-models-synthetic-fixture";
test.skip(process.env.PLATFORM_MODELS_BROWSER_FIXTURE!=="1"||process.env.PLATFORM_MODELS_FIXTURE_LIFECYCLE!=="1"||process.env.AUTH_SECRET!==secret,
 "isolated platform and enterprise identities, local PostgreSQL and TLS supplier only");

async function signedPage(browser:Browser,origin:string,org:string){
 const platform=org==="openai-probe-maintainer";
 const actor=platform?"probe-operator":org+"-actor",member=platform?"openai-probe-member":org+"-member";
 const salt="shuomi."+createHash("sha256").update(JSON.stringify([origin,"https://registered-platform-models.invalid","registered-platform-models-fixture"])).digest("hex").slice(0,32)+".session-token";
 const jwt=await encode({secret,salt,maxAge:600,token:{accessToken:platform?"synthetic-fixture":org+"-fixture",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,
  identity:{tenantId:org,userId:actor,userType:"zitadel",roles:[]}}});
 const page=await browser.newPage({baseURL:origin,viewport:{width:1440,height:960}});
 await page.context().addCookies([{name:salt,value:jwt,url:origin,httpOnly:true,sameSite:"Lax"},
  {name:"shuomi_effective_organization",value:org,url:origin,httpOnly:true,sameSite:"Lax"}]);
 await page.route("**/*",async route=>{
  const url=new URL(route.request().url());
  if(url.origin!==origin)return route.abort();
  if(url.pathname==="/api/workbench/context")return route.fulfill({json:{
   user:{id:actor},homeOrganizationId:org,effectiveOrganizationId:org,effectiveMemberId:member,selectionRequired:false,
   aiWorkbenchAvailable:true,aiWorkbenchExecutionKind:"product.content.localize",aiWorkbenchChatTurnsReady:false,
   aiWorkbenchPlanningReadiness:"AVAILABLE",organizations:[{id:org,name:platform?"平台验收":org==="org-a"?"苏木商贸":"星河百货",roles:[platform?"platform_admin":"listingkit_admin"],
    permissions:platform?["listingkit.platform_admin","listingkit.admin.write"]:["workbench.chat.use","workbench.chat.read","workbench.agent.configure"],
    capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":!platform}}]}});
  return route.continue();
 });
 return page;
}

test("add and test one model, open only to A at a scoped price, select then withdraw without fallback",async({browser,baseURL},info)=>{
 const admin=await signedPage(browser,baseURL!,"openai-probe-maintainer");
 const a=await signedPage(browser,baseURL!,"org-a"), b=await signedPage(browser,baseURL!,"org-b");
 const platform="/workbench/account/organization/platform-models";
 const enterprise="/workbench/account/organization/model-route-pricing";
 const id=process.env.PLATFORM_MODELS_FIXTURE_CONNECTION!,model=process.env.PLATFORM_MODELS_FIXTURE_MODEL_A!;
 const snap=async(page:Page,name:string)=>{
  expect(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).toBe(true);
  await page.screenshot({path:info.outputPath(name+".png"),fullPage:true});
 };
 const dialog=admin.getByRole("dialog");
 const save=async(name:string)=>{
  const response=admin.waitForResponse(r=>r.url().endsWith("/platform-channels/"+id+"/publish")&&r.request().method()==="POST",{timeout:20000});
  await dialog.getByRole("button",{name,exact:true}).click();
  expect((await response).status()).toBe(200);
 };
 const row=admin.getByRole("button").filter({hasText:model});
 await admin.goto(platform);
 await expect(admin.getByRole("button",{name:"添加平台渠道",exact:true})).toBeVisible({timeout:65000});
 await snap(admin,"platform-home");
 for(const name of ["配置看图分析","配置生图与图片编辑"]){
  await admin.getByRole("button",{name,exact:true}).click();
  await expect(admin.getByText(/此处修改的是平台默认服务/)).toBeVisible();
  await admin.getByRole("button",{name:"返回提供方账号",exact:true}).click();
  await expect(admin).toHaveURL(new URL(platform,baseURL).href);
 }
 await admin.goto(platform+"?section=providers&providerStep=detail&providerChannel="+id);
 await expect(admin.getByRole("heading",{name:"First official account",exact:true})).toBeVisible({timeout:65000});
 await admin.getByRole("button",{name:"添加型号",exact:true}).click();
 await expect(dialog.getByLabel("准确型号")).toHaveCount(0);
 await dialog.getByRole("button",{name:"选择型号 "+model}).click();
 await save("添加型号");
 await expect(dialog.getByText(model+" · 已添加",{exact:true})).toBeVisible();
 await dialog.getByRole("button",{name:"完成",exact:true}).click();
 await expect(row).toHaveAttribute("aria-pressed","true");
 const edit=admin.getByRole("button",{name:"价格与企业开放",exact:true});
 const company=dialog.getByRole("checkbox",{name:/org-a/});
 await edit.click();
 await expect(company).toBeDisabled();
 await dialog.getByLabel("适用参考价").selectOption("fixture-reference");
 await expect(company).not.toBeChecked();
 // Link the account-specific reference before the first test. Granting/removing
 // access alone must not rotate or retry that test.
 await save("保存");
 await expect(dialog).toHaveCount(0);
 await expect(admin.getByText(/每百万计费单位，企业按实际用量扣点/)).toBeVisible();
 await admin.getByRole("button",{name:"测试能否使用",exact:true}).click();
 await admin.getByRole("button",{name:"确认并测试",exact:true}).click();
 await expect(admin.getByText("文字与用量已核验",{exact:true})).toBeVisible({timeout:20000});
 await expect(admin.getByText("业务用途已核验",{exact:true})).toBeVisible();
 await expect(admin.getByText("Chat 任务规划",{exact:true})).toBeVisible();
 await expect(admin.getByText("平台账号未接入此用途",{exact:true})).toBeVisible();
 await expect(admin.getByRole("button",{name:/验证普通(文字)?聊天|开放普通(文字)?聊天/})).toHaveCount(0);
 await snap(admin,"platform-confirmed");
 await edit.click();
 await expect(dialog.getByLabel("适用参考价")).toHaveValue("fixture-reference");
 await dialog.getByLabel("适用参考价").selectOption("");
 await expect(dialog.getByText(/不再沿用上次连接测试/)).toBeVisible();
 await dialog.getByLabel("适用参考价").selectOption("fixture-reference");
 await company.check();
 await expect(dialog.getByText(/不再沿用上次连接测试/)).toHaveCount(0);
 await snap(admin,"platform-open-a");
 await save("保存");
 await expect(row).toContainText("已开放 1 家");
 const choose=async(page:Page)=>{
  await page.goto(enterprise);
  await page.getByRole("button",{name:/^(选择文本模型|切换 文本模型|去配置 文本模型)$/}).first().click({timeout:50000});
  await expect(page.getByRole("dialog",{name:"切换企业文本模型"})).toBeVisible();
 };
 await choose(b);
 await expect(b.getByText("暂无可选文本模型，请核对自有型号的文字能力或平台开放范围。")).toBeVisible();
 await expect(b.getByText(model,{exact:false})).toHaveCount(0);
 await snap(b,"enterprise-unavailable-b");
 await choose(a);
 await a.getByRole("radio",{name:new RegExp(model)}).check();
 await snap(a,"enterprise-select-a");
 await a.getByRole("button",{name:"确认切换",exact:true}).click();
 await expect(a.getByRole("dialog")).toHaveCount(0);
 await a.reload();
 await expect(a.getByText(model,{exact:false}).first()).toBeVisible();
 await expect(a.getByRole("button",{name:"切换文本模型"})).toBeEnabled();
 await expect(a.getByText("平台型号目前不用于普通文字聊天。",{exact:true})).toBeVisible();
 await snap(a,"enterprise-active");
 await admin.setViewportSize({width:390,height:844});
 await row.click();
 await expect(admin.getByText("文字与用量已核验",{exact:true})).toBeVisible();
 await snap(admin,"platform-mobile");
 await edit.click();
 await company.uncheck();
 await save("保存");
 await expect(row).not.toContainText("已开放 1 家");
 await expect(admin.getByText("文字与用量已核验",{exact:true})).toBeVisible();
 await a.reload();
 await expect(a.getByText("待处理",{exact:true}).first()).toBeVisible();
 await expect(a.getByText(/已停止向本企业开放|平台已收回/).first()).toBeVisible();
 await snap(a,"enterprise-withdrawn");
 await Promise.all([admin.close(),a.close(),b.close()]);
});
