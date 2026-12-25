import {createHash} from "node:crypto";
import {createServer,type ServerResponse} from "node:http";
import {encode} from "@auth/core/jwt";
import {expect,test} from "@playwright/test";
import established from "./fixtures/chat-goal-evidence.json";

const secret="codex-chat-compose-synthetic-ui-only";
test.skip(process.env.CHAT_PLAIN_STREAM_FIXTURE!=="1"||process.env.AUTH_SECRET!==secret,"isolated Chat fixture only");
const sample=established.samples[0],view=sample.conversation,conv=view.conversation;
const {ID:id,Scope:{ActorID:actor,OrganizationID:org}}=conv;
const member="member-B-admin",upstream=sample.path,api=upstream.replace("/api/v1","/api"),assistant=view.messages[1];
const intakePath=upstream+"/own-product-intakes/"+assistant.ID;
const prompt="Add my own Fixture desk tray SKU X1, 0 in stock.";
const offer={revision:"a".repeat(64),routeRevision:"b".repeat(64),model:"Fixture strict v2",billingMode:"usage_only",maxMicropoints:"0",maxModelCalls:1,textOnly:true};
const preparation={title:"Fixture desk tray",rows:[{attributes:{},evidence:"SKU X1",sku:"X1",stockSuggestion:{quantity:0,evidence:"0 in stock"}}],questions:["Price and currency?"]};
const draft={state:"editing",messageId:assistant.ID,preparation};
const saved={state:"saved",messageId:assistant.ID,itemId:"03000000-1111-4111-8111-000000000001",title:"Fixture desk tray"};
const pending={state:"native_pending",messageId:assistant.ID};

for(const {width,unknown,omit} of [{width:1440,unknown:false,omit:false},{width:390,unknown:false,omit:false},{width:390,unknown:true,omit:false},{width:390,unknown:false,omit:true}]){
 test("native own preparation "+width+(unknown?" unknown ACK":omit?" explicit no SKU":" confirmed"),async({page,context,baseURL},info)=>{
  test.setTimeout(100000);
  const origin=baseURL!,messages:unknown[]=[],saves:unknown[]=[],unexpected:string[]=[];
  let accepted=false,receipt:unknown=draft,reads=0;
  const json=(res:ServerResponse,status:number,body:unknown)=>{res.writeHead(status,{"Content-Type":"application/json"});res.end(JSON.stringify(body))};
  const server=createServer(async(req,res)=>{
   const path=new URL(req.url??"/","http://localhost").pathname;
   if(req.headers["x-requested-organization-id"]!==org)return json(res,403,{code:"FORBIDDEN"});
   if(req.method==="GET"&&path===upstream)return json(res,200,{...view,plainReplyAvailable:false,commerceGoalOffer:offer,conversation:{...conv,NextSequence:accepted?3:1},messages:accepted?[{...view.messages[0],Content:prompt},{...assistant,commerceGoal:{text:"自有商品资料",ownPreparation:receipt}}]:[]});
   if(req.method==="GET"&&path.startsWith(upstream+"/plain-replies/"))return json(res,200,sample.receipt);
   if(req.method==="POST"&&(path===upstream+"/messages"||path===intakePath)){
    const chunks=[];for await(const part of req)chunks.push(Buffer.from(part));
    const body=JSON.parse(Buffer.concat(chunks).toString("utf8"));
    if(path===upstream+"/messages"){messages.push(body);accepted=true;return json(res,200,sample.receipt)}
    saves.push(body);receipt=unknown?pending:saved;
    expect(req.headers["x-expected-member-id"]).toBe(member);
    return json(res,unknown?503:200,unknown?{code:"OUTCOME_UNKNOWN"}:receipt);
   }
   if(req.method==="GET"&&path===intakePath){reads++;return json(res,200,receipt)}
   unexpected.push((req.method??"")+" "+path);return json(res,404,{code:"NOT_FOUND"});
  });
  await new Promise<void>((ok,fail)=>{server.once("error",fail);server.listen(43772,"127.0.0.1",ok)});
  try{
   const salt="shuomi."+createHash("sha256").update(JSON.stringify([origin,"https://chat-compose.invalid","chat-compose-fixture"])).digest("hex").slice(0,32)+".session-token";
   await context.addCookies([{name:salt,value:await encode({secret,salt,maxAge:600,token:{accessToken:"fixture",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,identity:{tenantId:org,userId:actor,userType:"zitadel",roles:[]}}}),url:origin,httpOnly:true,sameSite:"Lax"},{name:"shuomi_effective_organization",value:org,url:origin}]);
   await page.setViewportSize({width,height:width===390?844:900});
   await page.route("**/*",route=>{
    const u=new URL(route.request().url()),p=u.pathname;
    if(u.origin!==origin)return route.abort();
    if(!p.startsWith("/api/"))return route.continue();
    if(p===api||p===api+"/messages"||p.startsWith(api+"/plain-replies/")||p===intakePath.replace("/api/v1","/api"))return route.continue();
    if(p==="/api/workbench/context")return route.fulfill({json:{user:{id:actor},homeOrganizationId:org,effectiveOrganizationId:org,effectiveMemberId:member,selectionRequired:false,aiWorkbenchAvailable:true,aiWorkbenchGeneralComposeAvailable:true,aiWorkbenchChatTurnsReady:false,aiWorkbenchChatIntentReadiness:"UNAVAILABLE",aiWorkbenchPlanningReadiness:"UNAVAILABLE",organizations:[{id:org,name:"Fixture org",roles:["listingkit_admin"],permissions:["workbench.chat.use","workbench.chat.read","workbench.collection.read","workbench.collection.manage"],capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}]}});
    if(route.request().method()!=="GET")unexpected.push(route.request().method()+" "+p);
    return route.fulfill({status:404,json:{code:"NOT_FOUND"}});
   });
   const box=page.locator('[data-chat-message-id="'+assistant.ID+'"]'),input=page.getByRole("textbox",{name:"需求",exact:true}),send=page.getByRole("button",{name:"发送消息",exact:true});
   await page.goto("/workbench/ai/chat/"+id);
   await expect(input).toBeEnabled({timeout:25000});await input.fill(prompt);await send.click();
   const confirm=box.getByRole("button",{name:"确认保存"});
   await expect(confirm).toBeEnabled({timeout:20000});
   await expect(box.getByLabel("商品名称")).toHaveValue("Fixture desk tray");
   await expect(box.getByLabel("SKU",{exact:true})).toHaveValue("X1");
   await expect(box.getByLabel("币种",{exact:true})).toHaveValue("");
   await expect(box.getByLabel("价格",{exact:true})).toHaveValue("");
   await expect(box.getByLabel("库存（未知留空）")).toHaveValue("0");
   expect(messages).toEqual([{content:prompt,plainReply:"chat-plain-reply-v2",commerceGoalRouteRevision:offer.routeRevision}]);
   expect(saves).toEqual([]);
   expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
   await box.screenshot({path:info.outputPath("native-own-"+width+".png")});
   if(omit){
    await box.getByRole("button",{name:"暂不添加 SKU"}).click();
    await expect(box.getByText("仅保存商品资料，不添加 SKU。")).toBeVisible();
    await expect(box.getByLabel("SKU",{exact:true})).toHaveCount(0);
    expect(saves).toHaveLength(0);
   }else{
    await box.getByLabel("币种",{exact:true}).fill("USD");await box.getByLabel("价格",{exact:true}).fill("0");
   }
   await confirm.click();
   await expect.poll(()=>saves.length).toBe(1);
   if(omit){
    expect(saves[0]).toMatchObject({command:{action:"create_product",product:{title:"Fixture desk tray",images:[]}},images:[],omitSuggestedVariant:true});
    expect((saves[0] as {command:{product:{variants?:unknown[]}}}).command.product.variants??[]).toEqual([]);
   }else expect(saves[0]).toMatchObject({command:{action:"create_product",product:{title:"Fixture desk tray",variants:[{sku:"X1",currency:"USD",price:0,stock:0}],images:[]}},images:[]});
   await page.reload();
   if(unknown){
    await expect(box.getByRole("button",{name:"查看保存状态"})).toBeVisible();
    await box.getByRole("button",{name:"查看保存状态"}).click();
    await expect.poll(()=>reads).toBe(1);
   }else await expect(box.getByRole("link",{name:"查看自有商品"})).toHaveAttribute("href","/workbench/data/mine/own/"+saved.itemId);
   await expect(confirm).toHaveCount(0);
   expect(messages).toHaveLength(1);expect(saves).toHaveLength(1);expect(unexpected).toEqual([]);
  }finally{await new Promise<void>(resolve=>{server.close(()=>resolve());server.closeAllConnections()})}
 });
}
