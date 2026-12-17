import {createHash} from "node:crypto";
import {createServer, type ServerResponse} from "node:http";
import {encode} from "@auth/core/jwt";
import {expect,test} from "@playwright/test";

const secret="codex-chat-compose-synthetic-ui-only";
test.skip(process.env.CHAT_PLAIN_STREAM_FIXTURE!=="1"||process.env.AUTH_SECRET!==secret,"loopback synthetic Chat only");

const id="11111111-1111-4111-8111-111111111111",api="/api/workbench/chat/conversations",path="/workbench/ai/chat/"+id;
const stamp="2026-11-12T00:00:00Z",confirmation="a".repeat(64),inputText="你好，请给我一句建议。";
const partialText="网络先发来的暂态预览。",finalText="已经存入原会话的一条回复。";
const conversation={ID:id,Scope:{OrganizationID:"org",ActorID:"user"},Title:"",Favorite:false,Archived:false,MetadataRevision:1,
 NextSequence:1,CreatedAt:stamp,UpdatedAt:stamp,businessScope:{version:"workbench-scope-v1",kind:"general"}};
const receipt={state:"COMPLETE",sourceSequence:1,plainReply:"chat-plain-reply-v2",userMessageId:"22222222-2222-4222-8222-222222222222",
 assistantMessageId:"33333333-3333-4333-8333-333333333333"};

for(const mode of ["new-handoff","detail-mobile","cut-committed","cut-missing","switch","json-same-request","default-off"] as const)
test("plain reply network stream: "+mode,async({page,context,baseURL})=>{
 test.setTimeout(60_000);
 const origin=baseURL!;
 const salt="shuomi."+createHash("sha256").update(JSON.stringify([origin,"https://chat-compose.invalid","chat-compose-fixture"])).digest("hex").slice(0,32)+".session-token";
 const token=await encode({secret,salt,maxAge:600,token:{accessToken:"synthetic-chat-stream",expiresAt:Math.floor(Date.now()/1000)+600,
  identityVersion:3,identity:{tenantId:"org",userId:"user",userType:"zitadel",roles:[]}}});
 await context.addCookies([{name:salt,value:token,url:origin,httpOnly:true,sameSite:"Lax"}]);
 if(mode==="detail-mobile")await page.setViewportSize({width:390,height:844});
 let accepted=false,creates=0,reads=0,createKey="",organization="org",eventResponse:ServerResponse|undefined, wireClosed=false;
 const seen:{key:string;body:unknown;stream:boolean}[]=[], looks:string[]=[];
 const frame=(event:string,value:unknown)=>`event: ${event}\ndata: ${JSON.stringify(value)}\n\n`;
 const cors={"Access-Control-Allow-Origin":origin,"Access-Control-Allow-Credentials":"true"};
 const server=createServer((req,res)=>{
  if(req.method==="OPTIONS"){
   res.writeHead(204,{...cors,"Access-Control-Allow-Methods":"POST","Access-Control-Allow-Headers":"Accept, Content-Type, Idempotency-Key, X-Expected-User-ID, X-Expected-Organization-ID"});res.end();return;
  }
  if(req.method==="POST"&&req.url===api+"/"+id+"/messages"&&req.headers.accept==="text/event-stream"){
   const bytes:Buffer[]=[];req.on("data",chunk=>bytes.push(chunk));
   req.on("end",()=>{
    seen.push({key:String(req.headers["idempotency-key"]),body:JSON.parse(Buffer.concat(bytes).toString("utf8")),stream:true});
    if(mode==="json-same-request"){
     accepted=true;res.writeHead(200,{...cors,"Content-Type":"application/json"});res.end(JSON.stringify(receipt));return;
    }
    eventResponse=res;res.on("close",()=>{wireClosed=true;});
    res.writeHead(200,{...cors,"Content-Type":"text/event-stream; charset=utf-8","Cache-Control":"no-store"});res.flushHeaders();
    res.write(frame("answer_delta",{seq:1,text:partialText}));
   });
   return;
  }
  res.writeHead(404);res.end();
 });
 await new Promise<void>((resolve,reject)=>{server.once("error",reject);server.listen(0,"127.0.0.1",resolve);});
 const address=server.address();
 if(!address||typeof address==="string")throw new Error("fixture server did not bind");
 try {
  await page.route("**/*",async route=>{
   const req=route.request(),url=new URL(req.url()),p=url.pathname;
   if(url.origin!==origin)return route.abort();
   if(!p.startsWith("/api/"))return route.continue();
   const reply=(body:unknown,status=200)=>route.fulfill({status,contentType:"application/json",body:JSON.stringify(body)});
   if(p==="/api/workbench/context/effective-organization")organization=req.postDataJSON().organizationId;
   if(p==="/api/workbench/context"||p==="/api/workbench/context/effective-organization"){
    return reply({user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:organization,effectiveMemberId:organization==="org"?"member":"other-member",
     selectionRequired:false,aiWorkbenchAvailable:true,aiWorkbenchExecutionKind:"product.content.localize",aiWorkbenchChatTurnsReady:false,
     aiWorkbenchChatIntentReadiness:"UNAVAILABLE",aiWorkbenchPlanningReadiness:"UNAVAILABLE",
     organizations:["org","other-org"].map(id=>({id,name:id==="org"?"原合成企业":"第二合成企业",
      roles:["listingkit_admin"],permissions:["workbench.chat.use","workbench.chat.read"],capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}))});
   }
   if(p===api+"/scopes")return reply({options:[{scope:conversation.businessScope,confirmation}],next:"",incomplete:false});
   if(req.method()==="POST"&&p===api){
    creates++;createKey=req.headers()["idempotency-key"];
    expect(req.postDataJSON()).toEqual({scopeConfirmation:confirmation,scopeSelection:{kind:"general"}});
    return reply({conversation,replay:false});
   }
   if(req.method()==="GET"&&p===api+"/"+id){
    reads++;
    if(organization!=="org")return reply({code:"NOT_FOUND"},404);
    return reply({conversation:{...conversation,NextSequence:accepted?3:1},
     messages:accepted?[{ID:receipt.userMessageId,ConversationID:id,Sequence:1,Author:"USER",Content:inputText,CreatedAt:stamp},
      {ID:receipt.assistantMessageId,ConversationID:id,Sequence:2,Author:"ASSISTANT",Content:finalText,CreatedAt:stamp}]:[],
     proposals:[],before:"",plainReplyAvailable:true,...(mode==="default-off"?{}:{plainReplyStreamingAvailable:true})});
   }
   if(req.method()==="POST"&&p===api+"/"+id+"/messages"){
    if(req.headers().accept==="text/event-stream")return route.continue({url:"http://127.0.0.1:"+address.port+p});
    seen.push({key:req.headers()["idempotency-key"],body:req.postDataJSON(),stream:false});
    expect(["default-off","cut-missing"]).toContain(mode);
    accepted=true;
    return reply(receipt);
   }
   if(req.method()==="GET"&&p.startsWith(api+"/"+id+"/plain-replies/")){
    const key=p.split("/").at(-1)!;
    looks.push(key);
    expect(organization).toBe("org");
    expect(key).toBe(seen[0]?.key);
    return accepted?reply(receipt):reply({code:"NOT_FOUND"},404);
   }
   if(req.method()!=="GET")throw new Error("unexpected mutation "+req.method()+" "+p);
   return reply({code:"NOT_FOUND"},404);
  });
  await page.goto(mode==="new-handoff"?"/workbench/ai/chat/new":path);
  const input=page.getByRole("textbox",{name:"需求",exact:true});
  await expect(input).toBeEnabled({timeout:30_000});
  await input.fill(inputText);
  if(mode==="new-handoff"){
   await page.getByRole("button",{name:"开始对话",exact:true}).click();
   await expect(page).toHaveURL(origin+path);
   await expect(input).toHaveValue(inputText);
   expect(seen).toHaveLength(0);
   expect(looks).toHaveLength(0);
  }
  await page.getByRole("button",{name:"发送消息",exact:true}).click();
  await expect.poll(()=>seen.length).toBe(1);
  expect(seen[0].key).toMatch(/^[0-9a-f-]{36}$/);expect(seen[0].key).not.toBe(createKey);
  expect(seen[0].body).toEqual({content:inputText,plainReply:"chat-plain-reply-v2"});
  expect(seen[0].stream).toBe(mode!=="default-off");
  const preview=page.getByRole("group",{name:"正在回复"});
  if(mode!=="default-off"&&mode!=="json-same-request"){
   await expect(preview.getByText(partialText,{exact:true})).toBeVisible();
   expect(looks).toHaveLength(0);
   await expect(page.getByText(finalText,{exact:true})).toHaveCount(0);
   if(mode==="switch"){
    await page.getByRole("button",{name:"我的账户",exact:true}).click();
    await page.getByRole("button",{name:"切换企业",exact:true}).click();
    const menu=page.getByRole("dialog",{name:"切换企业"});
    await menu.getByRole("radio",{name:/^第二合成企业/}).check();
    await menu.getByRole("button",{name:"确认切换",exact:true}).click();
    await expect(page.getByRole("heading",{name:"会话不可用",exact:true})).toBeVisible();
    await expect(preview).toHaveCount(0);
    await expect.poll(()=>wireClosed).toBe(true);
    expect(seen).toHaveLength(1);expect(looks).toHaveLength(0);
    return;
   }
   if(mode==="cut-committed"||mode==="cut-missing"){
    accepted=mode==="cut-committed";
    eventResponse!.destroy();
   } else {
    eventResponse!.write(frame("answer_delta",{seq:2,text:"后到的第二段。"}));
    await expect(preview).toContainText("后到的第二段。");
    expect(looks).toHaveLength(0);
    accepted=true;
    eventResponse!.end(frame("committed",{seq:3,receipt}));
   }
  }
  if(mode==="cut-missing"){
   const read=page.getByRole("button",{name:"核对原消息",exact:true});
   const retry=page.getByRole("button",{name:"重新提交原消息",exact:true});
   await expect(read).toBeEnabled();
   await expect(preview).toHaveCount(0);
   await expect(retry).toHaveCount(0);
   expect(seen).toHaveLength(1);expect(looks).toEqual([seen[0].key]);
   await read.click();
   await expect(retry).toBeEnabled();
   expect(seen).toHaveLength(1);
   await retry.click();
   await expect.poll(()=>seen.length).toBe(2);
   expect(seen[1]).toEqual({...seen[0],stream:false});
  }
  await expect(page).toHaveURL(origin+path);
  await expect(page.getByText(finalText,{exact:true})).toHaveCount(1);
  await expect(page.getByText(finalText,{exact:true})).toBeVisible();
  await expect(preview).toHaveCount(0);
  await expect(input).toHaveValue("");
  expect(reads).toBeGreaterThanOrEqual(2);
  expect(creates).toBe(mode==="new-handoff"?1:0);
  expect(looks).toEqual(mode==="default-off"?[]:Array(mode==="cut-missing"?2:1).fill(seen[0].key));
  await page.reload();
  await expect(page.getByText(finalText,{exact:true})).toHaveCount(1);
  expect(seen).toHaveLength(mode==="cut-missing"?2:1);
  expect(await page.evaluate(()=>JSON.stringify({...sessionStorage}))).not.toContain(partialText);
 } finally {
  eventResponse?.destroy();
  server.closeAllConnections();
  await new Promise<void>(resolve=>server.close(()=>resolve()));
 }
});