import {createHash} from "node:crypto";
import {encode} from "@auth/core/jwt";
import {expect,test} from "@playwright/test";

const syntheticSecret="codex-chat-compose-synthetic-ui-only";
test.skip(process.env.SHUOMI_PROVIDER_PRESETS_BROWSER!=="1"||process.env.AUTH_SECRET!==syntheticSecret,"requires the isolated PostgreSQL and HTTP fixture");

for(const mode of ["desktop","mobile"])test("presets through the existing browser to PostgreSQL: "+mode,async({page,context,baseURL},info)=>{
 test.setTimeout(90000);
 const origin=baseURL!;
 const session="shuomi."+createHash("sha256").update(JSON.stringify([origin,"https://chat-compose.invalid","chat-compose-fixture"])).digest("hex").slice(0,32)+".session-token";
 let org="enterprise-fixture";
 const signIn=async (organization:string)=>{
  org=organization;
  const token=await encode({secret:syntheticSecret,salt:session,maxAge:600,token:{
   accessToken:"provider-preset-browser-fixture",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,
   identity:{tenantId:org,userId:"fixture-actor",userType:"zitadel",roles:[]}
  }});
  await context.addCookies([{name:session,value:token,url:origin,httpOnly:true,sameSite:"Lax"},
   {name:"shuomi_effective_organization",value:org,url:origin,httpOnly:true,sameSite:"Lax"}]);
 };
 await page.route("**/*",async route=>{
  const address=new URL(route.request().url());
  if(address.origin!==origin)return route.abort();
  if(address.pathname==="/api/workbench/context/effective-organization"){
   const requested=route.request().postDataJSON().organizationId;
   expect(["enterprise-fixture","maintainer-fixture"]).toContain(requested);
   await signIn(requested);
  }
  if(address.pathname==="/api/workbench/context"||address.pathname==="/api/workbench/context/effective-organization")
   return route.fulfill({json:{
    user:{id:"fixture-actor"},homeOrganizationId:"enterprise-fixture",effectiveOrganizationId:org,effectiveMemberId:"fixture-member",selectionRequired:false,
    organizations:["enterprise-fixture","maintainer-fixture"].map(id=>({id,name:id==="enterprise-fixture"?"Synthetic workspace":"Second synthetic workspace",
     roles:["listingkit_admin"],permissions:[
      "workbench.agent.configure","workbench.ai.credentials.manage","workbench.ai.channels.manage","listingkit.platform_admin","listingkit.admin.write"
     ]})),
   }});
  // Provider lists, creation, receipts and readback deliberately run the real
  // Next.js request proxy and the task-owned Go/PG fixture, not an intercept.
  if(address.pathname.startsWith("/api/model-route-pricing/")&&!["/api/model-route-pricing/connections","/api/model-route-pricing/enterprise","/api/model-route-pricing/platform-prices"].includes(address.pathname))
   return route.continue();
  if(address.pathname.endsWith("/connections"))return route.fulfill({json:{organizationId:org,connections:[],canManage:true}});
  if(address.pathname.endsWith("/enterprise")||address.pathname.endsWith("/platform-prices"))return route.fulfill({json:{status:"UNCONFIGURED",revision:null,preview:null}});
  return route.continue();
 });
 await page.setViewportSize(mode==="desktop"?{width:1440,height:960}:{width:390,height:844});
 for(const platform of [false,true]){
  await signIn(platform?"maintainer-fixture":"enterprise-fixture");
  const directory="/workbench/account/organization/"+(platform?"platform-models?section=providers":"model-route-pricing?view=providers");
  if(platform){
   await page.goto(directory);
   await page.getByRole("button",{name:"添加平台渠道",exact:true}).click();
  }else{
   await page.goto("/workbench/account/organization/model-route-pricing");
   await expect(page.getByRole("heading",{level:1,name:"模型与服务",exact:true})).toBeVisible();
   await expect(page.getByRole("table")).toBeVisible();
   await expect(page.getByRole("table").locator("tbody tr")).toHaveCount(3);
   await expect(page.locator("#console-main").getByRole("link",{name:"按业务选模型",exact:true})).toBeVisible();
   await expect(page.getByText("正在读取企业渠道…",{exact:true})).toHaveCount(0);
   await expect(page.locator("#console-main").getByRole("link",{name:"管理提供方",exact:true})).toBeVisible();
   await page.screenshot({path:info.outputPath("enterprise-overview.png"),animations:"disabled"});
   await page.getByRole("link",{name:"添加提供方",exact:true}).click();
  }
  const add=directory+"&providerStep=add";
  const setup=directory+"&providerStep=setup&providerType=deepseek-official-chat-v1";
  await expect(page).toHaveURL(origin+add);
  const card=page.getByRole("button",{name:/^DeepSeek/});
  await expect(card).toBeEnabled();
  if(platform)await expect(page.getByRole("button",{name:/^Anthropic/})).toBeDisabled();
  await page.screenshot({path:info.outputPath(platform?"platform-add.png":"enterprise-add.png"),animations:"disabled"});
  await card.click();
  await expect(page).toHaveURL(origin+setup);
  await expect(page.getByLabel("服务地址",{exact:true})).toHaveValue("https://api.deepseek.com");
  await expect(page.getByLabel("服务地址",{exact:true})).not.toBeEditable();
  await expect(page.getByLabel("渠道名称",{exact:true})).toHaveValue("DeepSeek");
  const name="浏览器 "+mode+(platform?" 平台":" 企业");
  const serviceKey="synthetic-provider-test-key-browser";
  await page.getByLabel("渠道名称",{exact:true}).fill("discarded local name");
  await page.getByLabel("服务密钥",{exact:true}).fill("discarded-local-key");
  await page.goBack();
  await expect(page).toHaveURL(origin+add);
  await expect(page.getByLabel("服务密钥")).toHaveCount(0);
  await page.goForward();
  await expect(page).toHaveURL(origin+setup);
  await expect(page.getByLabel("服务密钥",{exact:true})).toHaveValue("");
  await page.reload();
  await expect(page).toHaveURL(origin+setup);
  await expect(page.getByLabel("渠道名称",{exact:true})).toHaveValue("DeepSeek");
  if(!platform&&mode==="desktop"){
   const switchTo=async (label:string)=>{
    await page.getByRole("button",{name:"我的账户",exact:true}).click();
    await page.getByRole("button",{name:"切换企业",exact:true}).click();
    const dialog=page.getByRole("dialog",{name:"切换企业"});
    await dialog.getByRole("radio",{name:new RegExp("^"+label)}).check();
    await dialog.getByRole("button",{name:"确认切换",exact:true}).click();
   };
   await page.getByLabel("渠道名称",{exact:true}).fill("old-enterprise-name");
   await page.getByLabel("服务密钥",{exact:true}).fill("old-enterprise-key");
   await switchTo("Second synthetic workspace");
   await expect(page).toHaveURL(origin+directory);
   await expect(page.getByLabel("服务密钥")).toHaveCount(0);
   await switchTo("Synthetic workspace");
   await expect(page).toHaveURL(origin+directory);
   await page.getByRole("button",{name:"添加提供方",exact:true}).click();
   await page.getByRole("button",{name:/^DeepSeek/}).click();
   await expect(page.getByLabel("渠道名称",{exact:true})).toHaveValue("DeepSeek");
   await expect(page.getByLabel("服务密钥",{exact:true})).toHaveValue("");
  }
  const steps=page.getByRole("list",{name:"添加进度"});
  await expect(steps).toContainText("查看渠道");
  await expect(steps).not.toContainText("配置用途");
  await page.screenshot({path:info.outputPath(platform?"platform-setup.png":"enterprise-setup.png"),animations:"disabled"});
  await page.getByLabel("渠道名称",{exact:true}).fill(name);
  await page.getByLabel("服务密钥",{exact:true}).fill(serviceKey);
  const saved=page.waitForResponse(r=>r.url().includes("/"+(platform?"platform-channels":"managed-channels")+"/create")&&r.request().method()==="POST");
  await page.getByRole("button",{name:"保存并查看渠道",exact:true}).click();
  const response=await saved;
  expect(response.status(),await response.text()).toBe(200);
  expect(JSON.stringify(response.request().postDataJSON())).not.toContain("baseUrl");
  expect(await response.text()).not.toContain(serviceKey);
  await expect(page.getByRole("heading",{name,exact:true})).toBeVisible();
  await expect(page.getByText(/模型尚未核验，暂不能/)).toBeVisible();
  await expect(page.getByRole("button",{name:/设置开放企业与价目|关联文本模型|去选用模型|获取型号/})).toHaveCount(0);
  await expect.poll(()=>page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).toBe(true);
  await page.screenshot({path:info.outputPath(platform?"platform-saved.png":"enterprise-saved.png"),animations:"disabled"});
  await expect(page.getByRole("heading",{level:1,name,exact:true})).toBeVisible();
  await expect(page.getByText(/模型尚未核验，暂不能/)).toBeVisible();
  const detailUrl=page.url();
  const params=new URL(detailUrl).searchParams;
  expect(params.get("providerStep")).toBe("detail");
  expect(params.get("providerChannel")).toMatch(/^uc-[0-9a-f-]{36}$/);
  expect(params.get("providerFrom")).toBe("setup");
  expect(detailUrl).not.toContain(encodeURIComponent(name));
  expect(detailUrl).not.toContain(serviceKey);
  await page.reload();
  await expect(page).toHaveURL(detailUrl);
  await expect(page.getByRole("heading",{level:1,name,exact:true})).toBeVisible();
  await expect(page.getByText(/模型尚未核验，暂不能/)).toBeVisible();
  await expect(steps.locator("[aria-current=step]")).toContainText("查看渠道");
  await expect(steps).not.toContainText("配置用途");
  await expect(page.getByRole("heading",{name:"模型状态",exact:true})).toBeVisible();
  await expect(page.getByRole("heading",{name:"企业可关联型号",exact:true})).toHaveCount(0);
  if(platform)await page.getByTitle("切换平台渠道").click();
  await page.getByRole("button",{name:platform?/管理平台渠道/:/服务提供方/}).click();
  await expect(page).toHaveURL(origin+directory);
  if(platform){
   await page.getByTitle("切换平台渠道",{exact:true}).click();
   const menu=page.getByRole("dialog",{name:"切换平台渠道",exact:true});
   await menu.getByRole("searchbox",{name:"查找平台渠道"}).fill(name);
   await menu.getByRole("button",{name:new RegExp(name)}).click();
  }else await page.getByRole("button",{name:new RegExp(name)}).click();
  await expect(page.getByRole("heading",{level:1,name,exact:true})).toBeVisible();
  expect(new URL(page.url()).searchParams.has("providerFrom")).toBe(false);
  const browserStorage=await page.evaluate(()=>JSON.stringify({...sessionStorage,...localStorage}));
  for(const privateDraft of [serviceKey,"discarded-local-key","old-enterprise-key"])expect(browserStorage).not.toContain(privateDraft);
 }
});
