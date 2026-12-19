import {createHash} from "node:crypto";
import {encode} from "@auth/core/jwt";
import {expect,test} from "@playwright/test";

const secret="bailian-enterprise-provider-fixture";
test.skip(process.env.ENTERPRISE_BAILIAN_BROWSER_FIXTURE!=="1"||process.env.AUTH_SECRET!==secret,"loopback Go/PG/TLS catalog only");

test("register a Beijing BaiLian account, load its directory and save a draft in the same place",async({page,context,baseURL},info)=>{
 const origin=baseURL!,organization="org-a",user="fixture-operator",member="member-org-a";
 const salt="shuomi."+createHash("sha256").update(JSON.stringify([origin,"https://enterprise-bailian.invalid","enterprise-bailian-fixture"])).digest("hex").slice(0,32)+".session-token";
 const token=await encode({secret,salt,maxAge:600,token:{accessToken:"synthetic-fixture",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,
  identity:{tenantId:organization,userId:user,userType:"zitadel",roles:[]}}});
 await context.addCookies([{name:salt,value:token,url:origin,httpOnly:true,sameSite:"Lax"},{name:"shuomi_effective_organization",value:organization,url:origin,httpOnly:true,sameSite:"Lax"}]);
 const width=process.env.ENTERPRISE_BAILIAN_BROWSER_WIDTH==="390"?390:1440;
 await page.setViewportSize({width,height:900});
 const posted:string[]=[];
 await page.route("**/*",route=>{
  const req=route.request(),url=new URL(req.url());
  if(url.origin!==origin)return route.abort();
  if(url.pathname==="/api/workbench/context")return route.fulfill({json:{
   user:{id:user},homeOrganizationId:organization,effectiveOrganizationId:organization,effectiveMemberId:member,selectionRequired:false,
   aiWorkbenchAvailable:true,aiWorkbenchPlanningReadiness:"AVAILABLE",organizations:[{id:organization,name:"测试企业",roles:["listingkit_admin"],
    permissions:["workbench.agent.configure","workbench.ai.credentials.manage","workbench.ai.channels.manage","workbench.ai.connection.test"]}],
  }});
  if(req.method()==="POST"&&url.pathname.startsWith("/api/model-route-pricing/"))posted.push(url.pathname.slice("/api/model-route-pricing/".length));
  return route.continue();
 });
 const providers="/workbench/account/organization/model-route-pricing?view=provider-models";
 await page.goto(providers);
 await page.getByRole("button",{name:"添加渠道",exact:true}).click();
 const dialog=page.getByRole("dialog");
 const keyField=dialog.getByLabel("服务密钥",{exact:true});
 await keyField.fill("synthetic-other-provider");
 await dialog.getByText("查看常用模型提供商").click();
 await dialog.getByRole("button",{name:"选用阿里云百炼（千问）模板"}).click();
 await expect(keyField).toHaveValue("");
 await page.getByLabel("渠道名称",{exact:true}).fill("浏览器测试百炼");
 const workspace=page.getByLabel("北京业务空间 ID",{exact:true});
 await expect(workspace).toHaveAccessibleDescription(/llm-.*业务空间 ID.*不要填写服务地址/);
 await workspace.fill("trial");
 await keyField.fill("synthetic-enterprise-key-A");
 await dialog.getByRole("button",{name:"保存",exact:true}).click();
 await expect(page.getByRole("alert").filter({hasText:"以 llm- 开头的北京业务空间 ID"})).toBeVisible();
 expect(posted).toHaveLength(0);
 await workspace.fill("llm-synthetic01");
 const created=page.waitForResponse(r=>r.url().endsWith("/managed-channels/create")&&r.request().method()==="POST");
 await page.getByRole("dialog").getByRole("button",{name:"保存",exact:true}).click();
 const creation=await created;
 expect(creation.status()).toBe(200);
 const receipt=await creation.json();
 const channel=receipt.result?.connection?.connectionId??receipt.result?.connectionId;
 expect(channel).toMatch(/^uc-[0-9a-f-]+$/);
 await expect(page.getByRole("heading",{name:"浏览器测试百炼",exact:true})).toBeVisible();
 expect(posted).toHaveLength(1);
 await page.getByRole("button",{name:"从百炼加载型号",exact:true}).click();
 await page.getByRole("button",{name:"synthetic-text-draft",exact:true}).click();
 await expect(page.getByLabel("型号",{exact:true})).toHaveValue("synthetic-text-draft");
 await expect(page.getByText("保存只登记草稿，不测试或启用模型。",{exact:true})).toBeVisible();
 expect(posted).toHaveLength(2);
 const saving=page.waitForResponse(r=>r.url().endsWith("/bailian-drafts")&&r.request().method()==="POST");
 await page.getByRole("button",{name:"保存型号草稿",exact:true}).click();
 expect((await saving).status()).toBe(200);
 const draft=page.getByText("synthetic-text-draft · 已登记，未测试",{exact:true});
 await expect(draft).toBeVisible();
 await page.reload();
 await page.getByRole("button",{name:"浏览器测试百炼",exact:true}).click();
 await expect(draft).toBeVisible();
 expect(posted).toEqual([
  "managed-channels/create",
  `managed-channels/${channel}/bailian-model-directory`,
  `managed-channels/${channel}/bailian-drafts`,
 ]);
 expect(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).toBe(true);
 await page.screenshot({path:info.outputPath("beijing-enterprise-draft.png"),animations:"disabled"});
});
