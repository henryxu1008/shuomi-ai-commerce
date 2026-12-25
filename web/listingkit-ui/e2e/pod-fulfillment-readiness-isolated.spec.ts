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
