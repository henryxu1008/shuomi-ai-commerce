import { createHash } from "node:crypto";
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { encode } from "@auth/core/jwt";
import { expect, test, type Locator } from "@playwright/test";

const secret = "codex-chat-compose-synthetic-ui-only";
test.skip(process.env.CHAT_COMPOSE_UI_FIXTURE !== "1" || process.env.AUTH_SECRET !== secret, "requires the isolated synthetic UI fixture");
const id = (c: string) => c.repeat(8) + "-" + c.repeat(4) + "-4" + c.repeat(3) + "-8" + c.repeat(3) + "-" + c.repeat(12);
const png = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jQpoAAAAASUVORK5CYII=", "base64");

for (const [width, useStoryboard] of [[1440,false],[390,false],[1440,true],[390,true]] as const) {
 test((useStoryboard?"gallery storyboard plans only the approved missing scene at ":"opens the original saved product and previews its authorized shots at ") + width, async ({page, context, baseURL}, info) => {
  test.setTimeout(90_000);
  const origin = baseURL!;
  expect(origin).toMatch(/^http:\/\/127\.0\.0\.1:\d+$/);
  const names = ["01-hero", "02-home", "04-texture", "03-features"];
  const images = new Map(names.map(name => {
   const filename = process.env.CHAT_GALLERY_FIXTURE_IMAGES;
   return [name, filename ? {contentType:"image/jpeg",body:readFileSync(join(filename,"final-"+name+".jpg"))} : {contentType:"image/png",body:png}];
  }));
  if(useStoryboard){
   // Local illustration only: this demonstrates the card, not a generative
   // provider's scene, source rights, or photography acceptance.
   const storageBox=(scene:boolean)=>`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1024 1024"><rect width="1024" height="1024" fill="#f3efe8"/>${scene?'<path d="M0 640H1024V1024H0Z" fill="#bca995"/><path d="M75 180H405V540H75Z" fill="#dbd4c6"/>':''}<ellipse cx="525" cy="768" rx="373" ry="40" fill="#cec7b9"/><path d="M195 433L326 357H858L761 453Z" fill="#ceaa80"/><path d="M197 450L760 479L733 726L224 708Z" fill="#b78358"/><path d="M761 453L858 357L836 632L731 726L759 475Z" fill="#9a6945"/><path d="M195 427L763 455L752 486L200 460Z" fill="#e2bc94"/><rect x="364" y="525" width="171" height="39" rx="20" fill="#794f35"/><text x="419" y="659" font-size="26" fill="#493120" font-family="sans-serif">SAMPLE</text></svg>`;
   images.set("01-hero",{contentType:"image/svg+xml",body:Buffer.from(storageBox(false))});
   images.set("02-home",{contentType:"image/svg+xml",body:Buffer.from(storageBox(true))});
  }
  const ns = createHash("sha256").update(JSON.stringify([origin, "https://chat-compose.invalid", "chat-compose-fixture"])).digest("hex").slice(0,32);
  const session = "shuomi." + ns + ".session-token";
  const value = await encode({secret, salt:session, maxAge:600, token:{accessToken:"synthetic-chat-gallery", expiresAt:Math.floor(Date.now()/1000)+600,
   identityVersion:3, identity:{tenantId:"org",userId:"user",userType:"zitadel",roles:[]}}});
  await context.addCookies([{name:session,value,url:origin,httpOnly:true,sameSite:"Lax"}]);
  await page.setViewportSize({width,height:width === 390 ? 844 : 900});
  const conversationId=id("1"),messageId=id("2"),itemId=id("3"),batchId=id("4"),contextId=id("5"),preparationId=id("6"),publicationId=id("7"),originalId=id("8"),
   firstRun=id("9"),lastRun=id("a"),planKey=id("b"),transferKey=id("c"),confirmKey=id("d"),remainingKey=id("e"),remainingAction=id("f");
  const photo = "https://gallery-fixture.invalid/test-gallery-media/01-hero.jpg";
  const namesForSlot: Record<string,string> = {usage_scene:"02-home",detail_closeup:"04-texture",key_benefits:"03-features"};
  const semantics = ["product_identity","usage_scene","structure","detail_closeup","product_overview","key_benefits"];
  const tasks = semantics.map(purpose => ({id:purpose,purpose,brief:"inspect product structure and preserve known details"}));
  const image = {schema:"image-config-v1",mode:"standard",shareOriginals:true,background:"Cotton and warm light",language:"en",carousel:tasks.slice(0,3),detail:tasks.slice(3)};
  const storyboardDigest="d".repeat(64);
  const storyboard=useStoryboard?{policy:"product-gallery-storyboard-v1",family:"storage",digest:storyboardDigest,slots:[
   {role:"main",action:"reuse",reason:"existing_photo_fits",image:photo},
   {role:"scene",action:"offer_generation",reason:"confirm_same_view_if_needed",image:photo,title:"In context"},
   {role:"benefits",action:"reuse",reason:"existing_photo_fits",image:photo,title:"Product features"},
   {role:"detail",action:"missing",reason:"need_a_matching_original",title:"A closer look"},
   {role:"specifications",action:"layout_facts",reason:"confirmed_product_fields",image:photo,title:"Confirmed details",facts:[{label:"Width",value:"42 cm"}]},
  ]}:undefined;
  const gallery = {conversationId,messageId,key:id("7"),image,originals:[photo],remainingKey,remainingAction,storyboard,
   shots:semantics.map(purpose=>({purpose,decision:useStoryboard?(purpose==="usage_scene"?"recommend":"covered"):(namesForSlot[purpose]?"recommend":"covered"),image:photo,value:"按原图核对，保留商品外观。"}))};
  const firstStage = {conversationId,messageId,firstKey:planKey,firstAction:confirmKey,shots:gallery.shots.filter(shot=>shot.decision==="recommend").map(shot=>({taskId:shot.purpose,originalId})),
   ...(storyboard?{storyboardDigest}:{})};
  const planDigest = "a".repeat(64), result = "b".repeat(64), quoteDigest = "c".repeat(64);
  const date="2026-12-10T00:00:00Z", productKey="gallery-fixture";
  const source={productKey,publicationId,version:"1",kind:"own"};
  const product = {title:useStoryboard?"带握孔收纳盒（合成商品）":"暖驼色绒面拖鞋（合成商品）",images:[{url:photo}]};
  const supply = {id:contextId,preparationId,collectionItemId:itemId,collectionRevision:1,source};
  const slot = (purpose:string) => ({slotId:purpose,status:"accepted",attempt:1,errorCode:"",
   recipe:{Purpose:purpose,Background:image.background,Language:"en",Placement:{Group:"carousel",Order:1},References:[{AssetID:originalId}],
    Quote:{BillingMode:"usage_only",Points:"0",Provider:"openai",Model:"fixture-only",Quality:"auto",Resolution:"1024x1024"}},
   candidates:[{assetId:purpose+"-fixture",url:origin+"/test-gallery-media/"+namesForSlot[purpose]+".jpg",width:1024,height:1024}],closure:null});
  const firstSlot=slot("usage_scene");
  const makeRun = (isFirst:boolean) => ({runId:isFirst?firstRun:lastRun,status:"awaiting_final_approval",generationAdmitted:true,
   confirmationActionId:isFirst?confirmKey:remainingAction,executionModeAvailable:true,generationAllowed:true,executionMode:"default",
   modeRevision:"0",modeSnapshotRef:{Kind:"agent-execution-mode-v1",ID:firstRun,Digest:planDigest},unitVersion:"provider-image-count-v1",
   template:{templateId:id("a"),revision:"1"},memberTemplate:image,planRevision:1,planDigest,quoteDigest,images:isFirst?1:2,points:"0",settledPoints:"0",resultDigest:result,
   approvalAvailable:true,candidateSelectionAvailable:true,regenerationAvailable:false,
   plan:{Source:{ContextKind:"supply",ProductID:productKey,OperationID:contextId,OriginalPublicationID:publicationId,OriginalVersion:"1",EffectiveVersion:"1"},
    Target:{Platform:"product",StoreID:"",Site:"",CategoryID:0},PerSlotReferences:true,Route:{BindingID:"1".repeat(64),RevisionID:"2".repeat(64)},
    Text:{PolicyVersion:"image-reviewed-text-v1",Mode:"none",Language:"en"},
    gallery:isFirst?firstStage:{...firstStage,preview:{runId:firstRun,planRevision:1,planDigest,resultDigest:result,slotId:firstSlot.slotId,attempt:1,assetId:firstSlot.candidates[0].assetId}}},
   slots:isFirst?[firstSlot]:[slot("detail_closeup"),slot("key_benefits")],
   originals:[{ID:originalId,DisplayURL:photo,Width:1024,Height:1024}],recoverableEffects:null,pendingCommand:null,block:null});
  const permissions=["workbench.agent.use","workbench.collection.read","workbench.collection.manage","workbench.supply.read","workbench.supply.manage","listingkit.image_agent.read","listingkit.image_agent.write","workbench.chat.read","workbench.chat.use"];
  const conv = "/api/workbench/chat/conversations/"+conversationId;
  const api = "/api/workbench/supply-preparations";
  const writes: string[] = [];
  const reads: string[] = [];
  let stage:"plan"|"first"|"complete"=useStoryboard?"plan":"first";
  let allow = true;
  let changeBinding = false;
  let denyReads = false;
  let delayDenial = false;
  let releaseDenial: (()=>void) | undefined;
  let delayRemaining = false;
  let releaseRemaining: (()=>void) | undefined;
  let delayInventory = false;
  let releaseInventory: (()=>void) | undefined;
  await page.route("**/*", async route=>{
   const req=route.request(),u=new URL(req.url()),path=u.pathname;
   if(u.origin!==origin) return route.abort();
   if(path.startsWith("/test-gallery-media/")){
    const item = images.get(path.split("/").at(-1)!.replace(".jpg",""));
    return item ? route.fulfill(item) : route.abort();
   }
   if(!path.startsWith("/api/"))return route.continue();
   const json=(body:unknown,status=200)=>route.fulfill({json:body,status});
   if(req.method()!=="GET"){writes.push(path);return json({code:"ISOLATED_FIXTURE_READ_ONLY"},409)}
   if(path==="/api/image-proxy"){
    return u.searchParams.get("url")===photo?route.fulfill(images.get("01-hero")!):route.abort();
   }
   if(path==="/api/workbench/context")return json({
    user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",selectionRequired:false,
    aiWorkbenchAvailable:true,aiWorkbenchPlanningReadiness:"AVAILABLE",organizations:[{id:"org",name:"隔离合成企业",roles:["listingkit_admin"],
     permissions:allow?permissions:permissions.filter(p=>p!=="listingkit.image_agent.write"),
     capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}]});
   if(path===conv)return json({conversation:{ID:conversationId,Scope:{OrganizationID:"org",ActorID:"user"},Title:"独立套图验收",Favorite:false,Archived:false,MetadataRevision:1,NextSequence:3,CreatedAt:date,UpdatedAt:date,businessScope:{version:"workbench-scope-v1",kind:"general"}},
    messages:[{ID:messageId,ConversationID:conversationId,Sequence:1,Author:"ASSISTANT",Content:"商品资料",CreatedAt:date,kind:"OWN_PRODUCT_INTAKE"},
     {ID:id("9"),ConversationID:conversationId,Sequence:2,Author:"ASSISTANT",Content:"另外一条消息",CreatedAt:date}],proposals:[],before:"",ownProductIntakeAvailable:true});
   if(path===conv+"/own-product-intakes/"+messageId)return json({state:"saved",messageId,itemId,title:product.title,
    scene:{gallery,transferKey,planKey,confirmKey,approvalKey:id("a"),value:"商品图",image:photo,publicationId,version:"1"}});
   if(path==="/api/workbench/collections/items/"+itemId)return json({item:{id:itemId,batchId,revision:1,source,createdAt:date},product});
   if(path==="/api/workbench/collections/batches/"+batchId)return json({id:batchId,name:"合成来源",kind:"own",revision:1,count:1,supplyTransferSupported:true,createdAt:date});
   if(path===api+"/transfers/by-key/"+transferKey)return json({preparation:{id:preparationId,sourceBatchId:batchId,sourceRevision:1,count:1,name:"合成候选",revision:1,createdAt:date},replayed:false});
   if(path===api+"/"+preparationId+"/sources")return json({items:[supply],total:1});
   if(path===api+"/sources/"+contextId)return json({source:supply,product,images:[{id:originalId,url:photo,width:1024,height:1024}]});
   if(path.startsWith(api+"/sources/"+contextId+"/images/")){
    if(denyReads){
     if(delayDenial)await new Promise<void>(resolve=>{releaseDenial=resolve});
     return json({code:"FORBIDDEN"},403);
    }
    if(path.endsWith("/runs/"+(useStoryboard?firstRun:lastRun)+"/inventory")){
     if(delayInventory)await new Promise<void>(resolve=>{releaseInventory=resolve});
     return json({target:{head:{action_id:"",payload_hash:""},approval_action_id:"",assets:[]},generic:null});
    }
    if(path.endsWith("/"+planKey)||path.endsWith("/"+firstRun)){
     if(stage==="plan")return json({code:"IMAGE_NOT_FOUND"},404);
     reads.push("first");const run=makeRun(true);
     if(useStoryboard&&changeBinding)run.plan.gallery.storyboardDigest="e".repeat(64);
     return json(run);
    }
    if(path.endsWith("/"+remainingKey)||path.endsWith("/"+lastRun)){
     if(stage!=="complete")return json({code:"IMAGE_NOT_FOUND"},404);
     if(delayRemaining)await new Promise<void>(resolve=>{releaseRemaining=resolve});
     reads.push("remaining");const run=makeRun(false);
     if(changeBinding && "preview" in run.plan.gallery)run.plan.gallery.preview!.assetId="unrelated-asset";
     return json(run);
    }
   }
   return json({code:"NOT_FOUND"},404);
  });
  await page.goto("/workbench/ai/chat/"+conversationId);
  const card=page.getByRole("region",{name:"商品套图",exact:true});
  const selection=card.getByRole("region",{name:"选用商品图"});
  const recheck=card.getByRole("button",{name:"查看原进度",exact:true}).first();
  const hasChanged=card.getByRole("alert").filter({hasText:"补图方案已变化"});
  const shot=(name:string)=>selection.getByRole("button",{name:"查看"+name,exact:true});
  const sceneShot=shot("使用场景，第 2 张");
  const showBenefits=shot("卖点特写，第 4 张");
  async function checkImage(image:Locator,src:string){
   await expect(image).toBeVisible();
   expect(await image.evaluate((img:HTMLImageElement)=>img.src)).toBe(new URL(src,origin).href);
   await expect.poll(()=>image.evaluate((img:HTMLImageElement)=>img.complete&&img.naturalWidth>0)).toBe(true);
  }
  async function checkSelection(){
   await expect(selection.getByRole("button",{name:"核对所选图片"})).toBeEnabled({timeout:25_000});
   await expect(selection.getByText(useStoryboard?"已选 2 / 2":"已选 4 / 4")).toBeVisible();
   await expect(shot("原图 1，主图")).toHaveAttribute("aria-pressed","true");
   await checkImage(sceneShot.getByRole("img"),firstSlot.candidates[0].url);
   await expect(card.getByRole("alert")).toHaveCount(0);
   expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
   expect(writes).toEqual([]);
  }
  if(useStoryboard){
   // The plan belongs to the saved card before generation. A completed single
   // shot goes straight to selection, without a remaining-images request.
   const plan=card.getByLabel("按商品编排");
   await expect(plan.getByText("按家居收纳编排。建议确认后补 1 张。")).toBeVisible({timeout:25_000});
   await expect(plan.getByRole("listitem")).toHaveCount(5);
   await expect(plan.getByText("材质或结构特写 · 暂不出图")).toBeVisible();
   await expect(plan.getByText("Width 42 cm")).toBeVisible();
   await expect(card.getByRole("button",{name:"准备首张"})).toBeVisible();
   expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
   await card.scrollIntoViewIfNeeded();
   await page.screenshot({path:info.outputPath("gallery-storyboard-"+width+".png"),fullPage:false});
   stage="complete";
   await page.reload();
   await checkSelection();
   await page.reload();
   await checkSelection();
   changeBinding=true;
   await page.reload();
   await expect(hasChanged).toBeVisible();
   await expect(card.locator("img")).toHaveCount(0);
   await expect(plan.getByText("Width 42 cm")).toHaveCount(0);
   expect(reads).not.toContain("remaining");
   expect(writes).toEqual([]);
   return;
  }

  // The first shot can be previewed before the remaining set is available.
  const workspace=page.getByRole("region",{name:"会话消息",exact:true});
  await checkImage(card.getByAltText("生成的使用场景"),firstSlot.candidates[0].url);
  await expect(workspace.getByRole("region",{name:"商品套图",exact:true})).toHaveCount(1);
  await expect(card.getByRole("button",{name:"核对余图"})).toBeVisible();
  stage="complete";
  changeBinding=true;
  await recheck.click();
  await expect(hasChanged).toBeVisible();
  await expect(card.locator("img")).toHaveCount(0);
  await expect(selection).toHaveCount(0);
  await page.evaluate(()=>{
   sessionStorage.removeItem("fixture-stale-frame");
   const visible=()=>{if(document.querySelector('section[aria-label="商品套图"] img'))sessionStorage.setItem("fixture-stale-frame","shown")};
   const checks=new MutationObserver(visible);checks.observe(document.body,{childList:true,subtree:true});
   window.addEventListener("fixture-stop-gallery-observer",()=>checks.disconnect(),{once:true});
  });
  delayRemaining=true;
  await recheck.click();
  await expect.poll(()=>!!releaseRemaining).toBe(true);
  await expect(card.locator("img")).toHaveCount(0);
  delayRemaining=false;releaseRemaining!();
  await expect(hasChanged).toBeVisible();
  await expect(card.locator("img")).toHaveCount(0);
  expect(await page.evaluate(()=>sessionStorage.getItem("fixture-stale-frame"))).toBeNull();
  changeBinding=false;
  delayInventory=true;
  await recheck.click();
  await expect.poll(()=>!!releaseInventory).toBe(true);
  await expect(card.locator("img")).toHaveCount(0);
  expect(await page.evaluate(()=>sessionStorage.getItem("fixture-stale-frame"))).toBeNull();
  await page.evaluate(()=>window.dispatchEvent(new Event("fixture-stop-gallery-observer")));
  delayInventory=false;releaseInventory!();
  await checkSelection();
  expect(reads).toContain("remaining");
  const detail=shot("材质微距，第 3 张");
  await checkImage(detail.getByRole("img"),slot("detail_closeup").candidates[0].url);
  await detail.click();
  await expect(detail).toHaveAttribute("aria-pressed","true");
  await showBenefits.focus();await page.keyboard.press("Enter");
  await expect(showBenefits).toHaveAttribute("aria-pressed","true");
  await expect(detail).toHaveAttribute("aria-pressed","false");
  await expect(selection.getByText("卖点特写 · AI 生成")).toBeVisible();
  await selection.getByRole("button",{name:"放大对照原图"}).click();
  const dialog=page.getByRole("dialog",{name:"放大对照原图"});
  await checkImage(dialog.getByAltText("卖点特写"),slot("key_benefits").candidates[0].url);
  await checkImage(dialog.getByAltText("参考原图"),"/api/image-proxy?url="+encodeURIComponent(photo));
  await page.keyboard.press("Escape");
  await expect(dialog).toHaveCount(0);
  await card.scrollIntoViewIfNeeded();
  await page.screenshot({path:info.outputPath("chat-gallery-"+width+".png"),fullPage:false});
  await page.reload();
  await checkSelection();
  await expect(detail).toBeVisible();
  denyReads=true;
  delayDenial=true;
  await page.reload();
  await expect.poll(()=>!!releaseDenial).toBe(true);
  await expect(selection).toHaveCount(0);
  await expect(card.locator("img")).toHaveCount(0);
  releaseDenial!();
  await expect(card.getByRole("alert")).toBeVisible();
  await expect(selection).toHaveCount(0);
  await expect(card.locator("img")).toHaveCount(0);
  allow=false;
  await page.reload();
  await expect(page.getByText("另外一条消息")).toBeVisible();
  await expect(card).toHaveCount(0);
  expect(writes).toEqual([]);
 });
}
