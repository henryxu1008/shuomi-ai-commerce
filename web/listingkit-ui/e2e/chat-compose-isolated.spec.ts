import { createHash } from "node:crypto";
import { encode } from "@auth/core/jwt";
import { expect, test } from "@playwright/test";

const secret = "codex-chat-compose-synthetic-ui-only";
test.skip(process.env.CHAT_COMPOSE_UI_FIXTURE !== "1" || process.env.AUTH_SECRET !== secret, "requires the explicit isolated synthetic UI fixture");

for(const mode of ["normal","lost","offline"])test("ordinary reply with a temporary store: "+mode,async({page,context,baseURL})=>{
 test.setTimeout(80000);
 const origin=baseURL!,issuer="https://chat-compose.invalid",client="chat-compose-fixture";
 const name=`shuomi.${createHash("sha256").update(JSON.stringify([origin,issuer,client])).digest("hex").slice(0,32)}.session-token`;
 const token=await encode({secret,salt:name,maxAge:600,token:{accessToken:"synthetic-plain",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,identity:{tenantId:"org",userId:"user",userType:"zitadel",roles:[]}}});
 await context.addCookies([{name,value:token,url:origin,httpOnly:true,sameSite:"Lax"}]);
 const id="11111111-1111-4111-8111-111111111111",stamp="2026-11-12T00:00:00Z";
 const root="/api/workbench/chat/conversations/"+id;
 const choice={kind:"store",storeId:"33333333-3333-4333-8333-333333333333",scopeConfirmation:"e".repeat(64),connectionVersion:1};
 const slot="ai-workbench:store-choice:"+JSON.stringify(["user","org","conversation:"+id]);
 await page.addInitScript(({slot,choice})=>{if(!sessionStorage.getItem("seeded")){sessionStorage.setItem(slot,JSON.stringify(choice));sessionStorage.setItem("seeded","1")}}, {slot,choice});
 const conversation={ID:id,Scope:{OrganizationID:"org",ActorID:"user"},Title:"",Favorite:false,Archived:false,MetadataRevision:1,NextSequence:1,CreatedAt:stamp,UpdatedAt:stamp,businessScope:{version:"workbench-scope-v1",kind:"general"}};
 const receipt={state:"COMPLETE",sourceSequence:1,plainReply:"chat-plain-reply-v2",userMessageId:"22222222-2222-4222-8222-222222222222",assistantMessageId:"44444444-4444-4444-8444-444444444444"};
 const messages=[{ID:receipt.userMessageId,ConversationID:id,Sequence:1,Author:"USER",Content:"hello",CreatedAt:stamp,listingManualAllowed:true},{ID:receipt.assistantMessageId,ConversationID:id,Sequence:2,Author:"ASSISTANT",Content:"Hello there!",CreatedAt:stamp}];
 let answered=false,posts=0,key="",reads=0,listingReads=0;
 await page.route("**/*",async route=>{
 const req=route.request(),url=new URL(req.url()),path=url.pathname;
 if(url.origin!==origin)return route.abort();
 if(!path.startsWith("/api/"))return route.continue();
 const json=(body:unknown,status=200)=>route.fulfill({status,contentType:"application/json",body:JSON.stringify(body)});
 if(path==="/api/workbench/context")return json({user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",selectionRequired:false,aiWorkbenchAvailable:true,aiWorkbenchExecutionKind:"product.content.localize",aiWorkbenchExecutionReadiness:"AVAILABLE",aiWorkbenchPlanningReadiness:"AVAILABLE",organizations:[{id:"org",name:"合成企业",roles:["listingkit_admin"],permissions:["workbench.chat.use","workbench.chat.read","workbench.supply.read","workbench.supply.manage"],capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}]});
 if(path.startsWith(root+"/listing"))listingReads++;
 if(path===root&&req.method()==="GET")return json({conversation,messages:answered?messages:[],plainReplyAvailable:true,messageListingAvailable:true,proposals:[],before:""});
 if(req.method()!=="GET"){
 posts++;expect(path).toBe(root+"/messages");expect(req.postDataJSON()).toEqual({content:"hello",plainReply:"chat-plain-reply-v2"});
 const sentKey=req.headers()["idempotency-key"];expect(sentKey).toBeTruthy();
 if(posts===1){
 key=sentKey;
 if(mode==="lost")return json({code:"OUTCOME_UNKNOWN"},503);
 if(mode==="offline")return route.abort("internetdisconnected");
 }else{expect(sentKey).toBe(key);}
 answered=true;return json(receipt);
 }
 if(key&&path===root+"/plain-replies/"+key){reads++;if(mode==="offline"&&!answered)return json({code:"NOT_FOUND"},404);answered=true;return json(receipt)}
 return json({code:"NOT_FOUND"},404);
 });
 await page.goto("/workbench/ai/chat/"+id);
 const input=page.getByRole("textbox",{name:"需求",exact:true});
 await expect(input).toBeEnabled({timeout:30000});
 await input.fill("hello");
 const send=page.getByRole("button",{name:"发送消息",exact:true});
 await expect(send).toBeEnabled();
 await send.click();
 if(mode!=="normal"){
 const recover=page.getByRole("button",{name:"核对原消息",exact:true});
 await expect(recover).toBeEnabled();
 await page.reload();
 const recoveryActions=page.getByRole("group",{name:"原请求操作"});
 const retry=recoveryActions.getByRole("button",{name:"重新提交原消息",exact:true});
 await expect(recover).toBeEnabled();
 await expect(retry).toHaveCount(0);
 expect(posts).toBe(1);expect(reads).toBe(0);
 await recoveryActions.evaluate(group=>{group.setAttribute("tabindex","-1");(group as HTMLElement).focus()});
 await page.keyboard.press("Tab");
 await expect(recoveryActions.getByRole("button",{name:"核对原消息",exact:true})).toBeFocused();
 await page.keyboard.press("Enter");
 if(mode==="offline"){
  await expect(retry).toBeEnabled();
  expect(posts).toBe(1);expect(reads).toBe(1);
  await expect(input).toHaveValue("hello");
  await recover.focus();
  await page.keyboard.press("Tab");
  await expect(retry).toBeFocused();
  await page.keyboard.press("Enter");
 } else {
  await expect(retry).toHaveCount(0);
 }
 }
 await expect(page.getByText("Hello there!",{exact:true})).toBeVisible();
 await expect(page.getByRole("button",{name:"核对刊登"})).toHaveCount(0);
 await expect(page.getByRole("button",{name:"消息操作"})).toHaveCount(1);
 await expect(input).toHaveValue("");
 await page.reload();
 await expect(page.getByText("Hello there!",{exact:true})).toBeVisible();
 await expect(page.getByRole("button",{name:"核对刊登"})).toHaveCount(0);
 await expect(page.getByRole("button",{name:"消息操作"})).toHaveCount(1);
 expect(await page.evaluate(key=>sessionStorage.getItem(key),slot)).toBe(JSON.stringify(choice));
 if(mode==="normal"){
   const menu=page.getByRole("button",{name:"消息操作"});
   await menu.focus();
   await page.keyboard.press("Enter");
   await expect(page.getByRole("menuitem",{name:"从这条消息开始刊登"})).toBeVisible();
   await page.keyboard.press("Escape");
   Object.assign(messages[0],{Content:"请帮助我把这款商品上架",listingSuggested:true});
   await page.setViewportSize({width:390,height:844});
   await page.reload();
   await expect(page.getByRole("button",{name:"核对刊登"})).toBeVisible();
   await expect(menu).toHaveCount(0);
 }
 expect(listingReads).toBe(0);
 expect(posts).toBe(mode==="offline"?2:1);expect(reads).toBe(mode==="normal"?0:1);
});

test("keeps the conversation readable while composing on desktop and mobile", async ({page,context,baseURL},info)=>{
 test.setTimeout(60_000);
 const origin=baseURL!,issuer="https://chat-compose.invalid",client="chat-compose-fixture";
 const name=`shuomi.${createHash("sha256").update(JSON.stringify([origin,issuer,client])).digest("hex").slice(0,32)}.session-token`;
 const token=await encode({secret,salt:name,maxAge:600,token:{accessToken:"synthetic-chat-layout",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,identity:{tenantId:"org",userId:"user",userType:"zitadel",roles:[]}}});
 await context.addCookies([{name,value:token,url:origin,httpOnly:true,sameSite:"Lax"}]);
 const id="11111111-1111-4111-8111-111111111111",date="2026-11-18T00:00:00Z";
 const conversation={ID:id,Scope:{OrganizationID:"org",ActorID:"user"},Title:"商品整理",Favorite:false,Archived:false,MetadataRevision:1,NextSequence:2,CreatedAt:date,UpdatedAt:date,businessScope:{version:"workbench-scope-v1",kind:"general"}};
 const messages=[{ID:"22222222-2222-4222-8222-222222222222",ConversationID:id,Sequence:1,Author:"USER",Content:"请核对原商品照片。",CreatedAt:date}];
 let hasHistory=false;
 await page.route("**/*",async route=>{
  const req=route.request(),url=new URL(req.url()),path=url.pathname;
  if(url.origin!==origin)return route.abort();
  if(!path.startsWith("/api/"))return route.continue();
  const json=(body:unknown,status=200)=>route.fulfill({status,contentType:"application/json",body:JSON.stringify(body)});
  expect(req.method()).toBe("GET");
  if(path==="/api/workbench/context")return json({user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",selectionRequired:false,aiWorkbenchAvailable:true,aiWorkbenchExecutionKind:"product.content.localize",aiWorkbenchExecutionReadiness:"AVAILABLE",aiWorkbenchPlanningReadiness:"AVAILABLE",organizations:[{id:"org",name:"合成企业",roles:["listingkit_admin"],permissions:["workbench.chat.use","workbench.chat.read","workbench.collection.read","workbench.collection.manage"],capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}]});
  if(path===`/api/workbench/chat/conversations/${id}`)return json({conversation,messages:hasHistory?messages:[],ownProductIntakeAvailable:true,proposals:[],before:""});
  return json({code:"NOT_FOUND"},404);
 });
 await page.goto("/workbench/ai/chat/"+id);
 const input=page.getByRole("textbox",{name:"需求",exact:true});
 const examples=page.getByRole("group",{name:"选用示例填入输入框"});
 for(const viewport of [{width:1440,height:900},{width:390,height:844}]){
  await page.setViewportSize(viewport);
  await expect(input).toBeEnabled();
  await expect(examples.getByRole("button")).toHaveCount(3);
  const emptyInput=(await input.boundingBox())!;
  expect(emptyInput.height).toBeGreaterThan(52);
  expect((await examples.boundingBox())!.y).toBeGreaterThan(emptyInput.y+emptyInput.height);
  expect(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth)).toBe(true);
  await examples.getByRole("button",{name:/^整理商品内容/}).click();
  await expect(input).toBeFocused();
  await expect(input).toHaveValue(/把这个商品的描述和卖点整理成英文/);
  await expect(examples).toHaveCount(0);
  await input.clear();
  await expect(examples).toBeVisible();
 }
 hasHistory=true;
 await page.reload();
 await expect(examples).toHaveCount(0);
 const shortcuts=page.getByRole("group",{name:"常用操作",exact:true});
 const navigation=page.getByRole("navigation",{name:"会话视图",exact:true});
 await expect(navigation.getByRole("link",{name:"返回最近会话"})).toHaveAttribute("href","/workbench/ai/chat/recent");
 await expect(navigation.getByRole("link",{name:/收藏会话|归档会话/})).toHaveCount(0);
 await expect(page.getByRole("button",{name:"收藏",exact:true})).toHaveCount(1);
 await expect(page.getByRole("button",{name:"归档",exact:true})).toHaveCount(1);
 await expect(page.getByText(/当前企业：|^通用业务$/)).toHaveCount(0);
 for(const viewport of [{width:1440,height:900},{width:390,height:844}]){
  await page.setViewportSize(viewport);
  await expect(input).toBeEnabled();
  await expect(shortcuts).toHaveCount(0);
  await expect(page.getByRole("button",{name:"查看全部可见店铺概况"})).toHaveCount(0);
  await expect(page.getByRole("button",{name:"添加自有商品"})).toHaveCount(0);
  const initialHeight=(await input.boundingBox())!.height;
  expect(initialHeight).toBeLessThanOrEqual(36);
  await input.fill("请整理商品资料");
  await expect(shortcuts).toHaveCount(0);
  await page.screenshot({path:info.outputPath(`composer-typing-${viewport.width}.png`)});
  await input.fill(Array.from({length:16},(_,index)=>`资料 ${index+1}`).join("\n"));
  const expandedHeight=(await input.boundingBox())!.height;
  expect(expandedHeight).toBeGreaterThan(initialHeight);
  expect(expandedHeight).toBeLessThanOrEqual(128);
  await expect(page.getByText("请核对原商品照片。",{exact:true})).toBeInViewport();
  expect(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth)).toBe(true);
  await input.clear();
  await page.getByRole("button",{name:"选择店铺",exact:true}).click();
  await expect(page.getByRole("dialog",{name:"选择店铺"}).getByRole("button",{name:"查看全部可见店铺概况"})).toBeVisible();
  await page.keyboard.press("Escape");
 }
 await input.fill("整理这张商品照片");
 await page.locator('input[aria-label="选择商品照片"]').setInputFiles({
  name:"product.png",mimeType:"image/png",
  buffer:Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVR4nGP4z8AAAAMBAQDJ/pLvAAAAAElFTkSuQmCC","base64"),
 });
 await expect(page.getByRole("button",{name:"发送并整理商品"})).toBeEnabled();
 await expect(page.getByRole("button",{name:"查看全部可见店铺概况"})).toHaveCount(0);
 await expect(input).toHaveValue("整理这张商品照片");
});

for(const manual of [false,true])test(`creates a skill in Chat with ${manual?"manual selection":"automatic invocation"} and recovers original requests`,async({page,context,baseURL},info)=>{
 test.setTimeout(60_000);
 const origin=baseURL!,namespace=createHash("sha256").update(JSON.stringify([origin,"https://chat-compose.invalid","chat-compose-fixture"])).digest("hex").slice(0,32),name=`shuomi.${namespace}.session-token`;
 const token=await encode({secret,salt:name,maxAge:600,token:{accessToken:"synthetic-chat-compose",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,identity:{tenantId:"org",userId:"user",userType:"zitadel",roles:[]}}});
 await context.addCookies([{name,value:token,url:origin,httpOnly:true,sameSite:"Lax"}]);
 const id="11111111-1111-4111-8111-111111111111",skillId="22222222-2222-4222-8222-222222222222",root="019aaf91-67a0-7000-8000-aaaaaaaaaaaa",revisedKey="019aaf91-67a1-7000-8000-bbbbbbbbbbbb",digest="a".repeat(64),base="/api/workbench/chat/conversations",authoring=`${base}/${id}/skill-authoring`;
 const selected={version:2,digest},requirement="创建保留品牌和型号的标题技能，用 Python 合并连续空格",modification="也保留规格";
 const draft={name:"short-title",displayName:"标题整理",description:"整理标题",instructions:"保留型号。",script:{description:"合并重复空格",source:"def normalize(title):\n    return ' '.join(title.split())"}};
 const revised={...draft,instructions:"保留型号和规格。"};
 const conversation={ID:id,Scope:{OrganizationID:"org",ActorID:"user"},Title:"",Favorite:false,Archived:false,MetadataRevision:1,NextSequence:1,CreatedAt:"2026-11-18T00:00:00Z",UpdatedAt:"2026-11-18T00:00:00Z",businessScope:{version:"workbench-scope-v1",kind:"general"}};
 let creates=0,createKey="",initialTurn="",initialBody="",generationComplete=false,revision=false,saves=0,savePending=false,saved=false,modelGenerations=0;
 const turnKeys:string[]=[];
 const job=()=>({key:root,generationKey:revision?revisedKey:root,revision:revision?revisedKey:root,state:generationComplete?"COMPLETE":"UNKNOWN",requirement,draft:generationComplete?(revision?revised:draft):null,billing:generationComplete?"committed":"pending",savePending,savedSkillId:saved?skillId:null});
 const messages=()=>turnKeys.flatMap((key,index)=>[{ID:`00000000-0000-4000-8000-${String(index*2+1).padStart(12,"0")}`,ConversationID:id,Sequence:index*2+1,Author:"USER",Content:index?modification:requirement,CreatedAt:"2026-11-18T00:00:00Z"},{ID:`00000000-0000-4000-8000-${String(index*2+2).padStart(12,"0")}`,ConversationID:id,Sequence:index*2+2,Author:"ASSISTANT",Content:"技能草稿",kind:"AGENT_SKILL_REF",turnKey:key,CreatedAt:"2026-11-18T00:00:00Z"}]);
 await page.route("**/*",async route=>{
  const req=route.request(),url=new URL(req.url()),path=url.pathname;
  if(url.origin!==origin)return route.abort();if(!path.startsWith("/api/"))return route.continue();
  const json=(body:unknown,status=200)=>route.fulfill({status,contentType:"application/json",body:JSON.stringify(body)});
  if(path==="/api/workbench/context")return json({user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",selectionRequired:false,aiWorkbenchAvailable:true,projectCenterAvailable:true,aiWorkbenchChatTurnsReady:true,aiWorkbenchChatIntentReadiness:"AVAILABLE",aiWorkbenchExecutionKind:"product.content.localize",aiWorkbenchExecutionReadiness:"AVAILABLE",aiWorkbenchPlanningReadiness:"AVAILABLE",organizations:[{id:"org",name:"合成企业",roles:["listingkit_admin"],permissions:["workbench.chat.use","workbench.chat.read"],capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}]});
  if(path===base+"/scopes")return json({options:[{scope:{version:"workbench-scope-v1",kind:"general"},confirmation:digest}],next:"",incomplete:false});
  if(path===base+"/skill-authoring")return json({skill:{name:"创建技能",version:3,digest:"c".repeat(64),description:"创作文字技能"},titleSkill:{name:"创建技能",...selected,description:"起草个人标题技能"},ready:true,scripts:true});
  if(path===base&&req.method()==="POST"){
   creates++;if(creates===1){createKey=req.headers()["idempotency-key"];return json({code:"OUTCOME_UNKNOWN"},503);}
   expect(req.headers()["idempotency-key"]).toBe(createKey);expect(req.postDataJSON().receiptOnly).toBe(true);return json({conversation,replay:true});
  }
  if(path===`${base}/${id}`)return json({conversation,messages:messages(),proposals:[],before:""});
  if(path===`${base}/${id}/turns`){
   const key=req.headers()["idempotency-key"];
   if(!initialTurn){initialTurn=key;initialBody=req.postData()!;expect(key).not.toBe(createKey);expect(req.postDataJSON()).toEqual({content:requirement,...(manual?{creatorOnly:true}:{})});turnKeys.push(key);modelGenerations++;return json({state:"UNKNOWN",kind:"CREATE_TITLE_SKILL",skill:selected,authoring:job()});}
   if(key===initialTurn){expect(req.postData()).toBe(initialBody);generationComplete=true;return json({state:"COMPLETE",kind:"CREATE_TITLE_SKILL",skill:selected,authoring:job()});}
   expect(req.postDataJSON()).toEqual({content:modification,skill:selected,revision:{root,baseRevision:root,snapshot:draft}});
   if(!turnKeys.includes(key)){turnKeys.push(key);modelGenerations++;}revision=true;return json({state:"COMPLETE",kind:"CREATE_TITLE_SKILL",skill:selected,authoring:job()});
  }
  if(path===authoring+"/"+root+"/recover-generation"&&req.method()==="POST"){
   expect(req.postData()).toBeNull();
   expect(modelGenerations).toBe(1);
   generationComplete=true;
   return json(job());
  }
  if(path.startsWith(`${base}/${id}/turns/`))return json({state:generationComplete?"COMPLETE":"UNKNOWN",kind:"CREATE_TITLE_SKILL",skill:selected,authoring:job()});
  if(path===authoring+"/validate")return json({valid:true});
  if(path===authoring+"/"+root+"/save-package"){
   saves++;expect(req.postDataJSON()).toEqual({revision:revisedKey,draft:{...revised,instructions:"保留已核实的型号和规格。"}});savePending=true;return json({code:"OUTCOME_UNKNOWN"},503);
  }
  if(path===authoring+"/"+root+"/recover-save"){expect(req.postData()).toBeNull();saved=true;savePending=false;return json(job());}
  return json({code:"NOT_FOUND"},404);
 });
 await page.setViewportSize(manual?{width:390,height:844}:{width:1440,height:1000});
 await page.goto("/workbench/ai/chat/new");
 const storeButton=page.getByRole("button",{name:"选择店铺",exact:true});
 const skillButton=page.getByRole("button",{name:"选择技能",exact:true});
 await expect(storeButton).toBeVisible();
 await expect(skillButton).toBeVisible();
 // Measure both controls in one frame once the toolbar has settled.
 await expect.poll(async () => storeButton.evaluate((store, skill) => {
  const left=store.getBoundingClientRect(),right=skill.getBoundingClientRect();
  return right.left>=left.right && Math.abs(right.top-left.top)<1;
 },await skillButton.elementHandle())).toBe(true);
 if(manual){
  await skillButton.click();
  const drawer=page.getByRole("dialog",{name:"选择技能"});
  await expect(drawer.getByRole("button",{name:"创建商品标题技能",exact:true})).toHaveCount(0);
  await drawer.getByRole("button",{name:/创建技能/}).click();
 }
 await expect(page.getByText("进入技能创作",{exact:true})).toHaveCount(0);await expect(page.getByRole("button",{name:/项目操作/})).toHaveCount(0);
 await page.getByLabel("需求",{exact:true}).fill(requirement);await page.getByRole("button",{name:"开始对话",exact:true}).click();
 await expect(page.getByRole("button",{name:"核对原创建请求",exact:true})).toBeEnabled();await page.reload();await page.getByRole("button",{name:"核对原创建请求",exact:true}).click();
 await expect(page.getByRole("button",{name:"继续发送原消息",exact:true})).toBeEnabled();
 expect(modelGenerations).toBe(0);
 await page.getByRole("button",{name:"继续发送原消息",exact:true}).click();
 await expect(page).toHaveURL(new RegExp("/chat/"+id));await page.reload();
 expect(modelGenerations).toBe(1);await expect(page.getByLabel("技能需求",{exact:true})).toHaveCount(0);
 await page.getByRole("button",{name:"核实原生成请求",exact:true}).click();
 await expect(page.getByRole("textbox",{name:"正文",exact:true})).toHaveValue(draft.instructions);
 await page.getByRole("button",{name:"重试同一消息",exact:true}).click();
 await expect(page.getByRole("textbox",{name:"需求",exact:true})).toBeEnabled();
 expect(modelGenerations).toBe(1);
 await page.getByRole("button",{name:"让 Chat 修改",exact:true}).click();
 await page.getByRole("textbox",{name:"需求",exact:true}).fill(modification);await page.getByRole("button",{name:"发送消息",exact:true}).click();
 const editors=page.getByRole("textbox",{name:"正文",exact:true});await expect(editors).toHaveCount(2);await expect(editors.last()).toHaveValue(revised.instructions);
 await editors.last().fill("保留已核实的型号和规格。");
 const save=page.getByRole("button",{name:"保存到我的技能",exact:true}).last();await expect(save).toBeDisabled();await expect(save).toBeEnabled();await expect(editors.last()).toHaveValue("保留已核实的型号和规格。");expect(saves).toBe(0);await save.click();
 await expect(page.getByRole("button",{name:"核实原保存",exact:true})).toBeVisible();await page.reload();
 await page.getByRole("button",{name:"核实原保存",exact:true}).last().click();await expect(page.getByRole("link",{name:"查看我的技能"}).last()).toHaveAttribute("href","/workbench/agents/skills/mine?skillId="+skillId);
 expect(saves).toBe(1);expect(modelGenerations).toBe(2);
 await expect(page.getByRole("button",{name:"保存到我的技能",exact:true})).toHaveCount(0);
 await expect(page.getByText("已保存到我的技能。").last()).toBeVisible();
 await page.getByRole("button",{name:"资源与能力",exact:true}).click();
 await expect(page.getByText("模型规划不会直接修改商品。",{exact:true})).toBeVisible();
 await page.getByRole("button",{name:"返回对话",exact:true}).click();
 await expect(page.getByText(/\d[\d.,]*\s*(?:AI\s*)?点数|点数金额|费用详情/)).toHaveCount(0);
 expect(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth)).toBe(true);
 await page.screenshot({path:info.outputPath(`chat-skill-${manual?"manual":"automatic"}.png`)});
});
test("creates a private text skill and uses it with original-message recovery", async ({page, context, baseURL}) => {
  test.setTimeout(60_000);
  const origin = baseURL!;
  const namespace = createHash("sha256").update(JSON.stringify([origin,"https://chat-compose.invalid","chat-compose-fixture"])).digest("hex").slice(0,32);
  const name = `shuomi.${namespace}.session-token`;
  const token = await encode({secret,salt:name,maxAge:600,token:{accessToken:"synthetic-chat-compose",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,identity:{tenantId:"org",userId:"user",userType:"zitadel",roles:[]}}});
  await context.addCookies([{name,value:token,url:origin,httpOnly:true,sameSite:"Lax"}]);
  const conversationId = "11111111-1111-4111-8111-111111111111";
  const scope = {OrganizationID:"org",ActorID:"user"};
  const now = new Date().toISOString();
  const conversation = {ID:conversationId,Scope:scope,Title:"交接笔记",Favorite:false,Archived:false,MetadataRevision:1,NextSequence:1,CreatedAt:now,UpdatedAt:now,businessScope:{version:"workbench-scope-v1",kind:"general"}};
  const conversationPath = `/api/workbench/chat/conversations/${conversationId}`;
  const authoringPath = conversationPath + "/skill-authoring";
  let key = "";
  const v3Digest = "a".repeat(64);
  const savedSkill = {id:"22222222-2222-4222-8222-222222222222",version:1,digest:"b".repeat(64)};
  const requirement = "把交接笔记整理成待办事项";
  const input = "校对说明书；小胡负责更新进度";
  const laterInput = "周五核对物料清单";
  const oversized = "需要核对物料。".repeat(250);
  const oversizedPlanning = "需要补充完整的商品背景。".repeat(150);
  const answer = `| 事项 | 负责人 |
| --- | --- |
| 校对说明书 | 待确认 |
| 更新进度 | 小胡 |

<img src="https://chat-compose.invalid/pixel" />`;
  const draft = {name:"handoff-notes",displayName:"交接待办",description:"把交接笔记整理为待办事项。",instructions:"提取事项和负责人。"};
  let saved = false, generated = false, complete = false, messageKey = "", unknownKey = "", sends = 0, unknownReads = 0, storeRoutes = 0;
  let rejectedKey = "";
  let generationRequests = 0, generationChecks = 0, saveRequests = 0, saveChecks = 0;
  const job = () => ({key,revision:key,state:"COMPLETE",requirement,draft,billing:"usage_only",savePending:saveRequests>0&&!saved,savedSkillId:saved?savedSkill.id:null,purpose:"chat-text",...(saved?{savedSkill}:{})});
  await page.route("**/*", async route => {
    const req = route.request(), url = new URL(req.url()), path = url.pathname;
    if (url.origin !== origin) return route.abort();
    if (!path.startsWith("/api/")) return route.continue();
    const json = (body:unknown, status=200) => route.fulfill({status,contentType:"application/json",body:JSON.stringify(body)});
    if (path === "/api/workbench/context") return json({user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",selectionRequired:false,aiWorkbenchAvailable:true,projectCenterAvailable:true,aiWorkbenchChatTurnsReady:true,aiWorkbenchChatIntentReadiness:"AVAILABLE",aiWorkbenchExecutionKind:"product.content.localize",aiWorkbenchExecutionReadiness:"UNAVAILABLE",aiWorkbenchPlanningReadiness:"NEEDS_CONFIGURATION",organizations:[{id:"org",name:"合成企业",roles:["listingkit_admin"],permissions:["workbench.chat.use","workbench.chat.read","workbench.project.manage"],capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}]});
    if (path === "/api/workbench/chat/conversations/skill-authoring") return json({skill:{name:"创建技能",description:"创作文字技能",version:3,digest:v3Digest},titleSkill:{name:"创建技能",description:"创作商品标题技能",version:2,digest:"c".repeat(64)},ready:true,scripts:true,textReady:true});
    if (path === conversationPath) return json({conversation,proposals:[],before:"",messages:complete ? [{ID:"33333333-3333-4333-8333-333333333333",ConversationID:conversationId,Sequence:2,Author:"ASSISTANT",Content:answer,CreatedAt:now,textSkillVersion:1}] : []});
    if (path === conversationPath + "/turns") {
      expect(req.postDataJSON()).toEqual({content:requirement,creatorOnly:true});
      return json({state:"COMPLETE",kind:"CLARIFY"});
    }
    if (path === authoringPath) return json({drafts:generated?[job()]:[],next:""});
    if (path.startsWith(authoringPath+"/")&&path.endsWith("/start")) {
      generationRequests++;
      key=req.headers()["idempotency-key"];
      expect(key).toMatch(/^[0-9a-f-]{36}$/);
      expect(path).toBe(authoringPath+"/"+key+"/start");
      expect(req.postDataJSON()).toEqual({requirement,skillVersion:3,skillDigest:v3Digest});
      return json({code:"OUTCOME_UNKNOWN"},503);
    }
    if (path === authoringPath + "/" + key + "/recover-generation") {
      generationChecks++;
      expect(req.postData()).toBeNull();
      generated = true;
      return json(job());
    }
    if (path === authoringPath + "/validate") return json({valid:true});
    if (path === authoringPath + "/" + key + "/save-package") {
      expect(req.postDataJSON()).toEqual({revision:key,draft:{...draft,instructions:"提取事项和负责人，缺失时标记待确认。"}});
      saveRequests++;
      return json({code:"OUTCOME_UNKNOWN"},503);
    }
    if (path === authoringPath + "/" + key + "/recover-save") {
      saveChecks++;
      expect(req.postData()).toBeNull();
      saved = true;
      return json(job());
    }
    if (path === conversationPath + "/intent") {storeRoutes++; return json({code:"INVALID_REQUEST"},400);}
    if (path === conversationPath + "/messages/receipt") {
      const key=req.headers()["idempotency-key"];
      if (key===unknownKey) {
        expect(req.postDataJSON()).toEqual({content:laterInput,textSkill:savedSkill});
        unknownReads++;
        return json({state:"PLANNER_UNKNOWN"});
      }
      expect(key).toBe(messageKey);
      expect(req.postDataJSON()).toEqual({content:input,textSkill:savedSkill});
      complete=true;
      return json({state:"COMPLETE"});
    }
    if (path === conversationPath + "/messages") {
      if (req.postDataJSON().content === oversizedPlanning) {
        rejectedKey = req.headers()["idempotency-key"];
        return json({code:"INPUT_TOO_LARGE",messageAccepted:false},413);
      }
      if (req.postDataJSON().content === oversized) {
        rejectedKey = req.headers()["idempotency-key"];
        return json({code:"TEXT_SKILL_INPUT_LIMIT",messageAccepted:false},413);
      }
      if (complete) {
        expect(req.postDataJSON()).toEqual({content:laterInput,textSkill:savedSkill});
        const sentKey = req.headers()["idempotency-key"];
        expect(unknownKey).toBe("");
        unknownKey = sentKey;
        expect(sentKey).not.toBe(messageKey);
        return json({state:"PLANNER_UNKNOWN"},202);
      }
      expect(req.postDataJSON()).toEqual({content: input,textSkill:savedSkill});
      sends++;
      expect(req.headers()["idempotency-key"]).not.toBe(rejectedKey);
      expect(sends).toBe(1);
      messageKey = req.headers()["idempotency-key"];
      return json({code:"OUTCOME_UNKNOWN"},503);
    }
    if (path === "/api/workbench/skills/personal") return json({items:saved?[{canEdit:true,canPublish:true,canUse:true,canCopy:false,canExport:false,version:{skill:{id:savedSkill.id,owner:{kind:"USER",id:"user"},creator:"user",headVersion:1,revision:1,createdAt:now,updatedAt:now},version:1,package:{name:draft.name,description:draft.description,displayName:draft.displayName,target:"chat-text",digest:savedSkill.digest,files:null},state:"ENABLED",visibility:"PRIVATE",allowCopy:false,allowExport:false,createdAt:now}}]:[],nextCursor:""});
    return json({code:"NOT_FOUND"},404);
  });
  await page.setViewportSize({width:390,height:844});
  await page.goto(`/workbench/ai/chat/${conversationId}`);
  await page.getByRole("button",{name:"选择技能",exact:true}).click();
  await page.getByRole("dialog",{name:"选择技能"}).getByRole("button",{name:/创建技能/}).click();
  await page.getByRole("textbox",{name:"需求",exact:true}).fill(requirement);
  await page.getByRole("button",{name:"发送消息",exact:true}).click();
  await page.reload();
  await expect(page.getByRole("textbox",{name:"需求",exact:true})).toHaveValue(requirement);
  await page.getByRole("button",{name:"用这段需求创建通用文字技能",exact:true}).click();
  await expect(page.getByLabel("技能需求")).toHaveValue(requirement);
  expect(generationRequests).toBe(0);
  await page.getByRole("button",{name:"生成草稿",exact:true}).click();
  await expect(page.getByText("本次操作暂未确认，请核实原请求。",{exact:true})).toBeVisible();
  await page.reload();
  await page.getByRole("button",{name:"选择技能",exact:true}).click();
  await page.getByRole("button",{name:"查看本会话的文字技能草稿",exact:true}).click();
  await page.getByRole("button",{name:"核实原生成请求",exact:true}).click();
  await page.getByRole("textbox",{name:"正文",exact:true}).fill("提取事项和负责人，缺失时标记待确认。");
  await page.getByRole("button",{name:"保存并在 Chat 启用",exact:true}).click();
  await expect(page.getByRole("button",{name:"核实原保存",exact:true})).toBeEnabled();
  await page.reload();
  await page.getByRole("button",{name:"选择技能",exact:true}).click();
  await page.getByRole("button",{name:"查看本会话的文字技能草稿",exact:true}).click();
  await page.getByRole("button",{name:draft.displayName,exact:true}).click();
  await page.getByRole("button",{name:"核实原保存",exact:true}).click();
  await page.getByRole("button",{name:"在 Chat 中使用",exact:true}).click();
  expect([generationRequests,generationChecks,saveRequests,saveChecks]).toEqual([1,1,1,1]);
  const text = page.getByRole("textbox",{name:"要处理的文字",exact:true});
  await text.fill(oversized);
  await page.getByRole("button",{name:"发送消息",exact:true}).click();
  await expect(page.getByText(/超过了当前模型的输入上限/)).toBeVisible();
  await expect(text).toHaveValue(oversized);
  await expect(text).toBeEnabled();
  await text.fill(oversizedPlanning);
  await page.getByRole("button",{name:"发送消息",exact:true}).click();
  await expect(page.getByText(/这次的对话和商品资料超过可处理的长度/)).toBeVisible();
  await expect(text).toHaveValue(oversizedPlanning);
  await expect(text).toBeEditable();
  await text.fill(input);
  await page.getByRole("button",{name:"发送消息",exact:true}).click();
  await expect(page.getByRole("button",{name:"核对原消息"})).toBeEnabled();
  await page.reload();
  await expect(page.getByRole("textbox",{name:"要处理的文字",exact:true})).toHaveValue(input);
  await page.getByRole("button",{name:"核对原消息"}).click();
  await expect(page.getByText("使用文字技能 v1")).toBeVisible();
  const table = page.getByRole("table");
  await expect(table.getByRole("columnheader",{name:"事项"})).toBeVisible();
  await expect(table.getByRole("row",{name:"校对说明书 待确认"})).toBeVisible();
  await expect(page.locator('img[src="https://chat-compose.invalid/pixel"]')).toHaveCount(0);
  expect(sends).toBe(1);
  await page.getByRole("button",{name:"选择技能",exact:true}).click();
  await page.getByRole("dialog",{name:"选择技能"}).getByRole("button",{name:draft.displayName}).click();
  await page.getByRole("textbox",{name:"要处理的文字",exact:true}).fill(laterInput);
  await page.getByRole("button",{name:"发送消息",exact:true}).click();
  await expect(page.getByText(/核对不会重新发送/)).toBeVisible();
  await page.reload();
  await expect(page.getByRole("textbox",{name:"要处理的文字",exact:true})).toBeDisabled();
  await page.getByRole("button",{name:"核对原消息"}).click();
  await expect(page.getByText(/核对不会重新发送/)).toBeVisible();
  expect(unknownReads).toBe(1);
  expect(storeRoutes).toBe(0);
});
test("retains the input through the original create retry without dispatching a message", async ({page,context,baseURL},info) => {
  const origin=baseURL!,issuer="https://chat-compose.invalid",client="chat-compose-fixture";
  await page.addInitScript(() => {
    const target = window as unknown as {SpeechRecognition: unknown; webkitSpeechRecognition: unknown; voiceFixture: {starts: number; current?: {onresult?: (event: unknown) => void}}};
    target.voiceFixture = {starts:0};
    class FakeSpeechRecognition {
      onresult?: (event: unknown) => void;
      onend?: () => void;
      constructor() { target.voiceFixture.current = this; }
      start() { target.voiceFixture.starts++; }
      stop() { setTimeout(() => this.onend?.(), 0); }
      abort() {}
    }
    target.SpeechRecognition = FakeSpeechRecognition;
    target.webkitSpeechRecognition = FakeSpeechRecognition;
  });
  const namespace=createHash("sha256").update(JSON.stringify([origin,issuer,client])).digest("hex").slice(0,32),name=`shuomi.${namespace}.session-token`;
  const token=await encode({secret,salt:name,maxAge:600,token:{accessToken:"synthetic-chat-compose",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,identity:{tenantId:"org",userId:"user",userType:"zitadel",roles:[]}}});
  await context.addCookies([{name,value:token,url:origin,httpOnly:true,sameSite:"Lax"}]);
  const id="11111111-1111-4111-8111-111111111111",confirmation="a".repeat(64);
  const conversation={ID:id,Scope:{OrganizationID:"org",ActorID:"user"},Title:"",Favorite:false,Archived:false,MetadataRevision:1,NextSequence:1,CreatedAt:"2026-11-12T00:00:00Z",UpdatedAt:"2026-11-12T00:00:00Z",businessScope:{version:"workbench-scope-v1",kind:"general"}};
  let creates=0,firstKey="",firstBody="",messages=0;
  await page.route("**/*",async route=>{
    const req=route.request(),url=new URL(req.url()); if(url.origin!==origin)return route.abort();
    if(!url.pathname.startsWith("/api/"))return route.continue();
    const json=(data:unknown,status=200)=>route.fulfill({status,contentType:"application/json",body:JSON.stringify(data)}),path=url.pathname;
    if(path==="/api/workbench/context")return json({user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",selectionRequired:false,aiWorkbenchAvailable:true,aiWorkbenchExecutionKind:"product.content.localize",aiWorkbenchExecutionReadiness:"AVAILABLE",aiWorkbenchPlanningReadiness:"AVAILABLE",organizations:[{id:"org",name:"合成测试企业",roles:["listingkit_admin"],permissions:["workbench.chat.use","workbench.chat.read"],capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}]});
    if(path==="/api/workbench/chat/conversations/scopes") {const kind=url.searchParams.get("kind")!,projectId=url.searchParams.get("projectId"),storeId=url.searchParams.get("storeId");return json({options:[{scope:{version:"workbench-scope-v1",kind,...(projectId?{projectId}:{}),...(storeId?{storeId}:{})},confirmation,...(projectId?{projectName:"合成项目",storeName:"合成关联店铺"}:storeId?{storeName:"合成店铺"}:{})}],next:"",incomplete:false});}
    if(path==="/api/workbench/chat/conversations"&&req.method()==="POST"){creates++;if(creates===1){firstKey=req.headers()["idempotency-key"];firstBody=req.postData()!;return json({code:"OUTCOME_UNKNOWN"},503);}expect(req.headers()["idempotency-key"]).toBe(firstKey);expect(req.postDataJSON()).toEqual({...JSON.parse(firstBody),receiptOnly:true});return json({conversation,replay:true});}
    if(path===`/api/workbench/chat/conversations/${id}`&&req.method()==="GET")return json({conversation,messages:[],proposals:[],before:""});
    if(path.endsWith("/messages")){messages++;return json({code:"NOT_FOUND"},404);}
    return json({code:"NOT_FOUND"},404);
  });
  await page.goto("/workbench/ai/chat/new");
  for (const viewport of [{width:1440,height:900},{width:390,height:844}]) {
    await page.setViewportSize(viewport);
    for (const theme of ["light", "dark"]) {
      await page.evaluate(value => localStorage.setItem("listingkit-theme", value), theme);
      await page.reload();
      await expect(page.locator("html")).toHaveClass(new RegExp(theme));
      await expect(page.getByLabel("需求")).toBeVisible();
      await expect(page.getByRole("button",{name:"开始对话",exact:true})).toBeVisible();
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
      await page.screenshot({path:info.outputPath(`chat-compose-${viewport.width}-${theme}.png`)});
    }
  }
  await page.setViewportSize({width:390,height:844});
  await page.goto("/workbench/ai/chat/new?projectId=fixture-project");
  await expect(page.getByText("工作背景：合成项目 · 合成关联店铺")).toBeVisible();
  await page.screenshot({path:info.outputPath("chat-compose-project-mobile.png")});
  await page.goto("/workbench/ai/chat/new?storeId=fixture-store");
  await expect(page.getByText("工作背景：合成店铺")).toBeVisible();
  await page.goto("/workbench/ai/chat/new");
  await expect(page.getByLabel("需求")).toBeEnabled();
  // The page translates 6px on entry. Compare typing against its settled position.
  const composer=page.getByLabel("需求");
  await page.locator(".console-page").filter({has:composer}).evaluate(async element=>{
    const entry=element.getAnimations().filter(a=>a instanceof CSSAnimation&&a.animationName==="console-page-enter");
    await Promise.all(entry.map(a=>a.finished));
  });
  const top=(await composer.boundingBox())!.y;
  await composer.fill("【合成测试】请整理商品描述");
  expect(Math.abs((await composer.boundingBox())!.y-top)).toBeLessThan(2);
  expect(await page.evaluate(() => (window as unknown as {voiceFixture:{starts:number}}).voiceFixture.starts)).toBe(0);
  await page.getByRole("button",{name:"开始语音输入"}).click();
  await page.evaluate(() => {
    const fixture = (window as unknown as {voiceFixture:{current:{onresult:(event:unknown)=>void}}}).voiceFixture;
    const item = Object.assign([{transcript:"，补充卖点"}], {isFinal:true});
    fixture.current.onresult({resultIndex:0,results:[item]});
  });
  await expect(page.getByLabel("需求")).toHaveValue("【合成测试】请整理商品描述，补充卖点");
  await page.getByRole("button",{name:"停止语音输入"}).click();
  await page.getByLabel("需求").fill("【合成测试】请整理商品描述");
  await page.screenshot({path:info.outputPath("chat-compose-desktop.png")});
  await page.getByRole("button",{name:"开始对话",exact:true}).click();
  await expect(page.getByRole("button",{name:"核对原创建请求"})).toBeVisible();
  await page.reload(); await expect(page.getByLabel("需求")).toHaveValue("【合成测试】请整理商品描述");
  await page.getByRole("button",{name:"核对原创建请求"}).click();
  await expect(page.getByRole("button",{name:"继续发送原消息",exact:true})).toBeEnabled();
  await expect(page).toHaveURL(/\/chat\/new$/);
  await expect(page.getByLabel("需求")).toHaveValue("【合成测试】请整理商品描述");
  expect(creates).toBe(2); expect(messages).toBe(0);
  await page.goto("/workbench/ai/chat/new?projectId=fixture-project");
  await expect(page.getByText("工作背景：原请求待核对")).toBeVisible();
  await expect(page.getByRole("button",{name:"核对原创建请求"})).toBeDisabled();
  expect(messages).toBe(0); expect(creates).toBe(2);
});

test("routes a store question once and hides cached totals after revoked access",async({page,context,baseURL})=>{
 const origin=baseURL!,issuer="https://chat-compose.invalid",client="chat-compose-fixture";
 const namespace=createHash("sha256").update(JSON.stringify([origin,issuer,client])).digest("hex").slice(0,32),name=`shuomi.${namespace}.session-token`;
 const token=await encode({secret,salt:name,maxAge:600,token:{accessToken:"synthetic-chat-compose",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,identity:{tenantId:"org",userId:"user",userType:"zitadel",roles:[]}}});
 await context.addCookies([{name,value:token,url:origin,httpOnly:true,sameSite:"Lax"}]);
 const id="11111111-1111-4111-8111-111111111111",messageId="22222222-2222-4222-8222-222222222222",stamp="2026-11-12T00:00:00Z";
 const conversation={ID:id,Scope:{OrganizationID:"org",ActorID:"user"},Title:"",Favorite:false,Archived:false,MetadataRevision:1,NextSequence:1,CreatedAt:stamp,UpdatedAt:stamp,businessScope:{version:"workbench-scope-v1",kind:"general"}};
 let intentCalls=0,modelKey="",revoked=false,answered=false;
 await page.route("**/*",async route=>{
  const req=route.request(),url=new URL(req.url());if(url.origin!==origin)return route.abort();if(!url.pathname.startsWith("/api/"))return route.continue();
  const json=(data:unknown,status=200)=>route.fulfill({status,contentType:"application/json",body:JSON.stringify(data)}),path=url.pathname;
  if(path==="/api/workbench/context")return json({user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",selectionRequired:false,aiWorkbenchAvailable:true,aiWorkbenchExecutionKind:"product.content.localize",aiWorkbenchExecutionReadiness:"AVAILABLE",aiWorkbenchPlanningReadiness:"AVAILABLE",aiWorkbenchStoreRouteReadiness:"AVAILABLE",organizations:[{id:"org",name:"合成测试企业",roles:["listingkit_admin"],permissions:["workbench.chat.use","workbench.chat.read","workbench.store.read"],capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}]});
  if(path===`/api/workbench/chat/conversations/${id}`&&req.method()==="GET"){
   const ref={ID:messageId,ConversationID:id,Sequence:2,Author:"ASSISTANT",Content:"店铺概况",CreatedAt:stamp,kind:"STORE_OVERVIEW_REF",storeQueryStatus:"ALL_NON_DELETED",...(revoked?{storeOverviewUnavailable:true}:{currentStoreOverview:{total:3,platforms:{shein:2,temu:1},statuses:{active:3},operatingTypeUnknown:3,readStartedAt:stamp}})};
   return json({conversation,messages:answered?[ref]:[],proposals:[],before:""});
  }
  if(path===`/api/workbench/chat/conversations/${id}/intent`&&req.method()==="POST"){
   intentCalls++;if(intentCalls===1){modelKey=req.headers()["idempotency-key"];return json({code:"OUTCOME_UNKNOWN"},503)}
   expect(req.headers()["idempotency-key"]).toBe(modelKey);expect(req.postDataJSON()).toEqual({content:"我有几个店铺？"});answered=true;return json({state:"COMPLETE"});
  }
  return json({code:"NOT_FOUND"},404);
 });
 await page.goto(`/workbench/ai/chat/${id}`);await page.getByLabel("需求").fill("我有几个店铺？");expect(intentCalls).toBe(0);
 await page.getByRole("button",{name:"发送消息"}).click();await page.getByRole("button",{name:"重试同一消息"}).click();
 await expect(page.getByText("当前可查看 3 家店铺。")).toBeVisible();expect(intentCalls).toBe(2);
 revoked=true;await page.evaluate(()=>{window.dispatchEvent(new Event("blur"));window.dispatchEvent(new Event("focus"));});
 await expect(page.getByText("当前可查看 3 家店铺。")).toHaveCount(0);await expect(page.getByText("当前无权查看或店铺数据暂不可用。")).toBeVisible();
});

test("keeps project operations out of Chat and resumes its rebound conversation",async({page,context,baseURL})=>{
  const origin=baseURL!,issuer="https://chat-compose.invalid",client="chat-compose-fixture";
  const namespace=createHash("sha256").update(JSON.stringify([origin,issuer,client])).digest("hex").slice(0,32);
  const name="shuomi."+namespace+".session-token";
  const token=await encode({secret,salt:name,maxAge:600,token:{accessToken:"synthetic-chat-compose",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,identity:{tenantId:"org",userId:"user",userType:"zitadel",roles:[]}}});
  await context.addCookies([{name,value:token,url:origin,httpOnly:true,sameSite:"Lax"}]);
  const projectId="11111111-1111-4111-8111-111111111111";
  const oldId="22222222-2222-4222-8222-222222222222",newId="33333333-3333-4333-8333-333333333333";
  const storeA="44444444-4444-4444-8444-444444444444",storeB="55555555-5555-4555-8555-555555555555";
  const confirmation="a".repeat(64),stamp="2026-11-17T00:00:00Z";
  const conversation=(id:string,storeId:string)=>({
    ID:id,Scope:{OrganizationID:"org",ActorID:"user"},Title:"",Favorite:false,Archived:false,
    MetadataRevision:1,NextSequence:1,CreatedAt:stamp,UpdatedAt:stamp,businessScope:{version:"workbench-scope-v1",kind:"project",projectId,storeId},
  });
  let planningReady=false,projectsSaved=0,conversationsCreated=0,modelCalls=0;
  await page.route("**/*",async route=>{
    const req=route.request(),url=new URL(req.url());
    if(url.origin!==origin)return route.abort();
    if(!url.pathname.startsWith("/api/"))return route.continue();
    const json=(data:unknown,status=200)=>route.fulfill({status,contentType:"application/json",body:JSON.stringify(data)});
    const path=url.pathname;
    if(path==="/api/workbench/context")return json({
      user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",selectionRequired:false,
      aiWorkbenchAvailable:true,aiWorkbenchExecutionKind:"product.content.localize",projectCenterAvailable:true,
      aiWorkbenchExecutionReadiness:planningReady?"AVAILABLE":"NEEDS_CONFIGURATION",aiWorkbenchPlanningReadiness:planningReady?"AVAILABLE":"NEEDS_CONFIGURATION",
      organizations:[{id:"org",name:"合成验收企业",roles:["listingkit_admin"],permissions:["workbench.chat.use","workbench.chat.read","workbench.project.read","workbench.project.manage","workbench.store.read"],capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}],
    });
    if(path==="/api/workbench/chat/conversations/scopes"){
      const kind=url.searchParams.get("kind");
      const scope={version:"workbench-scope-v1",kind};
      if(kind==="project")return json({options:[{scope:{...scope,projectId,storeId:storeB},confirmation,projectName:"合成项目",storeName:"乙店"}],next:"",incomplete:false});
      if(kind==="store"){
        const ids=url.searchParams.has("storeId")?[url.searchParams.get("storeId")!]:[storeA,storeB];
        return json({options:ids.map(storeId=>({scope:{...scope,storeId},confirmation,storeName:storeId===storeA?"甲店":"乙店"})),next:"",incomplete:false});
      }
      return json({options:[{scope,confirmation}],next:"",incomplete:false});
    }
    if(path==="/api/workbench/projects"&&req.method()==="POST"){
      projectsSaved++;
      expect(req.postDataJSON()).toMatchObject({title:"对话新建项目",goal:"准备商品英文描述",storeId:storeA});
      return json({id:projectId,revision:1,replayed:false});
    }
    if(path==="/api/workbench/chat/conversations"&&req.method()==="POST"){
      conversationsCreated++;
      expect(req.postDataJSON()).toEqual({scopeSelection:{kind:"project",projectId},scopeConfirmation:confirmation});
      return json({conversation:conversation(newId,storeB),replay:false});
    }
    if(path==="/api/workbench/chat/conversations/"+oldId)return json({conversation:conversation(oldId,storeA),messages:[],proposals:[],before:""});
    if(path==="/api/workbench/chat/conversations/"+newId)return json({conversation:conversation(newId,storeB),messages:[],proposals:[],before:""});
    if(path.endsWith("/messages")){modelCalls++;return json({code:"NOT_FOUND"},404);}
    if(path.endsWith("/connection")){
      return json({platform:"shein",attemptId:"",state:"verified",connectionStatus:"connected",version:1,observedAt:stamp});
    }
    return json({code:"NOT_FOUND"},404);
  });
  await page.setViewportSize({width:390,height:844});
  await page.goto("/workbench/ai/chat/new");
  const storeTrigger = page.getByRole("button",{name:"选择店铺",exact:true});
  await expect(storeTrigger).toBeVisible();
  await expect(page.getByRole("button",{name:/项目操作/})).toHaveCount(0);
  await expect(page.getByRole("button",{name:"创建项目",exact:true})).toHaveCount(0);
  expect(projectsSaved).toBe(0);
  expect(conversationsCreated).toBe(0);
  planningReady=true;
  await page.goto("/workbench/ai/chat/"+oldId+"?projectTask=1");
  await expect(page.getByRole("button",{name:/项目操作/})).toHaveCount(0);
  await page.getByLabel("需求").fill("这是尚未提交的草稿");
  await page.reload();
  await expect(page.getByLabel("需求")).toHaveValue("这是尚未提交的草稿");
  await page.getByRole("button",{name:"在新对话中继续"}).click();
  await expect(page.getByLabel("需求")).toHaveValue("这是尚未提交的草稿");
  await expect(page.getByText("工作背景：合成项目 · 乙店")).toBeVisible();
  await page.getByRole("button",{name:"开启项目会话"}).click();
  await page.waitForURL(url=>url.pathname==="/workbench/ai/chat/"+newId && url.searchParams.get("projectTask")==="1");
  await expect(page.getByLabel("需求")).toHaveValue("这是尚未提交的草稿");
  await expect(page.getByText("项目关联店铺：乙店")).toBeVisible();
  await expect(page.getByText("本次任务店铺：未选择")).toBeVisible();
  await page.getByRole("button",{name:"选择店铺",exact:true}).click();
  await page.getByRole("button",{name:"乙店",exact:true}).click();
  await page.getByRole("button",{name:"确认关联"}).click();
  await expect(page.getByText("本次任务店铺：乙店")).toBeVisible();
  expect(conversationsCreated).toBe(1);
  expect(modelCalls).toBe(0);
  expect(await page.evaluate(()=>document.documentElement.scrollWidth<=window.innerWidth)).toBe(true);
});

const imageCases=[...(["complete","model failure","rejection","capacity rejection"] as const).map(outcome=>({outcome,retained:undefined})),
  {outcome:"complete" as const,retained:"selected-unavailable"},
  {outcome:"model failure" as const,retained:"stale-text-handoff"}];
for(const {outcome,retained} of imageCases)test(`sends two ordered images and ${outcome==="complete"?"recovers the original request after reload":`keeps an editable draft after ${outcome}`}${retained?" (retained "+retained+")":""}`, async ({page,context,baseURL})=>{
  test.setTimeout(60_000);
  const failedReply=outcome!=="complete";
  const origin=baseURL!;
  const namespace=createHash("sha256").update(JSON.stringify([origin,"https://chat-compose.invalid","chat-compose-fixture"])).digest("hex").slice(0,32);
  const name=`shuomi.${namespace}.session-token`;
  const token=await encode({secret,salt:name,maxAge:600,token:{accessToken:"synthetic-chat-images",expiresAt:Math.floor(Date.now()/1000)+600,identityVersion:3,identity:{tenantId:"org",userId:"user",userType:"zitadel",roles:[]}}});
  await context.addCookies([{name,value:token,url:origin,httpOnly:true,sameSite:"Lax"}]);
  const id="11111111-1111-4111-8111-111111111111", questionId="22222222-2222-4222-8222-222222222222", answerId="33333333-3333-4333-8333-333333333333";
  const base="/api/workbench/chat/conversations", detail=`${base}/${id}`;
  const question="按顺序说出两张商品图的颜色";
  const pictures=[
    "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVR4nGP4z8AAAAMBAQDJ/pLvAAAAAElFTkSuQmCC",
    "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVR4nGNgYPgPAAEDAQAIicLsAAAAAElFTkSuQmCC",
  ];
  const date="2026-11-18T00:00:00Z",businessScope={version:"workbench-scope-v1",kind:"general"};
  const conversation={ID:id,Scope:{OrganizationID:"org",ActorID:"user"},Title:"",Favorite:false,Archived:false,MetadataRevision:1,NextSequence:1,CreatedAt:date,UpdatedAt:date,businessScope};
  let firstKey="", firstBody="", requests=0, checks=0, creates=0, prepares=0, complete=false;
  const unavailableCheck=retained==="selected-unavailable";
  const oversizedKey="77777777-7777-4777-8777-777777777777";
  let oversized="",oversizedPosts=0;
  if(retained==="stale-text-handoff")await page.addInitScript(({id,question})=>{
    if(sessionStorage.getItem("retained-handoff-seeded"))return;
    sessionStorage.setItem("retained-handoff-seeded","1");
    sessionStorage.setItem("ai-workbench:conversation-draft:"+JSON.stringify(["user","org",id]),
      JSON.stringify({id:"44444444-4444-4444-8444-444444444444",text:question,plainNotSent:true,goalReviewMember:"member"}));
  },{id,question});
  await context.route("**/*",async route=>{
    const req=route.request(),url=new URL(req.url()),path=url.pathname;
    if(url.origin!==origin)return route.abort();
    if(!path.startsWith("/api/"))return route.continue();
    const json=(body:unknown,status=200)=>route.fulfill({status,contentType:"application/json",body:JSON.stringify(body)});
    if(path==="/api/workbench/context")return json({user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",selectionRequired:false,aiWorkbenchAvailable:true,projectCenterAvailable:!failedReply,...(retained?{aiWorkbenchGeneralComposeAvailable:true,aiWorkbenchCommerceRouteState:retained==="stale-text-handoff"?"UNAVAILABLE":"SELECTED",aiWorkbenchStoreChoiceSelected:true}:{}),aiWorkbenchChatTurnsReady:true,aiWorkbenchChatIntentReadiness:"AVAILABLE",aiWorkbenchExecutionKind:"product.content.localize",aiWorkbenchExecutionReadiness:"AVAILABLE",aiWorkbenchPlanningReadiness:"AVAILABLE",organizations:[{id:"org",name:"合成企业",roles:["listingkit_admin"],permissions:["workbench.chat.use","workbench.chat.read"],capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}]});
    if(path===base+"/scopes")return json({options:[{scope:businessScope,confirmation:"a".repeat(64)}],next:"",incomplete:false});
    if(path===base+"/image-questions")return json({available:true});
    if(path===base&&req.method()==="POST"){creates++;return json({conversation,replay:false});}
    if(path===detail){
      if(url.searchParams.has("prepare"))prepares++;
      return json({conversation,messages:complete?[
      {ID:questionId,ConversationID:id,Sequence:1,Author:"USER",Content:question,CreatedAt:date,imageCount:2},
      {ID:answerId,ConversationID:id,Sequence:2,Author:"ASSISTANT",Content:"图 1 是红色，图 2 是蓝色。",CreatedAt:date},
    ]:[],proposals:[],before:"",...(retained?{plainReplyAvailable:false,...(retained==="selected-unavailable"?{commerceGoalUnavailable:true}:{})}:{})});
    }
    if(path===detail+"/image-questions/receipt"){
      checks++;
      expect(req.headers()["idempotency-key"]).toBe(firstKey);
      expect(req.postDataJSON()).toEqual({content:question,images:pictures.map(encoded=>{
        const blob=Buffer.from(encoded,"base64");
        return {sha256:createHash("sha256").update(blob).digest("hex"),bytes:blob.length,mime:"image/png",w:1,h:1};
      })});
      if(unavailableCheck&&checks===2)return json({code:"FORBIDDEN"},403);
      if(unavailableCheck&&checks===3)return json({state:"PLANNER_UNKNOWN"});
      return json(outcome==="complete"?{state:"READY_TO_DISPATCH"}:
        {state:null,storage:outcome==="capacity rejection"?"aborted":outcome==="model failure"?"reserved":"missing"});
    }
    if(path===detail+"/image-questions"){
      if(req.headers()["idempotency-key"]===oversizedKey){
        oversizedPosts++;
        expect(req.postDataJSON()).toEqual({content:question,images:[...pictures,oversized]});
        return json({code:"INVALID_REQUEST",messageAccepted:false},400);
      }
      requests++;
      const key=req.headers()["idempotency-key"],body=req.postData()!;
      expect(req.postDataJSON()).toEqual({content:question,images:pictures});
      if(requests===1){firstKey=key;firstBody=body;return json({code:"OUTCOME_UNKNOWN"},503);}
      if(requests===2){
        expect(key).toBe(firstKey);
        expect(body).toBe(firstBody);
        if(outcome==="rejection")return json({code:"INVALID_REQUEST",messageAccepted:false},400);
        if(outcome==="capacity rejection")return json({code:"STORAGE_LIMIT_EXCEEDED",messageAccepted:false},409);
        if(failedReply)return json({state:"FAILED_BEFORE_DISPATCH",userMessageId:questionId,sourceSequence:1,assistantMessageId:""});
      }else{
        expect(key).not.toBe(firstKey);
      }
      complete=true;
      return json({state:"COMPLETE",userMessageId:questionId,sourceSequence:1,assistantMessageId:answerId});
    }
    const attachmentBase=detail+`/messages/${questionId}/images/`;
    if(path.startsWith(attachmentBase)){
      const picture=pictures[Number(path.slice(attachmentBase.length))];
      return picture?route.fulfill({status:200,contentType:"image/png",body:Buffer.from(picture,"base64")}):json({code:"NOT_FOUND"},404);
    }
    if(req.method()==="POST")throw new Error(`unexpected Chat mutation ${path}`);
    return json({code:"NOT_FOUND"},404);
  });
  await page.setViewportSize({width:390,height:844});
  await page.goto(failedReply?"/workbench/ai/chat/"+id:"/workbench/ai/chat/new");
  await expect(page.getByRole("button",{name:"选择图片"})).toBeEnabled();
  const images=page.locator('input[type="file"][multiple]');
  if(outcome==="rejection"){
    await page.evaluate(()=>{
      const put=IDBObjectStore.prototype.put;
      IDBObjectStore.prototype.put=function(...args:Parameters<typeof put>){
        if(this.name==="drafts"){
          IDBObjectStore.prototype.put=put;
          throw new DOMException("fixture write failure","QuotaExceededError");
        }
        return put.apply(this,args);
      };
    });
  }
  if(outcome==="complete"){
    await images.setInputFiles(pictures.map((picture,index)=>({name:`photo-${index}.png`,mimeType:"image/png",buffer:Buffer.from(picture,"base64")})));
  }else{
    const transfer=await page.evaluateHandle(payload=>{
      const data=new DataTransfer();
      payload.forEach((picture,index)=>data.items.add(new File([Uint8Array.from(atob(picture),letter=>letter.charCodeAt(0))],`photo-${index}.png`,{type:"image/png"})));
      return data;
    },outcome==="model failure"?[...pictures,pictures[0]]:pictures);
    const input=page.getByRole("textbox",{name:"需求",exact:true});
    if(outcome==="model failure"){
      await input.dispatchEvent("drop",{dataTransfer:transfer});
      await page.getByRole("button",{name:"移除图 3",exact:true}).click();
      await expect(page.getByRole("img",{name:"图 3",exact:true})).toHaveCount(0);
    }else{
      await input.evaluate((element,clipboardData)=>element.dispatchEvent(new ClipboardEvent("paste",{clipboardData,bubbles:true,cancelable:true})),transfer);
    }
  }
  await expect(page.getByRole("img",{name:"图 2"})).toBeVisible();
  await page.getByRole("textbox",{name:"需求",exact:true}).fill(question);
  if(outcome==="rejection"){
    await expect(page.getByRole("button",{name:"发送消息",exact:true})).toBeDisabled();
    await page.getByRole("button",{name:"重试保存图片",exact:true}).click();
    await expect(page.getByRole("button",{name:"发送消息",exact:true})).toBeEnabled();
  }
  if(!failedReply){
    await page.getByRole("button",{name:"开始对话",exact:true}).click();
    await expect(page).toHaveURL(new RegExp("/chat/"+id),{timeout:20_000});
  }
  await expect(page.getByRole("img",{name:"图 2"})).toBeVisible();
  expect(requests).toBe(0);
  const questionInput=page.getByRole("textbox",{name:"需求",exact:true});
  const send=page.getByRole("button",{name:"发送消息",exact:true});
  if(outcome==="rejection"){
    oversized=await page.evaluate(()=>{const c=document.createElement("canvas");c.width=8193;c.height=1;return c.toDataURL().split(",")[1]});
    await images.setInputFiles({name:"wide.png",mimeType:"image/png",buffer:Buffer.from(oversized,"base64")});
    await expect(page.getByRole("button",{name:"移除图 3",exact:true})).toBeEnabled();
    await send.click();
    await expect(page.getByText(/8192 像素/)).toBeVisible();
    await expect(questionInput).toBeEditable();
    expect(requests).toBe(0);
    // Restore an already pending group whose original rejection response was lost.
    await page.evaluate(({id,question,key})=>new Promise<void>((resolve,reject)=>{
      const pointer=sessionStorage.getItem("chat-image-draft:"+JSON.stringify(["user","org","member","conversation:"+id]));
      const slot=JSON.stringify(["user","org","member",pointer]);
      const db=indexedDB.open("shuomi-chat-images",1);
      db.onerror=()=>reject(db.error);
      db.onsuccess=()=>{
        const tx=db.result.transaction("drafts","readwrite"),store=tx.objectStore("drafts"),read=store.get(slot);
        read.onsuccess=()=>store.put({pictures:read.result.pictures,pending:{content:question,key,conversation:id}},slot);
        tx.oncomplete=()=>{db.result.close();resolve()};
        tx.onabort=()=>reject(tx.error);
      };
    }),{id,question,key:oversizedKey});
    await page.reload();
    await page.getByRole("button",{name:"核实原图片提问",exact:true}).click();
    await expect(page.getByText(/浏览器无法核实原图/)).toBeVisible();
    expect(oversizedPosts).toBe(0);
    expect(checks).toBe(0);
    await page.getByRole("button",{name:"继续处理原图片提问",exact:true}).click();
    await expect(questionInput).toBeEditable();
    expect(oversizedPosts).toBe(1);
    await page.getByRole("button",{name:"移除图 3",exact:true}).click();
  }
  if(outcome==="model failure"){
    await questionInput.fill("字".repeat(2731));
    await expect(send).toBeDisabled();
    await expect(page.getByText("图片提问不能超过 8192 字节。")).toBeVisible();
    await expect(questionInput).toBeEditable();
    await expect(page.getByRole("button",{name:"移除图 2",exact:true})).toBeEnabled();
    expect(requests).toBe(0);
    await questionInput.fill(question);
  }
  const duplicate=async()=>{
    const popup=page.waitForEvent("popup");
    await page.evaluate(()=>{window.open(window.location.href,"_blank")});
    const other=await popup;
    // The popup event precedes creation of the conversation composer.
    await other.getByRole("textbox",{name:"需求",exact:true}).waitFor();
    await expect(other.getByRole("img",{name:"图 2"})).toBeVisible();
    return other;
  };
  if(outcome==="model failure"&&!retained){
    const other=await duplicate();
    await other.getByRole("textbox",{name:"需求",exact:true}).fill(question);
    await page.getByRole("button",{name:"移除图 2",exact:true}).click();
    await expect(page.getByRole("button",{name:"移除图 1",exact:true})).toBeEnabled();
    await other.getByRole("button",{name:"发送消息",exact:true}).click();
    await expect(other.getByText(/图片提问已变化/)).toBeVisible();
    expect(requests).toBe(0);
    await other.close();
    await images.setInputFiles({name:"photo-2.png",mimeType:"image/png",buffer:Buffer.from(pictures[1],"base64")});
    await expect(page.getByRole("button",{name:"移除图 2",exact:true})).toBeEnabled();
  }
  const stale=outcome==="complete"&&!retained?await duplicate():undefined;
  if(stale)await stale.getByRole("textbox",{name:"需求",exact:true}).fill("另一标签页的问题");
  await send.click();
  await expect(page.getByRole("button",{name:"核实原图片提问",exact:true})).toBeEnabled();
  if(stale){
    await stale.getByRole("button",{name:"发送消息",exact:true}).click();
    await expect(stale.getByText(/图片提问已变化/)).toBeVisible();
    expect(requests).toBe(1);
    expect(checks).toBe(0);
    await stale.close();
  }
  if(outcome==="complete"){
    await page.addInitScript(()=>{
      const open=IDBFactory.prototype.open;
      IDBFactory.prototype.open=function(name,version){
        const request=open.call(this,name,version);
        if(name!=="shuomi-chat-images")return request;
        IDBFactory.prototype.open=open;
        Object.defineProperty(request,"onsuccess",{set(handler:(event:Event)=>void){
          request.addEventListener("success",event=>{
            window.addEventListener("release-image-draft",result=>{
              if(result instanceof CustomEvent&&result.detail==="read failure"){
                request.result.close();
                request.onerror?.call(request,new Event("error"));
              }else{
                handler.call(request,event);
              }
            },{once:true});
          },{once:true});
        }});
        return request;
      };
    });
  }
  await page.reload();
  await expect(questionInput).toHaveValue(question);
  if(outcome==="complete"){
    await expect(send).toBeDisabled();
    expect(requests).toBe(1);
    await page.evaluate(()=>window.dispatchEvent(new CustomEvent("release-image-draft",{detail:"read failure"})));
    await expect(page.getByText("无法读取保留的图片，请检查浏览器存储。")).toBeVisible();
    await expect(send).toBeDisabled();
    expect(requests).toBe(1);
    await page.getByRole("button",{name:"重新读取图片",exact:true}).click();
  }
  await expect(page.getByRole("textbox",{name:"需求",exact:true})).toBeDisabled();
  await page.getByRole("button",{name:"核实原图片提问",exact:true}).click();
  const continueOriginal=page.getByRole("button",{name:"继续处理原图片提问",exact:true});
  await expect(continueOriginal).toBeEnabled();
  await expect(page.getByText(/首次调用模型并产生费用/)).toBeVisible();
  expect(checks).toBe(1);
  expect(requests).toBe(1);
  const verify=page.getByRole("button",{name:"核实原图片提问",exact:true});
  if(unavailableCheck){
    for(const count of [2,3]){
      await verify.click();
      await expect(verify).toBeEnabled();
      await expect(continueOriginal).toHaveCount(0);
      expect(checks).toBe(count);
      expect(requests).toBe(1);
    }
    await verify.click();
    await expect(continueOriginal).toBeEnabled();
  }
  const staleCheck=outcome==="rejection"?await duplicate():undefined;
  await continueOriginal.click();
  if(failedReply){
    const input=page.getByRole("textbox",{name:"需求",exact:true});
    await expect(input).toBeEnabled();
    if(outcome==="capacity rejection"){
      await expect(page.getByText(/企业存储空间不足/)).toBeVisible();
      await expect(page.getByRole("button",{name:"移除图 2",exact:true})).toBeEnabled();
    }
    await page.reload();
    await expect(input).toHaveValue(question);
    await expect(input).toBeEnabled();
    await expect(page.getByRole("img",{name:"图 2"})).toBeVisible();
    if(staleCheck){
      await staleCheck.getByRole("button",{name:"核实原图片提问",exact:true}).click();
      await expect(staleCheck.getByText(/图片提问已变化/)).toBeVisible();
      expect(checks).toBe(1);
      expect(requests).toBe(2);
      await staleCheck.close();
    }
    await page.getByRole("button",{name:"发送消息",exact:true}).click();
  }
  await expect(page.getByText("图 1 是红色，图 2 是蓝色。")).toBeVisible();
  await expect(page.getByRole("img",{name:"图 1"})).toBeVisible();
  await expect(page.getByRole("img",{name:"图 2"})).toBeVisible();
  expect(creates).toBe(failedReply?0:1);
  expect(requests).toBe(failedReply?3:2);
  expect(prepares).toBe(0);
});

for (const qwenPilot of [false, true]) {
test(`confirms an example project plan and finds the same project after refresh (${qwenPilot ? "Qwen pilot" : "shared model"})`, async ({ page, context, baseURL }, info) => {
  test.setTimeout(75_000);
  const origin = baseURL!;
  const namespace = createHash("sha256").update(JSON.stringify([origin, "https://chat-compose.invalid", "chat-compose-fixture"])).digest("hex").slice(0, 32);
  const name = `shuomi.${namespace}.session-token`;
  const token = await encode({ secret, salt: name, maxAge: 600, token: { accessToken: "synthetic-chat-compose",
    expiresAt: Math.floor(Date.now() / 1000) + 600, identityVersion: 3, identity: { tenantId: "org", userId: "user", userType: "zitadel", roles: [] } } });
  await context.addCookies([{ name, value: token, url: origin, httpOnly: true, sameSite: "Lax" }]);
  const id = "11111111-1111-4111-8111-111111111111";
  const draftID = "33333333-3333-4333-8333-333333333333";
  const projectID = "22222222-2222-4222-8222-222222222222";
  const stamp = "2026-12-05T00:00:00Z";
  const conversation = {
    ID: id, Scope: { OrganizationID: "org", ActorID: "user" }, Title: "", Favorite: false, Archived: false,
    MetadataRevision: 1, NextSequence: 1, CreatedAt: stamp, UpdatedAt: stamp,
    businessScope: { version: "workbench-scope-v1", kind: "general" },
  };
  const sampleName = qwenPilot ? "合成保温杯英文标题与卖点" : "美国市场杯子选品项目";
  const firstStage = qwenPilot ? "拟写英文标题" : "对比竞品价格";
  const editedSecondStage = qwenPilot ? "拟写并审核英文卖点" : "整理候选";
  const draft = {
    title: sampleName, goal: qwenPilot ? "优化合成保温杯商品内容" : "核对杯子候选",
    kind: qwenPilot ? "PRODUCT_DEVELOPMENT" : "PRODUCT_RESEARCH", dueDate: "",
    plan: {
      version: 1,
      stages: qwenPilot
        ? [{ title: firstStage, description: "根据已有资料拟写英文标题，交由用户采纳" },
           { title: "拟写英文卖点", description: "采用已采纳标题的商品版本" }]
        : [{ title: firstStage, description: "核对容量和币种" }],
      unverified: qwenPilot ? [] : ["品牌知识来源"],
    },
  };
  const chat = "/api/workbench/chat/conversations";
  const planPath = `${chat}/${id}/project-plans`;
  const pilotKey = "qwen-project-plan:44444444-4444-4444-8444-444444444444";
  let generationKey = "";
  let generated = false;
  let hasNewerPlans = false;
  let saves = 0;
  let savedPlan = draft;
  const job = () => ({ id: draftID, requirement: sampleName, state: "COMPLETE", draft });
  const newerPlans = Array.from({ length: 7 }, (_, i) => ({
    id: `22222222-2222-4222-8222-00000000000${i + 1}`, requirement: `后续需求 ${i + 1}`, state: "NOT_SENT",
  }));
  await page.route("**/*", async route => {
    const request = route.request(), url = new URL(request.url()), pathname = url.pathname;
    if (url.origin !== origin) return route.abort();
    if (!pathname.startsWith("/api/")) return route.continue();
    const json = (body: unknown, status = 200) => route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });
    if (pathname === "/api/workbench/context") return json({
      user: { id: "user" }, homeOrganizationId: "org", effectiveOrganizationId: "org", effectiveMemberId: "member",
      selectionRequired: false, aiWorkbenchAvailable: true, projectCenterAvailable: true, aiWorkbenchChatTurnsReady: true,
      aiWorkbenchChatIntentReadiness: "AVAILABLE", aiWorkbenchExecutionKind: "product.content.localize", aiWorkbenchExecutionReadiness: "AVAILABLE",
      aiWorkbenchPlanningReadiness: "AVAILABLE", organizations: [{ id: "org", name: "合成企业", roles: ["listingkit_admin"],
        permissions: ["workbench.chat.use", "workbench.chat.read", "workbench.project.manage", "workbench.project.read"],
        capabilities: { "workbench.source_account.manage": false, "workbench.chat.use": true } }],
    });
    if (pathname === chat + "/scopes") return json({ options: [{ scope: conversation.businessScope, confirmation: "a".repeat(64) }], next: "", incomplete: false });
    if (pathname === chat + "/project-plans") {
      if (qwenPilot && url.searchParams.get("conversationId") === id) {
        return generated ? json({ available: false }) : json({ available: true, pilotKey });
      }
      return json({ available: true });
    }
    if (pathname === chat && request.method() === "POST") return json({ conversation, replay: false });
    if (pathname === `${chat}/${id}`) return json({ conversation, messages: [], proposals: [], before: "" });
    if (pathname === planPath) {
      if (request.method() === "GET") {
        if (!hasNewerPlans) return json({ plans: generated ? [job()] : [], next: "" });
        const after = url.searchParams.get("after");
        const all = [...newerPlans, job()];
        const offset = after ? all.findIndex(item => item.id === after) + 1 : 0;
        const plans = all.slice(offset, offset + 3);
        return json({ plans, next: offset + 3 < all.length ? plans.at(-1)?.id : "" });
      }
      expect(generationKey).toBe("");
      generationKey = request.headers()["idempotency-key"];
      if (qwenPilot) expect(generationKey).toBe(pilotKey);
      expect(request.postDataJSON().requirement).toContain(qwenPilot ? "再用采纳后的商品版本拟写英文卖点" : sampleName);
      generated = true;
      return json({ code: "OUTCOME_UNKNOWN" }, 503);
    }
    if (generationKey && decodeURIComponent(pathname) === `${planPath}/${generationKey}`) return json(job());
    if (pathname === `/api/workbench/projects/from-chat/${id}/${draftID}`) {
      if (request.method() === "POST") {
        saves++;
        savedPlan = request.postDataJSON();
        return json({ code: "OUTCOME_UNKNOWN" }, 503);
      }
      return saves ? json({ id: projectID, revision: 1, replayed: true }) : json({ code: "NOT_FOUND" }, 404);
    }
    if (pathname === "/api/workbench/projects/" + projectID) return json({
      id: projectID, ...savedPlan, archived: false, createdAt: stamp, updatedAt: stamp, revision: 1,
      storeScope: false, references: [], taskTotal: 0, taskCompleted: 0, taskPending: 0, taskSummaryAvailable: true, planSaved: true,
    });
    if (pathname.endsWith("/visit")) return json({ id: projectID, revision: 1, replayed: false });
    if ([chat + "/" + id + "/messages", chat + "/" + id + "/turns"].includes(pathname) && request.method() === "POST")
      throw new Error("project planning must not send ordinary Chat messages");
    return json({ code: "NOT_FOUND" }, 404);
  });
  await page.setViewportSize({ width: 390, height: 844 });
  if (qwenPilot) {
    await page.goto(`/workbench/ai/chat/${id}?projectPlan=1&qwenProjectPlan=1`);
  } else {
    await page.goto("/workbench/ai/chat/new");
    await page.getByRole("button", { name: "发起项目", exact: true }).click();
  }
  await page.getByRole("button", { name: sampleName, exact: qwenPilot }).click();
  await expect(page.getByRole("textbox", { name: "项目需求" })).toHaveValue(qwenPilot ? /英文标题.*英文卖点/ : /筛选候选商品/);
  expect(generated).toBe(false);
  await page.getByRole("button", { name: qwenPilot ? "用千问生成项目计划" : "生成项目计划", exact: true }).click();
  await expect(page).toHaveURL(/projectPlan=1/);
  await expect(page.getByRole("alert").filter({ hasText: "核对这次生成请求" })).toBeVisible();
  await page.goto(`/workbench/ai/chat/${id}`);
  await page.getByRole("button", { name: "核对原生成请求", exact: true }).click();
  await page.getByLabel("项目名称").fill(`已核对的${sampleName}`);
  if (!qwenPilot) await page.getByRole("button", { name: "添加阶段", exact: true }).click();
  await page.reload();
  await page.getByLabel("第 2 阶段").fill(editedSecondStage);
  await page.getByRole("textbox", { name: "工作说明", exact: true }).last().fill(qwenPilot ? "按采纳后的商品版本拟写并审核英文卖点" : "列出待核对的候选");
  await page.getByRole("button", { name: "确认创建项目", exact: true }).click();
  const view = page.getByRole("link", { name: "查看项目", exact: true });
  await expect(view).toBeVisible();
  await view.click();
  const plan = page.getByRole("region", { name: "项目计划", exact: true });
  await expect(plan.getByText(firstStage, { exact: true })).toBeVisible();
  await expect(plan.getByText(editedSecondStage, { exact: true })).toBeVisible();
  await expect(page.getByText("计划已保存", { exact: false }).first()).toBeVisible();
  await expect(page.getByText("尚未关联任务")).toBeVisible();
  expect(saves).toBe(1);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  await page.screenshot({ path: info.outputPath("chat-project-plan-readback.png") });
  hasNewerPlans = true;
  await page.setViewportSize({ width: 1440, height: 1000 });
  await page.goto(`/workbench/ai/chat/${id}`);
  const older = page.getByRole("button", { name: "查看更多历史计划", exact: true });
  await older.click();
  await expect(page.getByRole("option", { name: "后续需求 6" })).toBeAttached();
  await older.click();
  await page.getByLabel("查看计划").selectOption(draftID);
  await expect(page.getByRole("link", { name: "查看项目", exact: true })).toHaveAttribute("href", `/workbench/ai/projects/${projectID}`);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  expect(saves).toBe(1);
});
}
