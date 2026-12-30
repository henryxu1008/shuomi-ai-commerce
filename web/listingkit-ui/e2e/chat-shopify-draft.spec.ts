import {test,expect} from "@playwright/test";
import {signInOwnIntake} from "./own-intake-session";

const id=process.env.OWN_INTAKE_CHAT_ID??"";
const store=process.env.OWN_INTAKE_CHAT_STORE??"";
test.skip(!id || !store || process.env.CHAT_SHOPIFY_BROWSER_TEST!=="1","requires the isolated Go, PostgreSQL and Temporal fixture");

test("uploads photos, adopts a proposal and follows the same Shopify draft after reload",async({page,context,baseURL,request},info)=>{
 test.setTimeout(180000);
 page.setDefaultTimeout(15000);
 const continuous=process.env.OWN_INTAKE_CHAT_MODE==="continuous";
 const firstConfirm=process.env.OWN_INTAKE_CHAT_MODE?.startsWith("first-confirm");
 const previewFailure=process.env.OWN_INTAKE_CHAT_MODE==="first-confirm-recovery";
 const origin=baseURL!, date="2026-12-10T00:00:00Z";
 const chatPath="/api/workbench/chat/conversations/"+id;
 expect((await request.get(chatPath,{timeout:60000})).status()).toBe(401);
 await signInOwnIntake(context,origin);
 const other=await page.request.get(chatPath,{headers:{"X-Expected-Organization-ID":"other","X-Expected-User-ID":"admin"}});
 expect(other.status()).toBe(409);
 await page.setViewportSize({width:1440,height:920});
 let attempts=0,claims=0,card="",adoptions=0,saves=0,bindings=0,previews=0,planPreviews=0;
 const checks:string[]=[];
 let receipts=new Map<string,string>();
 const photos=new Map<string,Buffer>();
 // Only synthetic navigation data and the thumbnail host are supplied here.
 // All business requests go through the signed session and the Next route.
 await page.route("**/*",async route=>{
  const req=route.request(),url=new URL(req.url()),p=url.pathname;
  if(photos.has(url.href))return route.fulfill({contentType:"image/png",body:photos.get(url.href)});
  if(url.origin!==origin)return route.abort();
  if(p==="/api/image-proxy"||p==="/_next/image"){
    const image=photos.get(url.searchParams.get("url")??"");
    return image?route.fulfill({contentType:"image/png",body:image}):route.abort();
  }
  if(req.isNavigationRequest()&&req.frame()===page.mainFrame())receipts=new Map();
  if(!p.startsWith("/api/"))return route.continue();
  // Capture the exact signed GET once before the UI can navigate away. Keep
  // in-flight reads with the original document, never with the reloaded one.
  if(p.startsWith(chatPath+"/listing/messages/")&&req.method()==="GET"){
    const documentReceipts=receipts;
    const response=await route.fetch({maxRetries:0,maxRedirects:0});
    if(response.ok()){
      const result=await response.json();
      if(result.draft?.receiptId){
        const old=documentReceipts.get(p);
        if(old)expect(result.draft.receiptId).toBe(old);
        documentReceipts.set(p,result.draft.receiptId);
      }
    }
    return route.fulfill({response});
  }
  // Match the bytes to the actual upload receipt before the page can use its
  // thumbnail. A detached requestfinished listener can lag behind the UI.
  if(p==="/api/workbench/collections/media" && req.method()==="POST"){
    const response=await route.fetch({maxRetries:0,maxRedirects:0});
    if(response.ok())photos.set((await response.json()).url,req.postDataBuffer()!);
    return route.fulfill({response});
  }
  const json=(data:unknown,status=200)=>route.fulfill({status,json:data});
  if(p==="/api/workbench/context")return json({
    user:{id:"admin"},homeOrganizationId:"B",effectiveOrganizationId:"B",effectiveMemberId:"member-B-admin",selectionRequired:false,
    aiWorkbenchAvailable:true,aiWorkbenchPlanningReadiness:"AVAILABLE",aiWorkbenchChatTurnsReady:true,aiWorkbenchChatIntentReadiness:"AVAILABLE",
    aiWorkbenchExecutionKind:"product.content.localize",aiWorkbenchExecutionReadiness:"AVAILABLE",aiWorkbenchTitleReadiness:"AVAILABLE",
    organizations:[{id:"B",name:"硕米验证",roles:["listingkit_admin"],permissions:["workbench.chat.read","workbench.chat.use","workbench.collection.read","workbench.collection.manage","workbench.supply.read","workbench.supply.manage","workbench.listing.submit"],
    capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}]});
  if(p==="/api/workbench/stores")return json({items:[{id:store,name:"Isolated Online Store",platform:"shopify",region:"US",externalStoreId:"",recordStatus:"active",serviceStatus:"pending_activation",serviceStartedAt:null,serviceExpiresAt:null,connectionStatus:"connected",version:Number(process.env.OWN_INTAKE_STORE_VERSION),createdAt:date,updatedAt:date}],pagination:{page:1,pageSize:100,total:1}});
  if(p.endsWith("/image-questions"))return json({available:true});
  if(p.endsWith("/collections/batches"))return json({items:[],total:0});
  if(!/^\/api\/workbench\/(chat\/conversations|collections|supply-preparations)/.test(p))return json({code:"NOT_FOUND"},404);
  if (p===chatPath+"/own-product-intakes"&&req.method()==="POST")card=req.headers()["idempotency-key"];
  if(p.endsWith("/shopify-preview"))previews++;
  if(p.includes("/upload-plans/")&&p.endsWith("/preview")&&req.method()==="POST"){
    planPreviews++;
    if(previewFailure&&planPreviews===1)return json({code:"DEPENDENCY_UNAVAILABLE"},503);
  }
  if(p.endsWith("/proposal")&&req.postDataJSON().kind==="adopt")adoptions++;
  if(p===chatPath+"/own-product-intakes/"+card&&req.method()==="POST")saves++;
  if(p===chatPath+"/listing/messages/"+card&&req.method()==="POST")bindings++;
  if (p.endsWith("/draft"))attempts++;
  if (p.includes("/publications/")&&p.includes("/status/"))checks.push(req.method()+" "+p);
  if (p.endsWith("/proposal")&&req.postDataJSON().kind==="claim")claims++;
  return route.continue();
 });
 await page.goto("/workbench/ai/chat/"+id,{timeout:60000});
 const input=page.getByRole("textbox",{name:"需求",exact:true});
 const btn=(name:string)=>page.getByRole("button",{name,exact:true});
 const snap=async (name:string)=>page.screenshot({path:info.outputPath(name+".png")});
 await expect(input).toBeEditable({timeout:15000});
 const imgs=await page.evaluate(()=>[0,1,2,3].map(i=>{
   const el=document.createElement("canvas");el.width=120;el.height=120;
   const c=el.getContext("2d")!;c.fillStyle="#f4f0e8";c.fillRect(0,0,120,120);c.fillStyle=["#ab7e52","#91552a","#bb8f61","black"][i];c.beginPath();c.roundRect(15,24+i*4,90,68-i*6,10);c.fill();c.fillStyle="#e9c89e";c.beginPath();c.roundRect(21,30+i*4,78,56-i*6,7);c.fill();
   return el.toDataURL().split(",")[1];
 }));
 const files=imgs.map((s,i)=>({name:i+".png",mimeType:"image/png",buffer:Buffer.from(s,"base64")}));
 await page.getByLabel("选择商品照片").setInputFiles(files.slice(0,3));
 await page.getByLabel("附加私有资料截图").setInputFiles(files.slice(3));
 await expect(input).toHaveValue("");
 if(continuous)await input.fill("整理成英文商品，用原图准备 Shopify 草稿");
 if(firstConfirm)await input.fill("SKU TRAY-01，售价 9.90 USD。不设置库存，只创建 Shopify 草稿。");
 await expect(btn("发送并整理商品")).toBeEnabled();
 await btn("发送并整理商品").click();
 await expect(btn(firstConfirm?"准备刊登":"确认采用")).toBeVisible({timeout:9000});
 expect(photos.size).toBe(3);
 expect([...photos.values()]).toEqual(expect.arrayContaining(files.slice(0,3).map(file=>file.buffer)));
 const sku=continuous?"SM-"+card.slice(0,8).toUpperCase()+"-1":"TRAY-01";
 let selectedPhoto:string|null=null;
 if(continuous){
   const reply=page.getByRole("textbox",{name:"补充商品资料"});
   await expect(reply).toBeEditable();
   await reply.fill("19.99 美元，库存 100，编码你生成，扩充到 8 张，浅米色家居风");
   await reply.press("Enter");
   await expect(page.getByText("USD 19.99",{exact:true})).toBeVisible();
   await expect(page.getByText("100",{exact:true})).toBeVisible();
   await expect(page.getByRole("dialog")).toHaveCount(0);
   expect(claims).toBe(2);
   const expansion=page.getByText("共 8 张 · 沿用 2 张原图，新增 6 张",{exact:true});
   await expect(expansion).toBeVisible();
   await expect(page.getByText("浅米色家居风",{exact:true})).toBeVisible();
   await page.setViewportSize({width:390,height:920});
   await page.getByText(/确认首张后再生成其余 5 张/).click();
   await expect(page.getByText(/玄关$/)).toBeVisible();
   await expect.poll(()=>expansion.evaluate(el=>el.closest("aside")!.scrollWidth<=el.closest("aside")!.clientWidth+1)).toBe(true);
   await snap("requested-gallery");
   await page.setViewportSize({width:1440,height:920});
   const proposal=page.getByRole("region",{name:"Shopify 草稿预览"});
   await expect(proposal).toHaveCount(0);
   expect(previews).toBe(0);
   await btn("准备刊登").click();
   await expect(proposal).toContainText("19.99");
   const confirm=btn("确认创建 Shopify 草稿");
   await expect(proposal).toContainText("Second site");
   await expect(proposal).toContainText("100 件");
   await expect(confirm).toBeEnabled();
   await expect(btn("采用商品和原图并预览 Shopify 草稿")).toHaveCount(0);
   await reply.fill("价格再改一下");
   await expect(confirm).toHaveCount(0);
   await btn("返回普通聊天").click();
   await btn("补充或修改商品").click();
   await expect(reply).toHaveValue("价格再改一下");
   await reply.fill("改成 24.99 美元，原图 1 做主图");
   await btn("发送商品补充").click();
   await expect(page.getByText("USD 24.99",{exact:true})).toBeVisible();
   await expect(proposal).toHaveCount(0);
   expect(previews).toBe(1);
   await btn("准备刊登").click();
   await expect(proposal).toContainText("24.99");
   await expect(proposal).not.toContainText("19.99");
   await expect(proposal).toContainText("100 件");
   await expect(proposal).toContainText("Second site");
   await expect(confirm).toBeEnabled();
   await expect(page.getByRole("cell",{name:"100",exact:true})).toBeVisible();
   const gallery=proposal.getByRole("link",{name:/^查看图片 \d+$/});
   await expect(gallery).toHaveCount(3);
   expect(photos.get((await gallery.nth(0).getAttribute("href"))!)).toEqual(files[0].buffer);
   selectedPhoto=await gallery.nth(2).getAttribute("href");
   await expect(proposal.getByAltText(sku+" 配图")).toHaveAttribute("src",selectedPhoto!);
   await expect(proposal).toContainText("first-draft-b.myshopify.com");
   expect({attempts,adoptions,saves,bindings,previews,claims}).toEqual({attempts:0,adoptions:0,saves:0,bindings:0,previews:2,claims:3});
   await page.setViewportSize({width:390,height:920});
   await confirm.scrollIntoViewIfNeeded();
   await expect.poll(()=>proposal.evaluate(el=>el.scrollWidth<=el.clientWidth+1)).toBe(true);
   await expect(confirm).toBeInViewport({ratio:1});
   await snap("preview-mobile");
   await page.setViewportSize({width:1440,height:920});
   await confirm.scrollIntoViewIfNeeded();
   await snap("preview");
   await confirm.click();
 }else if(firstConfirm){
   await btn("准备刊登").click();
   const proposal=page.getByRole("region",{name:"Shopify 草稿预览"});
   await expect(proposal).toContainText("TRAY-01");
   await expect(proposal).toContainText("本次创建草稿不设置库存");
   const gallery=proposal.getByRole("link",{name:/^查看图片 \d+$/});
   await expect(gallery).toHaveCount(3);
   selectedPhoto=await gallery.nth(2).getAttribute("href");
   expect(attempts).toBe(0);
   await btn("确认创建 Shopify 草稿").click();
 }else{
 await btn("确认采用").scrollIntoViewIfNeeded();
 await expect(page.getByText("商品套图 · 建议补 1 张",{exact:true})).toBeVisible();
 await expect(page.getByRole("complementary",{name:"补图建议"})).toHaveCount(0);
 const recommendations=page.getByText("查看逐图建议与依据",{exact:true});
 await recommendations.click();
 await expect(page.getByText("建议在自然环境中展示",{exact:true})).toBeVisible();
 await recommendations.click();
 await snap("summary");
 await btn("补充原始资料或图片").click();
 const notes=page.getByRole("textbox",{name:"商品资料",exact:true});
 await notes.fill("补充资料");
 await expect(btn("按新资料整理")).toBeEnabled();
 await expect(btn("确认采用")).toHaveCount(0);
 await notes.fill("");
 await btn("收起补充资料").click();
 await expect(btn("确认采用")).toBeVisible();
 expect(claims).toBe(1);
 await page.getByText("原始资料与整理依据",{exact:true}).click();
 await expect(page.getByText("商品名称 · 原图 3",{exact:true})).toBeVisible();
 await expect(page.getByText("商品描述 · 原图 1",{exact:true})).toBeVisible();
 await btn("确认采用").click();
 await btn("我有编码").click();
 await page.getByLabel("单规格 · 商品编码").fill("TRAY-01");
 await btn("提交回答").click();
 await page.getByLabel("单规格 · 售价").fill("9.90");
 await btn("提交回答").click();
 await page.getByLabel("单规格 · 币种").fill("USD");
 await btn("提交回答").click();
 await btn("保存到我的数据").click();
 await btn("继续刊登到 Shopify").click();
 }
 const history=page.getByRole("region",{name:"会话消息"});
 const preview=history.getByRole("region",{name:"核对商品刊登"});
 await expect(preview).toBeVisible({timeout:30000});
 const inline=async()=>{
   await expect(preview).toBeVisible();
   await expect(page.getByRole("dialog")).toHaveCount(0);
   await expect(input).toBeEditable();
   await expect.poll(()=>preview.evaluate(el=>el.scrollWidth<=el.clientWidth+1)).toBe(true);
 };
 await inline();
 if(!continuous&&!firstConfirm){
 await preview.getByLabel("目标店铺").selectOption(store);
 await btn("核对刚保存的商品").click();
 await btn("使用这件商品").click();
 const orig=page.getByRole("region",{name:"采用已上传原图"});
 const choices=orig.getByRole("combobox");
 await expect(choices).toHaveCount(3);
 await inline();
 for(let i=0;i<3;i++)await choices.nth(i).selectOption(i===0?"main":"gallery");
 await btn("确认采用所选图片").click();
 // The isolated listing service does not expose the image agent's own
 // gallery. Without that second read, confirm nothing was preselected,
 // then exercise the manual selection path with the three approved files.
 await expect(preview.getByText(/未能核对完整套图/)).toBeVisible();
 const thumbnails=preview.getByRole("checkbox",{name:/^选择图片 [1-3]$/});
 await expect(thumbnails).toHaveCount(3);
 for(const box of await thumbnails.all())await expect(box).not.toBeChecked();
 for(const box of await thumbnails.all())await box.check();
 for(const box of await thumbnails.all())await expect(box).toBeChecked();
 expect(attempts).toBe(0);
 await page.getByRole("radio",{name:"图片 3",exact:true}).check();
 await page.locator('input[inputmode="decimal"]').first().fill("9.90");
 await btn("保存价格和图片").click();
 await inline();
 await preview.getByRole("button",{name:"核对 Shopify 草稿资料"}).click();
 await btn("预览草稿").click();
 await expect(btn("确认创建草稿")).toBeEnabled();
 expect(attempts).toBe(0);
 await inline();
 await preview.getByRole("button",{name:"商品资料记录"}).click();
 const detail=page.getByRole("dialog",{name:"商品资料记录"});
 await expect(detail.getByText("所选商品版本")).toBeVisible();
 await page.keyboard.press("Escape");
 await expect(detail).toHaveCount(0);
 await expect(preview.getByRole("button",{name:"商品资料记录"})).toBeFocused();
 await inline();
 const gallery=preview.getByRole("link",{name:/^查看图片 \d+$/});
 await expect(gallery).toHaveCount(3);
 const urls=await gallery.evaluateAll(nodes=>nodes.map(node=>(node as HTMLAnchorElement).href));
 expect(urls.sort()).toEqual([...photos.keys()].sort());
 selectedPhoto=await gallery.nth(2).getAttribute("href");
 expect(selectedPhoto).toBeTruthy();
 await expect(preview.getByAltText(sku+" 配图")).toHaveAttribute("src",selectedPhoto!);
 await expect.poll(()=>preview.locator("img").evaluateAll(nodes=>nodes.filter(node=>(node as HTMLImageElement).naturalWidth>0).length)).toBe(4);
 await expect(preview.getByRole("button",{name:"确认创建草稿"})).toBeInViewport({ratio:1});
 await snap("preview");
 await btn("确认创建草稿").click();
 }
 // The draft checks back off over about a minute, and each read has its own
 // request time. Keep the assertion on the automatic result, without clicking.
 await expect(preview.getByText("已向 Shopify 核对，商品仍为草稿。")).toBeVisible({timeout:75000});
 if(continuous)await expect(preview.getByText(/预期 100 件 · 店铺 100 件 · 已追踪/)).toBeVisible();
 await preview.getByText("刊登记录",{exact:true}).click({timeout:30000});
 await inline();
 const receipt=preview.getByText("Shopify 商品编号 55");
 await expect(receipt).toBeVisible({timeout:10000});
 await expect.poll(()=>receipts.size).toBe(1);
 const [[message,previous]]=[...receipts];
 expect(card).toBeTruthy();
 expect(message).toBe(chatPath+"/listing/messages/"+card);
 await page.setViewportSize({width:390,height:920});
 const beforeReload=receipts;
 await page.reload();
 expect(receipts).not.toBe(beforeReload);
 await btn("查看原刊登记录").click({timeout:15000});
 await inline();
 expect(checks).toHaveLength(continuous?0:1);
 await preview.getByRole("button",{name:"查看最新状态"}).click();
 await expect(preview.getByText("已向 Shopify 核对，商品仍为草稿。")).toBeVisible();
 if(continuous){
   expect(checks).toHaveLength(0);
   await expect(preview.getByText(/Second site · 各规格库存核对一致/)).toBeVisible();
   await expect(preview.getByText(/预期 100 件 · 店铺 100 件 · 已追踪/)).toBeVisible();
 }else{
 expect(checks).toHaveLength(2);
 expect(checks[1]).toBe(checks[0]);
 expect(checks[0].startsWith("GET ")).toBe(true);
 expect(checks[0].endsWith("/publications/"+store+"/status/"+previous)).toBe(true);
 }
 await preview.getByText("刊登记录",{exact:true}).click();
 await inline();
 await expect.poll(()=>page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).toBe(true);
 await expect.poll(()=>[...receipts]).toEqual([[message,previous]]);
 await expect(receipt).toBeVisible();
 await expect(page.getByAltText(sku+" 配图")).toHaveAttribute("src",selectedPhoto!);
 await expect(receipt).toBeInViewport();
 await snap("receipt");
 // Stop polling before detaching the routes. A signed receipt GET may still
 // be in flight after the status is visible. Drain it with assertions intact.
 await page.goto("about:blank");
 await page.unrouteAll({behavior:"wait"});
 expect([...receipts]).toEqual([[message,previous]]);
 expect(checks).toHaveLength(continuous?0:2);
 expect(previous).toBeTruthy();expect(attempts).toBe(1);expect(claims).toBe(continuous?3:1);
 if(continuous)expect({saves,adoptions,bindings,attempts}).toEqual({saves:1,adoptions:1,bindings:1,attempts:1});
 if(firstConfirm)expect({saves,adoptions,bindings,attempts,planPreviews})
   .toEqual({saves:1,adoptions:1,bindings:1,attempts:1,planPreviews:previewFailure?2:1});
});
