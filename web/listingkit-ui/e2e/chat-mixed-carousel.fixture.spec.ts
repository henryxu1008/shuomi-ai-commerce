import {createHash} from "node:crypto";
import {encode} from "@auth/core/jwt";
import {expect,test} from "@playwright/test";
import {messageListingView} from "../src/lib/contracts/chat-message-listing";
import {goalOriginalView} from "../src/lib/contracts/listing-goal-image";
import {imageSetSourcesSchema} from "../src/lib/contracts/product-image-set";
import {inventorySchema,shopifyTargetInputSchema} from "../src/lib/contracts/supply-chain";
import capture from "./fixtures/listing-goal-mixed-carousel.json";

const secret="codex-chat-compose-synthetic-ui-only";
test.skip(process.env.CHAT_COMPOSE_UI_FIXTURE!=="1"||process.env.AUTH_SECRET!==secret,"isolated Chat UI fixtures only");

for(const width of [1440,390])test("original Shopify goal carries the approved mixed carousel into exactly one confirmed draft at "+width+"px",async({page,context,baseURL},info)=>{
 const origin=baseURL!,at="2026-12-23T09:00:00Z",id=(n:number)=>"10000000-1111-4111-8111-"+String(n).padStart(12,"0");
 // The authorized assets and receipts are captured from a real isolated Go/PG flow.
 // Edge replays them over an isolated transport with synthetic images/session and no real store.
 const sources=imageSetSourcesSchema.parse(capture.sources),inventory=inventorySchema.parse(capture.inventory),before=goalOriginalView.parse(capture.originals);
 if(before.state!=="originals"||!sources.selectedGallery)throw Error("Capture lacks originals or selected gallery");
 const original=before.originals.find(o=>o.id===inventory.assets.find(a=>a.role==="main")?.source_asset_id);
 if(!original)throw Error("Capture does not connect the authorized original to this carousel");
 const approved=[...inventory.assets].sort((a,b)=>a.presentation!.order-b.presentation!.order);
 const ids=approved.map(a=>a.id),urls=approved.map(a=>a.url);
 expect(approved.map(a=>a.presentation?.order)).toEqual([1,2,3]);
 expect(approved.map(a=>a.role)).toEqual(["main","gallery","gallery"]);
 expect(sources.selectedGallery.map(g=>g.url)).toEqual(urls);expect(sources.selectedGallery.map(g=>g.generated)).toEqual([false,true,false]);
 expect(capture.record.input.shopify.imageIds).toEqual(ids);
 const {ProductID:key,OriginalPublicationID:pub,OriginalVersion,EffectiveVersion:version,ApplyReceiptID:apply}=sources.source;
 const V=Number(version),item=sources.contextId,org=inventory.scope.tenant_id;
 const boundView=messageListingView.parse(capture.bind),saved=messageListingView.parse(capture.draft);
 if(!boundView.bound||!saved.bound||!saved.draft?.shopify||!saved.targetId||!saved.planId)throw Error("Capture is missing the original goal or DRAFT");
 const conv=capture.chat,root=capture.message,store=boundView.storeId,sid=capture.source,prep=capture.preparation,record=saved.targetId,planId=saved.planId,user="admin";
 const name="shuomi."+createHash("sha256").update(JSON.stringify([origin,"https://chat-compose.invalid","chat-compose-fixture"])).digest("hex").slice(0,32)+".session-token";
 await context.addCookies([{name,value:await encode({secret,salt:name,maxAge:600,token:{accessToken:"fixture",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,identity:{tenantId:org,userId:user,userType:"zitadel",roles:[]}}}),url:origin,httpOnly:true,sameSite:"Lax"}]);
 await page.setViewportSize({width,height:900});
 const chat="/api/workbench/chat/conversations/"+conv,goal=chat+"/listing/goals/"+root,listing=chat+"/listing/messages/"+root,supply="/api/workbench/supply-preparations";
 const title=boundView.selectedProduct.title!,prices=capture.record.input.shopify.prices,storeName=boundView.storeName!;
 const {sourceDetail,targetRules,record:target,planBeforeConfirm:plan,preview}=capture;
 const expected=shopifyTargetInputSchema.parse(target.input),planInput=plan.input,hash=preview.hash;
 expect(preview.items[0].facts.shopifyConfirmation.images.map(image=>image.url)).toEqual(urls);
 let active="",bound=false,targetKey="",planned=false,drafts=0,galleryReads=0,ready=true,canSubmit=true,authority:"denied"|"wrong-version"|"bad-order"|"current"="denied";
 const log:string[]=[];
 // Each browser supplies its own idempotency key; receipts remain scoped to that key.
 const keyed=<T extends {targetStage:{key:string}}>(stage:T)=>({...stage,targetStage:{...stage.targetStage,key:targetKey}});
 const view=()=>drafts?keyed(capture.draft):planned?keyed(capture.savedPlan):targetKey?keyed(capture.savedTarget):bound?boundView:{bound:false};
 const PNG=Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/l2UAAAAASUVORK5CYII=","base64");
 await context.route("**/*",route=>{
  const req=route.request(),u=new URL(req.url()),p=u.pathname,m=req.method();
  if(u.href===new URL(original.url,origin).href||urls.includes(u.href)||p==="/_next/image"&&urls.includes(u.searchParams.get("url")??""))
    return route.fulfill({contentType:"image/png",body:PNG});
  if(u.origin!==origin)return route.abort();if(!p.startsWith("/api/"))return route.continue();
  const json=(v:unknown,status=200)=>route.fulfill({status,json:v}),body=()=>req.postDataJSON(),postKey=()=>req.headers()["idempotency-key"];
  if(p==="/api/workbench/context")return json({user:{id:user},homeOrganizationId:org,effectiveOrganizationId:org,effectiveMemberId:"member",selectionRequired:false,aiWorkbenchAvailable:true,aiWorkbenchExecutionKind:"product.content.localize",aiWorkbenchExecutionReadiness:"AVAILABLE",aiWorkbenchPlanningReadiness:"AVAILABLE",organizations:[{id:org,name:"合成企业",roles:["listingkit_admin"],permissions:["workbench.chat.read","workbench.chat.use","workbench.collection.read","workbench.collection.manage","workbench.supply.read","workbench.supply.manage",...(canSubmit?["workbench.listing.submit"]:[]),"listingkit.image_agent.read","listingkit.image_agent.write"],capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}]});
  if(p===chat&&m==="GET")return json({conversation:{ID:conv,Scope:{OrganizationID:org,ActorID:user},Title:"混合套图",Favorite:false,Archived:false,MetadataRevision:1,NextSequence:2,CreatedAt:at,UpdatedAt:at,businessScope:{version:"workbench-scope-v1",kind:"general"}},messages:[{ID:root,Sequence:1,Content:"把这款商品准备好并刊登到 Shopify",Author:"USER",ConversationID:conv,CreatedAt:at,listingSuggested:true,listingGoalSelected:true,...(bound?{listingBound:true}:{listingManualAllowed:true})}],before:"",proposals:[],plainReplyAvailable:true,listingGoalAvailable:true,messageListingAvailable:true,nativeDescriptionAvailable:true,nativeSellingPointsAvailable:true});
  if(p==="/api/workbench/stores")return json({items:[{id:store,name:storeName,platform:"shopify",region:"US",externalStoreId:"",recordStatus:"active",serviceStatus:"pending_activation",serviceStartedAt:null,serviceExpiresAt:null,connectionStatus:"connected",version:1,createdAt:at,updatedAt:at}],pagination:{page:1,pageSize:100,total:1}});
  if(p===goal+"/selection")return json({selected:true,itemId:item,storeId:store,itemVersion:V,childMessageIds:[],mainImageApproved:!!active,mainImageState:active?"approved":"missing"});
  if(p==="/api/workbench/chat/subjects/own_product/"+item)return json({subject:{kind:"own_product",id:item,publicationId:pub,catalogVersion:version},productKey:key,gapWorkState:"clear",contentFacts:{titlePresent:true,descriptionPresent:false,sellingPointCount:0}});
  if(p===goal+"/image/originals"&&m==="GET")return json(active?{state:"approved",itemVersion:V,requestKey:active}:capture.originals);
  if(p===goal+"/image/adopt-original"&&m==="POST"){expect(active).toBe("");expect(body()).toEqual({itemVersion:V,originalId:original.id,expectedSelectionDigest:original.selectionDigest});active=postKey();log.push("adopt");return json({state:"approved",itemVersion:V,requestKey:active});}
  if(p===listing&&m==="POST"){expect(active).toBeTruthy();expect(bound).toBe(false);expect(body()).toEqual({itemId:item,storeId:store,goalItemVersion:V});bound=true;log.push("bind");return json(view());}
  if(p===listing&&m==="GET")return json(view());
  if(p===supply+"/sources/"+sid)return json(sourceDetail);
  if(p===supply+"/sources/"+sid+"/targets/"+store||p===supply+"/records/"+record)return targetKey?json(target):json({code:"NOT_FOUND"},404);
  if(p===supply+"/target-rules")return json(targetRules);
  if(p===supply+"/images/inventory"){expect(body()).toMatchObject({itemId:sid,originalPublicationId:pub,originalSnapshotVersion:OriginalVersion,effectiveCatalogVersion:version,targetPlatform:"product"});return json(inventory);}
  if(p==="/api/workbench/collections/items/"+item+"/images/sources"){
    expect(m).toBe("GET");expect(u.searchParams.get("effectiveCatalogVersion")).toBe(version);expect(req.headers()["x-expected-organization-id"]).toBe(org);
    galleryReads++;if(authority==="denied")return json({code:"PERMISSION_DENIED"},403);
    if(authority==="wrong-version")return json({...capture.sources,source:{...sources.source,EffectiveVersion:String(V+1)}});
    if(authority==="bad-order")return json({...capture.sources,selectedGallery:[...sources.selectedGallery!].reverse()});
    return json(sources);
  }
  if(p===listing+"/target"){expect(authority).toBe("current");expect(targetKey).toBe("");expect(shopifyTargetInputSchema.parse(body())).toEqual(expected);targetKey=postKey();log.push("target");return json(view());}
  if(p===listing+"/target-check"){expect(postKey()).toBe(targetKey);expect(body()).toEqual(expected);return json({state:"complete",targetId:record});}
  if(p===supply+"/target-commands/"+targetKey)return json({record:target,replayed:false});
  if(p===supply+"/"+prep)return json({id:prep,sourceBatchId:id(9),sourceRevision:1,name:title,count:1,revision:1,createdAt:at});
  if(p===listing+"/plan"){expect(targetKey).toBeTruthy();expect(planned).toBe(false);expect(body()).toEqual(planInput);planned=true;log.push("plan");return json(view());}
  if(p===supply+"/upload-plans/"+planId)return json(plan);
  if(p===supply+"/upload-plans/"+planId+"/preview"){expect(body()).toEqual({expectedRevision:1,sourceIds:[sid]});return json(preview);}
  if(p===listing+"/draft"){expect(postKey()).toMatch(/^[0-9a-f-]{36}$/i);expect(ready).toBe(false);expect(drafts++).toBe(0);expect(body()).toEqual({planId,expectedRevision:1,sourceIds:[sid],previewHash:hash});log.push("draft");return json(keyed(capture.draftCommand));}
  if(p.includes("/publications/")&&p.includes("/status/"))return json(saved.draft);
  if(m!=="GET")log.push("unexpected:"+p);return json({code:"NOT_FOUND"},404);
 });
 await page.goto("/workbench/ai/chat/"+conv);
 const rootRow=page.locator('[data-chat-message-id="'+root+'"]'),goalPanel=rootRow.getByRole("region",{name:"Shopify 草稿计划"});
 await goalPanel.getByLabel("选择原图").selectOption(original.id);
 await expect.poll(()=>goalPanel.getByRole("img",{name:"原图："+original.label}).evaluate(img=>(img as HTMLImageElement).naturalWidth)).toBeGreaterThan(0);
 await goalPanel.getByRole("button",{name:/用这张原图作主图/}).click();
 await expect(goalPanel.getByText("主图：当前版本已核准")).toBeVisible();await goalPanel.getByRole("button",{name:"暂不补描述，核对 Shopify 草稿"}).click();
 const panel=page.getByRole("region",{name:"核对商品刊登"}),photos=panel.getByRole("checkbox",{name:/选择图片/});
 const reopen=async()=>{await page.reload();await rootRow.getByRole("button",{name:"查看刊登",exact:true}).click();};
 const readDenied=async()=>{await expect(panel.getByText(/未能核对完整套图/)).toBeVisible();await expect(photos).toHaveCount(3);await expect(photos.and(page.locator(":checked"))).toHaveCount(0);expect(log).toEqual(["adopt","bind"]);};
 await readDenied();authority="wrong-version";await reopen();await readDenied();authority="bad-order";await reopen();await readDenied();
 authority="current";await reopen();await expect(photos).toHaveCount(3);
 if(apply)await panel.getByRole("button",{name:"使用已采用套图（3 张）"}).click();
 for(const checkbox of await photos.all())await expect(checkbox).toBeChecked();
 expect(galleryReads).toBeGreaterThanOrEqual(4);expect(log).toEqual(["adopt","bind"]);
 // The own-product variants have no USD price. The operator enters both explicitly.
 const priceInputs=panel.locator('input[inputmode="decimal"]');await expect(priceInputs).toHaveCount(prices.length);
 for(let i=0;i<prices.length;i++)await priceInputs.nth(i).fill(prices[i]);
 await panel.getByRole("button",{name:"保存价格和图片"}).click();await panel.getByRole("button",{name:"核对 Shopify 草稿资料"}).click();
 const previewButton=panel.getByRole("button",{name:"预览草稿"});await expect(previewButton).toBeVisible();
 canSubmit=false;await reopen();await expect(panel.getByText(/本次目标只创建 Shopify 草稿/)).toBeVisible();
 await expect(previewButton).toHaveCount(0);await expect(panel.getByRole("button",{name:"确认创建草稿",exact:true})).toHaveCount(0);
 expect(drafts).toBe(0);canSubmit=true;await reopen();await previewButton.click();
 const links=panel.getByRole("link",{name:/^查看图片 \d+$/});await expect(links).toHaveCount(3);
 expect(await links.evaluateAll(els=>els.map(el=>(el as HTMLAnchorElement).href))).toEqual(urls);
 await expect.poll(()=>links.locator("img").evaluateAll(els=>els.filter(el=>(el as HTMLImageElement).naturalWidth>0).length)).toBe(3);
 await panel.screenshot({path:info.outputPath("approved-mixed-draft-"+width+".png")});
 expect(drafts).toBe(0);ready=false;await panel.getByRole("button",{name:"确认创建草稿",exact:true}).click();
 await expect(panel.getByText("已创建 Shopify 草稿",{exact:true})).toBeVisible();await reopen();
 await expect(panel.getByText("已创建 Shopify 草稿",{exact:true})).toBeVisible();
 await panel.getByText("刊登记录",{exact:true}).click();await expect(panel.getByText("Shopify 商品编号 "+saved.draft.shopify.id.split("/").at(-1),{exact:true})).toBeVisible();
 expect(log).toEqual(["adopt","bind","target","plan","draft"]);
 expect(drafts).toBe(1);expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
});
