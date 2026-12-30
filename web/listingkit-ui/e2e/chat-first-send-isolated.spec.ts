import {createHash} from "node:crypto";
import {encode} from "@auth/core/jwt";
import {expect,test} from "@playwright/test";

const secret="codex-chat-compose-synthetic-ui-only";
test.skip(process.env.CHAT_COMPOSE_UI_FIXTURE!=="1"||process.env.AUTH_SECRET!==secret,"isolated synthetic Chat endpoints only");

const legacyCases=["success","lost","offline","unavailable","wrong-owner","voice-scope"] as const;
const generalCases=["success","lost","offline","unavailable"] as const;
const cases=[...legacyCases.map(mode=>({mode,general:false,migration:false})),...generalCases.map(mode=>({mode,general:true,migration:false})),
 {mode:"success" as const,general:true,migration:true}];
for(const {mode,general,migration} of cases)test("first plain send uses its original conversation: "+mode+(migration?" (general migration)":general?" (general)":""),async({page,context,baseURL},info)=>{
 const origin=baseURL!,issuer="https://chat-compose.invalid",client="chat-compose-fixture";
 const salt="shuomi."+createHash("sha256").update(JSON.stringify([origin,issuer,client])).digest("hex").slice(0,32)+".session-token";
 const token=await encode({secret,salt,maxAge:600,token:{accessToken:"synthetic-first-send",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,
  identity:{tenantId:"org",userId:"user",userType:"zitadel",roles:[]}}});
 await context.addCookies([{name:salt,value:token,url:origin,httpOnly:true,sameSite:"Lax"}]);
 await page.setViewportSize(mode==="offline"?{width:390,height:844}:{width:1440,height:900});
 if(mode==="voice-scope")await page.addInitScript(()=>{
  const state={starts:0,aborted:0,late:()=>{}};
  Object.assign(window,{firstSendVoice:state});
  class FakeRecognition{
   onresult?: (event:unknown)=>void;
   start(){
    state.starts++;
    state.late=()=>this.onresult?.({resultIndex:0,results:[Object.assign([{transcript:"旧企业不应收到这段听写"}],{isFinal:true})]});
   }
   abort(){state.aborted++;}
  }
  Object.assign(window,{SpeechRecognition:FakeRecognition,webkitSpeechRecognition:FakeRecognition});
 });
 const id="11111111-1111-4111-8111-111111111111",api="/api/workbench/chat/conversations",path="/workbench/ai/chat/"+id;
 const stamp="2026-11-12T00:00:00Z",confirmation="a".repeat(64),inputText="我想先聊聊，哪些思路值得考虑？";
 const conversation={ID:id,Scope:{OrganizationID:"org",ActorID:"user"},Title:"",Favorite:false,Archived:false,MetadataRevision:1,
  NextSequence:1,CreatedAt:stamp,UpdatedAt:stamp,businessScope:{version:"workbench-scope-v1",kind:"general"}};
 const receipt={state:"COMPLETE",sourceSequence:1,plainReply:"chat-plain-reply-v2",userMessageId:"22222222-2222-4222-8222-222222222222",
  assistantMessageId:"33333333-3333-4333-8333-333333333333"};
 let creates=0,reads=0,lookup=0,createKey="",accepted=false,available=mode!=="unavailable";
 const seen:{key:string;content:string}[]=[];
 let postedText=inputText,organization="org",generalActive=general&&!migration;
 await page.route("**/*",async route=>{
  const req=route.request(),url=new URL(req.url()),p=url.pathname;
  if(url.origin!==origin)return route.abort();
  if(!p.startsWith("/api/"))return route.continue();
  const reply=(body:unknown,status=200)=>route.fulfill({status,contentType:"application/json",body:JSON.stringify(body)});
  if(mode==="voice-scope"&&p==="/api/workbench/context/effective-organization"){
   organization=req.postDataJSON().organizationId;
   expect(["org","other-org"]).toContain(organization);
  }
  if(p==="/api/workbench/context"||p==="/api/workbench/context/effective-organization"){
   return reply({user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:organization,effectiveMemberId:organization==="org"?"member":"other-member",
    selectionRequired:false,aiWorkbenchAvailable:true,
    // Preserve the original product cases; the general Chat contract has
    // no product-execution kind.
    ...(generalActive?{aiWorkbenchGeneralComposeAvailable:true}:{aiWorkbenchExecutionKind:"product.content.localize"}),
    aiWorkbenchChatTurnsReady:false,
    aiWorkbenchChatIntentReadiness:"UNAVAILABLE",aiWorkbenchPlanningReadiness:"UNAVAILABLE",
    organizations:(mode==="voice-scope"?["org","other-org"]:["org"]).map(id=>({id,name:id==="org"?"原合成企业":"第二合成企业",
     roles:["listingkit_admin"],permissions:["workbench.chat.use","workbench.chat.read"],
     capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}))});
  }
  if(p===api+"/scopes")return reply({options:[{scope:conversation.businessScope,confirmation}],next:"",incomplete:false});
  if(req.method()==="POST"&&p===api){
   creates++;createKey=req.headers()["idempotency-key"];
   expect(req.postDataJSON()).toEqual({scopeConfirmation:confirmation,scopeSelection:{kind:"general"}});
   return reply({conversation,replay:false});
  }
  if(req.method()==="GET"&&p===api+"/"+id){
   reads++;
   return reply({conversation:{...conversation,NextSequence:accepted?3:1,Scope:mode==="wrong-owner"?{OrganizationID:"other",ActorID:"user"}:conversation.Scope},
    messages:accepted?[{ID:receipt.userMessageId,ConversationID:id,Sequence:1,Author:"USER",Content:postedText,CreatedAt:stamp},
     {ID:receipt.assistantMessageId,ConversationID:id,Sequence:2,Author:"ASSISTANT",Content:"这是一条真实流程的合成回复。",CreatedAt:stamp}]:[],
    proposals:[],before:"",plainReplyAvailable:available});
  }
  if(req.method()==="POST"&&p===api+"/"+id+"/messages"){
   const key=req.headers()["idempotency-key"],body=req.postDataJSON();
   expect(key).toBeTruthy();expect(key).not.toBe(createKey);
   expect(body).toEqual({content:postedText,plainReply:"chat-plain-reply-v2"});
   seen.push({key,content:body.content});
   if(mode==="offline"&&seen.length===1)return route.abort("internetdisconnected");
   if(seen.length>1)expect(seen[seen.length-1]).toEqual(seen[0]);
   accepted=true;
   if(mode==="lost"&&seen.length===1)return reply({code:"OUTCOME_UNKNOWN"},503);
   return reply(receipt);
  }
  if(req.method()==="GET"&&seen.length&&p===api+"/"+id+"/plain-replies/"+seen[0].key){
   lookup++;
   return accepted?reply(receipt):reply({code:"NOT_FOUND"},404);
  }
  if(req.method()!=="GET")throw new Error("unexpected mutation "+req.method()+" "+p);
  return reply({code:"NOT_FOUND"},404);
 });
 const input=page.getByRole("textbox",{name:"需求",exact:true});
 const navigation=page.getByRole("navigation",{name:"会话视图"});
 const navigationLabels=["新建会话","最近会话","收藏会话","归档会话"];
 const voice=page.getByRole("button",{name:"开始语音输入",exact:true});
 await page.goto("/workbench/ai/chat/new");
 await expect(input).toBeEnabled({timeout:30000});
 const oldImage={
  pointer:"77777777-7777-4777-8777-777777777777",
  caption:inputText,
  png:"iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVR4nGP4z8AAAAMBAQDJ/pLvAAAAAElFTkSuQmCC",
  textKey:'ai-workbench:compose:["user","org","general"]',
  pointerKey:'chat-image-draft:["user","org","member","new:general"]',
  skillKey:'chat-library-choice:["user","org","/workbench/ai/chat/new"]',
 };
 if(migration){
  await page.evaluate(async o=>{
   sessionStorage.setItem(o.textKey,o.caption);
   sessionStorage.setItem(o.pointerKey,o.pointer);
   sessionStorage.setItem(o.skillKey,"/workbench/agents/skills/official/use?"+new URLSearchParams({
    skill_actor:"user",skill_org:"org",skill_target:"product-image",skill_id:"88888888-8888-4888-8888-888888888888",
    skill_version:"1",skill_digest:"a".repeat(64),skill_chat:"/workbench/ai/chat/new"}));
   await new Promise<void>((resolve,reject)=>{
    const open=indexedDB.open("shuomi-chat-images",1);
    open.onupgradeneeded=()=>open.result.createObjectStore("drafts");
    open.onerror=()=>reject(open.error);
    open.onsuccess=()=>{
     const db=open.result,tx=db.transaction("drafts","readwrite");
     tx.objectStore("drafts").put({pictures:[new Blob([Uint8Array.from(atob(o.png),c=>c.charCodeAt(0))],{type:"image/png"})]},
       JSON.stringify(["user","org","member",o.pointer]));
     tx.oncomplete=()=>{db.close();resolve();};tx.onerror=()=>{db.close();reject(tx.error);};
    };
   });
  },oldImage);
  await page.reload();
  await expect(input).toHaveValue(oldImage.caption);
  generalActive=true;
  await page.reload();
  const clear=page.getByRole("button",{name:"取消原技能选择",exact:true});
  await expect(clear).toBeVisible();
  await expect(input).toHaveValue("");
  await input.fill(inputText);
  await expect(page.getByRole("button",{name:"开始对话",exact:true})).toBeDisabled();
  expect(creates).toBe(0);expect(seen).toHaveLength(0);
  await clear.click();
  await expect(clear).toHaveCount(0);
  await expect(page.getByRole("button",{name:"开始对话",exact:true})).toBeEnabled();
 }
 await input.fill(inputText);
 const originalNavigationX=(await navigation.boundingBox())?.x;
 if(mode==="success"){
  for(const label of navigationLabels)await expect(navigation.getByRole("link",{name:label,exact:true})).toBeVisible();
  await expect(voice).toBeVisible();
  await expect(page.getByRole("heading",{name:"规划暂不可用",exact:true})).toHaveCount(0);
  await page.screenshot({path:info.outputPath("same-workspace-before.png"),animations:"disabled"});
 }
 await page.getByRole("button",{name:"开始对话",exact:true}).click();
 if(mode==="wrong-owner"){
  await expect(page.getByText("无法确认新会话的归属。原文已保留，尚未发送。")).toBeVisible();
  await expect(page).toHaveURL(origin+"/workbench/ai/chat/new");
  expect(seen).toHaveLength(0);expect(creates).toBe(1);expect(reads).toBe(1);
  return;
 }
 await expect(page).toHaveURL(origin+path);
 if(mode==="unavailable"){
  await expect(page.getByText("首条消息还没发出。文字已保留，可以继续编辑；模型可用后再发送。")).toBeVisible();
  await expect(input).toHaveValue(inputText);
  await expect(input).toBeEditable();
  postedText=inputText+"（继续补充）";
  await input.fill(postedText);
  await page.reload();
  await expect(input).toHaveValue(postedText);
  expect(seen).toHaveLength(0);
  available=true;
  await page.reload();
  await expect(input).toHaveValue(postedText);
  await page.getByRole("button",{name:"发送消息",exact:true}).click();
 }
 if(mode==="lost"||mode==="offline"){
  const recover=page.getByRole("button",{name:"核对原消息",exact:true});
  await expect(recover).toBeEnabled();
  await expect(voice).toHaveCount(0);
  await page.reload();
  await expect(recover).toBeEnabled();
  expect(seen).toHaveLength(1);expect(lookup).toBe(0);
  await recover.click();
  if(mode==="offline"){
   const retry=page.getByRole("button",{name:"重新提交原消息",exact:true});
   await expect(retry).toBeEnabled();
   await expect(input).toHaveValue(inputText);
   expect(seen).toHaveLength(1);expect(lookup).toBe(1);
   await retry.click();
  }
 }
 // Recovery can still show the pending draft while the original conversation mounts.
 const transcript=page.getByRole("region",{name:"会话消息",exact:true});
 await expect(transcript.getByText(postedText,{exact:true})).toBeVisible({timeout:6000});
 await expect(transcript.getByText("这是一条真实流程的合成回复。",{exact:true})).toBeVisible();
 await expect(input).toHaveValue("");
 if(mode==="success"){
  for(const label of navigationLabels)await expect(navigation.getByRole("link",{name:label,exact:true})).toBeVisible();
  await expect(voice).toBeVisible();
  await expect(page.getByRole("heading",{name:"有什么想交给硕米？",exact:true})).toHaveCount(0);
  expect(originalNavigationX).toBeDefined();
  expect((await navigation.boundingBox())?.x).toBeCloseTo(originalNavigationX!,0);
  await page.screenshot({path:info.outputPath("same-workspace-after.png"),animations:"disabled"});
 }
 await page.reload();
 await expect(page.getByText("这是一条真实流程的合成回复。",{exact:true})).toBeVisible();
 if(mode==="success"){
  await page.goBack();
  await expect(page).toHaveURL(origin+"/workbench/ai/chat/new");
  await expect(input).toHaveValue("");
  await page.goForward();
  await expect(page).toHaveURL(origin+path);
  await expect(page.getByText("这是一条真实流程的合成回复。",{exact:true})).toBeVisible();
 }
 if(mode==="voice-scope"){
  const switchTo=async(label:string)=>{
   await page.getByRole("button",{name:"我的账户",exact:true}).click();
   await page.getByRole("button",{name:"切换企业",exact:true}).click();
   const menu=page.getByRole("dialog",{name:"切换企业"});
   await menu.getByRole("radio",{name:new RegExp("^"+label)}).check();
   await menu.getByRole("button",{name:"确认切换",exact:true}).click();
  };
  const voiceProof=()=>page.evaluate(()=>{
   const {starts,aborted}=(window as unknown as {firstSendVoice:{starts:number;aborted:number}}).firstSendVoice;
   return {starts,aborted};
  });
  await expect(voice).toBeEnabled();
  expect(await voiceProof()).toEqual({starts:0,aborted:0});
  await voice.click();
  await expect(page.getByRole("button",{name:"停止语音输入",exact:true})).toBeVisible();
  await expect(page.getByRole("button",{name:"发送消息",exact:true})).toBeDisabled();
  await switchTo("第二合成企业");
  await expect(page.getByRole("heading",{name:"会话不可用",exact:true})).toBeVisible();
  await expect(voice).toHaveCount(0);
  expect(await voiceProof()).toEqual({starts:1,aborted:1});
  await page.evaluate(()=>(window as unknown as {firstSendVoice:{late:()=>void}}).firstSendVoice.late());
  await switchTo("原合成企业");
  await expect(input).toHaveValue("");
  expect(await page.evaluate(()=>JSON.stringify({...sessionStorage}))).not.toContain("旧企业不应收到这段听写");
 }
 if(migration){
  // The new message deliberately uses identical text: only the general-text
  // slot may be cleared, not the old caption or its paired IndexedDB blob.
  const stored=await page.evaluate(async o=>{
   const image=await new Promise<Blob>((resolve,reject)=>{
    const open=indexedDB.open("shuomi-chat-images",1);open.onerror=()=>reject(open.error);
    open.onsuccess=()=>{
     const db=open.result,tx=db.transaction("drafts","readonly");
     const get=tx.objectStore("drafts").get(JSON.stringify(["user","org","member",o.pointer]));
     get.onsuccess=()=>resolve(get.result.pictures[0]);get.onerror=()=>reject(get.error);
     tx.oncomplete=()=>db.close();
    };
   });
   return {caption:sessionStorage.getItem(o.textKey),pointer:sessionStorage.getItem(o.pointerKey),
    skill:sessionStorage.getItem(o.skillKey),png:btoa(String.fromCharCode(...new Uint8Array(await image.arrayBuffer())))};
  },oldImage);
  expect(stored).toEqual({caption:oldImage.caption,pointer:oldImage.pointer,skill:null,png:oldImage.png});
  generalActive=false;
  await page.goto("/workbench/ai/chat/new");
  await expect(input).toHaveValue(oldImage.caption);
 }
 expect(creates).toBe(1);expect(seen).toHaveLength(mode==="offline"?2:1);
 expect(lookup).toBe(mode==="lost"||mode==="offline"?1:0);
});

for(const width of [1440,390])test("retained full ordinary Chat uses its configured Harness: "+width,async({page,context,baseURL})=>{
  const origin=baseURL!,issuer="https://chat-compose.invalid",client="chat-compose-fixture";
  const salt="shuomi."+createHash("sha256").update(JSON.stringify([origin,issuer,client])).digest("hex").slice(0,32)+".session-token";
  const token=await encode({secret,salt,maxAge:600,token:{accessToken:"synthetic-retained-full",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,
    identity:{tenantId:"org",userId:"user",userType:"zitadel",roles:[]}}});
  await context.addCookies([{name:salt,value:token,url:origin,httpOnly:true,sameSite:"Lax"}]);
  await page.setViewportSize({width,height:width===390?844:900});
  const id="11111111-1111-4111-8111-111111111111",api="/api/workbench/chat/conversations",path="/workbench/ai/chat/"+id;
  const stamp="2026-12-25T00:00:00Z",confirmation="a".repeat(64),revision="b".repeat(64);
  const conversation={ID:id,Scope:{OrganizationID:"org",ActorID:"user"},Title:"",Favorite:false,Archived:false,MetadataRevision:1,
    NextSequence:1,CreatedAt:stamp,UpdatedAt:stamp,businessScope:{version:"workbench-scope-v1",kind:"general"}};
  const offer={revision:"c".repeat(64),routeRevision:revision,model:"Qualified model",billingMode:"usage_only",maxMicropoints:"0",maxModelCalls:4,textOnly:true};
  const sent:{key:string;content:string}[]=[],messages:object[]=[];
  let creates=0,prepares=0,ready=true;
  await page.route("**/*",async route=>{
    const req=route.request(),url=new URL(req.url()),p=url.pathname;
    if(url.origin!==origin)return route.abort();
    if(!p.startsWith("/api/"))return route.continue();
    const reply=(body:unknown,status=200)=>route.fulfill({status,contentType:"application/json",body:JSON.stringify(body)});
    if(p==="/api/workbench/context")return reply({user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",
      selectionRequired:false,aiWorkbenchAvailable:true,aiWorkbenchGeneralComposeAvailable:true,aiWorkbenchCommerceRouteState:"SELECTED",
      aiWorkbenchExecutionKind:"product.content.localize",aiWorkbenchChatTurnsReady:true,aiWorkbenchStoreChoiceSelected:true,
      aiWorkbenchChatIntentReadiness:"AVAILABLE",aiWorkbenchPlanningReadiness:"AVAILABLE",
      organizations:[{id:"org",name:"合成企业",roles:["listingkit_admin"],permissions:["workbench.chat.use","workbench.chat.read"],capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}]});
    if(p===api+"/scopes")return reply({options:[{scope:conversation.businessScope,confirmation}],next:"",incomplete:false});
    if(req.method()==="POST"&&p===api){
      creates++;
      expect(req.postDataJSON()).toEqual({scopeConfirmation:confirmation,scopeSelection:{kind:"general"}});
      return reply({conversation,replay:false});
    }
    if(req.method()==="GET"&&p===api+"/"+id){
      const prepare=url.searchParams.get("prepare")==="send";
      if(prepare)prepares++;
      return reply({conversation:{...conversation,NextSequence:messages.length+1},messages,proposals:[],before:"",plainReplyAvailable:false,
        ...(prepare&&ready?{commerceGoalOffer:offer}:{commerceGoalUnavailable:true,commerceGoalNeedsModelRefresh:true})});
    }
    if(req.method()==="POST"&&p===api+"/"+id+"/messages"){
      const key=req.headers()["idempotency-key"],body=req.postDataJSON();
      expect(key).toBeTruthy();expect(body).toEqual({content:body.content,plainReply:"chat-plain-reply-v2",commerceGoalRouteRevision:revision});
      expect(sent.some(x=>x.key===key)).toBe(false);
      sent.push({key,content:body.content});
      const n=messages.length+1,userMessageId="22222222-2222-4222-8222-22222222222"+n,assistantMessageId="33333333-3333-4333-8333-33333333333"+n;
      messages.push({ID:userMessageId,ConversationID:id,Sequence:n,Author:"USER",Content:body.content,CreatedAt:stamp},
        {ID:assistantMessageId,ConversationID:id,Sequence:n+1,Author:"ASSISTANT",Content:"经营回复 "+n,CreatedAt:stamp});
      return reply({state:"COMPLETE",sourceSequence:n,plainReply:"chat-plain-reply-v2",userMessageId,assistantMessageId});
    }
    if(req.method()!=="GET")throw Error("unexpected mutation "+p);
    return reply({code:"NOT_FOUND"},404);
  });
  const input=page.getByRole("textbox",{name:"需求",exact:true});
  await page.goto("/workbench/ai/chat/new");
  await expect(input).toBeEditable({timeout:30000});
  await input.fill("请帮我规划新品");
  await expect(page.getByText("作为经营任务",{exact:true})).toHaveCount(0);
  expect(prepares).toBe(0);
  await page.getByRole("button",{name:"开始对话",exact:true}).click();
  await expect(page).toHaveURL(origin+path);
  await expect(page.getByText("经营回复 1",{exact:true})).toBeVisible();
  expect(creates).toBe(1);expect(sent).toHaveLength(1);expect(prepares).toBe(1);
  await page.reload();
  await expect(page.getByText("经营回复 1",{exact:true})).toBeVisible();
  expect(prepares).toBe(1);expect(sent).toHaveLength(1);
  ready=false;
  await input.fill("再补充两个真实型号");
  await page.getByRole("button",{name:"发送消息",exact:true}).click();
  await expect(page.getByText(/原文已保留，尚未发送/)).toBeVisible();
  await expect(input).toHaveValue("再补充两个真实型号");
  expect(prepares).toBe(2);expect(sent).toHaveLength(1);
  await page.reload();
  await expect(input).toHaveValue("再补充两个真实型号");
  expect(prepares).toBe(2);
  ready=true;
  await page.getByRole("button",{name:"发送消息",exact:true}).click();
  await expect(page.getByText("经营回复 3",{exact:true})).toBeVisible();
  expect(creates).toBe(1);expect(sent).toHaveLength(2);expect(prepares).toBe(3);
  await expect(input).toHaveValue("");
  await expect(page.getByText("作为经营任务",{exact:true})).toHaveCount(0);
});
