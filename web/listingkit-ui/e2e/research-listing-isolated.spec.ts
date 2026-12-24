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
 const writes:{path:string;body:unknown}[]=[],readbacks:string[]=[];
 await page.route("**/*",route=>{
  const req=route.request(),url=new URL(req.url()),p=url.pathname;
  if(url.origin!==origin)return route.abort();
  if(!p.startsWith("/api/"))return route.continue();
  const json=(data:unknown,status=200)=>route.fulfill({status,json:data});
  if(req.method()!=="GET"){writes.push({path:p,body:req.postDataJSON()});return p===selection?route.continue():json({code:"UNEXPECTED_WRITE"},409);}
  if(p==="/api/workbench/context")return json({user:{id:"admin"},homeOrganizationId:"B",effectiveOrganizationId:"B",effectiveMemberId:"member-B-admin",
   selectionRequired:false,aiWorkbenchAvailable:true,aiWorkbenchPlanningReadiness:"AVAILABLE",aiWorkbenchExecutionReadiness:"AVAILABLE",
   aiWorkbenchExecutionKind:"product.content.localize",organizations:[{id:"B",name:"隔离验收企业",roles:["listingkit_admin"],
     permissions:["workbench.chat.read","workbench.chat.use","workbench.collection.read","workbench.collection.manage","workbench.supply.read","workbench.supply.manage","workbench.listing.submit"],
     capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}]});
  if(p==="/api/workbench/stores")return json({items:[{id:shop,name:"Isolated Online Store",platform:"shopify",region:"US",externalStoreId:"",recordStatus:"active",serviceStatus:"pending_activation",serviceStartedAt:null,serviceExpiresAt:null,connectionStatus:"connected",version:1,createdAt:at,updatedAt:at}],pagination:{page:1,pageSize:100,total:1}});
  if(p==="/api/workbench/collections/batches")return json({items:[{id:batch,name:"自有验收商品",kind:"own",revision:1,count:1,supplyTransferSupported:true,createdAt:at}],total:1});
  if(p==="/api/workbench/collections/batches/"+batch+"/items")return json({items:[{id:item,batchId:batch,revision:1,createdAt:at,title:"自有验收商品",source:{productKey:"owned-fixture",publicationId:"pub",version:"1",kind:"own"}}],total:1});
  if(p===selection){readbacks.push(p);return route.continue();}
  if(p===api||p.startsWith("/api/workbench/chat/subjects/own_product/"))return route.continue();
  return json({code:"NOT_FOUND"},404);
 });
 await page.setViewportSize({width:1440,height:900});
 await page.goto("/workbench/ai/chat/"+chat);
 const reply=page.locator('[data-chat-message-id="'+assistant+'"]'),original=page.locator('[data-chat-message-id="'+user+'"]');
 await expect(reply).toContainText("资料出处");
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
