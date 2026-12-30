import { createHash } from "node:crypto";
import { crc32,deflateSync } from "node:zlib";
import { readFileSync } from "node:fs";
import { encode } from "@auth/core/jwt";
import { expect,test } from "@playwright/test";
import { galleryArchiveName,galleryCanvasSide,galleryFilename,galleryPhotoFrame,galleryPhotoFrameHeader,galleryReceiptStoryboard,galleryRoles,type GalleryPhotoFrame,type GallerySave,type GalleryReceipt,type GalleryRole } from "../src/lib/contracts/chat-gallery";

const secret="codex-chat-compose-synthetic-ui-only";
test.skip(process.env.CHAT_COMPOSE_UI_FIXTURE!=="1"||process.env.AUTH_SECRET!==secret,"requires the isolated synthetic UI fixture");
const id=(c:string)=>c.repeat(8)+"-"+c.repeat(4)+"-4"+c.repeat(3)+"-8"+c.repeat(3)+"-"+c.repeat(12);
const hash=(bytes:Buffer|string)=>createHash("sha256").update(bytes).digest("hex");
const basisDigest="a".repeat(64);
const date="2026-12-16T00:00:00Z";

function pngFor(stamp:string){
 const size=64;
 const color=Buffer.from(hash(stamp).slice(0,6),"hex");
 const header=Buffer.alloc(13);header.writeUInt32BE(size,0);header.writeUInt32BE(size,4);header[8]=8;header[9]=2;
 const pixels=Buffer.alloc(size*(1+size*3));
 for(let y=0;y<size;y++){for(let x=0;x<size;x++)color.copy(pixels,y*(1+size*3)+1+x*3)}
 function chunk(tag:string,body:Buffer){
  const type=Buffer.from(tag),length=Buffer.alloc(4),checksum=Buffer.alloc(4);
  length.writeUInt32BE(body.length);checksum.writeUInt32BE(crc32(Buffer.concat([type,body])));
  return Buffer.concat([length,type,body,checksum]);
 }
 return Buffer.concat([Buffer.from([137,80,78,71,13,10,26,10]),chunk("IHDR",header),chunk("IDAT",deflateSync(pixels)),chunk("IEND",Buffer.alloc(0))]);
}
function zipFor(entries:[string,Buffer][]){
 const chunks:Buffer[]=[],directory:Buffer[]=[];
 let offset=0;
 for(const [name,body] of entries){
  const filename=Buffer.from(name),local=Buffer.alloc(30),central=Buffer.alloc(46),crc=crc32(body);
  local.writeUInt32LE(0x04034b50);local.writeUInt16LE(20,4);local.writeUInt32LE(crc,14);
  local.writeUInt32LE(body.length,18);local.writeUInt32LE(body.length,22);local.writeUInt16LE(filename.length,26);
  central.writeUInt32LE(0x02014b50);central.writeUInt16LE(20,4);central.writeUInt16LE(20,6);central.writeUInt32LE(crc,16);
  central.writeUInt32LE(body.length,20);central.writeUInt32LE(body.length,24);central.writeUInt16LE(filename.length,28);
  central.writeUInt32LE(offset,42);
  chunks.push(local,filename,body);directory.push(central,filename);offset+=30+filename.length+body.length;
 }
 const dir=Buffer.concat(directory),end=Buffer.alloc(22);
 end.writeUInt32LE(0x06054b50);end.writeUInt16LE(entries.length,8);end.writeUInt16LE(entries.length,10);
 end.writeUInt32LE(dir.length,12);end.writeUInt32LE(offset,16);
 return Buffer.concat([...chunks,dir,end]);
}
function readZIP(buffer:Buffer){
 const entries:[string,string][]=[];
 // Go's archive/zip uses data descriptors; sizes in local headers can be
 // zero. Read the standards-defined central directory and verify each CRC.
 const eocd=buffer.length-22;
 expect(buffer.readUInt32LE(eocd)).toBe(0x06054b50);
 expect(buffer.readUInt16LE(eocd+20)).toBe(0);
 const count=buffer.readUInt16LE(eocd+10),size=buffer.readUInt32LE(eocd+12),start=buffer.readUInt32LE(eocd+16);
 expect(start+size).toBe(eocd);
 let at=start;
 for(let i=0;i<count;i++){
  expect(buffer.readUInt32LE(at)).toBe(0x02014b50);
  expect(buffer.readUInt16LE(at+10)).toBe(0); // ZIP Store, no decompressor required.
  const crc=buffer.readUInt32LE(at+16),bytes=buffer.readUInt32LE(at+20),nameLen=buffer.readUInt16LE(at+28);
  const local=buffer.readUInt32LE(at+42);
  expect(buffer.readUInt32LE(local)).toBe(0x04034b50);
  const localNameLen=buffer.readUInt16LE(local+26),localExtra=buffer.readUInt16LE(local+28);
  const fileName=buffer.toString("utf8",at+46,at+46+nameLen);
  expect(buffer.toString("utf8",local+30,local+30+localNameLen)).toBe(fileName);
  const bodyStart=local+30+localNameLen+localExtra,body=buffer.subarray(bodyStart,bodyStart+bytes);
  expect(body).toHaveLength(bytes);
  expect(crc32(body)).toBe(crc);
  entries.push([fileName,hash(body)]);
  at+=46+nameLen+buffer.readUInt16LE(at+30)+buffer.readUInt16LE(at+32);
 }
 expect(at).toBe(eocd);
 return entries;
}
const product=id("1");
const live=process.env.SHUOMI_CHAT_GALLERY_BRIDGE==="1";
type Saved={receipt:GalleryReceipt;files:Map<GalleryRole,Buffer>};

for(const width of [1440,390]){
 test("reviews five individual images, edits one and downloads only checked originals at "+width,async({page,context,baseURL},info)=>{
  test.setTimeout(90000);
  const origin=baseURL!;
  const conversation=id(width===390?"6":"2"),message=id(width===390?"7":"3");
  const conv="/api/workbench/chat/conversations/"+conversation,intake=conv+"/own-product-intakes/"+message,delivery=intake+"/gallery";
  expect(origin).toMatch(/^http:\/\/127\.0\.0\.1:\d+$/);
  const ns=createHash("sha256").update(JSON.stringify([origin,"https://chat-compose.invalid","chat-compose-fixture"])).digest("hex").slice(0,32);
  const tokenName="shuomi."+ns+".session-token";
  const value=await encode({secret,salt:tokenName,maxAge:600,token:{accessToken:"synthetic-offline-only",expiresAt:Math.floor(Date.now()/1000)+600,
     identityVersion:3,identity:{tenantId:"org",userId:"user",userType:"zitadel",roles:[]}}});
  await context.addCookies([{name:tokenName,value,url:origin,httpOnly:true,sameSite:"Lax"},{name:"shuomi_effective_organization",value:"org",url:origin,httpOnly:true,sameSite:"Lax"}]);
  await page.setViewportSize({width,height:width===390?844:900});
  if(live&&process.env.SHUOMI_CHAT_GALLERY_TRACE==="1") {
    page.on("response",async response=>{
      if(!response.url().includes("/gallery/preview"))return;
      const raw=response.request().postDataJSON(),headers=response.headers();
      console.log("gallery preview",raw?.edit?.role,response.status(),headers["content-type"],headers["content-length"],headers["content-encoding"],response.ok()?"":await response.text().catch(()=>"?"));
    });
    page.on("requestfailed",request=>{if(request.url().includes("/gallery/preview"))console.log("gallery transport",request.failure()?.errorText)});
  }
  const receipts=new Map<string,Saved>();
  const writes:string[]=[], quickPreviews:GalleryRole[]=[];
  let captureQuick=false,confirmRequests=0;
  let recent:Saved|undefined;
  let deny=0;
  let loseReply=false;
  let dropBeforeConfirm=live&&width===1440;
  let interceptedKey:string|undefined;
  let loseStorageAck=live&&width===390;
  const endpoint=(process.env.LISTINGKIT_SERVICE_API_BASE??"").replace(/\/api\/v1$/,"");
  const keepActual=async(receipt:GalleryReceipt)=>{
    const files=new Map<GalleryRole,Buffer>();
    for(const role of galleryRoles){
      const response=await context.request.get(origin+delivery+"/actions/"+receipt.actionId+"/image/"+role,{
        headers:{"X-Expected-User-ID":"user","X-Expected-Organization-ID":"org","X-Expected-Member-ID":"member"},
      });
      expect(response.status()).toBe(200);
      const bytes=await response.body();
      expect(hash(bytes)).toBe(receipt.manifest.entries.find(entry=>entry.slot===role)?.sha256);
      files.set(role,bytes);
    }
    recent={files,receipt};
  };
  const pack=(p:Saved,roles:GalleryRole[])=>zipFor(roles.map(role=>[galleryFilename(role),p.files.get(role)!]));
  const preview=(slot:{role:GalleryRole;copy:{title:string}})=>{
   const body=pngFor(slot.role+":"+JSON.stringify(slot.copy));
   return {body,digest:hash(basisDigest+slot.role+JSON.stringify(slot.copy)+hash(body))};
  };
  await page.route("**/*",async route=>{
   const req=route.request(),u=new URL(req.url()),path=u.pathname;
   if(u.origin!==origin)return route.abort();
   if(!path.startsWith("/api/"))return route.continue();
   const json=(body:unknown,status=200)=>route.fulfill({json:body,status});
   const file=(body:Buffer,mime:string,header:Record<string,string>={})=>route.fulfill({status:200,body,headers:{
    "content-type":mime,"content-length":String(body.length),"x-chat-gallery-sha256":hash(body),...header}});
   if(path==="/api/workbench/context")return json({user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",selectionRequired:false,
     aiWorkbenchAvailable:true,aiWorkbenchPlanningReadiness:"AVAILABLE",organizations:[{id:"org",name:"合成企业",roles:["listingkit_admin"],
      permissions:["workbench.chat.read","workbench.chat.use","workbench.collection.read","workbench.collection.manage"],
      capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}]});
   if(path===conv)return json({conversation:{ID:conversation,Scope:{OrganizationID:"org",ActorID:"user"},Title:"套图交付测试",Favorite:false,Archived:false,MetadataRevision:1,NextSequence:3,CreatedAt:date,UpdatedAt:date,businessScope:{version:"workbench-scope-v1",kind:"general"}},
     messages:[{ID:message,ConversationID:conversation,Sequence:1,Author:"ASSISTANT",Content:"自己的商品",CreatedAt:date,kind:"OWN_PRODUCT_INTAKE"},
       {ID:id("4"),ConversationID:conversation,Sequence:2,Author:"ASSISTANT",Content:"另一条普通消息",CreatedAt:date}],proposals:[],before:"",ownProductIntakeAvailable:true});
   if(path===intake)return json({state:"saved",messageId:message,itemId:product,title:"Camel closed-toe slippers",galleryDeliveryAvailable:true});
   if(!path.startsWith(delivery))return json({code:"NOT_FOUND"},404);
   expect(req.headers()["x-expected-member-id"]).toBe("member");
   if(deny)return json({code:deny===403?"FORBIDDEN":"DEPENDENCY_UNAVAILABLE"},deny);
   if(req.method()==="POST"&&path===delivery+"/preview"&&captureQuick)quickPreviews.push(req.postDataJSON().edit.role);
   if(req.method()==="POST"&&path===delivery+"/confirm")confirmRequests++;
   if(live){
    if(path.endsWith("/recover")&&req.method()==="POST"){
      const actual=await route.fetch();
      if(actual.ok()){
        const receipt=await actual.json() as GalleryReceipt;
        if(receipt.state==="ready")await keepActual(receipt);
      }
      return route.fulfill({response:actual});
    }
    if(path!==delivery+"/confirm"||req.method()!=="POST")return route.continue();
    const body=req.postDataJSON() as GallerySave;
    if(dropBeforeConfirm){
      dropBeforeConfirm=false;interceptedKey=body.actionId;return route.abort("failed");
    }
    if(interceptedKey){expect(body.actionId).toBe(interceptedKey);interceptedKey=undefined}
    writes.push(body.actionId);
    const failStorage=loseStorageAck;
    if(failStorage){
      loseStorageAck=false;
      expect(endpoint).toMatch(/^http:\/\/127\.0\.0\.1:3276[23]$/);
      const simulated=await context.request.post(endpoint+"/__storage-ack-loss",{headers:{Authorization:"Bearer synthetic-offline-only"}});
      expect(simulated.status()).toBe(204);
    }
    const actual=await route.fetch();
    if(failStorage){
      expect(actual.status()).toBe(503);
      expect(await actual.json()).toMatchObject({code:"GALLERY_PENDING"});
      return route.fulfill({response:actual});
    }
    if(!actual.ok())throw new Error("real confirmation rejected: "+actual.status()+" "+await actual.text());
    await keepActual(await actual.json() as GalleryReceipt);
    if(loseReply){loseReply=false;return route.abort("failed")}
    return route.fulfill({response:actual});
   }
   if(path===delivery&&req.method()==="GET"){
    return json({basis:{digest:basisDigest,slots:galleryRoles.map(role=>({role,available:true,
      facts:role==="specifications"?[{label:"Color",value:"Camel"}]:null}))},...(recent?{receipt:recent.receipt}:{})});
   }
   if(path===delivery+"/preview"&&req.method()==="POST"){
    const body=req.postDataJSON();
    expect(body.parentActionId).toBe(recent?.receipt.actionId);
    expect(body.basisDigest).toBe(basisDigest);
    const p=preview(body.edit);
    return file(p.body,"image/png",{"x-chat-gallery-preview":p.digest});
   }
   if(path===delivery+"/confirm"&&req.method()==="POST"){
    const body=req.postDataJSON() as GallerySave;
    expect(req.headers()["idempotency-key"]).toBe(body.actionId);
    expect(body.parentActionId).toBe(recent?.receipt.actionId);
    expect(body.slots.map(slot=>slot.role)).toEqual(galleryRoles);
    const files=new Map<GalleryRole,Buffer>();
    for(const slot of body.slots){const p=preview(slot);expect(slot.digest).toBe(p.digest);files.set(slot.role,p.body)}
    writes.push(body.actionId);
    const manifestEntries=galleryRoles.map(slot=>({slot,sha256:hash(files.get(slot)!),bytes:files.get(slot)!.length}));
    const zip=zipFor(galleryRoles.map(role=>[galleryFilename(role),files.get(role)!]));
    recent={files,receipt:{...body,revision:receipts.size+1,state:"ready",renderer:"shuomi-gallery-layout-en-v1",
      fontDigest:"d".repeat(64),manifest:{entries:manifestEntries,sha256:hash(zip),bytes:zip.length}}};
    receipts.set(body.actionId,recent);
    if(loseReply){loseReply=false;return route.abort("failed")}
    return json(recent.receipt);
   }
   if(req.method()==="GET"&&path.startsWith(delivery+"/actions/")){
    const [action,kind,name]=path.slice((delivery+"/actions/").length).split("/");
    const p=receipts.get(action!);
    if(p&&!kind)return json(p.receipt);
    if(p&&kind==="image"&&p.files.has(name as GalleryRole))
      return file(p.files.get(name as GalleryRole)!,"image/png");
    if(p&&kind==="zip"){
      const roles=u.searchParams.get("slots")?.split(",") as GalleryRole[];
      return file(pack(p,roles),"application/zip");
    }
   }
   return json({code:"NOT_FOUND"},404);
  });
  await page.goto("/workbench/ai/chat/"+conversation);
  const card=page.getByRole("region",{name:"商品套图交付"});
  await card.getByRole("button",{name:"查看套图"}).click();
  await expect(card.getByRole("button",{name:/卖点说明/})).toBeEnabled({timeout:15000});
  await card.getByRole("button",{name:/卖点说明/}).focus();
  await page.keyboard.press("Enter");
  await expect(card.getByRole("button",{name:/卖点说明/})).toHaveAttribute("aria-pressed","true");
  await card.getByRole("textbox",{name:"标题（英文，可留空）"}).fill("Warmth you can see");
  await card.getByRole("textbox",{name:"卖点 1（英文，可留空）"}).fill("Soft lining");
  await card.getByRole("button",{name:"预览整套"}).click();
  await expect(card.getByRole("status").getByText("已核对 5 / 5 张")).toBeVisible();
  await expect(card.getByRole("img",{name:"卖点说明预览"})).toBeVisible();
  expect(writes).toEqual([]);
  loseReply=!live||width===1440;
  await card.getByRole("button",{name:"确认并保存套图"}).click();
  await expect(card.getByRole("alert")).toHaveText("保存结果还不能确认，请核对这一次保存。");
  if(!live){
    const saved=recent!.receipt;
    const key="shuomi-chat-gallery:v1:"+JSON.stringify(["org","user","member",conversation,message]);
    const retained=()=>page.evaluate(k=>sessionStorage.getItem(k),key);
    const original=await retained();
    expect(JSON.parse(original!).actionId).toBe(saved.actionId);
    const check=card.getByRole("button",{name:"核对保存结果"});
    const mutations:string[]=[];
    page.on("request",r=>{if(r.method()==="POST"&&r.url().startsWith(origin+delivery))mutations.push(r.url())});
    // The original save commits after the status lookup missed. The overview
    // is independently authorized and may include that exact receipt.
    async function checkAfterMiss(receipt:GalleryReceipt|undefined){
      await page.route(origin+delivery+"/actions/"+saved.actionId,r=>r.fulfill({status:404,json:{code:"NOT_FOUND"}}),{times:1});
      await page.route(origin+delivery,r=>receipt?r.fulfill({json:{receipt}}):
        r.fulfill({status:403,json:{code:"FORBIDDEN"}}),{times:1});
      await check.click();
    }
    const differentCopy={...saved,slots:saved.slots.map(slot=>slot.role==="benefits"?
      {...slot,copy:{...slot.copy,title:"Other title"}}:slot)};
    // A reload with the same ID but different reviewed text must neither
    // settle our save nor offer recovery of someone else's pending input.
    const mismatch=width===1440?{...differentCopy,state:"pending",recoveryAllowed:true}:differentCopy;
    await page.route(origin+delivery,r=>r.fulfill({json:{receipt:mismatch}}),{times:1});
    await page.reload();
    await expect(card.getByRole("alert")).toBeVisible();
    await expect(check).toBeEnabled();
    await expect(card.getByRole("button",{name:"处理待确认"})).toHaveCount(0);
    await expect(card.getByText("已保存 · 第 1 版")).toHaveCount(0);
    expect(await retained()).toBe(original);
    for(const invalid of [undefined,{...saved,actionId:id("9")},{...saved,basisDigest:"f".repeat(64)},differentCopy]){
      await checkAfterMiss(invalid);
      await expect(check).toBeEnabled();
      await expect(card.getByRole("alert")).toBeVisible();
      await expect(card.getByText("已保存 · 第 1 版")).toHaveCount(0);
      await expect(card.getByRole("button",{name:"继续原保存"})).toHaveCount(0);
      expect(await retained()).toBe(original);
    }
    await checkAfterMiss({...saved,state:"pending",recoveryAllowed:true});
    await expect(card.getByRole("button",{name:"处理待确认"})).toBeVisible();
    await expect(card.getByRole("alert")).toHaveCount(0);
    expect(await retained()).toBe(original);
    if(width===1440){
      await checkAfterMiss(saved);
      await expect(card.getByText("已保存 · 第 1 版")).toBeVisible();
      await expect(check).toHaveCount(0);
      expect(await retained()).toBeNull();
    }
    expect(mutations).toEqual([]);
    expect(confirmRequests).toBe(1);
  }
  if(live&&width===1440){
    expect(writes).toHaveLength(0);
    await card.getByRole("button",{name:"核对保存结果"}).click();
    await expect(card.getByRole("alert")).toContainText("未找到这一次的保存记录");
    await card.getByRole("button",{name:"继续原保存"}).click();
    await expect(card.getByRole("alert")).toHaveText("保存结果还不能确认，请核对这一次保存。");
  }
  if(live&&width===390)await page.evaluate(()=>sessionStorage.clear());
  await page.reload();
  // A successful manual check released the local marker, so reopening
  // this card is explicit. An unresolved save still expands automatically.
  if(!live&&width===1440)await card.getByRole("button",{name:"查看套图"}).click();
  if(live&&width===390){
    await card.getByRole("button",{name:"查看套图"}).click();
    await expect(card.getByRole("status").getByText("这套图的保存结果待确认。")).toBeVisible();
    const mutate=(op:string)=>context.request.post(endpoint+"/__image-write/"+op,{headers:{Authorization:"Bearer synthetic-offline-only"}});
    const original=writes[0]!,exact=origin+delivery+"/actions/"+original;
    const assertions={"X-Expected-User-ID":"user","X-Expected-Organization-ID":"org","X-Expected-Member-ID":"member"};
    expect((await mutate("revoke")).status()).toBe(204);
    const current=await context.request.get(exact,{headers:assertions});
    expect(current.status()).toBe(200);
    expect(await current.json()).toMatchObject({state:"pending",actionId:original});
    const refused=await context.request.post(exact+"/recover",{headers:{...assertions,Origin:origin,"Idempotency-Key":original}});
    expect(refused.status()).toBe(404);
    expect(await (await context.request.get(exact,{headers:assertions})).json()).toMatchObject({state:"pending",actionId:original});
    expect((await mutate("restore")).status()).toBe(204);
    await card.getByRole("button",{name:"处理待确认"}).click();
    await expect(card.getByText("已保存 · 第 1 版")).toBeVisible();
    // Recovery may have kept only historical read access during the test
    // revocation. Reacquire the current writable basis after restoring it.
    await card.getByRole("button",{name:"检查图片"}).click();
    await expect(card.getByRole("button",{name:"调整整套"})).toBeVisible();
  }
  await expect(card.getByText("已保存 · 第 1 版")).toBeVisible();
  if(!live&&width===390){
    await expect(card.getByRole("button",{name:"核对保存结果"})).toHaveCount(0);
    const key="shuomi-chat-gallery:v1:"+JSON.stringify(["org","user","member",conversation,message]);
    expect(await page.evaluate(k=>sessionStorage.getItem(k),key)).toBeNull();
    expect(confirmRequests).toBe(1);
  }
  const old=recent!;
  expect(writes).toEqual([old.receipt.actionId]);
  // Reload reads the original action and must not resubmit or generate.
  await card.getByRole("button",{name:/卖点说明/}).click();
  const knownReason=card.getByRole("combobox",{name:"发现了什么问题？"});
  async function openGuide(){
   const open=card.getByText("核对这张图",{exact:true});
   await open.focus();
   await page.keyboard.press("Enter");
   await expect(knownReason).toBeVisible();
  }
  await openGuide();
  await knownReason.selectOption("subject");
  await expect(card.getByText("先别把这张选进交付。",{exact:false})).toBeVisible();
  await expect(card.getByRole("button",{name:"只改这张的文字"})).toHaveCount(0);
  await knownReason.selectOption("overlay");
  await expect(card.getByText("不改商品原照上的字和标识。",{exact:false})).toBeVisible();
  await expect(card.getByRole("button",{name:"只改这张的文字"})).toBeVisible();
  await card.getByText("核对这张图",{exact:true}).scrollIntoViewIfNeeded();
  await page.screenshot({path:info.outputPath("commercial-check-"+width+".png")});

  async function prepareOne(){
   await card.getByRole("button",{name:"只改这张的文字"}).click();
   await expect(card.getByText("只改这张的标题或已有说明",{exact:false})).toBeVisible();
   await expect(card.getByRole("button",{name:/主图/})).toBeDisabled();
   await expect(card.getByText("调整箭头位置")).toHaveCount(0);
   await card.getByRole("textbox",{name:"标题（英文，可留空）"}).fill("Lining, up close");
   expect(await card.getByRole("button",{name:"保存这张的修改"}).isDisabled()).toBe(true);
   await card.getByRole("button",{name:"预览这张"}).click();
   await expect(card.getByRole("status").getByText("已预览这张；其他已保存的图片不变。")).toBeVisible();
  }
  captureQuick=true;
  await prepareOne();
  const beforeQuick=confirmRequests;
  if(live&&width===390){
   const change=(op:string)=>context.request.post(endpoint+"/__image-write/"+op,{headers:{Authorization:"Bearer synthetic-offline-only"}});
   expect((await change("revoke")).status()).toBe(204);
   try{
    await card.getByRole("button",{name:"保存这张的修改"}).click();
    await expect(card.getByRole("alert")).toContainText("图片或商品资料已变化");
    await expect(card.getByRole("img")).toHaveCount(0);
    expect(writes).toEqual([old.receipt.actionId]);
    expect(confirmRequests).toBe(beforeQuick);
    expect(quickPreviews).toEqual(["benefits"]);
   }finally{expect((await change("restore")).status()).toBe(204)}
   await card.getByRole("button",{name:"检查图片"}).click();
   await expect(card.getByText("已保存 · 第 1 版")).toBeVisible();
   await openGuide();
   await knownReason.selectOption("overlay");
   quickPreviews.length=0;
   await prepareOne();
  }
  await card.getByRole("button",{name:"保存这张的修改"}).click();
  expect(quickPreviews).toEqual(["benefits"]);
  captureQuick=false;
  await expect(card.getByText("已保存 · 第 2 版")).toBeVisible();
  const current=recent!;
  expect(writes).toEqual([old.receipt.actionId,current.receipt.actionId]);
  expect(confirmRequests-beforeQuick).toBe(1);
  for(const slot of galleryRoles)expect(hash(old.files.get(slot)!)===hash(current.files.get(slot)!)).toBe(slot!=="benefits");
  await expect(card.getByRole("img",{name:"卖点说明预览"})).toBeVisible();
  const [single]=await Promise.all([page.waitForEvent("download"),card.getByRole("button",{name:"下载这张"}).click()]);
  expect(single.suggestedFilename()).toBe("03-benefits.png");
  expect(hash(readFileSync((await single.path())!))).toBe(hash(current.files.get("benefits")!));
  await card.getByRole("checkbox",{name:"主图"}).check();
  await card.getByRole("checkbox",{name:"卖点说明"}).check();
  const [zip]=await Promise.all([page.waitForEvent("download"),card.getByRole("button",{name:"下载所选（2 张） ZIP"}).click()]);
  expect(zip.suggestedFilename()).toBe(galleryArchiveName);
  expect(readZIP(readFileSync((await zip.path())!))).toEqual([["01-main.png",hash(current.files.get("main")!)],
    ["03-benefits.png",hash(current.files.get("benefits")!)]]);
  expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
  // Keep the acceptance viewport at 1440/390 above; make the vertical
  // evidence tall enough to include the complete card inside the chat scroller.
  await page.setViewportSize({width,height:1280});
  await card.evaluate(el=>el.scrollIntoView({block:"start"}));
  await page.screenshot({path:info.outputPath("confirmed-gallery-"+width+".png"),fullPage:true});
  await card.screenshot({path:info.outputPath("confirmed-gallery-card-"+width+".png")});
  if(live){
    const wrongMember=await context.request.get(origin+delivery+"/actions/"+current.receipt.actionId+"/image/main",{
      headers:{"X-Expected-User-ID":"user","X-Expected-Organization-ID":"org","X-Expected-Member-ID":"not-this-member"},
    });
    expect(wrongMember.status()).toBe(404);
  }
  deny=503;
  await card.getByRole("button",{name:"检查图片"}).click();
  await expect(card.getByRole("alert")).toContainText("暂时无法");
  await expect(card.getByRole("img")).toHaveCount(0);
  await expect(card.getByRole("button",{name:"下载这张"})).toHaveCount(0);
  deny=0;
  await card.getByRole("button",{name:"检查图片"}).click();
  await expect(card.getByRole("img",{name:"卖点说明预览"})).toBeVisible();
  deny=403;
  await card.getByRole("button",{name:"检查图片"}).click();
  await expect(card.getByRole("alert")).toContainText("无法查看");
  await expect(card.getByRole("button",{name:"下载这张"})).toHaveCount(0);
  await expect(card.getByRole("img")).toHaveCount(0);
  expect(writes).toHaveLength(2);
 });
}



// All gallery requests in these two tests traverse the real authenticated
// Next BFF and Go/PG/PNG/ZIP fixture, including the partial-only action.
for(const width of [1440,390]){
 test("saves the available storyboard, verifies it and preserves old images when one becomes ready at "+width,{tag:"@go-gallery"},async({page,context,baseURL},info)=>{
  test.skip(!live,"requires the isolated Go gallery bridge");
  test.setTimeout(90000);
  const origin=baseURL!,conversation=id(width===390?"c":"a"),message=id(width===390?"d":"b");
  const conv="/api/workbench/chat/conversations/"+conversation,intake=conv+"/own-product-intakes/"+message,delivery=intake+"/gallery";
  expect(origin).toMatch(/^http:\/\/127\.0\.0\.1:\d+$/);
  const endpoint=(process.env.LISTINGKIT_SERVICE_API_BASE??"").replace(/\/api\/v1$/,"");
  expect(endpoint).toMatch(/^http:\/\/127\.0\.0\.1:3276[23]$/);
  const auth={Authorization:"Bearer synthetic-offline-only"};
  const session="shuomi."+hash(JSON.stringify([origin,"https://chat-compose.invalid","chat-compose-fixture"])).slice(0,32)+".session-token";
  const value=await encode({secret,salt:session,maxAge:600,token:{accessToken:"synthetic-offline-only",expiresAt:Math.floor(Date.now()/1000)+600,
    identityVersion:3,identity:{tenantId:"org",userId:"user",userType:"zitadel",roles:[]}}});
  await context.addCookies([{name:session,value,url:origin,httpOnly:true,sameSite:"Lax"},
    {name:"shuomi_effective_organization",value:"org",url:origin,httpOnly:true,sameSite:"Lax"}]);
  const headers={"X-Expected-User-ID":"user","X-Expected-Organization-ID":"org","X-Expected-Member-ID":"member"};
  await page.setViewportSize({width,height:width===390?844:900});
  const writes:string[]=[], selectedPreviews:GalleryRole[]=[];
  let captureSelected=false;
  await page.route("**/*",async route=>{
   const req=route.request(),u=new URL(req.url()),path=u.pathname;
   if(u.origin!==origin)return route.abort();
   if(!path.startsWith("/api/"))return route.continue();
   const json=(data:unknown)=>route.fulfill({json:data});
   if(path==="/api/workbench/context")return json({user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",
    selectionRequired:false,aiWorkbenchAvailable:true,aiWorkbenchPlanningReadiness:"AVAILABLE",organizations:[{id:"org",name:"合成企业",roles:["listingkit_admin"],
    permissions:["workbench.chat.read","workbench.chat.use","workbench.collection.read","workbench.collection.manage"],
    capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}]});
   if(path===conv)return json({conversation:{ID:conversation,Scope:{OrganizationID:"org",ActorID:"user"},Title:"确认可交付图片",Favorite:false,Archived:false,
    MetadataRevision:1,NextSequence:2,CreatedAt:date,UpdatedAt:date,businessScope:{version:"workbench-scope-v1",kind:"general"}},
    messages:[{ID:message,ConversationID:conversation,Sequence:1,Author:"ASSISTANT",Content:"自己的商品",CreatedAt:date,kind:"OWN_PRODUCT_INTAKE"}],
    proposals:[],before:"",ownProductIntakeAvailable:true});
   if(path===intake)return json({state:"saved",messageId:message,itemId:product,title:"商品（隔离样本）",galleryDeliveryAvailable:true});
   if(path===delivery+"/storyboard-confirm"&&req.method()==="POST")writes.push(req.postDataJSON().actionId);
   if(path===delivery+"/preview"&&req.method()==="POST"&&captureSelected)selectedPreviews.push(req.postDataJSON().edit.role);
   if(path.startsWith(delivery))return route.continue();
   return route.fulfill({status:404,json:{code:"NOT_FOUND"}});
  });
  await page.goto(origin+"/workbench/ai/chat/"+conversation);
  const card=page.getByRole("region",{name:"商品套图交付"});
  await card.getByRole("button",{name:"查看套图"}).click();
  await expect(card.getByText("已准备 3 / 5 张。",{exact:false})).toBeVisible();
  await card.getByRole("button",{name:"预览已就绪图片"}).click();
  await expect(card.getByText("已核对 3 / 3 张")).toBeVisible();
  let checkedBenefitsSHA:string|undefined,reviewedFrame:GalleryPhotoFrame|undefined,reviewedLines:NonNullable<GallerySave["slots"][number]["copy"]["lines"]>|undefined;
  if(width===390){
   await card.getByRole("button",{name:/卖点说明/}).click();
   await card.getByLabel("卖点 1（英文，可留空）").fill("Closed toe");
   await card.getByLabel("卖点 2（英文，可留空）").fill("Open heel");
   // Keep an already-reviewed image until an actual anchor change invalidates it.
   await card.getByRole("button",{name:"预览这张"}).click();
   await expect(card.getByText("已核对 3 / 3 张")).toBeVisible();
   const clean=page.waitForResponse(response=>response.url()===origin+delivery+"/preview");
   await card.getByRole("button",{name:"在图上定位箭头"}).click();
   const response=await clean;
   expect(response.status()).toBe(200);
   const frame=galleryPhotoFrame.parse(await response.headerValue(galleryPhotoFrameHeader));
   reviewedFrame=frame;
   expect(response.request().postDataJSON().edit).toEqual({role:"benefits",copy:{title:""}});
   const surface=card.getByRole("button",{name:/点照片放置卖点/});
   const photo=surface.locator("img");
   await expect(photo).toBeVisible();
   await surface.focus();
   await page.keyboard.press("Enter");
   const x1=card.getByLabel("横向位置").first(),y1=card.getByLabel("纵向位置").first();
   await expect(x1).toBeFocused();
   const touch=await page.evaluate(()=>navigator.maxTouchPoints>0);
   const point=async(x:number,y:number)=>{
    const box=await photo.boundingBox();
    expect(box).not.toBeNull();
    const position={x:box!.width*x/galleryCanvasSide,y:box!.height*y/galleryCanvasSide};
    if(touch)await photo.tap({position}); else await photo.click({position});
   };
   const start=await x1.inputValue(),startY=await y1.inputValue();
   // Portrait: side gutter; landscape: space above the photograph.
   await point(frame.x>100?frame.x/2:frame.x+frame.width/2,frame.x>100?frame.y+frame.height/2:frame.y/2);
   await expect(x1).toHaveValue(start);
   await expect(y1).toHaveValue(startY);
   await expect(card.getByText("已核对 3 / 3 张")).toBeVisible();
   await point(frame.x+frame.width*.201,frame.y+frame.height*.583);
   await expect(card.getByText("已核对 2 / 3 张")).toBeVisible();
   const moved=await x1.inputValue();
   const movedY=await y1.inputValue();
   expect(Number(moved)).toBeCloseTo(20.1,0);
   await card.getByRole("button",{name:"2. Open heel",exact:true}).click();
   await expect(surface).toHaveAccessibleName("点照片放置卖点 2 的箭头");
   await point(frame.x+frame.width*.783,frame.y+frame.height*.50);
   await expect(x1).toHaveValue(moved);
   await expect(y1).toHaveValue(movedY);
   expect(writes).toHaveLength(0);
   await surface.scrollIntoViewIfNeeded();
   await page.screenshot({path:info.outputPath("gallery-arrow-placement-390.png")});
   const approved=page.waitForResponse(r=>r.url()===origin+delivery+"/preview");
   await card.getByRole("button",{name:"预览这张"}).click();
   const preview=await approved;
   expect(preview.status()).toBe(200);
   reviewedLines=preview.request().postDataJSON().edit.copy.lines;
   expect(reviewedLines?.map(line=>line.text)).toEqual(["Closed toe","Open heel"]);
   const anchors=reviewedLines!.map(line=>[line.x,line.y]);
   for(const [i,[x,y]] of [[201,583],[783,500]].entries()){
    expect(Math.abs(anchors[i][0]!-x)).toBeLessThanOrEqual(6);
    expect(Math.abs(anchors[i][1]!-y)).toBeLessThanOrEqual(6);
   }
   checkedBenefitsSHA=(await preview.headerValue("X-Chat-Gallery-SHA256"))??undefined;
   await expect(card.getByText("已核对 3 / 3 张")).toBeVisible();
   expect(writes).toHaveLength(0);
  }
  const current=await context.request.get(origin+delivery,{headers});
  expect(current.status()).toBe(200);
  const currentBasis=(await current.json()).basis.digest;
  const legacyAction=id("e");
  const invalid=await context.request.post(origin+delivery+"/confirm",{headers:{...headers,Origin:origin,"Idempotency-Key":legacyAction,"Content-Type":"application/json"},
    data:{actionId:legacyAction,basisDigest:currentBasis,slots:[{role:"main",copy:{title:""},digest:hash("fake") }]}});
  expect(invalid.status()).toBe(400);
  if(width===390)expect((await context.request.post(endpoint+"/__storage-ack-loss",{headers:auth})).status()).toBe(204);
  await card.getByRole("button",{name:"只保存已就绪图片"}).click();
  if(width===390){
   await expect(card.getByRole("alert")).toContainText("保存结果还不能确认");
   await page.evaluate(()=>sessionStorage.clear());
   await page.reload();
   await card.getByRole("button",{name:"查看套图"}).click();
   await card.getByRole("button",{name:"处理待确认"}).click();
  }
  await expect(card.getByText("已保存 · 第 1 版 · 不完整 · 未上架")).toBeVisible();
  expect(writes).toHaveLength(1);
  const record=async (actionId:string)=>{
    const r=await context.request.get(origin+delivery+"/actions/"+actionId,{headers});
    expect(r.status()).toBe(200);
    return await r.json() as GalleryReceipt;
  };
  const first=await record(writes[0]);
  expect(first).toMatchObject({storyboardApproval:{missing:["detail","specifications"]}});
  expect(first.manifest.entries.map(item=>item.slot)).toEqual(["main","scene","benefits"]);
  if(width===390){
   expect(first.slots.find(slot=>slot.role==="benefits")?.copy.lines).toEqual(reviewedLines);
   expect(first.manifest.entries.find(item=>item.slot==="benefits")?.sha256).toBe(checkedBenefitsSHA);
   const file=await context.request.get(origin+delivery+"/actions/"+first.actionId+"/image/benefits",{headers});
   expect(file.status()).toBe(200);
   expect(hash(await file.body())).toBe(checkedBenefitsSHA);
   await card.getByRole("button",{name:/卖点说明/}).click();
   const photo=card.getByRole("img",{name:"卖点说明预览"});
   await expect(photo).toBeVisible();
   const endpoints=reviewedLines!.map(({x,y})=>({x:reviewedFrame!.x+Math.floor(reviewedFrame!.width*x!/1000),
     y:reviewedFrame!.y+Math.floor(reviewedFrame!.height*y!/1000)}));
   const pixels=await photo.evaluate(async (node,points)=>{
    const image=node as HTMLImageElement;
    await image.decode();
    const canvas=document.createElement("canvas");
    canvas.width=image.naturalWidth;canvas.height=image.naturalHeight;
    const context=canvas.getContext("2d")!;
    context.drawImage(image,0,0);
    return points.map(({x,y})=>Array.from(context.getImageData(x,y,1,1).data));
   },endpoints);
   expect(pixels).toEqual([[49,33,23,255],[49,33,23,255]]);
   await info.attach("gallery-arrow-proof-390",{body:JSON.stringify({frame:reviewedFrame,lines:reviewedLines,endpoints,sha256:checkedBenefitsSHA}),
     contentType:"application/json"});
   await photo.scrollIntoViewIfNeeded();
   await page.screenshot({path:info.outputPath("gallery-arrow-export-390.png")});
  }
  expect(await card.getByRole("checkbox").count()).toBe(3);
  await expect(card.getByRole("button",{name:/材质特写/})).toBeDisabled();
  const missing=await context.request.get(origin+delivery+"/actions/"+first.actionId+"/image/detail",{headers});
  expect(missing.status()).toBe(404);
  const trackSource=origin+delivery+"/actions/"+first.actionId+"/origin";
  const direct=await context.request.get(trackSource+"/scene",{headers});
  expect(direct.status()).toBe(200);
  expect(direct.headers()["cache-control"]).toBe("private, no-store");
  expect(await direct.json()).toEqual({actionId:first.actionId,role:"scene",basisDigest:first.basisDigest,revision:first.revision,
    kind:"generated_candidate",sourceVersion:"1",attempt:1});
  expect((await context.request.get(trackSource+"/detail",{headers})).status()).toBe(404);
  expect((await context.request.get(trackSource+"/scene",{headers:{...headers,"X-Expected-Member-ID":"other-member"}})).status()).toBe(404);
  expect((await context.request.get(trackSource+"/scene?externalRun="+id("9"),{headers})).status()).toBe(400);
  const rawOrigin=await context.request.get(trackSource+"/main",{headers});
  expect(rawOrigin.status()).toBe(200);
  expect(await rawOrigin.json()).toEqual({actionId:first.actionId,role:"main",basisDigest:first.basisDigest,revision:first.revision,
    kind:"original",sourceVersion:"1"});
  await card.getByRole("button",{name:/使用场景/}).click();
  await card.getByText("核对这张图",{exact:true}).click();
  await card.getByRole("button",{name:"查看图片来源"}).click();
  await expect(card.getByText("这张图来自原任务第 1 次尝试。",{exact:false})).toBeVisible();
  await card.getByText("这张图来自原任务第 1 次尝试。",{exact:false}).scrollIntoViewIfNeeded();
  await page.screenshot({path:info.outputPath("gallery-origin-"+width+".png")});
  expect((await context.request.post(endpoint+"/__gallery-origin/unavailable",{headers:auth})).status()).toBe(204);
  try{
   await card.getByRole("button",{name:"重新核对来源"}).click();
   await expect(card.getByText("当前无法核对原任务；已保存版本仍可单独查看。")).toBeVisible();
   await expect(card.getByText("这张图来自原任务第 1 次尝试。",{exact:false})).toHaveCount(0);
   const frozen=await context.request.get(origin+delivery+"/actions/"+first.actionId+"/image/scene",{headers});
   expect(frozen.status()).toBe(200);
   expect(hash(await frozen.body())).toEqual(first.manifest.entries.find(e=>e.slot==="scene")!.sha256);
   expect(writes).toHaveLength(1);
  }finally{
   expect((await context.request.post(endpoint+"/__gallery-origin/restore",{headers:auth})).status()).toBe(204);
  }
  await card.getByRole("checkbox",{name:"主图"}).check();
  await card.getByRole("checkbox",{name:"卖点说明"}).check();
  const firstDownload=page.waitForEvent("download");
  await card.getByRole("button",{name:/下载所选/}).click();
  const zip=await firstDownload;
  expect(zip.suggestedFilename()).toBe(galleryArchiveName);
  expect(readZIP(readFileSync((await zip.path())!))).toEqual(first.manifest.entries.filter(e=>e.slot!=="scene")
    .map(e=>[galleryFilename(e.slot),e.sha256]));
  await card.scrollIntoViewIfNeeded();
  await page.screenshot({path:info.outputPath("gallery-storyboard-partial-"+width+".png")});

    let prior=first;
  if(width===390){
   await card.getByRole("button",{name:/卖点说明/}).click();
   await card.getByText("核对这张图",{exact:true}).click();
   await card.getByRole("combobox",{name:"发现了什么问题？"}).selectOption("overlay");
   await card.getByRole("button",{name:"只改这张的文字"}).click();
   await expect(card.getByRole("button",{name:"在图上定位箭头"})).toHaveCount(0);
   await card.getByRole("textbox",{name:"标题（英文，可留空）"}).fill("A clearer heading");
   captureSelected=true;
   await card.getByRole("button",{name:"预览这张"}).click();
   await card.getByRole("button",{name:"保存这张的修改"}).click();
   await expect(card.getByText("已保存 · 第 2 版 · 不完整 · 未上架")).toBeVisible();
   captureSelected=false;
   expect(selectedPreviews).toEqual(["benefits"]);
   expect(writes).toHaveLength(2);
   prior=await record(writes[1]);
   expect(prior).toMatchObject({parentActionId:first.actionId,storyboardApproval:{missing:["detail","specifications"]}});
   for(const entry of first.manifest.entries.filter(e=>e.slot!=="benefits"))expect(prior.manifest.entries).toContainEqual(entry);
   expect(prior.manifest.entries.find(e=>e.slot==="benefits")!.sha256).not.toEqual(first.manifest.entries.find(e=>e.slot==="benefits")!.sha256);
   expect(prior.slots.find(slot=>slot.role==="benefits")?.copy.lines).toEqual(reviewedLines);
  }
  expect((await context.request.post(endpoint+"/__storyboard-ready/"+conversation,{headers:auth})).status()).toBe(204);
  await card.getByRole("button",{name:"检查图片"}).click();
  await expect(card.getByRole("button",{name:"核对新就绪图片"})).toBeVisible();
  if(width===390){
   await card.getByText("核对这张图",{exact:true}).click();
   await card.getByRole("combobox",{name:"发现了什么问题？"}).selectOption("overlay");
   await expect(card.getByRole("button",{name:"只改这张的文字"})).toHaveCount(0);
  }
  await card.getByRole("button",{name:"核对新就绪图片"}).click();
  await card.getByRole("button",{name:"预览已就绪图片"}).click();
  await expect(card.getByText("已核对 4 / 4 张")).toBeVisible();
  await card.getByRole("button",{name:"只保存已就绪图片"}).click();
  await expect(card.getByText("已保存 · 第 "+(prior.revision+1)+" 版 · 不完整 · 未上架")).toBeVisible();
  expect(writes).toHaveLength(prior.revision+1);
  const second=await record(writes.at(-1)!);
  expect(second).toMatchObject({parentActionId:prior.actionId,storyboardApproval:{missing:["specifications"]}});
  expect(second.manifest.entries).toHaveLength(4);
  for(const entry of prior.manifest.entries)expect(second.manifest.entries).toContainEqual(entry);
    expect((await record(first.actionId)).manifest).toEqual(first.manifest);

  expect((await context.request.post(endpoint+"/__storyboard-mode/off",{headers:auth})).status()).toBe(204);
  try{
   await card.getByRole("button",{name:"检查图片"}).click();
   const take=await context.request.get(origin+delivery,{headers});
   expect(take.status()).toBe(200);
   expect(await take.json()).toEqual({receipt:second});
   await expect(card.getByRole("button",{name:"下载这张"})).toBeEnabled();
   await expect(card.getByRole("button",{name:"调整整套"})).toHaveCount(0);
   await expect(card.getByRole("button",{name:"核对新就绪图片"})).toHaveCount(0);
   const previous=await context.request.get(origin+delivery+"/actions/"+first.actionId+"/image/main",{headers});
   expect(previous.status()).toBe(200);
   expect(hash(await previous.body())).toEqual(first.manifest.entries[0].sha256);
   const attempt=await context.request.post(origin+delivery+"/storyboard-confirm",{
     headers:{...headers,Origin:origin,"Idempotency-Key":second.actionId,"Content-Type":"application/json"},
     data:{actionId:second.actionId,basisDigest:second.basisDigest,parentActionId:prior.actionId,slots:second.slots,
       storyboardApproval:("storyboardApproval" in second)?second.storyboardApproval:undefined}});
   expect(attempt.status()).toBe(404);
  }finally{
   await context.request.post(endpoint+"/__storyboard-mode/on",{headers:auth});
  }
 });
}

// Same-release selection originates in buildSavedStoryboard. All preview,
// approval, receipt and download requests use the real Go handler and BFF.
for (const [width, keys] of [[1440, ["0", "1", "4"]], [390, ["5", "8", "9"]]] as const) {
 test("requires an explicit same-release close-up and leaves archived images untouched at "+width,{tag:"@go-gallery"},async({page,context,baseURL},info)=>{
  test.skip(!live,"requires the isolated Go gallery bridge");
  test.setTimeout(145000);
  const origin=baseURL!,endpoint=(process.env.LISTINGKIT_SERVICE_API_BASE??"").replace(/\/api\/v1$/,"");
  const session="shuomi."+hash(JSON.stringify([origin,"https://chat-compose.invalid","chat-compose-fixture"])).slice(0,32)+".session-token";
  const value=await encode({secret,salt:session,maxAge:600,token:{accessToken:"synthetic-offline-only",expiresAt:Math.floor(Date.now()/1000)+600,
    identityVersion:3,identity:{tenantId:"org",userId:"user",userType:"zitadel",roles:[]}}});
  await context.addCookies([{name:session,value,url:origin,httpOnly:true,sameSite:"Lax"},
    {name:"shuomi_effective_organization",value:"org",url:origin,httpOnly:true,sameSite:"Lax"}]);
  const headers={"X-Expected-User-ID":"user","X-Expected-Organization-ID":"org","X-Expected-Member-ID":"member"};
  await page.setViewportSize({width,height:width===390?844:900});
  const scopes=keys.map((key,index)=>{
    const conversation=id(key), message=conversation;
    const conv="/api/workbench/chat/conversations/"+conversation,intake=conv+"/own-product-intakes/"+message;
    return {conversation,message,conv,intake,delivery:intake+"/gallery",scenario:["missing","alias","distinct"][index]};
  });
  const thumbnailPath=process.env.CHAT_GALLERY_FIXTURE_IMAGES;
  const thumbnail=thumbnailPath?readFileSync(thumbnailPath+"/final-04-texture.jpg"):pngFor("detail");
  await page.route("**/*",async route=>{
    const u=new URL(route.request().url()),path=u.pathname;
    if(u.origin!==origin)return route.abort();
    if(!path.startsWith("/api/"))return route.continue();
    const json=(data:unknown)=>route.fulfill({json:data});
    if(path==="/api/workbench/context")return json({user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",
      selectionRequired:false,aiWorkbenchAvailable:true,aiWorkbenchPlanningReadiness:"AVAILABLE",organizations:[{id:"org",name:"合成企业",roles:["listingkit_admin"],
      permissions:["workbench.chat.read","workbench.chat.use","workbench.collection.read","workbench.collection.manage"],
      capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}]});
    for(const {conversation,message,conv,intake,delivery} of scopes){
      if(path===conv)return json({conversation:{ID:conversation,Scope:{OrganizationID:"org",ActorID:"user"},Title:"验收已存近拍",Favorite:false,Archived:false,
       MetadataRevision:1,NextSequence:2,CreatedAt:date,UpdatedAt:date,businessScope:{version:"workbench-scope-v1",kind:"general"}},
       messages:[{ID:message,ConversationID:conversation,Sequence:1,Author:"ASSISTANT",Content:"自己的商品",CreatedAt:date,kind:"OWN_PRODUCT_INTAKE"}],
       proposals:[],before:"",ownProductIntakeAvailable:true});
      if(path===intake)return json({state:"saved",messageId:message,itemId:product,title:"商品（隔离样本）",galleryDeliveryAvailable:true});
      if(path.startsWith(delivery))return route.continue();
    }
    if(path==="/api/image-proxy"&&u.searchParams.get("url")==="https://gallery-origin.invalid/2.jpg"){
      return route.fulfill({body:thumbnail,contentType:thumbnailPath?"image/jpeg":"image/png"});
    }
    return route.fulfill({status:404,json:{code:"NOT_FOUND"}});
  });
  const evidence:unknown[]=[];
  for(const {conversation,delivery,scenario} of scopes){
    await page.goto(origin+"/workbench/ai/chat/"+conversation);
    const card=page.getByRole("region",{name:"商品套图交付"});
    await card.getByRole("button",{name:"查看套图"}).click();
    await expect(card.getByText("已准备 4 / 5 张。",{exact:false})).toBeVisible();
    await expect(card.getByRole("button",{name:/材质特写/})).toBeDisabled();
    const read=async()=>{const res=await context.request.get(origin+delivery,{headers});expect(res.status()).toBe(200);return await res.json()};
    const source=await read(),hasDetail=scenario==="distinct";
    expect(source.basis.detailChoices??[]).toHaveLength(hasDetail?1:0);
    const chooser=card.getByText("从已存原图选择近拍",{exact:true});
    await expect(chooser).toHaveCount(hasDetail?1:0);
    if(!hasDetail)await expect(card.getByText("这套图没有可用的近拍。",{exact:false})).toBeVisible();
    if(hasDetail){
      await chooser.click();
      const option=card.getByRole("button",{name:"确认原图 2 是近拍"});
      await expect(option).toHaveAttribute("aria-pressed","false");
      await option.click();
      await expect(card.getByRole("button",{name:/材质特写/})).toBeEnabled();
      await card.getByRole("button",{name:"这次不加近拍"}).click();
      await expect(card.getByRole("button",{name:/材质特写/})).toBeDisabled();
    }
    await card.getByRole("button",{name:"预览已就绪图片"}).click();
    await expect(card.getByText("已核对 4 / 4 张",{exact:false})).toBeVisible();
    await card.getByRole("button",{name:"只保存已就绪图片"}).click();
    await expect(card.getByText("已保存 · 第 1 版 · 不完整 · 未上架")).toBeVisible();
    const first=(await read()).receipt as GalleryReceipt;
    expect(first.manifest.entries.map(e=>e.slot)).toEqual(["main","scene","benefits","specifications"]);
    expect(galleryReceiptStoryboard(first)?.missing).toEqual(["detail"]);
    const archive=async (actionId:string,roles:GalleryRole[]=["main","scene","benefits","specifications"])=>{
      const r=await context.request.get(origin+delivery+"/actions/"+actionId+"/zip?slots="+roles.join(","),{headers});
      expect(r.status()).toBe(200);return await r.body();
    };
    const oldZip=await archive(first.actionId);
    expect(hash(oldZip)).toBe(first.manifest.sha256);
    expect(readZIP(oldZip)).toEqual(first.manifest.entries.map(e=>[galleryFilename(e.slot),e.sha256]));
    const oldDetail=await context.request.get(origin+delivery+"/actions/"+first.actionId+"/image/detail",{headers});
    expect(oldDetail.status()).toBe(404);
    for(const name of ["主图","使用场景","卖点说明","规格"])await card.getByRole("checkbox",{name,exact:true}).check();
    const downloading=page.waitForEvent("download");
    await card.getByRole("button",{name:"下载所选（4 张） ZIP"}).click();
    const firstDownload=await downloading;
    expect(hash(readFileSync((await firstDownload.path())!))).toBe(hash(oldZip));
    if(!hasDetail){
      await expect(card.getByText("这套图没有可用的近拍。可以先下载其余图片。",{exact:true})).toBeVisible();
      if(scenario==="alias"){
        await card.getByText("这套图没有可用的近拍。可以先下载其余图片。",{exact:true}).scrollIntoViewIfNeeded();
        await page.screenshot({path:info.outputPath("gallery-no-duplicate-"+width+".png")});
      }
      evidence.push({scenario,action:first.actionId,entries:readZIP(oldZip)});
      continue;
    }
    // The same old partial archive stays intact. Add one explicitly chosen
    // independent original, without re-rendering the approved four files.
    await chooser.click();
    const option=card.getByRole("button",{name:"确认原图 2 是近拍"});
    await expect(option).toHaveAttribute("aria-pressed","false");
    await expect.poll(()=>option.locator("img").evaluate((node)=>node instanceof HTMLImageElement && node.naturalWidth>0)).toBe(true);
    await option.scrollIntoViewIfNeeded();
    await page.screenshot({path:info.outputPath("gallery-choose-closeup-"+width+".png")});
    await option.click();
    const preview=page.waitForResponse(res=>res.url()===origin+delivery+"/preview"&&res.request().postDataJSON().edit.role==="detail");
    await card.getByRole("button",{name:"预览整套"}).click();
    const reviewed=await preview;
    expect(reviewed.status()).toBe(200);
    expect(reviewed.request().postDataJSON()).toMatchObject({basisDigest:source.basis.detailChoices[0].digest,parentActionId:first.actionId,edit:{role:"detail"}});
    await expect(card.getByText("已核对 5 / 5 张",{exact:false})).toBeVisible();
    await card.getByRole("button",{name:"确认并保存套图"}).click();
    await expect(card.getByText("已保存 · 第 2 版",{exact:true})).toBeVisible();
    const second=(await read()).receipt as GalleryReceipt;
    expect(second.parentActionId).toBe(first.actionId);
    expect(galleryReceiptStoryboard(second)?.missing??[]).toEqual([]);
    expect(second.basisDigest).toBe(source.basis.detailChoices[0].digest);
    const newZip=await archive(second.actionId,[...galleryRoles]);
    expect(hash(newZip)).toBe(second.manifest.sha256);
    expect(readZIP(newZip)).toEqual(second.manifest.entries.map(e=>[galleryFilename(e.slot),e.sha256]));
    expect(readZIP(newZip).filter(([name])=>name!=="04-detail.png")).toEqual(readZIP(oldZip));
    expect(await archive(first.actionId)).toEqual(oldZip);
    const inspected=await context.request.get(origin+delivery+"/actions/"+second.actionId+"/image/detail",{headers});
    expect(inspected.status()).toBe(200);
    expect(hash(await inspected.body())).toBe(await reviewed.headerValue("x-chat-gallery-sha256"));
    const negative=await context.request.post(origin+delivery+"/preview",{
      headers:{...headers,Origin:origin,"Content-Type":"application/json"},
      data:{basisDigest:hash("forged"),parentActionId:second.actionId,edit:{role:"detail",copy:{title:""}}}});
    expect(negative.status()).toBe(409);
    const auth={Authorization:"Bearer synthetic-offline-only"};
    const toggle=(op:string)=>context.request.post(endpoint+"/__image-write/"+op,{headers:auth});
    expect((await toggle("revoke")).status()).toBe(204);
    try{
      const revoked=await context.request.post(origin+delivery+"/preview",{
       headers:{...headers,Origin:origin,"Content-Type":"application/json"},
       data:{basisDigest:second.basisDigest,parentActionId:second.actionId,edit:{role:"detail",copy:{title:""}}}});
      expect(revoked.status()).toBe(404);
      expect(await archive(first.actionId)).toEqual(oldZip);
    }finally{expect((await toggle("restore")).status()).toBe(204)}
    await page.reload();
    await card.getByRole("button",{name:"查看套图"}).click();
    await expect(card.getByText("已保存 · 第 2 版",{exact:true})).toBeVisible();
    await expect(chooser).toHaveCount(0);
    await card.getByRole("button",{name:/材质特写/}).click();
    await expect(card.getByRole("img",{name:"材质特写预览"})).toBeVisible();
    expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
    await card.getByRole("img",{name:"材质特写预览"}).scrollIntoViewIfNeeded();
    await page.screenshot({path:info.outputPath("gallery-saved-closeup-"+width+".png")});
    evidence.push({scenario,oldAction:first.actionId,newAction:second.actionId,oldArchiveSHA:hash(oldZip),newArchiveSHA:hash(newZip),
      preserved:readZIP(oldZip),detailSHA:second.manifest.entries.find(e=>e.slot==="detail")?.sha256});
  }
  await info.attach("same-release-evidence-"+width,{body:JSON.stringify(evidence,null,2),contentType:"application/json"});
 });
}
