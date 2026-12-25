import {createHash} from "node:crypto";
import {encode} from "@auth/core/jwt";
import {expect,test} from "@playwright/test";

const secret="pod-fulfillment-readiness-synthetic-ui-only",issuer="https://pod-fulfillment-readiness.invalid",client="pod-fulfillment-readiness-fixture";
test.skip(process.env.POD_FULFILLMENT_READINESS_FIXTURE!=="1"||process.env.AUTH_SECRET!==secret||process.env.ZITADEL_ISSUER_URL!==issuer||process.env.ZITADEL_CLIENT_ID!==client||process.env.LISTINGKIT_SDS_POD_ENABLED!=="false","isolated unconfigured UI fixture only");
for(const width of [1440,390]){
 test("POD and fulfillment preparation without execution "+width,async({page,context,baseURL},info)=>{
  const origin=new URL(baseURL!).origin;
  const namespace=createHash("sha256").update(JSON.stringify([origin,issuer,client])).digest("hex").slice(0,32);
  const name="shuomi."+namespace+".session-token",value=await encode({secret,salt:name,maxAge:600,token:{accessToken:"synthetic-pod-fulfillment-readiness",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,identity:{tenantId:"org",userId:"user",userType:"zitadel",roles:[]}}});
  await context.addCookies([{name,value,url:origin,httpOnly:true,sameSite:"Lax"}]);
  await page.setViewportSize({width,height:width===390?844:1000});
  let permitted=true,capabilityReads=0;
  const prohibited:string[]=[];
  await page.route("**/*",route=>{
   const request=route.request(),url=new URL(request.url());
   if(url.origin!==origin){prohibited.push("external "+url.origin);return route.abort();}
   if(!url.pathname.startsWith("/api/"))return route.continue();
   if(request.method()!=="GET"){prohibited.push(request.method()+" "+url.pathname);return route.abort();}
   if(url.pathname==="/api/workbench/context")return route.fulfill({json:{user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",selectionRequired:false,organizations:[{id:"org",name:"隔离测试企业",roles:["listingkit_admin"],permissions:permitted?["workbench.fulfillment.read","workbench.supply-market.read","workbench.collection.read"]:[]}]}});
   if(url.pathname==="/api/workbench/fulfillment/capabilities"){
    if(!permitted)prohibited.push("unentitled capability");
    capabilityReads++;
    return route.fulfill({json:{available:false,addressConfigured:false,realPlatformValidation:"NOT_RUN"}});
   }
   if(url.pathname.startsWith("/api/workbench/fulfillment/")||url.pathname.startsWith("/api/workbench/pod/")||url.pathname.startsWith("/api/workbench/stores")||url.pathname.startsWith("/api/workbench/collections")){
    prohibited.push(url.pathname);return route.abort();
   }
   // Existing global navigation check: this member is not a platform market operator.
   if(url.pathname.startsWith("/api/admin/supply-market/"))return route.fulfill({status:403,json:{code:"PERMISSION_DENIED"}});
   return route.fulfill({json:{}});
  });
  await page.goto("/workbench/store-center");
  await expect(page.getByRole("heading",{name:"履约管理 · 待配置"})).toBeVisible();
  await page.getByRole("link",{name:"查看履约配置要求"}).click();
  await expect(page.getByRole("heading",{name:"履约管理 · 待配置",level:1})).toBeVisible();
  await expect(page.getByText(/ERPNext HTTPS/)).toBeVisible();
  await expect(page.getByRole("link",{name:"采购管理",exact:true})).toHaveCount(0);
  await info.attach("fulfillment-"+width,{body:await page.screenshot({animations:"disabled"}),contentType:"image/png"});
  await page.goto("/workbench/store-orders/fulfill?step=purchase&storeId=original&sourceId=stored&kind=consumer_order");
  await expect(page.getByText(/ERPNext HTTPS/)).toBeVisible();
  await expect(page.getByRole("button",{name:"刷新原单与回执"})).toHaveCount(0);
  await expect(page.getByLabel("当前授权店铺")).toHaveCount(0);
  await page.goto("/workbench/supply/catalogs");
  await page.getByRole("link",{name:"SDS POD · 待配置"}).click();
  await expect(page.getByRole("heading",{name:"SDS POD · 待配置",level:1})).toBeVisible();
  await expect(page.getByText(/正式 SDS 商家账户 API 凭据/)).toBeVisible();
  await expect(page.getByRole("link",{name:"查看自有商品"})).toHaveAttribute("href","/workbench/data/mine?view=own");
  await expect(page.getByRole("link",{name:"查看我的数据与图案"})).toHaveAttribute("href","/workbench/data/mine");
  await expect(page.getByRole("button",{name:/生成|提交|创建成品/})).toHaveCount(0);
  await info.attach("pod-"+width,{body:await page.screenshot({animations:"disabled"}),contentType:"image/png"});
  expect(capabilityReads).toBeGreaterThan(0);
  permitted=false;
  const previous=capabilityReads;
  await page.goto("/workbench/supply/catalogs/sds");
  await expect(page.getByText("当前成员没有查看供应市场的权限")).toBeVisible();
  await expect(page.getByRole("link",{name:"查看自有商品"})).toHaveCount(0);
  await page.goto("/workbench/store-orders/fulfill");
  await expect(page.getByText("当前成员没有办理订单履约的权限")).toBeVisible();
  expect(capabilityReads).toBe(previous);
  expect(prohibited).toEqual([]);
 });
}

const handoffAccount="11111111-1111-4111-8111-111111111111",handoffBatch="22222222-2222-4222-8222-222222222222",handoffItem="33333333-3333-4333-8333-333333333333";
const handoffProduct={id:"6",name:"Fixture supplier template",description:"",brand:"",categoryName:"",model:""};
for(const {width,provider} of [{width:1440,provider:"printify"},{width:390,provider:"printkk"}] as const){
 test("catalog reference to original own product preparation "+width+" "+provider,async({page,context,baseURL},info)=>{
  const origin=new URL(baseURL!).origin;
  const namespace=createHash("sha256").update(JSON.stringify([origin,issuer,client])).digest("hex").slice(0,32);
  const name="shuomi."+namespace+".session-token",value=await encode({secret,salt:name,maxAge:600,token:{accessToken:"synthetic-pod-catalog-handoff",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,identity:{tenantId:"org",userId:"user",userType:"zitadel",roles:[]}}});
  await context.addCookies([{name,value,url:origin,httpOnly:true,sameSite:"Lax"}]);
  await page.setViewportSize({width,height:width===390?844:1000});
  const rejected:string[]=[],supplierReads:string[]=[],ownReads:string[]=[];
  const connection={organizationId:"org",provider,accountId:handoffAccount,revision:"1"};
  const verified={provider,accountId:handoffAccount,revision:"1",configured:true,verified:true,verifiedAt:"2026-12-25T00:00:00Z",testState:"verified",testGeneration:"1"};
  const disabled={provider:provider==="printify"?"printkk":"printify",accountId:"",revision:"0",configured:false,verified:false,testState:"unverified",testGeneration:"0"};
  const factory={id:"7",name:"Fixture factory",country:"US",region:"",city:""};
  const variantId=provider==="printify"?"21":"1234567890123456789";
  const variant={id:variantId,name:provider==="printify"?"Black M":"Fixture raw spec",options:provider==="printify"?[{name:"color",value:"Black"},{name:"size",value:"M"}]:[],placements:provider==="printify"?[{code:"",name:"",position:"front",decorationMethod:"dtg",geometry:{width:1200,height:1400,unit:"px"}}]:[],decorationMethods:provider==="printify"?["dtg"]:[],...(provider==="printkk"?{originalPrice:{amount:"7.50",currency:""}}:{})};
  const batch={id:handoffBatch,name:"Fixture own products",kind:"own",revision:2,count:1,supplyTransferSupported:true,createdAt:"2026-12-25T00:00:00Z"};
  const emptyBatch={...batch,id:"44444444-4444-4444-8444-444444444444",name:"Fixture empty batch",count:0};
  const item={id:handoffItem,batchId:handoffBatch,revision:1,createdAt:batch.createdAt,title:"Fixture independently owned finished product",source:{kind:"own",productKey:"user-owned-fixture",publicationId:handoffItem,version:"1"}};
  const owned={item,product:{title:item.title,description:"Own product only",variants:[{source_id:"own-variant",sku:"OWN-SKU",title:"OWN",price:{currency:"USD",amount:20},stock:0}]}};
  await page.route("**/*",route=>{
   const req=route.request(),url=new URL(req.url()),p=url.pathname;
   if(url.origin!==origin){rejected.push("external "+url.origin);return route.abort()}
   if(!p.startsWith("/api/"))return route.continue();
   if(req.method()!=="GET"){rejected.push(req.method()+" "+p);return route.abort()}
   if(p==="/api/workbench/context")return route.fulfill({json:{user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",selectionRequired:false,organizations:[{id:"org",name:"隔离测试企业",roles:["listingkit_admin"],permissions:["workbench.supply-market.read","workbench.collection.read","workbench.collection.manage","workbench.supply.read","workbench.supply.manage"],capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":false}}]}});
   const expectedOwner=()=>{if(req.headers()["x-expected-organization-id"]!=="org"||req.headers()["x-expected-user-id"]!=="user")rejected.push("wrong owner "+p)};
   if(p==="/api/workbench/pod/supplier-accounts"){expectedOwner();return route.fulfill({json:[verified,disabled]})}
   if(p==="/api/workbench/pod/supplier-catalog/list"){expectedOwner();supplierReads.push("list");return route.fulfill({json:{connection,page:1,size:10,total:1,items:[handoffProduct],keyword:"",categoryId:"",productType:""}})}
   if(p==="/api/workbench/pod/supplier-catalog/detail"){
    expectedOwner();const manufacture=url.searchParams.get("manufacturerId")||"";supplierReads.push("detail:"+manufacture);
    return route.fulfill({json:{connection,product:handoffProduct,productId:"6",manufacturerId:manufacture,manufacturers:provider==="printify"?[factory]:[],variants:provider==="printkk"||manufacture==="7"?[variant]:[],variantFilter:manufacture==="7"?"available_subset":"",printGroups:provider==="printkk"?[{whole:true,areas:[{code:"1",name:"Whole",position:"",decorationMethod:""}]}]:[],missing:[]}});
   }
   if(p==="/api/workbench/collections/batches"){expectedOwner();ownReads.push("batches");return route.fulfill({json:{items:[batch,emptyBatch],total:2}})}
   if(p==="/api/workbench/collections/batches/"+handoffBatch+"/items"){expectedOwner();ownReads.push("items");return route.fulfill({json:{items:[item],total:1}})}
   if(p==="/api/workbench/collections/batches/"+emptyBatch.id+"/items"){expectedOwner();ownReads.push("empty");return route.fulfill({json:{items:[],total:0}})}
   if(p==="/api/workbench/collections/items/"+handoffItem){expectedOwner();ownReads.push("item");return route.fulfill({json:owned})}
   if(p==="/api/workbench/collections/batches/"+handoffBatch){expectedOwner();ownReads.push("batch");return route.fulfill({json:batch})}
   if(p.startsWith("/api/workbench/pod/")||p.startsWith("/api/workbench/collections")||p.startsWith("/api/workbench/stores")||p.startsWith("/api/workbench/supply-chain")){
    rejected.push(p);return route.abort()
   }
   if(p.startsWith("/api/admin/supply-market/"))return route.fulfill({status:403,json:{code:"PERMISSION_DENIED"}});
   return route.fulfill({json:{}});
  });
  await page.goto("/workbench/supply/catalogs/selection");
  await page.getByLabel("POD 供应商").selectOption(provider);await page.getByRole("button",{name:"查询货盘"}).click();await page.getByRole("button",{name:"查看详情",exact:true}).click();
  if(provider==="printify"){await page.getByLabel("印刷工厂").selectOption("7");await page.getByRole("button",{name:"查看该工厂款式"}).click()}
  const handoff=page.getByRole("region",{name:"POD 商品资料准备"});
  await handoff.getByLabel("准备参考规格").selectOption(variantId);
  await expect(handoff.getByText("库存、运费与完整采购成本：未提供")).toBeVisible();
  await expect(handoff.getByText(/目录参考，不建立供货商品与自有成品的事实关联/)).toBeVisible();
  if(provider==="printkk")await expect(handoff.getByText(/7.50（币种未提供）/)).toBeVisible();
  else await expect(handoff.getByText(/1200 × 1400 px/)).toBeVisible();
  expect(ownReads).toEqual([]);
  await handoff.getByRole("button",{name:"选择已拥有的自有成品"}).click();
  await handoff.getByLabel("我的数据批次").selectOption(handoffBatch);
  await handoff.getByRole("button",{name:item.title}).click();
  const next=handoff.getByRole("link",{name:"确认自有成品，进入草稿准备"});
  await expect(next).toHaveAttribute("href","/workbench/data/mine/own/"+handoffItem+"/prepare");
  await handoff.getByLabel("我的数据批次").selectOption(emptyBatch.id);
  await expect(handoff.getByText("当前页没有可选择的自有商品。")).toBeVisible();
  await expect(next).toHaveCount(0);
  await handoff.getByLabel("我的数据批次").selectOption("");
  await expect(next).toHaveCount(0);
  await handoff.getByLabel("我的数据批次").selectOption(handoffBatch);
  await expect(next).toHaveCount(0);
  await handoff.getByRole("button",{name:item.title}).click();
  await expect(next).toHaveAttribute("href","/workbench/data/mine/own/"+handoffItem+"/prepare");
  expect(ownReads.filter(v=>v==="empty")).toHaveLength(1);
  const area=await handoff.boundingBox();expect(area?.x).toBeGreaterThanOrEqual(0);expect((area?.x??0)+(area?.width??width+1)).toBeLessThanOrEqual(width+1);
  await info.attach("catalog-handoff-"+width,{body:await page.screenshot({animations:"disabled"}),contentType:"image/png"});
  await next.click();
  await expect(page.getByRole("heading",{name:"转入并填写待补全草稿",level:1})).toBeVisible({timeout:30000});
  await expect(page.getByText("确认来源版本")).toBeVisible({timeout:15000});
  await expect(page.getByRole("button",{name:"确认转入并填写草稿"})).toBeEnabled({timeout:15000});
  await expect(page.getByRole("cell",{name:"OWN-SKU",exact:true})).toBeVisible();
  expect(ownReads.filter(v=>v==="item").length).toBeGreaterThanOrEqual(3);
  expect(supplierReads).toEqual(provider==="printify"?["list","detail:","detail:7"]:["list","detail:"]);
  expect(rejected).toEqual([]);
 });
}
