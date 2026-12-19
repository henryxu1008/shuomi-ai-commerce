import {createHash} from "node:crypto";
import {encode} from "@auth/core/jwt";
import {expect,test} from "@playwright/test";

const secret="registered-plain-chat-synthetic-fixture-only";
test.skip(process.env.REGISTERED_CHAT_BROWSER_FIXTURE!=="1"||process.env.AUTH_SECRET!==secret,"isolated Gin and synthetic signed-in browser only");

test("save and switch an enterprise model, then send ordinary Chat on the chosen account",async({page,context,baseURL},info)=>{
 const origin=baseURL!,organization="B",user="admin",member="member-B-admin";
 const salt="shuomi."+createHash("sha256").update(JSON.stringify([origin,"https://registered-plain-chat.invalid","registered-plain-chat-fixture"])).digest("hex").slice(0,32)+".session-token";
 const token=await encode({secret,salt,maxAge:600,token:{accessToken:user,expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,
  identity:{tenantId:organization,userId:user,userType:"zitadel",roles:[]}}});
 await context.addCookies([{name:salt,value:token,url:origin,httpOnly:true,sameSite:"Lax"},
  {name:"shuomi_effective_organization",value:organization,url:origin,httpOnly:true,sameSite:"Lax"}]);
 await page.setViewportSize({width:1440,height:920});
 const sends:string[]=[];
 await page.route("**/*",route=>{
  const r=route.request(),url=new URL(r.url());
  if(url.origin!==origin)return route.abort();
  if(url.pathname==="/api/workbench/context")return route.fulfill({json:{
   user:{id:user},homeOrganizationId:organization,effectiveOrganizationId:organization,effectiveMemberId:member,selectionRequired:false,
   aiWorkbenchAvailable:true,aiWorkbenchExecutionKind:"product.content.localize",aiWorkbenchChatTurnsReady:false,aiWorkbenchPlanningReadiness:"AVAILABLE",
   organizations:[{id:organization,name:"普通聊天合成验收",roles:["listingkit_admin"],permissions:["workbench.chat.use","workbench.chat.read","workbench.agent.configure"],capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}],
  }});
  if(r.method()==="POST"&&/\/api\/workbench\/chat\/conversations\/[^/]+\/messages$/.test(url.pathname))sends.push(r.headers()["idempotency-key"]);
  return route.continue();
 });

 const settings="/workbench/account/organization/model-route-pricing";
 const panel=page.getByRole("row").filter({has:page.getByRole("rowheader",{name:/^普通聊天/})});
 const openChoice=async ()=>{
  await panel.getByRole("button",{name:"选择普通聊天模型",exact:true}).click();
  return page.getByRole("dialog",{name:"选择普通聊天模型"});
 };
 const connect=async (label:string,model:string)=>{
  const dialog=await openChoice();
  await dialog.getByLabel("服务账号",{exact:true}).selectOption({label});
  await dialog.getByLabel("型号 ID",{exact:true}).selectOption(model);
  await dialog.getByText("高级：旧接口",{exact:true}).click();
  await dialog.getByLabel("使用旧接口 Chat Completions",{exact:true}).check();
  const request=page.waitForResponse(r=>r.url().endsWith("/api/model-route-pricing/enterprise/registered-chat/select")&&r.request().method()==="POST");
  await page.getByRole("button",{name:"保存并选用"}).click();
  expect((await request).status()).toBe(200);
  await expect(panel.getByText(model,{exact:true}).last()).toBeVisible();
 };
 const send=async(prompt:string,model:string,first:boolean,expected="Text from "+model)=>{
  const field=page.getByRole("textbox",{name:"需求",exact:true});
  await expect(field).toBeEnabled({timeout:45000});
  await field.fill(prompt);
  await page.getByRole("button",{name:first?"开始对话":"发送消息",exact:true}).click();
  await expect(page.getByText(expected,{exact:true}).last()).toBeVisible({timeout:30000});
 };
 const first="fixture-first-2026-03-17",second="fixture-second-2026-03-17";
 await page.goto(settings);
 await connect("Synthetic first provider",first);
 await page.screenshot({path:info.outputPath("configured-first-account.png"),animations:"disabled"});
 await page.goto("/workbench/ai/chat/new");
 await send("Browser first message to account A",first,true);
 await send("Browser follow up only on account A",first,false);
 await page.goto(settings);
 await page.setViewportSize({width:390,height:844});
 await connect("Synthetic second provider",second);
 await page.screenshot({path:info.outputPath("configured-second-account-mobile.png"),animations:"disabled"});
 await page.goto("/workbench/ai/chat/new");
 await send("Browser first message to account B",second,true);
 await page.goto(settings);
 let dialog=await openChoice();
 await dialog.getByLabel("已保存型号",{exact:true}).selectOption({label:"使用原默认"});
 await dialog.getByRole("button",{name:"保存并选用"}).click();
 await expect(dialog).toHaveCount(0);
 await expect(panel.getByText("沿用原设置",{exact:true}).first()).toBeVisible();
 dialog=await openChoice();
 await expect(dialog.getByLabel("已保存型号",{exact:true}).locator("option")).toHaveCount(4);
 await dialog.getByRole("button",{name:"取消"}).click();
 await page.goto("/workbench/ai/chat/new");
 await send("A browser message after restoring the default","",true,"Original default restored");
 expect(new Set(sends).size).toBe(4);
 expect(sends).toHaveLength(4);
});
