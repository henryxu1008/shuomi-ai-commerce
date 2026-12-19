import {createHash} from "node:crypto";
import {encode} from "@auth/core/jwt";
import {expect,test} from "@playwright/test";

const secret="registered-plain-chat-synthetic-fixture-only";
test.skip(process.env.REGISTERED_CHAT_BROWSER_FIXTURE!=="1"||process.env.AUTH_SECRET!==secret,"isolated Gin and synthetic signed-in browser only");

test("Edge: configure two official OpenAI Responses models from the ordinary Chat settings",async({page,context,baseURL},info)=>{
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

 const a="gpt-5.4-mini-2026-03-17",b="gpt-5.4-2026-03-05",revoked="fixture-old-2026-03-01";
 const settings="/workbench/account/organization/model-route-pricing";
 const open=async()=>{
  const launch=page.getByRole("button",{name:"选择普通聊天模型",exact:true});
  await expect(launch).toBeEnabled({timeout:45000});
  await launch.click();
  return page.getByRole("dialog",{name:"选择普通聊天模型"});
 };
 const choose=async(model:string,checkCompatible:boolean)=>{
  const dialog=await open();
  const account=dialog.getByLabel("服务账号",{exact:true});
  if(checkCompatible){
   await expect(account.locator("option").filter({hasText:"Compatible provider fixture"})).toHaveCount(0);
  }
  await account.selectOption({label:"OpenAI text fixture"});
  await dialog.getByLabel("型号 ID",{exact:true}).selectOption(model);
  await expect(dialog.getByText(/接口：Responses/)).toBeVisible();
  const stored=page.waitForResponse(r=>r.url().endsWith("/api/model-route-pricing/enterprise/registered-chat/select")&&r.request().method()==="POST");
  await dialog.getByRole("button",{name:"保存并选用"}).click();
  const response=await stored;
  expect(response.status()).toBe(200);
  expect(response.request().postDataJSON()).toMatchObject({model,protocol:"responses"});
  await expect(dialog).toHaveCount(0);
  await expect(page.getByText(model,{exact:true}).last()).toBeVisible();
 };
 const send=async(prompt:string,model:string,first:boolean,count:number,label="Registered reply via "+model)=>{
   const field=page.getByRole("textbox",{name:"需求",exact:true});
   await expect(field).toBeEnabled({timeout:45000});await field.fill(prompt);
   await page.getByRole("button",{name:first?"开始对话":"发送消息",exact:true}).click();
   await expect(page.getByText(label,{exact:true})).toHaveCount(count,{timeout:45000});
 };
 await page.goto(settings);
 const recovery=await open();
 const field=recovery.getByLabel("型号 ID",{exact:true});
 await expect(field).toHaveValue(revoked);
 await field.selectOption("");await field.selectOption(revoked);
 const fallback=recovery.getByRole("button",{name:"切回旧接口",exact:true});
 await expect(fallback).toBeVisible();
 await fallback.click();
 const legacy=page.waitForResponse(r=>r.url().endsWith("/api/model-route-pricing/enterprise/registered-chat/select")&&r.request().method()==="POST");
 await recovery.getByRole("button",{name:"保存并选用"}).click();
 const legacyResult=await legacy;
 expect(legacyResult.status()).toBe(200);
 expect(legacyResult.request().postDataJSON()).toMatchObject({model:revoked,protocol:"chat-completions"});
 await expect(recovery).toHaveCount(0);
 expect(sends).toHaveLength(0);
 await page.goto("/workbench/ai/chat/new");
 await send("After explicit fallback",revoked,true,1,"Explicit legacy fallback");
 await page.goto(settings);
 await choose(a,true);
 const opened=await open();
 await expect(opened.getByText(/接口：Responses/)).toBeVisible();
 await page.screenshot({path:info.outputPath("registered-official-protocol-selected.png"),animations:"disabled"});
 await opened.getByRole("button",{name:"取消",exact:true}).click();
 await page.goto("/workbench/ai/chat/new");
 await send("First official Edge question",a,true,1);
 await send("Follow-up on the first Edge question",a,false,2);
 await expect(page).toHaveURL(/\/workbench\/ai\/chat\/[0-9a-f-]{36}/);
 const chat=page.url();
 await page.reload();
 await expect(page.getByText("Registered reply via "+a,{exact:true})).toHaveCount(2);
 await page.goto(settings);
 await page.setViewportSize({width:390,height:844});
 await choose(b,false);
 await page.goto(chat);
 await send("Different model, same conversation",b,false,1);
 expect(sends).toHaveLength(4);
 expect(new Set(sends).size).toBe(4);
 await page.screenshot({path:info.outputPath("switched-official-model-390px.png"),animations:"disabled"});
});
