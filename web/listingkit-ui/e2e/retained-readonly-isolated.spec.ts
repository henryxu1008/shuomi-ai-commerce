import {createHash} from "node:crypto";
import {encode} from "@auth/core/jwt";
import {expect,test} from "@playwright/test";

const secret="retained-readonly-synthetic-ui-only",issuer="https://retained-readonly.invalid",client="retained-readonly-fixture";
test.skip(process.env.RETAINED_READONLY_FIXTURE!=="1"||process.env.AUTH_SECRET!==secret||process.env.ZITADEL_ISSUER_URL!==issuer||process.env.ZITADEL_CLIENT_ID!==client,"isolated read-only UI fixture only");

const productID="d6f6ca0a-27e2-4c4a-b1aa-4505110ae635";
const record={
 storeId:productID,syncId:productID,id:"fixture-spu",observedAt:"2026-10-09T01:00:00Z",
 product:{id:"fixture-spu",skcs:[{id:"fixture-skc",sellerCode:"",title:"Stored fixture shoe",imageUrl:"https://retained-readonly.invalid/fixture.jpg",site:"shein-us",siteStatus:null,skus:[{id:"fixture-sku",sellerSku:"",prices:[],costs:[],inventory:[]}]}]},
};
const empty={items:[],next:"",summary:{total:0,active:0,offShelf:0,today:0,todayUnknown:0,pending:0,transit:0,exceptional:0,unknown:0},syncs:[],latest:[],complete:false};
const scope={organizationId:"org",userId:"user"};
const contextData={user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",selectionRequired:false,
 storeObservationsAvailable:true,storeObservationsHistoryReadOnly:true,browserKernelCatalogOnly:true,
 organizations:[{id:"org",name:"隔离测试企业",roles:["listingkit_admin","listingkit.platform_admin"],permissions:["listingkit.platform_admin","workbench.store.read","workbench.store.products.read","workbench.store.products.sync","workbench.store.orders.read","workbench.store.orders.sync"]}]};
const saved=JSON.stringify({key:productID,input:{kind:"products",stores:[productID]}});
for(const width of [1440,390]){
 test("retained store and browser catalog read only "+width,async({page,context,baseURL},info)=>{
  const origin=new URL(baseURL!).origin;
  const namespace=createHash("sha256").update(JSON.stringify([origin,issuer,client])).digest("hex").slice(0,32);
  const name="shuomi."+namespace+".session-token",value=await encode({secret,salt:name,maxAge:600,token:{accessToken:"synthetic-retained-readonly",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,identity:{tenantId:"org",userId:"user",userType:"zitadel",roles:["listingkit.platform_admin"]}}});
  await context.addCookies([{name,value,url:origin,httpOnly:true,sameSite:"Lax"}]);
  await page.addInitScript(pending=>sessionStorage.setItem("store-observations:org:user:products",pending),saved);
  await page.setViewportSize({width,height:width===390?844:1000});
  const prohibited:string[]=[], reads:string[]=[];
  await page.route("**/*",route=>{
   const request=route.request(),url=new URL(request.url());
   if(url.origin!==origin){prohibited.push("external "+url.origin);return route.abort();}
   if(!url.pathname.startsWith("/api/"))return route.continue();
   if(request.method()!=="GET"){prohibited.push(request.method()+" "+url.pathname);return route.abort();}
   if(url.pathname==="/api/workbench/context") return route.fulfill({json:contextData});
   if(url.pathname==="/api/workbench/stores") {
    expect(url.searchParams.get("platform")).toBe("shein");
    return route.fulfill({json:{items:[],pagination:{page:1,pageSize:100,total:0}}});
   }
   if(url.pathname.startsWith("/api/workbench/store-observations/")){
    reads.push(url.pathname);
    if(/^\/api\/workbench\/store-observations\/(products|orders)\/capabilities$/.test(url.pathname)){
     const kind=url.pathname.includes("/products/")?"products":"orders";
     return route.fulfill({json:{...scope,data:{historyReadOnly:true,available:true,runtimeReady:false,providerConfigured:false,canSync:false,kind,site:kind==="products"?"store-native":"shein-us",platformUrl:kind==="products"?"":"https://sellerhub.shein.com/"}}});
    }
    if(url.pathname==="/api/workbench/store-observations/products")return route.fulfill({json:{...scope,data:{...empty,items:[record],summary:{...empty.summary,total:1}}}});
    if(url.pathname==="/api/workbench/store-observations/orders")return route.fulfill({json:{...scope,data:empty}});
    prohibited.push(url.pathname);return route.abort();
   }
   if(url.pathname==="/api/account/kernel-releases"){reads.push(url.pathname);return route.fulfill({json:{catalogOnly:true,releases:[{releaseId:productID,version:"150.0.7871.186",os:"windows",arch:"amd64",minClientVersion:"1.8.0",maxClientVersionExclusive:"",recommended:false}],nextCursor:""}});}
   if(url.pathname.startsWith("/api/account/kernel-releases/")){prohibited.push(url.pathname);return route.abort();}
   return route.fulfill({json:{}});
  });
  await page.goto("/workbench/store-products");
  await expect(page.getByText(/仅查看已保存的 SHEIN 美国站商品/)).toBeVisible();
  await expect(page.getByText("Stored fixture shoe")).toBeVisible();
  await expect(page.getByRole("button",{name:"同步商品"})).toHaveCount(0);
  await page.getByRole("button",{name:"查看已保存规格"}).click();
  await expect(page.getByText("SKU fixture-sku")).toBeVisible();
  await info.attach("stored-product-"+width,{body:await page.screenshot(),contentType:"image/png"});
  expect(await page.evaluate(()=>sessionStorage.getItem("store-observations:org:user:products"))).toBe(saved);
  await page.goto("/workbench/store-orders/records");
  await expect(page.getByText(/仅查看已保存的 SHEIN 美国站订单/)).toBeVisible();
  await expect(page.getByText("暂无已保存的记录")).toBeVisible();
  await expect(page.getByRole("button",{name:"同步订单"})).toHaveCount(0);
  await info.attach("stored-orders-"+width,{body:await page.screenshot(),contentType:"image/png"});
  await page.goto("/workbench/account/organization/kernel-releases");
  await expect(page.getByText(/发行目录仅供管理员只读查看/)).toBeVisible();
  await expect(page.getByText("150.0.7871.186")).toBeVisible();
  await expect(page.getByRole("link",{name:"登记内核"})).toHaveCount(0);
  await info.attach("kernel-catalog-"+width,{body:await page.screenshot(),contentType:"image/png"});
  await page.goto("/workbench/account/organization/kernel-releases/new");
  await expect(page.getByRole("heading",{name:"内核发行目录仅限只读"})).toBeVisible();
  await expect(page.getByRole("button",{name:"登记并核实"})).toHaveCount(0);
  expect(prohibited).toEqual([]);
  expect(new Set(reads)).toEqual(new Set(["/api/workbench/store-observations/products/capabilities","/api/workbench/store-observations/products","/api/workbench/store-observations/orders/capabilities","/api/workbench/store-observations/orders","/api/account/kernel-releases"]));
 });
}
