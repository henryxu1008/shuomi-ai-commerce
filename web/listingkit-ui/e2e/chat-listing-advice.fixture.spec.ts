import {createHash} from "node:crypto";
import {encode} from "@auth/core/jwt";
import {expect,test} from "@playwright/test";
import capture from "./fixtures/listing-selection-advice.json";

const secret="codex-chat-compose-synthetic-ui-only";
test.skip(process.env.CHAT_COMPOSE_UI_FIXTURE!=="1"||process.env.AUTH_SECRET!==secret,"requires isolated ordinary Chat UI");
for(const width of [1440,390])test("original Shopify goal reuses existing selection advice without starting another agent at "+width+"px",async({page,context,baseURL},info)=>{
 // The row and selectable detail are exact HTTP objects from one isolated PG/Gin run.
 // The second (historical) record replays a cited attribute from a separate PG sample;
 // its history status, pagination and authority changes are deliberately synthetic.
 const {advice,row}=capture,at=row.startedAt,item=advice.recommendation.itemId,id=(n:number)=>"01000000-1111-4111-8111-"+String(n).padStart(12,"0");
 const org="org",user="actor",shop=id(1),conv=id(2),message=id(3),history={...row,operationId:id(4),requestKey:id(5),runId:id(6)};
 const root="/api/workbench/chat/conversations/"+conv,goal=root+"/listing/goals/"+message+"/selection",recent="/api/workbench/agents/product.selection.agent/recent-runs";
 const uri=(r:typeof row)=>"/api/workbench/product-selection/contexts/"+r.operationId+"/runs/"+r.requestKey+"/listing-advice";
 const origin=baseURL!,name="shuomi."+createHash("sha256").update(JSON.stringify([origin,"https://chat-compose.invalid","chat-compose-fixture"])).digest("hex").slice(0,32)+".session-token";
 await context.addCookies([{name,value:await encode({secret,salt:name,maxAge:600,token:{accessToken:"fixture",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,identity:{tenantId:org,userId:user,userType:"zitadel",roles:[]}}}),url:origin,httpOnly:true,sameSite:"Lax"}]);
 await page.setViewportSize({width,height:900});
 let mode:"valid"|"stale"|"denied"|"no_advice"|"changed_source"="valid",selected=false,listReads=0,historyReads=0,currentReads=0;const writes:string[]=[];
 const selection=()=>selected?{selected:true,itemId:item,storeId:shop,itemVersion:1,mainImageApproved:true,mainImageState:"approved",childMessageIds:[]}:{selected:false};
 await context.route("**/*",route=>{
  const req=route.request(),u=new URL(req.url()),p=u.pathname,m=req.method();if(u.origin!==origin)return route.abort();if(!p.startsWith("/api/"))return route.continue();
  const json=(v:unknown,status=200)=>route.fulfill({status,json:v});
  if(m!=="GET"){writes.push(p);if(p===goal&&m==="POST"){expect(selected).toBe(false);expect(mode).toBe("valid");expect(req.postDataJSON()).toEqual({itemId:item,storeId:shop});selected=true;return json(selection());}return json({code:"UNEXPECTED_WRITE"},405);}
  if(p==="/api/workbench/context")return json({user:{id:user},homeOrganizationId:org,effectiveOrganizationId:org,effectiveMemberId:"member",selectionRequired:false,aiWorkbenchAvailable:true,aiWorkbenchExecutionKind:"product.content.localize",aiWorkbenchExecutionReadiness:"AVAILABLE",aiWorkbenchPlanningReadiness:"AVAILABLE",organizations:[{id:org,name:"测试企业",roles:["listingkit_admin"],permissions:["workbench.chat.read","workbench.chat.use","workbench.collection.read","workbench.collection.manage","workbench.supply.read","workbench.supply.manage","workbench.listing.submit"],capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}]});
  if(p===root)return json({conversation:{ID:conv,Scope:{OrganizationID:org,ActorID:user},Title:"测试选品建议",Favorite:false,Archived:false,MetadataRevision:1,NextSequence:2,CreatedAt:at,UpdatedAt:at,businessScope:{version:"workbench-scope-v1",kind:"general"}},messages:[{ID:message,Sequence:1,Author:"USER",ConversationID:conv,CreatedAt:at,Content:"把这款商品准备好并刊登到 Shopify",listingSuggested:true,listingManualAllowed:true,...selected?{listingGoalSelected:true}:{}}],before:"",proposals:[],plainReplyAvailable:true,listingGoalAvailable:true,messageListingAvailable:true,nativeDescriptionAvailable:true,nativeSellingPointsAvailable:true});
  if(p===goal)return json(selection());
  if(p==="/api/workbench/stores")return json({items:[{id:shop,name:"授权店铺",platform:"shopify",region:"US",externalStoreId:"",recordStatus:"active",serviceStatus:"pending_activation",serviceStartedAt:null,serviceExpiresAt:null,connectionStatus:"connected",version:1,createdAt:at,updatedAt:at}],pagination:{page:1,pageSize:100,total:1}});
  if(p==="/api/workbench/collections/batches")return json({items:[],total:0});
  if(p==="/api/workbench/chat/subjects/own_product/"+item)return json({subject:{kind:"own_product",id:item,publicationId:"pub",catalogVersion:"1"},productKey:"SAVED-SKU",gapWorkState:"clear",contentFacts:{titlePresent:true,descriptionPresent:false,sellingPointCount:0}});
  if([recent,uri(row),uri(history)].includes(p)){expect(req.headers()["x-expected-organization-id"]).toBe(org);expect(req.headers()["x-expected-user-id"]).toBe(user);}
  if(p===recent){listReads++;expect(u.searchParams.get("pageSize")).toBe("5");const cursor=u.searchParams.get("cursor");if(cursor)expect(cursor).toBe("second");return json(cursor?{items:[row],nextCursor:""}:{items:[history],nextCursor:"second"});}
  if(p===uri(history)){historyReads++;return json({...advice,runId:history.runId,contextId:history.operationId,requestKey:history.requestKey,status:"historical",recommendation:{...advice.recommendation,evidence:[capture.attributeEvidence]}});}
  if(p===uri(row)){currentReads++;if(mode==="denied")return json({code:"FORBIDDEN"},403);if(mode==="no_advice")return json({runId:row.runId,contextId:row.operationId,requestKey:row.requestKey,revision:row.revision,status:mode});if(mode==="changed_source")return json({...advice,recommendation:{...advice.recommendation,evidence:advice.recommendation.evidence.map(e=>({path:e.path,value:e.value}))}});return json(mode==="stale"?{...advice,revision:String(Number(row.revision)+1)}:advice);}
  return json({code:"NOT_FOUND"},404);
 });
 await page.goto("/workbench/ai/chat/"+conv);const panel=page.locator('[data-chat-message-id="'+message+'"]').getByRole("region",{name:"Shopify 草稿计划"});
 await panel.getByRole("button",{name:"选择商品和店铺"}).click();const open=panel.getByRole("button",{name:"从已有选品建议选择"}),box=panel.getByRole("region",{name:"已有选品建议"}),shopSelect=panel.getByLabel("目标店铺");
 const inspect=()=>box.getByRole("button",{name:/待人工判断/}).click(),next=()=>box.getByRole("button",{name:"下一页选品记录"}).click(),pick=()=>box.getByRole("button",{name:"预选这件商品"}).click();
 const reset=()=>box.getByRole("button",{name:"重新查看记录"}).click();
 expect([listReads,historyReads,currentReads,writes.length]).toEqual([0,0,0,0]);await open.click();await inspect();
 await expect(box.getByText(/仅供回看/)).toBeVisible();const originalAttribute=JSON.parse(capture.attributeEvidence.value) as {Name:string;Value:string};const historicalRefs=box.getByRole("list",{name:"推荐依据"});
 await expect(historicalRefs.getByRole("listitem")).toHaveCount(1);await expect(historicalRefs).toContainText("属性 1："+originalAttribute.Name+"："+originalAttribute.Value);await expect(historicalRefs).toContainText("源资料由 AI 推断或待审核，需核实");await expect(historicalRefs).not.toContainText(capture.attributeEvidence.value);await expect(box.getByRole("button",{name:"预选这件商品"})).toHaveCount(0);
 await next();mode="no_advice";await inspect();await expect(box.getByText(/没有可复用/)).toBeVisible();
 mode="stale";await inspect();await expect(box.getByRole("alert")).toBeVisible();await expect(box.getByText(advice.recommendation.title,{exact:true})).toHaveCount(0);
 await reset();await next();mode="valid";await inspect();const refs=box.getByRole("list",{name:"推荐依据"}),fact=advice.recommendation.evidence[0],price=JSON.parse(fact.value) as {amount:number;currency:string};
 expect(fact.path).toBe("variants.0.price");await expect(refs.getByRole("listitem")).toHaveCount(1);
 await expect(refs).toContainText("SKU 1 · 原币价格："+price.amount+" "+price.currency);await expect(refs).toContainText("源资料由 AI 推断或待审核，需核实");await expect(refs).not.toContainText(fact.value);
 await expect(box.getByText(advice.recommendation.advice,{exact:true})).toBeVisible();await box.screenshot({path:info.outputPath("saved-selection-"+width+".png")});
 expect(writes).toHaveLength(0);mode="changed_source";await pick();await expect(box.getByRole("alert")).toBeVisible();await expect(panel.getByText(/^已选商品/)).toHaveCount(0);expect(writes).toHaveLength(0);
 const confirm=panel.getByRole("button",{name:"用这件商品和店铺开始"});
 const chooseProductAndShop=async()=>{
  await next();await inspect();const before=currentReads;await pick();
  // The source recheck commits the new item and clears the previous shop.
  await expect(panel.getByText("已选商品："+advice.recommendation.title,{exact:true})).toBeVisible();
  expect(currentReads).toBe(before+1);
  await expect(shopSelect).toHaveValue("");await expect(confirm).toBeDisabled();
  await shopSelect.selectOption(shop);await expect(confirm).toBeEnabled();
  expect(writes).toHaveLength(0);
 };
 mode="valid";await reset();await chooseProductAndShop();
 mode="denied";await confirm.click();await expect(panel.getByText(/这份建议已变化或无法核实/)).toBeVisible();await expect(confirm).toBeDisabled();expect(writes).toHaveLength(0);
 mode="valid";await open.click();await chooseProductAndShop();const before=currentReads;await confirm.click();
 await expect(panel.getByText(/标题：保留已有内容/)).toBeVisible();expect(currentReads).toBe(before+1);expect(writes).toEqual([goal]);const counts=[listReads,currentReads,historyReads];
 await page.reload();await expect(panel.getByText(/SAVED-SKU · 店铺：授权店铺/)).toBeVisible();expect([listReads,currentReads,historyReads]).toEqual(counts);
 expect(writes).toEqual([goal]);expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
});
