import {createHash} from "node:crypto";
import {encode} from "@auth/core/jwt";
import {expect,test} from "@playwright/test";

test.skip(process.env.PLATFORM_MODELS_BROWSER_FIXTURE !== "1" ||
  process.env.PLATFORM_MODELS_FIXTURE_BAILIAN_DIRECTORY !== "1" ||
  process.env.AUTH_SECRET !== "registered-platform-models-synthetic-fixture",
  "requires the isolated Bailian catalog and disposable PostgreSQL");

test("read the saved Bailian workspace catalog, paginate, and explicitly save an untested draft",async({page,context,baseURL},info)=>{
 const origin=baseURL!,org="bailian-dir-fixture-org",user="bailian-dir-fixture-admin",member="bailian-dir-fixture-member";
 const salt="shuomi."+createHash("sha256").update(JSON.stringify([origin,"https://registered-platform-models.invalid","registered-platform-models-fixture"])).digest("hex").slice(0,32)+".session-token";
 const jwt=await encode({secret:"registered-platform-models-synthetic-fixture",salt,maxAge:600,token:{accessToken:"synthetic-fixture",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,
  identity:{tenantId:org,userId:user,userType:"zitadel",roles:[]}}});
 await context.addCookies([{name:salt,value:jwt,url:origin,httpOnly:true,sameSite:"Lax"},
  {name:"shuomi_effective_organization",value:org,url:origin,sameSite:"Lax"}]);
 const posts:string[]=[];
 await page.route("**/*",async route=>{
  const req=route.request(),url=new URL(req.url());
  if(url.origin!==origin)return route.abort();
  if(url.pathname==="/api/workbench/context")return route.fulfill({json:{
   user:{id:user},homeOrganizationId:org,effectiveOrganizationId:org,effectiveMemberId:member,selectionRequired:false,
   aiWorkbenchAvailable:true,aiWorkbenchExecutionKind:"product.content.localize",aiWorkbenchChatTurnsReady:false,
   aiWorkbenchPlanningReadiness:"AVAILABLE",organizations:[{id:org,name:"平台验收",roles:["platform_admin"],
    permissions:["listingkit.platform_admin","listingkit.admin.write"],capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":false}}]}});
  if(req.method()==="POST"){
   expect(url.pathname).toMatch(/\/platform-channels\/uc-[0-9a-f-]+\/(name|bailian-model-directory|publish)$/);
   posts.push(url.pathname.split("/").at(-1)!);
   if(url.pathname.endsWith("/name")){
    const input=req.postDataJSON();
    expect(input).toEqual({expectedMemberId:member,input:{name:"百炼 · 店铺运营",expectedRevision:"1"}});
    const response=await route.fetch();
    expect(response.status()).toBe(200);
    return route.abort(); // real BFF+Go+PG save, lost acknowledgement
   }
  }
  return route.continue();
 });
 const overview=origin+"/workbench/account/organization/platform-models?section=providers";
 const width=process.env.PLATFORM_MODELS_FIXTURE_ACCOUNT_WIDTH==="390"?390:1300;
 await page.setViewportSize({width,height:width===390?844:920});
 await page.goto(overview);
 const list=page.getByRole("navigation",{name:"平台提供方账号"});
 await list.getByRole("button",{name:"查看 另一个百炼账号"}).click();
 await page.getByRole("button",{name:"手动添加",exact:true}).click();
 let dialog=page.getByRole("dialog",{name:"添加百炼型号"});
 await expect(dialog.getByRole("button",{name:"从百炼加载"})).toHaveCount(0);
 await expect(dialog.getByLabel("准确型号")).toBeEditable();
 await dialog.getByRole("button",{name:"取消",exact:true}).click();
 const management=page.getByRole("dialog",{name:"账号管理"});
 const manage=page.getByRole("button",{name:"管理账号",exact:true});
 await manage.click();
 await expect(management.getByText("另一个百炼账号",{exact:true})).toBeVisible();
 await expect(management.getByRole("button",{name:"更换服务密钥"})).toBeVisible();
 await expect(management.getByRole("button",{name:"停用渠道"})).toBeVisible();
 await page.screenshot({path:info.outputPath("bailian-account-management.png"),animations:"disabled"});
 await management.getByRole("button",{name:"更换服务密钥"}).click();
 const rotate=page.getByRole("dialog",{name:"保存新密钥"});
 await expect(rotate.getByLabel("服务密钥")).toHaveAttribute("type","password");
 await expect(management).toHaveCount(0);
 await rotate.getByRole("button",{name:"取消",exact:true}).click();
 await expect(manage).toBeFocused();
 await manage.click();
 await management.getByRole("button",{name:"停用渠道"}).click();
 const disable=page.getByRole("dialog",{name:"停用平台渠道"});
 await expect(disable.getByText(/已登记的型号和原设置会保留/)).toBeVisible();
 await disable.getByRole("button",{name:"取消",exact:true}).click();
 expect(posts).toHaveLength(0);
 await page.getByTitle("切换平台渠道").click();
 await page.getByRole("dialog",{name:"切换平台渠道"}).getByRole("button",{name:"管理平台渠道",exact:true}).click();
 await list.getByRole("button",{name:"查看 已有百炼账号"}).click();
 await manage.click();
 await management.getByRole("button",{name:"修改名称",exact:true}).click();
 await expect(management.getByLabel("显示名称")).toHaveValue("已有百炼账号");
 await management.getByLabel("显示名称").fill("百炼 · 店铺运营");
 await management.getByRole("button",{name:"保存名称",exact:true}).click();
 await expect(management.getByText("暂未确认是否保存，请查询原结果。")).toBeVisible();
 expect(posts).toEqual(["name"]);
 await page.reload();
 await manage.click();
 const receipt=page.waitForResponse(res=>res.url().includes("/name/receipts/")&&res.request().method()==="GET");
 await management.getByRole("button",{name:"查询原保存结果",exact:true}).click();
 expect((await receipt).status()).toBe(200);
 await expect(management.getByText("名称已保存。")).toBeVisible();
 await expect(management.getByText("百炼 · 店铺运营",{exact:true})).toBeVisible();
 await expect.poll(()=>page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
 await page.screenshot({path:info.outputPath("platform-account-rename-"+width+".png"),animations:"disabled"});
 await management.getByRole("button",{name:"关闭账号管理",exact:true}).click();
 await expect(page.getByRole("button",{name:"百炼 · 店铺运营",exact:true})).toBeVisible();
 expect(posts).toEqual(["name"]); // no second write, no supplier call for rename
 const toolbarDirectory=page.getByRole("button",{name:"获取模型列表",exact:true}),toolbarCheck=page.getByRole("button",{name:"核对连接设置",exact:true});
 if(width===390){const d=await toolbarDirectory.boundingBox(),c=await toolbarCheck.boundingBox();expect(d!.width).toBeGreaterThan(110);expect(d!.x+d!.width).toBeLessThan(391);expect(Math.abs(d!.y-c!.y)).toBeLessThan(35);}
 await toolbarDirectory.click();
 dialog=page.getByRole("dialog",{name:"添加百炼型号"});
 await expect(dialog.getByRole("button",{name:"从百炼加载"})).toBeVisible();
 expect(posts).toEqual(["name"]);
 const first=page.waitForResponse(res=>res.url().endsWith("/bailian-model-directory")&&res.request().method()==="POST");
 await dialog.getByRole("button",{name:"从百炼加载"}).click();
 const read=await first;
 expect(read.status()).toBe(200);
 const value=await read.json();expect(value.result).toMatchObject({page:1,hasMore:true,models:["text-candidate-one"]});
 expect(JSON.stringify(value)).not.toMatch(/NOT-A-PLATFORM-TARIFF|ignored upstream name|synthetic-exact-workspace-key/);
 await expect(dialog.getByRole("button",{name:"选择型号 text-candidate-one"})).toBeVisible();
 await expect(dialog.getByText("image-only-candidate")).toHaveCount(0);
 await expect(dialog.getByText(/不代表当前密钥能调用/)).toBeVisible();
 await page.screenshot({path:info.outputPath("bailian-catalog-first-page.png"),animations:"disabled"});
 await page.waitForTimeout(3100); // the bounded seller-side read cooldown
 await dialog.getByRole("button",{name:"下一页",exact:true}).click();
 await expect(dialog.getByRole("button",{name:"选择型号 text-candidate-two"})).toBeVisible();
 await expect(dialog.getByRole("button",{name:"下一页",exact:true})).toBeDisabled();
 await dialog.getByRole("button",{name:"选择型号 text-candidate-two"}).click();
 await expect(dialog.getByLabel("准确型号")).toHaveValue("text-candidate-two");
 expect(posts).toEqual(["name","bailian-model-directory","bailian-model-directory"]); // no auto-publish
 await dialog.getByRole("button",{name:"添加型号",exact:true}).click();
 await expect(dialog.getByText("text-candidate-two · 已添加",{exact:true})).toBeVisible();
 await dialog.getByRole("button",{name:"完成",exact:true}).click();
 await expect(page.getByRole("heading",{name:"text-candidate-two",exact:true})).toBeVisible();
 await expect(page.getByText("已登记，未测试",{exact:true}).first()).toBeVisible();
 await page.reload();
 await expect(page.getByText("text-candidate-two",{exact:true}).first()).toBeVisible();
 await page.getByRole("button",{name:"手动添加",exact:true}).click();
 const after=page.getByRole("dialog",{name:"添加百炼型号"});
 await page.waitForTimeout(3100);
 await after.getByRole("button",{name:"从百炼加载"}).click();
 await expect(after.getByText(/当前密钥没有读取百炼目录的权限/)).toBeVisible();
 await expect(after.getByText("UPSTREAM-BODY-NOT-FOR-UI")).toHaveCount(0);
 await after.getByLabel("准确型号").fill("manual-only-candidate");
 await expect(after.getByLabel("准确型号")).toHaveValue("manual-only-candidate");
 expect(posts).toEqual(["name","bailian-model-directory","bailian-model-directory","publish","bailian-model-directory"]);
});
