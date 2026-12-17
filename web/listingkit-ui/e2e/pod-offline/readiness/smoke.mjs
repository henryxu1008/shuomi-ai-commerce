import {chromium} from "@playwright/test";
import {createHmac,createHash,randomUUID} from "node:crypto";
import {readFileSync} from "node:fs";
const origin=process.env.PREVIEW_TEST_ORIGIN, scenario=process.env.PREVIEW_TEST_SCENARIO;
const key=process.env.PREVIEW_TEST_SESSION_KEY,scope=readFileSync(process.env.PREVIEW_TEST_IDENTITY_FILE,"utf8");
if(!/^http:\/\/127\.0\.0\.1:[1-9]\d{1,4}$/.test(origin||"")||!/^[a-f0-9]{64}$/.test(key||""))throw Error("isolated localhost only");
const exp=String(Math.floor(Date.now()/1000)+300),nonce=randomUUID(),scopeHash=createHash("sha256").update(scope).digest("hex");
function sign(hash){
 return createHmac("sha256",key).update(["session","shuomi-pod-readiness-offline-v1",exp,nonce,hash].join("\n")).digest("hex");
}
const session={name:"pod-readiness-offline",value:exp+"."+nonce+"."+sign(scopeHash),domain:"127.0.0.1",path:"/",httpOnly:true,sameSite:"Strict"};
const browser=await chromium.launch({executablePath:"C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe",headless:true,args:["--disable-background-networking","--disable-component-update","--disable-sync","--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1"]});
const url=origin+"/workbench/listing/waiting?mode=pod-readiness-offline";
const api=origin+"/api/workbench/pod-readiness-offline/check";
const expected={
 normal:"READ_CHECKS_PASSED",mobile:"READ_CHECKS_PASSED",missing:"BINDING_MISSING",binding:"BINDING_UNVERIFIED",role:"AUTHORITY_DENIED",revoked:"AUTHORITY_DENIED",expired:"AUTHORITY_EXPIRED",mid_revoke:"AUTHORITY_DENIED",
 credential_write:"CREDENTIAL_NOT_READ_ONLY",credential_unknown:"CREDENTIAL_UNVERIFIED",credential_expired:"CREDENTIAL_EXPIRED",
 shop:"INSTALLATION_UNVERIFIED",app:"INSTALLATION_UNVERIFIED",installation:"INSTALLATION_UNVERIFIED",version:"INSTALLATION_UNVERIFIED",
 scope_write:"INSTALLATION_SCOPE_NOT_READ_ONLY",scope_unknown:"INSTALLATION_SCOPE_NOT_READ_ONLY",
 undefined:"DEFINITION_NOT_FOUND",legacy:"DEFINITION_UNVERIFIED",owner:"DEFINITION_UNVERIFIED",public:"DEFINITION_UNVERIFIED",
}[scenario];
if(!expected&&scenario!=="off")throw Error("unknown fixture scenario");
const ensure=(v,msg)=>{if(!v)throw Error(msg)};
try {
 const headers={"referer":url,"sec-fetch-site":"same-origin"};
 if(scenario==="off"){
  const context=await browser.newContext();
  await context.addCookies([session]);
  const got=await Promise.all([context.request.get(url),context.request.get(api,{headers})]);
  ensure(got[0].status()===404&&got[1].status()===404,"signed session activated OFF mode");
  console.log(JSON.stringify({scenario,page:404,check:404}));
  process.exitCode=0;
 } else {
 const noCookie=await browser.newContext();
 ensure((await noCookie.request.get(url)).status()===404,"unsigned page opened");
 ensure((await noCookie.request.get(api,{headers})).status()===404,"unsigned read allowed");
 await noCookie.close();
 const viewport=scenario==="normal"?{width:1440,height:900}:{width:390,height:844};
 const context=await browser.newContext({viewport});
 await context.route("**/*",r=>r.request().url().startsWith(origin+"/")?r.continue():r.abort());
 await context.addCookies([session]);
 ensure((await context.request.get(origin+"/api/workbench/context")).status()===401,"ordinary context accepted preview cookie");
 ensure((await context.request.get(api,{headers:{...headers,Origin:"http://127.0.0.1:1"}})).status()===404,"foreign origin");
 ensure((await context.request.get(api+"?shop=another",{headers})).status()===404,"target override");
 ensure((await context.request.post(api,{headers:{...headers,Origin:origin}})).status()===405,"write method got routed");
 const other=await browser.newContext();
 await other.addCookies([{...session,value:exp+"."+nonce+"."+sign("0".repeat(64))}]);
 ensure((await other.request.get(api,{headers})).status()===404,"foreign scope");
 await other.close();
 const page=await context.newPage();
 let checks=0,write=0;
 page.on("request",req=>{if(req.url().startsWith(api)){checks++;if(req.method()!=="GET")write++}});
 page.setDefaultTimeout(50000);
 ensure((await page.goto(url))?.ok(),"preview page not reachable");
 await page.getByRole("heading",{name:"Shopify 离线只读核验"}).waitFor();
 await page.getByText("尚未核验").waitFor();
 await page.getByText(/商户在后台可读、不可编辑，店面和客户不可读/).waitFor();
 ensure(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth),"horizontal overflow");
 ensure(checks===0,"page prefetched checks before action");
 const button=page.getByRole("button",{name:"核验店铺"});
 await button.focus();
 const started=page.waitForResponse(r=>r.url()===api);
 await page.keyboard.press("Enter");
 const response=await started;
 const result=await response.json();
 ensure(response.ok()&&result.status===expected,"unexpected diagnostic "+result.status);
 ensure(response.headers()["cache-control"]?.includes("no-store"),"missing no-store");
 ensure(Object.keys(result).every(name=>["status","installation","credential"].includes(name)),"raw receipt field leaked");
 ensure(!JSON.stringify(result).match(/gid:|myshopify|read_products|write_products|secret|token/i),"raw scope or identifiers leaked");
 ensure((result.installation==="READ_ONLY"&&result.credential==="SYNTHETIC_READ_ONLY")||expected!=="READ_CHECKS_PASSED","missing independent facts");
 ensure(await page.getByRole("button",{name:/创建草稿|授权店铺|确认创建/}).count()===0,"write control present");
 ensure(checks===1&&write===0,"wrong action count");
 await context.close();
 console.log(JSON.stringify({scenario,viewport,firstRenderChecks:0,explicitChecks:checks,writeRequests:write,
  noCookie:404,wrongScope:404,foreignOrigin:404,scopeOverride:404,writeMethod:405,ordinaryContext:401,result}));
}
}finally{await browser.close()}
