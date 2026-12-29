import { createHash } from "node:crypto";
import { encode } from "@auth/core/jwt";
import { expect, test, type Page } from "@playwright/test";

const secret = "synthetic-image-analysis-test-only";
test.skip(process.env.SINGLE_IMAGE_ANALYSIS_FIXTURE !== "1" || process.env.AUTH_SECRET !== secret, "isolated synthetic UI only");

for(const direct of [false,true])test(`single-image analysis keeps the pending ${direct?"direct":"platform"} confirmation across two tabs and allows a later new check`, async ({page,context,baseURL})=>{
  test.setTimeout(120000);
  const origin=baseURL!;
  expect(origin).toMatch(/^http:\/\/127\.0\.0\.1:\d+$/);
  const namespace = createHash("sha256").update(JSON.stringify([origin,"https://image-analysis.invalid","image-analysis-fixture"])).digest("hex").slice(0,32);
  const session="shuomi."+namespace+".session-token";
  const value=await encode({secret,salt:session,maxAge:600,token:{accessToken:"synthetic-image-check",expiresAt:Math.floor(Date.now()/1000)+600,
    identityVersion:3,identity:{tenantId:"org",userId:"user",userType:"zitadel",roles:[]}}});
  await context.addCookies([{name:session,value,url:origin,httpOnly:true,sameSite:"Lax"}]);
  const item="11111111-1111-4111-8111-111111111111",batch="22222222-2222-4222-8222-222222222222";
  const path="/api/workbench/collections/items/"+item, base=path+"/images/analysis";
  const date="2026-12-10T00:00:00Z", productKey="test-product", publicationId=batch;
  const png=Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=","base64");
  const photo="https://images.invalid/product.png", bytes=createHash("sha256").update(png).digest("hex");
  const binding={contextKind:"own_product",contextId:item}, image={...binding,catalogVersion:"1",publicationId};
  const prepared=(key:string)=>({...image,requestKey:key,unitVersion:"ai-micropoint-v1",status:"prepared",stopReason:"",runId:"",kind:"source",imageId:"img",
    modelId:"fixture-mini",preparationId:key,configurationDigest:bytes,sendAvailable:true,selectionDigest:bytes,contentSha256:bytes,
    ...(direct?{billingMode:"usage_only",maximumMicropoints:"0"}:{maximumMicropoints:"1000001"}),actualMicropoints:"",width:1,height:1});
  const requests:string[]=[], confirms:string[]=[], reads:string[]=[];
  const sent=Promise.withResolvers<void>(),release=Promise.withResolvers<void>();
  let settled=false,available=true;
  const unexpectedReads:string[]=[];
  await context.route("**/*",async route=>{
    const req=route.request(),url=new URL(req.url()),p=url.pathname;
    if(req.url()===photo||p==="/api/image-proxy")return route.fulfill({contentType:"image/png",body:png});
    if(url.origin!==origin)return route.abort();
    if(!p.startsWith("/api/"))return route.continue();
    const json=(body:unknown,status=200)=>route.fulfill({json:body,status});
    if(!available&&p.startsWith(base))unexpectedReads.push(p);
    if(p==="/api/workbench/context")return json({imageAnalysisAvailable:available,user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",selectionRequired:false,
      aiWorkbenchAvailable:true,aiWorkbenchPlanningReadiness:"AVAILABLE",organizations:[{id:"org",name:"合成企业",roles:["listingkit_admin"],
        permissions:["workbench.agent.use","local_agent.write","workbench.collection.read","workbench.supply.read","workbench.supply.manage","listingkit.image_agent.read","listingkit.image_agent.write"],
        capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":false}}]});
    if(p===path)return json({item:{id:item,batchId:batch,revision:1,source:{productKey,publicationId,version:"1",kind:"own"},createdAt:date},
      product:{title:"图片检查合成商品",images:[{url:photo}]}});
    if(p.endsWith("/execution-modes/registered_agent/product.image.agent"))return json({
      subject:{kind:"registered_agent",id:"product.image.agent"},definition:{id:"product.image.agent",version:"v1"},mode:"default",
      revision:"0",policyVersion:"agent-execution-policy-v1",canConfigure:false,updatedAt:date,updatedBy:""});
    if(p===base)return json({...image,productKey,ready:true,reason:"",inventoryStatus:"NOT_READY",inventoryDigest:"",choices:[{kind:"source",id:"img",url:photo}]});
    if(p===base+"/runs")return json({...binding,items:[],nextCursor:""});
    if(p===base+"/prepare"){
      const key=req.headers()["idempotency-key"];requests.push(key);
      return json(prepared(key));
    }
    if(p.startsWith(base+"/by-key/")){
      const [key,action]=p.slice((base+"/by-key/").length).split("/");
      if(action==="preview")return route.fulfill({contentType:"image/png",body:png});
      if(action==="confirm"){
        confirms.push(key);
        expect(req.postDataJSON()).toEqual({version:"selected-image-v2",preparationId:key,configurationDigest:bytes,selectionDigest:bytes,contentSha256:bytes,modelId:"fixture-mini"});
        sent.resolve();await release.promise;
        return json({code:"OUTCOME_UNKNOWN"},503);
      }
      reads.push(key);
      return json(settled&&key===confirms[0]?{...prepared(key),sendAvailable:false,status:"completed",runId:item,actualMicropoints:direct?"0":"31",
        opinion:{observations:[],suggestions:[],unknowns:["已读取原检查"]}}:prepared(key));
    }
    return json({code:"NOT_FOUND"},404);
  });
  const button=(p:Page,name:string)=>p.getByRole("button",{name,exact:true});
  const openPanel=async (p:Page)=>{
    await p.goto("/workbench/data/mine/own/"+item);
    await button(p,"整理商品图片").click();
    await p.getByText("手动生图和返工",{exact:true}).click();
  };
  const open=async (p:Page)=>{
    await openPanel(p);
    await p.getByLabel("待检查图片").selectOption("source:img");
    await button(p,"核对所选图片").click();
    await expect(button(p,"发送所选图片并检查")).toBeEnabled();
    await expect(p.getByLabel("原检查结果")).toContainText(direct?"不扣 AI 点数":"按实际用量扣点");
  };
  const other=await context.newPage();
  await other.setViewportSize({width:390,height:844});
  await open(other);
  await open(page);
  expect(requests).toHaveLength(2);
  expect(requests[0]).not.toBe(requests[1]);
  try{
    await button(page,"发送所选图片并检查").click();
    await sent.promise;
    await other.bringToFront();
    await expect(other.getByText("原请求编号："+requests[1])).toBeVisible();
    await button(other,"核实原请求").click();
    await expect(other.getByText(/另一页面正在处理/)).toBeVisible();
    expect(reads).toEqual([]);
  }finally{release.resolve()}
  await expect(page.getByText(/结果尚未确认，请核实/)).toBeVisible();
  await expect(button(other,"核对所选图片")).toBeDisabled();
  await expect(button(other,"发送所选图片并检查")).not.toBeVisible();
  settled=true;
  await button(other,"核实原请求").click();
  await expect(other.getByText("已读取原检查")).toBeVisible();
  if(direct){
    await expect(other.getByLabel("原检查结果")).toContainText("不扣 AI 点数");
    await expect(other.getByText(/实际 0 点/)).toHaveCount(0);
  }else{
    await other.getByText("查看原检查用量记录").click();
    await expect(other.getByText(/实际 0.000031 点/)).toBeVisible();
  }
  await expect(button(page,"发送所选图片并检查")).not.toBeVisible();
  await expect(page.getByText(/结果尚未确认，请核实/)).not.toBeVisible();
  expect(reads).toEqual([requests[1]]);
  expect(confirms).toEqual([requests[1]]);
  await button(other,"核对所选图片").click();
  await expect(button(other,"发送所选图片并检查")).toBeEnabled();
  expect(new Set(requests).size).toBe(3);
  available=false;
  for(const tab of [page,other]){
    await openPanel(tab);
    await expect(tab.getByText(/暂不提供单图检查/)).toBeVisible();
    await expect(tab.getByText("原请求编号："+requests[2])).toBeVisible();
    await expect(button(tab,"核实原请求")).toHaveCount(0);
    await expect(button(tab,"发送所选图片并检查")).toHaveCount(0);
  }
  expect(unexpectedReads).toEqual([]);
  expect(confirms).toEqual([requests[1]]);
});
