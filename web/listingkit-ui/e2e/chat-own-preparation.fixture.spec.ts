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
const singlePrompt="Add my own Fixture desk tray SKU X1, 0 in stock.";
const offer={revision:"a".repeat(64),routeRevision:"b".repeat(64),model:"Fixture strict v2",billingMode:"usage_only",maxMicropoints:"0",maxModelCalls:1,textOnly:true};
const singlePreparation={title:"Fixture desk tray",rows:[{attributes:{},evidence:"SKU X1",sku:"X1",stockSuggestion:{quantity:0,evidence:"0 in stock"}}],questions:["Price and currency?"]};
const saved={state:"saved",messageId:assistant.ID,itemId:"03000000-1111-4111-8111-000000000001",title:"Fixture desk tray"};
const pending={state:"native_pending",messageId:assistant.ID};

const multiPreparation={title:"Fixture desk tray",rows:[
 {attributes:{Color:"Black",Size:"M"},evidence:"Black M SKU BM USD 10 stock 0",sku:"BM",priceSuggestion:{amount:10,currency:"USD",evidence:"USD 10"},stockSuggestion:{quantity:0,evidence:"stock 0"}},
 {attributes:{Color:"Black",Size:"L"},evidence:"Black L SKU BL CNY 20",sku:"BL",priceSuggestion:{amount:20,currency:"CNY",evidence:"CNY 20"}},
 {attributes:{Color:"White",Size:"M"},evidence:"White M SKU WM EUR 12 stock 3",sku:"WM",priceSuggestion:{amount:12,currency:"EUR",evidence:"EUR 12"},stockSuggestion:{quantity:3,evidence:"stock 3"}},
],questions:[]};
const partialPreparation={title:"Fixture desk tray",rows:[
 {attributes:{Color:""},evidence:"SKU BM",sku:"BM"},{attributes:{Color:""},evidence:"SKU WM",sku:"WM"}
],questions:["Specify color and prices"]};
const ambiguousPreparation={title:"Fixture desk tray",rows:[
 {attributes:{Color:"Black",Size:"M"},evidence:"Black M SKU BM USD 10 stock 0",sku:"BM"},
 {attributes:{Color:"White",Size:"L"},evidence:"White L SKU WL EUR 20 stock 8",sku:"WL",priceSuggestion:{amount:20,currency:"EUR",evidence:"EUR 20"},stockSuggestion:{quantity:8,evidence:"stock 8"}}
],questions:[]};
for(const {width,mode} of [
 {width:1440,mode:"single"},{width:390,mode:"single"},{width:390,mode:"unknown"},{width:390,mode:"omit"},
 {width:1440,mode:"multi"},{width:390,mode:"multi"},{width:390,mode:"edit"},{width:390,mode:"partial"},{width:390,mode:"ambiguous"},
 {width:1440,mode:"listing"},{width:390,mode:"listing"}
]){
 test("native own preparation "+width+" "+mode,async({page,context,baseURL},info)=>{
  test.setTimeout(100000);
  const unknown=mode==="unknown",omit=mode==="omit",listing=mode==="listing",multi=mode==="multi"||mode==="edit"||listing,partial=mode==="partial",ambiguous=mode==="ambiguous";
  const prompt=multi?"Add my own desk tray. Black M SKU BM USD 10 stock 0; Black L SKU BL CNY 20; White M SKU WM EUR 12 stock 3.":partial?"Add my own desk tray SKU BM and SKU WM.":ambiguous?"Add my own desk tray. Black M SKU BM USD 10 stock 0; White L SKU WL EUR 20 stock 8.":singlePrompt;
  const preparation=multi?multiPreparation:partial?partialPreparation:ambiguous?ambiguousPreparation:singlePreparation,draft={state:"editing",messageId:assistant.ID,preparation};
  const origin=baseURL!,messages:unknown[]=[],saves:unknown[]=[],unexpected:string[]=[];
  let accepted=false,receipt:unknown=draft,reads=0,selected=false;
  const user=view.messages[0].ID,shop="05000000-1111-4111-8111-000000000001";
  const goalPath=upstream+"/listing/goals/"+user+"/selection",goalWrites:unknown[]=[];
  const selection=()=>selected?{selected:true,itemId:saved.itemId,storeId:shop,itemVersion:1,childMessageIds:[],mainImageApproved:false,mainImageState:"missing"}:{selected:false};
  const json=(res:ServerResponse,status:number,body:unknown)=>{res.writeHead(status,{"Content-Type":"application/json"});res.end(JSON.stringify(body))};
  const server=createServer(async(req,res)=>{
   const path=new URL(req.url??"/","http://localhost").pathname;
   if(req.headers["x-requested-organization-id"]!==org)return json(res,403,{code:"FORBIDDEN"});
   if(req.method==="GET"&&path===upstream){
    const eligible=listing&&receipt===saved;
    return json(res,200,{...view,plainReplyAvailable:false,commerceGoalOffer:offer,conversation:{...conv,NextSequence:accepted?3:1},
     ...(listing?{messageListingAvailable:true,listingGoalAvailable:true}:{}),messages:accepted?[
      {...view.messages[0],Content:prompt,...(eligible?{listingSavedOwn:{itemId:saved.itemId,title:saved.title},...(selected?{listingGoalSelected:true}:{})}:{})},
      {...assistant,commerceGoal:{text:"自有商品资料",ownPreparation:receipt,...(eligible?{draftSourceMessageId:user}:{})}}]:[]});
   }
   if(listing&&path===goalPath){
    if(receipt!==saved)return json(res,404,{code:"NOT_FOUND"});
    if(req.method==="GET")return json(res,200,selection());
    if(req.method==="POST"){
     const chunks=[];for await(const part of req)chunks.push(Buffer.from(part));
     const body=JSON.parse(Buffer.concat(chunks).toString("utf8"));
     goalWrites.push(body);expect(body).toEqual({itemId:saved.itemId,storeId:shop});expect(selected).toBe(false);
     selected=true;return json(res,200,selection());
    }
   }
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
    if(p===api||p===api+"/messages"||p.startsWith(api+"/plain-replies/")||p===intakePath.replace("/api/v1","/api")||listing&&p===goalPath.replace("/api/v1","/api"))return route.continue();
    if(listing&&p==="/api/workbench/stores")return route.fulfill({json:{items:[{id:shop,name:"Fixture Shopify",platform:"shopify",region:"US",externalStoreId:"",recordStatus:"active",serviceStatus:"pending_activation",serviceStartedAt:null,serviceExpiresAt:null,connectionStatus:"connected",version:1,createdAt:new Date(conv.CreatedAt).toISOString(),updatedAt:new Date(conv.UpdatedAt).toISOString()}],pagination:{page:1,pageSize:100,total:1}}});
    if(listing&&p==="/api/workbench/chat/subjects/own_product/"+saved.itemId)return route.fulfill({json:{subject:{kind:"own_product",id:saved.itemId,catalogVersion:"1",publicationId:"pub-fixture"},productKey:"TRAY",gapWorkState:"clear",contentFacts:{titlePresent:true,descriptionPresent:false,sellingPointCount:0}}});
    if(p==="/api/workbench/context")return route.fulfill({json:{user:{id:actor},homeOrganizationId:org,effectiveOrganizationId:org,effectiveMemberId:member,selectionRequired:false,aiWorkbenchAvailable:true,aiWorkbenchGeneralComposeAvailable:true,aiWorkbenchChatTurnsReady:false,aiWorkbenchChatIntentReadiness:"UNAVAILABLE",aiWorkbenchPlanningReadiness:"UNAVAILABLE",organizations:[{id:org,name:"Fixture org",roles:["listingkit_admin"],permissions:["workbench.chat.use","workbench.chat.read","workbench.collection.read","workbench.collection.manage",...(listing?["workbench.store.read","workbench.supply.read","workbench.supply.manage","workbench.listing.submit"]:[])],capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}]}});
    if(route.request().method()!=="GET")unexpected.push(route.request().method()+" "+p);
    return route.fulfill({status:404,json:{code:"NOT_FOUND"}});
   });
   const box=page.locator('[data-chat-message-id="'+assistant.ID+'"]'),input=page.getByRole("textbox",{name:"需求",exact:true}),send=page.getByRole("button",{name:"发送消息",exact:true});
   await page.goto("/workbench/ai/chat/"+id);
   await expect(input).toBeEnabled({timeout:25000});await input.fill(prompt);await send.click();
   const confirm=box.getByRole("button",{name:"确认保存"});
   await expect(confirm).toBeEnabled({timeout:20000});
   await expect(box.getByLabel("商品名称")).toHaveValue("Fixture desk tray");
   const row=(n:number)=>box.getByRole("group",{name:`SKU ${n}`,exact:true});
   const sku=(n:number)=>row(n).getByLabel("SKU",{exact:true});
   if(multi){
    await expect(sku(1)).toHaveValue("BM");await expect(sku(2)).toHaveValue("BL");await expect(sku(3)).toHaveValue("WM");
    await expect(row(1).getByLabel("Color",{exact:true})).toHaveValue("Black");await expect(row(1).getByLabel("Size",{exact:true})).toHaveValue("M");
    await expect(row(2).getByLabel("Color",{exact:true})).toHaveValue("Black");await expect(row(2).getByLabel("Size",{exact:true})).toHaveValue("L");
    await expect(row(3).getByLabel("Color",{exact:true})).toHaveValue("White");await expect(row(3).getByLabel("Size",{exact:true})).toHaveValue("M");
    await expect(row(1).getByLabel("库存（未知留空）")).toHaveValue("0");
    await expect(row(2).getByLabel("库存（未知留空）")).toHaveValue("");
    await expect(row(4)).toHaveCount(0);
   }else if(partial){
    await expect(sku(1)).toHaveValue("BM");await expect(sku(2)).toHaveValue("WM");
    await expect(box.getByLabel("规格名称 1",{exact:true})).toHaveValue("Color");
    await expect(row(1).getByLabel("Color",{exact:true})).toHaveValue("");
    await expect(row(1).getByLabel("币种",{exact:true})).toHaveValue("");
   }else if(ambiguous){
    await expect(sku(1)).toHaveValue("BM");await expect(sku(2)).toHaveValue("WL");
    await expect(row(1).getByLabel("币种",{exact:true})).toHaveValue("");
    await expect(row(1).getByLabel("价格",{exact:true})).toHaveValue("");
    await expect(row(1).getByLabel("库存（未知留空）")).toHaveValue("");
    await expect(row(1).getByText("原文：Black M SKU BM USD 10 stock 0")).toBeVisible();
    await expect(row(2).getByLabel("价格",{exact:true})).toHaveValue("20");
    await expect(row(2).getByLabel("库存（未知留空）")).toHaveValue("8");
   }else{
    await expect(box.getByLabel("SKU",{exact:true})).toHaveValue("X1");
    await expect(box.getByLabel("币种",{exact:true})).toHaveValue("");
    await expect(box.getByLabel("价格",{exact:true})).toHaveValue("");
    await expect(box.getByLabel("库存（未知留空）")).toHaveValue("0");
   }
   expect(messages).toEqual([{content:prompt,plainReply:"chat-plain-reply-v2",commerceGoalRouteRevision:offer.routeRevision}]);
   expect(saves).toEqual([]);
   expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
   await box.screenshot({path:info.outputPath("native-own-"+mode+"-"+width+".png")});
   if(omit){
    await box.getByRole("button",{name:"暂不添加 SKU"}).click();
    await expect(box.getByText("仅保存商品资料，不添加 SKU。")).toBeVisible();
    await expect(box.getByLabel("SKU",{exact:true})).toHaveCount(0);
   }else if(mode==="edit"){
    await row(2).getByRole("button",{name:"移除 SKU 2"}).click();
    await expect(sku(2)).toHaveValue("WM");
    await box.getByRole("button",{name:"添加 SKU",exact:true}).click();
    await expect(row(3).getByLabel("Color",{exact:true})).toHaveValue("");
    await expect(row(3).getByLabel("Size",{exact:true})).toHaveValue("");
    await row(3).getByLabel("Color",{exact:true}).fill("Green");await row(3).getByLabel("Size",{exact:true}).fill("M");
    await sku(3).fill("GM");await row(3).getByLabel("币种",{exact:true}).fill("USD");await row(3).getByLabel("价格",{exact:true}).fill("13");
   }else if(partial){
    await row(1).getByLabel("Color",{exact:true}).fill("Black");await row(2).getByLabel("Color",{exact:true}).fill("White");
    await row(1).getByLabel("币种",{exact:true}).fill("USD");await row(2).getByLabel("币种",{exact:true}).fill("EUR");
    await row(1).getByLabel("价格",{exact:true}).fill("10");await row(2).getByLabel("价格",{exact:true}).fill("12");
   }else if(ambiguous){
    await row(1).getByLabel("币种",{exact:true}).fill("USD");
    await row(1).getByLabel("价格",{exact:true}).fill("10");
    await row(1).getByLabel("库存（未知留空）").fill("0");
   }else if(!multi){
    await box.getByLabel("币种",{exact:true}).fill("USD");await box.getByLabel("价格",{exact:true}).fill("0");
   }
   expect(saves).toHaveLength(0);
   await confirm.click();
   await expect.poll(()=>saves.length).toBe(1);
   const payload=saves[0] as {command:{product:{title:string;variants?:{sourceId:string;sku:string;attributes:Record<string,string>;currency:string;price:number;stock?:number}[]}},suggestedRows:{index:number;sourceId:string|null}[]};
   const variants=payload.command.product.variants??[];
   if(omit){
    expect(variants).toEqual([]);expect(payload.suggestedRows).toEqual([{index:0,sourceId:null}]);
   }else if(mode==="edit"){
    expect(variants.map(v=>[v.sku,v.attributes,v.currency,v.price,v.stock])).toEqual([
     ["BM",{Color:"Black",Size:"M"},"USD",10,0],["WM",{Color:"White",Size:"M"},"EUR",12,3],["GM",{Color:"Green",Size:"M"},"USD",13,undefined]]);
    expect(payload.suggestedRows).toEqual([{index:0,sourceId:variants[0].sourceId},{index:1,sourceId:null},{index:2,sourceId:variants[1].sourceId}]);
   }else if(multi){
    expect(variants.map(v=>[v.sku,v.attributes,v.currency,v.price,v.stock])).toEqual([
     ["BM",{Color:"Black",Size:"M"},"USD",10,0],["BL",{Color:"Black",Size:"L"},"CNY",20,undefined],["WM",{Color:"White",Size:"M"},"EUR",12,3]]);
    expect(payload.suggestedRows).toEqual(variants.map((v,index)=>({index,sourceId:v.sourceId})));
   }else if(partial){
    expect(variants.map(v=>[v.sku,v.attributes,v.currency,v.price,v.stock])).toEqual([
     ["BM",{Color:"Black"},"USD",10,undefined],["WM",{Color:"White"},"EUR",12,undefined]]);
    expect(payload.suggestedRows).toEqual(variants.map((v,index)=>({index,sourceId:v.sourceId})));
   }else if(ambiguous){
    expect(variants.map(v=>[v.sku,v.attributes,v.currency,v.price,v.stock])).toEqual([
     ["BM",{Color:"Black",Size:"M"},"USD",10,0],["WL",{Color:"White",Size:"L"},"EUR",20,8]]);
    expect(payload.suggestedRows).toEqual(variants.map((v,index)=>({index,sourceId:v.sourceId})));
   }else{
    expect(variants).toMatchObject([{sku:"X1",currency:"USD",price:0,stock:0}]);
    expect(payload.suggestedRows).toEqual([{index:0,sourceId:variants[0].sourceId}]);
   }
   if(listing){
    // The successful save immediately refreshes the original message and
    // opens the existing fixed-product goal; no second product selection.
    await box.getByRole("button",{name:"继续准备这件商品的 Shopify 草稿"}).click();
    const plan=page.locator('[data-chat-message-id="'+user+'"]').getByRole("region",{name:"Shopify 草稿计划"});
    await expect(plan).toContainText(saved.title);
    await plan.getByRole("button",{name:"选择目标店铺"}).click();
    await expect(plan.getByRole("option",{name:"Fixture Shopify"})).toHaveCount(1);
    await expect(plan.getByLabel("目标店铺")).toBeEnabled();
    await expect(plan.getByLabel("我的采集批次")).toHaveCount(0);
    await expect(plan.getByRole("button",{name:"从智能选品结果选择"})).toHaveCount(0);
    await plan.getByLabel("目标店铺").selectOption(shop);
    const confirmStore=plan.getByRole("button",{name:"用这件商品和店铺开始"});
    await expect(confirmStore).toBeEnabled();
    await confirmStore.click();
    await expect.poll(()=>goalWrites.length).toBe(1);
    await page.reload();
    await expect(plan).toContainText("Fixture Shopify");
    expect(goalWrites).toEqual([{itemId:saved.itemId,storeId:shop}]);
    expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
   }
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
