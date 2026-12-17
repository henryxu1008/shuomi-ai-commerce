import {chromium} from "@playwright/test";
import {createHmac,createHash,randomUUID} from "node:crypto";
import {readFileSync} from "node:fs";
const origin=process.env.PREVIEW_TEST_ORIGIN, scenario=process.env.PREVIEW_TEST_SCENARIO;
const key=process.env.PREVIEW_TEST_SESSION_KEY,scope=readFileSync(process.env.PREVIEW_TEST_IDENTITY_FILE,"utf8");
if(!/^http:\/\/127\.0\.0\.1:[1-9]\d{1,4}$/.test(origin||"")||!/^[a-f0-9]{64}$/.test(key||""))throw Error("isolated localhost only");
const exp=String(Math.floor(Date.now()/1000)+300),nonce=randomUUID(),scopeHash=createHash("sha256").update(scope).digest("hex");
const sig=createHmac("sha256",key).update(["session","shuomi-pod-offline-browser-v1",exp,nonce,scopeHash].join("\n")).digest("hex");
const session={name:"pod-offline-preview",value:exp+"."+nonce+"."+sig,domain:"127.0.0.1",path:"/",httpOnly:true,sameSite:"Strict"};
const browser=await chromium.launch({executablePath:"C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe",headless:true,args:["--disable-background-networking","--disable-component-update","--disable-sync","--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1"]});
const url=origin+"/workbench/listing/waiting?mode=pod-offline-preview";
const api=origin+"/api/workbench/pod-offline-preview/";
const counts={};
const ensure=(v,msg)=>{if(!v)throw Error(msg)};
try {
 const unsigned=await browser.newContext();
 await unsigned.route("**/*",r=>r.request().url().startsWith(origin+"/")?r.continue():r.abort());

 const response=await unsigned.request.get(url);
 ensure(response?.status()===404,"unsigned preview page did not fail closed");
 const bffOff=await unsigned.request.get(api+"receipt");
 ensure(bffOff.status()===404,"unsigned BFF did not fail closed");
 await unsigned.close();
 const context=await browser.newContext({viewport:scenario==="normal"?{width:1440,height:900}:{width:390,height:844}});
 await context.route("**/*",r=>r.request().url().startsWith(origin+"/")?r.continue():r.abort());
 await context.addCookies([session]);
 if(scenario==="off"){
  const replies=await Promise.all([context.request.get(url),context.request.get(api+"receipt")]);
  ensure(replies[0].status()===404&&replies[1].status()===404,"signed cookie opened disabled draft mode");
  console.log(JSON.stringify({scenario,page:404,receipt:404}));
 }else{
ensure((await context.request.get(origin+"/api/workbench/context")).status()===401,"ordinary context accepted preview session");
 const alien=await context.request.post(api+"preview",{headers:{Origin:"http://127.0.0.1:1"}});
 ensure(alien.status()===404,"different origin reached a preview action");
 const otherScope=await browser.newContext();
 const wrongSig=createHmac("sha256",key).update(["session","shuomi-pod-offline-browser-v1",exp,nonce,"0".repeat(64)].join("\n")).digest("hex");
 await otherScope.addCookies([{...session,value:exp+"."+nonce+"."+wrongSig}]);
 ensure((await otherScope.request.get(api+"receipt")).status()===404,"other scope opened a receipt");
 await otherScope.close();
 function watch(p) {p.on("response",r=>{if (r.url().startsWith(api)){const path=r.url().slice(api.length);counts[path]=(counts[path]||0)+1; if(path==="confirm")void r.json().then(v=>console.log("confirm response",r.status(),v.status),()=>{})}})}
 const page=await context.newPage();page.setDefaultTimeout(70000);page.setDefaultNavigationTimeout(90000);watch(page);
 ensure((await page.goto(url))?.ok(),"signed page didn't open");
 const area=page.getByRole("region",{name:"POD 离线刊登预览"});
 await page.getByRole("heading",{name:"POD 离线刊登预览"}).waitFor();
 const x=await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth);
 ensure(x,"horizontal overflow");
 if(scenario==="stale"){
  await page.getByText("暂不能确认，不会发送").waitFor();
  ensure(await page.getByRole("button",{name:"核对离线刊登资料"}).count()===0,"stale product could open the confirm path");
 }else{
  const first=page.getByRole("button",{name:"核对离线刊登资料"});
  await first.waitFor();await first.focus();await page.keyboard.press("Enter");
  const confirm=page.getByRole("button",{name:"确认创建一份离线草稿"});
  await confirm.waitFor();
  if(scenario==="normal"){
   const second=await context.newPage();watch(second);
   await second.goto(url);
   await second.getByRole("button",{name:"核对离线刊登资料"}).click();
   const other=second.getByRole("button",{name:"确认创建一份离线草稿"});
   await other.waitFor();
   const pending=page.waitForResponse(r=>r.url()===api+"confirm", {timeout:20000});
   await confirm.evaluate(el=>{el.click();el.click()});
   const accepted=await pending;
   ensure((await accepted.json()).status==="CONFIRMED","first confirm didn't yield a verified DRAFT");
   await Promise.all([page.reload(),second.reload()]);
   await page.getByText("离线草稿已核实").waitFor();
   await second.getByText("离线草稿已核实").waitFor();
  }else{
   await confirm.evaluate(el=>{el.click();el.click()});
   await page.getByText(scenario==="lost"?"结果待核对，不会重新提交":scenario==="before_claim"?"暂不能确认，不会发送":"离线草稿已核实").waitFor();
  }
  await page.reload();
  if(scenario==="lost"||scenario==="before_claim") {
   await page.getByText("结果待核对，不会重新提交").waitFor();
   ensure(await page.getByText(/gid:\/\/shopify/).count()===0,"unknown returned a GID");
   if(scenario==="before_claim") {
    const tab=await context.newPage();watch(tab);
    await tab.goto(url);
    await tab.getByText("结果待核对，不会重新提交").waitFor();
    ensure(await tab.getByRole("button",{name:"核对离线刊登资料"}).count()===0,"new tab reopened first send");
   }
   await page.getByRole("button",{name:"只读核对原结果"}).click();
   await page.getByText("结果待核对，不会重新提交").waitFor();
  }else if(["revoke","head","image"].includes(scenario)){
   await page.getByText("暂不能确认，不会发送").waitFor();
   ensure(await page.getByText(/gid:\/\/shopify/).count()===0,"stale evidence returned a GID");
  }else{
   await page.getByText("离线草稿已核实").waitFor();
   await page.getByText("gid://shopify/Product/15").waitFor();
  }
  ensure(await page.getByRole("button",{name:"确认创建一份离线草稿"}).count()===0,"result can reopen confirm");
 }
 await context.close();
 console.log(JSON.stringify({scenario,viewport:scenario==="normal"?1440:390,counts,unsignedPage:404,unsignedBFF:404,wrongScope:404,otherOrigin:404,ordinaryContext:401}));
}
}finally{await browser.close()}
