import {createHash} from "node:crypto";
import {encode} from "@auth/core/jwt";
import {expect,test} from "@playwright/test";

const secret="registered-platform-models-synthetic-fixture", model="gpt-6.2-sol";
test.skip(process.env.PLATFORM_MODELS_BROWSER_FIXTURE!=="1"||process.env.PLATFORM_MODELS_FIXTURE_SOL_PROBE!=="1"||process.env.AUTH_SECRET!==secret,
 "real Gin and disposable PostgreSQL; independently issued synthetic approval and no supplier socket");

test("Sol confirmation submits one fake paid request and an unacknowledged result is only read",async({page,context,baseURL},info)=>{
 const origin=baseURL!,org="sol-probe-fixture-org",actor="sol-probe-fixture-actor",member="sol-probe-fixture-member";
 const a=process.env.PLATFORM_MODELS_FIXTURE_CONNECTION!,b=process.env.PLATFORM_MODELS_FIXTURE_SECOND!;
 const salt="shuomi."+createHash("sha256").update(JSON.stringify([origin,"https://registered-platform-models.invalid","registered-platform-models-fixture"])).digest("hex").slice(0,32)+".session-token";
 const jwt=await encode({secret,salt,maxAge:600,token:{accessToken:"sol-probe-fixture-only",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,
  identity:{tenantId:org,userId:actor,userType:"zitadel",roles:[]}}});
 await context.addCookies([{name:salt,value:jwt,url:origin,httpOnly:true,sameSite:"Lax"},{name:"shuomi_effective_organization",value:org,url:origin,sameSite:"Lax"}]);
 const writes:{account:string;key:string}[]=[],reads:string[]=[],originalReads:{account:string;key:string}[]=[],external:string[]=[],otherWrites:string[]=[];
 let dropped=false;
 await page.route("**/*",async route=>{
  const req=route.request(),url=new URL(req.url());
  if(url.origin!==origin){external.push(url.host);return route.abort()}
  if(url.pathname==="/api/workbench/context")return route.fulfill({json:{
   user:{id:actor},homeOrganizationId:org,effectiveOrganizationId:org,effectiveMemberId:member,selectionRequired:false,aiWorkbenchAvailable:true,
   aiWorkbenchExecutionKind:"product.content.localize",aiWorkbenchChatTurnsReady:false,aiWorkbenchPlanningReadiness:"AVAILABLE",
   organizations:[{id:org,name:"隔离测试平台",roles:["platform_admin"],permissions:["listingkit.platform_admin","listingkit.admin.write"],
    capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":false}}]}});
  if(url.pathname.startsWith("/api/")&&url.pathname.includes("/openai-text-probe/receipts/")){
   expect(req.method()).toBe("GET");
   const [,account,,,key]=url.pathname.split("/").slice(-5);
   expect((await req.allHeaders())["x-expected-member-id"]).toBe(member);
   originalReads.push({account,key});
  }else if(url.pathname.startsWith("/api/")&&url.pathname.endsWith("/openai-text-probe")){
   const account=url.pathname.split("/").at(-2)!;
   if(req.method()==="POST"){
    const key=(await req.allHeaders())["idempotency-key"];
    expect(key).toMatch(/^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/);
    expect(req.postDataJSON().model).toBe(model);writes.push({account,key});
    if(account===b&&!dropped){
     // Let Gin commit the UNKNOWN before dropping the browser's acknowledgement.
     const result=await route.fetch({maxRetries:0});
     expect(result.status()).toBe(200);expect((await result.json()).result.status).toBe("unknown");
     dropped=true;return route.abort("connectionreset");
    }
   }else if(req.method()==="GET")reads.push(account);
  }else if(url.pathname.startsWith("/api/")&&req.method()==="POST")otherWrites.push(url.pathname);
  return route.continue();
 });
 const path=(id:string)=>"/workbench/account/organization/platform-models?section=providers&providerStep=detail&providerChannel="+id;
 const capture=(name:string)=>page.screenshot({path:info.outputPath(name),animations:"disabled"});
 const open=async()=>{
  await page.getByRole("button").filter({hasText:model}).first().click();
  await page.getByRole("button",{name:"测试模型",exact:true}).click();
  const dialog=page.getByRole("dialog",{name:"测试模型 · "+model});
  await expect(dialog.getByRole("heading",{name:"Responses 文本核验"})).toBeVisible();
  return dialog;
 };
 await page.setViewportSize({width:1440,height:900});
 await page.goto(path(a));
 const verified=await open();
 const testButton=verified.getByRole("button",{name:"测试能否使用",exact:true});
 await testButton.click();
 await expect(verified.getByText(/US\$0\.000736/)).toBeVisible();
 expect(writes).toHaveLength(0);
 await verified.getByRole("button",{name:"取消",exact:true}).click();
 expect(writes).toHaveLength(0);
 await testButton.click();
 await verified.getByRole("button",{name:"确认并测试",exact:true}).click();
 await expect(verified.getByText("测试回复：OK", {exact:true})).toBeVisible();
 await expect(verified.getByText("用量：输入 24，输出 2，合计 26 token",{exact:true})).toBeVisible();
 expect(writes.map(w=>w.account)).toEqual([a]);
 await capture("sol-fixture-verified-1440.png");
 await page.reload();
 const reread=await open();
 await reread.getByRole("button",{name:"查看原确认回执",exact:true}).click();
 await expect(reread.getByText("测试回复：OK",{exact:true})).toBeVisible();
 expect(writes).toHaveLength(1);

 await page.setViewportSize({width:390,height:844});
 await page.goto(path(b));
 let unknown=await open();
 await unknown.getByRole("button",{name:"测试能否使用",exact:true}).click();
 await unknown.getByRole("button",{name:"确认并测试",exact:true}).click();
 await expect(unknown.getByRole("alert")).toContainText("不会重新发送");
 expect(dropped).toBe(true);
 await page.reload();
 unknown=await open();
 await expect(unknown.getByText("本次结果待核实",{exact:true})).toBeVisible();
 const get=unknown.getByRole("button",{name:"查看原确认回执",exact:true});
 await get.click();
 await expect(get).toBeEnabled();
 await expect(unknown.getByText("没有收到可核对的服务商结果。",{exact:true})).toBeVisible();
 await expect(unknown.getByRole("button",{name:"继续原测试",exact:true})).toHaveCount(0);
 await expect(unknown.getByRole("button",{name:"测试能否使用",exact:true})).toHaveCount(0);
 await capture("sol-fixture-unknown-390.png");
 expect(reads.filter(account=>account===b).length).toBeGreaterThanOrEqual(2);
 expect(writes.map(w=>w.account)).toEqual([a,b]);
 expect(new Set(writes.map(w=>w.key)).size).toBe(2);
 expect(originalReads).toEqual(writes);
 expect(otherWrites).toEqual([]);
 expect(external).toEqual([]);
});
