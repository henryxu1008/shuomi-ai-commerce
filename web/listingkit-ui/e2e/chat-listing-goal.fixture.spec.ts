import {createHash} from "node:crypto";
import {encode} from "@auth/core/jwt";
import {expect,test} from "@playwright/test";
const secret="codex-chat-compose-synthetic-ui-only";
test.skip(process.env.CHAT_COMPOSE_UI_FIXTURE!=="1"||process.env.AUTH_SECRET!==secret,"requires isolated synthetic UI");
for(const width of [1440,390])test("original Shopify goal chooses once, restores the exact user's child and binds current draft at "+width+"px",async({page,context,baseURL})=>{
  const origin=baseURL!,at="2026-12-23T09:00:00Z",id=(n:number)=>"550e8400-e29b-41d4-a716-44665544000"+n;
  const conv=id(1),root=id(2),other=id(3),child=id(4),shop=id(5),product=id(6),batch=id(7);
  const path="/api/workbench/chat/conversations/"+conv,goal=path+"/listing/goals/"+root+"/selection",listing=path+"/listing/messages/"+root;
  const name="shuomi."+createHash("sha256").update(JSON.stringify([origin,"https://chat-compose.invalid","chat-compose-fixture"])).digest("hex").slice(0,32)+".session-token";
  await context.addCookies([{name,value:await encode({secret,salt:name,maxAge:600,token:{accessToken:"fixture",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,identity:{tenantId:"org",userId:"user",userType:"zitadel",roles:[]}}}),url:origin,httpOnly:true,sameSite:"Lax"}]);
  await page.setViewportSize({width,height:900});
  const requestText="把这款商品准备好并刊登到 Shopify";let asked=false,ordinaryWrites=0;
  let archived=false,receipt=false,wrongReceipt=false,image=true,selected=false,bound=false,submitted=false,version=1,permission=true,readable=false,work="clear",full=false;
  const writes:{path:string;body:Record<string,unknown>}[]=[];
  const selection=()=>selected?{selected:true,itemId:product,storeId:shop,itemVersion:version,mainImageApproved:image,mainImageState:image?"approved":"missing",childMessageIds:submitted?[child]:[]}:{selected:false};
  const record=()=>({bound:true,...(receipt?{sourceId:id(8),draft:{sourceId:id(8),storeId:shop,recordId:id(8),receiptId:id(3),observedAt:at,shopify:{id:"gid://shopify/Product/123",status:"DRAFT"},shopifyStatus:{id:"gid://shopify/Product/123",status:"DRAFT"}}}:{}),itemId:product,storeId:shop,storeName:"合成测试店",selectedProduct:{itemId:product,productKey:"TRAY",boundVersion:String(version),currentVersion:String(version),title:"Fixture tray"}});
  await page.route("**/*",route=>{
    const req=route.request(),url=new URL(req.url()),p=url.pathname;
    if(url.origin!==origin)return route.abort();
    if(!p.startsWith("/api/"))return route.continue();
    const json=(d:unknown,status=200)=>route.fulfill({status,json:d});
    if(req.method()!=="GET"){
      const body=req.postDataJSON();
      if(p===path+"/messages"&&body.plainReply){expect(asked).toBe(false);expect(body).toEqual({content:requestText,plainReply:"chat-plain-reply-v2"});asked=true;ordinaryWrites++;return json({state:"COMPLETE",sourceSequence:2,plainReply:"chat-plain-reply-v2",userMessageId:root,assistantMessageId:id(9)});}
      writes.push({path:p,body});
      if(p===goal&&!selected){expect(body).toEqual({itemId:product,storeId:shop});selected=true;return width===390?json({code:"OUTCOME_UNKNOWN"},503):json(selection());}
      if(p===path+"/messages"&&!submitted){expect(body).toMatchObject({completeMissing:true,listingGoalMessageId:root,taskSelection:{subject:{kind:"own_product",id:product,catalogVersion:"1"},parameters:{targetLanguage:"en-US",description:true}}});
        submitted=true;work="outstanding";return json({state:"COMPLETE",userMessageId:child,sourceSequence:4});}
      if(p===listing&&!bound){expect(body).toEqual({itemId:product,storeId:shop,goalItemVersion:2});bound=true;return json(record());}
      return json({code:"UNEXPECTED_WRITE"},409);
    }
    if(p===goal)return readable?json(selection()):json({code:"FORBIDDEN"},403);
    if(p===listing)return json(bound?{...record(),...(wrongReceipt?{storeId:id(8)}:{})}:{bound:false});
    if(p==="/api/workbench/context")return json({user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",selectionRequired:false,aiWorkbenchAvailable:true,
      aiWorkbenchExecutionKind:"product.content.localize",aiWorkbenchExecutionReadiness:"AVAILABLE",aiWorkbenchPlanningReadiness:"AVAILABLE",organizations:[{id:"org",name:"合成企业",roles:["listingkit_admin"],permissions:["workbench.chat.read","workbench.chat.use","workbench.collection.read","workbench.collection.manage","workbench.supply.read","workbench.supply.manage","workbench.listing.submit"],capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}]});
    const user=(ID:string,Sequence:number,Content:string)=>({ID,Sequence,Content,Author:"USER",ConversationID:conv,CreatedAt:at});
    if(p===path)return json({conversation:{ID:conv,Scope:{OrganizationID:"org",ActorID:"user"},Title:"资料准备",Favorite:false,Archived:archived,MetadataRevision:1,NextSequence:submitted?5:asked?4:2,CreatedAt:at,UpdatedAt:at,businessScope:{version:"workbench-scope-v1",kind:"general"}},
      messages:[{...user(other,1,"这条也是 Shopify，但没有结构化意图"),listingManualAllowed:true},...(asked?[{...user(root,2,requestText),listingSuggested:true,...(bound?{listingBound:true}:{listingManualAllowed:true}),...(selected?{listingGoalSelected:true}:{})},
        {...user(id(9),3,"请在原目标中选择商品和店铺。"),Author:"ASSISTANT",ordinaryReply:true}]:[]),...(submitted?[user(child,4,"补英文描述")]:[])],before:"",proposals:[],plainReplyAvailable:true,...(!archived?{listingGoalAvailable:true}:{}),messageListingAvailable:true,nativeDescriptionAvailable:true,nativeSellingPointsAvailable:true});
    if(p==="/api/workbench/stores")return json({items:permission?[{id:shop,name:"合成测试店",platform:"shopify",region:"US",externalStoreId:"",recordStatus:"active",serviceStatus:"pending_activation",serviceStartedAt:null,serviceExpiresAt:null,connectionStatus:"connected",version:1,createdAt:at,updatedAt:at}]:[],pagination:{page:1,pageSize:100,total:permission?1:0}});
    if(p==="/api/workbench/collections/batches")return json({items:[{id:batch,name:"商品测试",kind:"own",revision:1,count:1,supplyTransferSupported:true,createdAt:at}],total:1});
    if(p==="/api/workbench/collections/batches/"+batch+"/items")return json({items:[{id:product,batchId:batch,revision:1,createdAt:at,title:"Fixture tray",source:{productKey:"TRAY",publicationId:"pub",version:"1",kind:"own"}}],total:1});
    if(p==="/api/workbench/chat/subjects/own_product/"+product)return json({subject:{kind:"own_product",id:product,publicationId:"pub-"+version,catalogVersion:String(version)},productKey:"TRAY",gapWorkState:work,contentFacts:{titlePresent:true,descriptionPresent:full,sellingPointCount:0}});
    return json({code:"NOT_FOUND"},404);
  });
  await page.goto("/workbench/ai/chat/"+conv);
  const panel=page.locator('[data-chat-message-id="'+root+'"]').getByRole("region",{name:"Shopify 草稿计划"});
  const otherRow=page.locator('[data-chat-message-id="'+other+'"]');
  await expect(otherRow.getByRole("region",{name:"Shopify 草稿计划"})).toHaveCount(0);
  await expect(otherRow.getByRole("button",{name:"消息操作"})).toBeVisible();
  await expect(panel).toHaveCount(0);expect(ordinaryWrites).toBe(0);
  await page.getByRole("textbox",{name:"需求",exact:true}).fill(requestText);await page.getByRole("button",{name:"发送消息",exact:true}).click();

  const manual=panel.getByRole("button",{name:"直接核对刊登",exact:true});
  await expect(panel.getByText(/无法核实这条消息的原计划/)).toBeVisible();await expect(manual).toHaveCount(0);
  readable=true;await panel.getByRole("button",{name:"重新核对原计划"}).click();
  await manual.click();const original=page.getByRole("region",{name:"核对商品刊登"});
  await expect(original.getByLabel("目标店铺")).toBeVisible();await expect(original.getByLabel("我的数据批次")).toBeVisible();
  expect(writes).toHaveLength(0);await original.getByRole("button",{name:"收起刊登"}).click();
  await panel.getByRole("button",{name:"选择商品和店铺"}).click();expect(ordinaryWrites).toBe(1);
  await panel.getByLabel("我的数据批次").selectOption(batch);
  await panel.getByRole("button",{name:"Fixture tray"}).click();
  await panel.getByLabel("目标店铺").selectOption(shop);
  expect(writes).toHaveLength(0);
  await panel.getByRole("button",{name:"用这件商品和店铺开始"}).click();
  if(width===390){await expect(panel.getByText(/未确认这次选择/)).toBeVisible();await expect(manual).toHaveCount(0);await panel.getByRole("button",{name:"重新核对原计划"}).click();}
  await expect(panel.getByText("标题：保留已有内容")).toBeVisible();await expect(manual).toHaveCount(0);
  await expect(panel.getByText("描述未填写，可补齐，也可先核对草稿。")).toBeVisible();
  await page.reload();await expect(panel.getByText("描述未填写，可补齐，也可先核对草稿。")).toBeVisible();
  await expect(panel.getByLabel("目标店铺")).toHaveCount(0);await expect(manual).toHaveCount(0);
  await expect(panel.getByRole("button",{name:"暂不补描述，核对 Shopify 草稿"})).toBeEnabled();
  await panel.getByRole("button",{name:"补英文卖点"}).click();
  await expect(page.getByRole("textbox",{name:"卖点条数（必填）"})).toHaveValue("");await expect(page.getByRole("button",{name:"发送消息",exact:true})).toBeDisabled();
  await page.getByRole("button",{name:"取消补齐"}).click();expect(writes).toHaveLength(1);
  await panel.getByRole("button",{name:"补英文描述"}).click();expect(writes).toHaveLength(1);
  await page.getByRole("button",{name:"发送消息",exact:true}).click();
  await expect.poll(()=>writes.length).toBe(2);
  await page.reload();await expect(panel.getByText(/已有待处理的方案/)).toBeVisible();
  await expect(panel.getByRole("button",{name:"查看第 4 条消息的任务"})).toBeVisible();
  await expect(panel.getByRole("button",{name:"核对 Shopify 草稿"})).toHaveCount(0);
  // Synthetic approval/version change in the adapter, not a claim to have contacted a model or Shopify.
  full=true;version=2;work="clear";permission=false;await page.reload();
  await expect(panel.getByText(/无法核实商品当前版本或店铺授权/)).toBeVisible();
  readable=false;await page.reload();await expect(panel.getByText(/无法核实这条消息的原计划/)).toBeVisible();
  expect(writes).toHaveLength(2);
  readable=true;permission=true;image=false;await page.reload();await expect(panel.getByText(/尚无已核准主图/)).toBeVisible();await expect(panel.getByRole("button",{name:"核对 Shopify 草稿"})).toHaveCount(0);
  image=true;archived=true;await page.reload();await expect(panel.getByText(/会话已归档，只能查看原计划/)).toBeVisible();
  await expect(panel.getByRole("button",{name:"核对 Shopify 草稿"})).toHaveCount(0);await expect(manual).toHaveCount(0);
  await expect(panel.getByRole("button",{name:"补英文卖点"})).toHaveCount(0);expect(writes).toHaveLength(2);
  archived=false;await page.reload();
  await expect(panel.getByText(/文案已齐，无需生成/)).toBeVisible();expect(writes).toHaveLength(2);
  await panel.getByRole("button",{name:"核对 Shopify 草稿"}).click();
  const result=page.getByRole("region",{name:"核对商品刊登"});
  await expect(result.getByText(/本次目标只创建 Shopify 草稿/)).toBeVisible();
  expect(writes.map(w=>w.path)).toEqual([goal,path+"/messages",listing]);
  expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
  await page.reload();await page.getByRole("button",{name:"查看刊登",exact:true}).click();
  await expect(result.getByText(/本次目标只创建 Shopify 草稿/)).toBeVisible();expect(writes).toHaveLength(3);
  archived=true;receipt=true;await page.reload();await page.getByRole("button",{name:"查看刊登",exact:true}).click();
  await expect(result.getByText("已创建 Shopify 草稿",{exact:true})).toBeVisible();await expect(result.getByRole("button",{name:"使用这件商品"})).toHaveCount(0);
  await expect(result.getByRole("button",{name:/确认创建|确认发布/})).toHaveCount(0);expect(writes).toHaveLength(3);
  wrongReceipt=true;await page.reload();await page.getByRole("button",{name:"查看刊登",exact:true}).click();
  await expect(result.getByText(/暂时无法读取这条消息的刊登资料/)).toBeVisible();await expect(result.getByRole("button",{name:"使用这件商品"})).toHaveCount(0);expect(writes).toHaveLength(3);
});
