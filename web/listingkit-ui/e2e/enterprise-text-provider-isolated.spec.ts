import {createHash} from "node:crypto";
import {encode} from "@auth/core/jwt";
import {expect,test} from "@playwright/test";

const secret="codex-chat-compose-synthetic-ui-only";
test.skip(process.env.ENTERPRISE_BUSINESS_MODELS_FIXTURE!=="1"||process.env.AUTH_SECRET!==secret,"isolated synthetic enterprise only");

for(const width of [1440,390])test("enterprise text directory, manual testing and rotation, width "+width,async({page,context,baseURL},info)=>{
 const origin=baseURL!,path="/workbench/account/organization/model-route-pricing",api="/api/model-route-pricing";
 expect(new URL(origin).hostname).toBe("127.0.0.1");
 const salt="shuomi."+createHash("sha256").update(JSON.stringify([origin,"https://chat-compose.invalid","chat-compose-fixture"])).digest("hex").slice(0,32)+".session-token";
 const token=await encode({secret,salt,maxAge:600,token:{accessToken:"synthetic",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,identity:{tenantId:"org",userId:"user",userType:"zitadel",roles:[]}}});
 await context.addCookies([{name:salt,value:token,url:origin,httpOnly:true,sameSite:"Lax"}]);
 await page.setViewportSize({width,height:width===390?844:950});
 const connectionId="uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1",model="gpt-4.1-2025-04-14",version="draft-1";
 const scope={organizationId:"org",actorId:"user",memberId:"member"};
 const registration={organizationId:"org",connectionId,template:"openai-mini-v1",name:"OpenAI 官方 · 企业样例",revision:"1"};
 const connection={organizationId:"org",connectionId,registration,provider:"openai",channel:"openai-direct",region:"global",
  account:"运营团队",enabled:true,keyPresent:true,revision:"1",models:[],baseUrl:"https://api.openai.com/v1"};
 const managed=api+"/managed-channels",base=managed+"/"+connectionId;
 const directories:string[]=[],offers:string[]=[],tests:string[]=[],unexpected:string[]=[];
 let created=false,added=false,ready=false;
 await page.route("**/*",async route=>{
  const req=route.request(),url=new URL(req.url()),target=url.pathname;
  if(url.origin!==origin)return route.abort();
  if(!target.startsWith("/api/"))return route.continue();
  const json=(data:unknown)=>route.fulfill({json:data});
  const requestKey=req.headers()["idempotency-key"];
  if(target==="/api/workbench/context")return json({user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",selectionRequired:false,
   aiWorkbenchAvailable:true,aiWorkbenchPlanningReadiness:"AVAILABLE",organizations:[{id:"org",name:"企业样例",roles:["listingkit_admin"],
    permissions:["workbench.agent.configure","workbench.ai.credentials.manage","workbench.ai.channels.manage","workbench.ai.connection.test"]}]});
  if(target===api+"/enterprise")return json({status:"UNCONFIGURED",revision:null,preview:null,textChoiceEnabled:true,modelPurposesEnabled:true});
  if(target===api+"/connections")return json({organizationId:"org",canManage:true,connections:created?[connection]:[]});
  if(target===managed)return json({organizationId:"org",channels:created?[connection]:[],bindings:[],bindingTemplates:[],
   canSave:true,canRename:true,canAttach:true,modelQueryTargets:null,textProviders:created?{[connectionId]:{
    currency:"USD",maxCostMicros:10000,revision:added?version:"NONE",canRegister:true,models:added?[{model,version,credentialRevision:"1",ready}]:[]}}:undefined});
  if(target===managed+"/create"){
   expect(req.postDataJSON()).toEqual({expectedMemberId:"member",input:{template:registration.template,name:registration.name,account:connection.account,apiKey:"synthetic-key"}});
   created=true;return json({...scope,requestKey,result:{registration,connection}});
  }
  if(target===base+"/text-directory"){
   directories.push(connection.revision);
   expect(req.postDataJSON()).toEqual({expectedRevision:connection.revision,expectedMemberId:"member"});
   return json({...scope,connectionId,expectedRevision:connection.revision,result:{status:"listed",checkedAt:new Date().toISOString(),
    models:[{model,rate:{currency:"USD",inputText:2000000,outputText:8000000,cachedInputText:500000}}]}});
  }
  if(target===base+"/text-drafts"){
   expect(req.postDataJSON()).toEqual({expectedRevision:"NONE",expectedCredentialRevision:"1",expectedMemberId:"member",model});
   added=true;return json({...scope,requestKey,result:{connectionId,model,version,credentialRevision:"1"}});
  }
  if(target===base+"/text-test"){
   const result={connectionId,model,modelVersion:version,credentialRevision:connection.revision};
   expect(req.headers()["x-expected-member-id"]).toBe("member");
   if(req.method()==="GET"){
    expect(url.searchParams.get("model")).toBe(model);
    offers.push(url.searchParams.get("offerKey")!);
    return json({...scope,result:{...result,status:"ready",offer:{modelVersion:version,id:"oaip-offer-a2ff6319-fdb7-8c55-9fa6-c7c16c0048d1",
     quoteToken:"1".repeat(19)+"."+"2".repeat(19)+"."+"a".repeat(64),quoteExpires:new Date(Date.now()+30000).toISOString()}}});
   }
   expect(requestKey).toBe(offers.at(-1));
   expect(req.postDataJSON()).toMatchObject({expectedMemberId:"member",model,credentialRevision:connection.revision,modelVersion:version});
   tests.push(requestKey);ready=true;
   return json({...scope,requestKey,result:{...result,status:"verified",currency:"USD",costMicros:80,usage:{input:17,output:2,total:19},response:"OK"}});
  }
  if(target===api+"/connections/"+connectionId+"/commands"){
   expect(req.postDataJSON()).toEqual({action:"set-key",expectedMemberId:"member",expectedRevision:"1",apiKey:"synthetic-next"});
   connection.revision="2";ready=false;
   return json({receipt:{organizationId:"org",actorId:"user",connectionId,requestKey,expectedRevision:"1",action:"set-key",connection}});
  }
  if(req.method()==="POST")unexpected.push(target);
  return route.fulfill({status:404,json:{code:"NOT_FOUND"}});
 });
 const button=(name:string)=>page.getByRole("button",{name,exact:true});
 const screenshot=async(name:string)=>{
  expect(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1)).toBe(true);
  await page.screenshot({path:info.outputPath(name+".png"),fullPage:true});
 };
 await page.goto(path+"?view=providers");
 await button("添加提供方").click({timeout:60000});
 await page.getByRole("button",{name:/OpenAI 官方/}).click();
 await page.getByLabel("账号备注（选填）").fill(connection.account);
 await page.getByLabel("服务密钥",{exact:true}).fill("synthetic-key");
 await button("保存并继续").click();
 await expect(page.getByText(/USD \/ 百万 token/)).toBeVisible();
 await screenshot("directory");
 await button("选择型号 "+model).click();
 await button("添加型号").click();
 await expect(button("测试模型")).toBeEnabled();
 const useModel=page.getByRole("link",{name:"按业务选用"});
 await expect(useModel).toHaveCount(0);
 expect(offers).toEqual([]);
 await button("测试模型").click();
 await expect(page.getByText(/测试成功/)).toBeVisible();
 await expect(useModel).toHaveAttribute("href",/view=purposes/);
 await screenshot("verified");
 await page.reload();
 await expect(useModel).toBeVisible();
 expect(directories).toEqual(["1"]);
 await button("更换服务密钥").click();
 await page.getByLabel("新的服务密钥").fill("synthetic-next");
 await button("确认保存密钥").click();
 await expect(page.getByText("密钥已变更，请重新测试。")).toBeVisible();
 await expect(page.getByText(/USD \/ 百万 token/)).toBeVisible();
 await expect(useModel).toHaveCount(0);
 await expect(page.getByText(connection.account,{exact:true})).toBeVisible();
 await screenshot("rotated");
 expect(directories).toEqual(["1","2"]);
 expect(tests).toHaveLength(1);
 expect(tests).toEqual(offers);
 await button("测试模型").click();
 await expect(useModel).toBeVisible();
 expect(tests).toHaveLength(2);
 expect(tests).toEqual(offers);
 expect(tests[0]).not.toBe(tests[1]);
 expect(unexpected).toEqual([]);
});
