import {createHash} from "node:crypto";
import {encode} from "@auth/core/jwt";
import {test,expect,type Locator} from "@playwright/test";

const root="/workbench/tools",org="fixture-tool-org",actor="tool-fixture-admin";
const tool={
 id:"product-acquisition",version:"0.1.0",name:"商品采集插件",category:"采集",description:"采集1688商品标题、主图、规格与价格等基础数据",
 status:"AVAILABLE",reason:"",activation:null,localCapture:true,onlineCapture:false,download:false,
};
const permissions=["workbench.tools.read","workbench.tools.manage","workbench.tools.customize"];
test.skip(process.env.TOOL_MARKET_UI_FIXTURE !== "1" ||
  process.env.AUTH_SECRET !== "tool-market-ui-synthetic-fixture-only",
  "requires the isolated tool market with a synthetic session");

test("shows actual local, download and online statuses without calling acquisition",async({page,context,baseURL},info)=>{
 const origin=baseURL!;
 const salt="shuomi."+createHash("sha256").update(JSON.stringify([origin,"https://tool-market-ui.invalid","tool-market-ui-fixture"])).digest("hex").slice(0,32)+".session-token";
 const session=await encode({secret:"tool-market-ui-synthetic-fixture-only",salt,maxAge:600,token:{accessToken:actor,expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,
  identity:{tenantId:org,userId:actor,userType:"zitadel",roles:[]}}});
 await context.addCookies([{name:salt,value:session,url:origin,httpOnly:true,sameSite:"Lax"},{name:"shuomi_effective_organization",value:org,url:origin,sameSite:"Lax"}]);
 await page.addInitScript(()=>localStorage.setItem("listingkit-theme","light"));
 const marketReads:string[]=[],writes:string[]=[],external:string[]=[],unhandled:string[]=[];
 let enabled=true;
 await page.route("**/*",async route=>{
  const req=route.request(),u=new URL(req.url());
  if(u.origin!==origin){external.push(u.host);return route.abort();}
  if(u.pathname.startsWith("/api/")&&req.method()!=="GET"){writes.push(u.pathname);return route.abort();}
  if(u.pathname==="/api/workbench/context")return route.fulfill({json:{user:{id:actor},homeOrganizationId:org,effectiveOrganizationId:org,effectiveMemberId:"fixture-member",selectionRequired:false,aiWorkbenchAvailable:false,organizations:[{
   id:org,name:"工具市场隔离验收企业",roles:["listingkit_admin"],permissions,
  }]}});
  if(u.pathname==="/api/tool-market/market"||u.pathname==="/api/tool-market/mine"){
   marketReads.push(u.pathname);
   const view={...tool,...(!enabled?{status:"UNAVAILABLE",localCapture:false,reason:"当前安装尚未接入采集能力"}:{}),
    ...(u.pathname.endsWith("/mine")?{activation:{toolId:tool.id,enabled:true,revision:"1",updatedAt:"2026-12-18T08:00:00Z"}}:{})};
   return route.fulfill({json:{tools:[view],canManage:true,canCustomize:true}});
  }
  if(u.pathname.startsWith("/api/")){unhandled.push(u.pathname);return route.abort();}
  return route.continue();
 });
 async function facts(group:Locator,values:string[]){
  const checks=["本地接收","插件包下载","在线采集"];
  for(const [index,label] of checks.entries())await expect(group.getByText(label,{exact:true}).locator("xpath=following-sibling::dd")).toHaveText(values[index]);
 }
 const capture=async(file:string)=>{
  expect(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1)).toBe(true);
  await page.screenshot({path:info.outputPath(file),animations:"disabled"});
 };
 await page.setViewportSize({width:1440,height:900});await page.goto(root);
 await page.getByRole("navigation",{name:"工具市场入口"}).getByRole("link",{name:/浏览官方工具/}).click({timeout:70000});
 await expect(page.getByRole("heading",{name:"官方工具",level:1})).toBeVisible({timeout:70000});
 const trigger=page.getByRole("button",{name:"介绍"}),ready=page.getByLabel("采集配置状态");
 await facts(ready,["入口已配置","不可下载","未开放"]);
 await expect(page.getByText("已开放",{exact:true})).toHaveCount(0);
 await capture("tool-market-readiness-1440.png");
 await page.setViewportSize({width:390,height:844});await capture("tool-market-readiness-390.png");
 await trigger.focus();await page.keyboard.press("Enter");
 const infoDialog=page.getByRole("dialog",{name:"商品采集插件"});
 await facts(infoDialog.getByLabel("采集配置状态"),["入口已配置","不可下载","未开放"]);
 await expect(infoDialog.getByText(/不代表本机已安装插件或已验证采集/)).toBeVisible();
 await capture("tool-market-introduction-390.png");
 await page.keyboard.press("Escape");await expect(trigger).toBeFocused();
 await page.getByRole("group",{name:"页面操作"}).getByRole("link",{name:"我的工具"}).click();
 await expect(page.getByText(/本地接收入口已配置，不代表浏览器已安装插件/)).toBeVisible();
 await expect(page.getByRole("button",{name:"当前安装未配置插件包"})).toBeDisabled();
 await expect(page.getByRole("button",{name:"当前安装未开放在线采集"})).toBeDisabled();
 await expect(page.getByRole("link",{name:"在线采集"})).toHaveCount(0);
 await capture("tool-market-mine-390.png");
 enabled=false;await page.goto(root+"/official");
 await facts(ready,["未开放","不可下载","未开放"]);
 await expect(page.getByRole("button",{name:"立即启用"})).toHaveCount(0);
 await trigger.click();await expect(infoDialog).toBeVisible();
 expect(new Set(marketReads)).toEqual(new Set(["/api/tool-market/market","/api/tool-market/mine"]));
 expect(writes).toEqual([]);expect(external).toEqual([]);expect(unhandled).toEqual([]);
});
