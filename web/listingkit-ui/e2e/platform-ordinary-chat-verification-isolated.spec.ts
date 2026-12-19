import {createHash} from "node:crypto";
import {encode} from "@auth/core/jwt";
import {expect,test} from "@playwright/test";

const secret="registered-platform-models-synthetic-fixture";
test.skip(process.env.PLATFORM_MODELS_BROWSER_FIXTURE!=="1"||process.env.PLATFORM_MODELS_FIXTURE_PLAIN_CHAT!=="1"||process.env.AUTH_SECRET!==secret,
 "isolated real Gin, PostgreSQL and localhost TLS provider only");

test("an explicitly approved ordinary Chat test uses the registered model once and keeps unknown on the original receipt",async({page,context,baseURL},info)=>{
 const origin=baseURL!,org="openai-probe-maintainer",actor="probe-operator",member="openai-probe-member";
 const salt="shuomi."+createHash("sha256").update(JSON.stringify([origin,"https://registered-platform-models.invalid","registered-platform-models-fixture"])).digest("hex").slice(0,32)+".session-token";
 const jwt=await encode({secret,salt,maxAge:600,token:{accessToken:"synthetic-fixture",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,
  identity:{tenantId:org,userId:actor,userType:"zitadel",roles:[]}}});
 await context.addCookies([{name:salt,value:jwt,url:origin,httpOnly:true,sameSite:"Lax"},
  {name:"shuomi_effective_organization",value:org,url:origin,httpOnly:true,sameSite:"Lax"}]);
 const bailian=process.env.PLATFORM_MODELS_FIXTURE_PLAIN_CHAT_VENDOR==="bailian";
 const path=bailian?"/bailian-plain-chat-verification":"/openai-plain-chat-verification";
 const connection=process.env.PLATFORM_MODELS_FIXTURE_CONNECTION!,good=process.env.PLATFORM_MODELS_FIXTURE_MODEL_A!,
  wrong=process.env.PLATFORM_MODELS_FIXTURE_MODEL_B!,held=process.env.PLATFORM_MODELS_FIXTURE_MODEL_C!;
 const writes:string[]=[];
 await page.route("**/*",async route=>{
  const req=route.request(),url=new URL(req.url());
  if(url.origin!==origin)return route.abort();
  if(url.pathname==="/api/workbench/context")return route.fulfill({json:{
   user:{id:actor},homeOrganizationId:org,effectiveOrganizationId:org,effectiveMemberId:member,selectionRequired:false,
   aiWorkbenchAvailable:true,aiWorkbenchExecutionKind:"product.content.localize",aiWorkbenchChatTurnsReady:false,
   aiWorkbenchPlanningReadiness:"AVAILABLE",organizations:[{id:org,name:"平台合成验收",roles:["platform_admin"],
    permissions:["listingkit.platform_admin","listingkit.admin.write"],capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":false}}]}});
  if(req.method()==="POST"){
   expect(url.pathname).toContain(path);
   writes.push(req.postDataJSON().model);
  }
  return route.continue();
 });
 const start=page.getByRole("button",{name:"测试普通聊天",exact:true});
 const row=(model:string)=>page.getByRole("button").filter({hasText:model}).first();
 await page.setViewportSize({width:1440,height:960});
 await page.goto("/workbench/account/organization/platform-models?section=providers&providerStep=detail&providerChannel="+connection);
 await expect(page.getByRole("heading",{name:bailian?"百炼北京验收账号":"First official account",exact:true})).toBeVisible({timeout:65000});
 await row(good).click();
 await expect(page.getByText(bailian?/发送一条固定样例，平台承担费用，最高预计 ¥0.000212/:/发送一条固定样例，平台承担费用，最高预计 US/)).toBeVisible();
 await expect(start).toBeEnabled();
 expect(writes).toHaveLength(0);
 await page.screenshot({path:info.outputPath("ordinary-chat-test-offer.png"),animations:"disabled"});
 await start.click();
 await expect(page.getByText("普通聊天测试通过",{exact:true})).toBeVisible({timeout:20000});
 await expect(page.getByText("测试回复：OK",{exact:true})).toBeVisible();
 await expect(page.getByText("用量：输入 24，输出 2，合计 26 token",{exact:true})).toBeVisible();
 await expect(page.getByText("这次回复和用量已核验，尚不能向企业开放普通聊天。",{exact:true})).toBeVisible();
 await expect(row(good)).not.toContainText("已开放 1 家");
 await expect(start).toHaveCount(0);
 expect(writes).toEqual([good]);
 await page.screenshot({path:info.outputPath("ordinary-chat-verified.png"),animations:"disabled"});
 await page.reload();
 await row(good).click();
 await expect(page.getByText("普通聊天测试通过",{exact:true})).toBeVisible();
 expect(writes).toEqual([good]);
 await row(wrong).click();
 await start.click();
 await expect(page.getByText("本次结果待核实",{exact:true})).toBeVisible({timeout:20000});
 await expect(page.getByText("普通聊天测试通过",{exact:true})).toHaveCount(0);
 await expect(page.getByText("测试回复：OK",{exact:true})).toHaveCount(0);
 await page.setViewportSize({width:390,height:844});
 const original=page.getByRole("button",{name:"查看本次结果",exact:true});
 await original.click();
 await expect(page.getByText("本次结果待核实",{exact:true})).toBeVisible();
 await expect(page.getByRole("button",{name:"继续原测试",exact:true})).toHaveCount(0);
 await page.screenshot({path:info.outputPath("ordinary-chat-unknown-mobile.png"),animations:"disabled",fullPage:true});
 expect(writes).toEqual([good,wrong]);
 await row(held).click();
 await start.click();
 await expect(page.getByText("前一次平台测试仍待核实，未发送新请求。",{exact:true})).toBeVisible();
 expect(writes).toEqual([good,wrong,held]);
});
