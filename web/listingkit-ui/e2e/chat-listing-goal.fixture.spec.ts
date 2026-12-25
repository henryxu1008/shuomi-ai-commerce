import {createHash} from "node:crypto";
import {encode} from "@auth/core/jwt";
import {expect,test} from "@playwright/test";
import {goalImageView,goalOriginalView} from "../src/lib/contracts/listing-goal-image";
import managedOriginalsBody from "./fixtures/listing-goal-managed-originals.json";
import managedChooseBody from "./fixtures/listing-goal-managed-choose.json";
const secret="codex-chat-compose-synthetic-ui-only";
test.skip(process.env.CHAT_COMPOSE_UI_FIXTURE!=="1"||process.env.AUTH_SECRET!==secret,"requires isolated synthetic UI");
for(const routeKind of ["edit","direct"] as const)for(const width of [1440,390])test("original Shopify goal "+routeKind+" chooses once, restores the exact child and binds current draft at "+width+"px",async({page,context,baseURL})=>{
  const origin=baseURL!,at="2026-12-23T09:00:00Z",id=(n:number)=>"550e8400-e29b-41d4-a716-44665544000"+n;
  // Raw choose body captured through the Go handler, PostgreSQL and ManagedOriginals;
  // consume the exact option, source identity, private URL and label without filling in defaults.
  const captured=goalImageView.parse(managedChooseBody);
  expect(captured).toEqual(managedChooseBody);
  if(captured.state!=="choose")throw Error("Managed upload fixture did not return choose");
  const direct=goalOriginalView.parse(managedOriginalsBody);
  expect(direct).toEqual(managedOriginalsBody);
  if(direct.state!=="originals")throw Error("Managed direct-original fixture has no source selection");
  const candidates=routeKind==="direct"?direct.originals:captured.originals;
  const source=candidates.find(o=>o.url.startsWith("/api/workbench/collections/items/"));
  const actualVersion=routeKind==="direct"?direct.itemVersion:captured.itemVersion;
  const option=captured.options[0];
  if(!source||!option)throw Error("The captured upload or authorized edit option is missing");
  expect(source.label).toMatch(/^商品原图 [1-9]\d*$/);
  const privateOriginal=new URL(source.url,origin);
  const product=privateOriginal.pathname.split("/")[5];
  expect(privateOriginal.pathname).toBe(`/api/workbench/collections/items/${product}/images/originals/${source.id}`);
  expect(privateOriginal.searchParams.get("effectiveCatalogVersion")).toBe(String(actualVersion));
  const conv=id(1),root=id(2),other=id(3),child=id(4),shop=id(5),batch=id(7);
  const path="/api/workbench/chat/conversations/"+conv,goal=path+"/listing/goals/"+root+"/selection",listing=path+"/listing/messages/"+root;
  const name="shuomi."+createHash("sha256").update(JSON.stringify([origin,"https://chat-compose.invalid","chat-compose-fixture"])).digest("hex").slice(0,32)+".session-token";
  await context.addCookies([{name,value:await encode({secret,salt:name,maxAge:600,token:{accessToken:"fixture",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,identity:{tenantId:"org",userId:"user",userType:"zitadel",roles:[]}}}),url:origin,httpOnly:true,sameSite:"Lax"}]);
  await page.setViewportSize({width,height:900});
  const requestText="把这款商品准备好并刊登到 Shopify";let asked=false,ordinaryWrites=0;
  let archived=false,receipt=false,wrongReceipt=false,image=routeKind==="edit",selected=false,bound=false,submitted=false,version=routeKind==="direct"?actualVersion:1,permission=true,readable=false,work="clear",full=false;
  const writes:{path:string;body:Record<string,unknown>}[]=[];
  const selection=()=>selected?{selected:true,itemId:product,storeId:shop,itemVersion:version,mainImageApproved:image,mainImageState:image?"approved":"missing",childMessageIds:submitted?[child]:[]}:{selected:false};
  const record=()=>({bound:true,...(receipt?{sourceId:id(8),draft:{sourceId:id(8),storeId:shop,recordId:id(8),receiptId:id(3),observedAt:at,shopify:{id:"gid://shopify/Product/123",status:"DRAFT"},shopifyStatus:{id:"gid://shopify/Product/123",status:"DRAFT"}}}:{}),itemId:product,storeId:shop,storeName:"合成测试店",selectedProduct:{itemId:product,productKey:"TRAY",boundVersion:String(version),currentVersion:String(version),title:"Fixture tray"}});
  const imagePath=path+"/listing/goals/"+root+"/image/",hash="a".repeat(64),quoteDigest="b".repeat(64);
  let imageState:"choose"|"blocked"|"unknown"|"quote"|"processing"|"review"|"approved"="choose";
  let enterprisePrice=false,originalsAllowed=true,modelsAllowed=routeKind==="edit",previewLoads=true,imageReads=0,previewRevision=1;
  let assetCount=39;const capacityReason="已有 40 张已采用的图片，没有主图空位。";
  let managedReads=0,staleSubject=false,editStarted=false,directKey="",refusedKey="",directKnown=false;
  const nextDigest=direct.originals[0]?.selectionDigest===quoteDigest?hash:quoteDigest;
  const imageWrites:string[]=[];
  const quoteIdentity={runId:id(8),planRevision:1,planDigest:hash,quoteDigest};
  const reviewIdentity={runId:id(8),planRevision:1,resultDigest:hash,assetId:"verified-output",slotId:"identity-1",attempt:1,
    actionId:id(0),expectedHead:{action_id:"",payload_hash:""},selectionDigest:quoteDigest};
  const imageView=()=>imageState==="choose"?originalsAllowed&&modelsAllowed?managedChooseBody:
    {...captured,originals:originalsAllowed?captured.originals:[],options:modelsAllowed?captured.options:[]}:
    ({state:imageState,itemVersion:version,
    ...(imageState==="blocked"?{reason:"没有授权的参考图编辑配置。"}:{}),
    ...(imageState==="quote"?{quote:{...quoteIdentity,maxPoints:enterprisePrice?0:1250000,images:1,unit:enterprisePrice?"provider-image-count-v1":"ai-micropoint-v1",providerLabel:option.label}}:{}),
    ...(imageState==="review"?{review:{...reviewIdentity,attempt:previewRevision,resultDigest:previewRevision===1?hash:quoteDigest,itemVersion:version,url:origin+"/ui-fixture/result.png?rev="+previewRevision}}:{})});
  await context.route("**/*",route=>{
    const req=route.request(),url=new URL(req.url()),p=url.pathname;
    if(url.origin!==origin)return route.abort();
    if(p===privateOriginal.pathname||p.startsWith("/ui-fixture/")){
      if(p===privateOriginal.pathname){expect(req.method()).toBe("GET");expect(url.href).toBe(privateOriginal.href);
        expect(req.headers()["x-expected-user-id"]).toBe("user");expect(req.headers()["x-expected-organization-id"]).toBe("org");managedReads++;}
      if(p.endsWith("result.png")&&!previewLoads)return route.fulfill({status:404});
      return route.fulfill({contentType:"image/png",body:Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/l2UAAAAASUVORK5CYII=","base64")});
    }
    if(!p.startsWith("/api/"))return route.continue();
    const json=(d:unknown,status=200)=>route.fulfill({status,json:d});
    if(req.method()!=="GET"){
      const body=req.postDataJSON();
      if(p===path+"/messages"&&body.plainReply){expect(asked).toBe(false);expect(body).toEqual({content:requestText,plainReply:"chat-plain-reply-v2"});asked=true;ordinaryWrites++;return json({state:"COMPLETE",sourceSequence:2,plainReply:"chat-plain-reply-v2",userMessageId:root,assistantMessageId:id(9)});}
      if(p.startsWith(imagePath)){
        const action=p.slice(imagePath.length);expect(req.headers()["idempotency-key"]).toMatch(/^[a-f0-9-]{36}$/);
        imageWrites.push(action);
        if(action==="adopt-original"&&routeKind==="direct"&&!directKey){
          const key=req.headers()["idempotency-key"]!;
          expect(body).toEqual({itemVersion:actualVersion,originalId:source.id,expectedSelectionDigest:refusedKey?nextDigest:direct.originals.find(o=>o.id===source.id)?.selectionDigest});
          // The inventory changes AFTER the preflight GET but BEFORE admission. No action exists.
          if(!refusedKey){expect(assetCount).toBe(39);assetCount=40;refusedKey=key;return json({code:"ORIGINAL_SELECTION_STALE",commandAccepted:false,requestKey:key},409);}
          expect(assetCount).toBe(39);expect(key).not.toBe(refusedKey);directKey=key;
          if(width===390)return json({code:"OUTCOME_UNKNOWN"},503);
          image=true;directKnown=true;return json({state:"approved",itemVersion:version,requestKey:directKey});
        }
        if(action==="prepare"&&imageState==="choose"){
          editStarted=true;
          expect(body).toEqual({itemVersion:captured.itemVersion,originalId:source.id,optionId:option.id});imageState="quote";
          return width===390?json({code:"OUTCOME_UNKNOWN"},503):json(imageView());
        }
        if(action==="confirm"&&imageState==="quote"&&!enterprisePrice){
          expect(body).toEqual({itemVersion:captured.itemVersion,...quoteIdentity});imageState=width===390?"unknown":"processing";return width===390?json({code:"OUTCOME_UNKNOWN"},503):json(imageView());
        }
        if(action==="approve"&&imageState==="review"){
          expect(body).toEqual({itemVersion:captured.itemVersion,...reviewIdentity,attempt:previewRevision,resultDigest:previewRevision===1?hash:quoteDigest});expect(req.headers()["idempotency-key"]).toBe(reviewIdentity.actionId);
          imageState="approved";image=true;return json(imageView());
        }
        return json({code:"UNEXPECTED_WRITE"},409);
      }
      writes.push({path:p,body});
      if(p===goal&&!selected){expect(body).toEqual({itemId:product,storeId:shop});selected=true;return width===390?json({code:"OUTCOME_UNKNOWN"},503):json(selection());}
      if(p===path+"/messages"&&!submitted){expect(body).toMatchObject({completeMissing:true,listingGoalMessageId:root,taskSelection:{subject:{kind:"own_product",id:product,catalogVersion:"1"},parameters:{targetLanguage:"en-US",description:true}}});
        submitted=true;work="outstanding";return json({state:"COMPLETE",userMessageId:child,sourceSequence:4});}
      if(p===listing&&!bound){expect(body).toEqual({itemId:product,storeId:shop,goalItemVersion:actualVersion});bound=true;return json(record());}
      return json({code:"UNEXPECTED_WRITE"},409);
    }
    if(p===imagePath+"originals"){
      if(directKey)return json({state:directKnown?"approved":"unknown",itemVersion:version,requestKey:directKey,...(!directKnown?{reason:"尚未确认"}:{})});
      if(assetCount===40)return json({state:"blocked",itemVersion:version,reason:capacityReason});
      if(editStarted)return json({state:"editing",itemVersion:version});
      if(!originalsAllowed)return json({state:"blocked",itemVersion:version,reason:"没有可用于这件商品的已授权原图。"});
      return json(routeKind==="direct"?(refusedKey?{...managedOriginalsBody,originals:direct.originals.map(o=>({...o,selectionDigest:nextDigest}))}:managedOriginalsBody):{state:"originals",itemVersion:version,originals:[{...source,selectionDigest:hash}]});
    }
    if(p===imagePath+"status"){imageReads++;return json(imageView());}
    if(p===goal)return readable?json(selection()):json({code:"FORBIDDEN"},403);
    if(p===listing)return json(bound?{...record(),...(wrongReceipt?{storeId:id(8)}:{})}:{bound:false});
    if(p==="/api/workbench/context")return json({user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",selectionRequired:false,aiWorkbenchAvailable:true,
      aiWorkbenchExecutionKind:"product.content.localize",aiWorkbenchExecutionReadiness:"AVAILABLE",aiWorkbenchPlanningReadiness:"AVAILABLE",organizations:[{id:"org",name:"合成企业",roles:["listingkit_admin"],permissions:["workbench.chat.read","workbench.chat.use","workbench.collection.read","workbench.collection.manage","workbench.supply.read","workbench.supply.manage","workbench.listing.submit","listingkit.image_agent.read","listingkit.image_agent.write"],capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}]});
    const user=(ID:string,Sequence:number,Content:string)=>({ID,Sequence,Content,Author:"USER",ConversationID:conv,CreatedAt:at});
    if(p===path)return json({conversation:{ID:conv,Scope:{OrganizationID:"org",ActorID:"user"},Title:"资料准备",Favorite:false,Archived:archived,MetadataRevision:1,NextSequence:submitted?5:asked?4:2,CreatedAt:at,UpdatedAt:at,businessScope:{version:"workbench-scope-v1",kind:"general"}},
      messages:[{...user(other,1,"这条也是 Shopify，但没有结构化意图"),listingManualAllowed:true},...(asked?[{...user(root,2,requestText),listingSuggested:true,...(bound?{listingBound:true}:{listingManualAllowed:true}),...(selected?{listingGoalSelected:true}:{})},
        {...user(id(9),3,"请在原目标中选择商品和店铺。"),Author:"ASSISTANT",ordinaryReply:true}]:[]),...(submitted?[user(child,4,"补英文描述")]:[])],before:"",proposals:[],plainReplyAvailable:true,...(!archived?{listingGoalAvailable:true}:{}),messageListingAvailable:true,nativeDescriptionAvailable:true,nativeSellingPointsAvailable:true});
    if(p==="/api/workbench/stores")return json({items:permission?[{id:shop,name:"合成测试店",platform:"shopify",region:"US",externalStoreId:"",recordStatus:"active",serviceStatus:"pending_activation",serviceStartedAt:null,serviceExpiresAt:null,connectionStatus:"connected",version:1,createdAt:at,updatedAt:at}]:[],pagination:{page:1,pageSize:100,total:permission?1:0}});
    if(p==="/api/workbench/collections/batches")return json({items:[{id:batch,name:"商品测试",kind:"own",revision:1,count:1,supplyTransferSupported:true,createdAt:at}],total:1});
    if(p==="/api/workbench/collections/batches/"+batch+"/items")return json({items:[{id:product,batchId:batch,revision:1,createdAt:at,title:"Fixture tray",source:{productKey:"TRAY",publicationId:"pub",version:"1",kind:"own"}}],total:1});
    if(p==="/api/workbench/chat/subjects/own_product/"+product)return json({subject:{kind:"own_product",id:product,publicationId:"pub-"+version,catalogVersion:String(staleSubject?version+1:version)},productKey:"TRAY",gapWorkState:work,contentFacts:{titlePresent:true,descriptionPresent:full,sellingPointCount:0}});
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
  if(routeKind==="direct"){
    await expect(panel.getByText(/尚无已核准主图/)).toBeVisible();
    const images=panel.getByRole("region",{name:"商品主图"}),check=images.getByRole("button",{name:"核对主图原记录"});
    const adopt=images.getByRole("button",{name:"用这张原图作主图",exact:true});await images.getByLabel("选择原图").selectOption(source.id);
    const preview=images.getByRole("img",{name:"原图："+source.label});
    await expect(preview).toBeVisible(); await expect.poll(()=>preview.evaluate(el=>(el as HTMLImageElement).naturalWidth)).toBeGreaterThan(0);
    expect(managedReads).toBeGreaterThan(0);await expect(adopt).toBeEnabled();expect(imageReads).toBe(0);await adopt.click();
    await expect(images.getByText(capacityReason)).toBeVisible();await expect(adopt).toHaveCount(0);
    await page.reload();await expect(images.getByText(capacityReason)).toBeVisible();
    await check.click();await expect(images.getByText(capacityReason)).toBeVisible();await expect(images.getByLabel("选择原图")).toHaveCount(0);
    expect(imageWrites).toEqual(["adopt-original"]);
    assetCount=39;await check.click();
    await expect(images.getByText(/上次采用未受理/)).toBeVisible();
    expect(imageWrites).toEqual(["adopt-original"]);await expect(images.getByLabel("选择原图")).toHaveValue("");await expect(adopt).toBeDisabled();
    await images.getByLabel("选择原图").selectOption(source.id);
    await expect.poll(()=>preview.evaluate(el=>(el as HTMLImageElement).naturalWidth)).toBeGreaterThan(0);
    await expect(adopt).toBeEnabled();await adopt.click();
    if(width===390){
      await expect(images.getByText(/尚未确认这次采用的结果/)).toBeVisible();
      await page.reload();await expect(images.getByText(/不会重复提交/)).toBeVisible();await expect(adopt).toHaveCount(0);
      directKnown=true;image=true;await check.click();
    }
    await expect(panel.getByText("主图：当前版本已核准")).toBeVisible();
    expect(imageWrites).toEqual(["adopt-original","adopt-original"]);expect(imageReads).toBe(0);
    const draft=panel.getByRole("button",{name:"暂不补描述，核对 Shopify 草稿"});
    await expect(draft).toBeEnabled();await draft.click();
    const boundPanel=page.getByRole("region",{name:"核对商品刊登"});
    await expect(boundPanel.getByText(/本次目标只创建 Shopify 草稿/)).toBeVisible();
    expect(writes.map(w=>w.path)).toEqual([goal,listing]);
    // The real draft creation/receipt is covered by the separate HTTP+PG flow.
    receipt=true;await page.reload();await page.getByRole("button",{name:"查看刊登",exact:true}).click();
    await expect(boundPanel.getByText("已创建 Shopify 草稿",{exact:true})).toBeVisible();
    expect(writes.map(w=>w.path)).toEqual([goal,listing]);expect(imageWrites).toEqual(["adopt-original","adopt-original"]);expect(imageReads).toBe(0);
    expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);return;
  }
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
  full=true;version=captured.itemVersion;work="clear";permission=false;await page.reload();
  await expect(panel.getByText(/无法核实商品当前版本或店铺授权/)).toBeVisible();
  readable=false;await page.reload();await expect(panel.getByText(/无法核实这条消息的原计划/)).toBeVisible();
  expect(writes).toHaveLength(2);
  readable=true;permission=true;image=false;staleSubject=true;await page.reload();
  await expect(panel.getByText(/无法核实商品当前版本或店铺授权/)).toBeVisible();expect(imageReads).toBe(0);
  staleSubject=false;await page.reload();await expect(panel.getByText(/尚无已核准主图/)).toBeVisible();await expect(panel.getByRole("button",{name:"核对 Shopify 草稿"})).toHaveCount(0);
  const images=panel.getByRole("region",{name:"商品主图"}),check=images.getByRole("button",{name:"核对主图原记录"});
  const prepare=images.getByRole("button",{name:"核对主图处理"}),confirm=images.getByRole("button",{name:"处理主图"}),approve=images.getByRole("button",{name:"采用为商品主图"});
  await expect(images.getByRole("button",{name:/原图作主图/})).toBeDisabled();expect(imageWrites).toEqual([]);expect(imageReads).toBe(0);
  originalsAllowed=false;await check.click();await expect(images.getByText("没有可用于这件商品的已授权原图。")).toBeVisible();
  originalsAllowed=true;modelsAllowed=false;await check.click();
  await images.getByRole("button",{name:"需要修图"}).click();
  await expect(images.getByText(/没有可用的参考图编辑模型/)).toBeVisible();
  await images.getByRole("button",{name:"返回原图选择"}).click();await expect(images.getByRole("button",{name:/原图作主图/})).toBeDisabled();
  await images.getByRole("button",{name:"需要修图"}).click();await expect(images.getByText(/没有可用的参考图编辑模型/)).toBeVisible();
  modelsAllowed=true;imageState="blocked";await check.click();await expect(images.getByText("没有授权的参考图编辑配置。")).toBeVisible();await expect(prepare).toHaveCount(0);
  editStarted=true;imageState="unknown";await page.reload();await expect(images.getByText(/只核对原记录，不会重新生成/)).toBeVisible();expect(imageWrites).toEqual([]);
  imageState="choose";await check.click();await images.getByLabel("选择原图").selectOption({label:source.label});
  await expect(images.getByLabel("选择原图")).toHaveValue(source.id);
  await images.getByLabel("参考图编辑模型").selectOption({label:option.label});
  await expect(images.getByLabel("参考图编辑模型")).toHaveValue(option.id);
  const originalPreview=images.getByRole("img",{name:"原图："+source.label});
  await expect(originalPreview).toBeVisible();
  await expect.poll(()=>originalPreview.evaluate(img=>(img as HTMLImageElement).naturalWidth)).toBeGreaterThan(0);
  expect(managedReads).toBeGreaterThan(0);
  await prepare.click();if(width===390)await expect(images.getByText(/暂时无法确认结果/)).toBeVisible();
  await page.reload();await expect(images.getByText(/编辑 1 张主图/)).toBeVisible();
  await expect(confirm).toBeEnabled();await expect(images.getByText(/最多扣|按实际用量结算|确认费用/)).toHaveCount(0);expect(imageWrites).toEqual(["prepare"]);
  enterprisePrice=true;await check.click();await expect(images.getByText(/1 张不是金额上限/)).toBeVisible();await expect(confirm).toHaveCount(0);
  enterprisePrice=false;await check.click();await expect(confirm).toBeEnabled();
  const tab=await context.newPage();await tab.goto("/workbench/ai/chat/"+conv);
  const peer=tab.getByRole("region",{name:"商品主图"});await expect(peer.getByRole("button",{name:"处理主图"})).toBeEnabled();
  await confirm.click();
  if(width===390){
    await expect(images.getByText(/暂时无法确认结果/)).toBeVisible();await expect(confirm).toBeDisabled();
    await check.click();await expect(images.getByText(/只核对原记录，不会重新生成/)).toBeVisible();
    await expect(confirm).toHaveCount(0);expect(imageWrites).toEqual(["prepare","confirm"]);
    imageState="processing";await check.click();
  }
  await expect(images.getByText(/正在处理这张主图/)).toBeVisible();
  await peer.getByRole("button",{name:"处理主图"}).click();await expect(peer.getByText(/正在处理这张主图/)).toBeVisible();await tab.close();
  await page.reload();await expect(images.getByText(/正在处理这张主图/)).toBeVisible();expect(imageWrites).toEqual(["prepare","confirm"]);
  imageState="review";previewLoads=false;await check.click();await expect(images.getByText(/无法预览图片/)).toBeVisible();await expect(approve).toBeDisabled();
  previewLoads=true;await page.reload();await expect(images.getByRole("img",{name:"待审核的商品主图"})).toBeVisible();await expect(approve).toBeEnabled();
  previewRevision++;previewLoads=false;await check.click();await expect(images.getByText(/无法预览图片/)).toBeVisible();await expect(approve).toBeDisabled();
  previewLoads=true;await page.reload();await expect(approve).toBeEnabled();
  await images.getByRole("button",{name:"暂不采用"}).click();await expect(images.getByText(/尚未采用/)).toBeVisible();await expect(approve).toHaveCount(0);
  expect(imageWrites).toEqual(["prepare","confirm"]);await images.getByRole("button",{name:"继续审核这张图"}).click();
  await approve.click();await expect(panel.getByText("主图：当前版本已核准")).toBeVisible();
  await expect(panel.getByRole("button",{name:"核对 Shopify 草稿"})).toBeEnabled();expect(imageWrites).toEqual(["prepare","confirm","approve"]);
  const readsAfterAdoption=imageReads;await page.reload();await expect(panel.getByText("主图：当前版本已核准")).toBeVisible();expect(imageReads).toBe(readsAfterAdoption);
  archived=true;await page.reload();await expect(panel.getByText(/会话已归档，只能查看原计划/)).toBeVisible();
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
  expect(imageWrites).toEqual(["prepare","confirm","approve"]);
  wrongReceipt=true;await page.reload();await page.getByRole("button",{name:"查看刊登",exact:true}).click();
  await expect(result.getByText(/暂时无法读取这条消息的刊登资料/)).toBeVisible();await expect(result.getByRole("button",{name:"使用这件商品"})).toHaveCount(0);expect(writes).toHaveLength(3);
});
