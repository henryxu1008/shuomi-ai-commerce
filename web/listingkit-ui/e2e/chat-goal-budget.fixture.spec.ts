import {createHash} from "node:crypto";
import {createServer} from "node:http";
import type {IncomingMessage,ServerResponse} from "node:http";
import {encode} from "@auth/core/jwt";
import {expect,test,type BrowserContext,type Page} from "@playwright/test";
import established from "./fixtures/chat-goal-evidence.json";
const secret="codex-chat-compose-synthetic-ui-only";
test.skip(process.env.CHAT_PLAIN_STREAM_FIXTURE!=="1"||process.env.AUTH_SECRET!==secret,"isolated Chat only");
const old=established.samples[0],view=old.conversation,conv=view.conversation;
const id=conv.ID,{OrganizationID:org,ActorID:actor}=conv.Scope,upstream=old.path,api=upstream.replace("/api/v1","/api");
const prompt="给我一个值得核实的经营方向。";
const platform={revision:"a".repeat(64),model:"Fixture-A",billingMode:"platform_points",maxMicropoints:"2000000",maxModelCalls:5};
const enterprise={...platform,revision:"b".repeat(64),model:"Fixture-B",billingMode:"usage_only",maxMicropoints:"0"};
const modes=["platform","enterprise","unknown","unknown-receipt","unavailable","unavailable-new","new","ordinary-typed","goal-new","unavailable-goal-new","native-goal-new","native-ordinary-new","native-unavailable-goal-new"] as const;
type Mode=typeof modes[number];
async function setup(page:Page,context:BrowserContext,origin:string,width:number,mode:Mode){
 const native=mode.startsWith("native-");
 const offer=native?{...enterprise,textOnly:true}:mode==="enterprise"?enterprise:platform,posts:{body:unknown;key?:string;accept?:string}[]=[],lookups:string[]=[],unexpected:string[]=[];
 let accepted=false,revoked=false,notFound=true,ordinary=false,reads=0,created=0,unlock=()=>{};
 const gate=new Promise<void>(resolve=>{unlock=resolve;});
 const json=(r:ServerResponse,s:number,data:unknown)=>{r.writeHead(s,{"Content-Type":"application/json"});r.end(JSON.stringify(data));};
 const usage={billingMode:offer.billingMode,maxMicropoints:offer.maxMicropoints,settledMicropoints:offer.billingMode==="platform_points"?"500000":"0",modelCalls:3,state:"settled"};
 const receive=async(req:IncomingMessage,res:ServerResponse)=>{
  const path=new URL(req.url??"/","http://localhost").pathname;
  if(req.headers["x-requested-organization-id"]!==org)return json(res,403,{code:"FORBIDDEN"});
  if(req.method==="GET"&&path===upstream){reads++;
   const unresolved=mode==="unknown-receipt"&&notFound;
   const messages=accepted?[{...view.messages[0],Content:prompt,...(!ordinary&&!revoked&&{commerceGoalUsage:unresolved?{...usage,settledMicropoints:"0",state:"unknown"}:usage})},
     ordinary?{ID:view.messages[1].ID,ConversationID:id,Sequence:2,CreatedAt:view.messages[1].CreatedAt,Content:"普通回复仍可使用。",kind:"TEXT",Author:"ASSISTANT"}:
     revoked?{...view.messages[1],commerceGoal:undefined}:view.messages[1]]:[];
   if(unresolved&&messages.length===2)messages.pop();
   return json(res,200,{...view,conversation:{...conv,NextSequence:messages.length+1},messages,
     ...((mode==="ordinary-typed"||mode==="new")&&{plainReplyStreamingAvailable:true}),
     ...(native&&{plainReplyAvailable:false}),
     ...(!revoked&&(mode.includes("unavailable")?{commerceGoalUnavailable:true}:{commerceGoalOffer:offer}))});
  }
  if(req.method==="POST"&&path===upstream+"/messages"){
   const bytes=[];for await(const part of req)bytes.push(Buffer.from(part));const body=JSON.parse(Buffer.concat(bytes).toString("utf8"));
   posts.push({body,key:req.headers["idempotency-key"]?.toString(),accept:req.headers.accept});ordinary=!body.commerceGoalApproval;
   if(ordinary&&req.headers.accept==="text/event-stream"){
    // Exercise the real ordinary SSE parser on the very same eligible dual route.
    const frame=(name:string,data:unknown)=>`event: ${name}\ndata: ${JSON.stringify(data)}\n\n`;
    accepted=true;res.writeHead(200,{"Content-Type":"text/event-stream; charset=utf-8","Cache-Control":"no-store"});
    res.end(frame("answer_delta",{seq:1,text:"普通回复预览。"})+frame("committed",{seq:2,receipt:old.receipt}));return;
   }
   if(mode==="unknown"){return json(res,503,{code:"OUTCOME_UNKNOWN"});}
   if(mode==="unknown-receipt"){accepted=true;return json(res,200,{plainReply:"chat-plain-reply-v2",state:"PLANNER_UNKNOWN",sourceSequence:1,userMessageId:view.messages[0].ID});}
   await gate;accepted=true;return json(res,200,old.receipt);
  }
  if(req.method==="GET"&&path.startsWith(upstream+"/plain-replies/")){
   lookups.push(path.split("/").at(-1)!);
   if(mode==="unknown"&&notFound)return json(res,404,{code:"NOT_FOUND"});
   accepted=true;return json(res,200,old.receipt);
  }
  unexpected.push(req.method+" "+path);return json(res,404,{code:"NOT_FOUND"});
 };
 const server=createServer((req,res)=>void receive(req,res));await new Promise<void>((resolve,reject)=>{server.once("error",reject);server.listen(43772,"127.0.0.1",resolve);});
 const close=async()=>{unlock();await new Promise<void>(resolve=>{server.close(()=>resolve());server.closeAllConnections();});};
 try{
  const salt="shuomi."+createHash("sha256").update(JSON.stringify([origin,"https://chat-compose.invalid","chat-compose-fixture"])).digest("hex").slice(0,32)+".session-token";
  await context.addCookies([{name:salt,value:await encode({secret,salt,maxAge:600,token:{accessToken:"fixture",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,identity:{tenantId:org,userId:actor,userType:"zitadel",roles:[]}}}),url:origin,httpOnly:true,sameSite:"Lax"},{name:"shuomi_effective_organization",value:org,url:origin}]);
  await page.setViewportSize({width,height:width===390?844:900});await page.route("**/*",r=>{
   const u=new URL(r.request().url()),p=u.pathname;if(u.origin!==origin)return r.abort();
   if(!p.startsWith("/api/")||p===api||p===api+"/messages"||p.startsWith(api+"/plain-replies/"))return r.continue();
   if(mode.endsWith("new")&&p==="/api/workbench/chat/conversations/scopes")return r.fulfill({json:{options:[{scope:conv.businessScope,confirmation:"c".repeat(64)}],next:"",incomplete:false}});
   if(mode.endsWith("new")&&p==="/api/workbench/chat/conversations"&&r.request().method()==="POST"){created++;expect(r.request().postDataJSON()).toEqual({scopeSelection:{kind:"general"},scopeConfirmation:"c".repeat(64)});return r.fulfill({json:{conversation:{...conv,Title:"",NextSequence:1},replay:false}});}
   if(p==="/api/workbench/context")return r.fulfill({json:{user:{id:actor},homeOrganizationId:org,effectiveOrganizationId:org,effectiveMemberId:"member-B-admin",selectionRequired:false,aiWorkbenchAvailable:true,...(native?{aiWorkbenchGeneralComposeAvailable:true}:{aiWorkbenchExecutionKind:"product.content.localize"}),aiWorkbenchChatTurnsReady:false,aiWorkbenchChatIntentReadiness:"UNAVAILABLE",aiWorkbenchPlanningReadiness:"UNAVAILABLE",organizations:[{id:org,name:"隔离企业",roles:["listingkit_admin"],permissions:["workbench.chat.use","workbench.chat.read"],capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}]}});
   if(r.request().method()!=="GET")unexpected.push(r.request().method()+" "+p);return r.fulfill({status:404,json:{code:"NOT_FOUND"}});
  });await page.goto("/workbench/ai/chat/"+(mode.endsWith("new")?"new":id));
  return {offer,posts,lookups,unexpected,close,unlock,reads:()=>reads,creations:()=>created,revoke:()=>{revoked=true;},reconcile:()=>{notFound=false;}};
 }catch(e){await close();throw e;}
}
// The isolated BFF is real; billing routes/receipts below are deliberately
// synthetic. There are no external accounts, providers, or charges.
for(const width of [1440,390])for(const mode of modes)test("task budget: "+mode+" at "+width,async({page,context,baseURL},info)=>{
 test.setTimeout(90_000);const s=await setup(page,context,baseURL!,width,mode);
 try{
  const input=page.getByRole("textbox",{name:"需求",exact:true}),button=page.getByRole("button",{name:"同意并开始本次任务",exact:true}),
   cost=page.getByLabel("本次任务费用",{exact:true}),usage=page.getByLabel("本次经营任务用量"),read=page.getByRole("button",{name:"核对原消息",exact:true});
  await expect(input).toBeEnabled({timeout:25_000});await input.fill(prompt);
  const toggle=page.getByRole("checkbox",{name:"作为经营任务",exact:true});
  await expect(button).toHaveCount(0);await expect(cost).toHaveCount(0);
  if(mode==="native-ordinary-new"){
   // Native storage Chat deliberately has no ordinary model owner. Starting
   // an ordinary draft must not submit a model request or select goal mode.
   await expect(toggle).not.toBeChecked();
   await page.getByRole("button",{name:"开始对话",exact:true}).click();
   await expect(page).toHaveURL(new RegExp(id+"$"));
   await expect(input).toHaveValue(prompt);
   await expect(toggle).not.toBeChecked();
   await expect(page.getByText(/当前无法普通回复/)).toBeVisible();
   expect(s.creations()).toBe(1);expect(s.posts).toHaveLength(0);
   await page.reload();await expect(input).toHaveValue(prompt);expect(s.posts).toHaveLength(0);
  }
  if(mode==="goal-new"||mode==="unavailable-goal-new"||mode==="native-goal-new"||mode==="native-unavailable-goal-new"){
   await toggle.check();await expect(cost).toHaveCount(0);await page.getByRole("button",{name:"查看本次任务费用"}).click();
   await expect(page).toHaveURL(new RegExp(id+"$"),{timeout:35_000});await expect(input).toHaveValue(prompt);await expect(toggle).toBeChecked();expect(s.creations()).toBe(1);expect(s.posts).toHaveLength(0);
   if(mode==="unavailable-goal-new"||mode==="native-unavailable-goal-new"){await expect(page.getByText(/当前没有可用的经营任务模型或额度/)).toBeVisible();await input.press("Enter");await expect(button).toHaveCount(0);expect(s.posts).toHaveLength(0);return;}
  }
  if(mode==="new"||mode==="unavailable-new"){
   s.unlock();if(mode==="new"){await expect(page.getByRole("button",{name:"开始对话",exact:true})).toBeEnabled({timeout:20_000});await input.press("Enter");}else await page.getByRole("button",{name:"开始对话",exact:true}).click();
   await expect(page).toHaveURL(new RegExp(id+"$"),{timeout:35_000});await expect(page.getByText("普通回复仍可使用。")).toBeVisible({timeout:25_000});expect(s.creations()).toBe(1);
   expect(s.posts.map(p=>p.body)).toEqual([{content:prompt,plainReply:"chat-plain-reply-v2"}]);await expect(button).toHaveCount(0);if(mode==="new")expect(s.posts[0].accept).toBe("text/event-stream");return;
  }
  if(mode==="unavailable"||mode==="ordinary-typed"){
   await expect(toggle).not.toBeChecked();await expect(page.getByText(/当前没有可用的经营任务模型或额度/)).toHaveCount(0);
   if(mode==="unavailable"){await toggle.check();await expect(page.getByText(/当前没有可用的经营任务模型或额度/)).toBeVisible();await toggle.uncheck();}
   s.unlock();if(mode==="ordinary-typed"){await expect(page.getByRole("button",{name:"发送消息",exact:true})).toBeEnabled();await input.press("Enter");}else await page.getByRole("button",{name:"发送消息",exact:true}).click();
   await expect(page.getByText("普通回复仍可使用。")).toBeVisible();if(mode==="ordinary-typed")expect(s.posts[0].accept).toBe("text/event-stream");expect(s.posts.map(p=>p.body)).toEqual([{content:prompt,plainReply:"chat-plain-reply-v2"}]);return;
  }
  if(mode!=="goal-new"&&mode!=="native-goal-new"){await expect(toggle).not.toBeChecked();await toggle.check();}
  await expect(cost).toContainText(s.offer.model);await expect(cost).toContainText(s.offer.billingMode==="usage_only"?"供应商可能另行收费":"最多使用企业的 2 AI 点");
  await input.press("Enter");expect(s.posts).toHaveLength(0);await expect(button).toBeFocused();
  await button.evaluate((el:HTMLButtonElement)=>{el.click();el.click();});await expect.poll(()=>s.posts.length).toBe(1);
  expect(s.posts[0].body).toEqual({content:prompt,plainReply:"chat-plain-reply-v2",commerceGoalApproval:s.offer.revision});
  expect(s.posts[0].key).toMatch(/^[a-f0-9-]{36}$/);expect(s.posts[0].accept??"").not.toContain("text/event-stream");s.unlock();
  if(mode==="unknown"){
    await expect(read).toBeVisible();await read.click();await expect(page.getByText(/尚未查到本次任务的回执/)).toBeVisible();
    await expect(page.getByRole("button",{name:"重新提交原消息"})).toHaveCount(0);
    await page.reload();await expect(read).toBeVisible();expect(s.posts).toHaveLength(1);
    s.reconcile();await read.click();await expect(usage).toContainText("已结算");
    expect(s.lookups.every(key=>key===s.posts[0].key)).toBe(true);
  }else if(mode==="unknown-receipt"){await expect(read).toBeVisible();await expect(usage).toContainText("用量待核对，不会重复发送");await expect(usage).not.toContainText("已扣 0");await expect(usage).not.toContainText("暂占");await page.reload();await expect(read).toBeVisible();await expect(button).toHaveCount(0);s.reconcile();await read.click();await expect(usage).toContainText("已结算");}else await expect(usage).toContainText("已结算");
  await expect(usage).toContainText(s.offer.billingMode==="usage_only"?"企业自有渠道，已调用 3 次":"已扣 0.5 / 2 AI 点");
  await expect(toggle).not.toBeChecked();await expect(cost).toHaveCount(0);const count=s.reads();await page.reload();await expect(usage).toBeVisible();expect(s.reads()).toBeGreaterThan(count);
  expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
  await usage.screenshot({path:info.outputPath("budget-"+mode+"-"+width+".png")});s.revoke();await page.evaluate(()=>window.dispatchEvent(new Event("blur")));
  await expect(usage).toHaveCount(0);await page.evaluate(()=>window.dispatchEvent(new Event("focus")));
  await expect(page.getByText("当前无法查看这条回复引用的资料。")).toBeVisible();await expect(usage).toHaveCount(0);
  await page.reload();await expect(button).toHaveCount(0);await expect(usage).toHaveCount(0);expect(s.posts).toHaveLength(1);
 }finally{await s.close();expect(s.unexpected).toEqual([]);}
});
