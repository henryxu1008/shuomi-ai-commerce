import {createHash} from "node:crypto";
import {encode} from "@auth/core/jwt";
import {expect,test} from "@playwright/test";

const secret="registered-platform-models-synthetic-fixture";
test.skip(process.env.PLATFORM_MODELS_BROWSER_FIXTURE!=="1"||process.env.AUTH_SECRET!==secret,
 "isolated Gin and synthetic signed-in browser only");

test("register typed and directory-selected models in a single existing platform account",async({page,context,baseURL},info)=>{
 const origin=baseURL!,organization="fixture-maintainer",user="actor",member="fixture-member";
 const salt="shuomi."+createHash("sha256").update(JSON.stringify([origin,"https://registered-platform-models.invalid","registered-platform-models-fixture"])).digest("hex").slice(0,32)+".session-token";
 const token=await encode({secret,salt,maxAge:600,token:{accessToken:user,expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,
  identity:{tenantId:organization,userId:user,userType:"zitadel",roles:[]}}});
 await context.addCookies([{name:salt,value:token,url:origin,httpOnly:true,sameSite:"Lax"},
  {name:"shuomi_effective_organization",value:organization,url:origin,httpOnly:true,sameSite:"Lax"}]);
 const connection=process.env.PLATFORM_MODELS_FIXTURE_CONNECTION!, manual=process.env.PLATFORM_MODELS_FIXTURE_MANUAL!,
 directory=process.env.PLATFORM_MODELS_FIXTURE_DIRECTORY!;
 const posts:Record<string,unknown>[]=[];
 const loads:Record<string,unknown>[]=[];
 let simulatedFailure:401|403|503|"empty"|null=null, simulateStaleGrant=false;
 let blockedRequests=0;
 await page.route("**/*",async route=>{
  const req=route.request(),url=new URL(req.url());
  if(url.origin!==origin)return route.abort();
  if(url.pathname==="/api/workbench/context")return route.fulfill({json:{
   user:{id:user},homeOrganizationId:organization,effectiveOrganizationId:organization,effectiveMemberId:member,selectionRequired:false,
   aiWorkbenchAvailable:true,aiWorkbenchExecutionKind:"product.content.localize",aiWorkbenchChatTurnsReady:false,
   aiWorkbenchPlanningReadiness:"AVAILABLE",organizations:[{id:organization,name:"平台管理合成验收",roles:["platform_admin"],
    permissions:["listingkit.platform_admin","listingkit.admin.write"],capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":false}}],
  }});
  if(req.method()==="POST"&&url.pathname.endsWith("/platform-channels/"+connection+"/publish"))posts.push(req.postDataJSON());
  if(simulateStaleGrant&&req.method()==="GET"&&url.pathname.endsWith("/platform-channels")){
   const response=await route.fetch(), body=await response.json();
   return route.fulfill({response,json:{...body,providerOperations:{directoryTemplates:[],
    directoryNeedsMaintenance:{connectionId:connection,revision:process.env.PLATFORM_MODELS_FIXTURE_REVISION}}}});
  }
  if(req.method()==="POST"&&url.pathname.endsWith("/model-directory")){
   const payload=req.postDataJSON();
   if(simulatedFailure!==null){
    blockedRequests++;
    if(simulatedFailure!=="empty")return route.fulfill({status:simulatedFailure,json:{
     code:simulatedFailure===401?"AUTHENTICATION_REQUIRED":simulatedFailure===403?"FORBIDDEN":"UNAVAILABLE",
    }});
    return route.fulfill({json:{organizationId:organization,actorId:user,memberId:member,
     connectionId:connection,expectedRevision:payload.expectedRevision,result:{status:"empty",checkedAt:"2026-12-16T09:00:00Z"}}});
   }
   loads.push(payload);
  }
  return route.continue();
 });
 const settings="/workbench/account/organization/platform-models?section=providers&providerStep=detail&providerChannel="+connection;
 const dto=page.getByRole("dialog",{name:"添加文本型号"});
 const sameAccount=page.getByRole("heading",{name:"Same OpenAI account",exact:true});
 const registryRow=(id:string)=>page.getByRole("button").filter({hasText:id});
 const write=page.getByRole("button",{name:"手动添加",exact:true});
 await page.setViewportSize({width:1440,height:920});
 await page.goto(settings);
 await expect(sameAccount).toBeVisible({timeout:65000});
 await expect(registryRow("gpt-5.4-mini-2026-03-17")).toBeVisible();
 const contrast=await write.evaluate(el=>{
  const canvas=document.createElement("canvas"),ctx=canvas.getContext("2d")!;
  const luminance=(paint:string)=>{
   ctx.fillStyle=paint;ctx.fillRect(0,0,1,1);
   const rgb=Array.from(ctx.getImageData(0,0,1,1).data).slice(0,3).map(value=>value/255)
    .map(v=>v<=.04045?v/12.92:((v+.055)/1.055)**2.4);
   return rgb[0]*.2126+rgb[1]*.7152+rgb[2]*.0722;
  };
  const style=getComputedStyle(el), fg=luminance(style.color),bg=luminance(style.backgroundColor);
  return (Math.max(fg,bg)+.05)/(Math.min(fg,bg)+.05);
 });
 expect(contrast).toBeGreaterThanOrEqual(4.5);
 await registryRow("gpt-6.2-sol").click();
 await page.getByRole("button",{name:"补全型号设置"}).click();
 await expect(dto.getByLabel("准确型号")).toHaveValue("gpt-6.2-sol");
 await dto.getByRole("button",{name:"取消",exact:true}).click();
 async function save(model:string,fill:boolean) {
  const field=dto.getByLabel("准确型号");
  if(fill)await field.fill(model);
  else await expect(field).toHaveValue(model);
  const reply=page.waitForResponse(r=>r.url().endsWith("/platform-channels/"+connection+"/publish")&&r.request().method()==="POST",{timeout:20000});
  await dto.getByRole("button",{name:"添加型号",exact:true}).click();
  expect((await reply).status()).toBe(200);
  await expect(dto.getByText(model+" · 已添加",{exact:true})).toBeVisible();
  await dto.getByRole("button",{name:"完成",exact:true}).click();
  await expect(registryRow(model)).toBeVisible();
  await expect(page).toHaveURL(origin+settings);
 }
 const loadButton=dto.getByRole("button",{name:"从提供方加载",exact:true});
 const picker=dto.getByRole("region",{name:"从提供方选型号",exact:true});
 const precise=dto.getByLabel("准确型号");
 await write.click();
 await expect(loadButton).toBeVisible();
 expect(loads).toHaveLength(0);
 await precise.fill("keep-my-manual-model");
 await loadButton.click();
 await expect(picker.getByRole("list",{name:"账号可见的公开型号"})).toBeVisible({timeout:20000});
 expect(loads).toHaveLength(1);
 expect(await page.getByRole("dialog").count()).toBe(1);
 await expect(picker.getByRole("button",{name:"填写型号 gpt-5.4-mini-2026-03-17"})).toHaveCount(0);
 await expect(picker.getByRole("button",{name:"填写型号 gpt-image-2.6-flare"})).toHaveCount(0);
 await picker.getByRole("button",{name:"填写型号 "+directory,exact:true}).click();
 await picker.getByRole("button",{name:"填写型号 gpt-5.4-nano-2026-03-17",exact:true}).click();
 await expect(precise).toHaveValue(["keep-my-manual-model",directory,"gpt-5.4-nano-2026-03-17"].join("\n"));
 await expect(picker.getByText("已填入",{exact:true})).toHaveCount(2);
 await expect(picker.getByRole("button",{name:"填写型号 "+directory,exact:true})).toHaveCount(0);
 expect(posts).toHaveLength(0);
 expect(loads).toHaveLength(1);
 await page.screenshot({path:info.outputPath("directory-in-add-dialog-desktop.png"),animations:"disabled"});
 await dto.getByRole("button",{name:"取消",exact:true}).click();
 await write.click();
 await expect(precise).toHaveValue("");
 expect(loads).toHaveLength(1);
 await save(manual,true);
 await page.setViewportSize({width:390,height:844});
 await write.click();
 await expect(loadButton).toBeVisible();
 expect(loads).toHaveLength(1);
 await loadButton.click();
 await picker.getByRole("button",{name:"填写型号 "+directory,exact:true}).click({timeout:20000});
 expect(loads).toHaveLength(2);
 await page.screenshot({path:info.outputPath("directory-in-add-dialog-mobile.png"),animations:"disabled"});
 await save(directory,false);
 await page.reload();
 await expect(registryRow(manual)).toContainText("已登记 · 待核验");
 await expect(registryRow(directory)).toContainText("已登记 · 待核验");
 await registryRow(directory).click();
 await page.getByRole("button",{name:"价格与企业开放"}).click();
 const edit=page.getByRole("dialog",{name:"设置文本型号"});
 await expect(edit.getByText("型号 "+directory,{exact:true})).toBeVisible();
 await expect(edit.getByLabel("适用参考价")).toBeVisible();
 await expect(edit.getByText("缺少适用的调用和用途核验。",{exact:false})).toBeVisible();
 await page.screenshot({path:info.outputPath("same-provider-settings-mobile.png"),animations:"disabled"});
 await edit.getByRole("button",{name:"取消",exact:true}).click();
 for(const [status,hint] of [[401,"登录状态已失效"],[403,"当前登录账号没有读取此渠道型号的权限"],
  [503,"暂时无法读取型号目录"],["empty","没有可展示的公开型号"]] as const){
   simulatedFailure=status;
   await write.click();
   await precise.fill("keep-my-typed-id");
   await loadButton.click();
   await expect(picker.getByText(hint,{exact:false})).toBeVisible();
   await expect(precise).toHaveValue("keep-my-typed-id");
   await expect(picker.getByRole("list")).toHaveCount(0);
   await dto.getByRole("button",{name:"取消",exact:true}).click();
 }
 expect(blockedRequests).toBe(4);
 simulatedFailure=null;
 simulateStaleGrant=true;
 await page.reload();
 await write.click();
 await expect(picker.getByText("密钥已更新",{exact:false})).toBeVisible();
 await loadButton.click();
 await expect(precise).toBeFocused();
 expect(loads).toHaveLength(2);
 await dto.getByRole("button",{name:"取消",exact:true}).click();
 simulateStaleGrant=false;
 await page.reload();
 await page.getByRole("button",{name:"Same OpenAI account",exact:true}).click();
 await page.getByRole("dialog",{name:"切换平台渠道"}).getByRole("button",{name:/Another official account/}).click();
 await write.click();
 await expect(picker.getByText("当前渠道尚未开放型号查询",{exact:false})).toBeVisible();
 await loadButton.click();
 await expect(precise).toBeFocused();
 await expect(picker.getByRole("list")).toHaveCount(0);
 expect(posts).toHaveLength(2);
 expect(loads).toEqual(Array(2).fill({expectedMemberId:member,expectedRevision:process.env.PLATFORM_MODELS_FIXTURE_REVISION}));
 expect(posts.map(p=>p.registeredText)).toEqual([true,true]);
 expect(posts.map(p=>p.expectedConnectionRevision)).toEqual(
  Array(2).fill(process.env.PLATFORM_MODELS_FIXTURE_REVISION));
 expect(posts.map(p=>p.textModel)).toEqual([manual,directory].map(model=>({model,priceId:"",organizations:[]})));
});
