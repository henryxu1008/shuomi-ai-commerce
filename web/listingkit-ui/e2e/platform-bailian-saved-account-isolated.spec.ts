import {createHash} from "node:crypto";
import {encode} from "@auth/core/jwt";
import {expect,test} from "@playwright/test";

const secret="registered-platform-models-synthetic-fixture";
test.skip(process.env.PLATFORM_MODELS_BROWSER_FIXTURE !== "1" ||
  process.env.PLATFORM_MODELS_FIXTURE_BAILIAN_SETUP !== "1" ||
  process.env.AUTH_SECRET !== "registered-platform-models-synthetic-fixture",
  "requires the isolated Bailian registration and disposable PostgreSQL");

test("a saved Bailian account is visible without opening the account dropdown or claiming that a model works",async({page,context,baseURL},info)=>{
 const origin=baseURL!,org="setup-browser-org",user="setup-browser-admin",member="setup-browser-member";
 const salt="shuomi."+createHash("sha256").update(JSON.stringify([origin,"https://registered-platform-models.invalid","registered-platform-models-fixture"])).digest("hex").slice(0,32)+".session-token";
 const jwt=await encode({secret,salt,maxAge:600,token:{accessToken:"synthetic-fixture",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,
  identity:{tenantId:org,userId:user,userType:"zitadel",roles:[]}}});
 await context.addCookies([{name:salt,value:jwt,url:origin,httpOnly:true,sameSite:"Lax"},
  {name:"shuomi_effective_organization",value:org,url:origin,sameSite:"Lax"}]);
 const writes:string[]=[],pages:number[]=[];
 let loseDraftAck=false, draftCommitted=false;
 await page.route("**/*",async route=>{
  const req=route.request(),url=new URL(req.url());
  if(url.origin!==origin)return route.abort();
  if(url.pathname==="/api/workbench/context")return route.fulfill({json:{
   user:{id:user},homeOrganizationId:org,effectiveOrganizationId:org,effectiveMemberId:member,selectionRequired:false,
   aiWorkbenchAvailable:true,aiWorkbenchExecutionKind:"product.content.localize",aiWorkbenchChatTurnsReady:false,
   aiWorkbenchPlanningReadiness:"AVAILABLE",organizations:[{id:org,name:"平台验收",roles:["platform_admin"],
    permissions:["listingkit.platform_admin","listingkit.admin.write"],capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":false}}]}});
  if(req.method()==="POST"&&url.pathname.endsWith("/bailian-model-directory")){
   pages.push(req.postDataJSON().page);
   return route.continue();
  }
  if(req.method()==="POST"){
   expect(url.pathname).toMatch(/\/platform-channels\/(create|uc-[0-9a-f-]+\/publish)$/);
   writes.push(url.pathname);
   if(loseDraftAck&&url.pathname.endsWith("/publish")){
    loseDraftAck=false;
    const committed=await route.fetch({maxRetries:0});
    expect(committed.status()).toBe(200);
    draftCommitted=true;
    return route.abort("failed");
   }
  }
  return route.continue();
 });
 const overview=origin+"/workbench/account/organization/platform-models?section=providers";
 await page.setViewportSize({width:1300,height:920});
 await page.goto(overview);
 await page.getByRole("button",{name:"添加平台渠道"}).click();
 await page.getByRole("button",{name:/^阿里云百炼 /}).click();
 await page.getByLabel(/^北京业务空间地址/).fill("https://isolated-ui-test.cn-beijing.maas.aliyuncs.com");
 await page.getByLabel("服务密钥").fill("isolated-synthetic-bailian-secret");
 const save=page.waitForResponse(r=>r.url().endsWith("/platform-channels/create")&&r.request().method()==="POST");
 await page.getByRole("button",{name:"保存并查看渠道"}).click();
 expect((await save).status()).toBe(200);
 const heading=page.getByRole("heading",{level:2,name:/^阿里云百炼/});
 await expect(heading).toBeVisible();
 await expect(page).toHaveURL(url=>url.searchParams.get("providerStep")==="detail"&&
  /^uc-[0-9a-f-]+$/.test(url.searchParams.get("providerChannel")??""));
 const exact=page.url();
 await expect(page.getByText("尚未添加型号。",{exact:true})).toBeVisible();
 await expect(page.getByText("尚未向企业开放",{exact:true})).toBeVisible();
 await expect(page.getByRole("button",{name:"从提供方加载型号",exact:true})).toBeVisible();
 await expect(page.getByRole("button",{name:"测试普通聊天",exact:true})).toHaveCount(0);
 await page.reload();
 await expect(heading).toBeVisible();
 expect(page.url()).toBe(exact);
 await page.screenshot({path:info.outputPath("bailian-saved-account-detail.png"),animations:"disabled"});
 await page.getByTitle("切换平台渠道").click();
 await page.getByRole("dialog",{name:"切换平台渠道"}).getByRole("button",{name:"管理平台渠道",exact:true}).click();
 await expect(page).toHaveURL(overview);
 const accounts=page.getByRole("navigation",{name:"平台提供方账号"});
 await expect(accounts.getByRole("button",{name:"查看 已有 OpenAI"})).toBeVisible();
 await expect(accounts.getByRole("button",{name:"查看 阿里云百炼"})).toBeVisible();
 await page.screenshot({path:info.outputPath("both-platform-accounts-visible.png"),animations:"disabled"});
 await page.reload();
 await accounts.getByRole("button",{name:"查看 阿里云百炼"}).click();
 await expect(heading).toBeVisible();
 await expect(page.getByText("尚未添加型号。",{exact:true})).toBeVisible();
 expect(writes).toHaveLength(1);
 const add=page.getByRole("button",{name:"添加型号",exact:true});
 expect(pages).toHaveLength(0);
 await add.click();
 const dialog=page.getByRole("dialog",{name:"添加百炼型号"});
 await expect(dialog.getByRole("textbox")).toHaveCount(0);
 const name="fixture-bailian-reviewed-name";
 await dialog.getByRole("button",{name:"选择型号 "+name}).click();
 const accepted=page.waitForResponse(r=>r.url().endsWith("/publish")&&r.request().method()==="POST");
 await dialog.getByRole("button",{name:"添加型号",exact:true}).click();
 expect((await accepted).status()).toBe(200);
 await expect(dialog.getByText(name+" · 已添加",{exact:true})).toBeVisible();
 await dialog.getByRole("button",{name:"完成",exact:true}).click();
 const model=page.getByRole("button").filter({hasText:name});
 await expect(model).toHaveAttribute("aria-pressed","true");
 await expect(page.getByRole("heading",{name,exact:true})).toBeVisible();
 expect(writes).toHaveLength(2);
 await page.reload();
 await expect(heading).toBeVisible();
 await expect(model).toBeVisible();
 await expect(model).toContainText("已登记，未测试");
 await expect(page.getByText("此型号只有登记草稿，暂不能调用测试。",{exact:true})).toBeVisible();
 await expect(page.getByText("只登记在当前百炼账号；未调用提供方，未向企业开放。",{exact:true})).toBeVisible();
 await expect(page.getByRole("button",{name:"价格与企业开放"})).toHaveCount(0);
 await expect(page.getByRole("button",{name:"测试普通聊天"})).toHaveCount(0);
 await page.screenshot({path:info.outputPath("bailian-draft-on-existing-account.png"),animations:"disabled"});
 expect(writes).toHaveLength(2);
 await add.click();
 const recover="fixture-draft-receipt";
 await dialog.getByRole("button",{name:"选择型号 "+recover}).click();
 expect(pages).toEqual([1,1]);
 loseDraftAck=true;
 await dialog.getByRole("button",{name:"添加型号",exact:true}).click();
 await expect.poll(()=>draftCommitted).toBe(true);
 await expect(dialog.getByText(recover+" · 结果待核实",{exact:true})).toBeVisible();
 const receipt=page.waitForResponse(r=>r.url().includes("/bailian-chat-draft-receipts/")&&r.request().method()==="GET");
 await dialog.getByRole("button",{name:"查询本次结果",exact:true}).click();
 expect((await receipt).status()).toBe(200);
 await expect(page.getByRole("heading",{name:recover,exact:true})).toBeVisible();
 await expect(page.getByRole("button").filter({hasText:recover})).toHaveAttribute("aria-pressed","true");
 expect(writes).toHaveLength(3); // One account, two drafts, no duplicate write on readback.
});
