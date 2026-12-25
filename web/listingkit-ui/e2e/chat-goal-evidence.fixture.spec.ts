import {createHash} from "node:crypto";
import {createServer,type ServerResponse} from "node:http";
import {encode} from "@auth/core/jwt";
import {expect,test} from "@playwright/test";
import cases from "./fixtures/chat-goal-evidence.json";

const secret="codex-chat-compose-synthetic-ui-only";
test.skip(process.env.CHAT_PLAIN_STREAM_FIXTURE!=="1"||process.env.AUTH_SECRET!==secret,"requires isolated loopback ordinary Chat");
// A loopback upstream replays the isolated owner's HTTP messages. This runs the
// production BFF and browser; it never executes an agent, store or model request.
const signals=[
 {name:"enough",tools:["discover","samples","inspect","assessment"],visible:["不能据此判断销量或利润","同规格到岸成本","资料出处","Fixed under-sink organizer","包装 1 piece","24.99 USD","29.99 USD","当前已保存经营评估"]},
 {name:"conflict",tools:["discover","samples","inspect"],visible:["不同时间","不按差价排名","资料出处","Adjustable under-sink organizer","24.99 USD","29.99 USD"]},
 {name:"missing",tools:["discover","samples"],visible:["需要补充同日同口径报价","不能据此判断需求","这个项目没有可见的已保存样本"]},
 {name:"old-link",tools:["discover","samples"],visible:["请核实原样本版本和读取权限","这页没有可核实的样本，不能判断资料为空"]},
 {name:"partial",tools:["discover","samples"],visible:["还有未读样本","不能判断市场需求","已保存样本","amazon_data"]}
 ,{name:"long-ordinary",tools:[],visible:["Long natural reply heading","End of long natural reply"]}
] as const;
for(const width of [1440,390])for(const [index,signal] of signals.entries())
test("ordinary Chat goal evidence: "+signal.name+" at "+width,async({page,context,baseURL},info)=>{
 test.setTimeout(100_000);
 const longOrdinary=signal.name==="long-ordinary",sample=cases.samples[longOrdinary?0:index],{name:scenario,visible}=signal,sourceView=sample.conversation,conv=sourceView.conversation,[sourceUser,sourceAssistant]=sourceView.messages;
 const longText="## Long natural reply heading\n\n"+"Detailed natural reply. ".repeat(850)+"\n\n**End of long natural reply** [unsafe](https://example.invalid) ![remote](https://example.invalid/a.png)";
 const older=longOrdinary?Array.from({length:28},(_,index)=>{const identity={ID:"03000000-1111-4111-8111-"+String(index+1).padStart(12,"0"),ConversationID:conv.ID,Sequence:index+1,CreatedAt:sourceUser.CreatedAt};return index%2===0?{...identity,Author:"USER",Content:"Earlier normal question "+index,kind:"TEXT"}:{...identity,Author:"ASSISTANT",Content:"\u6b64\u56de\u590d\u5df2\u4fdd\u5b58\u3002",kind:"COMMERCE_GOAL_REF",ordinaryReply:true,commerceGoal:{text:("Earlier detailed result "+index+". ").repeat(800),markdown:true}};}):[];
 const user=longOrdinary?{...sourceUser,Sequence:older.length+1}:sourceUser;
 const assistant=longOrdinary?{...sourceAssistant,Sequence:older.length+2,Content:"\u6b64\u56de\u590d\u5df2\u4fdd\u5b58\u3002",ordinaryReply:true,commerceGoal:{text:longText,markdown:true}}:sourceAssistant;
 const view={...sourceView,conversation:{...conv,NextSequence:older.length+3},messages:[...older,user,assistant]};
 const receipt=longOrdinary?{...sample.receipt,sourceSequence:user.Sequence}:sample.receipt;
 if(longOrdinary)expect(Buffer.byteLength(JSON.stringify(view))).toBeGreaterThan(256*1024);
 const id=conv.ID,{ActorID:actor,OrganizationID:org}=conv.Scope,origin=baseURL!;if(!longOrdinary)expect(sample.tools).toEqual(signal.tools);
 const path=sample.path,api=path.replace("/api/v1","/api"),url="/workbench/ai/chat/"+id;
 const writes:{body:unknown;key:string|undefined}[]=[],receipts:string[]=[],unexpected:string[]=[];let reads=0,accepted=false,revoked=false,normal=false,pause=false;
 let release:()=>void=()=>{};const gate=new Promise<void>(resolve=>{release=resolve;});
 const normalUser="今天先到这里",normalText="好的，等你准备好再继续。",stamp=user.CreatedAt;
 const followUser="04000000-1111-4111-8111-000000000001",followReply="04000000-1111-4111-8111-000000000002";
 const reply=(res:ServerResponse,status:number,data:unknown)=>{res.writeHead(status,{"Content-Type":"application/json"});res.end(JSON.stringify(data));};
 const server=createServer(async(req,res)=>{
  const u=new URL(req.url??"/","http://localhost");
  if(req.headers["x-requested-organization-id"]!==org)return reply(res,403,{code:"FORBIDDEN"});
  if(req.method==="GET"&&u.pathname===path){
   reads++;if(pause)await gate;
   if(accepted&&revoked&&!normal&&scenario==="enough")return reply(res,200,cases.archived);
   const withheld=(item:object)=>revoked?Object.fromEntries(Object.entries(item).filter(([k])=>k!=="commerceGoal"&&k!=="ordinaryReply")):item;
   const projected=withheld(assistant);
   const messages:object[]=accepted?[...older.map(withheld),user,projected]:older.map(withheld);
   if(normal)messages.push({ID:followUser,ConversationID:id,Sequence:3,Author:"USER",Content:normalUser,CreatedAt:stamp},
    {ID:followReply,ConversationID:id,Sequence:4,Author:"ASSISTANT",Content:normalText,CreatedAt:stamp});
   return reply(res,200,accepted&&!revoked&&!normal?view:{...view,conversation:{...conv,NextSequence:messages.length+1},messages});
  }
  if(req.method==="GET"&&u.pathname.startsWith(path+"/plain-replies/")){
   const key=u.pathname.split("/").at(-1)!;receipts.push(key);
   if(key===writes[0]?.key)return reply(res,200,receipt);
   if(normal&&key===writes[1]?.key)return reply(res,200,{state:"COMPLETE",plainReply:"chat-plain-reply-v2",sourceSequence:3,userMessageId:followUser,assistantMessageId:followReply});
   return reply(res,404,{code:"NOT_FOUND"});
  }
  if(req.method==="POST"&&u.pathname===path+"/messages"){
   const chunks=[];for await(const chunk of req)chunks.push(Buffer.from(chunk));
   const body=JSON.parse(Buffer.concat(chunks).toString("utf8"));writes.push({body,key:req.headers["idempotency-key"]?.toString()});
   if(!accepted){accepted=true;return reply(res,200,receipt);}
   if(body.content!==normalUser||normal)return reply(res,409,{code:"UNEXPECTED_MESSAGE"});normal=true;
   return reply(res,200,{state:"COMPLETE",plainReply:"chat-plain-reply-v2",sourceSequence:3,userMessageId:followUser,assistantMessageId:followReply});
  }
  unexpected.push(req.method+" "+u.pathname);return reply(res,404,{code:"NOT_FOUND"});
 });
 await new Promise<void>((ok,fail)=>{server.once("error",fail);server.listen(43772,"127.0.0.1",ok);});
 try{
  const salt="shuomi."+createHash("sha256").update(JSON.stringify([origin,"https://chat-compose.invalid","chat-compose-fixture"])).digest("hex").slice(0,32)+".session-token";
  await context.addCookies([{name:salt,value:await encode({secret,salt,maxAge:600,token:{accessToken:"fixture",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,identity:{tenantId:org,userId:actor,userType:"zitadel",roles:[]}}}),url:origin,httpOnly:true,sameSite:"Lax"},{name:"shuomi_effective_organization",value:org,url:origin}]);
  await page.setViewportSize({width,height:width===390?844:900});await page.route("**/*",route=>{
   const u=new URL(route.request().url()),p=u.pathname;if(u.origin!==origin)return route.abort();if(!p.startsWith("/api/"))return route.continue();
   if(p===api||p===api+"/messages"||p.startsWith(api+"/plain-replies/"))return route.continue();
   if(p==="/api/workbench/context")return route.fulfill({json:{user:{id:actor},homeOrganizationId:org,effectiveOrganizationId:org,effectiveMemberId:"member-B-admin",selectionRequired:false,aiWorkbenchAvailable:true,aiWorkbenchExecutionKind:"product.content.localize",aiWorkbenchChatTurnsReady:false,aiWorkbenchChatIntentReadiness:"UNAVAILABLE",aiWorkbenchPlanningReadiness:"UNAVAILABLE",organizations:[{id:org,name:"隔离测试企业",roles:["listingkit_admin"],permissions:["workbench.chat.use","workbench.chat.read"],capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}]}});
   if(route.request().method()!=="GET")unexpected.push(route.request().method()+" "+p);
   return route.fulfill({status:404,json:{code:"NOT_FOUND"}});
  });
  const box=page.locator('[data-chat-message-id="'+assistant.ID+'"]'),input=page.getByRole("textbox",{name:"需求",exact:true}),send=page.getByRole("button",{name:"发送消息",exact:true});
  await page.goto(url);await expect(input).toBeEnabled({timeout:25_000});await input.fill(user.Content);await send.click();
  for(const snippet of visible)await expect(box).toContainText(snippet,{timeout:15_000});
  if(longOrdinary){await expect(box.getByRole("heading",{name:visible[0]})).toBeVisible();await expect(box.locator("strong")).toHaveText(visible[1]);await expect(box.getByRole("link")).toHaveCount(0);await expect(box.getByRole("img")).toHaveCount(0);}else await expect(box.locator("p")).toHaveText(assistant.commerceGoal!.text);
  expect(writes).toEqual([{body:{content:user.Content,plainReply:"chat-plain-reply-v2"},key:expect.stringMatching(/^[a-f0-9-]{36}$/)}]);
  await expect(box.getByRole("button",{name:/创建草稿|发布|确认刊登/})).toHaveCount(0);
  const persisted=()=>page.evaluate(()=>JSON.stringify([{...localStorage},{...sessionStorage}]));
  expect(await persisted()).not.toContain(visible[0]);expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
  if(!longOrdinary)await box.screenshot({path:info.outputPath("goal-"+scenario+"-"+width+".png")});
  const n=reads;await page.reload();for(const snippet of visible)await expect(box).toContainText(snippet,{timeout:15_000});
  expect(reads).toBeGreaterThan(n);expect(writes).toHaveLength(1);
  // Hide immediately on loss of freshness, even with the previous page cached.
  revoked=true;pause=true;await page.evaluate(()=>window.dispatchEvent(new Event("blur")));
  for(const snippet of visible)await expect(page.getByText(snippet,{exact:false})).toHaveCount(0);
  await page.evaluate(()=>window.dispatchEvent(new Event("focus")));await expect(box).not.toContainText(visible[0]);
  release();const hidden=longOrdinary?"\u5f53\u524d\u65e0\u6cd5\u67e5\u770b\u6b64\u56de\u590d\u5185\u5bb9\u3002":"当前无法查看这条回复引用的资料。";await expect(box).toContainText(hidden);await page.reload();await expect(box).toContainText(hidden);
  for(const snippet of visible)await expect(box).not.toContainText(snippet,{timeout:15_000});expect(writes).toHaveLength(1);
  if(scenario==="enough"){await input.fill(normalUser);await send.click();await expect(page.getByText(normalText,{exact:true})).toBeVisible();
   expect(writes[1].body).toEqual({content:normalUser,plainReply:"chat-plain-reply-v2"});expect(writes[1].key).not.toBe(writes[0].key);}
  expect(receipts.every(key=>writes.some(w=>w.key===key))).toBe(true);expect(unexpected).toEqual([]);
 }finally{release();await new Promise<void>(resolve=>{server.close(()=>resolve());server.closeAllConnections();});}
});
