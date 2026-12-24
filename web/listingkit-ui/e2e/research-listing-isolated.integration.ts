import {expect,test} from "@playwright/test";
import {signInOwnIntake} from "./own-intake-session";

test("current research reply enters the original own-product draft selection on desktop and restores once on mobile",async({page,context,baseURL},info)=>{
 const chat=process.env.RESEARCH_LISTING_CHAT!,user=process.env.RESEARCH_LISTING_USER!,assistant=process.env.RESEARCH_LISTING_ASSISTANT!,item=process.env.RESEARCH_LISTING_ITEM!,batch=process.env.RESEARCH_LISTING_BATCH!,shop=process.env.RESEARCH_LISTING_SHOP!;
 const origin=baseURL!,at="2026-12-24T00:00:00Z",api="/api/workbench/chat/conversations/"+chat,selection=api+"/listing/goals/"+user+"/selection";
 expect([chat,user,assistant,item,batch,shop].every(v=>/^[0-9a-f-]{36}$/.test(v))).toBe(true);
 await signInOwnIntake(context,origin);
 // Only display/navigation fixtures are supplied here, using identities from
 // the actual PG fixture. Chat projection, selection, gaps and readback use
 // the real Next BFF, signed synthetic session and Gin owner.
 const receiptProduct=process.env.RESEARCH_LISTING_RECEIPT_PRODUCT;
 const receipt=api+"/listing/messages/"+user;
 const writes:{path:string;body:unknown}[]=[],readbacks:string[]=[];
 let storeRead=!!receiptProduct;
 await page.route("**/*",route=>{
  const req=route.request(),url=new URL(req.url()),p=url.pathname;
  if(url.origin!==origin)return route.abort();
  if(!p.startsWith("/api/"))return route.continue();
  const json=(data:unknown,status=200)=>route.fulfill({status,json:data});
  if(req.method()!=="GET"){writes.push({path:p,body:req.postDataJSON()});return !receiptProduct&&p===selection?route.continue():json({code:"UNEXPECTED_WRITE"},409);}
  if(p==="/api/workbench/context")return json({user:{id:"admin"},homeOrganizationId:"B",effectiveOrganizationId:"B",effectiveMemberId:"member-B-admin",
   selectionRequired:false,aiWorkbenchAvailable:true,aiWorkbenchPlanningReadiness:"AVAILABLE",aiWorkbenchExecutionReadiness:"AVAILABLE",
   aiWorkbenchExecutionKind:"product.content.localize",organizations:[{id:"B",name:"隔离验收企业",roles:["listingkit_admin"],
     permissions:["workbench.chat.read","workbench.chat.use","workbench.collection.read","workbench.collection.manage","workbench.supply.read","workbench.supply.manage","workbench.listing.submit",...(storeRead?["workbench.store.read"]:[])],
     capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}]});
  if(p==="/api/workbench/stores")return json({items:[{id:shop,name:"Isolated Online Store",platform:"shopify",region:"US",externalStoreId:"",recordStatus:"active",serviceStatus:"pending_activation",serviceStartedAt:null,serviceExpiresAt:null,connectionStatus:"connected",version:1,createdAt:at,updatedAt:at}],pagination:{page:1,pageSize:100,total:1}});
  if(p==="/api/workbench/collections/batches")return json({items:[{id:batch,name:"自有验收商品",kind:"own",revision:1,count:1,supplyTransferSupported:true,createdAt:at}],total:1});
  if(p==="/api/workbench/collections/batches/"+batch+"/items")return json({items:[{id:item,batchId:batch,revision:1,createdAt:at,title:"自有验收商品",source:{productKey:"owned-fixture",publicationId:"pub",version:"1",kind:"own"}}],total:1});
  if(p===selection){readbacks.push(p);return route.continue();}
  if(p===api||p===receipt||p.startsWith("/api/workbench/chat/subjects/own_product/")||p.startsWith("/api/workbench/supply-preparations/"))return route.continue();
  return json({code:"NOT_FOUND"},404);
 });
 await page.setViewportSize({width:1440,height:900});
 await page.goto("/workbench/ai/chat/"+chat);
 const reply=page.locator('[data-chat-message-id="'+assistant+'"]'),original=page.locator('[data-chat-message-id="'+user+'"]');
 if(receiptProduct){
  await expect(reply.getByText(/当前无法查看这条回复引用的资料/)).toBeVisible();
  await original.getByRole("button",{name:"查看刊登",exact:true}).click();
  const outcome=original.getByRole("region",{name:"刊登结果"});
  await expect(outcome).toBeVisible();
  await expect(original).toContainText("只读查看，不继续提交");
  await outcome.getByText("刊登记录",{exact:true}).click();
  const productNumber="Shopify 商品编号 "+receiptProduct.split("/").at(-1);
  const writeButtons=/确认创建.*草稿|继续保存原草稿|确认发布|预览草稿|编辑价格和图片|核对 Shopify 草稿资料|使用这件商品|保存价格和图片/;
  await expect(outcome.getByText(productNumber,{exact:true})).toBeVisible();
  await expect(original.getByRole("button",{name:writeButtons})).toHaveCount(0);
  await page.setViewportSize({width:390,height:844});await page.reload();
  await original.getByRole("button",{name:"查看刊登",exact:true}).click();
  await expect(outcome).toBeVisible();
  await expect(original).toContainText("只读查看，不继续提交");
  await outcome.getByText("刊登记录",{exact:true}).click();
  await expect(outcome.getByText(productNumber,{exact:true})).toBeVisible();
  await expect(original.getByRole("button",{name:writeButtons})).toHaveCount(0);
  expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
  expect(writes).toHaveLength(0);
  await page.screenshot({path:info.outputPath("mobile-original-receipt-read-only.png")});
  return;
 }
 await expect(reply).toContainText("资料出处");
 await expect(reply.getByRole("button",{name:"继续：选择本轮自有商品"})).toHaveCount(0);
 await expect(original.getByRole("button",{name:"选择自有商品和店铺"})).toHaveCount(0);
 expect(writes).toHaveLength(0);
 storeRead=true;await page.reload();
 await reply.getByRole("button",{name:"继续：选择本轮自有商品"}).click();
 await expect(original).toContainText("不会把调研样品直接刊登");
 await original.getByRole("button",{name:"选择自有商品和店铺"}).click();
 await original.getByLabel("我的数据批次").selectOption(batch);
 await original.getByRole("button",{name:"自有验收商品",exact:true}).click();
 await original.getByLabel("目标店铺").selectOption(shop);
 await original.getByRole("button",{name:"用这件商品和店铺开始"}).click();
 await expect(original).toContainText("店铺：Isolated Online Store");
 await expect(original).not.toContainText("已选商品：自有验收商品");
 expect(writes).toEqual([{path:selection,body:{itemId:item,storeId:shop}}]);
 await page.screenshot({path:info.outputPath("desktop-own-choice.png")});
 const count=readbacks.length;
 await page.setViewportSize({width:390,height:844});
 await page.reload();
 await expect(reply).toContainText("资料出处");
 await expect(original).toContainText("店铺：Isolated Online Store");
 await expect(original).toContainText("当前版本 1");
 expect(readbacks.length).toBeGreaterThan(count);
 expect(writes).toHaveLength(1);
 expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
 await expect(original.getByRole("button",{name:/发布|正式刊登/})).toHaveCount(0);
 await page.screenshot({path:info.outputPath("mobile-original-selection.png")});
});
