import {createHash} from "node:crypto";
import {encode} from "@auth/core/jwt";
import {expect,test} from "@playwright/test";

const secret="registered-platform-models-synthetic-fixture";
test.skip(process.env.PLATFORM_MODELS_BROWSER_FIXTURE!=="1"||process.env.PLATFORM_MODELS_FIXTURE_OPENAI_PROBE!=="1"||process.env.AUTH_SECRET!==secret,
 "isolated real Gin, PostgreSQL and localhost TLS provider only");

test("an existing platform account self-verifies a text model once, then only recovers an unknown result",async({page,context,baseURL},info)=>{
 const origin=baseURL!,org="openai-probe-maintainer",actor="probe-operator",member="openai-probe-member";
 const salt="shuomi."+createHash("sha256").update(JSON.stringify([origin,"https://registered-platform-models.invalid","registered-platform-models-fixture"])).digest("hex").slice(0,32)+".session-token";
 const jwt=await encode({secret,salt,maxAge:600,token:{accessToken:"synthetic-fixture",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,
  identity:{tenantId:org,userId:actor,userType:"zitadel",roles:[]}}});
 await context.addCookies([{name:salt,value:jwt,url:origin,httpOnly:true,sameSite:"Lax"},
  {name:"shuomi_effective_organization",value:org,url:origin,httpOnly:true,sameSite:"Lax"}]);
 const connection=process.env.PLATFORM_MODELS_FIXTURE_CONNECTION!,second=process.env.PLATFORM_MODELS_FIXTURE_SECOND!,
  a=process.env.PLATFORM_MODELS_FIXTURE_MODEL_A!,b=process.env.PLATFORM_MODELS_FIXTURE_MODEL_B!,c=process.env.PLATFORM_MODELS_FIXTURE_MODEL_C!;
 const writes:string[]=[],reads:string[]=[],otherWrites:string[]=[];
 let failedBeforeGo=false, originalKey="";
 await page.route("**/*",async route=>{
  const req=route.request(),url=new URL(req.url());
  if(url.origin!==origin)return route.abort();
  if(url.pathname==="/api/workbench/context")return route.fulfill({json:{
   user:{id:actor},homeOrganizationId:org,effectiveOrganizationId:org,effectiveMemberId:member,selectionRequired:false,
   aiWorkbenchAvailable:true,aiWorkbenchExecutionKind:"product.content.localize",aiWorkbenchChatTurnsReady:false,
   aiWorkbenchPlanningReadiness:"AVAILABLE",organizations:[{id:org,name:"平台合成验收",roles:["platform_admin"],
    permissions:["listingkit.platform_admin","listingkit.admin.write"],capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":false}}]}});
  if(url.pathname.endsWith("/openai-text-probe")) {
   if(req.method()==="POST"){
    const model=req.postDataJSON().model;
    if(model===a&&!failedBeforeGo){
     failedBeforeGo=true;
     originalKey=req.headers()["idempotency-key"];
     return route.abort();
    }
    if(model===a)expect(req.headers()["idempotency-key"]).toBe(originalKey);
    writes.push(model);
   }else reads.push(url.searchParams.get("model")??"");
  }else if(req.method()==="POST")otherWrites.push(url.pathname);
  return route.continue();
 });
 const settings=(id:string)=>"/workbench/account/organization/platform-models?section=providers&providerStep=detail&providerChannel="+id;
 const row=(id:string)=>page.getByRole("button").filter({hasText:id}).first();
 const testButton=page.getByRole("button",{name:"测试能否使用",exact:true});
 const confirm=page.getByRole("button",{name:"确认并测试",exact:true});
 const original=page.getByRole("button",{name:"查看本次结果",exact:true});
 await page.setViewportSize({width:1440,height:920});
 await page.goto(settings(connection));
 await expect(page.getByRole("heading",{name:"First official account",exact:true})).toBeVisible({timeout:65000});
 await row(a).click();
 await expect(testButton).toBeVisible();
 expect(writes).toHaveLength(0);
 await testButton.click();
 await expect(page.getByText(/固定短文本.*不改价格或企业开放/)).toBeVisible();
 await page.getByRole("button",{name:"取消",exact:true}).click();
 expect(writes).toHaveLength(0);
 await testButton.click();
 await confirm.click();
 await expect(page.getByRole("alert").filter({hasText:"不会重新发送"})).toBeVisible();
 expect(writes).toHaveLength(0);
 expect(originalKey).not.toBe("");
 await page.reload();
 await row(a).click();
 await expect(page.getByRole("button",{name:"继续原测试",exact:true})).toHaveCount(0);
 await original.click();
 await expect(page.getByText("尚无本次提交记录",{exact:true})).toBeVisible();
 expect(writes).toHaveLength(0);
 await page.getByRole("button",{name:"继续原测试",exact:true}).click();
 await expect(page.getByText("文字与用量已核验",{exact:true})).toBeVisible({timeout:20000});
 await expect(page.getByText("测试回复：OK",{exact:true})).toBeVisible();
 await expect(page.getByText("用量：输入 24，输出 2，合计 26 token",{exact:true})).toBeVisible();
 await expect(row(a)).toContainText("文字已核验 · 未开放");
 expect(writes).toEqual([a]);
 await page.screenshot({path:info.outputPath("verified-text-desktop.png"),animations:"disabled"});
 await page.reload();
 await row(a).click();
 await expect(page.getByText("文字与用量已核验",{exact:true})).toBeVisible();
 expect(writes).toEqual([a]);
 await page.setViewportSize({width:390,height:844});
 await row(b).click();
 await testButton.click();
 await confirm.click();
 await expect(page.getByText("本次结果待核实",{exact:true})).toBeVisible();
 await expect(page.getByText("没有收到可信的输入、输出用量。",{exact:true})).toBeVisible();
 await original.click();
 await expect(original).toBeEnabled();
 expect(writes).toEqual([a,b]);
 await page.screenshot({path:info.outputPath("unknown-result-mobile.png"),animations:"disabled"});
 await page.reload();
 await row(b).click();
 await expect(original).toBeVisible();
 await expect(testButton).toHaveCount(0);
 await expect(page.getByRole("button",{name:"继续原测试",exact:true})).toHaveCount(0);
 await page.goto(settings(second));
 await row(c).click();
 await expect(testButton).toBeVisible();
 await expect(page.getByText("测试回复：OK",{exact:true})).toHaveCount(0);
 expect(reads).toContain(c);
 expect(writes).toEqual([a,b]);
 expect(otherWrites).toHaveLength(0);
});
