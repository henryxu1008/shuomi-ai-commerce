import { createHash } from "node:crypto";
import { encode } from "@auth/core/jwt";
import { expect, test, type BrowserContext } from "@playwright/test";
import { reviewDraftInputSchema, type ReviewDraftView } from "../src/lib/api/product-review-draft";
import type { DraftView } from "../src/lib/contracts/own-proposal";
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

for (const [width, revoke, description] of [[1440,false,false],[390,false,false],[390,true,false],[1440,false,true],[390,false,true]] as const) {
  test(`reads and explicitly applies the original product Review from Chat at ${width}px${description ? " description" : ""}${revoke ? " with revocation" : ""}`, async ({page, context, baseURL}, testInfo) => {
    test.setTimeout(120_000);
    const origin = baseURL!, date = "2026-12-10T00:00:00Z";
    const id = (digit: string) => `${digit.repeat(8)}-${digit.repeat(4)}-4${digit.repeat(3)}-8${digit.repeat(3)}-${digit.repeat(12)}`;
    const conversation = id("1"), taskId = id("2"), userMessage = id("3"), planId = id("6"), runId = id("7");
    const itemId = id("8"), storeId = id("9"), adoptedVersion = "9007199254740994";
    const fixture = contentProposalFixture(), reviewId = fixture.proposal_id;
    const otherTaskId = id("a"), otherPlanId = id("b"), otherRunId = id("c"), otherReviewId = id("d");
    const otherSelection = {targetLanguage:"en-US",title:true};
    const otherTitle="Only the other reply";
    const selection = description ? {targetLanguage:"en-US", description:true} : !revoke ? {targetLanguage:"en-US", title:true} : {targetLanguage:"en-US", sellingPoints:true};
    const before = description ? fixture.content.before.slice(1) : !revoke ? fixture.content.before.slice(0, 1) : [{field:"selling_points", value:JSON.stringify(["Original fact"])}];
    const after = description ? fixture.content.after.slice(1) : !revoke ? fixture.content.after.slice(0, 1) : [{field:"selling_points", value:JSON.stringify(["First supported fact", "Second supported fact"])}];
    await signIn(context,origin);
    await page.setViewportSize({width,height:900});
    const writes: {action: string; key: string|undefined; revision: string}[] = [];
    const otherPosts: string[] = [];
    let applied = false, accepted = false, revokeNextApply: boolean = revoke;
    const reads: string[] = [];
    const bindings: unknown[] = [];
    const bindInDialog = (width === 390 || description) && !revoke;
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
            ...(!revoke && {listingBound:bound,...(description?applied?{listingAdopted:{itemId,taskId,proposalId:planId,
              field:"description",reviewId,productVersion:adoptedVersion,publicationId:"applied-publication"}}:{}:{listingTitle:{itemId,taskId,proposalId:planId}})})},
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
          selectedProduct:{itemId,productKey:fixture.input.product_key,boundVersion:adoptedVersion,currentVersion:adoptedVersion,title:description?"Original title":"Suggested title"}});
      }
      const originalTask = {
        id:taskId,conversationId:conversation,proposalId:planId,kind:"product.content.localize",agentRunId:runId,
        chatOrigin:{messageId:userMessage,before:2},reviewId,reviewState:review().state,title:"Content task",goalSummary:"Confirmed plan",createdAt:date,
        projectionAvailable:true,state:applied ? "COMPLETED" : "WAITING_CONFIRMATION",canStart:false,canReconcile:false,
        canResume:false,canReview:false,productDetailsAvailable:true,productKey:fixture.input.product_key,
        taskSelection:{capability:"product.content.localize",parameters:selection,subject:{kind:"own_product",id:itemId,catalogVersion:"1",publicationId:"publication"}},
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
      if ([reviewId,otherReviewId].some(id => url.pathname === "/api/product/text-proposals/"+id+"/draft")
          && request.method()==="POST" && request.postDataJSON().action==="read") return json({draft_version:"0"});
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
    const candidate = card.getByText(description ? "Suggested description" : !revoke ? "Suggested title" : "Second supported fact",{exact:true});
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
      await expect(card.getByText("当前身份没有商品文案审核权限")).toBeVisible();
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
      const original = source.getByRole("region",{name:"核对商品刊登"});
      if (bindInDialog) {
        await expect(original.getByText(description?"Suggested description":"Suggested title",{exact:true})).toBeVisible();
        const useTitle = original.getByRole("button",{name:description?"使用此消息已采用的描述":"使用此消息已采用的标题"});
        await expect(useTitle).toBeDisabled();
        await original.getByLabel("目标店铺").selectOption(storeId);
        expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
        await original.screenshot({path:testInfo.outputPath("confirm-title-store.png")});
        expect(bindings).toEqual([]);
        await useTitle.click();
      }
      await original.getByRole("button",{name:"商品资料记录"}).click();
      const record = page.getByRole("dialog",{name:"商品资料记录"});
      await expect(record.getByText(adoptedVersion,{exact:true})).toBeVisible();
      expect(reads).toEqual([userMessage]);
      await record.getByRole("button",{name:"返回原消息"}).click();
      await original.getByRole("button",{name:"收起刊登"}).click();
      await expect(original).toHaveCount(0);
      await expect(continueListing).toBeVisible();
    }
    await page.reload();
    await secondReply.getByRole("button",{name:"查看商品建议"}).click();
    await expect(other.getByText(otherTitle,{exact:true})).toBeVisible();
    await firstReply.getByRole("button",{name:"查看商品建议"}).click();
    await expect(candidate).toBeVisible();
    await expect(card.getByText(otherTitle,{exact:true})).toHaveCount(0);
    await expect(other.getByText(description ? "Suggested description" : !revoke ? "Suggested title" : "Second supported fact",{exact:true})).toHaveCount(0);
    await expect(other.getByRole("button",{name:/刊登/})).toHaveCount(0);
    if (!revoke) {
      await expect(card.getByText(adoptedVersion,{exact:true})).toBeVisible();
      await expect(continueListing).toBeVisible();
      await source.getByRole("button",{name:"查看刊登"}).click();
      const listing = source.getByRole("region",{name:"核对商品刊登"});
      await expect(page.getByRole("dialog")).toHaveCount(0);
      await listing.getByText("商品资料记录").click();
      const details=page.getByRole("dialog",{name:"商品资料记录"});
      await expect(details.getByText(adoptedVersion,{exact:true})).toBeVisible();
      await details.getByRole("button",{name:"返回原消息"}).click();
      await expect(listing).toBeVisible();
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
    let reads=0;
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
            check:chosen?{status,destination,digest:proof.digest,checkout:"not_tested",publicationProof:joined?publicationProof:undefined,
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
        json({sourceId,storeId,receiptId,productId,publicationId,activation:"succeeded",publication:"not_sent",active:true,observed:true,published:true,canContinue:false});
      if(request.method()!=="GET") writes.push(path);
      if(path==="/api/workbench/context") return json({
        user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",selectionRequired:false,
        aiWorkbenchAvailable:true,aiWorkbenchPlanningReadiness:"UNAVAILABLE",
        organizations:[{id:"org",name:"Fixture",roles:["listingkit_admin"],permissions:["workbench.chat.read","workbench.chat.use","workbench.supply.read","workbench.listing.submit","workbench.supply.manage","workbench.collection.read"],
          capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}],
      });
      if(path===conversationPath) return json({
        conversation:{ID:conversation,Scope:{OrganizationID:"org",ActorID:"user"},Title:"",Favorite:false,Archived:false,
          MetadataRevision:1,NextSequence:2,CreatedAt:date,UpdatedAt:date,businessScope:{version:"workbench-scope-v1",kind:"general"}},
        messages:[{ID:message,ConversationID:conversation,Sequence:1,Author:"USER",Content:"自有商品",CreatedAt:date,kind:"OWN_PRODUCT_INTAKE",listingBound:true}],
        proposals:[],before:"",listingAvailable:true,ownProductIntakeAvailable:true,messageListingAvailable:true,
      });
      if(path===conversationPath+"/own-product-intakes/"+message)return json({state:"saved",messageId:message,itemId,title:"Two-Tone Desk Tray"});
      if(path===conversationPath+"/listing") return json({revision:1,reference:{itemId,sourceId,storeId,preparationId}});
      if(path==="/api/workbench/stores") return json({items:[],pagination:{page:1,pageSize:100,total:0}});
      if(path===base) return json({items:[],total:0});
      if(path===sourcePath) return json({source:{id:sourceId,preparationId,collectionItemId:itemId,collectionRevision:1,
        source:{kind:"own",productKey:"tray",publicationId:itemId,version:"1"}},product:{title:"Two-Tone Desk Tray"},images:[]});
      if(path===sourcePath+"/targets/"+storeId) return json({code:"NOT_FOUND"},404);
      if(path===sourcePath+"/publications/"+storeId) return json(receipt);
      if(path===sourcePath+"/publications/"+storeId+"/status/"+receiptId) {
        reads++;
        return json({...receipt,
        shopifyInventory:{location:{id:"gid://shopify/Location/7",name:"第二仓库"},checkedAt:date,anchored:true,verified:false,
          rows:[{sku:"SIZE-36",expected:34,available:33,tracked:true,matches:false},{sku:"SIZE-38",expected:33,available:34,tracked:true,matches:false},{sku:"SIZE-40",expected:33,available:33,tracked:true,matches:true}]},
        shopifyStatus:{id:productId,status:"ACTIVE",media:["READY"]},shopifyAdminUrl:"https://demo.myshopify.com/admin/products/55"});
      }
      return json({});
    });
    await page.goto("/workbench/ai/chat/"+conversation);
    if(delivery){
      const open=()=>page.getByRole("button",{name:"查看原刊登记录"}).click();
      await open();
      const dialog=page.getByRole("region",{name:"会话消息"}).getByRole("region",{name:"核对商品刊登"});
      await expect(page.getByRole("dialog")).toHaveCount(0);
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
    await expect(result.getByText("原渠道发布请求未发送。")).toBeVisible();
    await expect(result.getByText(/目标市场.*配送/)).toBeVisible();
    await expect(result.getByText(/预期 34 件 · 店铺 33 件/)).toBeVisible();
    await expect(result.getByRole("link",{name:"查看 Shopify 后台"})).toBeVisible();
    await expect(page.getByRole("button",{name:"继续刊登到 Shopify"})).toHaveCount(0);
    await expect(page.getByRole("button",{name:"查看原刊登记录"})).toBeVisible();
    await page.getByRole("link",{name:"查看发布结果"}).click();
    await expect(result).toBeFocused();
    expect(reads).toBe(1);
    expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
    await expect(page.getByRole("heading",{name:"Two-Tone Desk Tray"})).toBeVisible();
    await expect(page.getByText(/图片正在处理|已创建 Shopify 草稿|开始讨论|只读会话/)).toHaveCount(0);
    await result.getByText("刊登记录").click();
    await expect(result.getByText("Shopify 商品编号 55")).toBeVisible();
    unavailable=true;
    await result.getByRole("button",{name:"查看最新状态"}).click();
    await expect(result.getByText("发布结果待确认")).toBeVisible();
    await expect(result.getByText("原渠道发布请求未发送。")).toHaveCount(0);
    await expect(result.getByText(/目标市场.*配送/)).toHaveCount(0);
    await expect(page.getByRole("link",{name:"查看发布结果"})).toHaveCount(0);
    expect(reads).toBe(2);
    await expect(result.getByText(/预期 34 件 · 店铺 33 件/)).toBeVisible();
    await expect(result.getByText(/预期 33 件 · 店铺 34 件/)).toBeVisible();
    await expect(page.getByRole("button",{name:/核对发布|确认发布/})).toHaveCount(0);
    await expect(result.getByRole("link",{name:"查看 Shopify 后台"})).toHaveAttribute("href","https://demo.myshopify.com/admin/products/55");
    expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
    expect(writes).toEqual([]);
  });
}

for (const mode of ["existing","composer","proposal","reanalysis","manual-retry"]) for (const width of [1440,390]) {
  test(`batches and reorders ${mode} Chat intake photos without planning or posting the product at ${width}px`,async({page,context,baseURL},testInfo)=>{
    const origin=baseURL!,date="2026-12-10T00:00:00Z";
    const conversation="d2943868-4e71-4a73-87f5-02283efb2202";
    const savedId="fe340240-39ad-4ecc-87aa-d8fb2255d223";
    let saved=false;
    test.setTimeout(120000);
    const fromComposer=mode==="composer";
    let draft:DraftView={revision:0,available:true,canAnalyze:false};
    let opened=!fromComposer,message="4e6de892-c115-40b2-a986-87642c6a19b7";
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
        aiWorkbenchAvailable:true,aiWorkbenchPlanningReadiness:fromComposer&&!saved?"AVAILABLE":"UNAVAILABLE",aiWorkbenchExecutionKind:"product.content.localize",aiWorkbenchExecutionReadiness:"AVAILABLE",aiWorkbenchTitleReadiness:"AVAILABLE",
        organizations:[{id:"org",name:"Fixture",roles:["listingkit_admin"],permissions:["workbench.chat.read","workbench.chat.use","workbench.collection.read","workbench.collection.manage","workbench.supply.read","workbench.supply.manage",...(width===1440?["workbench.knowledge.read"]:[])],
          capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}],
      });
      if(url.pathname===path+"/listing")return json({revision:0,reference:{}});
      if(url.pathname==="/api/workbench/stores")return json({items:[],pagination:{page:1,pageSize:100,total:0}});
      if(url.pathname==="/api/workbench/chat/conversations/scopes")return json({
        options:[{scope:{version:"workbench-scope-v1",kind:"store",storeId:conversation},storeName:"Shopify 1613",confirmation:"b".repeat(64)}],next:"",incomplete:false
      });
      if(url.pathname==="/api/workbench/stores/"+conversation+"/connection")return json({
        platform:"shopify",attemptId:"",state:"bound",connectionStatus:"connected",version:0,observedAt:null
      });
      if(url.pathname.endsWith("/image-questions"))return json({available:width===390});
      if(url.pathname===path+"/own-product-intakes"&&request.method()==="POST"){
        opened=true;message=request.headers()["idempotency-key"];
        return json({state:"editing",messageId:message});
      }
      if(url.pathname===path)return json({
        conversation:{ID:conversation,Scope:{OrganizationID:"org",ActorID:"user"},Title:"",Favorite:false,Archived:false,
          MetadataRevision:1,NextSequence:2,CreatedAt:date,UpdatedAt:date,businessScope:{version:"workbench-scope-v1",kind:"general"}},
        messages:opened?[{ID:message,ConversationID:conversation,Sequence:1,Author:"USER",Content:"自有商品",CreatedAt:date,kind:"OWN_PRODUCT_INTAKE"}]:[],
        proposals:[],before:"",listingAvailable:fromComposer,ownProductIntakeAvailable:true,
        directProductContentPurposes:saved?[width===390?"product.content.description":"product.content.title"]:undefined,
      });
      if((mode==="proposal"||(mode==="reanalysis"||mode==="manual-retry"))&&url.pathname===path+"/own-product-intakes/"+message+"/proposal"){
        const {expected,kind,input,form,files,select}=request.postDataJSON();
        expect(expected).toBe(draft.revision);
        const key=request.headers()["idempotency-key"];
        draft={...draft,revision:draft.revision+1,lastAction:key};
        if(form)draft.copy={form,input,references:draft.copy?.references??{}};
        if(kind==="reference"){
          expect(files).toEqual([png.toString("base64")]);
          draft.canAnalyze=true;draft.copy!.references={key,images:[{sha256:createHash("sha256").update(png).digest("hex"),mime:"image/png",bytes:png.length,w:1,h:1}]};
        }else if(kind==="claim"){
          const images=draft.copy!.input.photos;
          expect(request.postDataJSON().protocol).toBe("own-product-intake-proposal-v2");
          if((mode==="reanalysis"||mode==="manual-retry")&&!draft.request){
            draft.request=key;
            draft.outcome="invalid";
            if(mode==="manual-retry")draft.canRetryOnce=true;
            else draft.canReanalyze=true;
            return json({state:"editing",messageId:message,draft});
          }
          if((mode==="reanalysis"||mode==="manual-retry")){
            expect(request.postDataJSON().previous).toBe(draft.request);
            delete draft.outcome;
            draft.canReanalyze=false;
            if(mode==="manual-retry"){
              expect(request.postDataJSON().retryOnce).toBe(true);
              draft.canRetryOnce=false;
              draft.retried=true;
            }else draft.reanalyzed=true;
          }
          expect(images).toHaveLength(3);
          draft.request=key;
          draft.proposal={run:"run",invocation:"invocation",digest:"a".repeat(64),result:{
            title:{value:"Linen tote",sources:[images[0].hash]},
            photos:images.map((p,i)=>({id:p.hash,use:"common",reason:["正面全貌","材质近景","使用场景"][i]})),
            questions:[{value:"请核对包装标识",sources:[images[1].hash,draft.copy!.references.images![0].sha256]}]
          }};
        }else if(kind==="adopt"){
          expect(select.fields).toEqual(["title"]);draft.adopted=select.fields;
        }else expect(kind).toBe("edit");
        return json({state:"editing",messageId:message,draft});
      }
      if((mode==="proposal"||(mode==="reanalysis"||mode==="manual-retry"))&&url.pathname===path+"/own-product-intakes/"+message)return json({state:"editing",messageId:message,draft});
      if(url.pathname===path+"/own-product-intakes/"+message)return json(saved?
        {state:"saved",messageId:message,itemId:savedId,title:"Desk tray"}:{state:"editing",messageId:message});
      if(url.pathname==="/api/workbench/chat/subjects/own_product/"+savedId)return json({
        subject:{kind:"own_product",id:savedId,publicationId:savedId,catalogVersion:"2"},productKey:"tray",
      });
      if(url.pathname==="/api/workbench/collections/media"){
        const bytes=request.postDataBuffer()!;
        return json({hash:createHash("sha256").update(bytes).digest("hex"),bytes:bytes.length,url:`https://fixture.invalid/${writes.length}.png`,width:1,height:1,mediaType:"image/png"});
      }
      if(url.pathname==="/api/image-proxy")return route.fulfill({contentType:"image/png",body:png});
      return json({});
    });
    await page.goto("/workbench/ai/chat/"+conversation);
    if(fromComposer){
      const input=page.getByRole("textbox",{name:"需求",exact:true});
      await expect(input).toBeInViewport({timeout:15000});
      await expect(page.getByRole("button",{name:"商品刊登",exact:true})).toHaveCount(0);
      await expect(page.getByRole("button",{name:"商品图片",exact:true})).toBeInViewport();
      await expect(page.getByText("选几张图片添加新品，或从资源中选择已有商品。",{exact:true})).toHaveCount(0);
      await page.screenshot({path:testInfo.outputPath("welcome.png")});
      await input.fill("留在本地的文字");
      await expect(page.getByRole("group",{name:"常用操作",exact:true})).toHaveCount(0);
      await page.getByRole("button",{name:"资源与能力",exact:true}).click();
      const drawer=page.getByRole("dialog",{name:"资源与能力"});
      await expect(drawer.getByRole("button",{name:"我的数据"})).toBeVisible();
      await drawer.getByRole("button",{name:"模板与知识库"}).click();
      await expect(drawer.getByText(width===1440?/请先在「我的数据」选择商品/:/没有查看知识库的权限/)).toBeVisible();
      await page.keyboard.press("Escape");
      await page.screenshot({path:testInfo.outputPath("composer.png")});
      await page.getByRole("button",{name:"选择店铺",exact:true}).click();
      const stores=page.getByRole("dialog",{name:"选择店铺"});
      await expect(stores.getByRole("button",{name:"前往商品刊登"})).toBeVisible();
      await expect(stores.getByRole("button",{name:"确认关联"})).toBeDisabled();
      await expect(stores.getByText("Shopify 1613")).toHaveCount(0);
      await stores.getByRole("button",{name:"前往商品刊登"}).click();
      await expect(page.getByRole("heading",{name:"商品刊登",exact:true})).toBeFocused();
      await expect(page.getByRole("combobox",{name:"目标店铺"})).toBeInViewport();
      await expect(input).toHaveValue("留在本地的文字");
      expect(writes).toEqual([]);
      await page.getByLabel("选择商品照片").setInputFiles({name:"1.png",mimeType:"image/png",buffer:png});
      for(const kind of ["paste","drop"]){
        await input.evaluate((el,{kind,bytes})=>{
          const transfer=new DataTransfer();
          transfer.items.add(new File([Uint8Array.from(bytes)],kind+".png",{type:"image/png"}));
          el.dispatchEvent(kind==="paste"?new ClipboardEvent(kind,{clipboardData:transfer,bubbles:true,cancelable:true}):new DragEvent(kind,{dataTransfer:transfer,bubbles:true,cancelable:true}));
        },{kind,bytes:Array.from(png)});
      }
      await expect(page.getByText("仅作资料",{exact:true})).toHaveCount(2);
      await expect(page.getByLabel("待添加的商品照片").getByRole("img")).toHaveCount(1);
      for(const i of [3,2])await page.getByRole("button",{name:"移除图 "+i}).click();
      await page.getByLabel("选择商品照片").setInputFiles([1,2].map(i=>({name:i+".png",mimeType:"image/png",buffer:Buffer.concat([png,Buffer.from([i])])})));
      await expect(page.getByLabel("待添加的商品照片").getByRole("img")).toHaveCount(3);
      await expect.poll(()=>page.getByLabel("待添加的商品照片").getByRole("img").evaluateAll(images=>images.filter(img=>(img as HTMLImageElement).naturalWidth>0).length)).toBe(3);
      await expect(page.getByLabel("已选图片")).toHaveCount(0);
      await expect(input).toHaveValue("留在本地的文字");
      expect(writes).toEqual([]);
      await page.screenshot({path:testInfo.outputPath("photos.png")});
      await page.getByText("其他方式",{exact:true}).click();
      await page.getByRole("button",{name:"添加自有商品",exact:true}).click();
    }
    const images=page.getByRole("region",{name:"商品图片"});
    await expect(images).toBeVisible({timeout:15000});
    await expect(page.getByText("只读会话")).toHaveCount(0);
    if(fromComposer)expect(writes.splice(0)).toEqual([path+"/own-product-intakes"]);
    else await images.getByLabel("图片文件").setInputFiles([1,2,3].map(i=>({name:i+".png",mimeType:"image/png",buffer:Buffer.concat([png,Buffer.from([i])])})));
    if((mode==="proposal"||(mode==="reanalysis"||mode==="manual-retry"))){
      await page.getByLabel("选择资料截图",{exact:true}).setInputFiles({name:"notes.png",mimeType:"image/png",buffer:png});
    }
    await images.getByRole("button",{name:"上传 3 张图片"}).click();
    await expect(images.getByRole("img")).toHaveCount(3);
    await images.getByText("调整图片",{exact:true}).click();
    await images.getByRole("button",{name:"前移图片 2"}).click();
    await expect(images.getByAltText("商品图片 1")).toHaveAttribute("src",/2\.png/);
    expect(writes.splice(0)).toEqual(Array(3).fill("/api/workbench/collections/media"));
    if((mode==="proposal"||(mode==="reanalysis"||mode==="manual-retry"))){
      await page.getByRole("button",{name:"同步草稿"}).click();
      await page.getByRole("button",{name:"整理商品资料"}).click();
      if((mode==="reanalysis"||mode==="manual-retry")){
        const retry=page.getByRole("button",{name:mode==="manual-retry"?"重新分析一次":"重新整理这份资料"});
        await expect(retry).toBeEnabled();
        expect(writes).toHaveLength(2);
        await retry.click();
      }
      await expect(page.getByText("请核对包装标识",{exact:true})).toBeVisible();
      await page.getByLabel("采用商品名称",{exact:true}).check();
      await page.getByRole("button",{name:"采用所选建议"}).click();
      await expect(page.getByRole("button",{name:"修改商品名称"})).toHaveText("Linen tote");
      expect(writes.splice(0)).toEqual(Array((mode==="reanalysis"||mode==="manual-retry")?4:3).fill(path+"/own-product-intakes/"+message+"/proposal"));
      await page.reload();
      await expect(page.getByRole("button",{name:"修改商品名称"})).toHaveText("Linen tote");
      await expect(images.getByRole("img")).toHaveCount(3);
      expect(writes).toEqual([]);
      expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
    }
    if(fromComposer){
      // Reopen an already saved intake without executing any product command.
      saved=true;
      await page.reload();
      await expect(page.getByRole("button",{name:width===390?"优化英文标题":"优化英文描述"})).toHaveCount(0);
      await page.getByRole("button",{name:width===390?"优化英文描述":"优化英文标题"}).click();
      await expect(page.getByText(/Desk tray · 版本 2/)).toBeVisible();
      await expect(page.getByRole("textbox",{name:"需求",exact:true})).toBeFocused();
      await expect(page.getByRole("button",{name:"继续刊登到 Shopify"})).toBeVisible();
      expect(writes).toEqual([]);
    }
    expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
  });
}

for (const scenario of ["direct","retry","unavailable","mismatch","readOnly"] as const) {
  test("stages product photos in new Chat without dispatch – "+scenario,async({page,context,baseURL},info)=>{
    const origin=baseURL!,id="d2943868-4e71-4a73-87f5-02283efb2202",date="2026-12-10T00:00:00Z";
    const conversation={ID:id,Scope:{OrganizationID:"org",ActorID:"user"},Title:"",Favorite:false,Archived:false,
      MetadataRevision:1,NextSequence:1,CreatedAt:date,UpdatedAt:date,businessScope:{version:"workbench-scope-v1",kind:"general"}};
    const path="/api/workbench/chat/conversations",writes:string[]=[],keys:string[]=[];
    const png=Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=","base64");
    await signIn(context,origin);
    await page.setViewportSize({width:scenario==="retry"?390:1440,height:844});
    await page.route("**/*",async route=>{
      const req=route.request(),url=new URL(req.url()),p=url.pathname;
      if(url.origin!==origin)return route.abort();
      if(!p.startsWith("/api/"))return route.continue();
      const json=(data:unknown,status=200)=>route.fulfill({status,json:data});
      if(req.method()!=="GET")writes.push(p);
      if(p==="/api/workbench/context")return json({
        user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",selectionRequired:false,
        aiWorkbenchAvailable:true,aiWorkbenchPlanningReadiness:"AVAILABLE",aiWorkbenchChatTurnsReady:true,aiWorkbenchChatIntentReadiness:"AVAILABLE",aiWorkbenchStoreChoiceSelected:true,
        aiWorkbenchExecutionKind:"product.content.localize",aiWorkbenchExecutionReadiness:"AVAILABLE",aiWorkbenchTitleReadiness:"AVAILABLE",
        organizations:[{id:"org",name:"Fixture",roles:["listingkit_admin"],permissions:["workbench.chat.read","workbench.chat.use","workbench.collection.read",
          ...(scenario==="readOnly"?[]:["workbench.collection.manage"])],capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}],
      });
      if(p===path+"/scopes"&&url.searchParams.get("kind")==="store")return json({options:[{scope:{version:"workbench-scope-v1",kind:"store",storeId:id},storeName:"Shopify 1613",confirmation:"b".repeat(64)}],next:"",incomplete:false});
      if(p==="/api/workbench/stores/"+id+"/connection")return json({platform:"shopify",attemptId:"",state:"bound",connectionStatus:"connected",version:7,observedAt:date});
      if(p===path+"/scopes")return json({options:[{scope:conversation.businessScope,confirmation:"b".repeat(64)}],next:"",incomplete:false});
      if(p===path+"/image-questions")return json({available:scenario==="direct"});
      if(p===path&&req.method()==="POST"){
        keys.push(req.headers()["idempotency-key"]);
        expect(req.postData()).not.toContain("sample-private");
        if(scenario==="retry"&&keys.length===1)return json({code:"OUTCOME_UNKNOWN"},503);
        return json({conversation,replay:scenario==="retry"});
      }
      if(p===path+"/"+id)return json({conversation:scenario==="mismatch"?{...conversation,ID:"11111111-1111-4111-8111-111111111111"}:conversation,messages:[],proposals:[],before:"",ownProductIntakeAvailable:scenario!=="unavailable"});
      return json({code:"NOT_FOUND"},404);
    });
    await page.goto("/workbench/ai/chat/new");
    const picker=page.getByRole("button",{name:"商品图片",exact:true}),input=page.getByRole("textbox",{name:"需求",exact:true});
    await expect(input).toBeEditable();
    if(scenario==="readOnly"){
      await expect(picker).toHaveCount(0);
      await expect(page.getByRole("button",{name:"进入会话选择商品",exact:true})).toBeEnabled();
      expect(writes).toEqual([]);
      return;
    }
    await expect(picker).toBeEnabled();
    const text=scenario==="retry"?"":"保留文字，不要发送";
    await input.fill(text);
    const store=page.getByRole("button",{name:"Shopify 1613",exact:true});
    if(scenario==="direct"){
      await page.getByRole("button",{name:"选择店铺",exact:true}).click();
      await store.click();
      await page.getByRole("button",{name:"确认关联"}).click();
      await expect(store).toBeVisible();
    }
    const file={name:"sample-private.png",mimeType:"image/png",buffer:png};
    await page.getByLabel("选择商品照片").setInputFiles([file,file]);
    const images=page.getByLabel("待添加的商品照片").getByRole("img");
    await expect(images).toHaveCount(2);
    await page.getByRole("button",{name:"移除图 2"}).click();
    await expect(images).toHaveCount(1);
    await input.evaluate((el,data)=>{
      const transfer=new DataTransfer();
      transfer.items.add(new File([Uint8Array.from(data)],"a.png",{type:"image/png"}));
      el.dispatchEvent(new ClipboardEvent("paste",{clipboardData:transfer,bubbles:true,cancelable:true}));
    },Array.from(png));
    await expect(images).toHaveCount(1);
    await expect(page.getByText("仅作资料",{exact:true})).toBeVisible();
    await page.getByRole("button",{name:"移除图 2"}).click();
    await page.getByLabel("选择商品照片").setInputFiles(file);
    await expect(images).toHaveCount(2);
    await expect(page.getByLabel("已选图片")).toHaveCount(0);
    await expect(page.getByRole("button",{name:"开始对话",exact:true})).toHaveCount(0);
    if(scenario==="direct")await expect(page.getByRole("button",{name:"看图提问"})).toBeDisabled();
    await page.getByText("其他方式",{exact:true}).click();
    const start=page.getByRole("button",{name:"带图进入会话",exact:true});
    await expect(start).toBeInViewport();
    expect(writes).toEqual([]);
    await page.screenshot({path:info.outputPath("staged.png")});
    await start.click();
    if(scenario==="retry"){
      await page.getByRole("button",{name:"核对原创建请求"}).click();
      await expect.poll(()=>keys.length).toBe(2);
      expect(keys[1]).toEqual(keys[0]);
    }
    await page.waitForURL("**/chat/"+id);
    if(scenario==="mismatch"){
      await expect(page.getByText("会话不可用")).toBeVisible();
      await expect(images).toHaveCount(0);
      expect(writes).toEqual([path]);
      return;
    }
    await expect(input).toHaveValue(text);
    if(scenario==="direct")await expect(store).toBeVisible();
    expect(await page.evaluate(()=>Object.keys(sessionStorage).some(k=>k.startsWith("chat-image-draft:")))).toBe(false);
    if(scenario==="unavailable"){
      await expect(page.getByRole("status").filter({hasText:/商品录入/})).toBeVisible();
      await expect(images).toHaveCount(0);
    }else{
      await expect(images).toHaveCount(2);
      await expect(page.getByRole("button",{name:"发送并整理商品"})).toBeVisible();
      await expect(page.getByRole("button",{name:"发送消息"})).toHaveCount(0);
      await page.reload();
      await expect(input).toBeEditable();
      await expect(images).toHaveCount(0);
    }
    expect(await page.evaluate(()=>JSON.stringify([localStorage,sessionStorage]))).not.toContain("sample-private");
    expect(writes).toEqual(scenario==="retry"?[path,path]:[path]);
  });
}

const photoSendDisclosure="整理会把选中的图片和文字发给 OpenAI，费用由企业承担。";
const priorPhotoParagraph="可以直接发图，也可以补充文字。";

for(const start of ["new","existing"])test("does not offer to send photos in read-only "+start+" Chat",async({page,context,baseURL})=>{
 const origin=baseURL!,id="d2943868-4e71-4a73-87f5-02283efb2202",date="2026-12-10T00:00:00Z";
 const writes:string[]=[];
 await signIn(context,origin);
 await page.route("**/*",async route=>{
  const request=route.request(),url=new URL(request.url());
  if(url.origin!==origin)return route.abort();
  if(!url.pathname.startsWith("/api/"))return route.continue();
  if(request.method()!=="GET")writes.push(url.pathname);
  if(url.pathname==="/api/workbench/context")return route.fulfill({json:{
   user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",selectionRequired:false,
   aiWorkbenchAvailable:true,aiWorkbenchPlanningReadiness:"AVAILABLE",
   organizations:[{id:"org",name:"Fixture",roles:["listingkit_viewer"],permissions:["workbench.chat.read","workbench.collection.read"],
    capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":false}}]
  }});
  if(url.pathname==="/api/workbench/chat/conversations/"+id)return route.fulfill({json:{
   conversation:{ID:id,Scope:{OrganizationID:"org",ActorID:"user"},Title:"只读样例",Favorite:false,Archived:false,
    MetadataRevision:1,NextSequence:1,CreatedAt:date,UpdatedAt:date,businessScope:{version:"workbench-scope-v1",kind:"general"}},
   messages:[],proposals:[],before:"",ownProductIntakeAvailable:true
  }});
  return route.fulfill({status:404,json:{code:"NOT_FOUND"}});
 });
 await page.goto("/workbench/ai/chat/"+(start==="new"?"new":id));
 await expect(page.getByText(start==="new"?"当前企业仅可查看已有会话。":"当前企业没有发送或确认权限，可查看已有对话和提案。")).toBeVisible();
 await expect(page.getByRole("button",{name:"商品图片",exact:true})).toHaveCount(0);
 await expect(page.getByRole("button",{name:"发送并整理商品"})).toHaveCount(0);
 await expect(page.getByText(photoSendDisclosure,{exact:true})).toHaveCount(0);
 await expect(page.getByText(priorPhotoParagraph,{exact:false})).toHaveCount(0);
 expect(writes).toEqual([]);
});

for(const start of ["new","existing"])test("sends photos and notes from "+start+" Chat through confirmation and read-only reopen",async({page,context,baseURL},info)=>{
 const origin=baseURL!,date="2026-12-10T00:00:00Z",id="d2943868-4e71-4a73-87f5-02283efb2202";
 const conversation={ID:id,Scope:{OrganizationID:"org",ActorID:"user"},Title:"",Favorite:false,Archived:false,
  MetadataRevision:1,NextSequence:1,CreatedAt:date,UpdatedAt:date,businessScope:{version:"workbench-scope-v1",kind:"general"}};
 const path="/api/workbench/chat/conversations",own=path+"/"+id+"/own-product-intakes";
 const notes="豹纹拖鞋 36-37、38-39、40-41，USD 9.90，库存 34、33、33。",writes:string[]=[];
 const saved={state:"saved",messageId:"",itemId:"fe340240-39ad-4ecc-87aa-d8fb2255d223",title:"Leopard Slippers"};
 let complete=false;
 let mid="",draft:DraftView={revision:0,available:true,canAnalyze:false};
 const png=Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=","base64");
 await signIn(context,origin);
 await page.setViewportSize({width:start==="new"?1440:390,height:844});
 await page.route("**/*",async route=>{
  const req=route.request(),url=new URL(req.url()),p=url.pathname;
  if(url.origin!==origin)return route.abort();
  if(!p.startsWith("/api/"))return route.continue();
  const json=(data:unknown,status=200)=>route.fulfill({status,json:data});
  const key=req.headers()["idempotency-key"];
  if(req.method()!=="GET")writes.push(p);
  if(p==="/api/workbench/context")return json({
    user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",selectionRequired:false,
    aiWorkbenchAvailable:true,aiWorkbenchPlanningReadiness:"AVAILABLE",aiWorkbenchChatTurnsReady:true,aiWorkbenchChatIntentReadiness:"AVAILABLE",
    aiWorkbenchExecutionKind:"product.content.localize",aiWorkbenchExecutionReadiness:"AVAILABLE",aiWorkbenchTitleReadiness:"AVAILABLE",
    organizations:[{id:"org",name:"Fixture",roles:["listingkit_admin"],permissions:["workbench.chat.read","workbench.chat.use","workbench.collection.read","workbench.collection.manage"],
    capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}]});
  if(p===path+"/scopes")return json({options:[{scope:conversation.businessScope,confirmation:"b".repeat(64)}],next:"",incomplete:false});
  if(p===path+"/image-questions")return json({available:true});
  if(p===path&&req.method()==="POST")return json({conversation,replay:false});
  if(p===path+"/"+id)return json({conversation:{...conversation,NextSequence:mid?2:1},messages:mid?[{ID:mid,ConversationID:id,Sequence:1,Author:"USER",Content:"自有商品",CreatedAt:date,kind:"OWN_PRODUCT_INTAKE"}]:[],proposals:[],before:"",ownProductIntakeAvailable:true});
  if(p===own){mid=key;return json({state:"editing",messageId:mid})}
  if(p===own+"/"+mid){
   if(req.method()==="POST"){
    expect(complete).toBe(false);
    const {draftRevision,command,images}=req.postDataJSON();
    expect(draftRevision).toBe(4);expect(images).toHaveLength(3);
    expect(command.product.images).toEqual(images.map((p:{url:string})=>p.url));
    expect(command.product.variants.map((v:{stock:number;price:number;currency:string})=>[v.stock,v.price,v.currency])).toEqual([[34,9.9,"USD"],[33,9.9,"USD"],[33,9.9,"USD"]]);
    complete=true;saved.messageId=mid;
   }
   return json(complete?saved:{state:"editing",messageId:mid,draft});
  }
  if(p==="/api/workbench/collections/media"){
   const bytes=req.postDataBuffer()!;
   return json({hash:createHash("sha256").update(bytes).digest("hex"),bytes:bytes.length,url:"https://fixture.invalid/"+writes.length+".png",width:1,height:1,mediaType:"image/png"});
  }
  if(p==="/api/image-proxy")return route.fulfill({contentType:"image/png",body:png});
  if(p===own+"/"+mid+"/proposal"){
   const {expected,kind,input,form}=req.postDataJSON();
   expect(expected).toBe(draft.revision);
   if(kind==="adopt"||kind==="edit"){
    expect(expected).toBe(kind==="adopt"?2:3);
    draft={...draft,revision:expected+1,lastAction:key,copy:{...draft.copy!,form,input},adopted:req.postDataJSON().select?.fields};
   }else if(kind==="reference"){
    expect(req.postDataJSON().files).toEqual([png.toString("base64")]);
    expect(input.notes).toBe(notes);expect(input.photos).toHaveLength(3);
    draft={revision:1,available:true,canAnalyze:true,lastAction:key,copy:{input,form,references:{key,images:[{sha256:createHash("sha256").update(png).digest("hex"),mime:"image/png",bytes:png.length,w:1,h:1}]}}};
   }else{
    expect(kind).toBe("claim");
    draft={...draft,lastAction:key,revision:2,canAnalyze:false,request:key,proposal:{run:"r",invocation:"i",digest:"a".repeat(64),
     result:{sceneReview:{decision:"covered",id:draft.copy!.input.photos[2].hash,value:"已有居家环境展示"},title:{value:"Leopard Slippers",quote:"豹纹拖鞋"},photos:draft.copy!.input.photos.map(p=>({id:p.hash,use:"common",reason:"展示鞋面"})),
      variants:["36-37","38-39","40-41"].map((size,i)=>({attributes:{size},priceSuggestion:{amount:9.9,currency:"USD",evidence:notes},stockSuggestion:{quantity:i?33:34,evidence:notes}}))}}};
   }
   return json({state:"editing",messageId:mid,draft});
  }
  return json({code:"NOT_FOUND"},404);
 });
 await page.goto("/workbench/ai/chat/"+(start==="new"?"new":id));
 const input=page.getByRole("textbox",{name:"需求",exact:true});
 await expect(input).toBeEditable();
 const pick=page.getByLabel("选择商品照片");
 await expect(pick).toBeEnabled();
 const productPicker=page.getByRole("button",{name:"商品图片",exact:true});
 const sendNotice=page.getByText(photoSendDisclosure,{exact:true});
 await expect(productPicker).toBeEnabled();
 await expect(page.getByText("商品图上传后可通过链接访问。",{exact:true})).toHaveCount(0);
 await expect(sendNotice).toHaveCount(0);
 await expect(page.getByRole("button",{name:"发送并整理商品"})).toHaveCount(0);
 await expect(page.getByText(priorPhotoParagraph,{exact:false})).toHaveCount(0);
 await pick.setInputFiles([0,1,2].map(i=>({name:i+".png",mimeType:"image/png",buffer:Buffer.concat([png,Buffer.from([i])])})));
 const referencePicker=page.getByRole("button",{name:"附资料截图",exact:true});
 await expect(referencePicker).toHaveAccessibleDescription("仅作资料，不进商品图库。");
 await expect(page.getByText("仅作资料，不进商品图库。",{exact:true})).toBeVisible();
 await page.getByLabel("附加私有资料截图").setInputFiles({name:"reference.png",mimeType:"image/png",buffer:png});
 const send=page.getByRole("button",{name:"发送并整理商品"});
 await expect(send).toBeEnabled();
 await input.fill("字".repeat(1400));
 await expect(send).toBeDisabled();
 await expect(sendNotice).toHaveCount(0);
 await expect(page.getByText("商品资料较长，请精简到 4096 字节以内。")).toBeVisible();
 await input.fill(notes);
 await expect(send).toBeEnabled();
 await expect(sendNotice).toHaveCount(0);
 await expect(page.getByText(priorPhotoParagraph,{exact:false})).toHaveCount(0);
 await expect(page.getByText("仅作资料",{exact:true})).toBeVisible();
 await expect(send).not.toHaveAccessibleDescription(photoSendDisclosure);
 await expect(input).not.toHaveAccessibleDescription(photoSendDisclosure);
 await expect(page.getByRole("dialog")).toHaveCount(0);
 expect(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth)).toBe(true);
 await page.screenshot({path:info.outputPath("photo-composer-before-send.png")});
 await expect(page.getByRole("button",{name:"添加自有商品"})).toHaveCount(0);
 expect(writes).toEqual([]);
 if(start==="new")await send.click();else await input.press("Enter");
 await expect(page.getByRole("button",{name:"确认采用"})).toBeVisible({timeout:15000});
 await expect(sendNotice).toHaveCount(0);
 await expect(page.getByRole("dialog")).toHaveCount(0);
 await expect(page.getByRole("cell",{name:"USD 9.90",exact:true})).toHaveCount(3);
 await expect(page.getByRole("textbox",{name:"补充商品资料"})).toHaveValue("");
 await expect(page.getByRole("textbox")).toHaveCount(1);
 await expect(page.getByRole("region",{name:"商品资料摘要"}).getByRole("img")).toHaveCount(3);
 expect(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth)).toBe(true);
 await expect(page.getByRole("button",{name:"确认采用"})).toBeInViewport();
 await page.screenshot({path:info.outputPath("summary.png")});
 await page.reload();
 await expect(page.getByText("Leopard Slippers")).toBeVisible();
 await expect(page.getByText(/已有居家环境展示/)).toBeVisible();
 await expect(input).toHaveValue("");
 await expect(page.getByRole("textbox",{name:"补充商品资料"})).toHaveCount(0);
 expect(writes).toEqual([...(start==="new"?[path]:[]),own,...Array(3).fill("/api/workbench/collections/media"),...Array(2).fill(own+"/"+mid+"/proposal")]);
 await page.getByRole("button",{name:"确认采用"}).click();
 await expect(page.getByRole("textbox")).toHaveCount(1);
 await expect(page.getByRole("button",{name:"保存到我的数据"})).toBeDisabled();
 await page.getByRole("button",{name:"生成新编码"}).click();
 await expect(page.getByText("SM-"+mid.slice(0,8).toUpperCase()+"-3")).toBeVisible();
 await expect(page.getByRole("region",{name:"商品资料摘要"}).locator("form")).toHaveCount(0);
 await page.screenshot({path:info.outputPath("confirmed.png")});
 await page.getByRole("button",{name:"保存到我的数据"}).click();
 const link=page.getByRole("link",{name:"查看自有商品"});
 await expect(link).toHaveAttribute("href","/workbench/data/mine/own/"+saved.itemId);
 expect(writes.slice(-3)).toEqual([own+"/"+mid+"/proposal",own+"/"+mid+"/proposal",own+"/"+mid]);
 writes.splice(0);
 await page.reload();
 await expect(link).toHaveAttribute("href","/workbench/data/mine/own/"+saved.itemId);
 expect(writes).toEqual([]);
});

for(const width of [390,1440])for(const [label,fields,choiceRoute,count] of [
  ["标题",{title:true},"pending",0],
  ["标题",{title:true},"planned",0],
  ["描述",{description:true},"native",0],
  ["卖点",{sellingPoints:true},"native",5],
  ["组合文案",{title:true,description:true,sellingPoints:true},"direct",3],
  ["组合文案",{title:true,description:true},"direct",0],
] as const){
  const applied=choiceRoute!=="pending";
  test("returns to the original Chat for "+label+" "+choiceRoute+" "+count+" at "+width+"px without sending",async({page,context,baseURL})=>{
    test.setTimeout(120_000);
    const origin=baseURL!, at="2026-12-15T00:00:00Z";
    const id=(n:number)=>"550e8400-e29b-41d4-a716-44665544000"+n;
    const conversation=id(1),taskId=id(2),message=id(3),product=id(4);
    const draft="请再精简一点";
    const subject={kind:"own_product",id:product,catalogVersion:"7",publicationId:"original"};
    const current=applied?{...subject,catalogVersion:"8",publicationId:"review:approved"}:subject;
    const task={id:taskId,conversationId:conversation,proposalId:id(5),kind:"product.content.localize",agentRunId:id(6),
      chatOrigin:{messageId:message,before:2,...(applied?{appliedContent:{subject:current,route:choiceRoute,sellingPointsCount:count||undefined}}:{resumeOwnTitle:true})},
      title:"修改"+label,goalSummary:"合成"+label,createdAt:at,
      projectionAvailable:true,canStart:false,canReconcile:false,canResume:false,canReview:!applied,
      ...(applied?{state:"COMPLETED",reviewId:id(8),reviewState:"applied"}:{state:"WAITING_CONFIRMATION"}),
      productDetailsAvailable:true,taskSelection:{subject,capability:"product.content.localize",parameters:{...fields,targetLanguage:choiceRoute==="direct"?"de-DE":"en-US"}}};
    const writes:string[]=[];
    let changed=false;
    await signIn(context,origin);
    await page.setViewportSize({width,height:900});
    await page.route("**/*",route=>{
      const req=route.request(),url=new URL(req.url());
      if(url.origin!==origin)return route.abort();
      if(!url.pathname.startsWith("/api/"))return route.continue();
      if(req.method()!=="GET")writes.push(url.pathname);
      const json=(json:unknown)=>route.fulfill({json});
      if(url.pathname==="/api/workbench/context")return json({
        user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",selectionRequired:false,
        aiWorkbenchAvailable:true,aiWorkbenchPlanningReadiness:"AVAILABLE",aiWorkbenchExecutionReadiness:"AVAILABLE",aiWorkbenchExecutionKind:"product.content.localize",
        organizations:[{id:"org",name:"合成企业",roles:["listingkit_admin"],permissions:["workbench.chat.read","workbench.chat.use","workbench.task.read","workbench.collection.read"],
          capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}],
      });
      if(url.pathname==="/api/workbench/tasks/"+taskId)return json({task});
      if(url.pathname==="/api/workbench/chat/conversations/"+conversation)return json({
        conversation:{ID:conversation,Scope:{OrganizationID:"org",ActorID:"user"},Title:"商品文案",Favorite:false,Archived:false,
          MetadataRevision:1,NextSequence:3,CreatedAt:at,UpdatedAt:at,businessScope:{version:"workbench-scope-v1",kind:"general"}},
        messages:[{ID:message,ConversationID:conversation,Sequence:1,Author:"USER",Content:"请优化"+label,CreatedAt:at}],
        proposals:[],before:"",directProductContentPurposes:choiceRoute==="direct"?["product.content.combined"]:
          label==="标题"&&width===1440?["product.content.title"]:undefined,
        nativeDescriptionAvailable:label==="描述"?true:undefined,nativeSellingPointsAvailable:label==="卖点"?true:undefined,
      });
      if(url.pathname==="/api/workbench/chat/subjects/own_product/"+product)return json({subject:changed?{...current,catalogVersion:"9"}:current,productKey:"sample"});
      return route.fulfill({json:{code:"NOT_FOUND"},status:404});
    });
    const path="/workbench/ai/tasks/"+taskId;
    await page.goto(path);
    const revise=page.getByRole("link",{name:applied?"按已采用版本继续改"+label:"回到会话继续改标题"});
    await expect(revise).toBeVisible({timeout:30_000});
    await page.evaluate(({conversation,draft,id})=>sessionStorage.setItem("ai-workbench:conversation-draft:"+JSON.stringify(["user","org",conversation]),JSON.stringify({id,text:draft})),{conversation,draft,id:id(7)});
    await revise.click();
    const chosen=page.getByText(applied?new RegExp("已采用"+label+"的商品 · 版本 8"):/自有商品 · 版本 7/);
    await expect(chosen).toBeVisible({timeout:30_000});
    const input=page.getByRole("textbox",{name:"需求",exact:true});
    await expect(input).toHaveValue(draft);
    await expect(input).toBeFocused();
    await expect(page.getByRole("button",{name:width===1440||label!=="标题"?"发送消息":"生成文案方案",exact:true})).toBeEnabled();
    if(width===1440&&label==="标题")await expect(page.getByRole("button",{name:"直接准备标题方案"})).toBeEnabled();
    if(count)await expect(page.getByRole("textbox",{name:/卖点条数/})).toHaveValue(String(count));
    if(choiceRoute==="direct"&&!count)await expect(page.getByRole("button",{name:"直接准备内容方案"})).toBeEnabled();
    expect(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth)).toBe(true);
    await page.reload();
    await expect(page.getByText(/请重新选择商品/)).toBeVisible({timeout:30_000});
    await expect(chosen).toHaveCount(0);
    await page.goto(path);
    await page.getByRole("link",{name:"查看原消息"}).click();
    await expect(page.getByRole("region",{name:"任务原消息"})).toContainText("请优化"+label,{timeout:30_000});
    await expect(chosen).toHaveCount(0);
    changed=true;
    await page.goto(path);
    await revise.click();
    await expect(page.getByText("商品资料已更新，请重新选择商品。")).toBeVisible({timeout:30_000});
    await expect(input).toHaveValue(draft);
    await expect(chosen).toHaveCount(0);
    expect(writes).toEqual([]);
  });
}

for (const width of [390,1440]) for(const mode of ["edit and apply","reject","natural revision","previous version","combined restoration","cross version"]) {
  const cross=mode==="cross version",combined=cross||mode==="combined restoration";
  const reject=mode==="reject", previous=combined||mode==="previous version", natural=mode==="natural revision"||previous;
  test(`reviews one whole copy in its original Chat reply at ${width}px ${mode}`,async ({page,context,baseURL},testInfo)=>{
    test.setTimeout(120_000);
    const origin=baseURL!, at="2026-12-15T00:00:00Z";
    const id=(n:number)=>"550e8400-e29b-41d4-a716-44665544"+String(n).padStart(4,"0");
    const conversation=id(1),taskId=id(2),messageId=id(3),product=id(4),proposalId=id(5),runId=id(6),assistantMessageId=id(7);
    const original=contentProposalFixture(),reviewId=original.proposal_id;
    const childId=id(0);
    const drafts=new Map<string,ReviewDraftView>();
    let childState="pending";
    const fresh="600 ml Fassungsvermögen";
    const restoredPoints=[{field:"selling_points",value:JSON.stringify([cross?fresh:"Füllmenge 600 ml","Edelstahl"])}];
    const single={targetLanguage:"de-DE",sellingPoints:true};
    const generated={assistantMessageId:id(11),taskId:id(12),reviewId:id(13),revision:"1",baseVersion:"2",basePublicationId:"adopted",targets:{positions:[1]}};
    original.content.after[0].value="Edelstahlflasche · 600 ml";
    original.content.after[1].value="Trinkflasche aus Edelstahl für unterwegs.";
    const selection={targetLanguage:"de-DE",title:true,description:true,sellingPoints:true};
    const points={field:"selling_points",value:JSON.stringify(["600 ml","Edelstahl"])};
    let revisionRequest:unknown;
    const targets=combined?{title:true,positions:[1]}:{positions:[1]};
    const follow=cross?"标题用第一版，第一条卖点用刚才的新建议，其他不变":combined?"标题和第一条卖点换回上版，其他内容保留":previous?"把第一条换回来":"第二条写得更自然一点";
    if(previous)await page.addInitScript(()=>{
      Object.defineProperty(navigator,"clipboard",{value:{writeText:async(value:string)=>{document.documentElement.dataset.copied=value}}});
    });
    const plain={state:"COMPLETE",sourceSequence:cross?5:3,plainReply:"chat-plain-reply-v2",userMessageId:id(8),assistantMessageId:id(9)};
    let answered=false;
    const before=[...original.content.before,{...points,value:previous?JSON.stringify(["Füllmenge 600 ml","Metall"]):"[]"}],initial=[...original.content.after,points];
    const subject={kind:"own_product",id:product,catalogVersion:"1",publicationId:"publication"};
    const current={...subject,catalogVersion:"2",publicationId:"adopted"};
    const link={taskId,proposalId,assistantMessageId};
    const writes:string[]=[];
    const confirmation=Promise.withResolvers<void>();
    let confirmed=reject, running=!reject, reviewReads=0, progressReads=0;
    let submitted=false, state="pending", revision=1, after=initial;
    const decisions:unknown[]=[];
    const task=()=>({id:taskId,conversationId:conversation,proposalId,kind:"product.content.localize",agentRunId:runId,
      chatOrigin:{messageId,before:2,...(state==="applied"&&{appliedContent:{subject:current,route:"direct",sellingPointsCount:2}})},
      title:"组合文案",goalSummary:"合成商品",createdAt:at,projectionAvailable:true,canStart:false,canReconcile:false,canResume:false,
      state:state==="applied"?"COMPLETED":"WAITING_CONFIRMATION",canReview:!submitted,...(submitted&&{reviewId,reviewState:state}),
      productDetailsAvailable:true,productKey:original.input.product_key,taskSelection:{subject,capability:"product.content.localize",parameters:selection}});
    const review=()=>({...original,owner:"user",state,revision:String(revision),content:{selection,before,after,decisions},
      execution:{...original.execution,ContentSelection:selection,runId,scope:{OrganizationID:"org",ActorID:"user"},
        binding:{...original.execution.binding,ContextKind:"own_product",ContextID:product}},
      ...(state==="applied"&&{apply_receipt:{proposal_id:reviewId,revision:String(revision),product_version:"2",publication_id:"adopted",actor:"user",at}})});
    await signIn(context,origin);
    await page.setViewportSize({width,height:900});
    await page.route("**/*",async route=>{
      const req=route.request(),url=new URL(req.url()),path=url.pathname;
      if(url.origin!==origin)return route.abort();
      if(!path.startsWith("/api/"))return route.continue();
      const json=(json:unknown)=>route.fulfill({json});
      const taskPath="/api/workbench/tasks/"+taskId,reviewPath="/api/product/text-proposals/"+reviewId;
      const childPath="/api/product/text-proposals/"+childId;
      if(req.method()==="POST"&&[reviewPath,childPath,"/api/product/text-proposals/"+generated.reviewId].includes(path.slice(0,-6))&&path.endsWith("/draft")){
        const input=reviewDraftInputSchema.parse(req.postDataJSON());
        const target=JSON.stringify([path,input.product_key,input.base_version,input.expected_revision,input.expected_state]);
        const current=drafts.get(target)??{draft_version:"0"};
        if(input.action==="read")return json(current);
        expect(input.draft_version).toBe(current.draft_version);
        const draft={draft_version:String(Number(current.draft_version)+1),mutation_id:input.mutation_id,
          ...(input.action==="save"?{scope:input.scope,values:input.values}:{})};
        drafts.set(target,draft);
        return json(draft);
      }
      if(previous&&path===taskPath+"/restore-copy"&&req.method()==="POST"){
        expect(req.postDataJSON()).toEqual({conversationId:conversation,assistantMessageId,reviewId,revision:String(revision),
          productVersion:"2",publicationId:"adopted",targets,...(cross&&{generated})});
        expect(req.headers()["idempotency-key"]).toBeTruthy();
        writes.push("restore-1");
        return json({reviewId:childId});
      }
      if(previous&&path.startsWith(childPath)){
        if(req.method()==="POST"&&path===childPath+"/decisions"){
          expect(req.postDataJSON()).toEqual({action:"accept",expected_revision:"1"});
          writes.push("accept-restored");childState="accepted";
        }else if(req.method()==="POST"&&path===childPath+"/apply"){
          expect(req.postDataJSON()).toEqual({expected_revision:"2"});
          writes.push("apply-restored");childState="applied";
        }else expect(req.method()).toBe("GET");
        const restored=childState==="applied";
        const result=combined?[before[0],...restoredPoints]:restoredPoints;
        return json({...original,proposal_id:childId,owner:"user",state:childState,revision:childState==="pending"?"1":"2",
          input:{...original.input,base_version:"2"},execution:undefined,execution_mode:undefined,selling_point_position:combined?undefined:1,
          restored_from:{proposal_id:reviewId,revision:String(revision),product_version:"2",publication_id:"adopted",task_id:taskId,
            assistant_message_id:assistantMessageId,conversation_id:conversation,targets,...(cross&&{generated})},
          content:{selection:{targetLanguage:"de-DE",sellingPoints:true,...(combined&&{title:true})},before:combined?[after[0],points]:[points],after:result,
            decisions:childState==="pending"?[]:[{action:"accept",revision:2,actor:"user",before:result,after:result,at}]},
          ...(restored&&{apply_receipt:{proposal_id:childId,revision:"2",product_version:"3",publication_id:"restored",actor:"user",at}})});
      }
      if(req.method()!=="GET"){
        if(path==="/api/workbench/chat/conversations/"+conversation+"/proposals/"+proposalId+"/confirm"){
          writes.push("confirm");confirmed=true;
          await confirmation.promise;
          return json({task:{...task(),state:"RUNNING",canReview:false},replay:false});
        }
        if(path==="/api/workbench/chat/conversations/"+conversation+"/messages"){
          if(natural&&req.postDataJSON().plainReply){
            expect(req.postDataJSON()).toEqual({content:follow,plainReply:plain.plainReply});
            writes.push("ordinary");answered=true;
            return json(plain);
          }
          writes.push("revise");
          revisionRequest=req.postDataJSON();
          return json({state:"COMPLETE"});
        }
        if(path===taskPath+"/review"){
          writes.push("submit");submitted=true;
          return json({task:task(),replay:false});
        }
        if(path===reviewPath+"/decisions"){
          const {action,content,expected_revision}=req.postDataJSON();
          writes.push(action+"-"+expected_revision);
          const previous=after;
          if(action==="edit")after=content;
          decisions.push({action,revision:++revision,actor:"user",before:previous,after,at});
          state=action==="accept"?"accepted":action==="reject"?"rejected":"pending";
          return json(review());
        }
        if(path===reviewPath+"/apply"){
          writes.push("apply-"+req.postDataJSON().expected_revision);state="applied";
          return json(review());
        }
        writes.push(path);
        return route.abort();
      }
      if(path==="/api/workbench/context")return json({
        user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",selectionRequired:false,
        aiWorkbenchAvailable:true,aiWorkbenchPlanningReadiness:"AVAILABLE",aiWorkbenchExecutionReadiness:"AVAILABLE",aiWorkbenchExecutionKind:"product.content.localize",
        organizations:[{id:"org",name:"合成企业",roles:["listingkit_admin"],permissions:["workbench.chat.read","workbench.chat.use","workbench.task.read","workbench.collection.read","workbench.agent.use","local_agent.write","listingkit.admin.write"],
          capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}]});
      if(cross&&path==="/api/workbench/tasks/"+generated.taskId)return json({task:{...task(),
        id:generated.taskId,proposalId:id(14),agentRunId:id(15),reviewId:generated.reviewId,chatOrigin:{messageId:id(10),before:4},
        state:"WAITING_CONFIRMATION",reviewState:"pending",canReview:false,
        taskSelection:{...task().taskSelection,subject:current,parameters:single}}});
      if(cross&&path==="/api/product/text-proposals/"+generated.reviewId)return json({...original,owner:"user",
        proposal_id:generated.reviewId,selling_point_position:1,input:{...original.input,base_version:"2"},
        content:{selection:single,before:[points],after:restoredPoints,decisions:[]},
        execution:{...review().execution,runId:id(15),requestKey:id(15),ContentSelection:single,
          binding:{...review().execution.binding,CatalogVersion:"2",PublicationID:"adopted"}}});
      if(path===taskPath){
        if(running){progressReads++;running=false}
        return json({task:task()});
      }
      if(path===reviewPath){reviewReads++;return json(review())}
      if(path==="/api/workbench/chat/subjects/own_product/"+product)return json({subject:current,productKey:original.input.product_key});
      if(path==="/api/workbench/chat/conversations/"+conversation)return json({
        conversation:{ID:conversation,Scope:{OrganizationID:"org",ActorID:"user"},Title:"商品文案",Favorite:false,Archived:false,
          MetadataRevision:1,NextSequence:answered?plain.sourceSequence+2:3,CreatedAt:at,UpdatedAt:at,businessScope:{version:"workbench-scope-v1",kind:"general"}},
        plainReplyAvailable:natural,
        messages:[{ID:messageId,ConversationID:conversation,Sequence:1,Author:"USER",Content:"请写一份德文文案",CreatedAt:at},
          {ID:assistantMessageId,ConversationID:conversation,Sequence:2,Author:"ASSISTANT",Content:"已准备商品文案",CreatedAt:at},
          ...(cross&&answered?[{ID:id(10),ConversationID:conversation,Sequence:3,Author:"USER",Content:"重写第一条卖点",CreatedAt:at},
            {ID:generated.assistantMessageId,ConversationID:conversation,Sequence:4,Author:"ASSISTANT",Content:"已送审",CreatedAt:at}]:[]),
          ...(answered?[{ID:plain.userMessageId,ConversationID:conversation,Sequence:plain.sourceSequence,Author:"USER",Content:follow,CreatedAt:at,revisionHint:combined?"clarify":previous?"previous-point-1":"point-2"},
            {ID:plain.assistantMessageId,ConversationID:conversation,Sequence:plain.sourceSequence+1,Author:"ASSISTANT",Content:combined?"请确认需要换回上版的内容。":previous?"请核对两版的第一条卖点。":"请核对原文和修改范围。",ordinaryReply:true,CreatedAt:at}]:[])],
        proposals:reject?[]:[{id:proposalId,digest:"a".repeat(64),kind:"product.content.localize",goalSummary:"准备商品文案",
          sourceSequence:1,humanReviewRequired:true,detailsAvailable:true,executionProfileReady:true,executionAuthorized:true,titleProfileReady:false,
          taskSelection:task().taskSelection,confirmedTaskId:confirmed?taskId:undefined}],before:"",
        directProductContentPurposes:["product.content.combined","product.content.selling_points"],
        ...(!confirmed?{}:running?{contentProgressLinks:[{...link,summary:{parameters:selection,state:"RUNNING"}}]}:
          submitted?{contentReviewLinks:[{...link,reviewId,summary:{parameters:selection,
            state:state==="applied"||state==="rejected"?"COMPLETED":"WAITING_CONFIRMATION",reviewState:state,
            ...(state==="applied"?{versionChange:{before:subject,after:current}}:{}),
            title:after[0].value,description:after[1].value,firstSellingPoint:"600 ml",sellingPointsCount:2}},
            ...(cross&&answered?[{assistantMessageId:generated.assistantMessageId,taskId:generated.taskId,reviewId:generated.reviewId,proposalId:id(14),
              summary:{parameters:single,state:"WAITING_CONFIRMATION",reviewState:"pending",sellingPointPosition:1,revisedSellingPoint:fresh,sellingPointsCount:2}}]:[])]}:
          {contentSubmissionLinks:[{...link,summary:{parameters:selection,state:"WAITING_CONFIRMATION"}}]})});
      return route.fulfill({json:{code:"NOT_FOUND"},status:404});
    });
    await page.goto("/workbench/ai/chat/"+conversation);
    const text=page.getByRole("textbox",{name:"需求",exact:true});
    const status=page.getByRole("region",{name:"商品文案进展"});
    if(!reject){
      await page.getByRole("button",{name:"确认并创建任务"}).click();
      await expect(page.getByText("正在确认任务…")).toBeVisible();
      await expect(status.getByText("生成中")).toBeVisible();
      await status.scrollIntoViewIfNeeded();
      await page.screenshot({path:testInfo.outputPath("running.png")});
      confirmation.resolve();
    }
    await expect(status.getByText("已生成，待送审")).toBeVisible({timeout:30_000});
    if(!reject){
      const details=page.getByText("查看已确认的执行方案",{exact:true});
      await expect(details).toBeVisible();
      await expect(page.getByRole("link",{name:"查看已确认任务"})).toHaveCount(0);
      await details.click();
      await expect(page.getByRole("link",{name:"查看已确认任务"})).toBeVisible();
      await details.click();
    }
    expect(progressReads).toBe(reject?0:1);
    expect(reviewReads).toBe(0);
    await text.fill("请再精简一点");
    await page.getByRole("button",{name:"查看待送审文案"}).click();
    expect(writes).toEqual(reject?[]:["confirm"]);
    await page.getByRole("button",{name:"提交建议供人工审核"}).click();
    const card=page.getByRole("region",{name:"商品建议审核"});
    await expect(card.getByText("Original description")).toBeVisible();
    await expect(card.getByText("Edelstahl",{exact:true})).toBeVisible();
    await expect(card.getByText(original.content.after[0].value)).toBeVisible();
    expect(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth)).toBe(true);
    if(reject){
      await card.getByRole("button",{name:"拒绝提案"}).click();
      await expect(card.getByText("已拒绝",{exact:true})).toBeVisible();
      await expect(card.getByRole("button",{name:/应用到标准商品|继续改/})).toHaveCount(0);
      await card.getByRole("button",{name:"收起商品建议"}).click();
      await expect(status.getByText("已拒绝")).toBeVisible();
      const seen=reviewReads;
      await page.reload();
      await expect(status.getByText("已拒绝")).toBeVisible();
      expect(reviewReads).toBe(seen);
      expect(writes).toEqual(["submit","reject-1"]);
      return;
    }
    await card.getByRole("button",{name:"编辑内容"}).click();
    await card.getByLabel("修改范围").selectOption("point-2");
    await expect(card.getByLabel("编辑描述")).toHaveCount(0);
    const second=card.getByLabel("编辑第 2 条卖点");
    if(previous){
      const restore=card.getByRole("button",{name:"填入修改前的商品文字"});
      await restore.click();
      await expect(second).toHaveValue("Metall");
      await expect(restore).toBeDisabled();
      await card.getByLabel("本次编辑差异").evaluate(node=>node.scrollIntoView({block:"center"}));
      await page.screenshot({path:testInfo.outputPath("restore-draft.png")});
      expect(writes).toEqual(["confirm","submit"]);
    }
    await second.fill("Aus rostfreiem Edelstahl");
    const changes=card.getByLabel("本次编辑差异");
    await expect(changes.getByText("第 1 条 · 未变")).toBeVisible();
    await expect(changes.getByText("第 2 条 · 已修改")).toBeVisible();
    await expect(changes.getByText("Edelstahl",{exact:true})).toBeVisible();
    await expect(changes.getByText("Aus rostfreiem Edelstahl")).toBeVisible();
    await changes.evaluate(element=>element.scrollIntoView({block:"center"}));
    await page.screenshot({path:testInfo.outputPath("point-diff.png")});
    await card.getByRole("button",{name:"取消编辑"}).click();
    await card.getByRole("button",{name:"编辑内容"}).click();
    await card.getByLabel("修改范围").selectOption("description");
    await card.getByLabel("编辑描述").fill("Edelstahlflasche mit 600 ml.");
    await card.getByRole("button",{name:"保存为待审核提案"}).click();
    await expect(card.getByRole("region",{name:"描述修改"}).getByText("Edelstahlflasche mit 600 ml.")).toBeVisible();
    await card.getByText("查看本次编辑差异").click();
    await expect(card.getByLabel("本次编辑差异").getByText(original.content.after[1].value)).toBeVisible();
    await card.getByText("查看本次编辑差异").click();
    expect(after).toEqual([initial[0],{field:"description",value:"Edelstahlflasche mit 600 ml."},points]);
    await card.getByText("查看原始内容建议").click();
    await expect(card.getByRole("region",{name:"描述修改"}).getByText(original.content.after[1].value)).toBeVisible();
    await expect(card.getByRole("button",{name:"应用到标准商品"})).toHaveCount(0);
    await page.screenshot({path:testInfo.outputPath("edited-comparison.png")});
    await card.getByRole("button",{name:"收起商品建议"}).click();
    await expect(status.getByText("待审核")).toBeVisible();
    await expect(status.getByText("Edelstahlflasche mit 600 ml.")).toBeVisible();
    await expect(status.getByText("卖点 · 2 条")).toBeVisible();
    await expect(status.getByText(original.content.after[1].value)).toHaveCount(0);
    await status.getByRole("button",{name:"查看商品建议"}).click();
    await card.getByRole("button",{name:"接受提案"}).click();
    await expect(card.getByRole("button",{name:"应用到标准商品"})).toBeEnabled();
    await card.getByRole("button",{name:"收起商品建议"}).click();
    await expect(status.getByText("已接受，待应用")).toBeVisible();
    await status.getByRole("button",{name:"查看商品建议"}).click();
    await card.getByRole("button",{name:"应用到标准商品"}).click();
    expect(writes).toEqual(["confirm","submit","edit-1","accept-2"]);
    await page.getByRole("dialog").getByRole("button",{name:"确认应用"}).click();
    await expect(card.getByRole("button",{name:"继续改组合文案"})).toBeVisible();
    await card.getByRole("button",{name:"收起商品建议"}).click();
    // A history recheck replaces the summary. Reacquire it for the screenshot
    // without ever replaying the decision, application or collapse.
    await expect(async()=>{
      await status.scrollIntoViewIfNeeded({timeout:2_000});
      await expect(status).toBeInViewport({timeout:2_000});
    }).toPass({timeout:10_000});
    await expect(status.getByText("已应用",{exact:true})).toBeVisible();
    await expect(status.getByText("Edelstahlflasche mit 600 ml.")).toBeVisible();
    await page.screenshot({path:testInfo.outputPath("summary.png")});
    if(previous){
      await page.getByRole("button",{name:"查看版本 1 → 2 的差异"}).click();
      const panel=page.getByRole("region",{name:"上版文案核对"});
      await expect(panel.getByText("Füllmenge 600 ml",{exact:true})).toBeVisible();
      await expect(panel.getByText("Metall",{exact:true})).toBeVisible();
      await panel.getByText("Metall",{exact:true}).evaluate(node=>node.scrollIntoView({block:"center"}));
      await page.screenshot({path:testInfo.outputPath("history.png")});
      await page.getByRole("button",{name:"收起版本 1 → 2 的差异"}).click();
      await expect(text).toHaveValue("请再精简一点");
    }
    if(natural){
      await text.fill(follow);
      await page.getByRole("button",{name:"发送消息",exact:true}).click();
      const offer=page.getByRole("region",{name:"核对续改"});
      if(previous){
        if(cross){
          await offer.getByRole("button",{name:"选择上版内容"}).click();
          await offer.getByRole("button",{name:"跨版本选择"}).click();
          const send=offer.getByRole("button",{name:"组合送审"});
          await offer.getByLabel("第 1 条卖点取自").selectOption("generated");
          await expect(send).toBeDisabled();
          await offer.getByLabel("标题取自").selectOption("1");
          await expect(offer.getByText(fresh,{exact:true})).toBeVisible();
          await expect(offer.getByLabel("描述取自")).toHaveValue("");
          await expect(offer.getByLabel("第 2 条卖点取自")).toHaveValue("");
          await offer.evaluate(node=>node.scrollIntoView({block:"center"}));
          expect(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth)).toBe(true);
          await page.screenshot({path:testInfo.outputPath("select-copy.png"),animations:"disabled"});
          expect(writes.slice(6)).toEqual([]);
          await send.click();
        }else if(combined){
          await offer.getByRole("button",{name:"选择上版内容"}).click();
          const send=offer.getByRole("button",{name:"恢复所选内容并送审"});
          await expect(send).toBeDisabled();
          await offer.getByRole("checkbox",{name:"标题",exact:true}).check();
          await offer.getByRole("checkbox",{name:"第 1 条卖点"}).check();
          await expect(offer.getByRole("checkbox",{name:"描述",exact:true})).not.toBeChecked();
          await expect(offer.getByRole("checkbox",{name:"第 2 条卖点"})).not.toBeChecked();
          await send.evaluate(node=>node.scrollIntoView({block:"center"}));
          expect(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth)).toBe(true);
          await page.screenshot({path:testInfo.outputPath("select-copy.png")});
          expect(writes.slice(6)).toEqual([]);
          await send.click();
        }else{
        await expect(offer.getByText("Füllmenge 600 ml",{exact:true})).toBeVisible();
        await page.reload();
        await expect(offer.getByText("版本 1 → 2 · de-DE")).toBeVisible();
        await expect(offer.getByText("600 ml",{exact:true})).toBeVisible();
        await expect(offer.getByText("Metall")).toHaveCount(0);
        await expect(offer.getByRole("button",{name:"带入本次修改"})).toHaveCount(0);
        await offer.getByRole("button",{name:"复制上版文字"}).click();
        await expect(page.locator("html")).toHaveAttribute("data-copied","Füllmenge 600 ml");
        await expect(text).toHaveValue("");
        await offer.evaluate(node=>node.scrollIntoView({block:"center"}));
        expect(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth)).toBe(true);
        await page.screenshot({path:testInfo.outputPath("previous.png")});
        expect(writes).toEqual(["confirm","submit","edit-1","accept-2","apply-3","ordinary"]);
        await offer.getByRole("button",{name:"将第 1 条换回上版并送审"}).click();
        }
        const restored=page.getByRole("region",{name:cross?"组合文案建议":combined?"恢复文案建议":"恢复卖点建议"});
        await expect(restored.getByRole("button",{name:"接受提案"})).toBeVisible();
        await page.reload();
        if(combined){
          await expect(restored.getByRole("region",{name:"标题修改"}).getByText(before[0].value,{exact:true})).toBeVisible();
          await expect(restored.getByRole("region",{name:"描述修改"})).toHaveCount(0);
          await restored.getByRole("button",{name:"编辑内容"}).click();
          await expect(restored.getByLabel("编辑标题")).toBeVisible();
          const editing=restored.getByLabel("编辑第 1 条卖点");
          await editing.fill("Vorläufige Fassung");
          await page.evaluate(()=>window.dispatchEvent(new Event("blur")));
          await expect(editing).toHaveCount(0);
          await page.evaluate(()=>window.dispatchEvent(new Event("focus")));
          await expect(editing).toHaveValue("Vorläufige Fassung");
          await expect(restored.getByLabel("编辑第 2 条卖点")).toHaveCount(0);
          await expect(restored.getByLabel("编辑描述")).toHaveCount(0);
          await restored.getByRole("button",{name:"取消编辑"}).click();
        }
        await expect(restored.getByText("第 2 条 · 未变")).toBeVisible();
        await expect(restored.getByText("Edelstahl",{exact:true})).toBeVisible();
        if(cross){
          await expect(restored.getByText("待审建议 · 第 1 条卖点")).toBeVisible();
          await expect(restored.getByText("上版 · 标题")).toBeVisible();
        }
        await expect(restored.getByText(cross?fresh:"Füllmenge 600 ml",{exact:true})).toBeVisible();
        await restored.getByText("第 1 条 · 已修改").evaluate(node=>node.scrollIntoView({block:"center"}));
        await page.screenshot({path:testInfo.outputPath("pending-restoration.png")});
        expect(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth)).toBe(true);
        await restored.getByRole("button",{name:"接受提案"}).click();
        await restored.getByRole("button",{name:"应用到标准商品"}).click();
        expect(writes.slice(6)).toEqual(["restore-1","accept-restored"]);
        if(combined){
          await expect(page.getByRole("dialog").getByText(/标题、第 1 条卖点/)).toBeVisible();
          await page.screenshot({path:testInfo.outputPath("confirm-copy.png"),animations:"disabled"});
        }
        await page.getByRole("dialog").getByRole("button",{name:"确认应用"}).click();
        await expect(restored.getByText("已应用",{exact:true})).toBeVisible();
        if(cross){
          await expect(restored.getByText("本次组合基于版本 2，上版为版本 1。")).toBeVisible();
          await expect(restored.getByRole("region",{name:"应用回执"}).getByText("3",{exact:true})).toBeVisible();
        }
        await restored.getByText("已应用",{exact:true}).evaluate(node=>node.scrollIntoView({block:"center"}));
        await page.screenshot({path:testInfo.outputPath("applied-restoration.png")});
        expect(writes.slice(6)).toEqual(["restore-1","accept-restored","apply-restored"]);
        return;
      }
      await expect(offer.getByText("Edelstahl",{exact:true})).toBeVisible();
      await expect(offer.getByText(/版本 2/)).toBeVisible();
      await expect(text).toHaveValue("");
      await page.reload();
      await expect(offer.getByText("只改第 2 条卖点，其他内容保持原样。")).toBeVisible();
      await offer.evaluate(node=>node.scrollIntoView({block:"center"}));
      await page.screenshot({path:testInfo.outputPath("suggestion.png")});
      expect(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth)).toBe(true);
      await offer.getByRole("button",{name:"带入本次修改"}).click();
      await expect(text).toHaveValue(follow);
      await expect(text).toBeFocused();
      await expect(page.getByRole("textbox",{name:/卖点条数/})).toBeDisabled();
      await expect(page.getByText("只改第 2 条卖点，其他内容保持原样。")).toBeVisible();
      await page.screenshot({path:testInfo.outputPath("revised-draft.png")});
      expect(writes).toEqual(["confirm","submit","edit-1","accept-2","apply-3","ordinary"]);
      await page.getByRole("button",{name:"发送消息",exact:true}).click();
      await expect.poll(()=>revisionRequest).toMatchObject({content:follow,revisionTaskId:taskId,requestedSellingPointsCount:2,requestedSellingPointPosition:2,
        taskSelection:{subject:current,parameters:{targetLanguage:"de-DE",sellingPoints:true}}});
      expect(writes).toEqual(["confirm","submit","edit-1","accept-2","apply-3","ordinary","revise"]);
      return;
    }
    await status.getByRole("button",{name:"查看商品建议"}).click();
    await card.getByRole("button",{name:"继续改组合文案"}).click();
    await expect(text).toBeFocused();
    await expect(text).toHaveValue("请再精简一点");
    await expect(page.getByText(/已采用组合文案的商品 · 版本 2/)).toBeVisible();
    await expect(page.getByRole("textbox",{name:/卖点条数/})).toHaveValue("2");
    expect(writes).toEqual(["confirm","submit","edit-1","accept-2","apply-3"]);
    await card.getByLabel("续改范围").selectOption("point-2");
    await card.getByRole("button",{name:"按所选范围继续改"}).click();
    await expect(text).toBeFocused();
    await expect(text).toHaveValue("请再精简一点");
    await expect(page.getByRole("textbox",{name:/卖点条数/})).toBeDisabled();
    await expect(page.getByText("只改第 2 条卖点，其他内容保持原样。")).toBeVisible();
    await text.fill("把第二条写得更自然一些");
    await page.screenshot({path:testInfo.outputPath("target.png")});
    await page.getByRole("button",{name:"发送消息",exact:true}).click();
    await expect.poll(()=>revisionRequest).toMatchObject({content:"把第二条写得更自然一些",revisionTaskId:taskId,requestedSellingPointsCount:2,requestedSellingPointPosition:2,
      taskSelection:{subject:current,parameters:{targetLanguage:"de-DE",sellingPoints:true}}});
    expect(writes).toEqual(["confirm","submit","edit-1","accept-2","apply-3","revise"]);
    expect(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth)).toBe(true);
  });
}

for(const width of [390,1440])test("checks missing content and selects an exact ordinary listing message at "+width+"px",async({page,context,baseURL})=>{
  test.setTimeout(120_000);
  const origin=baseURL!,at="2026-12-23T08:00:00Z",uuid=(n:number)=>"550e8400-e29b-41d4-a716-44665544000"+n;
  const id=uuid(1),product=uuid(2),intake=uuid(3),ordinary=uuid(4),path="/api/workbench/chat/conversations/"+id;
  const writes:string[]=[],listingReads:string[]=[],bindings:unknown[]=[],store=uuid(6);
  let full=false,workState="outstanding",olderReads=0;
  await signIn(context,origin);await page.setViewportSize({width,height:900});
  await page.route("**/*",route=>{
    const request=route.request(),url=new URL(request.url());
    if(url.origin!==origin)return route.abort();
    if(!url.pathname.startsWith("/api/"))return route.continue();
    const json=(value:unknown)=>route.fulfill({json:value});
    if(request.method()==="POST"&&url.pathname===path+"/listing/messages/"+ordinary){
      bindings.push(request.postDataJSON());return json({bound:true,itemId:product,storeId:store,storeName:"合成店铺",
        selectedProduct:{itemId:product,productKey:"tray",boundVersion:"3",currentVersion:"3",title:"Desk tray"}});
    }
    if(request.method()!=="GET"){writes.push(url.pathname);return route.fulfill({status:409,json:{code:"UNEXPECTED_WRITE"}});}
    if(url.pathname==="/api/workbench/context")return json({
      user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",selectionRequired:false,
      aiWorkbenchAvailable:true,aiWorkbenchPlanningReadiness:"AVAILABLE",aiWorkbenchExecutionKind:"product.content.localize",aiWorkbenchExecutionReadiness:"AVAILABLE",
      organizations:[{id:"org",name:"合成企业",roles:["listingkit_admin"],permissions:["workbench.chat.read","workbench.chat.use","workbench.collection.read","workbench.collection.manage","workbench.supply.read","workbench.supply.manage"],
        capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}]});
    if(url.pathname===path)return json({conversation:{ID:id,Scope:{OrganizationID:"org",ActorID:"user"},Title:"商品准备",Favorite:false,Archived:false,MetadataRevision:1,NextSequence:54,
      CreatedAt:at,UpdatedAt:at,businessScope:{version:"workbench-scope-v1",kind:"general"}},
      messages:url.searchParams.get("before")?(olderReads++,[{ID:uuid(7),ConversationID:id,Sequence:1,Author:"USER",Content:"之前给 A 补描述",CreatedAt:at}]):[{ID:intake,ConversationID:id,Sequence:51,Author:"USER",Content:"录入商品",CreatedAt:at,kind:"OWN_PRODUCT_INTAKE"},
        {ID:ordinary,ConversationID:id,Sequence:52,Author:"USER",Content:"确认商品资料",CreatedAt:at,...(bindings.length>0?{listingBound:true}:{listingManualAllowed:true})},
        {ID:uuid(8),ConversationID:id,Sequence:53,Author:"USER",Content:"商品 B 的新方案",CreatedAt:at,listingSuggested:true}],
      proposals:url.searchParams.get("before")?[]:[{id:uuid(9),digest:"a".repeat(64),sourceSequence:53,goalSummary:"商品 B 的新方案",
        detailsAvailable:false,executionAuthorized:false,titleProfileReady:false,humanReviewRequired:true}],
      before:url.searchParams.get("before")?"":"51",ownProductIntakeAvailable:true,messageListingAvailable:true,nativeDescriptionAvailable:true,nativeSellingPointsAvailable:true});
    if(url.pathname===path+"/own-product-intakes/"+intake)return json({state:"saved",messageId:intake,itemId:product,title:"Desk tray"});
    if(url.pathname==="/api/workbench/chat/subjects/own_product/"+product)return json({subject:{kind:"own_product",id:product,publicationId:full?"pub-3":"pub-1",catalogVersion:full?"3":"1"},
      productKey:"tray",...(url.searchParams.get("conversationId")===id&&{gapWorkState:workState}),contentFacts:{titlePresent:true,descriptionPresent:full,sellingPointCount:full?2:0}});
    if(url.pathname.includes("/listing/messages/")){listingReads.push(url.pathname);return json(bindings.length&&url.pathname.endsWith(ordinary)?
      {bound:true,itemId:product,storeId:store,storeName:"合成店铺",selectedProduct:{itemId:product,productKey:"tray",boundVersion:"3",currentVersion:"3",title:"Desk tray"}}:{bound:false});}
    if(url.pathname==="/api/workbench/stores")return json({items:[{id:store,name:"合成店铺",platform:"shopify",region:"US",externalStoreId:"",recordStatus:"active",
      serviceStatus:"pending_activation",serviceStartedAt:null,serviceExpiresAt:null,connectionStatus:"connected",version:1,createdAt:at,updatedAt:at}],pagination:{page:1,pageSize:100,total:1}});
    return route.fulfill({status:404,json:{code:"NOT_FOUND"}});
  });
  await page.goto("/workbench/ai/chat/"+id);
  const inspect=page.getByRole("button",{name:"检查并补齐商品资料"});
  await inspect.click();
  const panel=page.getByRole("region",{name:"商品资料缺项"});
  await expect(panel.getByText("标题：保留已有内容")).toBeVisible();
  const choosePoints=panel.getByRole("button",{name:"补英文卖点"}),refresh=panel.getByRole("button",{name:"重新检查"});
  await expect(choosePoints).toBeDisabled();await expect(panel.getByText(/先从原消息完成审核/)).toBeVisible();
  await page.getByRole("button",{name:"加载更早消息"}).click();await expect.poll(()=>olderReads).toBeGreaterThan(0);
  await expect(choosePoints).toBeDisabled();
  await page.reload();await expect(inspect).toBeVisible({timeout:30_000});await inspect.click();await expect(choosePoints).toBeDisabled();
  workState="clear";await refresh.click();await expect(choosePoints).toBeEnabled();
  await panel.getByRole("button",{name:"补英文卖点"}).click();
  const count=page.getByRole("textbox",{name:"卖点条数（必填）"});
  await expect(count).toHaveValue("");await expect(page.getByRole("button",{name:"发送消息",exact:true})).toBeDisabled();
  await count.fill("2");workState="unverified";
  await page.getByRole("button",{name:"发送消息",exact:true}).click();
  await expect(page.getByText(/原方案或审核状态，本次未发送/)).toBeVisible();await expect(choosePoints).toBeDisabled();
  workState="clear";await refresh.click();await choosePoints.click();await count.fill("2");full=true;
  await page.getByRole("button",{name:"发送消息",exact:true}).click();
  await expect(page.getByText(/商品资料已变化，本次未发送/)).toBeVisible();
  await expect(panel.getByText("资料已齐，无需生成。")).toBeVisible();
  await panel.getByRole("button",{name:"核对 Shopify 草稿"}).click();
  const next=panel.getByRole("button",{name:"从所选消息进入核对"});await expect(next).toBeDisabled();
  await expect(panel.getByLabel("记录所属消息").locator("option")).toHaveCount(2);
  await panel.getByLabel("记录所属消息").selectOption(ordinary);await next.click();
  await expect.poll(()=>listingReads.includes(path+"/listing/messages/"+ordinary)).toBe(true);
  const listing=page.getByRole("region",{name:"核对商品刊登"}),bind=listing.getByRole("button",{name:"核对所选商品"});
  await expect(listing.getByText("已选商品：Desk tray")).toBeVisible();
  await expect(bind).toBeDisabled();await expect(listing.getByLabel("目标店铺")).toHaveValue("");
  expect(bindings).toEqual([]);await listing.getByLabel("目标店铺").selectOption(store);await bind.click();
  await expect.poll(()=>bindings).toEqual([{itemId:product,storeId:store}]);
  expect(listingReads).not.toContain(path+"/listing/messages/"+intake);
  expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
  await page.reload();await expect(inspect).toBeVisible({timeout:30_000});await inspect.click();
  await expect(panel.getByText("资料已齐，无需生成。")).toBeVisible();
  expect(bindings).toEqual([{itemId:product,storeId:store}]);expect(writes).toEqual([]);
});
