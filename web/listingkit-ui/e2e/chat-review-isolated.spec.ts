import { createHash } from "node:crypto";
import { encode } from "@auth/core/jwt";
import { expect, test, type BrowserContext } from "@playwright/test";
import { contentProposalFixture } from "../src/test/product-content-review-fixture";

const secret = "codex-chat-compose-synthetic-ui-only";
test.skip(process.env.CHAT_COMPOSE_UI_FIXTURE !== "1" || process.env.AUTH_SECRET !== secret, "requires the isolated synthetic UI fixture");

async function signIn(context:BrowserContext,origin:string) {
    const namespace = createHash("sha256").update(JSON.stringify([origin, "https://chat-compose.invalid", "chat-compose-fixture"])).digest("hex").slice(0,32);
    const name = `shuomi.${namespace}.session-token`;
    const token = await encode({secret, salt:name, maxAge:600, token:{accessToken:"synthetic-chat-review", expiresAt:Math.floor(Date.now()/1000)+600,
      identityVersion:3, identity:{tenantId:"org", userId:"user", userType:"zitadel", roles:[]}}});
    await context.addCookies([{name,value:token,url:origin,httpOnly:true,sameSite:"Lax"}]);
}

for (const [width, revoke] of [[1440,false],[390,false],[390,true]] as const) {
  test(`reads and explicitly applies the original product Review from Chat at ${width}px${revoke ? " with revocation" : ""}`, async ({page, context, baseURL}, testInfo) => {
    test.setTimeout(120_000);
    const origin = baseURL!, date = "2026-12-10T00:00:00Z";
    const id = (digit: string) => `${digit.repeat(8)}-${digit.repeat(4)}-4${digit.repeat(3)}-8${digit.repeat(3)}-${digit.repeat(12)}`;
    const conversation = id("1"), taskId = id("2"), userMessage = id("3"), planId = id("6"), runId = id("7");
    const itemId = id("8"), storeId = id("9"), adoptedVersion = "9007199254740994";
    const fixture = contentProposalFixture(), reviewId = fixture.proposal_id;
    const otherTaskId = id("a"), otherPlanId = id("b"), otherRunId = id("c"), otherReviewId = id("d");
    const otherSelection = {targetLanguage:"en-US",title:true};
    const otherTitle="Only the other reply";
    const selection = !revoke ? {targetLanguage:"en-US", title:true} : {targetLanguage:"en-US", sellingPoints:true};
    const before = !revoke ? fixture.content.before.slice(0, 1) : [{field:"selling_points", value:JSON.stringify(["Original fact"])}];
    const after = !revoke ? fixture.content.after.slice(0, 1) : [{field:"selling_points", value:JSON.stringify(["First supported fact", "Second supported fact"])}];
    await signIn(context,origin);
    await page.setViewportSize({width,height:900});
    const writes: {action: string; key: string|undefined; revision: string}[] = [];
    const otherPosts: string[] = [];
    let applied = false, accepted = false, revokeNextApply: boolean = revoke;
    const reads: string[] = [];
    const bindings: unknown[] = [];
    const bindInDialog = width === 390 && !revoke;
    let bound = !bindInDialog;
    const review = () => ({...fixture, owner:"user", state:applied ? "applied" : accepted ? "accepted" : "pending",
      revision:applied ? "3" : accepted ? "2" : "1", content:{selection,before,after,decisions:[]},
      execution:{...fixture.execution, ContentSelection:selection, runId, scope:{OrganizationID:"org",ActorID:"user"},
        binding:{...fixture.execution.binding,ContextKind:"own_product",ContextID:itemId}},
      ...(applied && {apply_receipt:{proposal_id:reviewId,revision:"3",product_version:adoptedVersion,publication_id:"applied-publication",actor:"user",at:date}}),
    });
    await page.route("**/*", async route => {
      const request = route.request(), url = new URL(request.url());
      if (url.origin !== origin) return route.abort();
      if (!url.pathname.startsWith("/api/")) return route.continue();
      const json = (body: unknown, status = 200) => route.fulfill({json:body,status});
      if (url.pathname === "/api/workbench/context") return json({
        user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",selectionRequired:false,
        aiWorkbenchAvailable:true, aiWorkbenchPlanningReadiness:"AVAILABLE",
        organizations:[{id:"org",name:"Fixture",roles:["listingkit_admin"],permissions:["workbench.chat.read","workbench.chat.use","workbench.task.read","listingkit.admin.write","workbench.supply.read",...(bindInDialog?["workbench.supply.manage"]:[])],
          capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}],
      });
      if (url.pathname === `/api/workbench/chat/conversations/${conversation}`) return json({
        conversation:{ID:conversation,Scope:{OrganizationID:"org",ActorID:"user"},Title:"Original product",Favorite:false,Archived:false,
          MetadataRevision:1,NextSequence:5,CreatedAt:date,UpdatedAt:date,businessScope:{version:"workbench-scope-v1",kind:"general"}},
        messages:[
          {ID:userMessage,ConversationID:conversation,Sequence:1,Author:"USER",Content:"Original content request",CreatedAt:date,
            ...(!revoke && {listingBound:bound,listingTitle:{itemId,taskId,proposalId:planId}})},
          {ID:id("4"),ConversationID:conversation,Sequence:2,Author:"ASSISTANT",Content:"## The same reply",CreatedAt:date},
          {ID:id("5"),ConversationID:conversation,Sequence:3,Author:"ASSISTANT",Content:"## The same reply",CreatedAt:date},
          {ID:id("e"),ConversationID:conversation,Sequence:4,Author:"ASSISTANT",Content:"## The same reply",CreatedAt:date},
        ],
        proposals:[{id:planId,digest:"a".repeat(64),sourceSequence:1,kind:"product.content.localize",goalSummary:"Original content plan",
          confirmedTaskId:taskId,humanReviewRequired:true,detailsAvailable:!applied,titleProfileReady:true,executionAuthorized:true}],before:"",
        messageListingAvailable:true,
        contentReviewLinks:[
          {assistantMessageId:id("4"),proposalId:planId,taskId,reviewId},
          {assistantMessageId:id("5"),proposalId:otherPlanId,taskId:otherTaskId,reviewId:otherReviewId},
        ],
      });
      if (url.pathname === "/api/workbench/stores" && request.method() === "GET") return json({
        items:[{id:storeId,name:"Shopify fixture",platform:"shopify",region:"US",externalStoreId:"",recordStatus:"active",
          serviceStatus:"pending_activation",serviceStartedAt:null,serviceExpiresAt:null,connectionStatus:"connected",version:1,createdAt:date,updatedAt:date}],
        pagination:{page:1,pageSize:100,total:1},
      });
      if (url.pathname === `/api/workbench/chat/conversations/${conversation}/listing/messages/${userMessage}`) {
        if (request.method() === "GET") reads.push(userMessage);
        else if (request.method() === "POST") {bindings.push(request.postDataJSON());bound=true;}
        else return route.abort();
        if (!bound) return json({bound:false});
        return json({bound:true,itemId,storeId,storeName:"Shopify fixture",
          selectedProduct:{itemId,productKey:fixture.input.product_key,boundVersion:adoptedVersion,currentVersion:adoptedVersion,title:"Suggested title"}});
      }
      const originalTask = {
        id:taskId,conversationId:conversation,proposalId:planId,kind:"product.content.localize",agentRunId:runId,
        chatOrigin:{messageId:userMessage,before:2},reviewId,reviewState:review().state,title:"Content task",goalSummary:"Confirmed plan",createdAt:date,
        projectionAvailable:true,state:applied ? "COMPLETED" : "WAITING_CONFIRMATION",canStart:false,canReconcile:false,
        canResume:false,canReview:false,productDetailsAvailable:!applied,
      };
      if (url.pathname === `/api/workbench/tasks/${taskId}`) return json({task:originalTask});
      if (url.pathname === `/api/workbench/tasks/${otherTaskId}`) return json({task:{...originalTask,
        id:otherTaskId,proposalId:otherPlanId,agentRunId:otherRunId,reviewId:otherReviewId,reviewState:"pending"}});
      if (url.pathname === `/api/product/text-proposals/${otherReviewId}`) return json({
        ...fixture,proposal_id:otherReviewId,owner:"user",
        content:{selection:otherSelection,before:fixture.content.before.slice(0,1),after:[{field:"title",value:otherTitle}],decisions:[]},
        execution:{...fixture.execution,ContentSelection:otherSelection,runId:otherRunId,scope:{OrganizationID:"org",ActorID:"user"}},
      });
      const reviewPath = `/api/product/text-proposals/${reviewId}`;
      if (url.pathname === reviewPath) return json(review());
      if (url.pathname === reviewPath + "/decisions") {
        writes.push({action:"accept",key:request.headers()["idempotency-key"],revision:request.postDataJSON().expected_revision});
        accepted = true; return json(review());
      }
      if (url.pathname === reviewPath + "/apply") {
        writes.push({action:"apply",key:request.headers()["idempotency-key"],revision:request.postDataJSON().expected_revision});
        if (revokeNextApply) {
          revokeNextApply = false;
          return json({error:"permission_denied"},403);
        }
        applied = true; return json(review());
      }
      if (request.method() !== "GET") otherPosts.push(url.pathname);
      return json({});
    });

    await page.goto(`/workbench/ai/chat/${conversation}`);
    const source = page.getByText("Original content request").locator("..");
    const identicalReplies = page.getByRole("heading",{name:"The same reply"});
    const firstReply = identicalReplies.nth(0).locator("../..");
    const secondReply = identicalReplies.nth(1).locator("../..");
    const card = firstReply.getByRole("region",{name:"商品建议审核"});
    const other = secondReply.getByRole("region",{name:"商品建议审核"});
    await expect(identicalReplies).toHaveCount(3);
    await expect(source.getByRole("link",{name:"查看已确认任务"})).toBeVisible();
    await expect(source.getByRole("button",{name:"查看商品建议"})).toHaveCount(0);
    await expect(identicalReplies.nth(2).locator("../..").getByRole("button",{name:"查看商品建议"})).toHaveCount(0);
    await firstReply.getByRole("button",{name:"查看商品建议"}).click();
    const candidate = card.getByText(!revoke ? "Suggested title" : "Second supported fact",{exact:true});
    await expect(candidate).toBeVisible();
    await expect(page.getByRole("region",{name:"商品建议审核"})).toHaveCount(1);
    const messages = page.getByRole("region",{name:"会话消息",exact:true});
    const scrollsSeparately = await messages.evaluate(element => element.scrollHeight > element.clientHeight + 1);
    expect(scrollsSeparately).toBe(false);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
    expect(writes).toEqual([]);
    await candidate.scrollIntoViewIfNeeded();
    await expect(candidate).toBeInViewport();
    await page.screenshot({path:testInfo.outputPath("original-review.png")});

    await card.getByRole("button",{name:"接受提案"}).click();
    await card.getByRole("button",{name:"应用到标准商品"}).click();
    const continueListing = card.getByRole("button",{name:/查看原消息的刊登|继续核对刊登/});
    await expect(continueListing).toHaveCount(0);
    const dialog = page.getByRole("dialog",{name:"应用到标准商品"});
    await expect(dialog).toBeVisible();
    await dialog.getByRole("button",{name:"确认应用"}).click();
    if (revoke) {
      await expect(card.getByText("当前身份没有标题审核权限")).toBeVisible();
      await expect(card.getByRole("region",{name:"应用回执"})).toHaveCount(0);
      await expect(continueListing).toHaveCount(0);
      expect(applied).toBe(false);
    } else {
      await expect(card.getByText(adoptedVersion,{exact:true})).toBeVisible();
      await expect(card.getByRole("button",{name:"应用到标准商品"})).toHaveCount(0);
      expect(reads).toEqual([]);
      await expect(continueListing).toBeVisible();
      await card.getByRole("region",{name:"自有商品应用结果"}).screenshot({path:testInfo.outputPath("applied-title.png")});
      await continueListing.click();
      const original = page.getByRole("dialog",{name:"核对商品刊登"});
      if (bindInDialog) {
        await expect(original.getByText("Suggested title",{exact:true})).toBeVisible();
        const useTitle = original.getByRole("button",{name:"使用此消息已采用的标题"});
        await expect(useTitle).toBeDisabled();
        await original.getByLabel("目标店铺").selectOption(storeId);
        expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
        await original.screenshot({path:testInfo.outputPath("confirm-title-store.png")});
        expect(bindings).toEqual([]);
        await useTitle.click();
      }
      await original.getByText("商品资料记录").click();
      await expect(original.getByText(adoptedVersion,{exact:true})).toBeVisible();
      expect(reads).toEqual([userMessage]);
      await page.keyboard.press("Escape");
      await expect(original).toHaveCount(0);
      await expect(continueListing).toBeVisible();
    }
    await page.reload();
    await secondReply.getByRole("button",{name:"查看商品建议"}).click();
    await expect(other.getByText(otherTitle,{exact:true})).toBeVisible();
    await firstReply.getByRole("button",{name:"查看商品建议"}).click();
    await expect(candidate).toBeVisible();
    await expect(card.getByText(otherTitle,{exact:true})).toHaveCount(0);
    await expect(other.getByText(!revoke ? "Suggested title" : "Second supported fact",{exact:true})).toHaveCount(0);
    await expect(other.getByRole("button",{name:/刊登/})).toHaveCount(0);
    if (!revoke) {
      await expect(card.getByText(adoptedVersion,{exact:true})).toBeVisible();
      await expect(continueListing).toBeVisible();
      await source.getByRole("button",{name:"查看刊登"}).click();
      const listing = page.getByRole("dialog",{name:"核对商品刊登"});
      await listing.getByText("商品资料记录").click();
      await expect(listing.getByText(adoptedVersion,{exact:true})).toBeVisible();
    } else {
      await expect(card.getByText("已接受，待应用",{exact:true})).toBeVisible();
    }
    expect(writes.map(({action,revision})=>[action,revision])).toEqual([["accept","1"],["apply","2"]]);
    expect(new Set(writes.map(write=>write.key)).size).toBe(2);
    expect(writes.every(write=>Boolean(write.key))).toBe(true);
    expect(otherPosts).toEqual([]);
    expect(bindings).toEqual(bindInDialog ? [{itemId,taskId,proposalId:planId,storeId}] : []);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
  });
}

for (const width of [1440,390]) {
  for(const delivery of [false,true])test(delivery?`checks delivery in Chat at ${width}px`:`reopens a published listing and checks status without a new submission at ${width}px`,async({page,context,baseURL})=>{
    const origin=baseURL!, date="2026-12-10T00:00:00Z";
    await signIn(context,origin);
    await page.setViewportSize({width,height:844});
    const [conversation,sourceId,storeId,itemId,receiptId,recordId,preparationId,message]=Array.from({length:8},()=>crypto.randomUUID());
    const productId="gid://shopify/Product/55", publicationId="gid://shopify/Publication/77";
    const receipt={sourceId,storeId,receiptId,recordId,observedAt:date,shopify:{id:productId,status:"DRAFT",media:["PROCESSING"]}};
    const base="/api/workbench/supply-preparations";
    const sourcePath=base+"/sources/"+sourceId;
    const conversationPath="/api/workbench/chat/conversations/"+conversation;
    const writes:string[]=[];
    let unavailable=false;
    const action=conversationPath+"/listing/messages/"+message;
    let joined=false;
    const marketId="gid://shopify/Market/12",destination={marketId,country:"US"};
    const proof={...destination,digest:"a".repeat(64),version:1},ids={sourceId,storeId,receiptId};
    const publicationProof={...destination,digest:"b".repeat(64),version:2};
    const input={...ids,collectionId:"gid://shopify/Collection/42",collectionSourceId:"gid://shopify/CollectionConditionsSource/54",delivery:proof,previewHash:"c".repeat(64),expiresAt:"2027-01-01T00:00:00Z"};
    const rows=["36-37","38-39","40-41"].map((sku,i)=>({sku,available:i?33:34}));
    const draftView=()=>({bound:true,itemId,sourceId,storeId,storeName:"Shopify fixture",selectedProduct:{itemId,productKey:"tray",boundVersion:"1",currentVersion:"1",title:"Two-Tone Desk Tray"},
      stages:joined?["draft","delivery_repair"]:["draft"],repair:joined?{state:"complete",destination}:undefined,
      draft:{...receipt,shopify:{...receipt.shopify,media:["READY"]},shopifyInventory:{location:{id:"gid://shopify/Location/7",name:"Toronto"},checkedAt:date,anchored:true,verified:true,
        rows:rows.map(r=>({...r,expected:r.available,tracked:true,matches:true}))}}});
    await page.route("**/*",route=>{
      const request=route.request(), {origin:host,pathname:path}=new URL(request.url());
      if(host!==origin) return route.abort();
      if(!path.startsWith("/api/")) return route.continue();
      const json=(json:unknown,status=200)=>route.fulfill({json,status});
      if(delivery){
        if(path===conversationPath+"/listing")return json({revision:0,reference:{}});
        if(path===action)return json(draftView());
        if(path===action+"/delivery-check"){
          const chosen=request.postDataJSON().destination;
          const status=joined?"matched":"blocked";
          return json({...ids,enabled:true,location:"Toronto",markets:[{id:marketId,name:"USA",countries:["US"],shipping:"enabled"}],
            check:chosen?{status,destination,digest:proof.digest,publicationProof:joined?publicationProof:undefined,checkout:"not_tested",
              rows:rows.map(r=>({...r,status,groupId:joined?"a":undefined,reason:joined?undefined:"collection_missing"})),
              groups:[{id:"a",optionId:"1",option:"Standard",origins:["Toronto"],collections:[input.collectionId],rates:[{currency:"USD",price:"8",min:"0"}],freeOver:"70"}]}:undefined,
            proposal:chosen&&!joined?{input,title:"Two-Tone Desk Tray",domain:"demo.myshopify.com",collection:"Toronto standard"}:undefined});
        }
        if(path===action+"/delivery_repair"){
          writes.push(path);
          expect(request.postDataJSON()).toEqual(input);
          expect(request.headers()["idempotency-key"]).toBeTruthy();
          joined=true;return json(draftView());
        }
        if(path===base+"/shopify-channel/preview"){
          expect(request.postDataJSON()).toEqual({...ids,delivery:publicationProof});
          return json({...ids,productId,publicationId,title:"Two-Tone Desk Tray",shopDomain:"demo.myshopify.com",delivery:publicationProof,previewHash:"e".repeat(64),expiresAt:input.expiresAt});
        }
      }
      if(path===base+"/shopify-channel/result") return unavailable ? json({code:"DEPENDENCY_UNAVAILABLE"},502) :
        json({sourceId,storeId,receiptId,productId,publicationId,active:true,observed:true,published:true,canContinue:false});
      if(request.method()!=="GET") writes.push(path);
      if(path==="/api/workbench/context") return json({
        user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",selectionRequired:false,
        aiWorkbenchAvailable:true,aiWorkbenchPlanningReadiness:"UNAVAILABLE",
        organizations:[{id:"org",name:"Fixture",roles:["listingkit_admin"],permissions:["workbench.chat.read","workbench.chat.use","workbench.supply.read","workbench.listing.submit"],
          capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}],
      });
      if(path===conversationPath) return json({
        conversation:{ID:conversation,Scope:{OrganizationID:"org",ActorID:"user"},Title:"",Favorite:false,Archived:false,
          MetadataRevision:1,NextSequence:1,CreatedAt:date,UpdatedAt:date,businessScope:{version:"workbench-scope-v1",kind:"general"}},
        messages:delivery?[{ID:message,ConversationID:conversation,Sequence:1,Author:"USER",Content:"Prepare the original delivery",CreatedAt:date,listingBound:true}]:[],
        proposals:[],before:"",listingAvailable:true,messageListingAvailable:delivery,
      });
      if(path===conversationPath+"/listing") return json({revision:1,reference:{itemId,sourceId,storeId,preparationId}});
      if(path==="/api/workbench/stores") return json({items:[],pagination:{page:1,pageSize:100,total:0}});
      if(path===base) return json({items:[],total:0});
      if(path===sourcePath) return json({source:{id:sourceId,preparationId,collectionItemId:itemId,collectionRevision:1,
        source:{kind:"own",productKey:"tray",publicationId:itemId,version:"1"}},product:{title:"Two-Tone Desk Tray"},images:[]});
      if(path===sourcePath+"/targets/"+storeId) return json({code:"NOT_FOUND"},404);
      if(path===sourcePath+"/publications/"+storeId) return json(receipt);
      if(path===sourcePath+"/publications/"+storeId+"/status/"+receiptId) return json({...receipt,
        shopifyInventory:{location:{id:"gid://shopify/Location/7",name:"第二仓库"},checkedAt:date,anchored:true,verified:false,
          rows:[{sku:"SIZE-36",expected:34,available:33,tracked:true,matches:false},{sku:"SIZE-38",expected:33,available:34,tracked:true,matches:false},{sku:"SIZE-40",expected:33,available:33,tracked:true,matches:true}]},
        shopifyStatus:{id:productId,status:"ACTIVE",media:["READY"]},shopifyAdminUrl:"https://demo.myshopify.com/admin/products/55"});
      return json({});
    });
    await page.goto("/workbench/ai/chat/"+conversation);
    if(delivery){
      const open=()=>page.getByRole("button",{name:"查看刊登",exact:true}).click();
      await open();
      const dialog=page.getByRole("dialog",{name:"核对商品刊登"});
      await dialog.getByRole("button",{name:"核对发布信息"}).click();
      await dialog.getByRole("combobox",{name:"目标市场和收货地区"}).selectOption("0");
      await expect(dialog.getByText(/Toronto standard/)).toBeVisible();
      expect(writes).toEqual([]);
      await dialog.getByRole("button",{name:"确认加入此系列"}).click();
      await expect(dialog.getByText(/已核实本次加入/)).toBeVisible();
      await page.reload();
      await open();
      await dialog.getByRole("button",{name:"重新核对美国配送"}).click();
      await dialog.getByRole("button",{name:"继续核对发布信息"}).click();
      await expect(dialog.getByRole("button",{name:"确认发布到在线商店"})).toBeVisible();
      await dialog.getByRole("button",{name:"保留草稿"}).click();
      await expect(dialog.getByRole("button",{name:"重新核对美国配送"})).toBeVisible();
      expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
      expect(writes).toEqual([action+"/delivery_repair"]);
      return;
    }
    const result=page.getByRole("region",{name:"刊登结果"});
    await expect(result.getByText("已发布到在线商店")).toBeVisible({timeout:15000});
    await expect(result.getByText(/目标市场.*配送/)).toBeVisible();
    expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
    await expect(page.getByRole("heading",{name:"Two-Tone Desk Tray"})).toBeVisible();
    await expect(page.getByText(/图片正在处理|已创建 Shopify 草稿|开始讨论|只读会话/)).toHaveCount(0);
    await result.getByText("刊登记录").click();
    await expect(result.getByText("Shopify 商品编号 55")).toBeVisible();
    unavailable=true;
    await result.getByRole("button",{name:"查看最新状态"}).click();
    await expect(result.getByText("发布结果待确认")).toBeVisible();
    await expect(result.getByText(/目标市场.*配送/)).toHaveCount(0);
    await expect(result.getByText(/预期 34 件 · 店铺 33 件/)).toBeVisible();
    await expect(result.getByText(/预期 33 件 · 店铺 34 件/)).toBeVisible();
    await expect(page.getByRole("button",{name:/核对发布|确认发布/})).toHaveCount(0);
    await expect(result.getByRole("link",{name:"查看 Shopify 后台"})).toHaveAttribute("href","https://demo.myshopify.com/admin/products/55");
    expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
    expect(writes).toEqual([]);
  });
}

for (const width of [1440,390]) {
  test(`batches and reorders Chat intake photos without planning or posting the product at ${width}px`,async({page,context,baseURL})=>{
    const origin=baseURL!,date="2026-12-10T00:00:00Z";
    const conversation="d2943868-4e71-4a73-87f5-02283efb2202",message="4e6de892-c115-40b2-a986-87642c6a19b7";
    await signIn(context,origin);
    await page.setViewportSize({width,height:844});
    const path="/api/workbench/chat/conversations/"+conversation;
    const writes:string[]=[];
    const png=Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=","base64");
    await page.route("**/*",async route=>{
      const request=route.request(),url=new URL(request.url());
      if(url.origin!==origin)return route.abort();
      if(!url.pathname.startsWith("/api/"))return route.continue();
      const json=(body:unknown)=>route.fulfill({json:body});
      if(request.method()!=="GET")writes.push(url.pathname);
      if(url.pathname==="/api/workbench/context")return json({
        user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",selectionRequired:false,
        aiWorkbenchAvailable:true,aiWorkbenchPlanningReadiness:"UNAVAILABLE",
        organizations:[{id:"org",name:"Fixture",roles:["listingkit_admin"],permissions:["workbench.chat.read","workbench.chat.use","workbench.collection.read","workbench.collection.manage"],
          capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}],
      });
      if(url.pathname===path)return json({
        conversation:{ID:conversation,Scope:{OrganizationID:"org",ActorID:"user"},Title:"",Favorite:false,Archived:false,
          MetadataRevision:1,NextSequence:2,CreatedAt:date,UpdatedAt:date,businessScope:{version:"workbench-scope-v1",kind:"general"}},
        messages:[{ID:message,ConversationID:conversation,Sequence:1,Author:"USER",Content:"自有商品",CreatedAt:date,kind:"OWN_PRODUCT_INTAKE"}],
        proposals:[],before:"",ownProductIntakeAvailable:true,
      });
      if(url.pathname===path+"/own-product-intakes/"+message)return json({state:"editing",messageId:message});
      if(url.pathname==="/api/workbench/collections/media"){
        const bytes=request.postDataBuffer()!;
        return json({hash:createHash("sha256").update(bytes).digest("hex"),bytes:bytes.length,url:`https://fixture.invalid/${writes.length}.png`,width:1,height:1,mediaType:"image/png"});
      }
      if(url.pathname==="/api/image-proxy")return route.fulfill({contentType:"image/png",body:png});
      return json({});
    });
    await page.goto("/workbench/ai/chat/"+conversation);
    const images=page.getByRole("region",{name:"商品图片"});
    await expect(images).toBeVisible({timeout:15000});
    await expect(page.getByText("只读会话")).toHaveCount(0);
    await images.getByLabel("图片文件").setInputFiles([1,2,3].map(i=>({name:i+".png",mimeType:"image/png",buffer:Buffer.concat([png,Buffer.from([i])])})));
    await images.getByRole("button",{name:"上传 3 张图片"}).click();
    await expect(images.getByRole("img")).toHaveCount(3);
    await images.getByRole("button",{name:"前移图片 2"}).click();
    await expect(images.getByAltText("商品图片 1")).toHaveAttribute("src",/2\.png/);
    expect(writes).toEqual(Array(3).fill("/api/workbench/collections/media"));
    expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
  });
}
