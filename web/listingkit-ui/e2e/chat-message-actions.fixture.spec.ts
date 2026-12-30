import {createHash} from "node:crypto";
import {encode} from "@auth/core/jwt";
import {expect,test,type BrowserContext,type Locator,type Page} from "@playwright/test";
import {contentProposalFixture} from "../src/test/product-content-review-fixture";

const secret="codex-chat-compose-synthetic-ui-only";
test.skip(process.env.CHAT_MESSAGE_ACTIONS_FIXTURE!=="1"||process.env.AUTH_SECRET!==secret,"isolated keyboard action fixture only");

const id=(n:number)=>`c0000000-0000-4000-8000-${String(n).padStart(12,"0")}`;
const stamp="2026-12-16T00:00:00Z";
const conversationId=id(1), sourceId=id(145), reviewMessage=id(146), unrelated=id(139);
const taskId=id(500),planId=id(501),reviewId=id(502),runId=id(503), itemId=id(504);
const appPath=`/workbench/ai/chat/${conversationId}`, api=`/api/workbench/chat/conversations/${conversationId}`;
const selection={targetLanguage:"en-US",title:true};
const subject={kind:"own_product",id:itemId,catalogVersion:"1",publicationId:"publication"};
const originalText="完全相同的原始标题要求";
const repeatedReply="同样的标题建议正文";
const activityFixture=contentProposalFixture();
const scope={OrganizationID:"org",ActorID:"user"};

async function auth(context:BrowserContext,origin:string){
 const namespace=createHash("sha256").update(JSON.stringify([origin,"https://chat-compose.invalid","chat-compose-fixture"])).digest("hex").slice(0,32);
 const name=`shuomi.${namespace}.session-token`;
 const token=await encode({secret,salt:name,maxAge:600,token:{accessToken:"synthetic-action-user",expiresAt:Math.floor(Date.now()/1000)+600,
  identityVersion:3,identity:{tenantId:"org",userId:"user",userType:"zitadel",roles:[]}}});
 await context.addCookies([{name,value:token,url:origin,httpOnly:true,sameSite:"Lax"}]);
}
async function keyboardReach(page:Page,group:Locator,action:Locator){
 await group.evaluate(el=>{
  el.setAttribute("tabindex","-1");
  (el as HTMLElement).focus();
 });
 await page.keyboard.press("Tab");
 await expect(action).toBeFocused();
 expect(await action.evaluate(el=>el.matches(":focus-visible") && (getComputedStyle(el).outlineStyle!=="none"||getComputedStyle(el).boxShadow!=="none"))).toBe(true);
}

async function mount(page:Page,context:BrowserContext,origin:string,taskAccess:boolean){
 await auth(context,origin);
 const reads:string[]=[], unexpectedWrites:string[]=[];
 let omitSource=false;
 const make=(n:number)=>({ID:id(n+100),ConversationID:conversationId,Sequence:n,
  Author:[38,45].includes(n)?"USER":"ASSISTANT",Content:[38,45].includes(n)?originalText:[39,46].includes(n)?repeatedReply:`历史占位 ${n}`,CreatedAt:stamp});
 const messages=Array.from({length:64},(_,n)=>make(n+1));
 const proposal={id:planId,digest:"a".repeat(64),sourceSequence:45,kind:"product.content.localize",goalSummary:"标题方案",
  taskSelection:{capability:"product.content.localize",subject,parameters:selection},
  confirmedTaskId:taskId,humanReviewRequired:true,detailsAvailable:true,titleProfileReady:true,executionAuthorized:true};
 const task={id:taskId,conversationId,proposalId:planId,kind:"product.content.localize",agentRunId:runId,
  chatOrigin:{messageId:sourceId,before:46},reviewId,reviewState:"pending",title:"商品标题任务",goalSummary:"标题方案已确认",createdAt:stamp,
  projectionAvailable:true,state:"WAITING_CONFIRMATION",canStart:false,canReconcile:false,canResume:false,canReview:false,
  productDetailsAvailable:true,productKey:activityFixture.input.product_key,taskSelection:proposal.taskSelection};
 await page.route("**/*",async route=>{
  const req=route.request(),url=new URL(req.url()),p=url.pathname;
  if(url.origin!==origin)return route.abort();
  if(!p.startsWith("/api/"))return route.continue();
  const reply=(json:unknown,status=200)=>route.fulfill({json,status});
  if(taskAccess&&p==="/api/product/text-proposals/"+reviewId+"/draft"&&req.method()==="POST"&&req.postDataJSON().action==="read")return reply({draft_version:"0"});
  if(req.method()!=="GET"){unexpectedWrites.push(p);return reply({code:"UNEXPECTED_FIXTURE_WRITE"},403);}
  if(p==="/api/workbench/context")return reply({user:{id:"user"},homeOrganizationId:"org",effectiveOrganizationId:"org",effectiveMemberId:"member",
   selectionRequired:false,aiWorkbenchAvailable:true,aiWorkbenchExecutionKind:"product.content.localize",aiWorkbenchPlanningReadiness:"AVAILABLE",
   organizations:[{id:"org",name:"合成企业",roles:["listingkit_admin"],permissions:["workbench.chat.read","workbench.chat.use","workbench.collection.read","listingkit.admin.write",...(taskAccess?["workbench.task.read"]:[])],
    capabilities:{"workbench.source_account.manage":false,"workbench.chat.use":true}}]});
  if(p===api){
   const before=url.searchParams.get("before"),single=before==="46"&&url.searchParams.get("limit")==="1";
   reads.push(single?"origin:46":before==="41"?"earlier:41":"current");
   return reply({conversation:{ID:conversationId,Scope:scope,Title:"合成标题会话",Favorite:false,Archived:false,MetadataRevision:1,NextSequence:65,CreatedAt:stamp,UpdatedAt:stamp,
    businessScope:{version:"workbench-scope-v1",kind:"general"}},messages:single?[messages[44]]:before==="41"?messages.slice(0,40):messages.slice(omitSource?46:40),
    proposals:single||before||omitSource?[]:[proposal],before:before?"":"41",plainReplyAvailable:true,
    contentReviewLinks:single||before||omitSource?[]:[{assistantMessageId:reviewMessage,proposalId:planId,taskId,reviewId}]});
  }
  if(p===`/api/workbench/tasks/${taskId}`){reads.push("task");return taskAccess?reply({task}):reply({code:"FORBIDDEN"},403);}
  if(p===`/api/product/text-proposals/${reviewId}`){reads.push("review:"+reviewId);return taskAccess?reply({
   ...activityFixture,proposal_id:reviewId,owner:"user",state:"pending",
   content:{selection,before:activityFixture.content.before.slice(0,1),after:[{field:"title",value:"合成候选标题"}],decisions:[]},
   execution:{...activityFixture.execution,ContentSelection:selection,runId,scope,
    binding:{...activityFixture.execution.binding,ContextKind:"own_product",ContextID:itemId,CatalogVersion:"1",PublicationID:"publication"}},
  }):reply({error:"permission_denied"},403);}
  if(p.startsWith("/api/product/text-proposals/"))reads.push("other-review:"+p);
  return reply({code:"NOT_FOUND"},404);
 });
 return {reads,unexpectedWrites,excludeOriginalFromNewest:()=>{omitSource=true;}};
}

for(const width of [1440,390])test(`message actions follow exact message ID with keyboard and earlier pages at ${width}px`,async({page,context,baseURL},info)=>{
 const origin=baseURL!,probe=await mount(page,context,origin,true);
 await page.setViewportSize({width,height:860});
 await page.goto(appPath);
 const reviewRow=page.locator(`[data-chat-message-id="${reviewMessage}"]`), sourceRow=page.locator(`[data-chat-message-id="${sourceId}"]`);
 await expect(reviewRow).toBeVisible();
 const load=page.getByRole("button",{name:"加载更早消息"});
 await load.scrollIntoViewIfNeeded();
 await load.click();
 await expect(page.getByText(repeatedReply,{exact:true})).toHaveCount(2);
 await expect(page.locator(`[data-chat-message-id="${unrelated}"]`).getByRole("button",{name:"查看商品建议"})).toHaveCount(0);
 const reviewBar=reviewRow.getByRole("group",{name:"消息审核操作"}),open=reviewBar.getByRole("button",{name:"查看商品建议"});
 await expect(reviewBar).toHaveAttribute("data-chat-action-kind","review");
 await keyboardReach(page,reviewBar,open);
 const offset=()=>reviewRow.evaluate(el=>el.getBoundingClientRect().top-el.closest("[data-chat-timeline]")!.getBoundingClientRect().top);
 const before=await offset();
 await page.keyboard.press("Enter");
 const panel=reviewRow.getByRole("region",{name:"商品建议审核"});
 await expect(panel).toBeFocused();
 await expect(panel.getByText("合成候选标题",{exact:true})).toBeVisible();
 await expect(page.getByRole("region",{name:"商品建议审核"})).toHaveCount(1);
 await page.keyboard.press("Tab");
 await expect(panel.getByRole("button",{name:"收起商品建议"})).toBeFocused();
 await page.keyboard.press("Enter");
 await expect(open).toBeFocused();
 const drift=Math.round((await offset())-before);
 expect(Math.abs(drift)).toBeLessThanOrEqual(2);
 const reviewReads=probe.reads.filter(x=>x.startsWith("review:"));
 expect(new Set(reviewReads)).toEqual(new Set(["review:"+reviewId]));
 expect(probe.reads.some(x=>x.startsWith("other-review:"))).toBe(false);
 const taskBar=sourceRow.getByRole("group",{name:"消息任务操作"}),task=taskBar.getByRole("link",{name:"查看已确认任务"});
 await expect(taskBar).toHaveAttribute("data-chat-action-kind","task");
 await keyboardReach(page,taskBar,task);
 await page.keyboard.press("Enter");
 await expect(page).toHaveURL(origin+`/workbench/ai/tasks/${taskId}`);
 const back=page.getByRole("link",{name:"查看原消息",exact:true});
 await expect(back).toHaveAttribute("href",appPath+`?sourceMessage=${sourceId}&beforeSource=46`);
 if(width===390)probe.excludeOriginalFromNewest();
 await back.focus(); await page.keyboard.press("Enter");
 const original=page.getByRole("region",{name:"任务原消息"});
 await expect(original.getByText(originalText,{exact:true})).toBeVisible();
 if(width===390){
  await expect(sourceRow).toHaveCount(0);
  await expect(original.getByRole("heading",{name:"任务原消息",exact:true})).toBeFocused();
 }else{
  await expect(task).toBeFocused();
 }
 expect(probe.reads.filter(x=>x==="origin:46").length).toBeGreaterThanOrEqual(1);
 expect(probe.unexpectedWrites).toEqual([]);
 await info.attach("action-focus",{contentType:"application/json",body:JSON.stringify({
  variant:info.project.name,width,duplicateReplyCount:2,drift,focusReturnedTo:width===390?"verified-origin-card":"original-task-link",
  taskReads:probe.reads.filter(x=>x==="task").length,reviewReads:reviewReads.length,unexpectedWrites:probe.unexpectedWrites.length
 })});
});

test("hidden actions when task permission is missing do not even read task or review",async({page,context,baseURL})=>{
 const origin=baseURL!,probe=await mount(page,context,origin,false);
 await page.goto(appPath);
 await expect(page.locator(`[data-chat-message-id="${reviewMessage}"]`)).toBeVisible();
 await expect(page.getByRole("button",{name:"查看商品建议"})).toHaveCount(0);
 await expect(page.getByRole("link",{name:"查看已确认任务"})).toHaveCount(0);
 await expect(page.getByRole("group",{name:/消息任务操作|消息审核操作/})).toHaveCount(0);
 expect(probe.reads.filter(x=>x.includes("review:")||x==="task")).toEqual([]);
 expect(probe.unexpectedWrites).toEqual([]);
});
