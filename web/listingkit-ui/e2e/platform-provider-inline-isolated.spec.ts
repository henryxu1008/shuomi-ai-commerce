import {createHash} from "node:crypto";
import {encode} from "@auth/core/jwt";
import {expect,test} from "@playwright/test";

const secret="codex-chat-compose-synthetic-ui-only";
const path="/workbench/account/organization/platform-models?section=providers";
test.skip(process.env.MODEL_SETTINGS_UI_FIXTURE!=="1"||process.env.AUTH_SECRET!==secret,"requires an isolated synthetic UI fixture");

for(const mode of ["desktop","mobile"])test("provider directory, settings and the eligible draft stay together: "+mode,async({page,context,baseURL},info)=>{
 test.setTimeout(90000);
 const origin=baseURL!;
 const salt="shuomi."+createHash("sha256").update(JSON.stringify([origin,"https://chat-compose.invalid","chat-compose-fixture"])).digest("hex").slice(0,32)+".session-token";
 const token=await encode({secret,salt,maxAge:600,token:{accessToken:"synthetic-single-provider",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,
  identity:{tenantId:"org",userId:"actor",userType:"zitadel",roles:[]}}});
 await context.addCookies([{name:salt,value:token,url:origin,httpOnly:true,sameSite:"Lax"}]);
 await page.setViewportSize(mode==="desktop"?{width:1440,height:960}:{width:390,height:844});
 const organizationId="platform-model-channel-owner",connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1";
 const mini="gpt-5.4-mini-2026-03-17",responses="gpt-6.2-sol";
 const registration={organizationId,connectionId,template:"openai-mini-v1",name:"Fixture OpenAI",revision:"1"};
 const connection={organizationId,connectionId,provider:"openai",channel:"openai-direct",region:"global",account:"default",revision:"1",
  enabled:true,keyPresent:true,models:[],baseUrl:"https://api.openai.com/v1",registration};
 let view:"mini"|"responses"|"multiple"="mini",state:"listed"|"denied"|"empty"|"unconfirmed"|"forbidden"="listed",grant=true,canWrite=true;
 let directoryReads=0,configurationChecks=0,publishWrites=0,readRevision="NONE";
 const hiddenRequests:string[]=[],events:string[]=[];
 const models:{model:string;priceId:string;organizations:string[];version:string;publicationVersion:string}[]=[];
 const multiple=["example-text-one","example-text-two"].map(model=>({model,priceId:"",organizations:[],version:"multi",publicationVersion:"multi"}));
 await page.route("**/*",async route=>{
  const req=route.request(),url=new URL(req.url()),pathname=url.pathname;
  if(url.origin!==origin){hiddenRequests.push(url.origin);return route.abort()}
  if(!pathname.startsWith("/api/"))return route.continue();
  const json=(data:unknown,status=200)=>route.fulfill({status,json:data});
  const base="/api/model-route-pricing/platform-channels",root=base+"/"+connectionId;
  const reply={organizationId:"org",memberId:"member",actorId:"actor",connectionId,expectedRevision:"1"};
  const checkedAt=new Date().toISOString();
  if(pathname===root+"/model-directory"&&req.method()==="POST"){
   expect(req.postDataJSON()).toEqual({expectedMemberId:"member",expectedRevision:"1"});
   directoryReads++;events.push("directory");
   return state==="forbidden"?json({code:"FORBIDDEN"},403):json({...reply,result:{status:state,checkedAt,
     ...(state==="listed"?{models:[mini,"gpt-image-2.6-flare"]}:{}),
   }});
  }
  if(pathname===root+"/configuration-check"&&req.method()==="POST"){
   expect(req.postDataJSON()).toEqual({expectedMemberId:"member",expectedRevision:"1"});
   configurationChecks++;events.push("configuration");
   return json({...reply,result:{status:"configured",checkedAt}});
  }
  if(pathname===root+"/publish"&&req.method()==="POST"&&view==="responses"&&canWrite){
   publishWrites++;events.push("register");
   expect(req.postDataJSON()).toEqual({expectedMemberId:"member",expectedRevision:"NONE",expectedConnectionRevision:"1",
    capabilityProfile:"openai-responses-v1",modelAction:"register",channel:{connectionId,priceId:"",organizations:[]},
    textModel:{model:responses,priceId:"",organizations:[]}});
   const key=req.headers()["idempotency-key"];expect(key).toMatch(/^[0-9a-f-]{36}$/);
   readRevision="evidence-v1";models.push({model:responses,version:readRevision,publicationVersion:readRevision,priceId:"",organizations:[]});
   return json({organizationId:"org",actorId:"actor",requestKey:key,revision:readRevision,result:{connectionId,priceId:"",organizations:[],textModels:models}});
  }
  if(req.method()!=="GET"){hiddenRequests.push(pathname);return json({code:"READ_ONLY"},403)}
  if(pathname==="/api/workbench/context")return json({user:{id:"actor"},homeOrganizationId:"org",effectiveOrganizationId:"org",
   effectiveMemberId:"member",selectionRequired:false,organizations:[{id:"org",name:"Fixture",roles:["listingkit_admin"],
    permissions:["listingkit.platform_admin",...(canWrite?["listingkit.admin.write"]:[])]}]});
  if(pathname===base){
   const textModels=view==="multiple"?multiple:models;
   const channel=view==="multiple"?{...connection,provider:"grsai",channel:"grsai-responses",baseUrl:"https://grsaiapi.com/v1",
    registration:{...registration,template:"grsai-responses-v1",name:"Fixture multi"}}:
    {...connection,registration:{...registration,template:view==="mini"?"openai-mini-v1":"openai-responses-v1"}};
   return json({organizationId:"org",canWrite,organizations:[],openAIResponsesRegistration:true,
    providerOperations:{directoryTemplates:[],...(grant?{directoryTarget:{connectionId,revision:"1"}}:{})},
    channels:[{revision:view==="multiple"?"multi":readRevision,connection:channel,
     ...(textModels.length?{publication:{connectionId,priceId:"",organizations:[],textModels}}:{})}]});
  }
  if(pathname==="/api/model-route-pricing/platform-prices")return json({status:"UNCONFIGURED",revision:null,preview:null});
  return json({code:"NOT_FOUND"},404);
 });
 const fit=async()=>await expect.poll(()=>page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).toBe(true);
 await page.goto(path);
 await page.getByRole("button",{name:/^查看 .*OpenAI/}).click();
 await expect(page).toHaveURL(new RegExp("providerChannel="+connectionId));
 const detailURL=page.url();
 expect(new URL(detailURL).searchParams.get("providerChannel")).toBe(connectionId);
 const directoryButton=page.getByRole("button",{name:"获取模型列表"});
 const blockedMini=page.getByText(/此渠道暂不支持添加其他文本型号/);
 await expect(blockedMini).toBeVisible();
 await expect(page.getByRole("button",{name:/添加型号|登记 gpt/})).toHaveCount(0);
 await expect(page.getByRole("button",{name:"更换服务密钥"})).toBeHidden();
 await expect(page.getByRole("button",{name:"价格与企业开放",exact:true})).toHaveCount(1);
 await expect(page.getByRole("link",{name:"价格与企业开放",exact:true})).toHaveCount(0);
 expect(events).toEqual([]);await fit();
 await blockedMini.scrollIntoViewIfNeeded();
 await page.screenshot({path:info.outputPath("fixed-mini.png"),animations:"disabled"});
 await directoryButton.click();
 const dialog=page.getByRole("dialog",{name:"型号与服务"});
 await expect(dialog.getByRole("listitem").filter({hasText:"gpt-image-2.6-flare"})).toContainText("未登记");
 await expect(dialog.getByRole("button",{name:/登记|添加为草稿/})).toHaveCount(0);
 await page.keyboard.press("Escape");await expect(directoryButton).toBeFocused();
 state="denied";await directoryButton.click();
 await expect(dialog.getByText(/当前密钥没有读取型号目录的权限/)).toBeVisible();
 await expect(dialog.getByRole("list")).toHaveCount(0);await page.keyboard.press("Escape");
 state="empty";await directoryButton.click();
 await expect(dialog.getByText(/没有可展示的公开型号/)).toBeVisible();
 await expect(dialog.getByText(/权限不足|没有权限/)).toHaveCount(0);await page.keyboard.press("Escape");
 state="forbidden";await directoryButton.click();
 await expect(dialog.getByRole("alert")).toContainText("没有读取此渠道型号的权限");await page.keyboard.press("Escape");
 const settings=page.getByRole("button",{name:"管理账号"});
 await settings.click();
 const account=page.getByRole("dialog",{name:"账号管理"});
 await expect(account.getByRole("button",{name:"更换服务密钥"})).toBeVisible();
 expect(configurationChecks).toBe(0);
 await account.getByRole("button",{name:"配置检查"}).click();
 await expect(account.getByText(/配置检查 ·.+已核对启用状态/)).toBeVisible();
 expect(configurationChecks).toBe(1);
 await account.getByRole("button",{name:"关闭账号管理"}).click();
 await page.getByRole("button",{name:"价格与企业开放",exact:true}).click();
 const prices=page.getByRole("dialog",{name:"设置开放企业与价目"});
 await expect(prices.getByRole("button",{name:"补充参考价"})).toBeVisible();
 await page.keyboard.press("Escape");await expect(page).toHaveURL(detailURL);
 expect(directoryReads).toBe(4);expect(publishWrites).toBe(0);
 grant=false;await page.reload();
 await expect(page.getByText("当前渠道尚未开放型号查询。")).toBeVisible();
 await expect(directoryButton).toBeDisabled();
 expect(directoryReads).toBe(4);
 view="responses";canWrite=false;await page.reload();
 await expect(page.getByText("当前账号没有添加型号的权限。")).toBeVisible();
 await expect(page.getByRole("button",{name:"添加型号",exact:true})).toHaveCount(0);
 canWrite=true;await page.reload();
 await page.getByRole("button",{name:"添加型号",exact:true}).click();
 const editor=page.getByRole("dialog",{name:"添加文本型号"});
 await expect(editor.getByText("型号 "+responses)).toBeVisible();
 await expect(editor.getByRole("textbox")).toHaveCount(0);
 await editor.getByRole("button",{name:"添加型号",exact:true}).click();
 await expect(editor.getByText(responses+" · 已添加")).toBeVisible();
 await editor.getByRole("button",{name:"完成"}).click();
 await expect(page.getByRole("heading",{name:"已添加 1"})).toBeFocused();
 const sole=page.getByRole("heading",{name:responses});
 await expect(sole).toBeVisible();
 await expect(page.getByRole("group",{name:"已添加的型号"})).toHaveCount(0);
 const count=page.getByRole("heading",{name:"已添加 1"});
 expect(Math.abs((await sole.boundingBox())!.x-(await count.boundingBox())!.x)).toBeLessThan(46);
 await page.screenshot({path:info.outputPath("single-model.png"),animations:"disabled",fullPage:true});
 await expect(page.getByRole("button",{name:"添加型号",exact:true})).toHaveCount(0);
 await expect(page.getByText("此渠道暂不支持添加其他文本型号。")).toBeVisible();
 await expect(page).toHaveURL(detailURL);await fit();
 view="multiple";await page.reload();
 const list=page.getByRole("group",{name:"已添加的型号"});
 const search=page.getByRole("searchbox",{name:"查找已添加模型"});
 await search.fill("two");
 await expect(list.getByRole("button",{name:/example-text-one/})).toHaveCount(0);
 const second=list.getByRole("button",{name:/example-text-two/});
 await second.click();
 await expect(second).toHaveAttribute("aria-pressed","true");
 await search.clear();
 const modelDetail=page.getByRole("heading",{name:"example-text-two"});
 await expect(modelDetail).toBeVisible();
 const left=(await list.boundingBox())!,right=(await modelDetail.boundingBox())!;
 if(mode==="desktop")expect(left.x+left.width).toBeLessThanOrEqual(right.x);
 else expect(left.y+left.height).toBeLessThanOrEqual(right.y);
 await fit();
 await page.screenshot({path:info.outputPath("multiple-models.png"),animations:"disabled",fullPage:true});
 await page.getByRole("button",{name:"价格与企业开放",exact:true}).click();
 const multiPrice=page.getByRole("dialog",{name:"设置文本型号"});
 await expect(multiPrice.getByText("型号 example-text-two")).toBeVisible();
 await expect(multiPrice.getByRole("link",{name:"补充参考价"})).toHaveCount(0);
 await expect(multiPrice.getByRole("button",{name:"补充参考价"})).toBeVisible();
 await page.keyboard.press("Escape");await expect(page).toHaveURL(detailURL);
 canWrite=false;await page.reload();
 await page.getByRole("button",{name:/example-text-two/}).click();
 await expect(page.getByRole("heading",{name:"example-text-two"})).toBeVisible();
 await expect(page.getByRole("link",{name:"查看价格与开放范围"})).toHaveCount(0);await fit();
 expect(publishWrites).toBe(1);expect(directoryReads).toBe(4);
 expect(events).toEqual(["directory","directory","directory","directory","configuration","register"]);
 expect(hiddenRequests).toEqual([]);
});


for(const mode of ["desktop","mobile"])test("one official OpenAI channel keeps existing Mini and the new unverified model on one list: "+mode,async({page,context,baseURL},info)=>{
 test.setTimeout(90000);
 const origin=baseURL!;
 const salt="shuomi."+createHash("sha256").update(JSON.stringify([origin,"https://chat-compose.invalid","chat-compose-fixture"])).digest("hex").slice(0,32)+".session-token";
 const token=await encode({secret,salt,maxAge:600,token:{accessToken:"synthetic-same-openai",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,
  identity:{tenantId:"org",userId:"actor",userType:"zitadel",roles:[]}}});
 await context.addCookies([{name:salt,value:token,url:origin,httpOnly:true,sameSite:"Lax"}]);
 await page.setViewportSize(mode==="desktop"?{width:1440,height:960}:{width:390,height:844});
 const organizationId="platform-model-channel-owner",connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",mini="gpt-5.4-mini-2026-03-17",sol="gpt-6.2-sol";
 const registration={organizationId,connectionId,template:"openai-mini-v1",name:"OpenAI 官方",revision:"1"};
 const connection={organizationId,connectionId,provider:"openai",channel:"openai-direct",region:"global",account:"default",revision:"2",
  enabled:true,keyPresent:true,models:[],baseUrl:"https://api.openai.com/v1",registration};
 const publication={connectionId,priceId:"fixture-existing-price",organizations:["existing-enterprise"]};
 const base="/api/model-route-pricing/platform-channels",root=base+"/"+connectionId;
 const postEvents:string[]=[],external:string[]=[];
 let saved=false, draftUnavailable=false, directoryAllowed=false, state="directory-permission-denied", canWrite=true;
 await page.route("**/*",async route=>{
  const req=route.request(),url=new URL(req.url()),pathname=url.pathname;
  if(url.origin!==origin){external.push(url.origin);return route.abort()}
  if(!pathname.startsWith("/api/"))return route.continue();
  const json=(data:unknown,status=200)=>route.fulfill({status,json:data});
  if(pathname===root+"/publish"&&req.method()==="POST"){
   expect(canWrite&&!saved).toBe(true);
   expect(req.postDataJSON()).toEqual({expectedMemberId:"member",expectedRevision:"NONE",expectedConnectionRevision:"2",
    capabilityProfile:"official-openai-model-draft-v1",modelAction:"register",channel:{connectionId,priceId:"",organizations:[]},
    textModel:{model:sol,priceId:"",organizations:[]}});
   const key=req.headers()["idempotency-key"];expect(key).toMatch(/^[0-9a-f-]{36}$/);
   saved=true;postEvents.push("draft");
   return json({organizationId:"org",actorId:"actor",requestKey:key,revision:"draft-version",result:{connectionId,model:sol,version:"draft-version"}});
  }
  if(pathname===root+"/model-directory"&&req.method()==="POST"){
   expect(directoryAllowed).toBe(true);
   expect(req.postDataJSON()).toEqual({expectedMemberId:"member",expectedRevision:"2"});
   postEvents.push(state);
   return json({organizationId:"org",actorId:"actor",memberId:"member",connectionId,expectedRevision:"2",
    result:{status:state,checkedAt:new Date().toISOString(),...(state==="listed"?{models:[mini,sol,"gpt-image-2.6-flare"]}:{})}});
  }
  if(req.method()!=="GET"){postEvents.push("unexpected "+pathname);return json({code:"READ_ONLY"},403)}
  if(pathname==="/api/workbench/context")return json({user:{id:"actor"},homeOrganizationId:"org",effectiveOrganizationId:"org",
   effectiveMemberId:"member",selectionRequired:false,organizations:[{id:"org",name:"Fixture",roles:["listingkit_admin"],
    permissions:["listingkit.platform_admin",...(canWrite?["listingkit.admin.write"]:[])]}]});
  if(pathname===base)return json({organizationId:"org",canWrite,organizations:[],
   providerOperations:{directoryTemplates:[],...(directoryAllowed?{directoryTarget:{connectionId,revision:"2"}}:{directoryNeedsMaintenance:{connectionId,revision:"2"}})},
   channels:[{revision:"legacy-publication-unchanged",connection,publication,...(draftUnavailable?{modelDraft:{unavailable:true}}:saved?
    {modelDraft:{revision:"draft-version",saved:{connectionId,model:sol,version:"draft-version"}}}:
    canWrite?{modelDraft:{revision:"NONE",availableModel:sol}}:{})}]});
  if(pathname==="/api/model-route-pricing/platform-prices")return json({status:"UNCONFIGURED",revision:null,preview:null});
  return json({code:"NOT_FOUND"},404);
 });
 const fit=async()=>await expect.poll(()=>page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).toBe(true);
 await page.goto(path);
 await page.getByRole("button",{name:/^查看 .*OpenAI/}).click();
 await expect(page).toHaveURL(new RegExp("providerChannel="+connectionId));
 const detailURL=page.url();
 expect(new URL(detailURL).searchParams.get("providerChannel")).toBe(connectionId);
 const onlyMini=page.getByRole("heading",{name:mini});
 await expect(onlyMini).toBeVisible();
 await expect(page.getByText("已开放 1 家",{exact:true})).toBeVisible();
 await expect(page.getByText(/密钥已更新，请由平台维护人员恢复型号查询权限/)).toBeVisible();
 await expect(page.getByRole("button",{name:"获取模型列表"})).toBeDisabled();
 expect(postEvents).toEqual([]);
 const add=page.getByRole("button",{name:"添加型号",exact:true});
 await expect(add).toHaveCount(1);
 await fit();
 await page.screenshot({path:info.outputPath("one-account-before.png"),animations:"disabled"});
 draftUnavailable=true;await page.reload();
 await expect(page.getByText(/暂时无法读取待核验型号/)).toBeVisible();
 await expect(onlyMini).toBeVisible();
 await expect(page.getByText("已开放 1 家",{exact:true})).toBeVisible();
 await expect(add).toHaveCount(0);
 await page.getByRole("button",{name:"价格与企业开放",exact:true}).click();
 await expect(page.getByRole("dialog",{name:"设置开放企业与价目"}).getByRole("button",{name:"补充参考价"})).toBeVisible();
 await page.keyboard.press("Escape");
 draftUnavailable=false;await page.reload();
 await add.click();
 const editor=page.getByRole("dialog",{name:"添加 OpenAI 型号"});
 await expect(editor.getByText("型号 "+sol)).toBeVisible();
 await expect(editor.getByRole("textbox")).toHaveCount(0);
 await editor.getByRole("button",{name:"添加为草稿"}).click();
 await expect(editor.getByText(sol+" · 已添加")).toBeVisible();
 await editor.getByRole("button",{name:"完成"}).click();
 await expect(page.getByRole("heading",{name:"已添加 2"})).toBeFocused();
 await expect(page).toHaveURL(detailURL);
 await expect(add).toHaveCount(0);
 let draftRow=page.getByRole("button",{name:RegExp(sol)});
 await draftRow.click();
 await expect(page.getByRole("heading",{name:sol})).toBeVisible();
 await expect(page.getByText(/仅登记型号，尚不能向企业开放/)).toBeVisible();
 await expect(page.getByRole("button",{name:"价格与企业开放",exact:true})).toHaveCount(0);
 await fit();
 await page.screenshot({path:info.outputPath("one-account-draft.png"),animations:"disabled"});
 expect(postEvents).toEqual(["draft"]);
 await page.reload();
 draftRow=page.getByRole("button",{name:RegExp(sol)});
 await expect(draftRow).toBeVisible();
 await page.getByRole("button",{name:RegExp(mini)}).click();
 await expect(page.getByRole("button",{name:RegExp(mini)})).toContainText("已开放 1 家");
 await page.getByRole("button",{name:"价格与企业开放",exact:true}).click();
 await expect(page.getByRole("dialog",{name:"设置开放企业与价目"}).getByRole("button",{name:"补充参考价"})).toBeVisible();
 await page.keyboard.press("Escape");
 canWrite=false;directoryAllowed=true;
 await page.reload();
 await expect(add).toHaveCount(0);
 const lookup=page.getByRole("button",{name:"获取模型列表"});
 for(const [status,message] of [
  ["directory-permission-denied",/无权读取型号目录/],["directory-authentication-rejected",/未接受当前密钥/],
  ["directory-network-error",/暂时无法连接 OpenAI/],["throttled",/查询过于频繁/],["empty",/没有可展示的公开型号/],
 ] as const){
  state=status;await lookup.click();
  const dialog=page.getByRole("dialog",{name:"型号与服务"});
  await expect(dialog.getByText(message)).toBeVisible();
  await expect(dialog.getByRole("list")).toHaveCount(0);
  await page.keyboard.press("Escape");
 }
 expect(postEvents).toEqual(["draft","directory-permission-denied","directory-authentication-rejected","directory-network-error","throttled","empty"]);
 expect(external).toEqual([]);
 await fit();
});
