// jsdom does not implement the browser modal dialog API.
Object.defineProperty(HTMLDialogElement.prototype, "showModal", {configurable:true, value:function(this:HTMLDialogElement){this.open=true;}});
Object.defineProperty(HTMLDialogElement.prototype, "close", {configurable:true, value:function(this:HTMLDialogElement){this.open=false;}});
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { ProjectError } from "@/lib/api/project-center";
import { AIWorkbenchError } from "@/lib/api/ai-workbench";
import { ChatPage } from "./chat-page";
import { GoalUsage } from "./chat-commerce-goal";
import { chatStoreChoiceKey } from "./chat-store-picker";
import { titleProposalFixture } from "@/test/product-title-review-fixture";
import { contentProposalFixture } from "@/test/product-content-review-fixture";
import ChatLanding from "@/app/workbench/ai/chat/page";
import { stageProjectPlanGeneration } from "./chat-project-planning";

const fixture = vi.hoisted(() => ({
  request: vi.fn(), skillRequest:vi.fn(), projectRequest: vi.fn(), templates:vi.fn(), knowledge:vi.fn(), connection:vi.fn(), push: vi.fn(), search: new URLSearchParams(),
  context: { user: { id: "user-a" }, effectiveMemberId:"member-a", effectiveOrganization: { id: "org-a", capabilities: { "workbench.chat.use": true } }, roles: ["listingkit_operator"], permissions: ["product_sourcing.write","local_agent.write","listingkit.image_agent.read","listingkit.image_agent.write","workbench.agent.read","workbench.agent.use","workbench.chat.read","workbench.chat.use","workbench.task.read","workbench.knowledge.read","workbench.store.read","workbench.store.create","workbench.store.update","workbench.store.lifecycle","workbench.source_account.read","workbench.source_account.manage","workbench.organization_member.read","workbench.commercial.read"],
    projectCenterAvailable:false, marketResearchAvailable:false, aiWorkbenchChatTurnsReady:false, aiWorkbenchChatIntentReadiness:"UNAVAILABLE", aiWorkbenchStoreChoiceSelected:false, aiWorkbenchExecutionKind:undefined as "product.title.optimize"|"product.content.localize"|undefined,aiWorkbenchExecutionReadiness:"AVAILABLE",aiWorkbenchAvailable: true, imageDeliveryTasksAvailable:false, aiWorkbenchGeneralComposeAvailable:false, aiWorkbenchCommerceRouteState:undefined as "SELECTED"|"UNSELECTED"|"UNAVAILABLE"|undefined, aiWorkbenchPlanningReadiness: "AVAILABLE", aiWorkbenchStoreRouteReadiness:"AVAILABLE", aiWorkbenchTitleReadiness: "AVAILABLE", isLoading: false, isSwitching: false, selectionRequired: false, error: null, blockingError: null },
}));
vi.mock("@/lib/api/ai-workbench", async original => ({ ...await original<typeof import("@/lib/api/ai-workbench")>(), requestAIWorkbench: fixture.request }));
vi.mock("@/lib/api/skill", async original=>({...await original<object>(),skillRequest:fixture.skillRequest}));
vi.mock("@/lib/api/project-center", async original => ({ ...await original<typeof import("@/lib/api/project-center")>(), projectRequest: fixture.projectRequest }));
vi.mock("@/lib/api/agent-configuration",async original=>({...await original<object>(),configurationRequest:fixture.templates}));
vi.mock("@/lib/api/knowledge",async original=>({...await original<object>(),knowledgeRequest:fixture.knowledge}));
vi.mock("@/lib/api/account",async original=>({...await original<object>(),getAccountProfile:vi.fn().mockResolvedValue({displayName:null})}));
vi.mock("@/lib/api/store-connection",async original=>({...await original<object>(),getStoreConnection:fixture.connection}));
vi.mock("@/components/providers/workbench-context-provider", () => ({ useWorkbenchContext: () => fixture.context }));
vi.mock("../pod/collection-picker",()=>({CollectionPicker:({onSelect,disabled,isEligible}:{onSelect:(item:unknown)=>void;disabled:boolean;isEligible?:(item:{source:{kind:string;operationId?:string}})=>boolean})=>{const own={id:operationId,title:"Imported own product",source:{kind:"own",productKey:"product",version:"1",publicationId:operationId}},acquired={id:operationId,title:"采集商品",source:{kind:"acquisition",operationId,productKey:"product"}};return <>{(!isEligible||isEligible(own))&&<button disabled={disabled} onClick={()=>onSelect(own)}>选择我的商品</button>}{(!isEligible||isEligible(acquired))&&<button disabled={disabled} onClick={()=>onSelect(acquired)}>选择采集商品</button>}</>}}));
vi.mock("./chat-listing-panel", () => ({ ChatListingPanel: () => <h2>商品刊登</h2> }));
vi.mock("next/navigation", () => ({ useRouter: () => ({ push: fixture.push }), useSearchParams: () => fixture.search, usePathname: () => "/workbench/ai/chat/new" }));

const conversationId = "550e8400-e29b-41d4-a716-446655440000";
const scopeConfirmation = "a".repeat(64);
const scopeOptions = {options:[{scope:{version:"workbench-scope-v1",kind:"general"},confirmation:scopeConfirmation}],next:"",incomplete:false};
async function selectGeneralScope() {
  await waitFor(() => expect((screen.getByLabelText("工作范围") as HTMLSelectElement).options.length).toBe(2));
  fireEvent.change(screen.getByLabelText("工作范围"), {target:{value:scopeConfirmation}});
}
const operationId = "11111111-1111-4111-8111-111111111111";
const conversation = { ID: conversationId, Scope: { OrganizationID: "org-a", ActorID: "user-a" }, Title: "", Favorite: false,
  Archived: false, MetadataRevision: 1, NextSequence: 1, CreatedAt: "2026-10-03T00:00:00Z", UpdatedAt: "2026-10-03T00:00:00Z" };
let client: QueryClient;
function tree() { return <QueryClientProvider client={client}><ChatPage mode="detail" conversationId={conversationId} /></QueryClientProvider>; }

const oldListingScenarios = ["ready", "already bound", "accepted only", "other actor", "no manage", "no read", "other item", "other origin", "other task", "other plan", "duplicated origin"];
it.each([
  ...oldListingScenarios.map(scenario=>({field:"title",scenario})),
  ...[...oldListingScenarios,"wrong review","wrong publication","wrong version","missing adoption","historical binding","just applied"].map(scenario=>({field:"description",scenario})),
])(
  "continues listing from the applied $field only for its authorized source ($scenario)", async ({field,scenario}) => {
    const scope = {userId:"user-a",organizationId:"org-a"};
    const taskId = "22222222-2222-4222-8222-222222222222";
    const messageId = "33333333-3333-4333-8333-333333333333";
    const replyId = "44444444-4444-4444-8444-444444444444";
    const itemId = "55555555-5555-4555-8555-555555555555";
    const original = contentProposalFixture(), reviewId = original.proposal_id;
    const description = field==="description";
    const selection = description?{targetLanguage:"en-US",description:true}:{targetLanguage:"en-US",title:true};
    const accepted = scenario === "accepted only", bound = scenario === "already bound" || scenario==="historical binding", justApplied=scenario==="just applied";
    let applied=!justApplied;
    const review = {...original, owner:scope.userId, state:accepted ? "accepted" : "applied", revision:accepted ? "2" : "3",
      content:{selection,before:original.content.before.slice(description?1:0,description?2:1),after:original.content.after.slice(description?1:0,description?2:1),decisions:[]},
      execution:{...original.execution, ContentSelection:selection, scope:{OrganizationID:scope.organizationId,ActorID:scope.userId},
        binding:{...original.execution.binding,ContextKind:"own_product",ContextID:itemId}},
      ...(!accepted && {apply_receipt:{proposal_id:reviewId,revision:"3",product_version:"3",publication_id:"saved",actor:scenario==="other actor"?"user-b":scope.userId,at:conversation.CreatedAt}})};
    const choice={itemId:scenario==="other item"?taskId:itemId, taskId:scenario==="other task"?itemId:taskId,
      proposalId:scenario==="other plan"?taskId:operationId};
    const source=()=>({ID:messageId,ConversationID:conversationId,Author:"USER",Sequence:1,Content:"我的商品",CreatedAt:conversation.CreatedAt,
      listingBound:bound,
      ...(description ? (applied && scenario!=="missing adoption" && scenario!=="historical binding" ? {listingAdopted:{...choice,field:"description",
        reviewId:scenario==="wrong review"?itemId:reviewId,productVersion:scenario==="wrong version"?"2":"3",
        publicationId:scenario==="wrong publication"?"other":"saved"}} : {}) : {listingTitle:choice})});
    if (scenario !== "no read") fixture.context.permissions.push("workbench.supply.read");
    if (!bound && scenario !== "no manage") fixture.context.permissions.push("workbench.supply.manage");
    if(justApplied)fixture.context.permissions.push("listingkit.admin.write");
    fixture.request.mockImplementation(async ({route}) => {
      if (route === "task-read") return {task:{id:taskId,proposalId:operationId,conversationId,reviewId,projectionAvailable:true,
        kind:"product.content.localize",agentRunId:review.execution.runId,productDetailsAvailable:true,productKey:review.input.product_key,
        taskSelection:{capability:"product.content.localize",parameters:selection,subject:{kind:"own_product",id:itemId,catalogVersion:"1",publicationId:"publication"}},chatOrigin:{messageId:scenario==="other origin"?replyId:messageId,before:2}}};
      return {conversation:{...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}},before:"",proposals:[],
        messageListingAvailable:true, messages:[source(),{ID:replyId,ConversationID:conversationId,Sequence:2,Author:"ASSISTANT",Content:"建议",CreatedAt:conversation.CreatedAt},
          ...(scenario==="duplicated origin"?[{...source(),ID:itemId,Sequence:3}]:[])],
        contentReviewLinks:[{assistantMessageId:replyId,proposalId:operationId,taskId,reviewId}]};
    });
    vi.stubGlobal("fetch", vi.fn(async (url:string,init?:RequestInit) => {
      if(!url.startsWith("/api/product/text-proposals/"))return Response.json({});
      if(justApplied && init?.method==="POST"){applied=true;return Response.json(review);}
      return Response.json(applied?review:{...review,state:"accepted",revision:"2",apply_receipt:undefined});
    }));
    try {
      render(<QueryClientProvider client={client}><ChatPage mode="detail" conversationId={conversationId} productReviewAvailable /></QueryClientProvider>);
      fireEvent.click(await screen.findByRole("button",{name:"查看商品建议"}));
      const card = within(await screen.findByRole("region",{name:"商品建议审核"}));
      await card.findByText(description?"Suggested description":"Suggested title");
      if(justApplied){
        expect(card.queryByRole("button",{name:"继续核对刊登"})).toBeNull();
        fireEvent.click(await card.findByRole("button",{name:"应用到标准商品"}));
        fireEvent.click(await screen.findByRole("button",{name:"确认应用"}));
      }
      if (scenario === "ready" || bound && scenario!=="historical binding" || justApplied) {
        expect(await card.findByRole("button",{name:bound?"查看原消息的刊登":"继续核对刊登"})).toBeVisible();
      } else {
        expect(card.queryByRole("button",{name:/刊登/})).not.toBeInTheDocument();
      }
      if(scenario==="historical binding")expect(screen.getByRole("button",{name:"查看刊登"})).toBeVisible();
      if(!description||"listingAdopted" in source())expect(screen.queryByRole("button",{name:"消息操作"})).toBeNull();
      expect(fixture.request.mock.calls.some(([call])=>call.method==="POST")).toBe(false);
    } finally { vi.unstubAllGlobals(); }
  }
);

it.each([
  {result:"linked"},
  {result:"different proposal"},
  {result:"unsaved review after conversation read failure"},
  {result:"revoked conversation after editing"},
  {result:"session expired", status:401, code:"AUTHENTICATION_REQUIRED", notice:"登录状态已失效"},
  {result:"access revoked", status:403, code:"ORGANIZATION_ACCESS_REVOKED", notice:"当前企业访问已撤销"},
  {result:"organization changed", status:409, code:"ORGANIZATION_CONTEXT_CHANGED", notice:"企业上下文已变化"},
  {result:"unknown response", status:502, code:"RESULT_UNVERIFIED", notice:"结果待核实"},
  {result:"original moved off page", status:502, code:"RESULT_UNVERIFIED", notice:"结果待核实"},
  {result:"frozen scope temporarily unavailable", status:502, code:"RESULT_UNVERIFIED", notice:"结果待核实", unavailable:"scopeUnavailable"},
  {result:"history temporarily unavailable", status:502, code:"RESULT_UNVERIFIED", notice:"结果待核实", unavailable:"historyUnavailable"},
  {result:"conversation refresh lost", status:502, code:"RESULT_UNVERIFIED", notice:"结果待核实", chatBlocked:"error"},
  {result:"conversation scope hidden", status:502, code:"RESULT_UNVERIFIED", notice:"结果待核实", chatBlocked:"scope"},
])("reads the original Review by task identity, without guessing from matching reply text ($result)", async ({result,status,code,notice,unavailable,chatBlocked}) => {
  const taskId = "22222222-2222-4222-8222-222222222222";
  const reviewId = "12345678-1234-4234-8234-123456789abc";
  const reply = {ConversationID:conversationId, Author:"ASSISTANT", Content:"同一段回复", CreatedAt:conversation.CreatedAt};
  const messages = [
    {...reply, ID:"33333333-3333-4333-8333-333333333333", Sequence:1, Author:"USER", Content:"核对原标题"},
    {...reply, ID:"44444444-4444-4444-8444-444444444444", Sequence:2},
    {...reply, ID:"55555555-5555-4555-8555-555555555555", Sequence:3},
  ];
  const product = { ...conversation, businessScope:{version:"workbench-scope-v1", kind:"general"} };
  let anotherTabSentMessage = false;
  const originalOutsidePage = result === "original moved off page" || Boolean(unavailable || chatBlocked);
  const useAssistantAnchor = Boolean(unavailable || chatBlocked);
  let taskUnavailable = false;
  let conversationUnavailable = false;
  const newMessages = Array.from({length:originalOutsidePage ? 50 : 1}, (_, index) => ({
    ...messages[0], ID:`66666666-6666-4666-8666-${String(index).padStart(12,"0")}`,
    Sequence:index+4, Content:index === 0 ? "另一标签页的新消息" : "更多消息",
  }));
  fixture.request.mockImplementation(async ({route}) => {
    if (route === "task-read") return {task:taskUnavailable && unavailable ? {id:taskId, [unavailable]:true} : {
      id:taskId, proposalId:result === "different proposal" ? reviewId : operationId, conversationId, kind:"product.title.optimize", reviewId,
      projectionAvailable:true, chatOrigin:{messageId:messages[0].ID, before:2},
    }};
    if (conversationUnavailable && result === "revoked conversation after editing") throw new AIWorkbenchError("ORGANIZATION_ACCESS_REVOKED");
    if (conversationUnavailable && (chatBlocked === "error" || result === "unsaved review after conversation read failure")) throw new Error("conversation read unavailable");
    if (conversationUnavailable && chatBlocked === "scope") {
      return {conversation, messages:[], proposals:[], before:"", scopeUnavailable:true};
    }
    return {conversation:product, messages:anotherTabSentMessage ? (originalOutsidePage ? newMessages : [...messages,...newMessages]) : messages,
      proposals:[{id:operationId, digest:"a".repeat(64), kind:"product.title.optimize", sourceSequence:1,
        confirmedTaskId:taskId, goalSummary:"原标题方案", humanReviewRequired:true, detailsAvailable:true, titleProfileReady:true, executionAuthorized:true}], before:"",
      contentReviewLinks:useAssistantAnchor && !anotherTabSentMessage ? [{
        assistantMessageId:messages[1].ID, proposalId:operationId,taskId,reviewId,
      }] : undefined};
  });
  const writes: (string | null)[] = [];
  const receipts: (string | null)[] = [];
  const fetchReview = vi.fn(async (url: string, init?: RequestInit) => {
    if (url.endsWith("/decisions/receipt")) {
      receipts.push(new Headers(init?.headers).get("Idempotency-Key"));
      return Response.json({proposal_id:reviewId,found:true});
    }
    if (url.endsWith("/decisions") && status) {
      writes.push(new Headers(init?.headers).get("Idempotency-Key"));
      return Response.json({code, message:"Review response", requestId:"", fieldErrors:[], outcome:status === 502 ? "unknown" : "not_sent"},{status});
    }
    if (receipts.length && url.endsWith(reviewId)) return Response.json({...titleProposalFixture(), state:"accepted", revision:"2"});
    return Response.json(url.startsWith("/api/product/text-proposals/") ? titleProposalFixture() : {});
  });
  const revoked = result === "revoked conversation after editing";
  const editing = revoked || result === "unsaved review after conversation read failure";
  if (notice || editing) fixture.context.permissions.push("listingkit.admin.write");
  const member=fixture.context.effectiveMemberId;
  vi.stubGlobal("fetch", fetchReview);
  try {
    const conversationPage=()=><QueryClientProvider client={client}><ChatPage mode="detail" conversationId={conversationId} productReviewAvailable /></QueryClientProvider>;
    const view=render(conversationPage());
    const request = (await screen.findByText("核对原标题")).parentElement!;
    expect(within(request).getByRole("link", {name:"查看已确认任务"})).toHaveAttribute("href", `/workbench/ai/tasks/${taskId}`);
    const source = useAssistantAnchor ? screen.getAllByText("同一段回复")[0].parentElement!.parentElement! : request;
    fireEvent.click(within(source).getByRole("button", {name:"查看商品建议"}));
    if (result !== "different proposal") {
      expect(await within(source).findByText("Suggested title")).toBeVisible();
      expect(fetchReview).toHaveBeenCalledWith(`/api/product/text-proposals/${reviewId}`, expect.objectContaining({method:"GET"}));
      for (const message of screen.getAllByText("同一段回复")) {
        const reply = message.parentElement!.parentElement!;
        if (reply !== source) expect(within(reply).queryByText("Suggested title")).not.toBeInTheDocument();
      }
      if (editing) {
        fireEvent.click(within(source).getByRole("button",{name:"编辑标题"}));
        fireEvent.change(within(source).getByRole("textbox"),{target:{value:"还没有提交的标题"}});
        conversationUnavailable = true;
        await act(async () => window.dispatchEvent(new Event("focus")));
        await screen.findByText("会话不可用");
        expect(screen.queryByDisplayValue("还没有提交的标题")).toBeNull();
        expect(screen.queryByText("Suggested title")).toBeNull();
        conversationUnavailable = false;
        fireEvent.click(screen.getByRole("button",{name:"重试"}));
        await waitFor(()=>expect(screen.getByRole("button",{name:"查看商品建议"})).toBeEnabled());
        fireEvent.click(screen.getByRole("button",{name:"查看商品建议"}));
        if (revoked) {
          await screen.findByRole("button",{name:"编辑标题"});
          expect(screen.queryByDisplayValue("还没有提交的标题")).toBeNull();
          return;
        }
        expect(await screen.findByDisplayValue("还没有提交的标题")).toBeVisible();
        expect(writes).toHaveLength(0);
        expect(fixture.request.mock.calls.filter(([request])=>request.route==="task-read")).toHaveLength(2);
        for(const next of ["other-member",member]){
          fixture.context.effectiveMemberId=next;
          view.rerender(conversationPage());
          await waitFor(()=>expect(screen.getByRole("button",{name:"查看商品建议"})).toBeEnabled());
          fireEvent.click(screen.getByRole("button",{name:"查看商品建议"}));
          if (next === member) {
            expect(await screen.findByDisplayValue("还没有提交的标题")).toBeVisible();
            fireEvent.click(screen.getByRole("button",{name:"取消编辑"}));
          } else {
            await screen.findByRole("button",{name:"编辑标题"});
            expect(screen.queryByDisplayValue("还没有提交的标题")).toBeNull();
          }
        }
      }
      if (notice) {
        fireEvent.click(within(source).getByRole("button",{name:"接受提案"}));
        expect(await within(source).findByText(notice)).toBeVisible();
        expect(within(source).queryByRole("button",{name:"接受提案"})).not.toBeInTheDocument();
        expect(writes).toHaveLength(1);
        if (status === 502) {
          anotherTabSentMessage = true;
          taskUnavailable = Boolean(unavailable);
          conversationUnavailable = Boolean(chatBlocked);
          await act(async () => window.dispatchEvent(new Event("focus")));
          if (chatBlocked) {
            expect(await screen.findByText(chatBlocked === "scope" ? "工作范围暂不可读" : "会话不可用")).toBeVisible();
            expect(screen.queryByText("核对原标题")).not.toBeInTheDocument();
            expect(screen.queryByText("Suggested title")).not.toBeInTheDocument();
            expect(within(source).getByRole("button",{name:"核实本次操作"})).toBeDisabled();
            expect(writes).toHaveLength(1);
            conversationUnavailable = false;
            fireEvent.click(screen.getByRole("button",{name:chatBlocked === "scope" ? "重新读取" : "重试"}));
          }
          expect(await screen.findByText("另一标签页的新消息")).toBeVisible();
          expect(screen.getByRole("button",{name:/^刷新$/})).toBeDisabled();
          if (originalOutsidePage) {
            expect(within(source).getByText("原消息已移出当前页，可在这里核实原审核。")).toBeVisible();
            expect(screen.queryByText("核对原标题")).not.toBeInTheDocument();
            expect(screen.queryByText("Suggested title")).not.toBeInTheDocument();
            await waitFor(()=>expect(fixture.request.mock.calls.filter(([request])=>request.route==="task-read")).toHaveLength(2));
          }
          const recover = await within(source).findByRole("button",{name:"核实本次操作"});
          if (unavailable) {
            const retry = await within(source).findByRole("button",{name:"重新读取原任务"});
            expect(recover).toBeDisabled();
            expect(fetchReview.mock.calls.filter(([url])=>url.endsWith("/decisions"))).toHaveLength(1);
            taskUnavailable = false;
            fireEvent.click(retry);
          }
          await waitFor(()=>expect(recover).toBeEnabled());
          fireEvent.click(recover);
          await waitFor(()=>expect(receipts).toEqual([writes[0]]));
          await waitFor(()=>expect(screen.getByRole("button",{name:/^刷新$/})).toBeEnabled());
          expect(writes).toEqual([expect.any(String)]);
        } else {
          expect(within(source).queryByText("Suggested title")).not.toBeInTheDocument();
        }
      }
    } else {
      expect(await within(source).findByText("当前无法在会话中查看商品建议，请打开原任务。")).toBeVisible();
      expect(fetchReview.mock.calls.some(([url]) => url.startsWith("/api/product/text-proposals/"))).toBe(false);
    }
  } finally {
    fixture.context.effectiveMemberId=member;
    if (notice || editing) fixture.context.permissions.pop();
    vi.unstubAllGlobals();
  }
});

it.each(["exact", "other ID", "other conversation", "wrong sequence", "hidden scope"] as const)(
  "opens an older original message only when its authorized identity matches: %s", async (scenario) => {
    const messageId = "22222222-2222-4222-8222-222222222222";
    fixture.search = new URLSearchParams({sourceMessage:messageId,beforeSource:"8"});
    const message = {ID:messageId,ConversationID:conversationId,Sequence:7,Author:"USER",
      Content:"Repeated user instruction",CreatedAt:conversation.CreatedAt};
    fixture.request.mockImplementation(async ({path}:{path:string}) => {
      if (path.endsWith("?limit=1&before=8")) {
        return {conversation,messages:[{...message,
          ID:scenario==="other ID"?operationId:messageId,
          ConversationID:scenario==="other conversation"?operationId:conversationId,
          Sequence:scenario==="wrong sequence"?6:7}],proposals:[],before:"",scopeUnavailable:scenario==="hidden scope"};
      }
      return {conversation,messages:[{...message,ID:operationId,Sequence:70}],proposals:[],before:"70"};
    });
    render(tree());
    const origin = within(await screen.findByRole("region",{name:"任务原消息"}));
    if (scenario==="exact") {
      expect(await origin.findByText("Repeated user instruction")).toBeVisible();
      expect(origin.getByRole("heading")).toHaveFocus();
    } else {
      expect(await origin.findByText(/无法定位原消息/)).toBeVisible();
      expect(origin.queryByText("Repeated user instruction")).toBeNull();
    }
    expect(within(screen.getByLabelText("会话消息")).getByText("Repeated user instruction")).toBeVisible();
    expect(fixture.request.mock.calls.filter(([r])=>r.path.endsWith("?limit=1&before=8"))).toHaveLength(1);
    expect(fixture.request.mock.calls.every(([r])=>r.method==="GET")).toBe(true);
  }
);

it.each(["collapsed summary", "expanded summary", "visible link"] as const)(
  "restores original task focus with a legitimate %s", async (scenario) => {
    const messageId="22222222-2222-4222-8222-222222222222",replyId="33333333-3333-4333-8333-333333333333";
    const taskId="44444444-4444-4444-8444-444444444444",reviewId="55555555-5555-4555-8555-555555555555";
    const parameters={targetLanguage:"en-US",title:true};
    const active={...conversation,NextSequence:9,businessScope:{version:"workbench-scope-v1",kind:"general"}};
    const userMessage={ID:messageId,ConversationID:conversationId,Sequence:7,Author:"USER",Content:"原始标题需求",CreatedAt:conversation.CreatedAt};
    const verified=Promise.withResolvers<{conversation:typeof active;messages:typeof userMessage[]}>();
    fixture.search=new URLSearchParams({sourceMessage:messageId,beforeSource:"8"});
    fixture.request.mockImplementation(async({path}:{path:string})=>{
      if(path.endsWith("?limit=1&before=8"))return verified.promise;
      return {conversation:active,messages:[userMessage,{...userMessage,ID:replyId,Sequence:8,Author:"ASSISTANT",Content:"标题建议"}],before:"",
        proposals:[{id:operationId,digest:"a".repeat(64),sourceSequence:7,kind:"product.content.localize",goalSummary:"优化标题",
          taskSelection:{capability:"product.content.localize",subject:{kind:"own_product",id:taskId,catalogVersion:"1",publicationId:"publication"},parameters},
          confirmedTaskId:taskId,humanReviewRequired:true,detailsAvailable:true,titleProfileReady:true,executionAuthorized:true}],
        contentReviewLinks:[{assistantMessageId:replyId,proposalId:operationId,taskId,reviewId,
          ...scenario==="visible link"?{}:{summary:{state:"WAITING_CONFIRMATION",reviewState:"pending",parameters}}}]};
    });
    render(<QueryClientProvider client={client}><ChatPage mode="detail" conversationId={conversationId} productReviewAvailable/></QueryClientProvider>);
    const row=await screen.findByText("原始标题需求",{exact:true});
    const link=row.closest("[data-chat-message-id]")?.querySelector<HTMLAnchorElement>('[data-chat-action-kind="task"] a[href]');
    expect(link).toHaveAttribute("href","/workbench/ai/tasks/"+taskId);
    const details=link!.closest("details");
    if(scenario==="visible link")expect(details).toBeNull();
    else expect(details).not.toHaveAttribute("open");
    if(scenario==="expanded summary")details!.open=true;
    // jsdom does not block focus on links hidden in a closed details. Model
    // that native no-op on the real classified task link only.
    const simulatedFocus=scenario==="collapsed summary"?vi.spyOn(link!,"focus").mockImplementation(()=>{}):undefined;
    try {
      await act(async()=>verified.resolve({conversation:active,messages:[userMessage]}));
      const origin=within(screen.getByRole("region",{name:"任务原消息"}));
      expect(await origin.findByText("原始标题需求",{exact:true})).toBeVisible();
      expect(scenario==="collapsed summary"?origin.getByRole("heading"):link).toHaveFocus();
      if(scenario==="collapsed summary")expect(details).not.toHaveAttribute("open");
    }finally{simulatedFocus?.mockRestore();}
  }
);

it("does not request original history for duplicate deep-link parameters", async () => {
  const messageId = "22222222-2222-4222-8222-222222222222";
  fixture.search = new URLSearchParams({sourceMessage:messageId,beforeSource:"8"});
  fixture.search.append("sourceMessage",operationId);
  fixture.request.mockResolvedValue({conversation,messages:[],proposals:[],before:""});
  render(tree());
  expect(await within(await screen.findByRole("region",{name:"任务原消息"})).findByText(/无法定位原消息/)).toBeVisible();
  expect(fixture.request.mock.calls.some(([r])=>r.path.includes("limit=1&"))).toBe(false);
});

it.each(["ORGANIZATION_ACCESS_REVOKED","DEPENDENCY_UNAVAILABLE"] as const)(
  "hides the commerce goal on a failed authority reread without rerunning the original message (%s)", async code => {
    const text="资料出处：**保留原名** <native> [样本](https://example.invalid) 测试",ref={ID:operationId,ConversationID:conversationId,Sequence:2,Author:"ASSISTANT",Content:"此回复引用了经营资料。",kind:"COMMERCE_GOAL_REF",CreatedAt:conversation.CreatedAt};
    let mode:"authorized"|"error"|"withheld"="authorized";
    fixture.request.mockImplementation(async ({route})=>{
      if(route!=="conversation-read")throw Error("unexpected route "+route);
      if(mode==="error")throw new AIWorkbenchError(code);
      return {conversation:{...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}},messages:[
        mode==="withheld"?ref:{...ref,commerceGoal:{text}}
      ],proposals:[],before:""};
    });
    render(tree());const paragraph=await screen.findByText(text);expect(paragraph).toBeVisible();expect(paragraph.textContent).toBe(text);expect(within(paragraph).queryByRole("link")).toBeNull();
    mode="error";act(()=>{window.dispatchEvent(new Event("blur"));window.dispatchEvent(new Event("focus"))});
    expect(await screen.findByText("会话不可用")).toBeVisible();expect(screen.queryByText(text)).not.toBeInTheDocument();
    mode="withheld";fireEvent.click(screen.getByRole("button",{name:"重试"}));expect(await screen.findByText("当前无法查看这条回复引用的资料。")).toBeVisible();
    expect(screen.queryByText(text)).not.toBeInTheDocument();expect(fixture.request.mock.calls.some(([req])=>req.method==="POST")).toBe(false);
  });
it("formats ordinary assistant replies without making user text or remote resources interactive", async () => {
  const reply = [
    "## Result", "", "- Plain **summary**", "", "| Item | Status |", "| --- | --- |", "| Title | Ready |",
    "", "```text", "one line", "another line", "```", "",
    "[Unsafe link](javascript:alert%281%29) [External link](https://example.com)",
    "![Remote image](https://example.com/image.png)",
    '<img src="https://example.com/raw.png">', "",
    "- [x] Complete",
  ].join("\n");
  fixture.request.mockResolvedValue({conversation, messages: [
    {ID: "request", ConversationID: conversationId, Sequence: 1, Author: "USER", Content: "## Literal user heading", CreatedAt: conversation.CreatedAt},
    {ID: "reply", ConversationID: conversationId, Sequence: 2, Author: "ASSISTANT", Content: reply, CreatedAt: conversation.CreatedAt},
  ], proposals: [], before: ""});
  render(tree());

  const history = within(await screen.findByLabelText("会话消息"));
  expect(history.getByRole("heading", {name: "Result"})).toBeInTheDocument();
  expect(history.getByRole("cell", {name: "Ready"})).toBeInTheDocument();
  expect(history.getByText(/one line\s+another line/).tagName).toBe("CODE");
  expect(history.getByText("summary").tagName).toBe("STRONG");
  expect(history.getByText("## Literal user heading")).toBeInTheDocument();
  expect(history.queryByRole("heading", {name: "Literal user heading"})).toBeNull();
  expect(history.queryByRole("link")).toBeNull();
  expect(history.queryByRole("img")).toBeNull();
  expect(history.queryByRole("checkbox")).toBeNull();
});

it.each([false, true])("only places the existing confirmed task beside an unambiguous source message (ambiguous=%s)", async (ambiguous) => {
  const taskId = "22222222-2222-4222-8222-222222222222";
  const proposal = {id: operationId, digest: "a".repeat(64), sourceSequence: 1,
    goalSummary: "Prepare an English title", confirmedTaskId: taskId, detailsAvailable: true,
    titleProfileReady: true, executionAuthorized: true, humanReviewRequired: true};
  fixture.request.mockResolvedValue({conversation, messages: [
    {ID: "request", ConversationID: conversationId, Sequence: 1, Author: "USER", Content: "Original title request", CreatedAt: conversation.CreatedAt},
    {ID: "reply", ConversationID: conversationId, Sequence: 2, Author: "ASSISTANT", Content: "Title response", CreatedAt: conversation.CreatedAt},
  ], proposals: ambiguous ? [proposal, {...proposal, id: taskId}] : [proposal], before: ""});
  render(tree());

  const link = await screen.findByRole("link", {name: "查看已确认任务"});
  const source = screen.getByText("Original title request").parentElement!;
  expect(source.contains(link)).toBe(!ambiguous);
  expect(link).toHaveAttribute("href", "/workbench/ai/tasks/" + taskId);
  expect(screen.getAllByRole("link", {name: "查看已确认任务"})).toHaveLength(1);
});

it("shows the saved fact shortfall on the normal saved-product request and retains the message", async () => {
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  const subject = {kind: "own_product", id: operationId, catalogVersion: "8", publicationId: "effective-publication"};
  const scoped = {...conversation, businessScope: {version: "workbench-scope-v1", kind: "general"}};
  fixture.request.mockImplementation(async ({route}) => {
    if (route === "conversation-read") return {conversation: scoped, messages: [], proposals: [], before: "", directProductContentPurposes: ["product.content.selling_points"]};
    if (route === "subject-read") return {subject, productKey: "product"};
    if (route === "message") throw new AIWorkbenchError("CONFIRMED_SELLING_POINT_EVIDENCE_MISSING",
      false, undefined, undefined, undefined, undefined,
      {available: 4, missing: 1, question: "请补充不含包装的空杯重量，并注明单位。"});
    throw new AIWorkbenchError("INVALID_REQUEST");
  });
  fixture.context.permissions.push("workbench.collection.read");
  render(tree());
  await openProductResources();
  fireEvent.click(await screen.findByRole("button", {name: "选择我的商品"}));
  await screen.findByText(/版本 8/);
  fireEvent.click(screen.getByRole("checkbox", {name: "描述"}));
  fireEvent.click(screen.getByRole("checkbox", {name: "卖点"}));
  closeProductResources();
  fireEvent.change(screen.getByLabelText("卖点条数（选填）"), {target: {value: "5"}});
  const message = "给保温杯第 8 版生成五条英文卖点";
  fireEvent.change(screen.getByLabelText("需求"), {target: {value: message}});
  fireEvent.click(screen.getByRole("button", {name: "发送消息"}));
  expect(await screen.findByText(/已有 4 条有依据的卖点，还缺 1 条。.*空杯重量/)).toBeInTheDocument();
  expect(screen.getByLabelText("需求")).toHaveValue(message);
  expect(screen.queryByRole("button", {name: "准备报价"})).not.toBeInTheDocument();
  expect(fixture.request.mock.calls.filter(([request]) => request.route === "message")).toEqual([
    [expect.objectContaining({body: expect.objectContaining({requestedSellingPointsCount: 5})})],
  ]);
});

it("shows a verified deduction on the original message and hides it before reauthorization", async () => {
  const original = {ID: operationId, ConversationID: conversationId, Sequence: 1, Author: "USER", Content: "准备一条英文卖点", CreatedAt: conversation.CreatedAt};
  const latestFailure = {messageId: operationId, feedback: {reason: "output_limit", pointsStatus: "charged", micropoints: "1600001"}};
  let restore: (value: unknown) => void = () => {};
  fixture.request.mockResolvedValueOnce({conversation, messages: [original], proposals: [], before: "", latestFailure})
    .mockImplementationOnce(() => new Promise(resolve => { restore = resolve; }));
  render(tree());
  expect(await screen.findByText(/已扣除 1\.600001 AI 点/)).toBeInTheDocument();
  expect(screen.getByText(/生成未完成，已达到本次输出上限/)).toBeInTheDocument();
  fireEvent.blur(window);
  expect(screen.queryByText(/已扣除 1\.600001 AI 点/)).not.toBeInTheDocument();
  fireEvent.focus(window);
  await waitFor(() => expect(fixture.request).toHaveBeenCalledTimes(2));
  await act(async () => restore({conversation, messages: [original], proposals: [], before: ""}));
  expect(screen.queryByText(/已扣除 1\.600001 AI 点/)).not.toBeInTheDocument();
});

it("hides store counts on focus until the live history is reauthorized", async () => {
 const stamp="2026-10-03T00:00:00Z";
 const reference={ID:operationId,ConversationID:conversationId,Sequence:1,Author:"ASSISTANT",Content:"店铺概况",CreatedAt:stamp,kind:"STORE_OVERVIEW_REF",storeQueryStatus:"ALL_NON_DELETED",currentStoreOverview:{total:3,platforms:{shein:3},statuses:{active:3},operatingTypeUnknown:3,readStartedAt:stamp}};
 let resolveNext:(value:unknown)=>void=()=>{};
 fixture.request.mockImplementationOnce(async()=>({conversation,messages:[reference],proposals:[],before:""})).mockImplementationOnce(()=>new Promise(resolve=>{resolveNext=resolve}));
 render(tree());
 expect(await screen.findByText(/全部可见店铺：当前可查看 3 家店铺/)).toBeInTheDocument();
 fireEvent.blur(window); fireEvent.focus(window);
 await waitFor(()=>expect(screen.queryByText(/当前可查看 3 家店铺/)).toBeNull());
 await act(async()=>resolveNext({conversation,messages:[{...reference,currentStoreOverview:undefined,storeOverviewUnavailable:true}],proposals:[],before:""}));
 expect(await screen.findByText(/当前无权查看或店铺数据暂不可用/)).toBeInTheDocument();
 expect(screen.queryByText(/当前可查看 3 家店铺/)).toBeNull();
});

it("discards an initial history response started before the latest focus", async () => {
 const stamp="2026-10-03T00:00:00Z";
 const reference={ID:operationId,ConversationID:conversationId,Sequence:1,Author:"ASSISTANT",Content:"店铺概况",CreatedAt:stamp,kind:"STORE_OVERVIEW_REF",storeQueryStatus:"ALL_NON_DELETED",currentStoreOverview:{total:3,platforms:{shein:3},statuses:{active:3},operatingTypeUnknown:3,readStartedAt:stamp}};
 let resolveOld:(value:unknown)=>void=()=>{},resolveFresh:(value:unknown)=>void=()=>{};
 fixture.request.mockImplementationOnce(()=>new Promise(resolve=>{resolveOld=resolve})).mockImplementationOnce(()=>new Promise(resolve=>{resolveFresh=resolve}));
 render(tree());
 await waitFor(()=>expect(fixture.request).toHaveBeenCalledTimes(1));
 fireEvent.blur(window);fireEvent.focus(window);
 await act(async()=>resolveOld({conversation,messages:[reference],proposals:[],before:""}));
 await waitFor(()=>expect(fixture.request).toHaveBeenCalledTimes(2));
 expect(screen.queryByText(/当前可查看 3 家店铺/)).toBeNull();
 await act(async()=>resolveFresh({conversation,messages:[{...reference,currentStoreOverview:undefined,storeOverviewUnavailable:true}],proposals:[],before:""}));
 expect(await screen.findByText(/当前无权查看或店铺数据暂不可用/)).toBeInTheDocument();
 expect(screen.queryByText(/当前可查看 3 家店铺/)).toBeNull();
});

it.each(["project","store"] as const)("explains the store status breakdown and %s context boundary",async kind=>{
 const stamp="2026-10-03T00:00:00Z", fixed={...conversation,businessScope:{version:"workbench-scope-v1",kind,...(kind==="project"?{projectId:"project-a"}:{storeId:"store-a"})}};
 const reference={ID:operationId,ConversationID:conversationId,Sequence:1,Author:"ASSISTANT",Content:"店铺概况",CreatedAt:stamp,kind:"STORE_OVERVIEW_REF",storeQueryStatus:"ALL_NON_DELETED",currentStoreOverview:{total:3,platforms:{shein:3},statuses:{active:1,disabled:1,deleting:1},operatingTypeUnknown:3,readStartedAt:stamp}};
 fixture.request.mockResolvedValue({conversation:fixed,messages:[reference],proposals:[],before:""});render(tree());
 expect(await screen.findByText(/启用 1 家.*停用 1 家.*删除中 1 家/)).toBeInTheDocument();
 expect(screen.getByText(/查看当前企业所有可见店铺，请进入通用业务会话/)).toBeInTheDocument();
});

it("displays zero for each status on an empty store snapshot",async()=>{
 const stamp="2026-10-03T00:00:00Z";
 const reference={ID:operationId,ConversationID:conversationId,Sequence:1,Author:"ASSISTANT",Content:"店铺概况",CreatedAt:stamp,kind:"STORE_OVERVIEW_REF",storeQueryStatus:"ALL_NON_DELETED",currentStoreOverview:{total:0,platforms:{},statuses:{},operatingTypeUnknown:0,readStartedAt:stamp}};
 fixture.request.mockResolvedValue({conversation,messages:[reference],proposals:[],before:""});render(tree());
 expect(await screen.findByText(/启用 0 家.*停用 0 家.*删除中 0 家/)).toBeInTheDocument();
});

it("does not redisplay cached store counts when reopening fails", async () => {
 const stamp="2026-10-03T00:00:00Z";
 const reference={ID:operationId,ConversationID:conversationId,Sequence:1,Author:"ASSISTANT",Content:"店铺概况",CreatedAt:stamp,kind:"STORE_OVERVIEW_REF",storeQueryStatus:"ALL_NON_DELETED",currentStoreOverview:{total:3,platforms:{shein:3},statuses:{active:3},operatingTypeUnknown:3,readStartedAt:stamp}};
 fixture.request.mockResolvedValueOnce({conversation,messages:[reference],proposals:[],before:""});
 render(tree());expect(await screen.findByText(/当前可查看 3 家店铺/)).toBeInTheDocument();
 cleanup();
 let rejectNext:(reason:unknown)=>void=()=>{};
 fixture.request.mockImplementationOnce(()=>new Promise((_,reject)=>{rejectNext=reject}));
 render(tree());
 expect(screen.queryByText(/当前可查看 3 家店铺/)).toBeNull();
 await act(async()=>rejectNext(new AIWorkbenchError("FORBIDDEN")));
 expect(await screen.findByText(/会话不可用/)).toBeInTheDocument();
 expect(screen.queryByText(/当前可查看 3 家店铺/)).toBeNull();
});

it("hides old store counts when the same user rejoins with a new membership",async()=>{
 const stamp="2026-10-03T00:00:00Z",ref={ID:operationId,ConversationID:conversationId,Sequence:1,Author:"ASSISTANT",Content:"店铺概况",CreatedAt:stamp,kind:"STORE_OVERVIEW_REF",storeQueryStatus:"ALL_NON_DELETED",currentStoreOverview:{total:3,platforms:{shein:3},statuses:{active:3},operatingTypeUnknown:3,readStartedAt:stamp}};
 let resolveNext:(value:unknown)=>void=()=>{};fixture.request.mockResolvedValueOnce({conversation,messages:[ref],proposals:[],before:""}).mockImplementationOnce(()=>new Promise(resolve=>{resolveNext=resolve}));
 const view=render(tree());expect(await screen.findByText(/当前可查看 3 家店铺/)).toBeInTheDocument();fixture.context.effectiveMemberId="member-b";view.rerender(tree());expect(screen.queryByText(/当前可查看 3 家店铺/)).toBeNull();
 await act(async()=>resolveNext({conversation,messages:[{...ref,currentStoreOverview:undefined,storeOverviewUnavailable:true}],proposals:[],before:""}));expect(await screen.findByText(/当前无权查看或店铺数据暂不可用/)).toBeInTheDocument();
});

it.each([["usage_only","0"],["platform_points","2000000"]])("sends through the configured %s model once without a mode or expense prompt",async(billingMode,maxMicropoints)=>{
 fixture.context.aiWorkbenchExecutionKind="product.content.localize";
 const general={...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}};
 const offer={revision:"a".repeat(64),routeRevision:"b".repeat(64),model:"Configured model",billingMode,maxMicropoints,maxModelCalls:4,textOnly:true};
 fixture.request.mockImplementation(async({route})=>{
   if(route==="conversation-read")return {conversation:general,messages:[],proposals:[],before:"",plainReplyAvailable:false,commerceGoalOffer:offer};
   if(route==="message")return {state:"COMPLETE",plainReply:"chat-plain-reply-v2",sourceSequence:1,userMessageId:operationId,assistantMessageId:conversationId};
   throw Error("unexpected");
 });
 render(tree());const input=await screen.findByLabelText("需求");await waitFor(()=>expect(input).toBeEnabled());
 if(billingMode==="usage_only"){
   expect(screen.getByText(/最近六轮.*普通文字问答/)).toBeVisible();
 }else{
   expect(screen.queryByText(/最近六轮.*普通文字问答/)).toBeNull();
   expect(screen.getByText(/不会引用之前的问答/)).toBeVisible();
 }
 expect(screen.queryByRole("checkbox",{name:"作为经营任务"})).toBeNull();
 expect(screen.queryByLabelText("本次任务费用")).toBeNull();
 fireEvent.change(input,{target:{value:"你好"}});
 fireEvent.click(screen.getByRole("button",{name:"发送消息"}));
 await waitFor(()=>expect(input).toHaveValue(""));
 expect(fixture.request.mock.calls.filter(([r])=>r.method==="POST").map(([r])=>r.body)).toEqual([{content:"你好",plainReply:"chat-plain-reply-v2",commerceGoalRouteRevision:offer.routeRevision}]);
});
it("does not replace a selected ordinary model with an old paid offer",async()=>{
 fixture.context.aiWorkbenchExecutionKind="product.content.localize";
 const general={...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}};
 const offer={revision:"a".repeat(64),model:"Old separate model",billingMode:"platform_points",maxMicropoints:"2000000",maxModelCalls:4};
 fixture.request.mockImplementation(async({route})=>{
  if(route==="conversation-read")return {conversation:general,messages:[],proposals:[],before:"",plainReplyAvailable:true,commerceGoalOffer:offer};
  if(route==="message")return {state:"COMPLETE",plainReply:"chat-plain-reply-v2",sourceSequence:1,userMessageId:operationId,assistantMessageId:conversationId};
  throw Error("unexpected");
 });
 render(tree());const input=await screen.findByLabelText("需求");await waitFor(()=>expect(input).toBeEnabled());
 expect(screen.queryByRole("checkbox",{name:"作为经营任务"})).toBeNull();
 expect(screen.getByText(/经营工具暂不可用/)).toBeVisible();
 expect(screen.queryByText(/最近六轮.*普通文字问答/)).toBeNull();
 fireEvent.change(input,{target:{value:"普通话题"}});fireEvent.keyDown(input,{key:"Enter",keyCode:13});
 await waitFor(()=>expect(input).toHaveValue(""));
 expect(fixture.request.mock.calls.filter(([r])=>r.method==="POST").map(([r])=>r.body)).toEqual([{content:"普通话题",plainReply:"chat-plain-reply-v2"}]);
});
it("requires a new explicit send when the configured route revision changed before acceptance",async()=>{
 fixture.context.aiWorkbenchExecutionKind="product.content.localize";
 const offer={revision:"a".repeat(64),routeRevision:"b".repeat(64),model:"Original A",billingMode:"usage_only",maxMicropoints:"0",maxModelCalls:4,textOnly:true};
 const newer={...offer,revision:"c".repeat(64),routeRevision:"d".repeat(64),model:"Alternative B"};
 const general={...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}};let n=0;
 fixture.request.mockImplementation(async({route})=>{
   if(route==="conversation-read")return {conversation:general,messages:[],proposals:[],before:"",plainReplyAvailable:false,commerceGoalOffer:n?newer:offer};
   if(route==="message"){n++;if(n===1)throw new AIWorkbenchError("PROPOSAL_STALE",false);return {state:"COMPLETE",plainReply:"chat-plain-reply-v2",sourceSequence:1,userMessageId:operationId,assistantMessageId:conversationId};}
   throw Error("unexpected");
 });
 render(tree());const input=await screen.findByLabelText("需求");await waitFor(()=>expect(input).toBeEnabled());fireEvent.change(input,{target:{value:"经营方向"}});
 fireEvent.click(screen.getByRole("button",{name:"发送消息"}));
 expect(await screen.findByText(/本次任务未受理/)).toBeVisible();
 expect(input).toHaveValue("经营方向");expect(n).toBe(1);
 const button=screen.getByRole("button",{name:"发送消息"});await waitFor(()=>expect(button).toBeEnabled());fireEvent.click(button);await waitFor(()=>expect(n).toBe(2));
 const requests=fixture.request.mock.calls.map(([r])=>r).filter(r=>r.route==="message");expect(requests[0].body).toEqual({content:"经营方向",plainReply:"chat-plain-reply-v2",commerceGoalRouteRevision:offer.routeRevision});
 expect(requests[1].body).toEqual({content:"经营方向",plainReply:"chat-plain-reply-v2",commerceGoalRouteRevision:newer.routeRevision});expect(requests[1].key).not.toBe(requests[0].key);
});
it("does not recover an old member's configured task receipt under another membership",async()=>{
 fixture.context.aiWorkbenchExecutionKind="product.content.localize";
 const offer={revision:"a".repeat(64),routeRevision:"b".repeat(64),model:"Original A",billingMode:"usage_only",maxMicropoints:"0",maxModelCalls:4,textOnly:true};
 const general={...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}};
 fixture.request.mockImplementation(async({route})=>{
   if(route==="conversation-read")return {conversation:general,messages:[],proposals:[],before:"",plainReplyAvailable:false,commerceGoalOffer:offer};
   if(route==="message")throw new AIWorkbenchError("OUTCOME_UNKNOWN");
   throw Error("unexpected");
 });
 const view=render(tree());const input=await screen.findByLabelText("需求");await waitFor(()=>expect(input).toBeEnabled());
 fireEvent.change(input,{target:{value:"经营方向"}});fireEvent.click(screen.getByRole("button",{name:"发送消息"}));
 expect(await screen.findByRole("button",{name:"核对原消息"})).toBeVisible();fixture.context.effectiveMemberId="member-changed";view.rerender(tree());
 expect(await screen.findByText(/原消息恢复记录不可读取或身份无法确认/)).toBeVisible();
 expect(screen.queryByRole("button",{name:"核对原消息"})).toBeNull();
 expect(fixture.request.mock.calls.filter(([r])=>r.method==="POST"||r.route==="plain-reply-receipt")).toHaveLength(1);
});
it("preserves the old task-review draft without ever turning it into an automatic send",async()=>{
 fixture.context.aiWorkbenchExecutionKind="product.content.localize";
 const offer={revision:"a".repeat(64),routeRevision:"b".repeat(64),model:"Eligible",billingMode:"usage_only",maxMicropoints:"0",maxModelCalls:4,textOnly:true};
 const general={...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}};
 fixture.request.mockResolvedValue({conversation:general,messages:[],proposals:[],before:"",plainReplyAvailable:false,commerceGoalOffer:offer});
 const key="ai-workbench:conversation-draft:"+JSON.stringify(["user-a","org-a",conversationId]);
 sessionStorage.setItem(key,JSON.stringify({id:operationId,text:"留给原成员的任务需求",goalReviewMember:"member-a",reviewGoalOnOpen:true}));
 const view=render(tree());expect(await screen.findByDisplayValue("留给原成员的任务需求")).toBeVisible();
 expect(screen.queryByRole("checkbox",{name:"作为经营任务"})).toBeNull();
 fixture.context.effectiveMemberId="other-member";view.rerender(tree());const input=await screen.findByLabelText("需求");await waitFor(()=>expect(input).toBeEnabled());
 expect(input).toHaveValue("");
 expect(fixture.request.mock.calls.filter(([r])=>r.method==="POST")).toHaveLength(0);
});
it("keeps the input when no configured route or ordinary model is available",async()=>{
 fixture.context.aiWorkbenchGeneralComposeAvailable=true;
 fixture.context.aiWorkbenchExecutionKind=undefined;
 const general={...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}};
 fixture.request.mockResolvedValue({conversation:general,messages:[],proposals:[],before:"",plainReplyAvailable:false,commerceGoalUnavailable:true});
 const first=render(tree());const input=await screen.findByLabelText("需求");await waitFor(()=>expect(input).toBeEnabled());
 fireEvent.change(input,{target:{value:"原始问题"}});expect(screen.getByRole("button",{name:"发送消息"})).toBeDisabled();
 expect(screen.getByText(/当前没有可用的聊天模型或额度/)).toBeVisible();
 fireEvent.keyDown(input,{key:"Enter",keyCode:13});expect(input).toHaveValue("原始问题");
 const key="ai-workbench:resolved-draft:"+JSON.stringify(["user-a","org-a",conversationId]);
 const original=JSON.parse(sessionStorage.getItem(key)!);
 expect(original).toMatchObject({text:"原始问题",goalReviewMember:"member-a"});
 first.unmount();const reopened=render(tree());expect(await screen.findByDisplayValue("原始问题")).toBeVisible();
 expect(screen.getByRole("button",{name:"发送消息"})).toBeDisabled();
 fixture.context.effectiveMemberId="another-member";reopened.rerender(tree());
 const other=await screen.findByLabelText("需求");await waitFor(()=>expect(other).toBeEnabled());expect(other).toHaveValue("");
 fireEvent.change(other,{target:{value:"另一个成员的输入"}});
 expect(JSON.parse(sessionStorage.getItem(key)!)).toEqual(original);
 expect(fixture.request.mock.calls.filter(([r])=>r.method==="POST")).toHaveLength(0);
});
it("keeps ordinary replies on one request when store classification is also ready", async () => {
 fixture.context.aiWorkbenchExecutionKind="product.content.localize";
 fixture.context.aiWorkbenchStoreRouteReadiness="AVAILABLE";
 const general={...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}};
 fixture.request.mockImplementation(async ({route})=>{
  if(route==="conversation-read")return {conversation:general,messages:[],proposals:[],before:"",plainReplyAvailable:true};
  if(route==="message")return {state:"COMPLETE",plainReply:"chat-plain-reply-v2",userMessageId:operationId,assistantMessageId:"22222222-2222-4222-8222-222222222222",sourceSequence:1};
  throw new Error("unexpected route");
 });
 render(tree());
 const input=await screen.findByLabelText("需求");
 await waitFor(()=>expect(input).toBeEnabled());
 fireEvent.change(input,{target:{value:"介绍一下店铺管理"}});
 fireEvent.click(screen.getByRole("button",{name:"发送消息"}));
 await waitFor(()=>expect(input).toHaveValue(""));
 const requests=fixture.request.mock.calls.map(([request])=>request).filter(r=>r.method==="POST");
 expect(requests).toHaveLength(1);
 expect(requests[0]).toMatchObject({route:"message",body:{plainReply:"chat-plain-reply-v2",content:"介绍一下店铺管理"}});
});

it("routes a general question only on send and retries the original key", async () => {
 fixture.context.aiWorkbenchExecutionKind="product.content.localize";
 const general={...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}};
 let calls=0;
 fixture.request.mockImplementation(async ({route})=>{
   if(route==="conversation-read")return {conversation:general,messages:[],proposals:[],before:""};
   if(route==="store-route"){if(calls++===0)throw new AIWorkbenchError("OUTCOME_UNKNOWN");return {state:"COMPLETE"};}
   throw new Error("unexpected route");
 });
 render(tree());
 await waitFor(()=>expect(screen.getByLabelText("需求")).toBeEnabled());
 fireEvent.change(screen.getByLabelText("需求"),{target:{value:"我有几个店铺，分别是什么类型？"}});
 expect(fixture.request.mock.calls.every(([input])=>input.route!=="store-route")).toBe(true);
 fireEvent.click(screen.getByRole("button",{name:"发送消息"}));
 await screen.findByRole("button",{name:"重试同一消息"});
 fireEvent.click(screen.getByRole("button",{name:"重试同一消息"}));
 await waitFor(()=>expect(fixture.request.mock.calls.filter(([input])=>input.route==="store-route")).toHaveLength(2));
 const sent=fixture.request.mock.calls.map(([input])=>input).filter(input=>input.route==="store-route");
 expect(sent[1].key).toBe(sent[0].key);
 expect(sent[0].body).toEqual({content:"我有几个店铺，分别是什么类型？"});
});

it.each([false,true])("sends a store question through intent when Choice selected is %s",async(choiceSelected)=>{
 fixture.context.aiWorkbenchExecutionKind="product.content.localize";fixture.context.aiWorkbenchPlanningReadiness="UNAVAILABLE";fixture.context.aiWorkbenchStoreRouteReadiness="AVAILABLE";
 fixture.context.aiWorkbenchStoreChoiceSelected=choiceSelected;
 fixture.context.aiWorkbenchChatTurnsReady=choiceSelected;
 fixture.context.aiWorkbenchChatIntentReadiness=choiceSelected?"AVAILABLE":"UNAVAILABLE";
 const general={...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}};
 fixture.request.mockImplementation(async({route})=>route==="conversation-read"?{conversation:general,messages:[],proposals:[],before:""}:route==="store-route"?{state:"COMPLETE"}:Promise.reject(new Error("unexpected")));
 render(tree());await waitFor(()=>expect(screen.getByLabelText("需求")).toBeEnabled());fireEvent.change(screen.getByLabelText("需求"),{target:{value:"我有几个店铺"}});fireEvent.click(screen.getByRole("button",{name:"发送消息"}));await waitFor(()=>expect(fixture.request.mock.calls.some(([input])=>input.route==="store-route")).toBe(true));
 expect(fixture.request.mock.calls.some(([input])=>input.route==="chat-turn-submit")).toBe(false);
});

it("unlocks the original question only after a definite unavailable-route receipt",async()=>{
 fixture.context.aiWorkbenchExecutionKind="product.content.localize";
 const general={...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}};
 fixture.request.mockImplementation(async({route})=>route==="conversation-read"?{conversation:general,messages:[],proposals:[],before:""}:route==="store-route"?{state:"FAILED_BEFORE_DISPATCH"}:Promise.reject(new Error("unexpected")));
 render(tree());await waitFor(()=>expect(screen.getByLabelText("需求")).toBeEnabled());fireEvent.change(screen.getByLabelText("需求"),{target:{value:"我有几个店铺"}});fireEvent.click(screen.getByRole("button",{name:"发送消息"}));
 expect(await screen.findByText(/请求尚未发送到模型/)).toBeInTheDocument();expect(screen.getByLabelText("需求")).toHaveValue("我有几个店铺");expect(screen.getByLabelText("需求")).toBeEnabled();
});

it("keeps store actions inside the store picker when the docked input is empty or edited", async () => {
 fixture.context.aiWorkbenchExecutionKind="product.content.localize";
 const general={...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}};
 fixture.request.mockImplementation(async ({route})=>{
  if(route==="conversation-read")return {conversation:general,messages:[],proposals:[],before:""};
  throw new Error("unexpected operation");
 });
 render(tree());
 const input=await screen.findByRole("textbox",{name:"需求"});
 await waitFor(()=>expect(input).toBeEnabled());
 expect(screen.queryByRole("button",{name:"查看全部可见店铺概况"})).toBeNull();
 fireEvent.change(input,{target:{value:"请整理这件商品的资料"}});
 expect(screen.queryByRole("button",{name:"查看全部可见店铺概况"})).toBeNull();
 await openOverviewPicker();
 expect(screen.getByRole("dialog",{name:"选择店铺"})).toContainElement(screen.getByRole("button",{name:"查看全部可见店铺概况"}));
 fireEvent.keyDown(document,{key:"Escape"});
 expect(input).toHaveValue("请整理这件商品的资料");
 expect(fixture.request.mock.calls.some(([input])=>input.method==="POST")).toBe(false);
});

it("offers the new-chat examples in an empty conversation and only fills the existing draft", async () => {
 fixture.context.aiWorkbenchExecutionKind="product.content.localize";
 fixture.context.permissions.push("workbench.collection.read");
 const general={...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}};
 fixture.request.mockImplementation(async ({route})=>{
  if(route==="conversation-read")return {conversation:general,messages:[],proposals:[],before:""};
  throw new Error("unexpected operation");
 });
 render(tree());
 const input=await screen.findByRole("textbox",{name:"需求"});
 const examples=await screen.findByRole("group",{name:"选用示例填入输入框"});
 expect(within(examples).getAllByRole("button")).toHaveLength(3);
 fireEvent.click(within(examples).getByRole("button",{name:/^整理商品内容/}));
 expect(input).toHaveFocus();
 expect((input as HTMLTextAreaElement).value).toContain("把这个商品的描述和卖点整理成英文");
 expect(screen.queryByRole("group",{name:"选用示例填入输入框"})).toBeNull();
 fireEvent.change(input,{target:{value:""}});
 expect(screen.getByRole("group",{name:"选用示例填入输入框"})).toBeVisible();
 expect(fixture.request.mock.calls.some(([request])=>request.method==="POST")).toBe(false);
});

async function openOverviewPicker() {
 fireEvent.click(await screen.findByRole("button",{name:/^选择店铺$/}));
}

it("uses a separate idempotent no-model store overview action", async () => {
 fixture.context.aiWorkbenchExecutionKind="product.content.localize";
 const general={...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}};
 let calls=0;
 fixture.request.mockImplementation(async ({route})=>{
   if(route==="conversation-read")return {conversation:general,messages:[],proposals:[],before:""};
   if(route==="store-overview"){if(calls++===0)throw new AIWorkbenchError("OUTCOME_UNKNOWN");return {state:"COMPLETE",replay:true};}
   throw new Error("unexpected model call");
 });
 render(tree());
 await openOverviewPicker();
 fireEvent.click(await screen.findByRole("button",{name:"查看全部可见店铺概况"}));
 await openOverviewPicker();
 await waitFor(()=>expect(screen.getByRole("button",{name:"核对原店铺查询"})).toBeEnabled());
 fireEvent.click(await screen.findByRole("button",{name:"核对原店铺查询"}));
 await waitFor(()=>expect(fixture.request.mock.calls.filter(([input])=>input.route==="store-overview")).toHaveLength(2));
 const sent=fixture.request.mock.calls.map(([input])=>input).filter(input=>input.route==="store-overview");
 expect(sent[1].key).toBe(sent[0].key);expect(sent[0].body).toEqual({status:"ALL_NON_DELETED"});
 expect(fixture.request.mock.calls.every(([input])=>input.route!=="store-route" && input.route!=="message")).toBe(true);
});

it("does not carry a pending store query key into a different conversation",async()=>{
 fixture.context.aiWorkbenchExecutionKind="product.content.localize";
 const secondId="33333333-3333-4333-8333-333333333333",pendingKey="44444444-4444-4444-8444-444444444444";
 sessionStorage.setItem(`ai-workbench:store-overview:${JSON.stringify(["user-a","org-a",conversationId])}`,pendingKey);
 fixture.request.mockImplementation(async({route,path})=>{if(route!=="conversation-read")throw new Error("unexpected");return {conversation:{...conversation,ID:path.includes(secondId)?secondId:conversationId,businessScope:{version:"workbench-scope-v1",kind:"general"}},messages:[],proposals:[],before:""}});
 const view=render(tree());await openOverviewPicker();expect(await screen.findByRole("button",{name:"核对原店铺查询"})).toBeEnabled();
 view.rerender(<QueryClientProvider client={client}><ChatPage mode="detail" conversationId={secondId}/></QueryClientProvider>);
 await waitFor(()=>expect(screen.queryByRole("dialog",{name:"选择店铺"})).toBeNull());
 await openOverviewPicker();
 await waitFor(()=>expect(screen.getByRole("button",{name:"查看全部可见店铺概况"})).toBeEnabled());expect(screen.queryByRole("button",{name:"核对原店铺查询"})).toBeNull();
});

it("inserts final speech at the current caret without losing edits or sending a message", async () => {
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  fixture.request.mockImplementation(async ({route}) => route === "scope-options" ? scopeOptions : Promise.reject(new Error("unexpected request")));
  const instance: {onresult?: (event: unknown) => void; onend?: () => void; start: ReturnType<typeof vi.fn>; abort: ReturnType<typeof vi.fn>; stop: ReturnType<typeof vi.fn>} = {start:vi.fn(), abort:vi.fn(), stop:vi.fn()};
  function FakeRecognition() { return instance; }
  vi.stubGlobal("SpeechRecognition", FakeRecognition);
  try {
    render(<QueryClientProvider client={client}><ChatPage mode="new" /></QueryClientProvider>);
    const input = await screen.findByLabelText("需求") as HTMLTextAreaElement;
    await waitFor(() => expect(input).toBeEnabled());
    fireEvent.change(input, {target:{value:"前后"}});
    fireEvent.click(screen.getByRole("button", {name:"开始语音输入"}));
    expect(instance?.start).toHaveBeenCalledTimes(1);
    fireEvent.change(input, {target:{value:"前修改后"}});
    input.setSelectionRange(1,3);
    const result = Object.assign([{transcript:"语音"}], {isFinal:true});
    act(() => instance?.onresult?.({resultIndex:0,results:[result]}));
    expect(input).toHaveValue("前修改语音后");
    expect(sessionStorage.getItem('ai-workbench:compose:["user-a","org-a","general"]')).toBe("前修改语音后");
    act(() => instance?.onresult?.({resultIndex:0,results:[result]}));
    expect(input).toHaveValue("前修改语音后");
    const storage = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => { throw new Error("storage unavailable"); });
    const large = Object.assign([{transcript:"字".repeat(3000)}], {isFinal:true});
    act(() => instance?.onresult?.({resultIndex:1,results:[result,large]}));
    expect(input.value).toContain("字".repeat(3000));
    expect(screen.getByText(/无法保存草稿/)).toBeVisible();
    expect(screen.getByText(/不能超过 8192 字节/)).toBeVisible();
    storage.mockRestore();
    fireEvent.click(screen.getByRole("button", {name:"停止语音输入"}));
    expect(instance?.stop).toHaveBeenCalledTimes(1);
    const beforeFinal = input.value;
    act(() => instance?.onresult?.({resultIndex:2,results:[result,large,result]}));
    expect(input.value.length).toBe(beforeFinal.length + 2);
    act(() => instance?.onend?.());
    const beforeLate = input.value;
    act(() => instance?.onresult?.({resultIndex:3,results:[result,large,result,result]}));
    expect(input.value).toBe(beforeLate);
    expect(fixture.request.mock.calls.every(([value]) => ["scope-options","image-question-readiness"].includes(value.route))).toBe(true);
  } finally { cleanup(); vi.unstubAllGlobals(); }
});

it("fills an example into the local draft without submitting and keeps existing edits", async () => {
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  fixture.request.mockImplementation(async ({ route }) => route === "scope-options" ? scopeOptions : Promise.reject(new Error("unexpected request")));
  render(<QueryClientProvider client={client}><ChatPage mode="new" /></QueryClientProvider>);
  fireEvent.click(await screen.findByRole("button", { name: /整理商品内容/ }));
  const input = screen.getByLabelText("需求");
  expect(input).toHaveValue("把这个商品的描述和卖点整理成英文，保留已有资料支持的品牌、型号和规格。");
  expect(input).toHaveFocus();
  expect(screen.queryByRole("button", { name: /整理商品内容/ })).toBeNull();
  fireEvent.change(input, { target: { value: "保留我补充的需求" } });
  cleanup();
  render(<QueryClientProvider client={client}><ChatPage mode="new" /></QueryClientProvider>);
  await waitFor(() => expect(screen.getByLabelText("需求")).toHaveValue("保留我补充的需求"));
  expect(screen.queryByRole("button", { name: /整理商品内容/ })).toBeNull();
  expect(fixture.request.mock.calls.every(([request]) => ["scope-options","image-question-readiness"].includes(request.route))).toBe(true);
});

it.each([true,false])("new configured conversation sends only if first preparation succeeds: %s", async (available) => {
  fixture.context.aiWorkbenchGeneralComposeAvailable = true;
  fixture.context.aiWorkbenchExecutionKind = undefined;
  const general = {...conversation, businessScope: scopeOptions.options[0].scope};
  const offer = {revision:"a".repeat(64),routeRevision:"b".repeat(64),model:"Configured model",billingMode:"usage_only",maxMicropoints:"0",maxModelCalls:4,textOnly:true};
  let finishRead: (detail: unknown) => void = () => {};
  fixture.request.mockImplementation(async ({route}) => {
    if (route === "scope-options") return scopeOptions;
    if (route === "conversation-create") return {conversation:general};
    if (route === "conversation-read") return new Promise(resolve => {finishRead = resolve});
    if (route === "message") return {state:"COMPLETE",plainReply:"chat-plain-reply-v2",sourceSequence:1,userMessageId:operationId,assistantMessageId:conversationId};
    throw Error("unexpected route: " + route);
  });
  render(<QueryClientProvider client={client}><ChatPage mode="new" /></QueryClientProvider>);
  await waitFor(() => expect(screen.getByLabelText("需求")).toBeEnabled());
  fireEvent.change(screen.getByLabelText("需求"), {target:{value:"请帮我选品"}});
  const start = screen.getByRole("button", {name:"开始对话"});
  await waitFor(() => expect(start).toBeEnabled());
  fireEvent.click(start);
  await waitFor(() => expect(fixture.request.mock.calls.some(([r]) => r.route === "conversation-read")).toBe(true));
  expect(fixture.request.mock.calls.filter(([r]) => r.route === "message")).toHaveLength(0);
  await act(async () => finishRead({conversation:general,messages:[],proposals:[],before:"",plainReplyAvailable:false,...(available?{commerceGoalOffer:offer}:{commerceGoalUnavailable:true,commerceGoalNeedsModelRefresh:true})}));
  await waitFor(() => expect(fixture.push).toHaveBeenCalledTimes(1));
  const calls = fixture.request.mock.calls.map(([r]) => r);
  expect(calls.filter(r => ["conversation-create","conversation-read","message"].includes(r.route)).map(r => r.route)).toEqual(available?["conversation-create","conversation-read","message"]:["conversation-create","conversation-read"]);
  expect(calls.find(r => r.route === "conversation-read")?.path).toContain("prepare=send");
  if(available)expect(calls.find(r => r.route === "message")?.body).toEqual({content:"请帮我选品",plainReply:"chat-plain-reply-v2",commerceGoalRouteRevision:offer.routeRevision});
  else expect(Object.values(sessionStorage).some(raw=>typeof raw==="string"&&raw.includes("请帮我选品")&&raw.includes("plainNotSent"))).toBe(true);
});

it("keeps a local draft instead of sending when the new general conversation has no reply model", async () => {
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  fixture.request.mockImplementation(async ({ route }) => route === "scope-options" ? scopeOptions : route === "conversation-create" ? { conversation } : route === "conversation-read" ? {conversation:{...conversation,businessScope:scopeOptions.options[0].scope},plainReplyAvailable:false,messages:[],proposals:[],before:""} : Promise.reject(new Error("unexpected request")));
  render(<QueryClientProvider client={client}><ChatPage mode="new" /></QueryClientProvider>);
  await waitFor(()=>expect(screen.getByLabelText("需求")).toBeEnabled());
  fireEvent.change(screen.getByLabelText("需求"), { target: { value: "请整理商品描述" } });
  await waitFor(() => expect(screen.getByRole("button", { name: "开始对话" })).toBeEnabled());
  expect(screen.queryByLabelText("范围类型")).toBeNull();
  expect(fixture.request.mock.calls.every(([input]) => ["scope-options","image-question-readiness"].includes(input.route))).toBe(true);
  fireEvent.click(screen.getByRole("button", { name: "开始对话" }));
  await waitFor(() => expect(fixture.push).toHaveBeenCalled());
  expect(fixture.request.mock.calls.map(([input]) => input.route).filter(route=>route!=="image-question-readiness")).toEqual(["scope-options", "conversation-create", "conversation-read"]);
});

it("keeps an old project create record without replaying it through the general-only entry", async () => {
  fixture.context.aiWorkbenchGeneralComposeAvailable=true;
  fixture.context.aiWorkbenchExecutionKind=undefined;
  const slot='ai-workbench:pending-create-v2:["user-a","org-a"]';
  const original=JSON.stringify({key:operationId,owner:{userId:"user-a",organizationId:"org-a"},context:"project:"+conversationId,draft:"原项目需求",
    projectTask:true,body:{scopeSelection:{kind:"project",projectId:conversationId},scopeConfirmation:scopeOptions.options[0].confirmation}});
  sessionStorage.setItem(slot,original);
  fixture.request.mockImplementation(async ({route}) => route==="scope-options"?scopeOptions:Promise.reject(new Error("unexpected request")));
  render(<QueryClientProvider client={client}><ChatPage mode="new" /></QueryClientProvider>);
  expect(await screen.findByText("原商品或项目请求已保留，当前入口无法继续该请求。")).toBeVisible();
  expect(screen.getByRole("button",{name:"核对原创建请求"})).toBeDisabled();
  expect(sessionStorage.getItem(slot)).toBe(original);
  expect(fixture.request.mock.calls.every(([request])=>request.method==="GET")).toBe(true);
});

it.each(["valid","malformed"] as const)("lets the general-only entry explicitly cancel a %s old skill choice without discarding drafts", async choice => {
  fixture.context.aiWorkbenchGeneralComposeAvailable=true;
  const skillSlot='chat-library-choice:["user-a","org-a","/workbench/ai/chat/new"]';
  const oldDraft='ai-workbench:compose:["user-a","org-a","general"]';
  const textSlot='ai-workbench:compose:["user-a","org-a","general-text"]';
  const original=choice==="valid"?"/workbench/agents/skills/official/use?"+new URLSearchParams({
    skill_actor:"user-a",skill_org:"org-a",skill_target:"product-image",skill_id:operationId,
    skill_version:"1",skill_digest:"a".repeat(64),skill_chat:"/workbench/ai/chat/new"}):"invalid selection";
  sessionStorage.setItem(skillSlot,original);
  sessionStorage.setItem(oldDraft,"保留原图文草稿");
  fixture.request.mockImplementation(async ({route})=>route==="scope-options"?scopeOptions:Promise.reject(new Error("unexpected request")));
  render(<QueryClientProvider client={client}><ChatPage mode="new" /></QueryClientProvider>);
  const clear=await screen.findByRole("button",{name:"取消原技能选择"});
  const input=screen.getByLabelText("需求");
  expect(input).toHaveValue("");
  fireEvent.change(input,{target:{value:"独立文字"}});
  expect(screen.getByRole("button",{name:"开始对话"})).toBeDisabled();
  expect(sessionStorage.getItem(skillSlot)).toBe(original);
  expect(fixture.skillRequest).not.toHaveBeenCalled();
  fireEvent.click(clear);
  await waitFor(()=>expect(screen.getByRole("button",{name:"开始对话"})).toBeEnabled());
  expect(sessionStorage.getItem(skillSlot)).toBeNull();
  expect(sessionStorage.getItem(oldDraft)).toBe("保留原图文草稿");
  expect(sessionStorage.getItem(textSlot)).toBe("独立文字");
  expect(fixture.request.mock.calls.every(([request])=>request.method==="GET")).toBe(true);
});

it("recovers a general text handoff in detail without clearing an identical old image caption", async () => {
  fixture.context.aiWorkbenchGeneralComposeAvailable=true;
  const oldDraft='ai-workbench:compose:["user-a","org-a","general"]';
  const textSlot='ai-workbench:compose:["user-a","org-a","general-text"]';
  const pendingSlot='ai-workbench:pending-create-v2:["user-a","org-a"]';
  const savedSlot="ai-workbench:conversation-draft:"+JSON.stringify(["user-a","org-a",conversationId]);
  const text="原图文与新文字相同";
  sessionStorage.setItem(oldDraft,text);
  sessionStorage.setItem(textSlot,text);
  sessionStorage.setItem(savedSlot,JSON.stringify({id:operationId,text}));
  sessionStorage.setItem(pendingSlot,JSON.stringify({key:operationId,owner:{userId:"user-a",organizationId:"org-a"},conversationId,
    generalTextDraft:true,context:"general",draft:text,body:{scopeSelection:{kind:"general"},scopeConfirmation}}));
  fixture.request.mockResolvedValue({conversation:{...conversation,businessScope:scopeOptions.options[0].scope},plainReplyAvailable:true,messages:[],proposals:[],before:""});
  render(tree());
  await waitFor(()=>expect(screen.getByLabelText("需求")).toHaveValue(text));
  expect(sessionStorage.getItem(pendingSlot)).toBeNull();
  expect(sessionStorage.getItem(textSlot)).toBeNull();
  expect(sessionStorage.getItem(oldDraft)).toBe(text);
  expect(fixture.request.mock.calls.every(([request])=>request.method==="GET")).toBe(true);
});

const newChatSlot = 'ai-workbench:pending-create-v2:["user-a","org-a"]';
const firstText = "请根据商品资料起草一段说明";
const freshChat = {...conversation, businessScope:scopeOptions.options[0].scope};
const newChatPosts = () => fixture.request.mock.calls.map(([m])=>m).filter(m=>m.method==="POST");
const openNewChat = () => render(<QueryClientProvider client={client}><ChatPage mode="new"/></QueryClientProvider>);

async function loseCreateResponse(route:string,check:()=>unknown) {
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  fixture.context.aiWorkbenchStoreChoiceSelected = route==="store-route";
  fixture.context.aiWorkbenchChatTurnsReady = route!=="message";
  fixture.context.aiWorkbenchChatIntentReadiness = route==="message"?"UNAVAILABLE":"AVAILABLE";
  let attempts=0;
  fixture.request.mockImplementation(async ({route:action,body})=>{
    if(action==="scope-options")return scopeOptions;
    if(action==="conversation-create"){
      if(attempts++===0)throw new AIWorkbenchError("OUTCOME_UNKNOWN");
      if(attempts===2||body.receiptOnly)return check();
      return {conversation:freshChat,replay:false};
    }
    if(action==="conversation-read")return {conversation:freshChat,plainReplyAvailable:true,messages:[],proposals:[],before:""};
    if(action===route)return {state:"COMPLETE"};
    throw new AIWorkbenchError("OUTCOME_UNKNOWN");
  });
  const view=openNewChat();
  await waitFor(()=>expect(screen.getByLabelText("需求")).toBeEnabled());
  fireEvent.change(screen.getByLabelText("需求"),{target:{value:firstText}});
  const start=screen.getByRole("button",{name:"开始对话"});
  await waitFor(()=>expect(start).toBeEnabled());
  fireEvent.click(start);
  await screen.findByRole("button",{name:"核对原创建请求"});
  expect(newChatPosts().map(x=>x.route)).toEqual(["conversation-create"]);
  view.unmount();
  return JSON.parse(sessionStorage.getItem(newChatSlot)!);
}

async function checkLostCreate(){
  const view=openNewChat();
  const check=await screen.findByRole("button",{name:"核对原创建请求"});
  await waitFor(()=>expect(check).toBeEnabled());
  expect(screen.getByLabelText("需求")).toHaveValue(firstText);
  fireEvent.click(check);
  return view;
}

it.each(["message","chat-turn-submit","store-route"])("checks a lost creation without dispatching the first %s", async route=>{
  const original=await loseCreateResponse(route,()=>({conversation:freshChat,replay:true}));
  await checkLostCreate();
  await waitFor(()=>expect(newChatPosts()).toHaveLength(2));
  expect(newChatPosts()[1]).toMatchObject({key:original.key,body:{...original.body,receiptOnly:true}});
  const resume=await screen.findByRole("button",{name:"继续发送原消息"});
  expect(newChatPosts().map(p=>p.route)).toEqual(["conversation-create","conversation-create"]);
  expect(fixture.push).not.toHaveBeenCalled();
  expect(screen.getByLabelText("需求")).toHaveValue(firstText);
  fireEvent.click(resume);
  await waitFor(()=>expect(fixture.push).toHaveBeenCalledWith(`/workbench/ai/chat/${conversationId}`));
  expect(newChatPosts()).toHaveLength(3);
  expect(newChatPosts()[2]).toMatchObject({route,key:original.firstPlain?.key??original.turnKey,body:{content:firstText}});
});

it("continues the original create and first message only after a confirmed missing receipt", async ()=>{
  const original=await loseCreateResponse("chat-turn-submit",()=>({conversation:null,replay:false,receiptOnly:true}));
  await checkLostCreate();
  const resume=await screen.findByRole("button",{name:"继续创建并发送原消息"});
  expect(newChatPosts()).toHaveLength(2);
  fireEvent.click(resume);
  await waitFor(()=>expect(fixture.push).toHaveBeenCalled());
  expect(newChatPosts()[2].body).toEqual(original.body);
  expect(newChatPosts()[2].key).toEqual(original.key);
  expect(newChatPosts()[3]).toMatchObject({route:"chat-turn-submit",key:original.turnKey,body:{content:firstText}});
});

it.each(["store-route","chat-turn-submit"])("retains the original %s without exposing or sending it under a different member",async route=>{
  const original=await loseCreateResponse(route,()=>({conversation:freshChat,replay:true}));
  fixture.context.effectiveMemberId="member-two";
  openNewChat();
  await screen.findByText(/原创建请求记录不可读取/);
  expect(screen.queryByDisplayValue(firstText)).toBeNull();
  expect(newChatPosts()).toHaveLength(1);
  expect(JSON.parse(sessionStorage.getItem(newChatSlot)!)).toEqual(original);
});

it.each(["missing","archived","different owner","mismatched replay"])("does not unlock creation or the first message on an unavailable receipt (%s)",async outcome=>{
  const original=await loseCreateResponse("message",()=>{
    if(outcome==="missing")throw new AIWorkbenchError("NOT_FOUND",undefined,false);
    if(outcome==="archived")return {conversation:{...freshChat,Archived:true},replay:true};
    if(outcome==="different owner")return {conversation:{...freshChat,Scope:{...freshChat.Scope,ActorID:"other"}},replay:true};
    return {conversation:freshChat,replay:false};
  });
  await checkLostCreate();
  await waitFor(()=>expect(screen.getByRole("button",{name:"核对原创建请求"})).toBeEnabled());
  expect(newChatPosts()).toHaveLength(2);
  expect(screen.queryByRole("button",{name:/继续创建|继续发送/})).toBeNull();
  expect(JSON.parse(sessionStorage.getItem(newChatSlot)!)).toEqual(original);
});

it("does not reuse a successful check after a reload or overwrite a changed creation",async()=>{
  const original=await loseCreateResponse("message",()=>({conversation:freshChat,replay:true}));
  const view=await checkLostCreate();
  await screen.findByRole("button",{name:"继续发送原消息"});
  view.unmount();
  await checkLostCreate();
  const resume=await screen.findByRole("button",{name:"继续发送原消息"});
  const changed=JSON.stringify({...original,key:operationId,draft:"另一条原消息"});
  sessionStorage.setItem(newChatSlot,changed);
  fireEvent.click(resume);
  expect(sessionStorage.getItem(newChatSlot)).toBe(changed);
  expect(newChatPosts().map(x=>x.route)).toEqual(Array(3).fill("conversation-create"));
});

it("blocks the first message after losing permission during a receipt check",async()=>{
  let complete!:()=>void;
  const receipt=new Promise<void>(resolve=>{complete=resolve});
  await loseCreateResponse("chat-turn-submit",async()=>{await receipt;return {conversation:freshChat,replay:true}});
  const view=await checkLostCreate();
  await waitFor(()=>expect(newChatPosts()).toHaveLength(2));
  fixture.context.effectiveOrganization.capabilities["workbench.chat.use"]=false;
  try {
    view.rerender(<QueryClientProvider client={client}><ChatPage mode="new"/></QueryClientProvider>);
    await act(async()=>{complete();await receipt});
    expect(screen.queryByRole("button",{name:"继续发送原消息"})).toBeNull();
    expect(newChatPosts()).toHaveLength(2);
    expect(JSON.parse(sessionStorage.getItem(newChatSlot)!)).not.toHaveProperty("conversationId");
  } finally {fixture.context.effectiveOrganization.capabilities["workbench.chat.use"]=true}
});

it("does not stage automatic project plan generation while checking a lost creation",async()=>{
  fixture.context.aiWorkbenchExecutionKind="product.content.localize";
  fixture.context.projectCenterAvailable=true;
  fixture.context.permissions.push("workbench.project.read","workbench.project.manage");
  let attempts=0;
  fixture.request.mockImplementation(async ({route})=>{
    if(route==="scope-options")return scopeOptions;
    if(route==="project-plan-readiness")return {available:true};
    if(route==="conversation-create"){
      if(!attempts++)throw new AIWorkbenchError("OUTCOME_UNKNOWN");
      return {conversation:freshChat,replay:true};
    }
    if(route==="conversation-read")return {conversation:freshChat,messages:[],proposals:[],before:""};
    if(route==="project-plan-list")return {plans:[],next:""};
    throw new AIWorkbenchError("OUTCOME_UNKNOWN");
  });
  const view=openNewChat();
  fireEvent.click(await screen.findByRole("button",{name:"发起项目"}));
  fireEvent.click(screen.getByRole("button",{name:/美国市场杯子选品项目/}));
  fireEvent.click(screen.getByRole("button",{name:"生成项目计划"}));
  fireEvent.click(await screen.findByRole("button",{name:"核对原创建请求"}));
  await waitFor(()=>expect(newChatPosts()).toHaveLength(2));
  const slot="shuomi-project-plan:"+JSON.stringify(["user-a","org-a","member-a",conversationId,null]);
  expect(sessionStorage.getItem(slot)).toBeNull();
  expect(fixture.push).not.toHaveBeenCalled();
  const original=JSON.parse(sessionStorage.getItem(newChatSlot)!);
  fireEvent.click(await screen.findByRole("button",{name:"继续生成原项目计划"}));
  await waitFor(()=>expect(fixture.push).toHaveBeenCalledWith(`/workbench/ai/chat/${conversationId}?projectPlan=1`));
  view.unmount();
  fixture.search.set("projectPlan","1");
  render(tree());
  await waitFor(()=>expect(newChatPosts()).toHaveLength(3));
  expect(newChatPosts()[2]).toMatchObject({route:"project-plan-generate",key:original.planGeneration.key,body:{requirement:original.draft}});
});

it("keeps the first Choice message on its original intent key when creating a conversation", async () => {
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  fixture.context.aiWorkbenchStoreChoiceSelected = true;
  fixture.context.aiWorkbenchChatTurnsReady = true;
  fixture.context.aiWorkbenchChatIntentReadiness = "AVAILABLE";
  let attempts = 0;
  fixture.request.mockImplementation(async ({route}) => {
    if (route === "scope-options") return scopeOptions;
    if (route === "conversation-create") return {conversation,replay:attempts>0};
    if (route === "store-route" && attempts++ > 0) return {state:"COMPLETE"};
    throw new AIWorkbenchError("OUTCOME_UNKNOWN");
  });
  render(<QueryClientProvider client={client}><ChatPage mode="new" /></QueryClientProvider>);
  await waitFor(() => expect(screen.getByLabelText("需求")).toBeEnabled());
  fireEvent.change(screen.getByLabelText("需求"), {target:{value:"我有几个店铺"}});
  fireEvent.click(screen.getByRole("button", {name:"开始对话"}));
  fireEvent.click(await screen.findByRole("button", {name:"核对原创建请求"}));
  await waitFor(() => expect(fixture.push).toHaveBeenCalledWith(`/workbench/ai/chat/${conversationId}`));
  const requests = fixture.request.mock.calls.map(([request]) => request);
  const intents = requests.filter(request => request.route === "store-route");
  expect(intents).toHaveLength(1);
  const slot="ai-workbench:pending-message-v2:"+JSON.stringify(["user-a","org-a",conversationId]);
  expect(JSON.parse(sessionStorage.getItem(slot)!)).toMatchObject({key:intents[0].key,route:"store-route",body:{content:"我有几个店铺"}});
  expect(sessionStorage.getItem(newChatSlot)).toBeNull();
  expect(requests.some(request => request.route === "chat-turn-submit")).toBe(false);
});

it("restores the first Choice draft after invalid output and allows a fresh send", async () => {
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  fixture.context.aiWorkbenchStoreChoiceSelected = true;
  const general = {...conversation, businessScope:{version:"workbench-scope-v1", kind:"general"}};
  let attempts = 0;
  fixture.request.mockImplementation(async ({route}) => {
    if (route === "scope-options") return scopeOptions;
    if (route === "conversation-create") return {conversation:general};
    if (route === "conversation-read") return {conversation:general, messages:[], proposals:[], before:""};
    if (route === "store-route") return {state:attempts++ === 0 ? "PLANNER_INVALID_OUTPUT" : "COMPLETE"};
    throw new Error("unexpected request");
  });
  render(<QueryClientProvider client={client}><ChatPage mode="new" /></QueryClientProvider>);
  await waitFor(() => expect(screen.getByLabelText("需求")).toBeEnabled());
  fireEvent.change(screen.getByLabelText("需求"), {target:{value:"我有几个店铺"}});
  fireEvent.click(screen.getByRole("button", {name:"开始对话"}));
  await waitFor(() => expect(fixture.push).toHaveBeenCalledWith(`/workbench/ai/chat/${conversationId}`));
  const pendingKey = `ai-workbench:pending-message-v2:${JSON.stringify(["user-a","org-a",conversationId])}`;
  expect(sessionStorage.getItem(pendingKey)).toBeNull();

  cleanup();
  render(tree());
  await waitFor(() => expect(screen.getByLabelText("需求")).toHaveValue("我有几个店铺"));
  const send = screen.getByRole("button", {name:"发送消息"});
  expect(send).toBeEnabled();
  fireEvent.change(screen.getByLabelText("需求"), {target:{value:"我有几个营业中的店铺"}});
  fireEvent.click(send);
  const requests = () => fixture.request.mock.calls.map(([request]) => request).filter(request => request.route === "store-route");
  await waitFor(() => expect(requests()).toHaveLength(2));
  const [first, second] = requests();
  expect(second.key).not.toBe(first.key);
  expect(second.body).toEqual({content:"我有几个营业中的店铺"});
});

it.each([false,true])("carries a selected store into the same new conversation without sending or querying business data (store routing %s)",async enabled=>{
  fixture.context.aiWorkbenchStoreChoiceSelected=enabled;
  fixture.context.aiWorkbenchChatTurnsReady=enabled;
  fixture.context.aiWorkbenchChatIntentReadiness=enabled?"AVAILABLE":"UNAVAILABLE";
  fixture.context.aiWorkbenchExecutionKind="product.content.localize";
  const storeId="22222222-2222-4222-8222-222222222222",confirmation="b".repeat(64);
  fixture.connection.mockResolvedValue({connectionStatus:"connected",version:2,observedAt:"2026-11-14T00:00:00Z"});
  fixture.request.mockImplementation(async ({route,path})=>{
   if(route==="scope-options"&&path.includes("kind=store"))return {options:[{scope:{version:"workbench-scope-v1",kind:"store",storeId},storeName:"测试店铺",confirmation}],next:"",incomplete:false};
   if(route==="scope-options")return scopeOptions;
   if(route==="conversation-create")return {conversation};
   throw new Error("unexpected request");
  });
  render(<QueryClientProvider client={client}><ChatPage mode="new" /></QueryClientProvider>);
  await waitFor(()=>expect(screen.getByLabelText("需求")).toBeEnabled());
  fireEvent.change(screen.getByLabelText("需求"),{target:{value:"请处理这家店"}});
  fireEvent.click(screen.getByRole("button",{name:"选择店铺"}));fireEvent.click(await screen.findByRole("button",{name:"测试店铺"}));
  fireEvent.click(screen.getByRole("button",{name:"确认关联"}));
  expect(screen.getByLabelText("需求")).toHaveValue("请处理这家店");
  expect(fixture.request.mock.calls.every(([v])=>["scope-options","image-question-readiness"].includes(v.route))).toBe(true);
  expect(screen.getByText(/进入对话后.*发送/)).toBeVisible();
  expect(screen.queryByRole("button",{name:"开始对话"})).toBeNull();
  fireEvent.click(screen.getByRole("button",{name:"进入对话，保留草稿"}));await waitFor(()=>expect(fixture.push).toHaveBeenCalled());
  expect(JSON.parse(sessionStorage.getItem(`ai-workbench:store-choice:${JSON.stringify(["user-a","org-a",`conversation:${conversationId}`])}`)!)).toEqual({kind:"store",storeId,scopeConfirmation:confirmation,connectionVersion:2});
  expect(fixture.request.mock.calls.every(([v])=>["scope-options","image-question-readiness"].includes(v.route)||v.route==="conversation-create")).toBe(true);
});

it("restores the unsent input after an unknown create and hands it to the same conversation", async () => {
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  let attempts = 0;
  fixture.request.mockImplementation(async ({ route }) => {
    if(route === "scope-options") return scopeOptions;
    if(route === "conversation-read") return {conversation:{...conversation,businessScope:scopeOptions.options[0].scope},plainReplyAvailable:false,messages:[],proposals:[],before:""};
    if(route === "conversation-create") { if(attempts++ === 0) throw new AIWorkbenchError("OUTCOME_UNKNOWN"); return {conversation:freshChat,replay:true}; }
    throw new Error("unexpected request");
  });
  render(<QueryClientProvider client={client}><ChatPage mode="new" /></QueryClientProvider>);
  await waitFor(()=>expect(screen.getByLabelText("需求")).toBeEnabled());
  fireEvent.change(screen.getByLabelText("需求"),{target:{value:"请整理商品描述"}});
  await waitFor(()=>expect(screen.getByRole("button",{name:"开始对话"})).toBeEnabled());
  fireEvent.click(screen.getByRole("button",{name:"开始对话"}));
  await screen.findByRole("button",{name:"核对原创建请求"});
  expect(screen.getByLabelText("需求")).toHaveValue("请整理商品描述");
  fireEvent.click(screen.getByRole("button",{name:"核对原创建请求"}));
  fireEvent.click(await screen.findByRole("button",{name:"继续发送原消息"}));
  await waitFor(()=>expect(fixture.push).toHaveBeenCalled());
  const creates=fixture.request.mock.calls.map(([input])=>input).filter(input=>input.route==="conversation-create");
  expect(creates[1].key).toBe(creates[0].key);
  cleanup(); render(tree());
  await waitFor(()=>expect(screen.getByLabelText("需求")).toHaveValue("请整理商品描述"));
  expect(fixture.request.mock.calls.every(([input])=>input.route!=="message")).toBe(true);
});

it.each(["project", "store"] as const)("uses only the authorized %s background without auto-sending", async kind => {
  fixture.context.aiWorkbenchExecutionKind="product.content.localize";
  const field=kind==="project"?"projectId":"storeId", value="fixture-one";
  fixture.search.set(field,value);
  const selection=kind==="project"?{kind,projectId:value}:{kind,storeId:value};
  fixture.request.mockImplementation(async ({route})=>route==="scope-options"?{options:[{scope:{version:"workbench-scope-v1",...selection},confirmation:scopeConfirmation,...(kind==="project"?{projectName:"测试项目",storeName:"关联店铺"}:{storeName:"测试店铺"})}],next:"",incomplete:false}:route==="conversation-create"?{conversation}:Promise.reject(new Error("unexpected request")));
  render(<QueryClientProvider client={client}><ChatPage mode="new" /></QueryClientProvider>);
  await waitFor(()=>expect(screen.getByLabelText("需求")).toBeEnabled());
  fireEvent.change(screen.getByLabelText("需求"),{target:{value:"请整理商品资料"}});
  await screen.findByText(kind==="project"?"工作背景：测试项目 · 关联店铺":"工作背景：测试店铺");
  fireEvent.click(screen.getByRole("button",{name:"开始对话"}));
  await waitFor(()=>expect(fixture.push).toHaveBeenCalled());
  const calls=fixture.request.mock.calls.map(([input])=>input);
  expect(calls.find(input=>input.route==="scope-options").path).toContain(`${field}=${value}`);
  expect(calls.find(input=>input.route==="conversation-create").body).toEqual({scopeSelection:selection,scopeConfirmation});
  expect(calls.every(input=>input.route!=="message")).toBe(true);
  fixture.search.delete(field);
});

it("keeps the input editable and does not create when browser storage fails", async () => {
  fixture.context.aiWorkbenchExecutionKind="product.content.localize";
  fixture.request.mockImplementation(async ({route})=>route==="scope-options"?scopeOptions:Promise.reject(new Error("unexpected request")));
  render(<QueryClientProvider client={client}><ChatPage mode="new" /></QueryClientProvider>);
  await waitFor(()=>expect(screen.getByLabelText("需求")).toBeEnabled());
  fireEvent.change(screen.getByLabelText("需求"),{target:{value:"保留的文字"}});
  await waitFor(()=>expect(screen.getByRole("button",{name:"开始对话"})).toBeEnabled());
  const original=Storage.prototype.setItem;
  const storage=vi.spyOn(Storage.prototype,"setItem").mockImplementation(function(this:Storage,key,value){if(key.includes("pending-create"))throw new Error("storage unavailable");return original.call(this,key,value);});
  fireEvent.click(screen.getByRole("button",{name:"开始对话"}));
  expect(await screen.findByText(/无法保存待恢复的请求/)).toBeVisible();
  expect(screen.getByLabelText("需求")).toHaveValue("保留的文字");
  expect(screen.getByLabelText("需求")).toBeEnabled();
  expect(fixture.request.mock.calls.every(([input])=>input.route!=="conversation-create"&&input.route!=="message")).toBe(true);
  storage.mockRestore();
});

it.each(["message", "project plan"] as const)("prepares an empty Qwen trial conversation with a pending %s", async (pendingKind) => {
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  fixture.context.aiWorkbenchChatTurnsReady = true;
  fixture.context.aiWorkbenchChatIntentReadiness = "AVAILABLE";
  const ordinarySlot = 'ai-workbench:pending-create-v2:["user-a","org-a"]';
  const intentKey = "faa2979d-a722-4c33-b943-2cbc631d57c5";
  const pendingCreate = JSON.stringify({key: operationId, ...(pendingKind === "message" ? {turnKey: intentKey}
    : {planGeneration: {key: intentKey, member: "member-a"}}),
    owner: {userId: "user-a", organizationId: "org-a"}, context: "general", draft: "原待确认消息",
    body: {scopeSelection: {kind: "general"}, scopeConfirmation}});
  sessionStorage.setItem(ordinarySlot, pendingCreate);
  fixture.request.mockImplementation(async ({route}) => {
    if (route === "scope-options") return scopeOptions;
    if (route === "conversation-create") return {conversation};
    throw new Error("unexpected request");
  });
  const page = () => <QueryClientProvider client={client}><ChatPage mode="new" /></QueryClientProvider>;
  const view = render(page());
  await screen.findByRole("button", {name: "核对原创建请求"});
  fixture.search.set("prepareShortDescriptionPilot", "1");
  view.rerender(page());
  const create = await screen.findByRole("button", {name: "创建空会话"});
  await waitFor(() => expect(create).toBeEnabled());
  fireEvent.click(create);
  await waitFor(() => expect(fixture.push).toHaveBeenCalledWith("/workbench/ai/chat/" + conversationId));
  expect(fixture.request.mock.calls.find(([input]) => input.route === "conversation-create")?.[0].body)
    .toEqual({scopeSelection: {kind: "general"}, scopeConfirmation});
  expect(fixture.request.mock.calls.every(([input]) => !["message", "chat-turn-submit", "store-route", "project-plan-generate"].includes(input.route))).toBe(true);
  expect(sessionStorage.getItem(ordinarySlot)).toBe(pendingCreate);
});

it("retries an existing pre-update create with the original key", async () => {
  fixture.context.aiWorkbenchExecutionKind="product.content.localize";
  const body={scopeSelection:{kind:"general"},scopeConfirmation};
  sessionStorage.setItem("ai-workbench:pending-create:user-a:org-a",JSON.stringify({key:operationId,body}));
  fixture.request.mockImplementation(async ({route})=>route==="scope-options"?scopeOptions:route==="conversation-create"?{conversation,replay:true}:Promise.reject(new Error("unexpected request")));
  render(<QueryClientProvider client={client}><ChatPage mode="new" /></QueryClientProvider>);
  const button=await screen.findByRole("button",{name:"核对原创建请求"});
  await waitFor(()=>expect(button).toBeEnabled()); fireEvent.click(button);
  await waitFor(()=>expect(fixture.push).toHaveBeenCalled());
  expect(fixture.request.mock.calls.find(([input])=>input.route==="conversation-create")?.[0]).toMatchObject({key:operationId,body});
});

it("fails closed on an unreadable pending create record", async () => {
  fixture.context.aiWorkbenchExecutionKind="product.content.localize";
  sessionStorage.setItem("ai-workbench:pending-create:user-a:org-a","{");
  fixture.request.mockImplementation(async ({route})=>route==="scope-options"?scopeOptions:Promise.reject(new Error("unexpected request")));
  render(<QueryClientProvider client={client}><ChatPage mode="new" /></QueryClientProvider>);
  await screen.findByText(/原创建请求记录不可读取/);
  fireEvent.change(screen.getByLabelText("需求"),{target:{value:"保留需求"}});
  expect(screen.getByRole("button",{name:"开始对话"})).toBeDisabled();
  expect(sessionStorage.getItem("ai-workbench:pending-create:user-a:org-a")).toBe("{");
  expect(fixture.request.mock.calls.every(([input])=>input.route!=="conversation-create")).toBe(true);
});

it("does not expose an ambiguous legacy pending record across colliding identities", async () => {
  fixture.context.aiWorkbenchExecutionKind="product.content.localize";
  fixture.context.user.id="u"; fixture.context.effectiveOrganization.id="o:x";
  sessionStorage.setItem("ai-workbench:pending-create:u:o:x",JSON.stringify({key:operationId,body:{scopeSelection:{kind:"general"},scopeConfirmation},draft:"别人的私密需求",context:"general"}));
  fixture.request.mockImplementation(async ({route})=>route==="scope-options"?scopeOptions:Promise.reject(new Error("unexpected request")));
  render(<QueryClientProvider client={client}><ChatPage mode="new" /></QueryClientProvider>);
  await screen.findByText(/身份无法确认/);
  expect(screen.queryByDisplayValue("别人的私密需求")).toBeNull();
  expect(screen.getByRole("button",{name:"开始对话"})).toBeDisabled();
});

it.each([{ActorID:"user-b",OrganizationID:"org-a"},{ActorID:"user-a",OrganizationID:"org-b"}])("rejects a conversation returned for a different identity %j",async Scope=>{
  fixture.request.mockImplementation(async ({route})=>route==="conversation-read"?{conversation:{...conversation,Scope,Title:"Other conversation"},messages:[],proposals:[],before:""}:Promise.reject(new Error("unexpected request")));
  render(tree());
  expect(await screen.findByText(/会话不可用/)).toBeVisible();
  expect(screen.queryByText("Other conversation")).toBeNull();
});

it("does not reveal an ambiguous old pending message to a colliding identity", async () => {
  fixture.context.aiWorkbenchExecutionKind="product.content.localize";
  fixture.context.user.id="u";fixture.context.effectiveOrganization.id="o:x";
  sessionStorage.setItem(`ai-workbench:pending-message:u:o:x:${conversationId}`,JSON.stringify({key:operationId,body:{content:"私密旧消息",operationId,targetPlatform:"shein"}}));
  fixture.request.mockImplementation(async ({route})=>route==="conversation-read"?{conversation:{...conversation,Scope:{OrganizationID:"o:x",ActorID:"u"}},messages:[],proposals:[],before:""}:Promise.reject(new Error("unexpected request")));
  render(tree());await screen.findByText(/原消息恢复记录不可读取或身份无法确认/);
  expect(screen.queryByDisplayValue("私密旧消息")).toBeNull();
  expect(fixture.request.mock.calls.every(([input])=>input.route!=="message")).toBe(true);
});

it("preserves a newer unsent draft when an older pending message completes", async () => {
  fixture.context.aiWorkbenchExecutionKind="product.content.localize";
  const draftKey=`ai-workbench:conversation-draft:${JSON.stringify(["user-a","org-a",conversationId])}`;
  sessionStorage.setItem(draftKey,JSON.stringify({id:conversationId,text:"新草稿 Y"}));
  sessionStorage.setItem(`ai-workbench:pending-message:user-a:org-a:${conversationId}`,JSON.stringify({key:operationId,body:{content:"旧消息 X",taskSelection:{subject:{kind:"own_product",id:operationId,catalogVersion:"3",publicationId:"effective-publication"},capability:"product.content.localize",parameters:{targetLanguage:"en-US",description:true}}}}));
  fixture.request.mockImplementation(async ({route})=>route==="conversation-read"?{conversation,messages:[],proposals:[],before:""}:route==="message"?{state:"COMPLETE"}:Promise.reject(new Error("unexpected request")));
  render(tree());
  const button=await screen.findByRole("button",{name:"重试同一消息"});
  await waitFor(()=>expect(button).toBeEnabled());
  fireEvent.click(button);
  await waitFor(()=>expect(fixture.request.mock.calls.filter(([request])=>request.route==="message")).toHaveLength(1));
  await screen.findByText("新草稿 Y");
  const restoreDraft=screen.getByRole("button",{name:"使用保留的需求"});
  await waitFor(()=>expect(restoreDraft).toBeEnabled());
  fireEvent.click(restoreDraft);
  expect(screen.getByLabelText("需求")).toHaveValue("新草稿 Y");
  expect(JSON.parse(sessionStorage.getItem(draftKey)!).text).toBe("新草稿 Y");
});

it("restores a deferred skill revision together with the retained requirement", async () => {
  fixture.context.aiWorkbenchChatTurnsReady = true;
  const scopeKey = JSON.stringify(["user-a","org-a",conversationId]);
  const snapshot = {name:"title",displayName:"标题",description:"整理",instructions:"人工编辑的草稿"};
  const skillRevision = {skill:{version:2,digest:"a".repeat(64)},revision:{root:operationId,baseRevision:operationId,snapshot}};
  sessionStorage.setItem("ai-workbench:conversation-draft:"+scopeKey,JSON.stringify({id:conversationId,text:"继续修改",skillRevision}));
  sessionStorage.setItem("ai-workbench:resolved-draft:"+scopeKey,JSON.stringify({id:operationId,text:""}));
  fixture.request.mockImplementation(async ({route}) => {
    if(route==="conversation-read")return {conversation:{...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}},messages:[],proposals:[],before:""};
    throw new AIWorkbenchError("OUTCOME_UNKNOWN");
  });
  render(tree());
  fireEvent.click(await screen.findByRole("button",{name:"使用保留的需求"}));
  expect(screen.getByLabelText("需求")).toHaveValue("继续修改");
  fireEvent.click(screen.getByText("编辑保留的技能草稿"));
  expect(screen.getByLabelText("正文")).toHaveValue(snapshot.instructions);
});

it.each(["COMPLETE","FAILED_BEFORE_DISPATCH","PLANNER_INVALID_OUTPUT","PLANNER_UNKNOWN"] as const)("keeps a separate same-text draft after pending message ends as %s", async state => {
  fixture.context.aiWorkbenchExecutionKind="product.content.localize";
  const key=`ai-workbench:conversation-draft:${JSON.stringify(["user-a","org-a",conversationId])}`;
  sessionStorage.setItem(key,JSON.stringify({id:conversationId,text:"相同内容"}));
  sessionStorage.setItem(`ai-workbench:pending-message:user-a:org-a:${conversationId}`,JSON.stringify({key:operationId,body:{content:"相同内容",taskSelection:{subject:{kind:"own_product",id:operationId,catalogVersion:"3",publicationId:"effective-publication"},capability:"product.content.localize",parameters:{targetLanguage:"en-US",description:true}}}}));
  fixture.request.mockImplementation(async ({route})=>route==="conversation-read"?{conversation,messages:[],proposals:[],before:""}:route==="message"?{state}:Promise.reject(new Error("unexpected request")));
  render(tree()); const retry=await screen.findByRole("button",{name:"重试同一消息"});
  await waitFor(()=>expect(retry).toBeEnabled()); fireEvent.click(retry);
  await waitFor(()=>expect(screen.queryByRole("button",{name:"重试同一消息"})).toBeNull());
  expect(JSON.parse(sessionStorage.getItem(key)!).id).toBe(conversationId);
  if(state!=="COMPLETE"){
    fireEvent.change(screen.getByLabelText("需求"),{target:{value:"旧需求的修改"}});
    cleanup(); render(tree());
    await waitFor(()=>expect(screen.getByLabelText("需求")).toHaveValue("旧需求的修改"));
    expect(screen.getByText("相同内容")).toBeVisible();
  }
});

it.each(["INVALID_REQUEST","PROPOSAL_STALE"] as const)("preserves both drafts after the old message is explicitly rejected with %s", async code => {
  fixture.context.aiWorkbenchExecutionKind="product.content.localize";
  const key=`ai-workbench:conversation-draft:${JSON.stringify(["user-a","org-a",conversationId])}`;
  sessionStorage.setItem(key,JSON.stringify({id:conversationId,text:"相同内容"}));
  sessionStorage.setItem(`ai-workbench:pending-message:user-a:org-a:${conversationId}`,JSON.stringify({key:operationId,body:{content:"相同内容",taskSelection:{subject:{kind:"own_product",id:operationId,catalogVersion:"3",publicationId:"effective-publication"},capability:"product.content.localize",parameters:{targetLanguage:"en-US",description:true}}}}));
  fixture.request.mockImplementation(async ({route})=>route==="conversation-read"?{conversation,messages:[],proposals:[],before:""}:Promise.reject(new AIWorkbenchError(code,false)));
  render(tree()); const retry=await screen.findByRole("button",{name:"重试同一消息"});
  await waitFor(()=>expect(retry).toBeEnabled()); fireEvent.click(retry);
  await waitFor(()=>expect(screen.queryByRole("button",{name:"重试同一消息"})).toBeNull());
  fireEvent.change(screen.getByLabelText("需求"),{target:{value:"修改旧需求"}});
  cleanup(); render(tree());
  await waitFor(()=>expect(screen.getByLabelText("需求")).toHaveValue("修改旧需求"));
  expect(screen.getByText("相同内容")).toBeVisible();
  expect(JSON.parse(sessionStorage.getItem(key)!).id).toBe(conversationId);
});

it("keeps the original message key when completed draft cleanup fails", async () => {
  fixture.context.aiWorkbenchExecutionKind="product.content.localize";
  const draftKey=`ai-workbench:conversation-draft:${JSON.stringify(["user-a","org-a",conversationId])}`;
  const pendingKey=`ai-workbench:pending-message-v2:${JSON.stringify(["user-a","org-a",conversationId])}`;
  sessionStorage.setItem(draftKey,JSON.stringify({id:operationId,text:"待核对文字"}));
  sessionStorage.setItem(pendingKey,JSON.stringify({key:conversationId,owner:{userId:"user-a",organizationId:"org-a"},conversationId,draftId:operationId,draftSlot:"handoff",body:{content:"待核对文字",taskSelection:{subject:{kind:"own_product",id:operationId,catalogVersion:"3",publicationId:"effective-publication"},capability:"product.content.localize",parameters:{targetLanguage:"en-US",description:true}}}}));
  fixture.request.mockImplementation(async ({route})=>route==="conversation-read"?{conversation,messages:[],proposals:[],before:""}:route==="message"?{state:"COMPLETE"}:Promise.reject(new Error("unexpected request")));
  render(tree()); const original=Storage.prototype.removeItem;
  const storage=vi.spyOn(Storage.prototype,"removeItem").mockImplementation(function(this:Storage,k){if(k===draftKey)throw new Error("unavailable");return original.call(this,k);});
  const button=await screen.findByRole("button",{name:"重试同一消息"});await waitFor(()=>expect(button).toBeEnabled());fireEvent.click(button);
  await screen.findByText(/无法完成草稿清理/);
  expect(JSON.parse(sessionStorage.getItem(pendingKey)!).key).toBe(conversationId);
  storage.mockRestore();cleanup();render(tree());
  expect(await screen.findByRole("button",{name:"重试同一消息"})).toBeVisible();
});

it("blocks retry while draft storage cannot be read and keeps the original message", async () => {
  fixture.context.aiWorkbenchExecutionKind="product.content.localize";
  const key=`ai-workbench:pending-message:user-a:org-a:${conversationId}`;
  const draftKey=`ai-workbench:conversation-draft:${JSON.stringify(["user-a","org-a",conversationId])}`;
  sessionStorage.setItem(key,JSON.stringify({key:operationId,body:{content:"旧需求",taskSelection:{subject:{kind:"own_product",id:operationId,catalogVersion:"3",publicationId:"effective-publication"},capability:"product.content.localize",parameters:{targetLanguage:"en-US",description:true}}}}));
  fixture.request.mockImplementation(async ({route})=>route==="conversation-read"?{conversation,messages:[],proposals:[],before:""}:Promise.reject(new Error("unexpected request")));
  const original=Storage.prototype.getItem;
  const storage=vi.spyOn(Storage.prototype,"getItem").mockImplementation(function(this:Storage,k){if(k===draftKey)throw new Error("unavailable");return original.call(this,k);});
  render(tree());await screen.findByText(/本地草稿不可读取/);
  expect(screen.getByRole("button",{name:"重试同一消息"})).toBeDisabled();
  expect(sessionStorage.getItem(key)).not.toBeNull(); storage.mockRestore();
  fireEvent.click(screen.getByRole("button",{name:"重新读取草稿"}));
  await waitFor(()=>expect(screen.getByRole("button",{name:"重试同一消息"})).toBeEnabled());
  expect(fixture.request.mock.calls.every(([input])=>input.route!=="message")).toBe(true);
});

it("does not permit editing until an unreadable existing draft is recovered", async () => {
  fixture.context.aiWorkbenchExecutionKind="product.content.localize";
  const key=`ai-workbench:conversation-draft:${JSON.stringify(["user-a","org-a",conversationId])}`;
  sessionStorage.setItem(key,JSON.stringify({id:operationId,text:"保留的 Y"}));
  fixture.request.mockImplementation(async ({route})=>route==="conversation-read"?{conversation,messages:[],proposals:[],before:""}:Promise.reject(new Error("unexpected request")));
  const original=Storage.prototype.getItem;
  const storage=vi.spyOn(Storage.prototype,"getItem").mockImplementation(function(this:Storage,k){if(k===key)throw new Error("unavailable");return original.call(this,k);});
  render(tree());await screen.findByText(/本地草稿不可读取/);
  expect(screen.getByLabelText("需求")).toBeDisabled();storage.mockRestore();
  fireEvent.click(screen.getByRole("button",{name:"重新读取草稿"}));
  await waitFor(()=>expect(screen.getByLabelText("需求")).toHaveValue("保留的 Y"));
  expect(screen.getByLabelText("需求")).toBeEnabled();
  expect(JSON.parse(sessionStorage.getItem(key)!).text).toBe("保留的 Y");
});

it.each(["FAILED_BEFORE_DISPATCH","PLANNER_INVALID_OUTPUT","PLANNER_UNKNOWN"] as const)("retains an old pending input after %s and refresh", async state => {
  fixture.context.aiWorkbenchExecutionKind="product.content.localize";
  sessionStorage.setItem(`ai-workbench:pending-message:user-a:org-a:${conversationId}`,JSON.stringify({key:operationId,body:{content:"旧需求",taskSelection:{subject:{kind:"own_product",id:operationId,catalogVersion:"3",publicationId:"effective-publication"},capability:"product.content.localize",parameters:{targetLanguage:"en-US",description:true}}}}));
  fixture.request.mockImplementation(async ({route})=>route==="conversation-read"?{conversation,messages:[],proposals:[],before:""}:route==="message"?{state}:Promise.reject(new Error("unexpected request")));
  render(tree());const button=await screen.findByRole("button",{name:"重试同一消息"});await waitFor(()=>expect(button).toBeEnabled());fireEvent.click(button);
  await waitFor(()=>expect(screen.queryByRole("button",{name:"重试同一消息"})).toBeNull());
  cleanup();render(tree());await waitFor(()=>expect(screen.getByLabelText("需求")).toHaveValue("旧需求"));
});

it("does not reveal a stored project name after its scope becomes unreadable", async () => {
  fixture.context.aiWorkbenchExecutionKind="product.content.localize";
  fixture.search.set("projectId","fixture-one");
  sessionStorage.setItem(`ai-workbench:pending-create-v2:${JSON.stringify(["user-a","org-a"])}`,JSON.stringify({key:operationId,body:{scopeSelection:{kind:"project",projectId:"fixture-one"},scopeConfirmation},draft:"尚未发送",context:"project:fixture-one",owner:{userId:"user-a",organizationId:"org-a"},background:"保密项目名称"}));
  fixture.request.mockRejectedValue(new AIWorkbenchError("FORBIDDEN"));
  render(<QueryClientProvider client={client}><ChatPage mode="new" /></QueryClientProvider>);
  await screen.findByText(/工作背景暂不可用/);
  expect(screen.queryByText(/保密项目名称/)).toBeNull();
  expect(screen.getByText(/原请求待核对/)).toBeVisible();
  fixture.search.delete("projectId");
});

it("warns if editing a handed-off draft cannot be stored", async () => {
  fixture.context.aiWorkbenchExecutionKind="product.content.localize";
  const key=`ai-workbench:conversation-draft:${JSON.stringify(["user-a","org-a",conversationId])}`;
  sessionStorage.setItem(key,JSON.stringify({id:operationId,text:"原草稿"}));
  fixture.request.mockImplementation(async ({route})=>route==="conversation-read"?{conversation,messages:[],proposals:[],before:""}:Promise.reject(new Error("unexpected request")));
  render(tree()); await waitFor(()=>expect(screen.getByLabelText("需求")).toHaveValue("原草稿"));
  const original=Storage.prototype.setItem;
  const storage=vi.spyOn(Storage.prototype,"setItem").mockImplementation(function(this:Storage,k,v){if(k===key)throw new Error("quota");return original.call(this,k,v);});
  fireEvent.change(screen.getByLabelText("需求"),{target:{value:"修改后的草稿"}});
  expect(screen.getByText(/刷新会丢失修改/)).toBeVisible();
  expect(screen.getByLabelText("需求")).toHaveValue("修改后的草稿");
  expect(JSON.parse(sessionStorage.getItem(key)!).text).toBe("原草稿"); storage.mockRestore();
});

beforeEach(() => {
  fixture.context.user.id="user-a";
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  fixture.context.effectiveOrganization = { id: "org-a", capabilities: { "workbench.chat.use": true } };
  fixture.context.roles = ["listingkit_operator"]; fixture.context.permissions = ["product_sourcing.write","local_agent.write","listingkit.image_agent.read","listingkit.image_agent.write","workbench.agent.read","workbench.agent.use","workbench.chat.read","workbench.chat.use","workbench.task.read","workbench.knowledge.read","workbench.store.read","workbench.store.create","workbench.store.update","workbench.store.lifecycle","workbench.source_account.read","workbench.source_account.manage","workbench.organization_member.read","workbench.commercial.read"];
  fixture.context.isSwitching = false;
  fixture.context.projectCenterAvailable = false;
  fixture.context.marketResearchAvailable = false;
  fixture.projectRequest.mockReset();
  fixture.skillRequest.mockReset().mockResolvedValue({items:[]});
  fixture.context.aiWorkbenchAvailable = true;
  fixture.context.aiWorkbenchGeneralComposeAvailable=false;
  fixture.context.aiWorkbenchCommerceRouteState=undefined;
  fixture.context.effectiveMemberId = "member-a";
  fixture.context.aiWorkbenchExecutionKind=undefined;fixture.context.aiWorkbenchExecutionReadiness="AVAILABLE";
  fixture.context.aiWorkbenchPlanningReadiness = "AVAILABLE";
  fixture.context.aiWorkbenchStoreRouteReadiness = "AVAILABLE";
  fixture.context.aiWorkbenchStoreChoiceSelected = false;
  fixture.context.aiWorkbenchChatIntentReadiness="UNAVAILABLE";fixture.context.aiWorkbenchChatTurnsReady=false;
  fixture.context.aiWorkbenchTitleReadiness = "AVAILABLE";
  fixture.request.mockReset(); fixture.push.mockReset(); fixture.templates.mockReset();fixture.knowledge.mockReset();fixture.connection.mockReset();sessionStorage.clear();
  fixture.templates.mockResolvedValue({items:[],nextCursor:""});
  fixture.knowledge.mockResolvedValue({items:[],pagination:{page:1,pageSize:100,total:0}});
  fixture.request.mockImplementation(async ({ route }) => {
    if (route === "conversation-read") return { conversation, messages: [], proposals: [], before: "" };
    throw new AIWorkbenchError("OUTCOME_UNKNOWN");
  });
});
afterEach(() => { cleanup(); client.clear(); sessionStorage.clear(); localStorage.clear(); fixture.search = new URLSearchParams(); });
it("opens the Chat composer directly and preserves the draft when expanding it", async () => {
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  fixture.request.mockResolvedValue(scopeOptions);
  render(<QueryClientProvider client={client}><ChatLanding /></QueryClientProvider>);
  expect(screen.getByRole("heading", { level: 1, name: "硕米Chat" })).toBeVisible();
  const panel = screen.getByRole("region", { name: "有什么想交给硕米？" });
  expect(within(panel).getByRole("navigation", { name: "会话视图" })).toBeVisible();
  const input = within(panel).getByLabelText("需求");
  await waitFor(() => expect(input).toBeEnabled());
  expect(screen.getByRole("complementary", { name: "工作方式与示例" })).toBeVisible();
  fireEvent.change(input, { target: { value: "保留这份需求" } });
  fireEvent.click(within(panel).getByRole("button", { name: "展开会话" }));
  expect(screen.queryByRole("complementary", { name: "工作方式与示例" })).toBeNull();
  expect(input).toHaveValue("保留这份需求");
  fireEvent.click(within(panel).getByRole("button", { name: "恢复布局" }));
  expect(screen.getByRole("complementary", { name: "工作方式与示例" })).toBeVisible();
  expect(input).toHaveValue("保留这份需求");
  expect(fixture.request.mock.calls.some(([request]) => request.method === "POST")).toBe(false);
});

it("keeps the Chat composer read-only for someone who can manage projects but cannot use Chat", async () => {
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  fixture.context.projectCenterAvailable = true;
  fixture.context.permissions = ["workbench.chat.read", "workbench.project.read", "workbench.project.manage"];
  fixture.context.effectiveOrganization.capabilities["workbench.chat.use"] = false;
  fixture.request.mockResolvedValue(scopeOptions);
  render(<QueryClientProvider client={client}><ChatLanding /></QueryClientProvider>);
  expect(await screen.findByText("当前企业仅可查看已有会话。")).toBeVisible();
  expect(screen.queryByRole("textbox", { name: "需求" })).toBeNull();
  expect(screen.queryByRole("button", { name: "选择店铺" })).toBeNull();
  expect(screen.getByRole("link", { name: "最近会话" })).toHaveAttribute("href", "/workbench/ai/chat/recent");
});

it("preserves a valid acquisition context across conversation view links", () => {
  fixture.search.set("operationId",operationId);
  render(<QueryClientProvider client={client}><ChatPage mode="new" /></QueryClientProvider>);
  const nav=within(screen.getByRole("navigation",{name:"会话视图"}));
  for(const [view,label] of [["new","新建会话"],["recent","最近会话"],["saved","收藏会话"],["archived","归档会话"]]) expect(nav.getByRole("link",{name:label})).toHaveAttribute("href",`/workbench/ai/chat/${view}?operationId=${operationId}`);
  fixture.search.delete("operationId");
});
it.each(["new", "recent", "saved", "archived"] as const)("provides all conversation views from %s", mode => {
  fixture.request.mockImplementation(async ({ route }) => route === "conversation-list" ? {conversations:[],next:""} : route === "scope-options" ? scopeOptions : Promise.reject(new AIWorkbenchError("INVALID_REQUEST")));
  render(<QueryClientProvider client={client}><ChatPage mode={mode} /></QueryClientProvider>);
  const title = { new: "硕米Chat", recent: "最近会话", saved: "收藏会话", archived: "归档会话" }[mode];
  expect(screen.getByRole("heading", {level: 1, name: title})).toBeVisible();
  const breadcrumb = within(screen.getByRole("navigation", {name: "面包屑"}));
  if (mode !== "new") {
    expect(breadcrumb.getByRole("link", {name: "硕米Chat"})).toHaveAttribute("href", "/workbench/ai/chat");
    expect(breadcrumb.getByText(title)).toHaveAttribute("aria-current", "page");
    expect(screen.queryByRole("heading", {level: 2, name: title})).not.toBeInTheDocument();
  }
  const nav = screen.getByRole("navigation", {name:"会话视图"});
  for (const [view,label] of [["new","新建会话"],["recent","最近会话"],["saved","收藏会话"],["archived","归档会话"]]) {
    const link=within(nav).getByRole("link",{name:label});
    expect(link).toHaveAttribute("href",`/workbench/ai/chat/${view}`);
    if (mode===view) expect(link).toHaveAttribute("aria-current","page");
    else expect(link).not.toHaveAttribute("aria-current");
  }
  expect(fixture.request.mock.calls.every(([input]) => input.route !== "conversation-create")).toBe(true);
});
it("keeps new conversation creation separate from the history list", async () => {
  fixture.request.mockImplementation(async ({ route }) => {
    if (route === "conversation-list") return { conversations: [{ ...conversation, Title: "已有讨论" }], next: "" };
    if (route === "scope-options") return scopeOptions;
    if (route === "conversation-create") return { conversation };
    throw new AIWorkbenchError("INVALID_REQUEST");
  });
  render(<QueryClientProvider client={client}><ChatPage mode="new" /></QueryClientProvider>);
  expect(screen.getByRole("heading", { name: "有什么想交给硕米？" })).toBeVisible();
  expect(screen.queryByText(/开始商品任务会话/)).not.toBeInTheDocument();
  expect(screen.queryByRole("region", { name: "会话列表" })).toBeNull();
  await selectGeneralScope();
  expect(fixture.request.mock.calls.every(([input])=>["scope-options","image-question-readiness"].includes(input.route))).toBe(true);
  fireEvent.click(screen.getByRole("button", { name: "新建会话" }));
  await waitFor(() => expect(fixture.push).toHaveBeenCalled());
  expect(fixture.request.mock.calls.map(([input]) => input.route).filter(route=>route!=="image-question-readiness")).toEqual(["scope-options", "conversation-create"]);
  expect(fixture.request.mock.calls.at(-1)?.[0].body).toEqual({scopeSelection:{kind:"general"},scopeConfirmation});
});

it("unlocks selection after proof that an unavailable scope never created a conversation", async () => {
  const post = vi.fn().mockRejectedValueOnce(new AIWorkbenchError("NOT_FOUND", undefined, false)).mockResolvedValue({conversation});
  fixture.request.mockImplementation(async input => ["scope-options","image-question-readiness"].includes(input.route) ? scopeOptions : post(input));
  render(<QueryClientProvider client={client}><ChatPage mode="new" /></QueryClientProvider>);
  await selectGeneralScope();
  fireEvent.click(screen.getByRole("button",{name:"新建会话"}));
  await waitFor(()=>expect(post).toHaveBeenCalledTimes(1));
  await waitFor(()=>expect(screen.getByLabelText("范围类型")).toBeEnabled());
  await selectGeneralScope();
  fireEvent.click(screen.getByRole("button",{name:"新建会话"}));
  await waitFor(()=>expect(fixture.push).toHaveBeenCalled());
  expect(post.mock.calls[1][0].key).not.toEqual(post.mock.calls[0][0].key);
});

it("keeps the exact create payload when the outcome is unknown", async () => {
  const post = vi.fn().mockRejectedValueOnce(new AIWorkbenchError("OUTCOME_UNKNOWN")).mockResolvedValue({conversation,replay:true});
  fixture.request.mockImplementation(async input => ["scope-options","image-question-readiness"].includes(input.route) ? scopeOptions : post(input));
  render(<QueryClientProvider client={client}><ChatPage mode="new" /></QueryClientProvider>);
  await selectGeneralScope();
  fireEvent.click(screen.getByRole("button",{name:"新建会话"}));
  fireEvent.click(await screen.findByRole("button",{name:"核对原创建请求"}));
  await waitFor(()=>expect(fixture.push).toHaveBeenCalled());
  expect(post.mock.calls[1][0]).toMatchObject({key:post.mock.calls[0][0].key,body:post.mock.calls[0][0].body});
});

it.each(["recent", "saved"] as const)("filters only loaded %s titles while retaining pagination and its scope", async mode => {
  const first = { ...conversation, Title: "中文内容整理", Favorite: mode === "saved" };
  const older = { ...first, ID: "d5d9d1ca-1db3-43af-9649-dcdf3663745b", Title: "English content" };
  fixture.request.mockImplementation(async ({ path }) => path.includes("after=older")
    ? { conversations: [older], next: "" } : { conversations: [first], next: "older" });
  render(<QueryClientProvider client={client}><ChatPage mode={mode} /></QueryClientProvider>);
  await screen.findByRole("link", { name: /中文内容整理/ });
  fireEvent.change(screen.getByRole("searchbox", { name: "筛选已加载的会话标题" }), { target: { value: " ENGLISH " } });
  expect(screen.queryByRole("link", { name: /中文内容整理/ })).toBeNull();
  expect(screen.getByText("已加载的会话中没有匹配标题")).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "加载更早会话" }));
  expect(await screen.findByRole("link", { name: /English content/ })).toBeVisible();
  expect(fixture.request.mock.calls.filter(([input]) => input.route === "conversation-list")).toHaveLength(2);
  expect(fixture.request.mock.calls.at(-1)![0]).toMatchObject({ scope: { userId: "user-a", organizationId: "org-a" } });
  if (mode === "saved") expect(fixture.request.mock.calls.at(-1)![0].path).toContain("saved=true");
  fireEvent.click(screen.getByRole("button", { name: "清空筛选" }));
  expect(screen.getByRole("link", { name: /中文内容整理/ })).toBeVisible();
  expect(screen.getByRole("link", { name: /English content/ })).toBeVisible();
});

it.each(["INVALID_REQUEST","PROPOSAL_STALE","PROJECT_STEP_NOT_AVAILABLE"])("releases a definitively rejected %s message for correction with a new key",async(code)=>{
 fixture.request.mockImplementation(async({route})=>{if(route==="conversation-read")return {conversation,messages:[],proposals:[],before:""};throw new AIWorkbenchError(code,false)});
 const view=render(tree());await screen.findByText("开始讨论");
 fireEvent.click(screen.getByRole("button",{name:"选择采集商品"}));fireEvent.change(screen.getByLabelText("需求"),{target:{value:"保留需求"}});
 fireEvent.click(screen.getByRole("button",{name:"发送消息"}));
 await waitFor(()=>expect(screen.getByLabelText("需求")).toBeEnabled());expect(screen.getByLabelText("需求")).toHaveValue("保留需求");
 const first=fixture.request.mock.calls.find(([v])=>v.route==="message")![0];
 view.unmount();render(tree());await screen.findByText("开始讨论");await waitFor(()=>expect(screen.getByLabelText("需求")).toBeEnabled());
 fireEvent.click(screen.getByRole("button",{name:"选择采集商品"}));fireEvent.change(screen.getByLabelText("需求"),{target:{value:"修正需求"}});await waitFor(()=>expect(screen.getByRole("button",{name:"发送消息"})).toBeEnabled());fireEvent.click(screen.getByRole("button",{name:"发送消息"}));
 await waitFor(()=>expect(fixture.request.mock.calls.filter(([v])=>v.route==="message")).toHaveLength(2));
 expect(fixture.request.mock.calls.filter(([v])=>v.route==="message")[1][0].key).not.toBe(first.key);
});
it("opens optional settings without asking for internal identifiers", async () => {
  render(tree());
  await screen.findByText("开始讨论");
  const summary = screen.getByText("模板与知识库（可选）");
  const disclosure = summary.closest("details")!;
  fireEvent.click(summary);
  await waitFor(() => expect(disclosure).toHaveAttribute("open"));
  expect(disclosure).toHaveAttribute("open");
  expect(screen.getByLabelText("知识库")).toBeVisible();
  expect(screen.queryByLabelText("知识库 ID（可选）")).not.toBeInTheDocument();
});
it("sends the chosen template version and knowledge without exposing their identifiers",async()=>{
 const templateId="22222222-2222-4222-8222-222222222222",baseId="33333333-3333-4333-8333-333333333333";
 fixture.templates.mockResolvedValue({items:[{templateId,agentId:"product.title.agent",name:"标题模板",version:"2",lifecycle:"ACTIVE",targetPlatform:"shein"}],nextCursor:""});
 fixture.knowledge.mockResolvedValue({items:[{id:baseId,name:"品牌知识",state:"ACTIVE"}],pagination:{page:1,pageSize:100,total:1}});
 render(tree());await screen.findByText("开始讨论");
 expect(screen.queryByLabelText("采集操作 ID")).not.toBeInTheDocument();
 expect(screen.queryByRole("button",{name:"选择我的商品"})).not.toBeInTheDocument();
 fireEvent.click(screen.getByRole("button",{name:"选择采集商品"}));
 expect(screen.getByText("已选择：采集商品")).toBeVisible();
 fireEvent.change(screen.getByLabelText("需求"),{target:{value:"整理商品标题"}});
 fireEvent.click(screen.getByText("模板与知识库（可选）"));
 expect(await screen.findByRole("option",{name:"标题模板"})).toBeVisible();
 expect(await screen.findByRole("option",{name:"品牌知识"})).toBeVisible();
 fireEvent.change(screen.getByLabelText("模板"),{target:{value:`${templateId}@2`}});
 fireEvent.change(screen.getByLabelText("知识库"),{target:{value:baseId}});
 await waitFor(()=>expect(screen.getByRole("button",{name:"发送消息"})).toBeEnabled());
 fireEvent.click(screen.getByRole("button",{name:"发送消息"}));
 await waitFor(()=>expect(fixture.request.mock.calls.some(([v])=>v.route==="message")).toBe(true));
 expect(fixture.request.mock.calls.find(([v])=>v.route==="message")![0].body).toMatchObject({operationId,templateId,templateRevision:"2",knowledgeBaseId:baseId});
 expect(screen.queryByText(templateId)).not.toBeInTheDocument();
});
it("allows removing oversized knowledge and resending the original requirement", async () => {
  fixture.knowledge.mockResolvedValue({items:[{id:operationId,name:"品牌知识",state:"ACTIVE"}],pagination:{page:1,pageSize:100,total:1}});
  fixture.request.mockImplementation(async ({route}) => {
    if (route === "conversation-read") return {conversation, messages:[], proposals:[], before:""};
    throw new AIWorkbenchError("KNOWLEDGE_CONTEXT_TOO_LARGE", false);
  });
  render(tree());
  await screen.findByText("开始讨论");
  fireEvent.click(screen.getByRole("button",{name:"选择采集商品"}));
  fireEvent.change(screen.getByLabelText("需求"),{target:{value:"整理商品标题"}});
  fireEvent.click(screen.getByText("模板与知识库（可选）"));
  await screen.findByRole("option",{name:"品牌知识"});
  fireEvent.change(screen.getByLabelText("知识库"),{target:{value:operationId}});
  fireEvent.click(screen.getByRole("button",{name:"发送消息"}));
  expect(await screen.findByText(/移除或更换知识库/)).toBeVisible();
  expect(screen.getByLabelText("需求")).toHaveValue("整理商品标题");
  expect(screen.getByLabelText("需求")).toBeEnabled();
  fireEvent.change(screen.getByLabelText("知识库"),{target:{value:""}});
  fireEvent.click(screen.getByRole("button",{name:"发送消息"}));
  const messages = () => fixture.request.mock.calls.filter(([v]) => v.route === "message");
  await waitFor(() => expect(messages()).toHaveLength(2));
  const [[first],[next]] = messages();
  expect(first.body).toMatchObject({knowledgeBaseId:operationId});
  expect(next.key).not.toBe(first.key);
  expect(next.body).toMatchObject({content:"整理商品标题",operationId});
  expect(next.body).not.toHaveProperty("knowledgeBaseId");
});
it.each(["INVALID_REQUEST","PROPOSAL_STALE","KNOWLEDGE_CONTEXT_TOO_LARGE"])("retains the original intent for %s without owner rejection evidence",async(code)=>{
 fixture.request.mockImplementation(async({route})=>{if(route==="conversation-read")return {conversation,messages:[],proposals:[],before:""};throw new AIWorkbenchError(code)});
 render(tree());await screen.findByText("开始讨论");fireEvent.click(screen.getByRole("button",{name:"选择采集商品"}));fireEvent.change(screen.getByLabelText("需求"),{target:{value:"原需求"}});fireEvent.click(screen.getByRole("button",{name:"发送消息"}));
 await screen.findByRole("button",{name:"重试同一消息"});expect(screen.getByLabelText("需求")).toBeDisabled();
 const original=fixture.request.mock.calls.find(([v])=>v.route==="message")![0];fireEvent.click(screen.getByRole("button",{name:"重试同一消息"}));
 await waitFor(()=>expect(fixture.request.mock.calls.filter(([v])=>v.route==="message")).toHaveLength(2));expect(fixture.request.mock.calls.filter(([v])=>v.route==="message")[1][0]).toMatchObject({key:original.key,body:original.body});
});

it("shows the unavailable state without sending Chat requests when the module is absent", () => {
  fixture.context.aiWorkbenchAvailable = false;
  render(tree());
  expect(screen.getByText("当前应用未启用硕米 Chat 与业务任务。")).toBeVisible();
  expect(fixture.request).not.toHaveBeenCalled();
});

it("allows conversation creation but does not offer planning while the model needs configuration", async () => {
  fixture.context.aiWorkbenchPlanningReadiness = "NEEDS_CONFIGURATION";
  fixture.request.mockImplementation(async ({ route }) => route === "scope-options" ? scopeOptions
    : { conversation, messages: [], proposals: [], before: "" });
  const view = render(<QueryClientProvider client={client}><ChatLanding /></QueryClientProvider>);
  await screen.findByRole("heading", { name: "有什么想交给硕米？" });
  await selectGeneralScope();
  expect(screen.getByRole("button", { name: "新建会话" })).toBeEnabled();
  expect(screen.getByText(/核对企业默认文本模型和对应业务的模型设置/)).toBeVisible();
  view.rerender(tree());
  await screen.findByText("开始讨论");
  expect(screen.queryByRole("button", { name: "发送消息" })).toBeNull();
  expect(screen.queryByLabelText("需求")).toBeNull();
  expect(fixture.request.mock.calls.every(call => call[0].method !== "POST")).toBe(true);
});

it.each([true,false])("prepared business owners distinguish visible research from model execution (read access %s)",async allowed=>{
  fixture.context.aiWorkbenchPlanningReadiness="UNAVAILABLE";
  fixture.context.aiWorkbenchStoreRouteReadiness="UNAVAILABLE";
  fixture.context.projectCenterAvailable=true;
  fixture.context.marketResearchAvailable=true;
  fixture.context.permissions.push("workbench.ai.credentials.manage");
  if(allowed)fixture.context.permissions.push("workbench.project.read","workbench.collection.read");
  fixture.request.mockImplementation(async ({route})=>route==="scope-options"?scopeOptions:{conversation,messages:[],proposals:[],before:""});
  const view=render(<QueryClientProvider client={client}><ChatLanding/></QueryClientProvider>);
  await screen.findByRole("heading",{name:"有什么想交给硕米？"});
  await selectGeneralScope();
  expect(screen.getByRole("button",{name:"新建会话"})).toBeEnabled();
  expect(screen.getByRole("link",{name:"查看模型与服务"})).toHaveAttribute("href",expect.stringContaining("/workbench/account/organization/model-route-pricing?purpose=text&org=org-a"));
  expect(!!screen.queryByText(/当前可使用项目中心和市场研究/)).toBe(allowed);
  view.rerender(tree());
  await screen.findByText("开始讨论");
  expect(screen.queryByRole("button",{name:"发送消息"})).toBeNull();
  expect(!!screen.queryByText(/当前可使用项目中心和市场研究/)).toBe(allowed);
  expect(fixture.request.mock.calls.every(call=>call[0].method!=="POST")).toBe(true);
});

it.each(["AVAILABLE", "UNAVAILABLE"])("creates a real conversation with planning readiness %s", async readiness => {
  fixture.context.aiWorkbenchPlanningReadiness = readiness;
  fixture.search = new URLSearchParams(`operationId=${operationId}`);
  fixture.request.mockImplementation(async ({ route }) => {
    if (route === "conversation-list") return { conversations: [], next: "" };
    if (route === "scope-options") return scopeOptions;
    if (route === "conversation-create") return { conversation };
    throw new AIWorkbenchError("INVALID_REQUEST");
  });
  render(<QueryClientProvider client={client}><ChatPage mode="new" /></QueryClientProvider>);
  await selectGeneralScope();
  fireEvent.click(await screen.findByRole("button", { name: "新建会话" }));
  await waitFor(() => expect(fixture.push).toHaveBeenCalledWith(`/workbench/ai/chat/${conversationId}?operationId=${operationId}`));
  fixture.search = new URLSearchParams();
});

it("loads favorites before pagination so an older saved conversation is visible", async () => {
  const saved = { ...conversation, ID: "d5d9d1ca-1db3-43af-9649-dcdf3663745b", Title: "重要会话", Favorite: true };
  fixture.request.mockImplementation(async ({ route, path }) => {
    if (route !== "conversation-list") throw new AIWorkbenchError("INVALID_REQUEST");
    return path.includes("saved=true") ? { conversations: [saved], next: "" }
      : { conversations: [conversation], next: conversation.ID };
  });
  render(<QueryClientProvider client={client}><ChatPage mode="saved" /></QueryClientProvider>);
  expect(await screen.findByRole("link", { name: /重要会话/ })).toBeVisible();
  expect(fixture.request).toHaveBeenCalledWith(expect.objectContaining({ path: expect.stringContaining("saved=true") }));
});

it("lists archived conversations through the scoped archive filter", async () => {
  const archived = { ...conversation, Title: "已归档的标题讨论", Archived: true };
  fixture.request.mockImplementation(async ({ route, path }) => {
    if (route !== "conversation-list") throw new AIWorkbenchError("INVALID_REQUEST");
    return path.includes("archived=true") ? { conversations: [archived], next: "" }
      : { conversations: [], next: "" };
  });
  render(<QueryClientProvider client={client}><ChatPage mode="archived" /></QueryClientProvider>);
  expect(await screen.findByRole("link", { name: /已归档的标题讨论/ })).toHaveAttribute("href", `/workbench/ai/chat/${conversationId}`);
  expect(screen.getByRole("link", { name: "最近会话" })).toHaveAttribute("href", "/workbench/ai/chat/recent");
  expect(fixture.request).toHaveBeenCalledWith(expect.objectContaining({ path: expect.stringContaining("archived=true") }));
});

it.each(["recent", "saved", "archived"] as const)("keeps the first %s page visible after loading older conversations", async mode => {
  const first = { ...conversation, ID: "d5d9d1ca-1db3-43af-9649-dcdf3663745b", Title: "较新的会话", Favorite: mode === "saved", Archived: mode === "archived" };
  const older = { ...first, ID: "5892474d-1c8a-47e4-9550-45ed946e8197", Title: "较早的会话" };
  fixture.request.mockImplementation(async ({ route, path }) => {
    if (route !== "conversation-list") throw new AIWorkbenchError("INVALID_REQUEST");
    return path.includes("after=older") ? { conversations: [older], next: "" } : { conversations: [first], next: "older" };
  });
  render(<QueryClientProvider client={client}><ChatPage mode={mode} /></QueryClientProvider>);
  expect(await screen.findByRole("link", { name: /较新的会话/ })).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "加载更早会话" }));
  expect(await screen.findByRole("link", { name: /较早的会话/ })).toBeVisible();
  expect(screen.getByRole("link", { name: /较新的会话/ })).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "刷新" }));
  await waitFor(() => expect(fixture.request.mock.calls.filter(call => call[0].route === "conversation-list" && !call[0].path.includes("after=")).length).toBeGreaterThan(1));
  expect(screen.getByRole("link", { name: /较新的会话/ })).toBeVisible();
});

it("keeps loaded conversations visible when an older page fails", async () => {
  const first = { ...conversation, Title: "已有会话" };
  fixture.request.mockImplementation(async ({ route, path }) => {
    if (route !== "conversation-list") throw new AIWorkbenchError("INVALID_REQUEST");
    if (path.includes("after=older")) throw new AIWorkbenchError("DEPENDENCY_UNAVAILABLE");
    return { conversations: [first], next: "older" };
  });
  render(<QueryClientProvider client={client}><ChatPage mode="recent" /></QueryClientProvider>);
  expect(await screen.findByRole("link", { name: /已有会话/ })).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "加载更早会话" }));
  expect(await screen.findByText(/服务暂不可用/)).toBeVisible();
  expect(screen.getByRole("link", { name: /已有会话/ })).toBeVisible();
});

it("retains the newest message and proposal while loading older messages", async () => {
  const newest = { ID: operationId, ConversationID: conversationId, Sequence: 102, Author: "USER", Content: "最新需求", CreatedAt: "2026-10-03T00:00:00Z" };
  const oldest = { ...newest, ID: "11111111-1111-4111-8111-111111111112", Sequence: 1, Content: "最早需求" };
  const proposal = { id: "d5d9d1ca-1db3-43af-9649-dcdf3663745b", digest: "a".repeat(64), sourceSequence: 102,
    goalSummary: "最新标题方案", productKey: "product", targetPlatform: "shein", humanReviewRequired: true, detailsAvailable: true, titleProfileReady: true, executionAuthorized: true };
  fixture.request.mockImplementation(async ({ route, path }) => {
    if (route !== "conversation-read") throw new AIWorkbenchError("INVALID_REQUEST");
    return path.includes("before=53") ? { conversation, messages: [oldest], proposals: [proposal], before: "" }
      : { conversation, messages: [newest], proposals: [proposal], before: "53" };
  });
  render(tree());
  expect(await screen.findByText("最新需求")).toBeVisible();
  expect(screen.getByText("最新标题方案")).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "加载更早消息" }));
  expect(await screen.findByText("最早需求")).toBeVisible();
  expect(screen.getByText("最新需求")).toBeVisible();
  expect(screen.getByText("最新标题方案")).toBeVisible();
  expect(await screen.findByRole("button", { name: "确认并创建任务" })).toBeEnabled();
});

it("gates an existing proposal on title readiness independently of planning readiness", async () => {
  fixture.context.aiWorkbenchPlanningReadiness = "NEEDS_CONFIGURATION";
  fixture.context.aiWorkbenchTitleReadiness = "NEEDS_CONFIGURATION";
  const user = { ID: operationId, ConversationID: conversationId, Sequence: 1, Author: "USER", Content: "已有需求", CreatedAt: "2026-10-03T00:00:00Z" };
  const proposal = { id: "d5d9d1ca-1db3-43af-9649-dcdf3663745b", digest: "a".repeat(64), sourceSequence: 1,
    goalSummary: "已准备的方案", productKey: "product", targetPlatform: "shein", humanReviewRequired: true, detailsAvailable: true, titleProfileReady: true, executionAuthorized: true };
  fixture.request.mockImplementation(async ({ route }) => route === "conversation-read"
    ? { conversation, messages: [user], proposals: [proposal], before: "" }
    : Promise.reject(new AIWorkbenchError("INVALID_REQUEST")));
  const view = render(tree());
  expect(await screen.findByRole("button", { name: "确认并创建任务" })).toBeDisabled();
  expect(screen.getByText(/执行模型需要配置/)).toBeVisible();
  fixture.context.aiWorkbenchTitleReadiness = "AVAILABLE";
  view.rerender(tree());
  expect(await screen.findByRole("button", { name: "确认并创建任务" })).toBeEnabled();
  expect(screen.queryByRole("button", { name: "发送消息" })).toBeNull();
});

it("disables confirmation when the proposal's frozen title profile no longer matches the ready route", async () => {
  const proposal = { id: "d5d9d1ca-1db3-43af-9649-dcdf3663745b", digest: "a".repeat(64), sourceSequence: 1,
    goalSummary: "旧模型方案", productKey: "product", targetPlatform: "shein", humanReviewRequired: true,
    detailsAvailable: true, titleProfileReady: false, executionAuthorized: true };
  fixture.request.mockImplementation(async ({ route }) => route === "conversation-read"
    ? { conversation, messages: [{ ID: operationId, ConversationID: conversationId, Sequence: 1, Author: "USER", Content: "需求", CreatedAt: "2026-10-03T00:00:00Z" }], proposals: [proposal], before: "" }
    : Promise.reject(new AIWorkbenchError("INVALID_REQUEST")));
  render(tree());
  expect(await screen.findByRole("button", { name: "确认并创建任务" })).toBeDisabled();
  expect(screen.getByText(/提案的执行配置已变化/)).toBeVisible();
});

it("keeps planning available but disables execution when this actor lacks the current enterprise execution role", async () => {
  const proposal = { id: "d5d9d1ca-1db3-43af-9649-dcdf3663745b", digest: "a".repeat(64), sourceSequence: 1,
    goalSummary: "有规划权限的方案", productKey: "product", targetPlatform: "shein", humanReviewRequired: true,
    detailsAvailable: true, titleProfileReady: true, executionAuthorized: false };
  fixture.request.mockImplementation(async ({ route }) => route === "conversation-read"
    ? { conversation, messages: [{ ID: operationId, ConversationID: conversationId, Sequence: 1, Author: "USER", Content: "需求", CreatedAt: "2026-10-03T00:00:00Z" }], proposals: [proposal], before: "" }
    : Promise.reject(new AIWorkbenchError("FORBIDDEN")));
  render(tree());
  expect(await screen.findByRole("button", { name: "确认并创建任务" })).toBeDisabled();
  expect(screen.getByText(/需要当前企业的执行权限/)).toBeVisible();
  expect(screen.getByRole("button", { name: "发送消息" })).toBeVisible();
  expect(fixture.request).toHaveBeenCalledTimes(1);
});

it("opens read-only shop title receipts from a separate Chat, re-reads the selected task and drops late replies",async()=>{
  fixture.context.roles=["listingkit_viewer"];
  fixture.context.permissions=["workbench.chat.read","workbench.store.read","workbench.task.read","workbench.collection.read"];
  fixture.context.effectiveOrganization.capabilities["workbench.chat.use"]=false;
  fixture.context.aiWorkbenchExecutionKind="product.content.localize";
  const owned={...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}};
  const item={taskId:operationId,createdAt:conversation.CreatedAt,status:"not_started"};
  let finish!:(x:unknown)=>void;
  let details=0;
  fixture.connection.mockResolvedValue({platform:"shopify",connectionStatus:"connected",version:3,observedAt:"2026-11-14T00:00:00Z"});
  fixture.request.mockImplementation(async ({route})=>{
    switch(route){
      case "conversation-read":return {conversation:owned,messages:[],proposals:[],before:"",shopTitleReceiptsAvailable:true};
      case "scope-options":return {options:[{scope:{version:"workbench-scope-v1",kind:"store",storeId:operationId},
        storeName:"北岸店",confirmation:scopeConfirmation}],next:"",incomplete:false};
      case "shop-title-receipts":return {receipts:[
        item,{...item,taskId:conversationId,status:"unknown"},
        {...item,taskId:"ab5256b8-8f25-46bc-b2ee-266691ce8304",status:"not_reviewable"},
      ]};
      case "shop-title-receipt":
        if(++details===1)return {receipt:{...item,status:"applied"}};
        if(details===2)throw new AIWorkbenchError("NOT_FOUND");
        return new Promise(resolve=>{finish=resolve});
      default:throw new AIWorkbenchError("FORBIDDEN");
    }
  });
  const view=render(tree());
  const click=async(name:string|RegExp)=>fireEvent.click(await screen.findByRole("button",{name}));
  await click("选择店铺");await click("北岸店");await click("确认关联");
  expect(fixture.request.mock.calls.some(([v])=>v.route==="shop-title-receipts")).toBe(false);
  await click("本店标题任务");
  expect(await screen.findByText("结果待确认")).toBeVisible();
  expect(screen.getByText("尚未开始")).toBeVisible();
  expect(screen.getByText("没有可审核的结果")).toBeVisible();
  await click(/尚未开始/);
  expect(await screen.findByText("已采用")).toBeVisible();
  expect(fixture.request).toHaveBeenCalledWith(expect.objectContaining({method:"GET",route:"shop-title-receipt",expectedMember:"member-a",
    path:"chat/conversations/"+conversationId+"/title-receipts/"+operationId+"?storeId="+operationId+"&scopeConfirmation="+scopeConfirmation+"&connectionVersion=3"}));
  for(const name of ["重新生成","继续执行","采用","继续任务","发送消息"])expect(screen.queryByRole("button",{name})).toBeNull();
  await click("刷新回执");
  expect(await screen.findByText("这条记录已不可查看。")).toBeVisible();
  expect(screen.queryByText("已采用")).toBeNull();
  await click("返回列表");await click(/尚未开始/);
  await waitFor(()=>expect(details).toBe(3));
  const signal=fixture.request.mock.calls.filter(([v])=>v.route==="shop-title-receipt").at(-1)?.[0].signal;
  fixture.context.effectiveMemberId="member-new";
  view.rerender(tree());
  await act(async()=>finish({receipt:{...item,status:"accepted"}}));
  expect(signal.aborted).toBe(true);
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(screen.queryByText("已通过审核")).toBeNull();
  expect(fixture.request.mock.calls.filter(([v])=>v.method!=="GET")).toEqual([]);
});

it.each(["off","other-store-type","no-task-access","archived","trial"])("does not offer shop title receipts for %s",async(reason)=>{
  fixture.context.aiWorkbenchExecutionKind="product.content.localize";
  if(reason==="no-task-access")fixture.context.permissions=fixture.context.permissions.filter(p=>p!=="workbench.task.read");
  const owned={...conversation,Title:"本店标题资格",Archived:reason==="archived",businessScope:{version:"workbench-scope-v1",kind:"general",trialQuoteOnly:reason==="trial"}};
  sessionStorage.setItem(chatStoreChoiceKey({userId:"user-a",organizationId:"org-a"},"conversation:"+conversationId),
    JSON.stringify({kind:"store",storeId:operationId,scopeConfirmation,connectionVersion:3}));
  fixture.connection.mockResolvedValue({platform:reason==="other-store-type"?"temu":"shopify",connectionStatus:"connected",version:3,observedAt:"2026-11-14T00:00:00Z"});
  fixture.request.mockImplementation(async({route})=>{
    if(route==="conversation-read")return {conversation:owned,messages:[],proposals:[],before:"",shopTitleReceiptsAvailable:reason==="off"?undefined:true};
    if(route==="scope-options")return {options:[{scope:{version:"workbench-scope-v1",kind:"store",storeId:operationId},storeName:"北岸店",confirmation:scopeConfirmation}],next:"",incomplete:false};
    throw new AIWorkbenchError("FORBIDDEN");
  });
  render(tree());
  if(reason!=="archived"&&reason!=="trial")await screen.findByRole("button",{name:"北岸店"});
  else await screen.findByText(owned.Title);
  expect(screen.queryByRole("button",{name:"本店标题任务"})).toBeNull();
  expect(fixture.request.mock.calls.some(([v])=>v.route.startsWith("shop-title-receipt"))).toBe(false);
});

it("shows chat history without mutation controls when the current organization lacks chat use", async () => {
  fixture.context.roles = ["listingkit_viewer"]; fixture.context.permissions = ["workbench.task.read","workbench.store.read","workbench.source_account.read","workbench.organization_member.read","workbench.commercial.read"];
  fixture.context.effectiveOrganization = { id: "org-a", capabilities: { "workbench.chat.use": false } };
  const proposal = { id: "d5d9d1ca-1db3-43af-9649-dcdf3663745b", digest: "a".repeat(64), sourceSequence: 1,
    goalSummary: "只读方案", productKey: "product", targetPlatform: "shein", humanReviewRequired: true, detailsAvailable: true, titleProfileReady: true, executionAuthorized: false };
  fixture.request.mockImplementation(async ({ route }) => route === "conversation-read" ? { conversation,
    messages: [{ ID: operationId, ConversationID: conversationId, Sequence: 1, Author: "USER", Content: "已有内容", CreatedAt: "2026-10-03T00:00:00Z" }],
    proposals: [proposal], before: "" } : Promise.reject(new AIWorkbenchError("FORBIDDEN")));
  render(tree());
  expect(await screen.findByText("已有内容")).toBeVisible();
  expect(screen.getByText("只读方案")).toBeVisible();
  for (const name of ["收藏", "归档", "发送消息", "确认并创建任务"]) expect(screen.queryByRole("button", { name })).toBeNull();
  expect(screen.queryByLabelText("需求")).toBeNull();
  expect(fixture.request).toHaveBeenCalledTimes(1);
});

it("restores an archived conversation using its current metadata revision", async () => {
  let current = { ...conversation, Archived: true, MetadataRevision: 2 };
  fixture.request.mockImplementation(async ({ route, method, body, revision }) => {
    if (route === "conversation-read") return { conversation: current, messages: [], proposals: [], before: "" };
    if (route === "conversation-metadata" && method === "PATCH") {
      expect(body).toEqual({ archived: false });
      expect(revision).toBe(2);
      current = { ...current, Archived: false, MetadataRevision: 3 };
      return { conversation: current };
    }
    throw new AIWorkbenchError("INVALID_REQUEST");
  });
  render(tree());
  expect(await screen.findByText("会话已归档")).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "恢复会话" }));
  expect(await screen.findByLabelText("需求")).toBeVisible();
  expect(screen.queryByText("会话已归档")).toBeNull();
});

it("edits a conversation title through the existing revision-checked metadata route", async () => {
  let current = { ...conversation, Title: "原始标题", MetadataRevision: 4 };
  fixture.request.mockImplementation(async ({ route, method, body, revision }) => {
    if (route === "conversation-read") return { conversation: current, messages: [], proposals: [], before: "" };
    if (route === "conversation-metadata" && method === "PATCH") {
      expect(body).toEqual({ title: "修改后的标题" });
      expect(revision).toBe(4);
      current = { ...current, Title: "修改后的标题", MetadataRevision: 5 };
      return { conversation: current };
    }
    throw new AIWorkbenchError("INVALID_REQUEST");
  });
  render(tree());
  fireEvent.click(await screen.findByRole("button", { name: "修改标题" }));
  fireEvent.change(screen.getByRole("textbox", { name: "会话标题" }), { target: { value: "修改后的标题" } });
  fireEvent.click(screen.getByRole("button", { name: "保存标题" }));
  expect(await screen.findByText("修改后的标题")).toBeVisible();
  expect(fixture.request).toHaveBeenCalledWith(expect.objectContaining({ route: "conversation-metadata", method: "PATCH", revision: 4 }));
});

it("hides creation for a read-only organization and restores it after switching to a writable one", async () => {
  fixture.context.roles = ["listingkit_viewer"]; fixture.context.permissions = ["workbench.task.read","workbench.store.read","workbench.source_account.read","workbench.organization_member.read","workbench.commercial.read"];
  fixture.context.effectiveOrganization = { id: "org-a", capabilities: { "workbench.chat.use": false } };
  fixture.request.mockImplementation(async ({ route }) => route === "conversation-list" ? { conversations: [], next: "" }
    : Promise.reject(new AIWorkbenchError("FORBIDDEN")));
  const view = render(<QueryClientProvider client={client}><ChatLanding /></QueryClientProvider>);
  await screen.findByText("当前企业仅可查看已有会话。");
  expect(screen.queryByRole("button", { name: "新建会话" })).toBeNull();
  expect(screen.queryByRole("complementary", { name: "工作方式与示例" })).toBeNull();
  fixture.context.roles = ["listingkit_operator"]; fixture.context.permissions = ["product_sourcing.write","local_agent.write","listingkit.image_agent.read","listingkit.image_agent.write","workbench.agent.read","workbench.agent.use","workbench.chat.read","workbench.chat.use","workbench.task.read","workbench.knowledge.read","workbench.store.read","workbench.store.create","workbench.store.update","workbench.store.lifecycle","workbench.source_account.read","workbench.source_account.manage","workbench.organization_member.read","workbench.commercial.read"];
  fixture.context.effectiveOrganization = { id: "org-b", capabilities: { "workbench.chat.use": true } };
  view.rerender(<QueryClientProvider client={client}><ChatLanding /></QueryClientProvider>);
  expect(await screen.findByRole("button", { name: "新建会话" })).toBeVisible();
  fixture.context.effectiveOrganization = { id: "org-b", capabilities: { "workbench.chat.use": false } };
  view.rerender(<QueryClientProvider client={client}><ChatLanding /></QueryClientProvider>);
  expect(screen.queryByRole("button", { name: "新建会话" })).toBeNull();
});

it("explains a terminal plan failure before dispatch and keeps the goal for a new attempt", async () => {
  fixture.request.mockImplementation(async ({ route }) => {
    if (route === "conversation-read") return { conversation, messages: [], proposals: [], before: "" };
    if (route === "message") return { state: "FAILED_BEFORE_DISPATCH" };
    throw new AIWorkbenchError("INVALID_REQUEST");
  });
  render(tree());
  await screen.findByText("开始讨论");
  fireEvent.click(screen.getByRole("button", { name: "选择采集商品" }));
  fireEvent.change(screen.getByLabelText("需求"), { target: { value: "优化标题" } });
  fireEvent.click(screen.getByRole("button", { name: "发送消息" }));
  expect(await screen.findByText(/规划尚未发送到模型/)).toBeInTheDocument();
  expect(screen.getByLabelText("需求")).toHaveValue("优化标题");
  expect(screen.getByRole("button", { name: "发送消息" })).toBeEnabled();
});

it("explains a failed planner response without guessing why and restores the original request", async () => {
  fixture.request.mockImplementation(async ({ route }) => {
    if (route === "conversation-read") return { conversation, messages: [], proposals: [], before: "" };
    if (route === "message") return { state: "PLANNER_INVALID_OUTPUT" };
    throw new AIWorkbenchError("INVALID_REQUEST");
  });
  render(tree());
  await screen.findByText("开始讨论");
  fireEvent.click(screen.getByRole("button", { name: "选择采集商品" }));
  fireEvent.change(screen.getByLabelText("需求"), { target: { value: "优化标题" } });
  fireEvent.click(screen.getByRole("button", { name: "发送消息" }));
  expect(await screen.findByText(/这次未能生成可确认的方案/)).toBeInTheDocument();
  expect(screen.getByLabelText("需求")).toHaveValue("优化标题");
  expect(screen.getByRole("button", { name: "发送消息" })).toBeEnabled();
});

it("keeps the exact message key and body across a lost response and page reload", async () => {
  const view = render(tree());
  await screen.findByText("开始讨论");
  fireEvent.click(screen.getByRole("button", { name: "选择采集商品" }));
  fireEvent.change(screen.getByLabelText("需求"), { target: { value: "优化标题" } });
  fireEvent.click(screen.getByRole("button", { name: "发送消息" }));
  await screen.findByText(/结果暂无法确认/);
  const first = fixture.request.mock.calls.find(call => call[0].route === "message")?.[0];
  expect(first).toMatchObject({ key: expect.any(String), body: { content: "优化标题", operationId, targetPlatform: "shein" } });
  view.unmount();

  render(tree());
  await screen.findByRole("button", { name: "重试同一消息" });
  expect(screen.getByLabelText("需求")).toBeDisabled();
  expect(fixture.request.mock.calls.filter(call => call[0].route === "message")).toHaveLength(1);
  await waitFor(()=>expect(screen.getByRole("button", { name: "重试同一消息" })).toBeEnabled());
  fireEvent.click(screen.getByRole("button", { name: "重试同一消息" }));
  await waitFor(() => expect(fixture.request.mock.calls.filter(call => call[0].route === "message")).toHaveLength(2));
  const second = fixture.request.mock.calls.filter(call => call[0].route === "message")[1][0];
  expect(second.key).toBe(first.key);
  expect(second.body).toEqual(first.body);
});

it("unmounts the old organization view and never sends its pending draft to the new organization", async () => {
  const view = render(tree());
  await screen.findByText("开始讨论");
  fireEvent.click(screen.getByRole("button", { name: "选择采集商品" }));
  fireEvent.change(screen.getByLabelText("需求"), { target: { value: "企业甲内容" } });
  fireEvent.click(screen.getByRole("button", { name: "发送消息" }));
  await screen.findByText(/结果暂无法确认/);
  fixture.context.isSwitching = true;
  view.rerender(tree());
  expect(screen.queryByDisplayValue("企业甲内容")).toBeNull();
  fixture.context.isSwitching = false;
  fixture.context.effectiveOrganization = { id: "org-b", capabilities: { "workbench.chat.use": true } };
  fixture.request.mockImplementation(async ({ route }) => route === "conversation-read"
    ? { conversation: { ...conversation, Scope: { OrganizationID: "org-b", ActorID: "user-a" } }, messages: [], proposals: [], before: "" }
    : Promise.reject(new AIWorkbenchError("OUTCOME_UNKNOWN")));
  view.rerender(tree());
  await screen.findByText("开始讨论");
  expect(screen.queryByDisplayValue("企业甲内容")).toBeNull();
  expect(screen.getByRole("button", { name: "发送消息" })).toBeDisabled();
});

it.each(["product.title.optimize", "product.content.localize"])("reads the committed %s task from the owner after browser storage is lost", async kind => {
  const taskId = "5892474d-1c8a-47e4-9550-45ed946e8197";
  fixture.context.aiWorkbenchExecutionKind = kind as "product.title.optimize" | "product.content.localize";
  sessionStorage.setItem(`ai-workbench:confirm:user-a:org-a:${conversationId}`, JSON.stringify({[operationId]:{
    key:operationId,taskId:"11111111-1111-4111-8111-111111111111",
  }}));
  fixture.request.mockImplementation(async ({ route }) => {
    if (route === "conversation-read") return { conversation, messages: [{ ID: operationId, ConversationID: conversationId, Sequence: 1,
      Author: "USER", Content: "生成商品内容", CreatedAt: "2026-10-03T00:00:00Z" }], proposals: [{
      kind, id: operationId, digest: "a".repeat(64), sourceSequence: 1, goalSummary: "生成商品内容", confirmedTaskId: taskId,
      humanReviewRequired: true, detailsAvailable: false, titleProfileReady: false, executionAuthorized: false,
    }], before: "" };
    throw new AIWorkbenchError("INVALID_REQUEST");
  });
  render(tree());
  expect(await screen.findByRole("link", { name: "查看已确认任务" })).toHaveAttribute("href", `/workbench/ai/tasks/${taskId}`);
  expect(screen.getByText("已确认的执行方案")).toBeVisible();
  expect(screen.queryByRole("button", { name: "确认并创建任务" })).toBeNull();
  expect(fixture.request.mock.calls.every(([call]) => ["conversation-read","schedule-availability"].includes(call.route))).toBe(true);
});

const approvalSlot="ai-workbench:confirm:user-a:org-a:"+conversationId;
const confirmationTaskId="5892474d-1c8a-47e4-9550-45ed946e8197";
const confirmationProposal={id:"d5d9d1ca-1db3-43af-9649-dcdf3663745b",digest:"a".repeat(64),sourceSequence:1,
  executionMode:"default",modeRevision:"0",
  goalSummary:"优化标题",productKey:"product",targetPlatform:"shein",humanReviewRequired:true,detailsAvailable:true,
  titleProfileReady:true,executionAuthorized:true,providerId:"fixture",modelId:"title-fixture",operationId};
const confirmationMessage={ID:operationId,ConversationID:conversationId,Sequence:1,Author:"USER",Content:"优化标题",CreatedAt:conversation.CreatedAt};
const approvalPosts=()=>fixture.request.mock.calls.map(([call])=>call).filter(call=>call.method==="POST");

it.each(["visible","hidden","replaced","unreadable","revoked","member","unavailable","wrong receipt","changed record","legacy","missing model","revoked during check"])(
  "checks the original confirmation without creating a task when the proposal is %s",async mode=>{
    fixture.context.projectCenterAvailable=true;
    let first=true,checked=false;
    const proposalId=confirmationProposal.id;
    const task={id:confirmationTaskId,conversationId,proposalId};
    fixture.request.mockImplementation(async ({route})=>{
      if(route==="conversation-read"){
        const proposal=first?confirmationProposal:{...confirmationProposal,
          ...(mode==="replaced"&&{digest:"b".repeat(64)}),...(mode==="unreadable"&&{detailsAvailable:false}),
          ...(mode==="missing model"&&{modelId:undefined}),
          ...((mode==="revoked"||mode==="revoked during check"&&checked)&&{executionAuthorized:false})};
        return {conversation,messages:[confirmationMessage],proposals:!first&&mode==="hidden"?[]:[proposal],before:""};
      }
      if(route==="confirm"&&first){first=false;throw new AIWorkbenchError("OUTCOME_UNKNOWN")}
      if(route==="confirm-receipt"){
        checked=true;
        if(mode==="unavailable")throw new AIWorkbenchError("NOT_FOUND");
        return {task:mode==="wrong receipt"?{...task,proposalId:operationId}:null};
      }
      if(route==="confirm")return {task,replay:false};
      throw new AIWorkbenchError("INVALID_REQUEST");
    });
    const view=render(tree());
    fireEvent.click(await screen.findByRole("button",{name:"确认并创建任务"}));
    await screen.findByText(/结果暂无法确认/);
    if(mode==="legacy")sessionStorage.setItem(approvalSlot,JSON.stringify({[proposalId]:{pending:true,key:approvalPosts()[0].key}}));
    const stored=sessionStorage.getItem(approvalSlot)!;
    view.unmount();
    client.clear();
    if(mode==="member")fixture.context.effectiveMemberId="other-member";
    render(tree());
    const check=await screen.findByRole("button",{name:"核对原确认请求"});
    if(mode==="member"){
      expect(check).toBeDisabled();
      expect(approvalPosts()).toHaveLength(1);
      return;
    }
    fireEvent.click(check);
    await waitFor(()=>expect(approvalPosts()).toHaveLength(2));
    expect(approvalPosts()[1]).toMatchObject({route:"confirm-receipt",path:`chat/conversations/${conversationId}/proposals/${proposalId}/confirm/receipt`,
      key:approvalPosts()[0].key,expectedMember:"member-a"});
    expect(sessionStorage.getItem(approvalSlot)).toBe(stored);
    expect(fixture.push).not.toHaveBeenCalled();
    if(mode==="visible"||mode==="changed record"){
      const resume=await screen.findByRole("button",{name:"继续确认并创建原任务"});
      if(mode==="changed record"){
        const other=JSON.stringify({[proposalId]:{key:operationId,pending:true}});
        sessionStorage.setItem(approvalSlot,other);
        fireEvent.click(resume);
        expect(approvalPosts()).toHaveLength(2);
        expect(sessionStorage.getItem(approvalSlot)).toBe(other);
        return;
      }
      fireEvent.click(resume);
      await waitFor(()=>expect(fixture.push).toHaveBeenCalledWith("/workbench/ai/tasks/"+confirmationTaskId));
      expect(approvalPosts()).toHaveLength(3);
      expect(approvalPosts()[2]).toMatchObject({route:"confirm",key:approvalPosts()[0].key,path:approvalPosts()[0].path,expectedMember:"member-a"});
    }else{
      await waitFor(()=>expect(check).toBeEnabled());
      expect(screen.queryByRole("button",{name:"继续确认并创建原任务"})).toBeNull();
      expect(approvalPosts()).toHaveLength(2);
    }
  });

it.each(["member","receipt"])("does not adopt a late confirmation receipt after a %s change",async change=>{
  const proposalId=confirmationProposal.id;
  fixture.context.projectCenterAvailable=false;
  const record=JSON.stringify({[proposalId]:{pending:true,key:operationId,member:"member-a",digest:confirmationProposal.digest}});
  sessionStorage.setItem(approvalSlot,record);
  let finish!:()=>void;
  const wait=new Promise<void>(resolve=>{finish=resolve});
  fixture.request.mockImplementation(async({route})=>{
    if(route==="conversation-read")return {conversation,messages:[confirmationMessage],proposals:[confirmationProposal],before:""};
    if(route==="confirm-receipt"){await wait;return {task:{id:confirmationTaskId,conversationId,proposalId}}}
    throw new AIWorkbenchError("INVALID_REQUEST");
  });
  const view=render(tree());
  fireEvent.click(await screen.findByRole("button",{name:"核对原确认请求"}));
  await waitFor(()=>expect(approvalPosts()).toHaveLength(1));
  const next=change==="member"?record:JSON.stringify({[proposalId]:{pending:true,key:conversationId}});
  if(change==="member"){
    fixture.context.effectiveMemberId="other-member";
    view.rerender(tree());
  }else sessionStorage.setItem(approvalSlot,next);
  await act(async()=>{finish();await wait});
  expect(fixture.push).not.toHaveBeenCalled();
  expect(sessionStorage.getItem(approvalSlot)).toBe(next);
  expect(approvalPosts().map(p=>p.route)).toEqual(["confirm-receipt"]);
});

it("reuses the confirmation key after a lost response and links to the committed task", async () => {
  const proposalId = "d5d9d1ca-1db3-43af-9649-dcdf3663745b";
  const taskId = "5892474d-1c8a-47e4-9550-45ed946e8197";
  const proposal = { id: proposalId, digest: "a".repeat(64), sourceSequence: 1, goalSummary: "优化标题", productKey: "product",
    targetPlatform: "shein", humanReviewRequired: true, detailsAvailable: true, titleProfileReady: true, executionAuthorized: true };
  let confirmCalls = 0;
  fixture.request.mockImplementation(async ({ route }) => {
    if (route === "conversation-read") return { conversation, messages: [{ ID: operationId, ConversationID: conversationId, Sequence: 1,
      Author: "USER", Content: "优化标题", CreatedAt: "2026-10-03T00:00:00Z" }], proposals: [proposal], before: "" };
    if (route === "confirm") {
      confirmCalls++;
      if (confirmCalls === 1) throw new AIWorkbenchError("OUTCOME_UNKNOWN");
      return { task: { id: taskId } };
    }
    throw new AIWorkbenchError("INVALID_REQUEST");
  });
  const view = render(tree());
  await screen.findByText("待确认的执行方案");
  fireEvent.click(screen.getByRole("button", { name: "确认并创建任务" }));
  await screen.findByText(/结果暂无法确认/);
  const first = fixture.request.mock.calls.find(call => call[0].route === "confirm")?.[0];
  view.unmount();

  render(tree());
  await screen.findByRole("button", { name: "确认并创建任务" });
  fireEvent.click(screen.getByRole("button", { name: "确认并创建任务" }));
  await waitFor(() => expect(fixture.request.mock.calls.filter(call => call[0].route === "confirm")).toHaveLength(2));
  const second = fixture.request.mock.calls.filter(call => call[0].route === "confirm")[1][0];
  expect(second.key).toBe(first.key);
  expect(await screen.findByRole("link", { name: "查看已确认任务" })).toHaveAttribute("href", `/workbench/ai/tasks/${taskId}`);
  expect(fixture.push).toHaveBeenCalledWith(`/workbench/ai/tasks/${taskId}`);
});

it.each([true, false])("does not show a cached conversation after authorization changes, native role changes=%s", async (roleChanged) => {
  fixture.context.roles = ["sumi_role_0123456789abcdef0123456789abcdef_01"];
  let reads = 0;
  fixture.request.mockImplementation(async ({ route }) => {
    if (route !== "conversation-read") throw new AIWorkbenchError("INVALID_REQUEST");
    reads++;
    if (reads === 1) return { conversation, messages: [{ ID: operationId, ConversationID: conversationId, Sequence: 1,
      Author: "USER", Content: "之前有权查看的内容", CreatedAt: "2026-10-03T00:00:00Z" }], proposals: [], before: "" };
    return new Promise(() => {});
  });
  const view = render(tree());
  await screen.findByText("之前有权查看的内容");
  if (roleChanged) fixture.context.roles = ["sumi_role_0123456789abcdef0123456789abcdef_02"];
  fixture.context.permissions = fixture.context.permissions.filter(permission => permission !== "workbench.chat.read");
  view.rerender(tree());
  await screen.findByText("正在读取会话");
  expect(screen.queryByText("之前有权查看的内容")).toBeNull();
  expect(reads).toBe(2);
});

it("discards an A response that arrives after A to B to A context switching", async () => {
  let resolveOld!: (value: unknown) => void;
  const old = new Promise<unknown>(resolve => { resolveOld = resolve; });
  let aReads = 0;
  fixture.request.mockImplementation(async ({ route, scope }) => {
    if (route !== "conversation-read") throw new AIWorkbenchError("INVALID_REQUEST");
    if (scope.organizationId === "org-b") return { conversation: { ...conversation, Scope: { OrganizationID: "org-b", ActorID: "user-a" } },
      messages: [], proposals: [], before: "" };
    aReads++;
    if (aReads === 1) return old;
    return { conversation, messages: [{ ID: operationId, ConversationID: conversationId, Sequence: 1,
      Author: "USER", Content: "企业甲的当前内容", CreatedAt: "2026-10-03T00:00:00Z" }], proposals: [], before: "" };
  });
  const view = render(tree());
  await waitFor(() => expect(aReads).toBe(1));
  const oldSignal: AbortSignal = fixture.request.mock.calls[0][0].signal;
  fixture.context.isSwitching = true;
  view.rerender(tree());
  expect(oldSignal.aborted).toBe(true);
  client.clear();
  fixture.context.isSwitching = false;
  fixture.context.effectiveOrganization = { id: "org-b", capabilities: { "workbench.chat.use": true } };
  view.rerender(tree());
  await screen.findByText("开始讨论");
  fixture.context.isSwitching = true;
  view.rerender(tree());
  client.clear();
  fixture.context.isSwitching = false;
  fixture.context.effectiveOrganization = { id: "org-a", capabilities: { "workbench.chat.use": true } };
  view.rerender(tree());
  await screen.findByText("企业甲的当前内容");
  await act(async () => resolveOld({ conversation, messages: [{ ID: operationId, ConversationID: conversationId, Sequence: 1,
    Author: "USER", Content: "企业甲的过期响应", CreatedAt: "2026-10-03T00:00:00Z" }], proposals: [], before: "" }));
  expect(screen.queryByText("企业甲的过期响应")).toBeNull();
  expect(screen.getByText("企业甲的当前内容")).toBeVisible();
});


it.each([
  {ready: false, direct: false, planning: true},
  {ready: true, direct: false, planning: true},
  {ready: true, direct: true, planning: true},
  {ready: true, direct: true, planning: false},
])("keeps the original title message and prepares directly only by choice ($ready/$direct/$planning)", async ({ready, direct, planning}) => {
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  if (!planning) fixture.context.aiWorkbenchPlanningReadiness = "UNAVAILABLE";
  const subject = {kind: "own_product", id: operationId, catalogVersion: "3", publicationId: "effective-publication"};
  const scoped = {...conversation, businessScope: {version: "workbench-scope-v1", kind: "general"}};
  fixture.request.mockImplementation(async ({route}) => {
    if (route === "conversation-read") return {conversation: scoped, messages: [], proposals: [], before: "",
      directProductContentPurposes: ready ? ["product.content.title"] : undefined};
    if (route === "subject-read") return {subject, productKey: "product"};
    if (route === "message") return {state: "COMPLETE", sourceSequence: 1, userMessageId: operationId};
    throw new AIWorkbenchError("INVALID_REQUEST");
  });
  fixture.context.permissions.push("workbench.collection.read");
  render(tree());
  await openProductResources();
  fireEvent.click(await screen.findByRole("button", {name: "选择我的商品"}));
  await screen.findByText(/版本 3/);
  fireEvent.click(screen.getByRole("checkbox", {name: "描述"}));
  fireEvent.click(screen.getByRole("checkbox", {name: "标题"}));
  closeProductResources();
  fireEvent.change(screen.getByLabelText("需求"), {target: {value: "按已选商品拟写英文标题"}});
  if (!ready) expect(screen.queryByRole("button", {name: "直接准备标题方案"})).toBeNull();
  if (!planning) expect(screen.getByRole("button", {name: "发送消息"})).toBeDisabled();
  const send = screen.getByRole("button", {name: direct ? "直接准备标题方案" : "发送消息"});
  await waitFor(() => expect(send).toBeEnabled());
  fireEvent.click(send);
  await waitFor(() => expect(fixture.request.mock.calls.some(([input]) => input.route === "message")).toBe(true));
  const body = fixture.request.mock.calls.find(([input]) => input.route === "message")?.[0].body;
  if (direct) expect(body).toMatchObject({prepareProductContent: true});
  else expect(body).not.toHaveProperty("prepareProductContent");
});


it.each([
  {language: "ja-JP", description: false, count: 2},
  {language: "de-DE", description: true, count: 3},
])("submits and reads back an exact count with mixed fields in $language", async ({language, description, count}) => {
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  const subject = {kind: "own_product", id: operationId, catalogVersion: "3", publicationId: "effective-publication"};
  const scoped = {...conversation, businessScope: {version: "workbench-scope-v1", kind: "general"}};
  const parameters = {targetLanguage: language, title: true, ...(description ? {description: true} : {}), sellingPoints: true};
  const selection = {subject, capability: "product.content.localize", parameters};
  const proposal = {id: operationId, digest: "a".repeat(64), sourceSequence: 1, kind: "product.content.localize",
    goalSummary: "按已选商品生成内容", taskSelection: selection, sellingPointsCount: count, detailsAvailable: true,
    humanReviewRequired: true, titleProfileReady: false, executionProfileReady: true, executionAuthorized: true};
  let submitted = false;
  fixture.request.mockImplementation(async ({route}) => {
    if (route === "conversation-read") return {conversation: scoped, before: "", directProductContentPurposes: ["product.content.combined"],
      messages: submitted ? [{ID: operationId, ConversationID: conversationId, Sequence: 1, Author: "USER",
        Content: "按已选商品生成内容", CreatedAt: conversation.CreatedAt}] : [],
      proposals: submitted ? [proposal] : []};
    if (route === "subject-read") return {subject, productKey: "product"};
    if (route === "message") {
      submitted = true;
      return {state: "COMPLETE", userMessageId: operationId, sourceSequence: 1, proposalId: operationId, proposal};
    }
    throw new AIWorkbenchError("INVALID_REQUEST");
  });
  fixture.context.permissions.push("workbench.collection.read");
  render(tree());
  await openProductResources();
  fireEvent.click(await screen.findByRole("button", {name: "选择我的商品"}));
  await screen.findByText(/版本 3/);
  fireEvent.change(screen.getByLabelText("目标语言"), {target: {value: language}});
  fireEvent.click(screen.getByRole("checkbox", {name: "标题"}));
  if (!description) fireEvent.click(screen.getByRole("checkbox", {name: "描述"}));
  fireEvent.click(screen.getByRole("checkbox", {name: "卖点"}));
  closeProductResources();
  fireEvent.change(screen.getByLabelText("卖点条数（选填）"), {target: {value: String(count)}});
  fireEvent.change(screen.getByLabelText("需求"), {target: {value: "按已选商品生成内容"}});
  const send = screen.getByRole("button", {name: "发送消息"});
  await waitFor(() => expect(send).toBeEnabled());
  fireEvent.click(send);
  expect(await screen.findByText(count + " 条卖点", {exact: true})).toBeVisible();
  expect(fixture.request.mock.calls.find(([input]) => input.route === "message")?.[0].body)
    .toMatchObject({requestedSellingPointsCount: count, taskSelection: selection});
});

it.each(["AVAILABLE", "UNAVAILABLE"] as const)("requires an exact native selling-points count with planner readiness %s", async (readiness) => {
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  fixture.context.aiWorkbenchPlanningReadiness = readiness;
  const subject = {kind: "own_product", id: operationId, catalogVersion: "3", publicationId: "effective-publication"};
  const scoped = {...conversation, businessScope: {version: "workbench-scope-v1", kind: "general"}};
  fixture.request.mockImplementation(async ({route}) => {
    if (route === "conversation-read") return {conversation: scoped, messages: [], proposals: [], before: "", nativeSellingPointsAvailable: true};
    if (route === "subject-read") return {subject, productKey: "product"};
    if (route === "message") return {state: "COMPLETE", userMessageId: operationId, sourceSequence: 1};
    throw new AIWorkbenchError("INVALID_REQUEST");
  });
  fixture.context.permissions.push("workbench.collection.read");
  render(tree());
  await openProductResources();
  fireEvent.click(await screen.findByRole("button", {name: "选择我的商品"}));
  await screen.findByText(/版本 3/);
  for (const name of ["标题", "描述", "SEO关键词"]) {
    const other = screen.queryByRole<HTMLInputElement>("checkbox", {name});
    if (other?.checked) fireEvent.click(other);
  }
  const sellingPoints = screen.getByRole<HTMLInputElement>("checkbox", {name: "卖点"});
  if (!sellingPoints.checked) fireEvent.click(sellingPoints);
  fireEvent.change(screen.getByLabelText("目标语言"), {target: {value: "en-US"}});
  closeProductResources();
  fireEvent.change(screen.getByLabelText("需求"), {target: {value: "根据已保存资料生成卖点"}});
  const send = screen.getByRole("button", {name: "发送消息"});
  const count = screen.getByLabelText("卖点条数（必填）");
  expect(count).toBeRequired();
  expect(send).toBeDisabled();
  fireEvent.click(send);
  expect(fixture.request.mock.calls.some(([input]) => input.route === "message")).toBe(false);
  fireEvent.change(count, {target: {value: "0"}});
  expect(send).toBeDisabled();
  fireEvent.change(count, {target: {value: "5"}});
  await waitFor(() => expect(send).toBeEnabled());
  fireEvent.click(send);
  await waitFor(() => expect(fixture.request.mock.calls.find(([input]) => input.route === "message")?.[0].body)
    .toMatchObject({requestedSellingPointsCount: 5, taskSelection: {subject, parameters: {sellingPoints: true, targetLanguage: "en-US"}}}));
});

it.each(["create", "revise"] as const)("sends a skill %s after selecting native selling points without a valid count", async (action) => {
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  fixture.context.aiWorkbenchChatTurnsReady = true;
  fixture.context.aiWorkbenchChatIntentReadiness = "AVAILABLE";
  const subject = {kind: "own_product", id: operationId, catalogVersion: "3", publicationId: "effective-publication"};
  const scoped = {...conversation, businessScope: {version: "workbench-scope-v1", kind: "general"}};
  const skill = {version: 2, digest: "a".repeat(64)};
  const draft = {name: "title", displayName: "标题", description: "整理标题", instructions: "保留已有品牌和型号。"};
  const messages = action === "create" ? [] : [{ID: operationId, ConversationID: conversationId, Sequence: 1,
    Author: "ASSISTANT", Content: "技能", CreatedAt: conversation.CreatedAt, kind: "AGENT_SKILL_REF", turnKey: operationId}];
  fixture.request.mockImplementation(async ({route}) => {
    if (route === "conversation-read") return {conversation: scoped, messages, proposals: [], before: "", nativeSellingPointsAvailable: true};
    if (route === "subject-read") return {subject, productKey: "product"};
    if (route === "skill-authoring-catalog") return {skill: {...skill, id: operationId, name: "创建技能", description: "创建个人标题技能"}, ready: true};
    if (route === "chat-turn-read") return {state: "COMPLETE", kind: "CREATE_TITLE_SKILL", skill,
      authoring: {key: operationId, generationKey: operationId, revision: operationId, state: "COMPLETE",
        requirement: "生成", billing: "committed", savePending: false, savedSkillId: null, draft}};
    if (route === "skill-authoring-validate") return {valid: true};
    if (route === "chat-turn-submit") return {state: "COMPLETE", kind: "CLARIFY"};
    throw new AIWorkbenchError("INVALID_REQUEST");
  });
  fixture.context.permissions.push("workbench.collection.read");
  render(tree());
  await openProductResources();
  fireEvent.click(await screen.findByRole("button", {name: "选择我的商品"}));
  await screen.findByText(/版本 3/);
  for (const name of ["标题", "描述", "SEO关键词"]) {
    const other = screen.queryByRole<HTMLInputElement>("checkbox", {name});
    if (other?.checked) fireEvent.click(other);
  }
  const sellingPoints = screen.getByRole<HTMLInputElement>("checkbox", {name: "卖点"});
  if (!sellingPoints.checked) fireEvent.click(sellingPoints);
  closeProductResources();
  const count = screen.getByLabelText("卖点条数（必填）");
  if (action === "revise") fireEvent.change(count, {target: {value: "0"}});
  fireEvent.change(screen.getByLabelText("需求"), {target: {value: "先整理卖点"}});
  const send = screen.getByRole("button", {name: "发送消息"});
  expect(send).toBeDisabled();

  if (action === "create") {
    fireEvent.click(screen.getByRole("button", {name: "资源与能力"}));
    fireEvent.click(screen.getByRole("button", {name: "技能"}));
    fireEvent.click(await screen.findByRole("button", {name: /创建技能.*官方 v2/}));
  } else {
    fireEvent.click(await screen.findByRole("button", {name: "让 Chat 修改"}));
  }
  const content = "请在标题规范里保留型号";
  fireEvent.change(screen.getByLabelText("需求"), {target: {value: content}});
  await waitFor(() => expect(send).toBeEnabled());
  expect(screen.queryByLabelText("卖点条数（必填）")).toBeNull();
  fireEvent.click(send);
  const expected = action === "create" ? {content, creatorOnly: true}
    : {content, skill, revision: {root: operationId, baseRevision: operationId, snapshot: draft}};
  await waitFor(() => expect(fixture.request).toHaveBeenCalledWith(expect.objectContaining({route: "chat-turn-submit", body: expected})));
  expect(fixture.request.mock.calls.some(([input]) => input.route === "message")).toBe(false);
});

it("sends the ordinary acquisition title without planner readiness", async () => {
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  fixture.context.aiWorkbenchPlanningReadiness = "UNAVAILABLE";
  const subject = {kind: "acquisition", id: operationId, catalogVersion: "3", publicationId: "effective-publication"};
  const scoped = {...conversation, businessScope: {version: "workbench-scope-v1", kind: "general"}};
  fixture.request.mockImplementation(async ({route}) => {
    if (route === "conversation-read") return {conversation: scoped, messages: [], proposals: [], before: "", nativeAcquisitionTitleAvailable: true};
    if (route === "subject-read") return {subject, productKey: "product"};
    if (route === "message") return {state: "COMPLETE", userMessageId: operationId, sourceSequence: 1};
    throw new AIWorkbenchError("INVALID_REQUEST");
  });
  render(tree());
  fireEvent.click(await screen.findByRole("button", {name: "选择采集商品"}));
  await screen.findByText(/版本 3/);
  const title = screen.getByRole<HTMLInputElement>("checkbox", {name: "标题"});
  if (!title.checked) fireEvent.click(title);
  for (const name of ["描述", "卖点", "SEO关键词"]) {
    const other = screen.getByRole<HTMLInputElement>("checkbox", {name});
    if (other.checked) fireEvent.click(other);
  }
  fireEvent.change(screen.getByLabelText("目标语言"), {target: {value: "en-US"}});
  fireEvent.change(screen.getByLabelText("需求"), {target: {value: "用采集资料生成英文标题"}});
  const description = screen.getByRole("checkbox", {name: "描述"});
  fireEvent.click(description);
  expect(screen.getByRole("button", {name: "发送消息"})).toBeDisabled();
  fireEvent.click(description);
  const send = screen.getByRole("button", {name: "发送消息"});
  await waitFor(() => expect(send).toBeEnabled());
  fireEvent.click(send);
  await waitFor(() => expect(fixture.request.mock.calls.find(([input]) => input.route === "message")?.[0].body).toEqual({
    content: "用采集资料生成英文标题", budgetVersion: "responses-authorized-budget-v1",
    taskSelection: {subject, capability: "product.content.localize", parameters: {title: true, targetLanguage: "en-US"}},
  }));
});

it.each([
  ["发送消息", undefined],
  ["直接准备内容方案", true],
])("uses the normal description message with only native readiness via %s", async (label, prepare) => {
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  fixture.context.aiWorkbenchPlanningReadiness = "UNAVAILABLE";
  const subject = {kind: "own_product", id: operationId, catalogVersion: "3", publicationId: "effective-publication"};
  const scoped = {...conversation, businessScope: {version: "workbench-scope-v1", kind: "general"}};
  fixture.request.mockImplementation(async ({route}) => {
    if (route === "conversation-read") return {conversation: scoped, messages: [], proposals: [], before: "", nativeDescriptionAvailable: true};
    if (route === "subject-read") return {subject, productKey: "product"};
    if (route === "message") return {state: "COMPLETE", userMessageId: operationId, sourceSequence: 1};
    throw new AIWorkbenchError("INVALID_REQUEST");
  });
  render(tree());
  fireEvent.click(await screen.findByRole("button", {name: "选择我的商品"}));
  await screen.findByText(/版本 3/);
  const description = screen.getByRole<HTMLInputElement>("checkbox", {name: "描述"});
  if (!description.checked) fireEvent.click(description);
  for (const name of ["标题", "卖点", "SEO关键词"]) {
    const other = screen.getByRole<HTMLInputElement>("checkbox", {name});
    if (other.checked) fireEvent.click(other);
  }
  fireEvent.change(screen.getByLabelText("目标语言"), {target: {value: "en-US"}});
  fireEvent.change(screen.getByLabelText("需求"), {target: {value: "用已保存资料生成描述"}});
  const button = screen.getByRole("button", {name: label});
  const title = screen.getByRole<HTMLInputElement>("checkbox", {name: "标题"});
  fireEvent.click(title);
  expect(screen.getByRole("button", {name: "发送消息"})).toBeDisabled();
  expect(screen.queryByRole("button", {name: "直接准备内容方案"})).toBeNull();
  fireEvent.click(title);
  const ready = label === "发送消息" ? button : screen.getByRole("button", {name: label});
  await waitFor(() => expect(ready).toBeEnabled());
  fireEvent.click(ready);
  await waitFor(() => expect(fixture.request.mock.calls.find(([input]) => input.route === "message")?.[0].body)
    .toEqual({
      content: "用已保存资料生成描述", budgetVersion: "responses-authorized-budget-v1",
      taskSelection: {subject, capability: "product.content.localize", parameters: {description: true, targetLanguage: "en-US"}},
      ...(prepare ? {prepareProductContent: true} : {}),
    }));
});

it("creates content intent from a saved own product without an acquisition or title route and restores its exact unknown request",async()=>{
 fixture.context.aiWorkbenchExecutionKind="product.content.localize";fixture.context.aiWorkbenchTitleReadiness="UNAVAILABLE";
 const subject={kind:"own_product",id:operationId,catalogVersion:"3",publicationId:"effective-publication"};
 fixture.request.mockImplementation(async({route})=>{
  if(route==="conversation-read")return {conversation,messages:[],proposals:[],before:""};
  if(route==="subject-read")return {subject,productKey:"product"};
  throw new AIWorkbenchError("OUTCOME_UNKNOWN");
 });
 const view=render(tree());await screen.findByText("开始讨论");
 expect(screen.queryByLabelText("采集操作 ID")).toBeNull();
 fireEvent.click(screen.getByRole("button",{name:"选择我的商品"}));await screen.findByText(/版本 3/);
 fireEvent.click(screen.getByRole("checkbox",{name:"卖点"}));
 fireEvent.change(screen.getByLabelText("需求"),{target:{value:"整理描述与卖点"}});
 fireEvent.click(screen.getByRole("button",{name:"发送消息"}));await screen.findByRole("button",{name:"重试同一消息"});
 const original=fixture.request.mock.calls.find(([v])=>v.route==="message")![0];
 expect(original.body).toEqual({content:"整理描述与卖点",budgetVersion:"responses-authorized-budget-v1",taskSelection:{subject,capability:"product.content.localize",parameters:{targetLanguage:"en-US",description:true,sellingPoints:true}}});
 expect(screen.getByLabelText("目标语言")).toBeDisabled();expect(screen.getByRole("button",{name:"选择我的商品"})).toBeDisabled();
 view.unmount();render(tree());await screen.findByRole("button",{name:"重试同一消息"});
 await waitFor(()=>expect(screen.getByRole("button",{name:"重试同一消息"})).toBeEnabled());
 fireEvent.click(screen.getByRole("button",{name:"重试同一消息"}));
 await waitFor(()=>expect(fixture.request.mock.calls.filter(([v])=>v.route==="message")).toHaveLength(2));
 expect(fixture.request.mock.calls.filter(([v])=>v.route==="message")[1][0]).toMatchObject({key:original.key,body:original.body});
});

it.each(["NOT_FOUND","DEPENDENCY_UNAVAILABLE","PERMISSION_DENIED","PLANNER_UNKNOWN"])("recovers an uncertain ordinary message without automatic resend (%s)",async lookupCode=>{
  const general={...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}};
  const submitted=()=>fixture.request.mock.calls.filter(([entry])=>entry.route==="message").map(([entry])=>entry);
  const receipt={state:"COMPLETE",plainReply:"chat-plain-reply-v2",userMessageId:operationId,assistantMessageId:"22222222-2222-4222-8222-222222222222",sourceSequence:1};
  fixture.request.mockImplementation(async ({route,path})=>{
    if(route==="conversation-read")return {conversation:general,messages:[],proposals:[],before:"",plainReplyAvailable:true};
    if(route==="message"){
      if(submitted().length===1)throw new AIWorkbenchError("OUTCOME_UNKNOWN");
      return receipt;
    }
    if(route==="plain-reply-read"){
      expect(path).toBe("chat/conversations/"+conversationId+"/plain-replies/"+submitted()[0].key);
      if(lookupCode==="PLANNER_UNKNOWN")return {...receipt,state:"PLANNER_UNKNOWN",assistantMessageId:""};
      throw new AIWorkbenchError(lookupCode);
    }
    return {};
  });
  const view=render(tree());
  const input=await screen.findByLabelText("需求");
  await waitFor(()=>expect(input).toBeEnabled());
  fireEvent.change(input,{target:{value:"保留原来的消息"}});
  fireEvent.click(screen.getByRole("button",{name:"发送消息"}));
  await screen.findByRole("button",{name:"核对原消息"});
  view.unmount();render(tree());
  const lookup=await screen.findByRole("button",{name:"核对原消息"});
  await waitFor(()=>expect(lookup).toBeEnabled());
  const retryName="重新提交原消息";
  expect(screen.queryByRole("button",{name:retryName})).toBeNull();
  await act(async()=>{fireEvent.click(lookup)});
  if(lookupCode!=="NOT_FOUND"){
    await screen.findByText(lookupCode==="PLANNER_UNKNOWN" ? /本次结果未能确认/ : /还无法确认回复/);
    expect(screen.queryByRole("button",{name:retryName})).toBeNull();
    expect(submitted()).toHaveLength(1);
    return;
  }
  const retry=await screen.findByRole("button",{name:retryName});
  expect(retry).toBeEnabled();
  expect(submitted()).toHaveLength(1);
  expect(screen.getByLabelText("需求")).toHaveValue("保留原来的消息");
  fireEvent.click(retry);
  await waitFor(()=>expect(submitted()).toHaveLength(2));
  expect(submitted()[1]).toMatchObject({path:submitted()[0].path,key:submitted()[0].key,body:submitted()[0].body});
  await waitFor(()=>expect(screen.getByLabelText("需求")).toBeEnabled());
  expect(screen.getByLabelText("需求")).toHaveValue("");
  expect(screen.queryByRole("button",{name:retryName})).toBeNull();
});

it("keeps an oversized own-product request editable and offers a new conversation", async () => {
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  const subject = {kind: "own_product", id: operationId, catalogVersion: "3", publicationId: "effective-publication"};
  fixture.request.mockImplementation(async ({route}) => {
    if (route === "conversation-read") return {conversation, messages: [], proposals: [], before: ""};
    if (route === "subject-read") return {subject, productKey: "product"};
    throw new AIWorkbenchError("INPUT_TOO_LARGE", false);
  });
  render(tree());
  await screen.findByText("开始讨论");
  fireEvent.click(screen.getByRole("button", {name: "选择我的商品"}));
  await screen.findByText(/版本 3/);
  const input = screen.getByLabelText("需求");
  fireEvent.change(input, {target: {value: "整理已有商品描述"}});
  fireEvent.click(screen.getByRole("button", {name: "发送消息"}));
  expect(await screen.findByText(/新建会话后重新选择商品、语言和字段/)).toBeVisible();
  expect(input).toHaveValue("整理已有商品描述");
  expect(input).toBeEnabled();
  expect(screen.getByRole("link", {name: "新建会话"})).toBeVisible();
});

it("offers recent project turns after a proven rejection and recovers the exact explicit request", async () => {
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  const subject = {kind:"own_product", id:operationId, catalogVersion:"3", publicationId:"effective-publication"};
  const projectConversation = {...conversation, businessScope:{version:"workbench-scope-v1", kind:"project", projectId:operationId}};
  const history = [{ID:operationId, Author:"ASSISTANT", Sequence:2, CreatedAt:"2026-01-01T00:00:00Z", Content:"前面的回复仍然可见"}];
  const sent = () => fixture.request.mock.calls.filter(([input]) => input.route === "message");
  fixture.request.mockImplementation(async ({route}) => {
    if (route === "conversation-read") return {conversation:projectConversation, messages:history, proposals:[], before:""};
    if (route === "subject-read") return {subject, productKey:"product"};
    if (route === "message" && sent().length <= 2) throw new AIWorkbenchError("PROJECT_RECENT_HISTORY_AVAILABLE", false);
    if (route === "message") return {state:"PLANNER_UNKNOWN"};
    if (route === "message-receipt") return {state:"READY_TO_DISPATCH"};
    throw new Error(route);
  });
  const view = render(tree());
  await screen.findByText("前面的回复仍然可见");
  fireEvent.click(screen.getByRole("button", {name:"选择我的商品"}));
  await screen.findByText(/版本 3/);
  const input = screen.getByLabelText("需求");
  fireEvent.change(input, {target:{value:"确认按原商品资料写卖点"}});
  await waitFor(() => expect(screen.getByRole("button", {name:"发送消息"})).toBeEnabled());
  fireEvent.click(screen.getByRole("button", {name:"发送消息"}));
  await waitFor(() => expect(sent()).toHaveLength(1));
  await screen.findByRole("button", {name:"用最近对话继续"});
  expect(sent()[0][0].body).not.toHaveProperty("useRecentProjectHistory");
  expect(input).toBeEnabled();
  expect(input).toHaveValue("确认按原商品资料写卖点");
  expect(screen.getByText("前面的回复仍然可见")).toBeVisible();

  fireEvent.change(input, {target:{value:"确认生成英文卖点供审核"}});
  expect(screen.queryByRole("button", {name:"用最近对话继续"})).toBeNull();
  await waitFor(() => expect(screen.getByRole("button", {name:"发送消息"})).toBeEnabled());
  fireEvent.click(screen.getByRole("button", {name:"发送消息"}));
  const useRecent = await screen.findByRole("button", {name:"用最近对话继续"});
  await waitFor(() => expect(useRecent).toBeEnabled());
  fireEvent.click(useRecent);
  const lookup = await screen.findByRole("button", {name:"核对原消息"});
  await waitFor(() => expect(lookup).toBeEnabled());
  const ordinary = sent()[1][0];
  const explicit = sent()[2][0];
  expect(explicit.key).not.toBe(ordinary.key);
  expect(explicit.body).toEqual({...ordinary.body, useRecentProjectHistory:true});
  view.unmount();
  render(tree());
  const recovered = await screen.findByRole("button", {name:"核对原消息"});
  await waitFor(() => expect(recovered).toBeEnabled());
  expect(sent()).toHaveLength(3);
  fireEvent.click(recovered);
  await waitFor(() => expect(fixture.request.mock.calls.some(([r]) => r.route === "message-receipt")).toBe(true));
  expect(sent()).toHaveLength(3);
  expect(fixture.request.mock.calls.find(([r])=>r.route==="message-receipt")?.[0]).toMatchObject({key:explicit.key,body:explicit.body});
  expect(screen.getByText(/原请求选择使用.*项目.*最近完整对话/)).toBeVisible();
  expect(screen.queryByRole("button",{name:"重新提交原消息"})).toBeNull();
  const resume = await screen.findByRole("button", {name:"继续处理原消息"});
  expect(screen.getByText(/继续处理可能首次调用模型并产生费用/)).toBeVisible();
  expect(sent()).toHaveLength(3);
  fireEvent.click(resume);
  await waitFor(() => expect(sent()).toHaveLength(4));
  expect(sent()[3][0]).toMatchObject({key:explicit.key,body:explicit.body});
  await waitFor(()=>expect(screen.queryByRole("button",{name:"继续处理原消息"})).toBeNull());
});

it("sends the authorized short description trial only after explicitly choosing it", async () => {
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  fixture.context.aiWorkbenchPlanningReadiness = "NEEDS_CONFIGURATION";
  fixture.context.aiWorkbenchExecutionReadiness = "NEEDS_CONFIGURATION";
  const subject = {kind: "own_product", id: operationId, catalogVersion: "3", publicationId: "effective-publication"};
  const commandKey = "faa2979d-a722-4c33-b943-2cbc631d57c5";
  fixture.request.mockImplementation(async ({route}) => {
    if (route === "conversation-read") return {conversation, messages: [], proposals: [], before: "",
      shortDescriptionPilot: {commandKey, maximumMicropoints: 18_400_000}};
    if (route === "subject-read") return {subject, productKey: "product"};
    if (route === "message" && fixture.request.mock.calls.filter(([input]) => input.route === "message").length === 2) {
      return {state: "PLANNER_INVALID_OUTPUT", sourceSequence: 1, userMessageId: operationId};
    }
    throw new AIWorkbenchError("OUTCOME_UNKNOWN");
  });
  render(tree());
  const trial = await screen.findByRole("button", {name: "用千问试写短描述"});
  expect(trial).toBeDisabled();
  expect(screen.getByText(/最多预留 18.4 AI 点/)).toBeVisible();
  fireEvent.click(screen.getByRole("button", {name: "选择我的商品"}));
  await screen.findByText(/版本 3/);
  fireEvent.change(screen.getByLabelText("需求"), {target: {value: "写一段简短介绍"}});
  await waitFor(() => expect(trial).toBeEnabled());
  fireEvent.click(screen.getByRole("checkbox", {name: "卖点"}));
  expect(trial).toBeDisabled();
  fireEvent.click(screen.getByRole("checkbox", {name: "卖点"}));
  expect(fixture.request.mock.calls.some(([input]) => input.route === "message")).toBe(false);
  fireEvent.click(trial);
  await screen.findByRole("button", {name: "重试同一消息"});
  expect(fixture.request.mock.calls.find(([input]) => input.route === "message")?.[0]).toMatchObject({
    key: commandKey,
    body: {shortDescriptionPilot: true, content: "写一段简短介绍",
      taskSelection: {subject, capability: "product.content.localize", parameters: {targetLanguage: "en-US", description: true}}},
  });
  fireEvent.click(screen.getByRole("button", {name: "重试同一消息"}));
  expect(await screen.findByText("这次千问试写未能生成可确认的方案，已按实际用量扣点。原需求已保留。需要再试千问时，请联系管理员。")).toBeVisible();
  expect(screen.queryByRole("button", {name: "重试同一消息"})).not.toBeInTheDocument();
  expect(screen.getByLabelText("需求")).toHaveValue("写一段简短介绍");
  const submissions = fixture.request.mock.calls.filter(([input]) => input.route === "message");
  expect(submissions).toHaveLength(2);
  expect(submissions[1][0]).toMatchObject({key: commandKey, body: submissions[0][0].body});
});

it.each([true,false])("retains optional execution details without interrupting content confirmation (owned=%s)",async usageOnly=>{
 fixture.context.aiWorkbenchExecutionKind="product.content.localize";fixture.context.aiWorkbenchTitleReadiness="UNAVAILABLE";
 const proposal={id:operationId,digest:"a".repeat(64),sourceSequence:1,kind:"product.content.localize",goalSummary:"整理描述与卖点",taskSelection:{subject:{kind:"own_product",id:operationId,catalogVersion:"3",publicationId:"effective-publication"},capability:"product.content.localize",parameters:{targetLanguage:"en-US",description:true,sellingPoints:true}},detailsAvailable:true,titleProfileReady:false,executionProfileReady:true,executionAuthorized:true,humanReviewRequired:true,providerId:"provider",modelId:"execution-B",usageOnly,maximumTokens:6000,maximumCostMicros:1000,currency:"CNY",maximumSteps:8,maximumModelCalls:3,maximumRuntimeSeconds:60,...(!usageOnly&&{estimatedMicropoints:"1200000",maximumMicropoints:"2000000"})};
 fixture.request.mockImplementation(async({route})=>{if(route==="conversation-read")return {conversation,messages:[{ID:operationId,Sequence:1,Author:"USER",Content:"需求",CreatedAt:conversation.CreatedAt}],proposals:[proposal],before:""};throw new AIWorkbenchError("OUTCOME_UNKNOWN")});
 render(tree());expect(await screen.findByRole("button",{name:"确认并创建任务"})).toBeEnabled();
 expect(screen.queryByRole("link",{name:"设为定时任务"})).toBeNull();expect(fixture.request.mock.calls.some(([input])=>input.route==="schedule-availability")).toBe(false);
 expect(screen.getByText("en-US · 描述、卖点")).toBeVisible();
 expect(screen.queryByText("卖点条数")).not.toBeInTheDocument();
 expect(screen.getByText("模型规划不会直接修改商品。")).toBeVisible();
 expect(screen.getByText(/execution-B/)).toBeVisible();
 expect(screen.getByText(usageOnly?/企业自有账号.*直接向服务商付费/:/平台模型.*当前企业.*AI 点数/)).toBeVisible();
 if(!usageOnly){
   const historicalDetail=screen.getByText("2 AI 点");
   expect(historicalDetail).not.toBeVisible();
   fireEvent.click(screen.getByText("查看执行详情"));expect(historicalDetail).toBeVisible();
   expect(screen.getByRole("button",{name:"确认并创建任务"})).toBeEnabled();
   fireEvent.click(screen.getByText("查看执行详情"));expect(historicalDetail).not.toBeVisible();
 }
 expect(fixture.request.mock.calls.filter(([r])=>r.method==="POST")).toHaveLength(0);
 expect(screen.queryByText(/6000 tokens|1000 μCNY|3 次模型调用/)).not.toBeInTheDocument();
 fixture.context.aiWorkbenchExecutionReadiness="NEEDS_CONFIGURATION";
 cleanup();render(tree());expect(await screen.findByRole("button",{name:"确认并创建任务"})).toBeDisabled();
});

it.each([
  ["ready", "本次试用已核对，等待确认执行。"],
  ["unavailable", "本次试用暂不能执行，已有方案仍可查看。"],
  ["quote_only", "原试用记录可查看。如需生成，请从正常入口发起。"],
] as const)("shows private verification as %s without a regular confirmation button", async (contentVerificationState, label) => {
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  sessionStorage.setItem(`ai-workbench:confirm:user-a:org-a:${conversationId}`, JSON.stringify({
    [operationId]: {key: conversationId, pending: true},
  }));
  const proposal = {id: operationId, digest: "a".repeat(64), sourceSequence: 1, kind: "product.content.localize",
    goalSummary: "生成商品卖点", sellingPointsCount: 5, detailsAvailable: true, contentVerificationState,
    executionProfileReady: contentVerificationState === "ready", executionAuthorized: true, humanReviewRequired: true};
  fixture.request.mockImplementation(async ({route}) => {
    if (route === "conversation-read") return {conversation, messages: [{ID: operationId, Sequence: 1, Author: "USER",
      Content: "写五条卖点", CreatedAt: conversation.CreatedAt}], proposals: [proposal], before: ""};
    throw new AIWorkbenchError("INVALID_REQUEST");
  });
  render(tree());
  expect(await screen.findByText(label)).toBeVisible();
  expect(screen.queryByText(/提案的执行配置已变化/)).not.toBeInTheDocument();
  expect(screen.queryByRole("button", {name: "确认并创建任务"})).not.toBeInTheDocument();
  expect(screen.queryByRole("button", {name: "核对原确认请求"})).not.toBeInTheDocument();
});

it("reads an historical single-generation record without offering confirmation", async () => {
  const proposal = {id: operationId, digest: "a".repeat(64), sourceSequence: 1, kind: "product.content.localize",
    goalSummary: "生成商品卖点", sellingPointsCount: 5, detailsAvailable: true, contentVerificationState: "one_shot_ready",
    executionProfileReady: false, executionAuthorized: false, humanReviewRequired: true,
    estimatedMicropoints: "12675000", maximumMicropoints: "13258000"};
  fixture.request.mockImplementation(async ({route}) => {
    if (route === "conversation-read") return {conversation, messages: [{ID: operationId, Sequence: 1, Author: "USER",
      Content: "写五条卖点", CreatedAt: conversation.CreatedAt}], proposals: [proposal], before: "", contentVerificationConfirmationOnly: true};
    if (route === "confirm") throw new AIWorkbenchError("OUTCOME_UNKNOWN");
    throw new AIWorkbenchError("INVALID_REQUEST");
  });
  render(tree());
  expect(await screen.findByText("13.258 AI 点")).toBeVisible();
  expect(screen.getByText("原试用记录可查看。如需生成，请从正常入口发起。")).toBeVisible();
  expect(screen.queryByRole("button", {name: "确认单次生成"})).not.toBeInTheDocument();
  expect(fixture.request.mock.calls.filter(([request]) => request.route === "confirm")).toHaveLength(0);
});

it("shows the frozen selling-point count and the original requirements before confirmation", async () => {
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  const goalStart = "𠮷".repeat(80);
  const requirements = goalStart + "仅使用已核实的容量和材质资料。";
  const proposal = {id: operationId, digest: "a".repeat(64), sourceSequence: 1, kind: "product.content.localize",
    goalSummary: "生成商品卖点", userRequirements: [requirements], sellingPointsCount: 2, detailsAvailable: true,
    executionProfileReady: true, executionAuthorized: true, humanReviewRequired: true};
  fixture.request.mockImplementation(async ({route}) => {
    if (route === "conversation-read") return {conversation, messages: [{ID: operationId, Sequence: 1, Author: "USER",
      Content: "用已核实资料写两条英文卖点", CreatedAt: conversation.CreatedAt}], proposals: [proposal], before: ""};
    throw new AIWorkbenchError("INVALID_REQUEST");
  });
  render(tree());
  expect(await screen.findByText("2 条卖点")).toBeVisible();
  expect(screen.getByText(goalStart + "…")).toBeVisible();
  const summary = screen.getByText("查看完整要求");
  expect(screen.getByText(requirements)).not.toBeVisible();
  fireEvent.click(summary);
  expect(screen.getByText(requirements)).toBeVisible();
  expect(screen.getByRole("button", {name: "确认并创建任务"})).toBeEnabled();
});

it.each([true, false])("releases an oversized knowledge confirmation with project access %s", async available => {
  fixture.context.projectCenterAvailable = available;
  if (available) fixture.context.permissions.push("workbench.project.read");
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  const proposal = {id: operationId, digest: "a".repeat(64), sourceSequence: 1, kind: "product.content.localize",
    goalSummary: "生成商品卖点", knowledgeBaseId: conversationId, sellingPointsCount: 5, detailsAvailable: true,
    executionProfileReady: true, executionAuthorized: true, humanReviewRequired: true};
  fixture.request.mockImplementation(async ({route}) => {
    if (route === "conversation-read") return {conversation, messages:[{ID:operationId,Sequence:1,Author:"USER",
      Content:"生成商品卖点",CreatedAt:conversation.CreatedAt}], proposals:[proposal], before:""};
    if (route === "confirm") throw new AIWorkbenchError("KNOWLEDGE_CONTEXT_TOO_LARGE");
    throw new AIWorkbenchError("INVALID_REQUEST");
  });
  render(tree());
  fireEvent.click(await screen.findByRole("button",{name:"确认并创建任务"}));
  expect(await screen.findByText(/移除或更换知识库/)).toBeVisible();
  expect(screen.getByLabelText("需求")).toBeEnabled();
  expect(JSON.parse(sessionStorage.getItem("ai-workbench:confirm:user-a:org-a:"+conversationId)!)[operationId]).toBeUndefined();
  const stale = screen.getByRole("button",{name:"确认并创建任务"});
  expect(stale).toBeDisabled();
  fireEvent.click(stale);
  expect(fixture.request.mock.calls.filter(([call])=>call.route === "confirm")).toHaveLength(1);
  expect(fixture.push).not.toHaveBeenCalled();
});

it("keeps the proposal and reuses its confirmation key after a point shortage", async () => {
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  const taskId = "5892474d-1c8a-47e4-9550-45ed946e8197";
  const proposal = { id: operationId, digest: "a".repeat(64), sourceSequence: 1, kind: "product.content.localize",
    goalSummary: "拟写英文描述", taskSelection: { subject: {kind:"own_product", id:operationId, catalogVersion:"3",
      publicationId:"effective-publication"}, capability:"product.content.localize", parameters:{targetLanguage:"en-US",description:true}},
    detailsAvailable:true, executionProfileReady:true, executionAuthorized:true, humanReviewRequired:true };
  let funded = false;
  fixture.request.mockImplementation(async ({route}) => {
    if (route === "conversation-read") return {conversation, messages:[{ID:operationId,Sequence:1,Author:"USER",
      Content:"拟写英文描述",CreatedAt:conversation.CreatedAt}], proposals:[proposal], before:""};
    if (route === "confirm") {
      if (!funded) throw new AIWorkbenchError("CONTENT_POINTS_INSUFFICIENT", undefined, undefined, undefined, "6447001");
      return {task:{id:taskId}};
    }
    throw new AIWorkbenchError("INVALID_REQUEST");
  });
  const view = render(tree());
  const confirm = await screen.findByRole("button", {name:"确认并创建任务"});
  fireEvent.click(confirm);
  expect(await screen.findByText("启动生成需预留 6.447001 AI 点。补足额度后，可确认原方案。")).toBeVisible();
  expect(confirm).toBeEnabled();
  expect(fixture.push).not.toHaveBeenCalled();
  view.unmount();
  funded = true;
  render(tree());
  fireEvent.click(await screen.findByRole("button", {name:"确认并创建任务"}));
  await waitFor(() => expect(fixture.push).toHaveBeenCalledWith(`/workbench/ai/tasks/${taskId}`));
  const attempts = fixture.request.mock.calls.filter(([input]) => input.route === "confirm");
  expect(attempts).toHaveLength(2);
  expect(attempts[1][0].key).toBe(attempts[0][0].key);
});

const firstStore = "77777777-7777-4777-8777-777777777777";
const secondStore = "88888888-8888-4888-8888-888888888888";
const projectId = "22222222-2222-4222-8222-222222222222";
const projectStore = (storeId: string) => ({
  scope: { version: "workbench-scope-v1", kind: "project", projectId, storeId },
  confirmation: storeId === firstStore ? scopeConfirmation : "b".repeat(64),
  projectName: "内容项目",
  storeName: storeId === firstStore ? "甲店" : "乙店",
});

it("hides project operations while recovering the original project save without a model", async () => {
  fixture.context.projectCenterAvailable = true;
  fixture.context.permissions.push("workbench.project.manage");
  fixture.context.aiWorkbenchPlanningReadiness = "NEEDS_CONFIGURATION";
  fixture.connection.mockResolvedValue({connectionStatus:"connected",version:1,observedAt:"2026-10-03T00:00:00Z"});
  fixture.request.mockResolvedValue({options:[{scope:{version:"workbench-scope-v1",kind:"store",storeId:firstStore},confirmation:scopeConfirmation,storeName:"甲店"}],next:"",incomplete:false});
  fixture.projectRequest.mockRejectedValueOnce(new ProjectError("OUTCOME_UNKNOWN"))
    .mockResolvedValueOnce({id:projectId,revision:1,replayed:true});
  const original={key:operationId,body:{title:"夏季商品",goal:"完善英文描述",kind:"STORE_OPERATIONS",dueDate:"",storeId:firstStore},owner:{userId:"user-a",organizationId:"org-a"},context:"new:general"};
  sessionStorage.setItem('ai-workbench:project-create:["user-a","org-a","new:general"]',JSON.stringify(original));
  render(<QueryClientProvider client={client}><ChatPage mode="new" /></QueryClientProvider>);
  expect(screen.queryByRole("button",{name:/项目操作/})).toBeNull();
  expect(fixture.projectRequest).not.toHaveBeenCalled();
  const save = await screen.findByRole("button",{name:"核对原创建项目请求"});
  await waitFor(()=>expect(save).toBeEnabled());
  fireEvent.click(save);
  await screen.findByText("创建结果待确认，请核对原请求。");
  await waitFor(()=>expect(screen.getByRole("button",{name:"核对原创建项目请求"})).toBeEnabled());
  fireEvent.click(screen.getByRole("button",{name:"核对原创建项目请求"}));
  expect(await screen.findByRole("link",{name:"查看项目"})).toHaveAttribute("href", `/workbench/ai/projects/${projectId}`);
  expect(fixture.projectRequest.mock.calls[0][4].body).toEqual({title:"夏季商品",goal:"完善英文描述",kind:"STORE_OPERATIONS",dueDate:"",storeId:firstStore});
  expect(fixture.projectRequest.mock.calls[0][4]).toEqual(fixture.projectRequest.mock.calls[1][4]);
  expect(fixture.request.mock.calls.some(([call])=>call.method==="POST")).toBe(false);
});

it("continues a rebound project in a fresh conversation with the unsent draft and a fresh store choice", async () => {
  fixture.context.projectCenterAvailable = true;
  fixture.context.permissions.push("workbench.project.read");
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  fixture.search.set("projectTask","1");
  const fixed = {...conversation,businessScope:projectStore(firstStore).scope};
  const movedId = "33333333-3333-4333-8333-333333333333";
  const oldChoice = {kind:"store",storeId:firstStore,scopeConfirmation:scopeConfirmation,connectionVersion:1};
  const key = (purpose:string,where:string) => `ai-workbench:${purpose}:${JSON.stringify(["user-a","org-a",where])}`;
  sessionStorage.setItem(key("store-choice",`conversation:${conversationId}`),JSON.stringify(oldChoice));
  fixture.connection.mockResolvedValue({connectionStatus:"connected",version:1,observedAt:"2026-10-03T00:00:00Z"});
  const subject={kind:"own_product",id:operationId,catalogVersion:"3",publicationId:"effective-publication"};
  const taskId="44444444-4444-4444-8444-444444444444";
  let planned=false;
  fixture.request.mockImplementation(async ({route,path})=>{
    if(route==="conversation-read"){
      if(!path.includes(movedId+"?"))return {conversation:fixed,messages:[],proposals:[],before:""};
      const proposal={id:operationId,digest:scopeConfirmation,sourceSequence:1,kind:"product.content.localize",goalSummary:"整理英文描述",businessScope:projectStore(secondStore),selectedStoreId:secondStore,selectedStoreName:"乙店",taskSelection:{subject,capability:"product.content.localize",parameters:{targetLanguage:"en-US",description:true}},detailsAvailable:true,titleProfileReady:false,executionProfileReady:true,executionAuthorized:true,humanReviewRequired:true};
      return {conversation:{...fixed,ID:movedId,businessScope:projectStore(secondStore).scope},messages:planned?[{ID:operationId,Sequence:1,Author:"USER",Content:"未提交的项目草稿",CreatedAt:conversation.CreatedAt}]:[],proposals:planned?[proposal]:[],before:""};
    }
    if(route==="subject-read")return {subject,productKey:"product"};
    if(route==="message"){planned=true;return {state:"COMPLETE"};}
    if(route==="confirm")return {task:{id:taskId}};
    if(route==="scope-options"){
      const item=path.includes("kind=store")?{scope:{version:"workbench-scope-v1",kind:"store",storeId:firstStore},confirmation:scopeConfirmation,storeName:"甲店"}:projectStore(secondStore);
      const b={scope:{version:"workbench-scope-v1",kind:"store",storeId:secondStore},confirmation:"b".repeat(64),storeName:"乙店"};
      return {options:path.includes("kind=store")?(path.includes("storeId="+firstStore)?[item]:[b]):[item],next:"",incomplete:false};
    }
    if(route==="conversation-create")return {conversation:{...fixed,ID:movedId,businessScope:projectStore(secondStore).scope}};
    throw new Error("unexpected request: "+route);
  });
  render(tree());
  await waitFor(()=>expect(screen.getByLabelText("需求")).toBeEnabled());
  fireEvent.change(screen.getByLabelText("需求"),{target:{value:"未提交的项目草稿"}});
  cleanup();
  render(tree());
  await waitFor(()=>expect(screen.getByLabelText("需求")).toHaveValue("未提交的项目草稿"));
  fireEvent.click(await screen.findByRole("button",{name:"在新对话中继续"}));
  await waitFor(()=>expect(fixture.push).toHaveBeenCalledWith(`/workbench/ai/chat/new?projectId=${projectId}&projectTask=1&recheckStore=1`));
  expect(sessionStorage.getItem(key("store-choice",`conversation:${conversationId}`))).toBe(JSON.stringify(oldChoice));
  expect(fixture.request.mock.calls.some(([call])=>call.method==="POST")).toBe(false);
  cleanup();
  fixture.search.set("projectId",projectId);
  fixture.search.set("recheckStore","1");
  render(<QueryClientProvider client={client}><ChatPage mode="new" /></QueryClientProvider>);
  await waitFor(()=>expect(screen.getByLabelText("需求")).toHaveValue("未提交的项目草稿"));
  const open = await screen.findByRole("button",{name:"开启项目会话"});
  await waitFor(()=>expect(open).toBeEnabled());
  fireEvent.click(open);
  await waitFor(()=>expect(fixture.push).toHaveBeenCalledWith(`/workbench/ai/chat/${movedId}?projectTask=1`));
  const mutation = fixture.request.mock.calls.map(([call])=>call).filter(call=>call.method==="POST");
  expect(mutation.map(call=>call.route)).toEqual(["conversation-create"]);
  expect(mutation[0].body).toEqual({scopeSelection:{kind:"project",projectId},scopeConfirmation:"b".repeat(64)});
  expect(sessionStorage.getItem(key("store-choice",`conversation:${movedId}`))).toBeNull();
  cleanup();
  fixture.search.delete("projectId");
  fixture.search.delete("recheckStore");
  render(<QueryClientProvider client={client}><ChatPage mode="detail" conversationId={movedId} /></QueryClientProvider>);
  await waitFor(()=>expect(screen.getByLabelText("需求")).toHaveValue("未提交的项目草稿"));
  const generate = await screen.findByRole("button",{name:"生成方案"});
  expect(generate).toBeDisabled();
  fireEvent.click(screen.getByRole("button",{name:"选择店铺"}));
  fireEvent.click(await screen.findByRole("button",{name:"乙店"}));
  fireEvent.click(screen.getByRole("button",{name:"确认关联"}));
  fireEvent.click(screen.getByRole("button",{name:"选择我的商品"}));
  await waitFor(()=>expect(generate).toBeEnabled());
  fireEvent.click(generate);
  const approve=await screen.findByRole("button",{name:"确认并创建任务"});
  await waitFor(()=>expect(approve).toBeEnabled());
  fireEvent.click(approve);
  expect(await screen.findByRole("link",{name:"查看任务"})).toHaveAttribute("href","/workbench/ai/tasks/"+taskId);
  const calls=fixture.request.mock.calls.map(([call])=>call).filter(call=>call.method==="POST");
  expect(calls.map(call=>call.route)).toEqual(["conversation-create","message","confirm"]);
  expect(calls[1]).toMatchObject({path:"chat/conversations/"+movedId+"/messages",body:{content:"未提交的项目草稿",storeChoice:{kind:"store",storeId:secondStore},taskSelection:{parameters:{description:true}}}});
});

it("keeps an uncertain planning request on the original conversation and store after a project rebind", async () => {
  fixture.context.projectCenterAvailable = true;
  fixture.context.permissions.push("workbench.project.read");
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  fixture.search.set("projectTask","1");
  const bind = projectStore(firstStore);
  const body = {content:"原已提交规划",taskSelection:{subject:{kind:"own_product",id:operationId,catalogVersion:"3",publicationId:"publication-3"},capability:"product.content.localize",parameters:{targetLanguage:"en-US",description:true}},
    storeChoice:{kind:"store",storeId:firstStore,scopeConfirmation,connectionVersion:1}};
  const pendingStorage = "ai-workbench:pending-message-v2:"+JSON.stringify(["user-a","org-a",conversationId]);
  const pending = {key:operationId,body,route:"message",owner:{userId:"user-a",organizationId:"org-a"},conversationId};
  sessionStorage.setItem(pendingStorage,JSON.stringify(pending));
  fixture.request.mockImplementation(async ({route})=>{
    if(route==="conversation-read")return {conversation:{...conversation,businessScope:bind.scope},messages:[],proposals:[],before:""};
    if(route==="scope-options")return {options:[projectStore(secondStore)],next:"",incomplete:false};
    if(route==="message")return {state:"PLANNER_UNKNOWN"};
    throw new Error("unexpected route "+route);
  });
  render(tree());
  const recovery = await screen.findByRole("button",{name:"重试同一消息"});
  const move = await screen.findByRole("button",{name:"在新对话中继续"});
  expect(move).toBeDisabled();
  expect(fixture.request.mock.calls.some(([call])=>call.method==="POST")).toBe(false);
  await waitFor(()=>expect(recovery).toBeEnabled());
  fireEvent.click(recovery);
  await waitFor(()=>expect(move).toBeEnabled());
  expect(fixture.request.mock.calls.filter(([call])=>call.method==="POST").map(([call])=>({path:call.path,key:call.key,body:call.body})))
    .toEqual([{path:"chat/conversations/"+conversationId+"/messages",key:operationId,body}]);
  fireEvent.click(move);
  expect(fixture.push).toHaveBeenCalled();
  expect(sessionStorage.getItem("ai-workbench:compose:"+JSON.stringify(["user-a","org-a","project:"+projectId]))).toBeNull();
  expect(screen.getByLabelText("需求")).toHaveValue(body.content);
});

it.each(["saved","archived"] as const)("replays the original confirmation across a project rebind when it was %s", async outcome => {
  fixture.context.projectCenterAvailable = true;
  fixture.context.permissions.push("workbench.project.read");
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  fixture.search.set("projectTask","1");
  const bind = projectStore(firstStore);
  const confirmationId = "55555555-5555-4555-8555-555555555555";
  const originalTask = "66666666-6666-4666-8666-666666666666";
  const confirmationStorage = "ai-workbench:confirm:user-a:org-a:"+conversationId;
  sessionStorage.setItem(confirmationStorage,JSON.stringify({[confirmationId]:{key:operationId,pending:true}}));
  fixture.request.mockImplementation(async ({route})=>{
    if(route==="conversation-read")return {conversation:{...conversation,businessScope:bind.scope},messages:[],proposals:[],before:""};
    if(route==="scope-options")return {options:[projectStore(secondStore)],next:"",incomplete:false};
    if(route==="confirm-receipt"){if(outcome==="archived")throw new AIWorkbenchError("CONVERSATION_ARCHIVED");return {task:{id:originalTask,conversationId,proposalId:confirmationId}};}
    throw new Error("unexpected route "+route);
  });
  render(tree());
  const recovery = await screen.findByRole("button",{name:"核对原确认请求"});
  expect(await screen.findByRole("button",{name:"在新对话中继续"})).toBeDisabled();
  fireEvent.click(recovery);
  await waitFor(()=>expect(fixture.request.mock.calls.filter(([call])=>call.route==="confirm-receipt")).toHaveLength(1));
  expect(fixture.request.mock.calls.some(([call])=>call.route==="confirm")).toBe(false);
  expect(fixture.request.mock.calls.find(([call])=>call.route==="confirm-receipt")![0]).toMatchObject({
    path:"chat/conversations/"+conversationId+"/proposals/"+confirmationId+"/confirm/receipt",key:operationId,
  });
  const savedReceipt=()=>JSON.parse(sessionStorage.getItem(confirmationStorage)!)[confirmationId];
  if(outcome==="saved") {
    expect(await screen.findByRole("link",{name:"查看任务"})).toHaveAttribute("href","/workbench/ai/tasks/"+originalTask);
    expect(savedReceipt()).toEqual({key:operationId,taskId:originalTask});
  } else {
    await screen.findByText(/该会话已归档，不能继续发送消息/);
    expect(savedReceipt()).toEqual({key:operationId,pending:true});
    expect(screen.queryByRole("button",{name:"继续确认并创建原任务"})).toBeNull();
  }
});

it("keeps a private confirmation unavailable when the original proposal is hidden", async () => {
  fixture.context.projectCenterAvailable = true;
  fixture.context.permissions.push("workbench.project.read");
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  fixture.search.set("projectTask", "1");
  const binding = projectStore(firstStore);
  sessionStorage.setItem("ai-workbench:confirm:user-a:org-a:"+conversationId,
    JSON.stringify({[operationId]: {key: conversationId, pending: true}}));
  fixture.request.mockImplementation(async ({route}) => {
    if (route === "conversation-read") return {conversation: {...conversation, businessScope: binding.scope},
      contentVerificationConfirmationOnly: true, messages: [], proposals: [], before: ""};
    if (route === "scope-options") return {options: [projectStore(secondStore)], next: "", incomplete: false};
    throw new AIWorkbenchError("INVALID_REQUEST");
  });
  render(tree());
  await waitFor(() => expect(screen.getByRole("button", {name: "在新对话中继续"})).toBeEnabled());
  expect(screen.queryByRole("button", {name: "核对原确认请求"})).not.toBeInTheDocument();
  expect(fixture.request.mock.calls.some(([call]) => call.route === "confirm")).toBe(false);
});

it("reconciles an old project conversation create before accepting the rebound scope", async () => {
  fixture.context.projectCenterAvailable = true;
  fixture.context.permissions.push("workbench.project.read");
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  fixture.search.set("projectId",projectId);
  fixture.search.set("projectTask","1");
  fixture.search.set("recheckStore","1");
  const original = {scopeSelection:{kind:"project",projectId},scopeConfirmation};
  const pending = {key:operationId,body:original,draft:"尚未提交的需求",context:"project:"+projectId,owner:{userId:"user-a",organizationId:"org-a"},projectTask:true};
  sessionStorage.setItem("ai-workbench:pending-create-v2:"+JSON.stringify(["user-a","org-a"]),JSON.stringify(pending));
  fixture.request.mockImplementation(async ({route})=>{
    if(route==="scope-options")return {options:[projectStore(secondStore)],next:"",incomplete:false};
    if(route==="conversation-create")return {conversation:{...conversation,businessScope:projectStore(firstStore).scope},replay:true};
    throw new Error("unexpected route "+route);
  });
  render(<QueryClientProvider client={client}><ChatPage mode="new" /></QueryClientProvider>);
  expect(fixture.request.mock.calls.some(([call])=>call.method==="POST")).toBe(false);
  const retry=await screen.findByRole("button",{name:"核对原创建请求"});
  await waitFor(()=>expect(retry).toBeEnabled());
  fireEvent.click(retry);
  await waitFor(()=>expect(fixture.push).toHaveBeenCalledWith("/workbench/ai/chat/"+conversationId+"?projectTask=1"));
  const posts=fixture.request.mock.calls.filter(([call])=>call.method==="POST");
  expect(posts).toHaveLength(1);
  expect(posts[0][0]).toMatchObject({route:"conversation-create",key:operationId,body:original});
});

it("does not reenable an old project proposal after reloading a newer unsent draft", async () => {
  fixture.context.projectCenterAvailable = true;
  fixture.context.permissions.push("workbench.project.read");
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  fixture.search.set("projectTask","1");
  const bind=projectStore(firstStore);
  const storageScope=JSON.stringify(["user-a","org-a",conversationId]);
  sessionStorage.setItem("ai-workbench:resolved-draft:"+storageScope,JSON.stringify({id:operationId,text:"修改后的目标"}));
  sessionStorage.setItem("ai-workbench:store-choice:"+JSON.stringify(["user-a","org-a","conversation:"+conversationId]),JSON.stringify({kind:"store",storeId:firstStore,scopeConfirmation,connectionVersion:1}));
  fixture.connection.mockResolvedValue({connectionStatus:"connected",version:1,observedAt:"2026-10-03T00:00:00Z"});
  fixture.request.mockImplementation(async ({route,path})=>{
    if(route==="scope-options"){
      const selected=path.includes("kind=store")?{scope:{version:"workbench-scope-v1",kind:"store",storeId:firstStore},confirmation:scopeConfirmation,storeName:"甲店"}:bind;
      return {options:[selected],next:"",incomplete:false};
    }
    if(route==="conversation-read")return {conversation:{...conversation,businessScope:bind.scope},messages:[{ID:operationId,Sequence:1,Author:"USER",Content:"原目标",CreatedAt:conversation.CreatedAt}],
      proposals:[{id:operationId,digest:scopeConfirmation,sourceSequence:1,kind:"product.content.localize",goalSummary:"原目标",businessScope:bind,selectedStoreId:firstStore,selectedStoreName:"甲店",detailsAvailable:true,executionProfileReady:true,executionAuthorized:true}],before:""};
    throw new Error("unexpected route "+route);
  });
  render(tree());
  await waitFor(()=>expect(screen.getByLabelText("需求")).toHaveValue("修改后的目标"));
  await screen.findByText("本次任务店铺：甲店");
  expect(screen.getByRole("button",{name:"确认并创建任务"})).toBeDisabled();
});

it.each([false,true])("sends the single Chat input with automatic or manual creator selection (%s)",async manual=>{
 fixture.context.aiWorkbenchChatTurnsReady=true;fixture.context.aiWorkbenchChatIntentReadiness="AVAILABLE";
 fixture.context.aiWorkbenchStoreChoiceSelected=manual;
 const selected={id:operationId,name:"创建技能",description:"创建个人标题技能",version:2,digest:"a".repeat(64)};
 fixture.request.mockImplementation(async({route})=>{
  if(route==="conversation-read")return {conversation:{...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}},messages:[],proposals:[],before:""};
  if(route==="skill-authoring-catalog")return {skill:selected,ready:true,scripts:true};
  if(route==="chat-turn-submit")return {state:"COMPLETE",kind:"CLARIFY"};
  throw new AIWorkbenchError("OUTCOME_UNKNOWN");
 });
 render(tree());await screen.findByRole("button",{name:"选择技能"});
 if(manual){fireEvent.click(screen.getByRole("button",{name:"选择技能"}));fireEvent.click(await screen.findByRole("button",{name:/创建技能.*官方 v2/}));}
 expect(screen.queryByText("进入技能创作")).toBeNull();expect(screen.queryByLabelText("技能需求")).toBeNull();
 fireEvent.change(screen.getByLabelText("需求"),{target:{value:"创建保留型号的标题技能"}});
 fireEvent.click(screen.getByRole("button",{name:"发送消息"}));
 await waitFor(()=>expect(fixture.request).toHaveBeenCalledWith(expect.objectContaining({route:"chat-turn-submit",body:{content:"创建保留型号的标题技能",...(manual?{creatorOnly:true}:{})}})));
 if(manual){
  await screen.findByText(/请说明要创建的技能用途/);
  expect(screen.getByLabelText("需求")).toHaveValue("创建保留型号的标题技能");
 }
 expect(fixture.request.mock.calls.some(([v])=>v.route==="skill-authoring-start"||v.route==="store-route")).toBe(false);
});

it("keeps the original skill draft open for editing after collapsing and reopening",async()=>{
 fixture.search.set("skillAuthoring","1");
 const job={key:operationId,generationKey:operationId,revision:operationId,state:"COMPLETE",requirement:"生成",billing:"committed",savePending:false,savedSkillId:null,draft:{name:"title",displayName:"原始技能",description:"处理标题",instructions:"原规则"}};
 fixture.request.mockImplementation(async({route})=>{
  if(route==="conversation-read")return {conversation,messages:[],proposals:[],before:""};
  if(route==="skill-authoring-list")return {drafts:[job],next:""};
  if(route==="skill-authoring-validate")return {valid:true};
  return {skill:null,ready:false};
 });
 try {
  render(tree());
  fireEvent.click(await screen.findByRole("button",{name:"原始技能"}));
  fireEvent.change(await screen.findByLabelText("正文"),{target:{value:"保留编辑"}});
  fireEvent.click(screen.getByRole("button",{name:"收起"}));
  expect(screen.queryByRole("textbox",{name:"正文"})).toBeNull();
  fireEvent.click(screen.getByRole("button",{name:"选择技能"}));
  fireEvent.click(await screen.findByRole("button",{name:"查看本会话的标题技能草稿"}));
  expect(await screen.findByLabelText("正文")).toHaveValue("保留编辑");
 }finally{
  fixture.search.delete("skillAuthoring");
 }
});

it.each([false,true])("finds older text drafts without a general creator (title only=%s)",async titleOnly=>{
 const old={key:operationId,generationKey:operationId,purpose:"chat-text",state:"UNKNOWN",requirement:"整理说明",billing:"pending",savePending:false,savedSkillId:null,draft:null};
 const title={version:2,digest:"a".repeat(64),name:"标题技能",description:"只处理标题"};
 fixture.request.mockImplementation(async({route})=>{
  if(route==="conversation-read")return {conversation:{...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}},messages:[],proposals:[],before:""};
  if(route==="skill-authoring-list")return {drafts:[old],next:""};
  if(route==="skill-authoring-catalog")return {skill:titleOnly?title:null,ready:titleOnly};
  if(route==="skill-authoring-recover-generation")return old;
  return {items:[],nextCursor:""};
 });
 render(tree());
 fireEvent.click(await screen.findByRole("button",{name:"选择技能"}));
 fireEvent.click(await screen.findByRole("button",{name:"查看本会话的文字技能草稿"}));
 expect(await screen.findByLabelText("技能需求")).toBeDisabled();
 fireEvent.click(await screen.findByRole("button",{name:"查看待核实的生成"}));
 fireEvent.click(await screen.findByRole("button",{name:"核实原生成请求"}));
 await waitFor(()=>expect(fixture.request.mock.calls.some(([v])=>v.route==="skill-authoring-recover-generation"&&v.path.endsWith(operationId+"/recover-generation"))).toBe(true));
 expect(fixture.request.mock.calls.some(([v])=>v.route==="skill-authoring-start")).toBe(false);
});

it("preserves the text skill requirement and draft edits after collapsing and reopening",async()=>{
 const skill={id:operationId,version:3,digest:"a".repeat(64),name:"创建技能",description:"创建文字技能"};
 const job={key:operationId,revision:operationId,purpose:"chat-text",state:"COMPLETE",billing:"usage_only",savePending:false,
  draft:{name:"handoff",displayName:"交接笔记整理",description:"整理交接事项",instructions:"原规则"}};
 fixture.search.set("skillAuthoring","1");
 fixture.search.set("skillVersion","3");
 fixture.search.set("skillDigest",skill.digest);
 fixture.request.mockImplementation(async({route})=>{
  if(route==="conversation-read")return {conversation:{...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}},messages:[],proposals:[],before:""};
  if(route==="skill-authoring-list")return {drafts:[job],next:""};
  if(route==="skill-authoring-validate")return {valid:true};
  return {skill,ready:true};
 });
 async function collapseAndResume(label:string) {
  fireEvent.click(screen.getByRole("button",{name:"收起"}));
  expect(screen.queryByRole("textbox",{name:label})).toBeNull();
  fireEvent.click(screen.getByRole("button",{name:"选择技能"}));
  fireEvent.click(await screen.findByRole("button",{name:"查看本会话的文字技能草稿"}));
 }
 try {
  render(tree());
  fireEvent.change(await screen.findByLabelText("技能需求"),{target:{value:"整理交接待办"}});
  await collapseAndResume("技能需求");
  expect(await screen.findByLabelText("技能需求")).toHaveValue("整理交接待办");
  fireEvent.click(await screen.findByRole("button",{name:"交接笔记整理"}));
  expect(screen.getByText("企业自有模型 · 硕米只记录用量")).toBeVisible();
  fireEvent.change(await screen.findByLabelText("正文"),{target:{value:"保留人工编辑"}});
  fireEvent.change(screen.getByLabelText("让 Chat 修改"),{target:{value:"补充截止日期"}});
  await collapseAndResume("正文");
  expect(await screen.findByLabelText("正文")).toHaveValue("保留人工编辑");
  expect(screen.getByLabelText("让 Chat 修改")).toHaveValue("补充截止日期");
 }finally{
  for(const key of ["skillAuthoring","skillVersion","skillDigest"])fixture.search.delete(key);
 }
});

it.each([false,true])("does not advertise skill creation when this old or project-task conversation cannot start it (%s)",async projectSelected=>{
 fixture.context.aiWorkbenchChatTurnsReady=true;
 fixture.context.aiWorkbenchChatIntentReadiness="AVAILABLE";
 fixture.context.projectCenterAvailable=projectSelected;
 if(projectSelected)fixture.search.set("projectTask","1");
 const storageScope=JSON.stringify(["user-a","org-a",conversationId]);
 sessionStorage.setItem("ai-workbench:resolved-draft:"+storageScope,JSON.stringify({
  id:operationId,text:"把交接笔记整理成待办表",clarifySkillPurpose:true
 }));
 const fixed=projectSelected?{...conversation,businessScope:{version:"workbench-scope-v1",kind:"project",projectId:operationId}}:conversation;
 fixture.request.mockImplementation(async({route})=>{
  if(route==="conversation-read")return {conversation:fixed,messages:[],proposals:[],before:""};
  if(route==="skill-authoring-catalog")return {skill:{version:3,name:"创建技能",digest:"a".repeat(64),description:"创建文字技能"},ready:true};
  return {options:[],next:"",incomplete:false};
 });
 render(tree());
 await screen.findByText(/原需求已保留/);
 fireEvent.click(await screen.findByRole("button",{name:"选择技能"}));
 expect(await screen.findByRole("link",{name:"管理我的技能"})).toBeVisible();
 expect(screen.queryByRole("button",{name:/创建技能/})).toBeNull();
 expect(screen.queryByRole("button",{name:"用这段需求创建通用文字技能"})).toBeNull();
 expect(fixture.request.mock.calls.some(([query])=>query.route==="skill-authoring-catalog")).toBe(false);
 fixture.search.delete("projectTask");
});

it("preserves the project and acquisition context when going from a conversation to a title skill",async()=>{
 const prior=new URLSearchParams(fixture.search);
 for(const key of [...fixture.search.keys()])fixture.search.delete(key);
 fixture.search.set("projectTask","1");
 fixture.search.set("operationId",operationId);
 fixture.search.set("skillAuthoring","0");
 fixture.skillRequest.mockImplementation(async(_scope,path)=>({items:path==="organization/candidates"||path==="organization/candidates?skillId="+operationId+"&version=2&digest="+"a".repeat(64)?[{
  skill:{id:operationId,owner:{kind:"PLATFORM",id:"official"}},version:2,
  package:{target:"product-title",name:"保留型号的标题技能",description:"验收技能",digest:"a".repeat(64)}
 }]:[]}));
 try {
  render(tree());
  fireEvent.click(await screen.findByRole("button",{name:"选择技能"}));
  fireEvent.click(await screen.findByRole("button",{name:/保留型号的标题技能/}));
  const href=(await screen.findByRole("link",{name:"前往标题处理页"})).getAttribute("href");
  expect(new URL(href!,"https://navigation.invalid").searchParams.get("skill_chat"))
   .toBe("/workbench/ai/chat/"+conversationId+"?projectTask=1&operationId="+operationId);
 }finally{
  for(const key of [...fixture.search.keys()])fixture.search.delete(key);
  for(const [key,value] of prior)fixture.search.append(key,value);
 }
});

it("does not record or submit a new oversized UTF-8 title skill revision",async()=>{
 fixture.context.aiWorkbenchChatTurnsReady=true;
 fixture.context.aiWorkbenchChatIntentReadiness="AVAILABLE";
 const scoped={...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}};
 const messages=[{ID:operationId,ConversationID:conversationId,Sequence:1,Author:"ASSISTANT",Content:"技能",CreatedAt:conversation.CreatedAt,kind:"AGENT_SKILL_REF",turnKey:operationId}];
 const packageDraft={name:"title",displayName:"标题",description:"整理",instructions:"规".repeat(16384),script:{description:"格式化",source:"<".repeat(4096)}};
 const skill={version:2,digest:"a".repeat(64)};
 fixture.request.mockImplementation(async({route})=>{
  if(route==="conversation-read")return {conversation:scoped,messages,proposals:[],before:""};
  if(route==="chat-turn-read")return {state:"COMPLETE",kind:"CREATE_TITLE_SKILL",skill,authoring:{key:operationId,generationKey:operationId,revision:operationId,state:"COMPLETE",requirement:"生成",billing:"committed",savePending:false,savedSkillId:null,draft:packageDraft}};
  if(route==="skill-authoring-validate")return {valid:true};
  throw new AIWorkbenchError("INVALID_REQUEST",false);
 });
 render(tree());
 fireEvent.click(await screen.findByRole("button",{name:"让 Chat 修改"}));
 const input=screen.getByLabelText("需求");
 fireEvent.change(input,{target:{value:"补充要求"}});
 const send=screen.getByRole("button",{name:"发送消息"});
 await waitFor(()=>expect(send).toBeEnabled());
 fireEvent.click(send);
 expect(await screen.findByText(/请缩短正文或 Python 代码/)).toBeVisible();
 expect(input).toHaveValue("补充要求");
 expect(input).toBeEnabled();
 expect(fixture.request.mock.calls.some(([request])=>request.route==="chat-turn-submit")).toBe(false);
 expect(sessionStorage.getItem("ai-workbench:pending-message-v2:"+JSON.stringify(["user-a","org-a",conversationId]))).toBeNull();
});

it.each([false,undefined] as const)("uses only explicit nonacceptance proof to unlock a stored revision (%s)",async proof=>{
 fixture.context.aiWorkbenchChatTurnsReady=true;
 fixture.context.aiWorkbenchChatIntentReadiness="AVAILABLE";
 const scoped={...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}};
 const pendingKey="ai-workbench:pending-message-v2:"+JSON.stringify(["user-a","org-a",conversationId]);
 const body={content:"保留此需求",skill:{version:2,digest:"a".repeat(64)},revision:{root:operationId,baseRevision:operationId,snapshot:{name:"title",displayName:"标题",description:"整理",instructions:"中".repeat(16384),script:{description:"格式化",source:"a".repeat(16384)}}}};
 sessionStorage.setItem(pendingKey,JSON.stringify({key:operationId,body,route:"chat-turn",owner:{userId:"user-a",organizationId:"org-a"},conversationId}));
 fixture.request.mockImplementation(async({route})=>{
  if(route==="conversation-read")return {conversation:scoped,messages:[],proposals:[],before:""};
  if(route==="chat-turn-submit")throw new AIWorkbenchError("INVALID_REQUEST",proof);
  throw new AIWorkbenchError("OUTCOME_UNKNOWN");
 });
 const view=render(tree());
 const retry=await screen.findByRole("button",{name:"重试同一消息"});
 await waitFor(()=>expect(retry).toBeEnabled());
 fireEvent.click(retry);
 await waitFor(()=>expect(fixture.request).toHaveBeenCalledWith(expect.objectContaining({route:"chat-turn-submit",key:operationId,body})));
 if(proof===false){
  await screen.findByRole("button",{name:"发送消息"});
  expect(screen.getByLabelText("需求")).toBeEnabled();
  expect(sessionStorage.getItem(pendingKey)).toBeNull();
  view.unmount();
  render(tree());
  expect(await screen.findByText("修改当前技能草稿")).toBeVisible();
  fireEvent.click(screen.getByText("编辑保留的技能草稿"));
  const instructions=screen.getByLabelText("正文");
  expect(instructions).toHaveValue(body.revision.snapshot.instructions);
  fireEvent.click(screen.getByText("查看代码"));
  expect(screen.getByLabelText("Python 代码")).toHaveValue(body.revision.snapshot.script.source);
  fireEvent.change(instructions,{target:{value:"保留品牌和型号"}});
  fireEvent.change(screen.getByLabelText("需求"),{target:{value:"补充原要求"}});
  const send=screen.getByRole("button",{name:"发送消息"});
  await waitFor(()=>expect(send).toBeEnabled());
  fireEvent.click(send);
  await waitFor(()=>expect(fixture.request).toHaveBeenCalledWith(expect.objectContaining({
   route:"chat-turn-submit",key:expect.not.stringMatching(operationId),
   body:{...body,content:"补充原要求",revision:{...body.revision,snapshot:{...body.revision.snapshot,instructions:"保留品牌和型号"}}},
  })));
 }else{
  expect(await screen.findByRole("button",{name:"重试同一消息"})).toBeVisible();
  expect(screen.getByLabelText("需求")).toBeDisabled();
  expect(JSON.parse(sessionStorage.getItem(pendingKey)!).body).toEqual(body);
 }
 expect(screen.getByLabelText("需求")).toHaveValue(proof===false?"补充原要求":body.content);
});

it("uses the project example to create a conversation, confirms the edited plan, and reads back a lost save response", async () => {
  for (const key of Array.from(fixture.search.keys())) fixture.search.delete(key);
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  fixture.context.projectCenterAvailable = true;
  fixture.context.permissions = [...fixture.context.permissions, "workbench.project.read", "workbench.project.manage"];
  const fixed = { ...conversation, businessScope: { version: "workbench-scope-v1", kind: "general" } };
  const draftID = "50e58000-e11b-45de-a716-446655440000";
  const projectID = "c08e6d92-be16-4911-87a3-277edfddb591";
  const plan = {
    title: "美国市场杯子选品项目", goal: "比较已核实的价格", kind: "PRODUCT_RESEARCH", dueDate: "",
    plan: { version: 1, stages: [{ title: "对比竞品价格", description: "使用同规格和币种", outcome: "候选清单" }], unverified: ["在售价"] },
  };
  let generation: unknown;
  let saved = false;
  fixture.request.mockImplementation(async ({ route, body }) => {
    switch (route) {
      case "scope-options": return scopeOptions;
      case "project-plan-readiness": return { available: true };
      case "image-question-readiness": return { available: false };
      case "conversation-create": return { conversation: fixed };
      case "conversation-read": return { conversation: fixed, messages: [], proposals: [], before: "" };
      case "project-plan-list": return { plans: generation ? [generation] : [], next: "" };
      case "project-plan-generate":
        generation = { id: draftID, requirement: body.requirement, state: "COMPLETE", draft: plan };
        return generation;
      default: throw new Error("unexpected request " + route);
    }
  });
  fixture.projectRequest.mockImplementation(async (_scope, path, _schema, _signal, intent) => {
    expect(path).toBe(`/from-chat/${conversationId}/${draftID}`);
    if (intent) {
      expect(intent.body.title).toBe("美国杯子竞品计划");
      expect(intent.body.plan.stages[0].title).toBe("对比竞品价格");
      saved = true;
      throw new ProjectError("OUTCOME_UNKNOWN");
    }
    if (!saved) throw new ProjectError("NOT_FOUND");
    return { id: projectID, revision: 1, replayed: true };
  });
  const newPage = render(<QueryClientProvider client={client}><ChatPage mode="new" /></QueryClientProvider>);
  fireEvent.click(await screen.findByRole("button", { name: "发起项目" }));
  fireEvent.click(screen.getByRole("button", { name: /美国市场杯子选品项目/ }));
  expect((screen.getByRole("textbox", { name: "项目需求" }) as HTMLTextAreaElement).value).toMatch(/筛选候选商品/);
  expect(fixture.request.mock.calls.some(([call]) => call.method === "POST")).toBe(false);
  fireEvent.click(screen.getByRole("button", { name: "生成项目计划" }));
  await waitFor(() => expect(fixture.push).toHaveBeenCalledWith(`/workbench/ai/chat/${conversationId}?projectPlan=1`));
  newPage.unmount();

  fixture.search.set("projectPlan", "1");
  render(tree());
  const name = await screen.findByRole("textbox", { name: "项目名称" });
  fireEvent.change(name, { target: { value: "美国杯子竞品计划" } });
  const confirm = screen.getByRole("button", { name: "确认创建项目" });
  await waitFor(() => expect(confirm).toBeEnabled());
  fireEvent.click(confirm);
  expect(await screen.findByRole("link", { name: "查看项目" })).toHaveAttribute("href", `/workbench/ai/projects/${projectID}`);
  expect(fixture.request.mock.calls.filter(([call]) => call.route === "project-plan-generate")).toHaveLength(1);
  expect(fixture.request.mock.calls.some(([call]) => ["chat-turn-submit","message"].includes(call.route))).toBe(false);
  expect(fixture.projectRequest.mock.calls.filter(call => call[4]?.method === "POST")).toHaveLength(1);
});

it.each([
  ["NOT_SENT", "这次需求未发送，可以修改后重新生成。"],
  ["INPUT_LIMIT", "需求超过当前模型可处理的长度。请缩短后再生成。"],
])("recovers a pending project plan on a plain link and unlocks editing after %s", async (terminalState, message) => {
  for (const key of Array.from(fixture.search.keys())) fixture.search.delete(key);
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  fixture.context.projectCenterAvailable = true;
  fixture.context.permissions = [...fixture.context.permissions, "workbench.project.read", "workbench.project.manage"];
  const fixed = { ...conversation, businessScope: { version: "workbench-scope-v1", kind: "general" } };
  const requirement = "先整理美国市场杯子选品阶段";
  const read = Promise.withResolvers<void>();
  const generate = Promise.withResolvers<void>();
  stageProjectPlanGeneration({ userId: "user-a", organizationId: "org-a" }, "member-a", conversationId, operationId, requirement);
  fixture.request.mockImplementation(async ({ route }) => {
    switch (route) {
      case "conversation-read": return { conversation: fixed, messages: [], proposals: [], before: "" };
      case "project-plan-list": return { plans: [], next: "" };
      case "project-plan-readiness": return { available: true };
      case "project-plan-read":
        await read.promise;
        throw new AIWorkbenchError("NOT_FOUND");
      case "project-plan-generate":
        await generate.promise;
        return { id: operationId, requirement, state: terminalState };
      default: throw new Error("unexpected request " + route);
    }
  });
  render(tree());
  const retry = await screen.findByRole("button", { name: "重试原生成请求" });
  await waitFor(() => expect(retry).toBeEnabled());
  expect(screen.getByRole("textbox", { name: "项目需求" })).toHaveValue(requirement);
  expect(fixture.request.mock.calls.every(([call]) => call.method !== "POST")).toBe(true);
  const check = screen.getByRole("button", { name: "核对原生成请求" });
  fireEvent.click(check);
  expect(check).toBeDisabled();
  expect(retry).toBeDisabled();
  expect(screen.getByText("正在核对原生成请求…")).toHaveAttribute("role", "status");
  expect(screen.queryByText("正在生成项目计划…")).toBeNull();
  fireEvent.click(retry);
  await act(async () => read.resolve());
  await screen.findByText("还没有找到这次生成记录。可以用原需求重试。");
  expect(fixture.request).toHaveBeenCalledWith(expect.objectContaining({
    route: "project-plan-read", method: "GET", path: `chat/conversations/${conversationId}/project-plans/${operationId}`,
  }));
  expect(fixture.request.mock.calls.every(([call]) => call.method !== "POST")).toBe(true);
  fireEvent.click(retry);
  expect(check).toBeDisabled();
  expect(retry).toBeDisabled();
  expect(screen.getByText("正在生成项目计划…")).toHaveAttribute("role", "status");
  expect(screen.queryByText("正在核对原生成请求…")).toBeNull();
  fireEvent.click(check);
  expect(fixture.request.mock.calls.filter(([call]) => call.route === "project-plan-read")).toHaveLength(1);
  await act(async () => generate.resolve());
  await screen.findByText(message);
  expect(screen.getByRole("textbox", { name: "项目需求" })).toBeEnabled();
  expect(fixture.request.mock.calls.filter(([call]) => call.method === "POST").map(([call]) => call)).toEqual([
    expect.objectContaining({ route: "project-plan-generate", key: operationId, body: { requirement } }),
  ]);
});

it("drops a late project plan check after losing management rights and preserves read-only recovery", async () => {
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  fixture.context.projectCenterAvailable = true;
  fixture.context.permissions = [...fixture.context.permissions, "workbench.project.read", "workbench.project.manage"];
  const fixed = { ...conversation, businessScope: { version: "workbench-scope-v1", kind: "general" } };
  const requirement = "安排商品资料核对阶段";
  const read = Promise.withResolvers<void>();
  stageProjectPlanGeneration({ userId: "user-a", organizationId: "org-a" }, "member-a", conversationId, operationId, requirement);
  fixture.request.mockImplementation(async ({ route }) => {
    switch (route) {
      case "conversation-read": return { conversation: fixed, messages: [], proposals: [], before: "" };
      case "project-plan-list": return { plans: [], next: "" };
      case "project-plan-readiness": return { available: true };
      case "project-plan-read":
        await read.promise;
        return { id: operationId, requirement, state: "NOT_SENT" };
      default: throw new Error("unexpected request " + route);
    }
  });
  const page = render(tree());
  fireEvent.click(await screen.findByRole("button", { name: "核对原生成请求" }));
  const check = fixture.request.mock.calls.find(([call]) => call.route === "project-plan-read")![0];
  fixture.context.permissions = fixture.context.permissions.filter(value => value !== "workbench.project.manage");
  page.rerender(tree());
  expect(check.signal.aborted).toBe(true);
  await act(async () => read.resolve());
  expect(await screen.findByRole("button", { name: "核对原生成请求" })).toBeEnabled();
  expect(screen.queryByRole("button", { name: "重试原生成请求" })).toBeNull();
  expect(screen.queryByText("正在核对原生成请求…")).toBeNull();
  expect(screen.queryByText("这次需求未发送，可以修改后重新生成。")).toBeNull();
  expect(screen.getByRole("textbox", { name: "项目需求" })).toHaveValue(requirement);
  expect(fixture.request.mock.calls.every(([call]) => call.method !== "POST")).toBe(true);
});

it("uses only the approved Qwen request after a click and recovers it after withdrawal", async () => {
  for (const key of Array.from(fixture.search.keys())) fixture.search.delete(key);
  fixture.search.set("projectPlan", "1");
  fixture.search.set("qwenProjectPlan", "1");
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  fixture.context.projectCenterAvailable = true;
  fixture.context.permissions = [...fixture.context.permissions, "workbench.project.read", "workbench.project.manage"];
  const fixed = { ...conversation, businessScope: { version: "workbench-scope-v1", kind: "general" } };
  const key = `qwen-project-plan:${operationId}`;
  let active = true;
  const requirement = "请为【合成示例】600mL 不锈钢保温杯拟两步计划：先基于已有商品资料拟写英文标题，由我审核采纳；再用采纳后的商品版本拟写英文卖点，由我审核。";
  fixture.request.mockImplementation(async ({ route }) => {
    switch (route) {
      case "conversation-read": return { conversation: fixed, messages: [], proposals: [], before: "" };
      case "project-plan-list": return { plans: [], next: "" };
      case "project-plan-readiness": return active ? { available: true, pilotKey: key } : { available: true };
      case "project-plan-generate": return { id: operationId, requirement, state: "PROCESSING" };
      case "project-plan-read": return { id: operationId, requirement, state: "UNKNOWN" };
      default: throw new Error("unexpected request " + route);
    }
  });
  const first = render(tree());
  await waitFor(() => expect(fixture.request).toHaveBeenCalledWith(expect.objectContaining({
    route: "project-plan-readiness", path: `chat/conversations/project-plans?conversationId=${conversationId}`,
  })));
  expect(screen.queryByRole("button", { name: "美国市场杯子选品项目" })).not.toBeInTheDocument();
  fireEvent.click(await screen.findByRole("button", { name: "合成保温杯英文标题与卖点" }));
  const generate = await screen.findByRole("button", { name: "用千问生成项目计划" });
  expect(screen.getByRole("textbox", { name: "项目需求" })).toHaveAttribute("readonly");
  await waitFor(() => expect(generate).toBeEnabled());
  expect(fixture.request.mock.calls.every(([request]) => request.method !== "POST")).toBe(true);
  fireEvent.click(generate);
  await screen.findByText("正在生成计划。可以核对这次请求的结果。");
  expect(fixture.request).toHaveBeenCalledWith(expect.objectContaining({ route: "project-plan-generate", key, body: { requirement } }));
  first.unmount();
  client.clear();
  active = false;
  fixture.search.delete("qwenProjectPlan");
  fixture.search.delete("projectPlan");
  render(tree());
  const retry = await screen.findByRole("button", { name: "重试原生成请求" });
  expect(retry).toBeDisabled();
  fireEvent.click(screen.getByRole("button", { name: "核对原生成请求" }));
  await screen.findByText("这次试用结果无法确认。请先核对用量和原请求。");
  expect(fixture.request).toHaveBeenCalledWith(expect.objectContaining({
    route: "project-plan-read", method: "GET", path: `chat/conversations/${conversationId}/project-plans/${key}`,
  }));
  expect(screen.getByRole("button", { name: "用千问生成项目计划" })).toBeDisabled();
  expect(fixture.request.mock.calls.filter(([request]) => request.method === "POST")).toHaveLength(1);
});

it("unlocks the approved pilot example after a restored mismatched requirement is refused", async () => {
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  fixture.context.projectCenterAvailable = true;
  fixture.context.permissions = [...fixture.context.permissions, "workbench.project.read", "workbench.project.manage"];
  const fixed = { ...conversation, businessScope: { version: "workbench-scope-v1", kind: "general" } };
  const key = `qwen-project-plan:${operationId}`;
  const requirement = "与批准示例不同的旧需求";
  const scope = { userId: "user-a", organizationId: "org-a" };
  const slot = `shuomi-project-plan:${JSON.stringify([scope.userId, scope.organizationId, "member-a", conversationId, null])}`;
  sessionStorage.setItem(slot, JSON.stringify({ key, requirement, started: true }));
  fixture.request.mockImplementation(async ({ route }) => {
    switch (route) {
      case "conversation-read": return { conversation: fixed, messages: [], proposals: [], before: "" };
      case "project-plan-list": return { plans: [], next: "" };
      case "project-plan-readiness": return { available: true, pilotKey: key };
      case "project-plan-generate": throw new AIWorkbenchError("INVALID_REQUEST");
      default: throw new Error("unexpected request " + route);
    }
  });
  render(tree());
  const retry = await screen.findByRole("button", { name: "重试原生成请求" });
  await waitFor(() => expect(retry).toBeEnabled());
  fireEvent.click(retry);
  await screen.findByText("这次需求未发送。请重新选择试用示例。");
  expect(sessionStorage.getItem(slot)).toBeNull();
  const generate = screen.getByRole("button", { name: "用千问生成项目计划" });
  expect(generate).toBeDisabled();
  fireEvent.click(screen.getByRole("button", { name: "合成保温杯英文标题与卖点" }));
  expect(generate).toBeEnabled();
  expect(fixture.request.mock.calls.filter(([request]) => request.method === "POST")).toHaveLength(1);
});

it("confirms the offered product history without losing the edited requirement or the original receipt", async () => {
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  const subject = {kind:"own_product", id:operationId, catalogVersion:"3", publicationId:"effective-publication"};
  const range = {startSequence:3, sourceSequence:5};
  const history = [
    {ID:"early-message", Author:"USER", Sequence:1, CreatedAt:"2026-01-01T00:00:00Z", Content:"保留所有事实"},
    {ID:"early-reply", Author:"ASSISTANT", Sequence:2, CreatedAt:"2026-01-01T00:01:00Z", Content:"已收到"},
    {ID:"recent-message", Author:"USER", Sequence:3, CreatedAt:"2026-01-01T00:02:00Z", Content:"请使用美式英文"},
    {ID:"recent-reply", Author:"ASSISTANT", Sequence:4, CreatedAt:"2026-01-01T00:03:00Z", Content:"已确认语言"},
  ];
  const sent = () => fixture.request.mock.calls.filter(([input]) => input.route === "message");
  fixture.request.mockImplementation(async ({route}) => {
    if (route === "conversation-read") return {conversation, messages:history, proposals:[], before:""};
    if (route === "subject-read") return {subject, productKey:"product"};
    if (route === "message" && sent().length === 1) {
      throw new AIWorkbenchError("PRODUCT_RECENT_HISTORY_AVAILABLE", false, undefined, undefined, undefined, range);
    }
    if (route === "message") return {state:"PLANNER_UNKNOWN"};
    if (route === "message-receipt") return {state:"PLANNER_UNKNOWN"};
    throw new Error(route);
  });
  render(tree());
  await screen.findByText("请使用美式英文");
  fireEvent.click(screen.getByRole("button", {name:"选择我的商品"}));
  await screen.findByText(/版本 3/);
  const input = screen.getByLabelText("需求");
  fireEvent.change(input, {target:{value:"准备商品英文描述"}});
  fireEvent.click(screen.getByRole("button", {name:"发送消息"}));
  const boundary = await screen.findByRole("link", {name:"查看本次使用的第一条消息"});
  expect(boundary).toHaveAttribute("href", "#product-history-start");
  expect(document.getElementById("product-history-start")).toHaveTextContent("请使用美式英文");
  expect(screen.getByRole("button", {name:"改用完整对话"})).toBeEnabled();
  expect(sent()).toHaveLength(1);
  expect(sent()[0][0].body).not.toHaveProperty("recentProductHistory");
  fireEvent.change(input, {target:{value:"准备商品英文描述。不要声称防漏。"}});
  const accept = screen.getByRole("button", {name:"确认使用这段对话"});
  await waitFor(() => expect(accept).toBeEnabled());
  fireEvent.click(accept);
  const recovered = await screen.findByRole("button", {name:"核对原消息"});
  expect(sent()[1][0].key).not.toBe(sent()[0][0].key);
  expect(sent()[1][0].body).toMatchObject({content:"准备商品英文描述。不要声称防漏。", recentProductHistory:range});
  await waitFor(() => expect(recovered).toBeEnabled());
  fireEvent.click(recovered);
  await waitFor(() => expect(fixture.request.mock.calls.some(([r]) => r.route === "message-receipt")).toBe(true));
  expect(sent()).toHaveLength(2);
  expect(fixture.request.mock.calls.find(([r])=>r.route==="message-receipt")?.[0]).toMatchObject({key:sent()[1][0].key,body:sent()[1][0].body});
  expect(screen.getByText(/第 3 至 4 条消息/)).toBeVisible();
  expect(screen.queryByRole("button",{name:"重新提交原消息"})).toBeNull();
  expect(screen.queryByRole("button",{name:"继续处理原消息"})).toBeNull();
});

it.each(["missing","READY_TO_DISPATCH","PLANNER_UNKNOWN","COMPLETE","failure","denied","changed","recheck","member","replaced","ready-denied","ready-changed"])("checks the exact personal text skill without resending (%s)",async scenario=>{
  const key=crypto.randomUUID(),owner={userId:"user-a",organizationId:"org-a"};
  const body={content:"按规则润色",textSkill:{id:operationId,version:3,digest:"c".repeat(64)}};
  const storage="ai-workbench:pending-message-v2:"+JSON.stringify([owner.userId,owner.organizationId,conversationId]);
  sessionStorage.setItem(storage,JSON.stringify({key,body,route:"message",owner,conversationId,receiptMember:"member-a"}));
  let checks = 0;
  const replacement = JSON.stringify({key:crypto.randomUUID(),body,route:"message",owner,conversationId,receiptMember:"member-a"});
  fixture.request.mockImplementation(async({route})=>{
    if(route==="conversation-read")return {conversation:{...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}},messages:[],proposals:[],before:""};
    if(route==="message-receipt"){
      if (scenario==="replaced") {
        sessionStorage.setItem(storage,replacement);
        return {state:"COMPLETE"};
      }
      if (++checks > 1) throw new AIWorkbenchError("FORBIDDEN",false);
      if (scenario.startsWith("ready-")) return {state:"READY_TO_DISPATCH"};
      if(scenario==="failure"||scenario==="denied")throw new AIWorkbenchError(scenario==="denied"?"FORBIDDEN":"NOT_FOUND");
      return {state:["missing","changed","recheck","member"].includes(scenario)?null:scenario};
    }
    if(route==="message")throw new AIWorkbenchError("OUTCOME_UNKNOWN");
    throw Error(route);
  });
  const view=render(tree());
  const check=await screen.findByRole("button",{name:"核对原消息"});
  await waitFor(()=>expect(check).toBeEnabled());
  expect(screen.queryByRole("button",{name:"继续处理原消息"})).toBeNull();
  fireEvent.click(check);
  const writes=()=>fixture.request.mock.calls.filter(([r])=>r.route==="message");
  await waitFor(()=>expect(fixture.request.mock.calls.some(([r])=>r.route==="message-receipt")).toBe(true));
  expect(writes()).toHaveLength(0);
  expect(fixture.request.mock.calls.find(([r])=>r.route==="message-receipt")?.[0]).toMatchObject({path:`chat/conversations/${conversationId}/messages/receipt`,key,body});
  if (scenario==="replaced"){
    await screen.findByText(/原请求记录已变化/);
    expect(sessionStorage.getItem(storage)).toBe(replacement);
    return;
  }
  if(scenario==="COMPLETE")await waitFor(()=>expect(sessionStorage.getItem(storage)).toBeNull());
  else {
    expect(await screen.findByText(/原文字技能.*版本 3/)).toHaveTextContent(operationId);
    expect(JSON.parse(sessionStorage.getItem(storage)!)).toMatchObject({key,body});
  }
  if(scenario==="member"||scenario==="recheck"){
    await screen.findByRole("button",{name:"重新提交原消息"});
    if(scenario==="member"){
      fixture.context.effectiveMemberId="member-b";
      view.rerender(tree());
      expect(await screen.findByText(/原消息恢复记录不可读取或身份无法确认/)).toBeVisible();
      expect(screen.queryByRole("button",{name:"核对原消息"})).toBeNull();
      expect(screen.queryByDisplayValue(body.content)).toBeNull();
    }else{
      fireEvent.click(check);
      await screen.findByText(/暂时无法核对原消息/);
    }
    expect(writes()).toHaveLength(0);
    expect(JSON.parse(sessionStorage.getItem(storage)!)).toMatchObject({key,body});
  }
  if(scenario==="READY_TO_DISPATCH"||scenario.startsWith("ready-")){
    const resume=await screen.findByRole("button",{name:"继续处理原消息"});
    expect(screen.getByText(/继续处理可能首次调用模型并产生费用/)).toBeVisible();
    expect(screen.queryByRole("button",{name:"重新提交原消息"})).toBeNull();
    expect(writes()).toHaveLength(0);
    if(scenario==="ready-denied"){
      fireEvent.click(check);
      await screen.findByText(/暂时无法核对原消息/);
      expect(writes()).toHaveLength(0);
    }else if(scenario==="ready-changed"){
      sessionStorage.setItem(storage,replacement);
      fireEvent.click(resume);
      await screen.findByText(/原请求记录已变化/);
      expect(writes()).toHaveLength(0);
    }else{
      fireEvent.click(resume);
      await waitFor(()=>expect(writes()).toHaveLength(1));
      expect(writes()[0][0]).toMatchObject({key,body});
    }
  }
  expect(screen.queryByRole("button",{name:"继续处理原消息"})).toBeNull();
  if(scenario==="missing"||scenario==="changed"){
    const retry=await screen.findByRole("button",{name:"重新提交原消息"});
    if(scenario==="changed")sessionStorage.setItem(storage,replacement);
    fireEvent.click(retry);
    if(scenario==="changed"){
      await screen.findByText(/原请求记录已变化/);
      expect(writes()).toHaveLength(0);
    } else {
      await waitFor(()=>expect(writes()).toHaveLength(1));
      expect(writes()[0][0]).toMatchObject({key,body});
    }
  }else expect(screen.queryByRole("button",{name:"重新提交原消息"})).toBeNull();
});
it("starts product planning once under the authorized budget and shows actual usage", async () => {
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  const subject = {kind:"own_product", id:operationId, catalogVersion:"3", publicationId:"effective-publication"};

  const sent = () => fixture.request.mock.calls.filter(([input]) => input.route === "message");
  fixture.request.mockImplementation(async ({route, body}) => {
    if (route === "conversation-read") return {conversation, messages:[], proposals:[], before:""};
    if (route === "subject-read") return {subject, productKey:"product"};

    if (route === "message") return {state:"COMPLETE", estimatedUsage:{tokens:225, chargedMicropoints:"6000000"}};
    throw new Error(route);
  });
  render(tree());
  fireEvent.click(await screen.findByRole("button", {name:"选择我的商品"}));
  await screen.findByText(/版本 3/);
  fireEvent.change(screen.getByLabelText("需求"), {target:{value:"准备商品英文描述"}});
  fireEvent.click(screen.getByRole("button", {name:"发送消息"}));
  const usageDetails=await screen.findByText("查看方案用量详情");
  expect(screen.getByText(/225 Token 用量/)).not.toBeVisible();
  expect(screen.getByText(/已扣除 6 AI 点/)).not.toBeVisible();
  fireEvent.click(usageDetails);expect(screen.getByText(/225 Token 用量/)).toBeVisible();expect(screen.getByText(/已扣除 6 AI 点/)).toBeVisible();
  expect(sent()).toHaveLength(1);
  expect(sent()[0][0].body).toMatchObject({
    content:"准备商品英文描述",
    budgetVersion:"responses-authorized-budget-v1",
  });
  expect(screen.queryByRole("button", {name:"确认费用并发送"})).not.toBeInTheDocument();
});

it("keeps one listing panel when a general conversation also mounts public search", async () => {
 const general={...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}};
 fixture.request.mockResolvedValue({conversation:general,messages:[],proposals:[],before:"",listingAvailable:true});
 fixture.context.permissions.push("workbench.supply.read");
 const duplicateKeys:string[]=[];
 const error=vi.spyOn(console,"error").mockImplementation((message,...args)=>{
  if(typeof message==="string" && message.includes("two children with the same key")) duplicateKeys.push([message,...args].join(" "));
 });
 try {
  const view=render(tree());
  expect(await screen.findByRole("heading",{name:"商品刊登"})).toBeInTheDocument();
  view.rerender(tree());
  expect(screen.getAllByRole("heading",{name:"商品刊登"})).toHaveLength(1);
  expect(duplicateKeys).toEqual([]);
 } finally {
  error.mockRestore();
  fixture.context.permissions.splice(fixture.context.permissions.lastIndexOf("workbench.supply.read"),1);
 }
});


it("retires stored fee approvals without replaying or blocking the conversation",async()=>{
 fixture.context.aiWorkbenchExecutionKind="product.content.localize";
 const subject={kind:"own_product",id:operationId,catalogVersion:"3",publicationId:"effective-publication"};
 const pendingKey="ai-workbench:pending-message-v2:"+JSON.stringify(["user-a","org-a",conversationId]);
 sessionStorage.setItem(pendingKey,JSON.stringify({key:operationId,body:{content:"原商品需求",taskSelection:{subject,capability:"product.content.localize",parameters:{targetLanguage:"en-US",description:true}},estimateConfirmation:{quote:"retired-signature"}},route:"message",owner:{userId:"user-a",organizationId:"org-a"},conversationId}));
 fixture.request.mockImplementation(async ({route})=>{
  if(route==="conversation-read")return {conversation,messages:[],proposals:[],before:""};
  throw new AIWorkbenchError("OUTCOME_UNKNOWN");
 });
 const view=render(tree());
 await screen.findByText(/原费用确认已失效/);
 expect(screen.getByLabelText("需求")).toHaveValue("原商品需求");
 expect(screen.queryByRole("button",{name:"重试同一消息"})).toBeNull();
 expect(sessionStorage.getItem(pendingKey)).toBeNull();
 view.unmount();
 render(tree());
 await waitFor(()=>expect(screen.getByLabelText("需求")).toHaveValue("原商品需求"));
 expect(fixture.request.mock.calls.some(([input])=>input.route==="message")).toBe(false);
});

async function openProductResources(){
 await waitFor(()=>expect(screen.queryByRole("button",{name:"资源与能力"})??screen.queryByRole("button",{name:"选择我的商品"})).toBeEnabled());
 const button=screen.queryByRole("button",{name:"资源与能力"});
 if(button)fireEvent.click(button);
}
function closeProductResources(){
 const button=screen.queryByRole("button",{name:"返回对话"});
 if(button)fireEvent.click(button);
}

it.each(["","  \n","待选商品"])("enters a product conversation with %j without starting a turn",async(text)=>{
  const keys:string[]=[];
  fixture.context.aiWorkbenchExecutionKind="product.content.localize";
  fixture.context.aiWorkbenchChatTurnsReady=true;
  fixture.context.aiWorkbenchChatIntentReadiness="AVAILABLE";
  fixture.context.aiWorkbenchStoreChoiceSelected=true;
  fixture.context.permissions.push("workbench.collection.read","workbench.collection.manage");
  fixture.request.mockImplementation(async ({route,key})=>{
    if(route==="scope-options")return scopeOptions;
    if(route==="conversation-create"){
      keys.push(key);
      if(text&&!text.trim()&&keys.length===1)throw new AIWorkbenchError("OUTCOME_UNKNOWN");
      return {conversation,replay:keys.length>1};
    }
    if(route==="image-question-readiness")return {available:false};
    throw new Error("unexpected request");
  });
  render(<QueryClientProvider client={client}><ChatPage mode="new"/></QueryClientProvider>);
  const start=await screen.findByRole("button",{name:"进入会话选择商品"});
  await waitFor(()=>expect(start).toBeEnabled());
  fireEvent.change(screen.getByLabelText("需求"),{target:{value:text}});
  fireEvent.click(start);
  if(text&&!text.trim()){
    const retry=await screen.findByRole("button",{name:"核对原创建请求"});
    expect(retry).toBeEnabled();fireEvent.click(retry);
  }
  await waitFor(()=>expect(fixture.push).toHaveBeenCalledWith("/workbench/ai/chat/"+conversationId));
  expect(keys).toHaveLength(text&&!text.trim()?2:1);
  expect(new Set(keys).size).toBe(1);
  expect(fixture.request.mock.calls.filter(([v])=>v.method==="POST").map(([v])=>v.route)).toEqual(keys.map(()=>"conversation-create"));
});

it("keeps an in-flight product check open and keeps knowledge out of skill creation",async()=>{
  fixture.context.aiWorkbenchExecutionKind="product.content.localize";
  fixture.context.permissions.push("workbench.collection.read");
  const selected={kind:"own_product",id:operationId,catalogVersion:"3",publicationId:"published"};
  const gate=Promise.withResolvers<{subject:typeof selected}>();
  fixture.knowledge.mockResolvedValue({items:[{id:operationId,name:"品牌知识",state:"ACTIVE"}],pagination:{page:1,pageSize:100,total:1}});
  fixture.request.mockImplementation(async({route})=>{
    if(route==="subject-read")return gate.promise;
    if(route==="conversation-read")return {conversation:{...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}},messages:[],proposals:[],before:""};
    throw new Error("unexpected");
  });
  render(tree());
  await openProductResources();
  fireEvent.click(await screen.findByRole("button",{name:"选择我的商品"}));
  expect(screen.getByRole("button",{name:"返回对话"})).toBeDisabled();
  fireEvent(screen.getByRole("dialog"),new Event("cancel",{cancelable:true}));
  const knowledge=screen.getByRole("button",{name:"模板与知识库"});
  expect(knowledge).toBeDisabled();
  gate.resolve({subject:selected});
  await waitFor(()=>expect(knowledge).toBeEnabled());
  fireEvent.click(knowledge);
  await screen.findByRole("option",{name:"品牌知识"});
  fireEvent.change(screen.getByLabelText("知识库"),{target:{value:operationId}});
  fireEvent.click(screen.getByRole("button",{name:"技能"}));
  expect(screen.queryByRole("button",{name:"官方模板"})).toBeNull();
  closeProductResources();
  fireEvent.change(screen.getByLabelText("需求"),{target:{value:"帮我看看"}});
  fireEvent.click(screen.getByTitle("移除商品"));
  expect(screen.getByRole("button",{name:"发送消息"})).toBeDisabled();
  fireEvent.click(screen.getByTitle("移除知识库"));
  await waitFor(()=>expect(screen.getByRole("button",{name:"发送消息"})).toBeEnabled());
  expect(fixture.request.mock.calls.some(([v])=>v.method==="POST")).toBe(false);
});

it("allows authorized product templates without requesting knowledge bases",async()=>{
  fixture.context.aiWorkbenchExecutionKind="product.content.localize";
  fixture.context.permissions=fixture.context.permissions.filter(p=>p!=="workbench.knowledge.read").concat("workbench.collection.read");
  fixture.templates.mockResolvedValue({items:[{templateId:operationId,agentId:"product.content.agent",name:"英文模板",version:"3",lifecycle:"ACTIVE",targetPlatform:"product"}],nextCursor:""});
  fixture.request.mockImplementation(async({route})=>{
    if(route==="subject-read")return {subject:{kind:"own_product",id:operationId,catalogVersion:"3",publicationId:"published"}};
    if(route==="conversation-read")return {conversation:{...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}},messages:[],proposals:[],before:""};
    throw new Error("unexpected");
  });
  render(tree());
  await openProductResources();
  fireEvent.click(await screen.findByRole("button",{name:"选择我的商品"}));
  await screen.findByText(/版本 3/);
  fireEvent.click(screen.getByRole("button",{name:"模板与知识库"}));
  const option=await screen.findByRole("option",{name:"英文模板"});
  expect(option).toBeVisible();
  expect(fixture.knowledge).not.toHaveBeenCalled();
  expect(screen.queryByLabelText("知识库")).toBeNull();
});


it.each(["title","description","direct description","combined only","plan title","plan description","wrong item","archived","bound","unavailable"])("selects the saved intake by its current subject without sending (%s)",async scenario=>{
  fixture.context.aiWorkbenchExecutionKind="product.content.localize";
  fixture.context.permissions.push("workbench.collection.read","workbench.collection.manage");
  const plan=scenario.startsWith("plan ");
  if(scenario==="direct description"||scenario==="combined only")fixture.context.aiWorkbenchPlanningReadiness="UNAVAILABLE";
  const withStore=scenario==="plan description";
  if(withStore){
    sessionStorage.setItem("ai-workbench:store-choice:"+JSON.stringify(["user-a","org-a","conversation:"+conversationId]),JSON.stringify({kind:"store",storeId:conversationId,scopeConfirmation,connectionVersion:1}));
    fixture.connection.mockResolvedValue({connectionStatus:"connected",version:1,observedAt:"2026-12-10T00:00:00Z"});
  }
  if(scenario==="unavailable")fixture.context.aiWorkbenchExecutionReadiness="UNAVAILABLE";
  const itemId="22222222-2222-4222-8222-222222222222";
  const subject={kind:"own_product",id:scenario==="wrong item"?operationId:itemId,catalogVersion:"4",publicationId:"saved-publication"};
  const scoped={...conversation,Archived:scenario==="archived",businessScope:{version:"workbench-scope-v1",kind:"general"}};
  fixture.request.mockImplementation(async ({route})=>{
    if(route==="scope-options")return {options:[{scope:{version:"workbench-scope-v1",kind:"store",storeId:conversationId},storeName:"Shopify 1613",confirmation:scopeConfirmation}],next:"",incomplete:false};
    if(route==="conversation-read")return {conversation:scoped,ownProductIntakeAvailable:true,
      directProductContentPurposes:!plan&&scenario!=="unavailable" ? [scenario==="combined only"?"product.content.combined":scenario.endsWith("description")?"product.content.description":"product.content.title"] : undefined,nativeDescriptionAvailable:scenario==="description",
      messages:[{ID:operationId,ConversationID:conversationId,Sequence:1,Author:"USER",Content:"录入",CreatedAt:conversation.CreatedAt,kind:"OWN_PRODUCT_INTAKE",listingBound:scenario==="bound"}],proposals:[],before:""};
    if(route==="own-intake-read")return {state:"saved",messageId:operationId,itemId,title:"Desk tray"};
    if(route==="subject-read")return {subject,productKey:"current-product"};
    if(route==="message")return {state:"COMPLETE",sourceSequence:2,userMessageId:operationId};
    throw new AIWorkbenchError("INVALID_REQUEST");
  });
  render(tree());
  await screen.findByText(/已保存「Desk tray」/);
  if(["archived","bound","unavailable","combined only"].includes(scenario)){
    expect(screen.queryByRole("button",{name:/优化英文/})).toBeNull();
    return;
  }
  if(scenario==="direct description")expect(screen.queryByRole("button",{name:"优化英文标题"})).toBeNull();
  const description=scenario.endsWith("description");
  const prompt=screen.getByLabelText("需求");
  if(description)fireEvent.change(prompt,{target:{value:"保留用户的草稿"}});
  fireEvent.click(await screen.findByRole("button",{name:description?"优化英文描述":"优化英文标题"}));
  await waitFor(()=>expect(fixture.request).toHaveBeenCalledWith(expect.objectContaining({route:"subject-read",method:"GET",path:"chat/subjects/own_product/"+itemId})));
  if(scenario==="wrong item"){
    expect(await screen.findByText(/无法核对这件商品/)).toBeVisible();
    expect(prompt).toHaveValue("");
    return;
  }
  await screen.findByText(/Desk tray · 版本 4/);
  expect(prompt).toHaveFocus();
  if(description)expect(prompt).toHaveValue("保留用户的草稿");
  expect(fixture.request.mock.calls.filter(([v])=>v.method!=="GET")).toHaveLength(0);
  const send=screen.getByRole("button",{name:plan?"生成文案方案":description?"直接准备内容方案":"直接准备标题方案"});
  await waitFor(()=>expect(send).toBeEnabled());
  if(plan){
    expect(screen.getByText(/使用当前模型规划文案，确认方案后再生成/)).toBeVisible();
    expect(screen.queryByText(/企业自有渠道由模型供应商计费/)).toBeNull();
  }
  fireEvent.click(send);
  await waitFor(()=>expect(fixture.request).toHaveBeenCalledWith(expect.objectContaining({route:"message",body:expect.objectContaining({
    ...(plan?{}:{prepareProductContent:true}),taskSelection:{subject,capability:"product.content.localize",parameters:{targetLanguage:"en-US",[description?"description":"title"]:true}}
  })})));
  if(withStore)expect(fixture.request.mock.calls.find(([input])=>input.route==="message")?.[0].body.storeChoice?.kind).not.toBe("store");
  if(plan)expect(fixture.request.mock.calls.find(([input])=>input.route==="message")?.[0].body).not.toHaveProperty("prepareProductContent");
});


it.each(["exact","different item","different run","mixed fields","wrong link"])("opens native description review only for its exact assistant task (%s)",async scenario=>{
  fixture.context.aiWorkbenchExecutionKind="product.content.localize";
  const template=contentProposalFixture();
  const reviewId=template.proposal_id,taskId="22222222-2222-4222-8222-222222222222";
  const parameters={targetLanguage:"en-US",description:true};
  const assistantMessageId="33333333-3333-4333-8333-333333333333";
  const selection=scenario==="mixed fields"?{...parameters,title:true}:parameters;
  const fields=scenario==="mixed fields"?0:-1;
  const proposal={...template,owner:"user-a",content:{...template.content,selection,
    before:template.content.before.slice(fields),after:template.content.after.slice(fields)},
    execution:{...template.execution,scope:{OrganizationID:"org-a",ActorID:"user-a"},ContentSelection:selection,binding:{...template.execution.binding,ContextKind:"own_product"}}};
  fixture.request.mockImplementation(async({route})=>{
    if(route==="task-read")return {task:{id:taskId,proposalId:operationId,conversationId,kind:"product.content.localize",
      reviewId:scenario==="wrong link"?operationId:reviewId,agentRunId:scenario==="different run"?operationId:proposal.execution.runId,
      projectionAvailable:true,productDetailsAvailable:true,productKey:proposal.execution.binding.ProductKey,taskSelection:{subject:{kind:"own_product",id:scenario==="different item"?operationId:reviewId,
        catalogVersion:"1",publicationId:"publication"},capability:"product.content.localize",parameters}}};
    return {conversation:{...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}},
      messages:[{ID:assistantMessageId,ConversationID:conversationId,Author:"ASSISTANT",Content:"已准备描述",Sequence:1,CreatedAt:conversation.CreatedAt}],
      proposals:[],before:"",contentReviewLinks:[{assistantMessageId,taskId,proposalId:operationId,reviewId}]};
  });
  const read=vi.fn(async()=>Response.json(proposal));
  vi.stubGlobal("fetch",read);
  try{
    render(<QueryClientProvider client={client}><ChatPage mode="detail" conversationId={conversationId} productReviewAvailable/></QueryClientProvider>);
    fireEvent.click(await screen.findByRole("button",{name:"查看商品建议"}));
    if(scenario==="exact")expect(await screen.findByText("Suggested description")).toBeVisible();
    else {
      await screen.findByText(/当前无法在会话中查看/);
      expect(screen.queryByText("Suggested description")).toBeNull();
    }
    expect(fixture.request.mock.calls.every(([input])=>input.method==="GET")).toBe(true);
  }finally{vi.unstubAllGlobals()}
});

it("lets the last saved item win across delayed reads and keeps edited drafts",async()=>{
  fixture.context.aiWorkbenchExecutionKind="product.content.localize";
  fixture.context.permissions.push("workbench.collection.read","workbench.collection.manage");
  const ids=[operationId,"22222222-2222-4222-8222-222222222222"];
  const lookup=(id:string)=>({subject:{kind:"own_product",id,catalogVersion:"2",publicationId:"publication"},productKey:id});
  let first!:(result:unknown)=>void, second!:(result:unknown)=>void;
  let reads=0;
  fixture.request.mockImplementation(async({route,path})=>{
    if(route==="conversation-read")return {conversation:{...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}},
      ownProductIntakeAvailable:true,directProductContentPurposes:["product.content.title","product.content.description"],nativeDescriptionAvailable:true,proposals:[],before:"",
      messages:ids.map((ID,i)=>({ID,ConversationID:conversationId,Sequence:i+1,Author:"USER",Content:"录入",CreatedAt:conversation.CreatedAt,kind:"OWN_PRODUCT_INTAKE"}))};
    const id=path.split("/").pop();
    if(route==="own-intake-read")return {state:"saved",messageId:id,itemId:id,title:id===operationId?"First":"Second"};
    if(route==="subject-read"){reads++;return reads===1?new Promise(ok=>{first=ok}):reads===2?new Promise(ok=>{second=ok}):lookup(id)}
    throw new AIWorkbenchError("INVALID_REQUEST");
  });
  render(tree());
  await screen.findByText(/已保存「Second」/);
  const buttons=await screen.findAllByRole("button",{name:"优化英文标题"});
  fireEvent.click(buttons[0]);
  fireEvent.click(buttons[1]);
  await act(async()=>first(lookup(operationId)));
  expect(screen.queryByText(/First · 版本 2/)).toBeNull();
  await act(async()=>second(lookup(ids[1])));
  expect(screen.getByText(/Second · 版本 2/)).toBeVisible();
  const prompt=screen.getByLabelText("需求") as HTMLTextAreaElement;
  const before=prompt.value;
  fireEvent.click(screen.getAllByRole("button",{name:"优化英文描述"})[1]);
  await waitFor(()=>expect(prompt.value).not.toBe(before));
  fireEvent.change(prompt,{target:{value:"Keep my notes"}});
  fireEvent.click(screen.getAllByRole("button",{name:"优化英文标题"})[1]);
  await waitFor(()=>expect(screen.getByText(/Second · 版本 2.*标题/)).toBeVisible());
  expect(prompt.value).toBe("Keep my notes");
});

it("keeps listing without a store picker when only intake and listing are available",async()=>{
  fixture.context.permissions.push("workbench.collection.read","workbench.supply.manage","workbench.supply.read");
  fixture.context.aiWorkbenchPlanningReadiness="UNAVAILABLE";
  fixture.request.mockImplementation(async({route})=>{
    if(route==="conversation-read")return {conversation:{...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}},
      ownProductIntakeAvailable:true,listingAvailable:true,messageListingAvailable:true,proposals:[],before:"",
      messages:[{ID:operationId,ConversationID:conversationId,Sequence:1,Author:"USER",Content:"录入",CreatedAt:conversation.CreatedAt,kind:"OWN_PRODUCT_INTAKE"}]};
    if(route==="own-intake-read")return {state:"saved",messageId:operationId,itemId:operationId,title:"Sample"};
    throw new AIWorkbenchError("INVALID_REQUEST");
  });
  render(tree());
  expect(await screen.findByRole("button",{name:"继续刊登到 Shopify"})).toBeEnabled();
  expect(screen.queryByRole("button",{name:/优化英文/})).toBeNull();
});

it("keeps each opened listing under its own message, leaving unopened history and the composer alone",async()=>{
  fixture.context.permissions.push("workbench.collection.read","workbench.supply.read","workbench.supply.manage");
  const first=operationId,second="985ca3b1-5f62-490e-8422-22a4ede4d756";
  const listings:string[]=[];
  fixture.request.mockImplementation(async({route,path})=>{
    if(route==="conversation-read")return {conversation:{...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}},
      ownProductIntakeAvailable:true,messageListingAvailable:true,proposals:[],before:"",
      messages:[first,second].map((ID,index)=>({ID,ConversationID:conversationId,Sequence:index+1,Author:"USER",Content:"录入",CreatedAt:conversation.CreatedAt,kind:"OWN_PRODUCT_INTAKE",listingBound:true}))};
    if(route==="own-intake-read")return {state:"saved",messageId:path.split("/").at(-1),itemId:operationId,title:path.endsWith(first)?"商品一":"商品二"};
    if(route==="message-listing-read"){
      listings.push(path);
      return {bound:true,itemId:operationId,storeId:second,selectedProduct:{itemId:operationId,productKey:"tray",boundVersion:"1",currentVersion:"1",title:path.endsWith(first)?"原记录一":"原记录二"}};
    }
    throw new AIWorkbenchError("INVALID_REQUEST");
  });
  render(tree());
  const history=within(await screen.findByLabelText("会话消息"));
  const [a,b]=await history.findAllByRole("button",{name:"查看原刊登记录"});
  const firstRow=a.parentElement!,secondRow=b.parentElement!;
  expect(listings).toEqual([]);
  fireEvent.click(b);
  expect(await within(secondRow).findByText("原记录二")).toBeVisible();
  expect(within(firstRow).queryByRole("region",{name:"核对商品刊登"})).toBeNull();
  fireEvent.click(a);
  expect(await within(firstRow).findByText("原记录一")).toBeVisible();
  expect(within(secondRow).getByText("原记录二")).toBeVisible();
  expect(screen.queryByRole("dialog")).toBeNull();
  fireEvent.click(within(firstRow).getByRole("button",{name:"收起刊登"}));
  expect(within(firstRow).queryByText("原记录一")).toBeNull();
  expect(within(secondRow).getByText("原记录二")).toBeVisible();
  expect(listings).toEqual([second,first].map(id=>"chat/conversations/"+conversationId+"/listing/messages/"+id));
});

it.each([true,false])("limits the listing suggestion to the explicit message with manage=%s",async manage=>{
  fixture.context.permissions.push("workbench.supply.read");
  if(manage)fixture.context.permissions.push("workbench.supply.manage");
  const base={ConversationID:conversationId,Author:"USER",CreatedAt:conversation.CreatedAt,kind:"TEXT"};
  fixture.request.mockResolvedValue({conversation:{...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}},
    messageListingAvailable:true,proposals:[],before:"",messages:[
      {...base,ID:"first",Sequence:1,Content:"hello"},
      {...base,ID:"second",Sequence:2,Content:"如何上架？",listingTitle:{itemId:operationId,taskId:operationId,proposalId:operationId}},
      {...base,ID:"third",Sequence:3,Content:"请帮我上架",listingSuggested:true,listingManualAllowed:true},
      {...base,ID:"fourth",Sequence:4,Content:"已关联",listingBound:true,listingSuggested:true},
    ]});
  render(tree());
  const history=within(await screen.findByLabelText("会话消息"));
  const actions=history.queryAllByRole("button",{name:"核对刊登"});
  expect(actions).toHaveLength(manage?1:0);
  if(manage)expect(actions[0].parentElement).toHaveTextContent("请帮我上架");
  expect(history.getByRole("button",{name:"查看刊登"})).toBeEnabled();
  expect(fixture.request.mock.calls.every(([r])=>r.method==="GET")).toBe(true);
});

it.each(["exact", "pair", "wrong version", "wrong publication", "wrong actor", "wrong task", "wrong field", "ambiguous"])(
  "opens a new description only on its own verified Chat reply (%s)", async scenario => {
    const f = contentProposalFixture();
    const taskId = "22222222-2222-4222-8222-222222222222";
    const reply = "33333333-3333-4333-8333-333333333333";
    const selection = {targetLanguage:"en-US", description:true};
    const binding = {...f.execution.binding,ContextID:operationId,ContextKind:"own_product",CatalogVersion:"2",PublicationID:"receipt-points"};
    const subject = {kind:"own_product",id:operationId,catalogVersion:scenario==="wrong version"?"1":"2",
      publicationId:scenario==="wrong publication"?"unrelated":binding.PublicationID};
    const proposal = {...f, owner:"user-a", input:{product_key:"product",base_version:"2"},
      content:{selection,before:[{field:"description",value:"Saved facts"}],after:[{field:"description",value:"New description"}],decisions:[]},
      execution:{...f.execution,binding,ContentSelection:selection,scope:{OrganizationID:"org-a",ActorID:"user-a"}}};
    if(scenario==="wrong actor") proposal.owner=proposal.execution.scope.ActorID="other";
    const link={assistantMessageId:reply,proposalId:operationId,taskId,reviewId:f.proposal_id};
    const sibling={assistantMessageId:reply,proposalId:"44444444-4444-4444-8444-444444444444",
      taskId:"55555555-5555-4555-8555-555555555555",reviewId:"66666666-6666-4666-8666-666666666666"};
    const message={ConversationID:conversationId, Author:"ASSISTANT",Content:"同一商品",CreatedAt:conversation.CreatedAt};
    fixture.request.mockImplementation(async ({route})=>route==="task-read" ? {task:{
      id:scenario==="wrong task"?reply:taskId,proposalId:operationId,conversationId,kind:"product.content.localize",
      projectionAvailable:true,productDetailsAvailable:true,productKey:"product",reviewId:f.proposal_id,agentRunId:f.execution.runId,
      taskSelection:{capability:"product.content.localize",subject,parameters:scenario==="wrong field"?{targetLanguage:"en-US",sellingPoints:true}:selection}
    }} : {conversation:{...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}},
      messages:[{...message,ID:operationId,Sequence:1,Author:"USER",Content:"补描述"},{...message,ID:taskId,Sequence:2},{...message,ID:reply,Sequence:3}],
      contentReviewLinks:scenario==="pair"?[sibling,link]:scenario==="ambiguous"?[link,{...link,taskId:reply}]:[link],proposals:scenario==="ambiguous"?[{
        id:operationId,digest:"a".repeat(64),kind:"product.content.localize",sourceSequence:1,confirmedTaskId:taskId,
        goalSummary:"原描述任务",humanReviewRequired:true,detailsAvailable:true,titleProfileReady:true,executionAuthorized:true}]:[],before:""});
    const getReview=vi.fn(async()=>Response.json(proposal));
    vi.stubGlobal("fetch",getReview);
    try {
      render(<QueryClientProvider client={client}><ChatPage mode="detail" conversationId={conversationId} productReviewAvailable /></QueryClientProvider>);
      const [first,last]=(await screen.findAllByText("同一商品")).map(el=>within(el.parentElement!.parentElement!));
      expect(first.queryByRole("button",{name:"查看商品建议"})).toBeNull();
      if(scenario==="ambiguous") {
        expect(screen.queryByRole("button",{name:/查看(商品|描述|卖点)建议/})).toBeNull();
        return;
      }
      if(scenario==="pair") expect(last.getByRole("button",{name:"查看卖点建议"})).toBeVisible();
      fireEvent.click(last.getByRole("button",{name:scenario==="pair"?"查看描述建议":"查看商品建议"}));
      if(scenario==="exact"||scenario==="pair") expect(await last.findByText("New description")).toBeVisible();
      else expect(await last.findByText(/当前无法在会话中查看/)).toBeVisible();
      expect(fixture.request.mock.calls.every(([r])=>r.method==="GET")).toBe(true);
    } finally {vi.unstubAllGlobals();}
  }
);

it.each(["resume","stale","publication","no access","other origin","other task","other member","other role","other permission","workbench disabled","images enabled","read only","duplicate","archived","direct","both","late"])(
  "handles a one-time title revision from a task (%s)",async scenario=>{
    const {requestContentReturn,contentReturnKey}=await import("./content-return");
    fixture.context.aiWorkbenchExecutionKind="product.content.localize";
    fixture.context.permissions.push("workbench.collection.read");
    const taskId="33333333-3333-4333-8333-333333333333";
    const messageId="22222222-2222-4222-8222-222222222222";
    const user={userId:"user-a",organizationId:"org-a"};
    if(scenario==="direct")fixture.context.aiWorkbenchPlanningReadiness="UNAVAILABLE";
    const access=JSON.stringify([scenario==="other member"?"old":fixture.context.effectiveMemberId,
      scenario==="other role"?["another-role"]:fixture.context.roles,
      scenario==="other permission"?["workbench.task.read"]:fixture.context.permissions,
      scenario!=="workbench disabled",scenario==="images enabled"]);
    if(scenario!=="read only")requestContentReturn(contentReturnKey(user,access,conversationId,messageId,2,taskId));
    fixture.search=new URLSearchParams({sourceMessage:messageId,beforeSource:"2",resumeTitle:taskId});
    if(scenario==="duplicate")fixture.search.append("resumeTitle",taskId);
    const subject={kind:"own_product",id:operationId,catalogVersion:"4",publicationId:"saved-publication"};
    const taskSelection={subject,capability:"product.content.localize",parameters:{targetLanguage:"en-US",title:true}};
    const draft="保留我的具体草稿";
    sessionStorage.setItem("ai-workbench:conversation-draft:"+JSON.stringify(["user-a","org-a",conversationId]),
      JSON.stringify({id:operationId,text:draft}));
    const delayed=Promise.withResolvers<{subject:typeof subject}>();
    fixture.request.mockImplementation(async ({route})=>{
      if(route==="scope-options")return scopeOptions;
      if(route==="conversation-read")return {conversation:{...conversation,Archived:scenario==="archived",businessScope:{version:"workbench-scope-v1",kind:"general"}},
        directProductContentPurposes:scenario==="direct"||scenario==="both"?["product.content.title"]:undefined,messages:[{ID:messageId,ConversationID:conversationId,Sequence:1,Author:"USER",Content:"标题第一轮",CreatedAt:conversation.CreatedAt}],proposals:[],before:""};
      if(route==="task-read")return {task:{id:scenario==="other task"?messageId:taskId,conversationId,kind:"product.content.localize",taskSelection,
        projectionAvailable:true,productDetailsAvailable:true,state:"WAITING_CONFIRMATION",canReview:true,
        chatOrigin:{messageId:scenario==="other origin"?operationId:messageId,before:2,resumeOwnTitle:scenario==="no access"?undefined:true}}};
      if(route==="subject-read")return scenario==="late"?delayed.promise:{
        subject:{...subject,catalogVersion:scenario==="stale"?"5":"4",publicationId:scenario==="publication"?"changed":subject.publicationId}};
      if(route==="message")return {state:"COMPLETE",sourceSequence:3,userMessageId:operationId};
      throw new Error("unexpected");
    });
    const rendered=render(tree());
    if(scenario==="archived"){
      expect(await screen.findByText(/请重新选择商品/)).toBeVisible();
      expect(screen.queryByLabelText("需求")).toBeNull();
      expect(fixture.request.mock.calls.some(([r])=>r.route==="subject-read")).toBe(false);
      return;
    }
    const prompt=await screen.findByLabelText("需求");
    await waitFor(()=>expect(prompt).toHaveValue(draft));
    if(scenario==="late"){
      await waitFor(()=>expect(fixture.request.mock.calls.some(([r])=>r.route==="subject-read")).toBe(true));
      fixture.context.effectiveMemberId="member-b";
      rendered.rerender(tree());
      await act(async()=>delayed.resolve({subject}));
      expect(screen.queryByText(/自有商品 · 版本 4/)).toBeNull();
    }else if(scenario==="resume"||scenario==="both"){
      await screen.findByText(/自有商品 · 版本 4/);
      expect(prompt).toHaveValue(draft);
      expect(prompt).toHaveFocus();
      expect(fixture.request.mock.calls.every(([r])=>r.method==="GET")).toBe(true);
      if(scenario==="both")expect(screen.getByRole("button",{name:"直接准备标题方案"})).toBeEnabled();
      fireEvent.click(await screen.findByRole("button",{name:scenario==="both"?"发送消息":"生成文案方案"}));
      await waitFor(()=>expect(fixture.request).toHaveBeenCalledWith(expect.objectContaining({route:"message",body:expect.objectContaining({content:draft,taskSelection})})));
      expect(fixture.request.mock.calls.find(([r])=>r.route==="message")?.[0].body).not.toHaveProperty("prepareProductContent");
      return;
    }else{
      expect(await screen.findByText(/请重新选择商品/)).toBeVisible();
      expect(screen.queryByText(/自有商品 · 版本 4/)).toBeNull();
      expect(prompt).toHaveValue(draft);
    }
    expect(fixture.request.mock.calls.every(([r])=>r.method==="GET")).toBe(true);
  }
);

it.each(["origin first","manual first","original product last"])(
  "keeps a newer saved-product choice while returning from a task (%s)",async order=>{
    const {requestContentReturn,contentReturnKey}=await import("./content-return");
    fixture.context.aiWorkbenchExecutionKind="product.content.localize";
    fixture.context.permissions.push("workbench.collection.read","workbench.collection.manage");
    const taskId="33333333-3333-4333-8333-333333333333";
    const messageId="22222222-2222-4222-8222-222222222222";
    const newer="44444444-4444-4444-8444-444444444444";
    const access=JSON.stringify([fixture.context.effectiveMemberId,fixture.context.roles,fixture.context.permissions,true,false]);
    requestContentReturn(contentReturnKey({userId:"user-a",organizationId:"org-a"},access,conversationId,messageId,2,taskId));
    fixture.search=new URLSearchParams({sourceMessage:messageId,beforeSource:"2",resumeTitle:taskId});
    const scoped={...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}};
    const message={ID:messageId,ConversationID:conversationId,Sequence:1,Author:"USER",Content:"原标题要求",CreatedAt:conversation.CreatedAt};
    const old={kind:"own_product",id:operationId,catalogVersion:"4",publicationId:"original"};
    const origin=Promise.withResolvers<void>(), oldRead=Promise.withResolvers<void>(), manual=Promise.withResolvers<void>();
    const received:string[]=[];
    fixture.request.mockImplementation(async({route,path})=>{
      if(route==="scope-options")return scopeOptions;
      if(route==="conversation-read"){
        if(path.endsWith("?limit=1&before=2")){
          await origin.promise;
          return {conversation:scoped,messages:[message],proposals:[],before:""};
        }
        return {conversation:scoped,ownProductIntakeAvailable:true,proposals:[],before:"",
          messages:[{...message,ID:newer,Sequence:3,kind:"OWN_PRODUCT_INTAKE",Content:"录入乙"}]};
      }
      if(route==="own-intake-read")return {state:"saved",messageId:newer,itemId:newer,title:"商品乙"};
      if(route==="task-read")return {task:{id:taskId,conversationId,kind:"product.content.localize",projectionAvailable:true,
        productDetailsAvailable:true,state:"WAITING_CONFIRMATION",canReview:true,chatOrigin:{messageId,before:2,resumeOwnTitle:true},
        taskSelection:{subject:old,capability:"product.content.localize",parameters:{targetLanguage:"en-US",title:true}}}};
      if(route==="subject-read"){
        const id=path.split("/").pop();
        received.push(id);
        if(id===newer){await manual.promise;return {subject:{...old,id,catalogVersion:"7",publicationId:"newer"}}}
        await oldRead.promise;
        return {subject:old};
      }
      throw new Error("unexpected");
    });
    render(tree());
    const select=await screen.findByRole("button",{name:"优化英文标题"});
    const prompt=screen.getByLabelText("需求");
    fireEvent.change(prompt,{target:{value:"保留这份草稿"}});
    if(order==="original product last"){
      await act(async()=>origin.resolve());
      await waitFor(()=>expect(received).toContain(operationId));
    }
    fireEvent.click(select);
    expect(received).toContain(newer);
    if(order==="manual first")await act(async()=>manual.resolve());
    if(order!=="original product last"){
      await act(async()=>origin.resolve());
      await screen.findByText("原标题要求");
      await act(async()=>oldRead.resolve());
    }
    if(order!=="manual first")await act(async()=>manual.resolve());
    if(order==="original product last")await act(async()=>oldRead.resolve());
    expect(await screen.findByText(/商品乙 · 版本 7/)).toBeVisible();
    expect(screen.queryByText(/自有商品 · 版本 4/)).toBeNull();
    expect(screen.queryByText(/请重新选择商品/)).toBeNull();
    expect(prompt).toHaveValue("保留这份草稿");
    expect(fixture.request.mock.calls.every(([r])=>r.method==="GET")).toBe(true);
  }
);

it.each(["applied","newer","other publication","other item","no receipt","other status","pending link","pending task","duplicate"])(
  "rechecks the applied task before resuming a title (%s)",async scenario=>{
    const {requestContentReturn,contentReturnKey}=await import("./content-return");
    fixture.context.aiWorkbenchExecutionKind="product.content.localize";
    fixture.context.permissions.push("workbench.collection.read");
    const taskId="33333333-3333-4333-8333-333333333333";
    const messageId="22222222-2222-4222-8222-222222222222";
    const scope={userId:"user-a",organizationId:"org-a"};
    const access=JSON.stringify([fixture.context.effectiveMemberId,fixture.context.roles,fixture.context.permissions,true,false]);
    const pending=scenario==="pending link";
    requestContentReturn(contentReturnKey(scope,access,conversationId,messageId,2,taskId,!pending));
    fixture.search=new URLSearchParams({sourceMessage:messageId,beforeSource:"2",[pending?"resumeTitle":"resumeAppliedContent"]:taskId});
    if(scenario==="duplicate")fixture.search.append("resumeTitle",taskId);
    const old={kind:"own_product",id:operationId,catalogVersion:"1",publicationId:"original"};
    const adopted={...old,catalogVersion:"2",publicationId:"review:approved"};
    const selection={subject:old,capability:"product.content.localize",parameters:{targetLanguage:"en-US",title:true}};
    const draft="再精简一下，保留商品事实";
    sessionStorage.setItem("ai-workbench:conversation-draft:"+JSON.stringify(["user-a","org-a",conversationId]),JSON.stringify({id:operationId,text:draft}));
    fixture.request.mockImplementation(async({route})=>{
      if(route==="scope-options")return scopeOptions;
      if(route==="conversation-read")return {conversation:{...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}},
        messages:[{ID:messageId,ConversationID:conversationId,Sequence:1,Author:"USER",Content:"原标题要求",CreatedAt:conversation.CreatedAt}],proposals:[],before:""};
      if(route==="task-read")return {task:{id:taskId,conversationId,kind:selection.capability,taskSelection:selection,
        projectionAvailable:true,productDetailsAvailable:true,reviewId:operationId,
        ...(scenario==="pending task"?{state:"WAITING_CONFIRMATION",reviewState:"pending",chatOrigin:{messageId,before:2,resumeOwnTitle:true}}:
          {state:"COMPLETED",reviewState:scenario==="other status"?"rejected":"applied",chatOrigin:{messageId,before:2,
            appliedContent:scenario==="no receipt"?undefined:{route:"planned",subject:scenario==="other item"?{...adopted,id:messageId}:adopted}}})}};
      if(route==="subject-read")return {subject:{...adopted,catalogVersion:scenario==="newer"?"3":"2",publicationId:scenario==="other publication"?"other":adopted.publicationId}};
      if(route==="message")return {state:"COMPLETE",sourceSequence:3,userMessageId:operationId};
      throw new Error("unexpected");
    });
    render(tree());
    const input=await screen.findByLabelText("需求");
    await waitFor(()=>expect(input).toHaveValue(draft));
    if(scenario==="applied"){
      expect(await screen.findByText(/已采用标题的商品 · 版本 2/)).toBeVisible();
      expect(input).toHaveValue(draft);
      expect(input).toHaveFocus();
      expect(fixture.request.mock.calls.every(([r])=>r.method==="GET")).toBe(true);
      fireEvent.click(await screen.findByRole("button",{name:"生成文案方案"}));
      await waitFor(()=>expect(fixture.request).toHaveBeenCalledWith(expect.objectContaining({route:"message",
        body:expect.objectContaining({content:draft,taskSelection:{...selection,subject:adopted}})})));
      expect(fixture.request.mock.calls.find(([r])=>r.route==="message")?.[0].body).not.toHaveProperty("prepareProductContent");
    }else{
      expect(await screen.findByText(/请重新选择商品/)).toBeVisible();
      expect(screen.queryByText(/已采用标题的商品/)).toBeNull();
      expect(fixture.request.mock.calls.every(([r])=>r.method==="GET")).toBe(true);
    }
  }
);

it.each([
  ["规划描述","planned",{description:true},undefined,"生成文案方案"],
  ["原生描述","native",{description:true},undefined,"发送消息"],
  ["原生卖点","native",{sellingPoints:true},5,"发送消息"],
  ["卖点恢复后停用","native",{sellingPoints:true},5,"发送消息"],
  ["描述恢复后停用","native",{description:true},undefined,"发送消息"],
  ["通用卖点","direct",{sellingPoints:true},2,"发送消息"],
  ["通用描述","direct",{description:true},undefined,"直接准备内容方案"],
  ["通用描述恢复后停用","direct",{description:true},undefined,"直接准备内容方案"],
  ["局部标题","direct",{title:true},undefined,"发送消息"],
  ["组合无卖点","direct",{title:true,description:true},undefined,"直接准备内容方案"],
  ["组合含卖点","direct",{title:true,description:true,sellingPoints:true},3,"发送消息"],
  ["缺少数量","direct",{title:true,sellingPoints:true},undefined,""],
  ["用途变化","direct",{sellingPoints:true},3,""],
  ["规划变原生","planned",{description:true},undefined,""],
  ["商品权限撤销","native",{sellingPoints:true},3,""],
] as const)("restores the applied content choice only on the original route %s",async (name,route,fields,count,button)=>{
  const {requestContentReturn,contentReturnKey}=await import("./content-return");
  fixture.context.aiWorkbenchExecutionKind="product.content.localize";
  const losesRoute=name.endsWith("恢复后停用");
  let active=true;
  if(route!=="planned"&&!losesRoute)fixture.context.aiWorkbenchPlanningReadiness="UNAVAILABLE";
  if(name!=="商品权限撤销")fixture.context.permissions.push("workbench.collection.read");
  const taskId="33333333-3333-4333-8333-333333333333",messageId="22222222-2222-4222-8222-222222222222";
  const access=JSON.stringify([fixture.context.effectiveMemberId,fixture.context.roles,fixture.context.permissions,true,false]);
  requestContentReturn(contentReturnKey({userId:"user-a",organizationId:"org-a"},access,conversationId,messageId,2,taskId,true));
  fixture.search=new URLSearchParams({sourceMessage:messageId,beforeSource:"2",resumeAppliedContent:taskId});
  const original={kind:"own_product",id:operationId,catalogVersion:"1",publicationId:"original"};
  const subject={...original,catalogVersion:"2",publicationId:"review:approved"};
  const parameters={targetLanguage:route==="direct"?"de-DE":"en-US",...fields};
  const selection={subject:original,capability:"product.content.localize",parameters};
  const draft="精简一点，保留当前商品的事实";
  sessionStorage.setItem("ai-workbench:conversation-draft:"+JSON.stringify(["user-a","org-a",conversationId]),JSON.stringify({id:operationId,text:draft}));
  fixture.request.mockImplementation(async({route:api})=>{
    if(api==="scope-options")return scopeOptions;
    if(api==="conversation-read")return {conversation:{...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}},
      nativeDescriptionAvailable:active&&(name==="原生描述"||name==="规划变原生"||name==="描述恢复后停用"),
      nativeSellingPointsAvailable:active&&(name==="用途变化"||route==="native"&&"sellingPoints" in fields),
      directProductContentPurposes:route==="direct" ? [!active?"product.content.title":Object.keys(fields).length>1?"product.content.combined":"title" in fields?"product.content.title":"description" in fields?"product.content.description":"product.content.selling_points"] : undefined,
      messages:[{ID:messageId,ConversationID:conversationId,Sequence:1,Author:"USER",Content:"最初的要求",CreatedAt:conversation.CreatedAt}],proposals:[],before:""};
    if(api==="task-read")return {task:{id:taskId,conversationId,kind:selection.capability,taskSelection:selection,
      projectionAvailable:true,productDetailsAvailable:true,reviewId:operationId,state:"COMPLETED",reviewState:"applied",
      chatOrigin:{messageId,before:2,appliedContent:{subject,route,sellingPointsCount:count}}}};
    if(api==="subject-read")return {subject};
    if(api==="message")return {state:"COMPLETE",sourceSequence:3,userMessageId:operationId};
    throw new Error("unexpected");
  });
  render(tree());
  const input=await screen.findByLabelText("需求");
  await waitFor(()=>expect(input).toHaveValue(draft));
  if(!button){
    expect(await screen.findByText(/请重新选择商品/)).toBeVisible();
    expect(screen.queryByText(/已采用.*的商品/)).toBeNull();
    expect(fixture.request.mock.calls.every(([r])=>r.method==="GET")).toBe(true);
    return;
  }
  expect(await screen.findByText(name==="局部标题"?/只改标题 · 版本 2/:/已采用.*的商品 · 版本 2/)).toBeVisible();
  expect(input).toHaveValue(draft);
  expect(fixture.request.mock.calls.every(([r])=>r.method==="GET")).toBe(true);
  if(losesRoute){
    active=false;
    await act(async()=>{await client.refetchQueries({type:"active"});});
    expect(await screen.findByText(/原来的生成方式已不可用/)).toBeVisible();
    expect(screen.getByRole("button",{name:/发送消息|生成文案方案/})).toBeDisabled();
    expect(input).toHaveValue(draft);
    expect(fixture.request.mock.calls.every(([r])=>r.method==="GET")).toBe(true);
    return;
  }
  fireEvent.click(await screen.findByRole("button",{name:button}));
  await waitFor(()=>expect(fixture.request).toHaveBeenCalledWith(expect.objectContaining({route:"message",
    body:expect.objectContaining({content:draft,taskSelection:{...selection,subject}})})));
  const body=fixture.request.mock.calls.find(([r])=>r.route==="message")?.[0].body;
  if(count)expect(body).toHaveProperty("requestedSellingPointsCount",count);
  else expect(body).not.toHaveProperty("requestedSellingPointsCount");
  if(name==="局部标题")expect(body).toMatchObject({revisionTaskId:taskId,prepareProductContent:true});
  else if(button==="直接准备内容方案")expect(body).toHaveProperty("prepareProductContent",true);
  else expect(body).not.toHaveProperty("prepareProductContent");
});

it.each(["submit","unknown","reopen unknown","missing unknown","pending unknown","forbidden after unknown","read only","already reviewed","ambiguous","mismatch","unrelated review"])("keeps one whole copy on its original reply (%s)",async scenario=>{
  fixture.context.aiWorkbenchExecutionKind="product.content.localize";
  if(scenario==="read only")fixture.context.permissions=fixture.context.permissions.filter(p=>p!=="workbench.agent.use");
  const template=contentProposalFixture();
  const proposal={...template,owner:"user-a",execution:{...template.execution,scope:{OrganizationID:"org-a",ActorID:"user-a"},
    binding:{...template.execution.binding,ContextKind:"own_product"}}};
  const link={assistantMessageId:"33333333-3333-4333-8333-333333333333",taskId:"22222222-2222-4222-8222-222222222222",proposalId:operationId};
  const task={id:link.taskId,proposalId:operationId,conversationId,kind:"product.content.localize",state:"WAITING_CONFIRMATION",
    agentRunId:proposal.execution.runId,projectionAvailable:true,productDetailsAvailable:true,productKey:proposal.execution.binding.ProductKey,
    chatOrigin:{messageId:operationId,before:2},taskSelection:{capability:"product.content.localize",parameters:proposal.content.selection,
      subject:{kind:"own_product",id:proposal.execution.binding.ContextID,catalogVersion:"1",publicationId:scenario==="mismatch"?"other":"publication"}}};
  let sent=false;
  const keys:string[]=[];
  const submitted={...task,canReview:false,reviewId:proposal.proposal_id,reviewState:"pending"};
  const writes:string[]=[];
  fixture.request.mockImplementation(async({route,key})=>{
    if(route==="task-review"||route==="task-review-receipt"){
      keys.push(key);
      if(route==="task-review")writes.push(key);
      if(scenario.endsWith("unknown")&&keys.length===1)throw new Error("lost");
      if(scenario==="missing unknown"&&keys.length===2)return {missing:true,taskId:task.id};
      if(scenario==="pending unknown"&&keys.length===2)throw new AIWorkbenchError("TASK_OUTCOME_UNKNOWN");
      if(scenario==="forbidden after unknown"&&keys.length===2)throw new AIWorkbenchError("FORBIDDEN");
      sent=true;
      return {task:submitted,replay:keys.length>1};
    }
    if(route==="task-read")return {task:sent||scenario==="mismatch"?submitted:{...task,canReview:true,reviewState:scenario==="already reviewed"?"pending":undefined}};
    return {conversation:{...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}},
      messages:[{ID:link.assistantMessageId,ConversationID:conversationId,Author:"ASSISTANT",Content:"为这件商品生成了组合文案",Sequence:2,CreatedAt:conversation.CreatedAt}],
      proposals:[],before:"",contentSubmissionLinks:sent||scenario==="mismatch"?[]:[link],
      contentReviewLinks:sent||scenario==="ambiguous"||scenario==="mismatch"?[{...link,reviewId:scenario==="unrelated review"?operationId:proposal.proposal_id}]:[]};
  });
  vi.stubGlobal("fetch",vi.fn(async()=>Response.json(proposal)));
  try{
    const view=()=> <QueryClientProvider client={client}><ChatPage mode="detail" conversationId={conversationId} productReviewAvailable/></QueryClientProvider>;
    const page=render(view());
    await screen.findByText("为这件商品生成了组合文案");
    if(scenario==="ambiguous"||scenario==="read only"){
      expect(screen.queryByRole("button",{name:/查看商品建议|查看待送审文案/})).toBeNull();
      return;
    }
    fireEvent.click(await screen.findByRole("button",{name:scenario==="mismatch"?"查看商品建议":"查看待送审文案"}));
    if(scenario==="already reviewed"||scenario==="mismatch"){
      await screen.findByText(/当前无法在会话中查看/);
      expect(screen.queryByText("Suggested description")).toBeNull();
      expect(keys).toHaveLength(0);
      return;
    }
    const submit=await screen.findByRole("button",{name:"提交建议供人工审核"});
    expect(keys).toHaveLength(0);
    fireEvent.click(submit);
    if(scenario.endsWith("unknown")){
      await screen.findByRole("button",{name:"核实原操作结果"});
      if(scenario==="reopen unknown"){
        page.unmount();
        client.clear();
        render(view());
        fireEvent.click(await screen.findByRole("button",{name:"查看待送审文案"}));
      }
      const retry=await screen.findByRole("button",{name:"核实原操作结果"});
      expect(keys).toHaveLength(1);
      expect(screen.queryByRole("button",{name:"提交建议供人工审核"})).toBeNull();
      fireEvent.click(retry);
      await waitFor(()=>expect(keys).toHaveLength(2));
      expect(keys[1]).toBe(keys[0]);
      expect(writes).toEqual([keys[0]]);
      if(scenario==="missing unknown"){
        fireEvent.click(await screen.findByRole("button",{name:"重试原送审"}));
        await waitFor(()=>expect(writes).toEqual([keys[0],keys[0]]));
      }
      if(scenario==="forbidden after unknown"||scenario==="pending unknown"){
        if(scenario==="forbidden after unknown")await screen.findByText(/当前身份没有.*权限/);
        await waitFor(()=>expect(screen.getByRole("button",{name:"核实原操作结果"})).toBeEnabled());
        expect(screen.queryByRole("button",{name:"重试原送审"})).toBeNull();
        fireEvent.click(screen.getByRole("button",{name:"核实原操作结果"}));
        await waitFor(()=>expect(keys).toEqual(Array(3).fill(keys[0])));
        expect(writes).toEqual([keys[0]]);
      }
    }
    if(scenario==="unrelated review"){
      await screen.findByText(/当前无法在会话中查看/);
      expect(screen.queryByText("Suggested title")).toBeNull();
      return;
    }
    expect(await screen.findByText("Suggested description")).toBeVisible();
    expect(screen.getByText("Original title")).toBeVisible();
    expect(screen.getByText("Suggested title")).toBeVisible();
    expect(keys[0]).toBeTruthy();
    expect(new Set(keys).size).toBe(1);
  }finally{vi.unstubAllGlobals()}
});

it.each(["ready","remove","stale","other run","other publication","read only","other receipt","description only","second item"])("rechecks a whole applied copy before selecting it inline (%s)",async scenario=>{
  fixture.context.aiWorkbenchExecutionKind="product.content.localize";
  fixture.context.permissions.push("workbench.collection.read");
  if(scenario==="read only")fixture.context.permissions=["workbench.collection.read","workbench.task.read","workbench.chat.read"];
  const original=contentProposalFixture(),reviewId=original.proposal_id;
  const point=scenario==="second item",description=scenario==="description only";
  const selection={...original.content.selection,...(point?{sellingPoints:true}:{})};
  const taskId="22222222-2222-4222-8222-222222222222",assistantMessageId="33333333-3333-4333-8333-333333333333";
  const subject={kind:"own_product",id:reviewId,catalogVersion:"1",publicationId:"publication"};
  const current={...subject,catalogVersion:"9007199254740994",publicationId:"adopted"};
  const value={field:"selling_points",value:'["First","Second"]'};
  const proposal={...original,owner:"user-a",state:"applied",revision:"3",
    content:{...original.content,selection,...(point?{before:[...original.content.before,value],after:[...original.content.after,value]}:{})},
    execution:{...original.execution,ContentSelection:selection,scope:{OrganizationID:"org-a",ActorID:"user-a"},binding:{...original.execution.binding,ContextKind:"own_product"}},
    apply_receipt:{proposal_id:reviewId,revision:"3",product_version:current.catalogVersion,
      publication_id:scenario==="other receipt"?"different":current.publicationId,actor:"user-a",at:conversation.CreatedAt}};
  let reads=0,delay=false;
  const delayed=Promise.withResolvers<{subject:typeof current}>();
  fixture.request.mockImplementation(async({route})=>{
    if(route==="scope-options")return scopeOptions;
    if(route==="message"&&point)throw new AIWorkbenchError("OUTCOME_UNKNOWN");
    if(route==="task-read")return {task:{id:taskId,conversationId,proposalId:operationId,kind:"product.content.localize",
      reviewId,reviewState:"applied",state:"COMPLETED",agentRunId:++reads>1&&scenario==="other run"?operationId:original.execution.runId,
      projectionAvailable:true,productDetailsAvailable:true,productKey:original.input.product_key,taskSelection:{subject,capability:"product.content.localize",parameters:selection},
      chatOrigin:{messageId:operationId,before:2,appliedContent:{route:"direct",subject:current,...(point?{sellingPointsCount:2}:{})}}}};
    if(route==="subject-read"&&delay)return delayed.promise;
    if(route==="subject-read")return {subject:{...current,...(scenario==="stale"?{catalogVersion:"9007199254740995"}:scenario==="other publication"?{publicationId:"other"}:{})}};
    return {conversation:{...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}},directProductContentPurposes:["product.content.title","product.content.description","product.content.selling_points","product.content.combined"],
      messages:[{ID:assistantMessageId,ConversationID:conversationId,Author:"ASSISTANT",Content:"已准备组合",Sequence:2,CreatedAt:conversation.CreatedAt}],
      proposals:[],before:"",contentReviewLinks:[{assistantMessageId,taskId,proposalId:operationId,reviewId}]};
  });
  vi.stubGlobal("fetch",vi.fn(async()=>Response.json(proposal)));
  try{
    render(<QueryClientProvider client={client}><ChatPage mode="detail" conversationId={conversationId} productReviewAvailable/></QueryClientProvider>);
    fireEvent.click(await screen.findByRole("button",{name:"查看商品建议"}));
    await screen.findByText("Suggested description");
    const name="继续改组合文案";
    if(scenario==="read only"||scenario==="other receipt"){
      expect(screen.queryByRole("button",{name})).toBeNull();
      return;
    }
    const prompt=await screen.findByLabelText("需求");
    fireEvent.change(prompt,{target:{value:"这是我的草稿"}});
    if(description||point){
      fireEvent.change(await screen.findByLabelText("续改范围"),{target:{value:point?"point-2":"description"}});
      fireEvent.click(screen.getByRole("button",{name:"按所选范围继续改"}));
      await waitFor(()=>expect(prompt).toHaveFocus());
      expect(prompt).toHaveValue("这是我的草稿");
      if(point)expect(screen.getByRole("textbox",{name:/卖点条数/})).toBeDisabled();
      fireEvent.click(screen.getByRole("button",{name:"发送消息"}));
      await waitFor(()=>expect(fixture.request).toHaveBeenCalledWith(expect.objectContaining({route:"message"})));
      const sent=fixture.request.mock.calls.filter(([r])=>r.route==="message");
      expect(sent).toHaveLength(1);
      const body=sent[0][0].body;
      expect(body.taskSelection).toEqual({subject:current,capability:"product.content.localize",parameters:{targetLanguage:selection.targetLanguage,...(point?{sellingPoints:true}:{description:true})}});
      if(point){
        expect(body).toMatchObject({revisionTaskId:taskId,requestedSellingPointsCount:2,requestedSellingPointPosition:2});
        await screen.findByRole("button",{name:"重试同一消息"});
        cleanup();client.clear();render(tree());
        expect(await screen.findByText(/原请求只改第 2 条卖点/)).toBeVisible();
        const retry=await screen.findByRole("button",{name:"重试同一消息"});
        await waitFor(()=>expect(retry).toBeEnabled());
        fireEvent.click(retry);
        await waitFor(()=>expect(fixture.request.mock.calls.filter(([r])=>r.route==="message")).toHaveLength(2));
        expect(fixture.request.mock.calls.filter(([r])=>r.route==="message")[1][0]).toMatchObject({body,key:sent[0][0].key});
      }
      else expect(body.prepareProductContent).toBe(true);
      return;
    }
    fireEvent.click(await screen.findByRole("button",{name}));
    if(scenario==="ready"||scenario==="remove"){
      await screen.findByText(/已采用组合文案的商品 · 版本 9007199254740994/);
      expect(prompt).toHaveFocus();
      if(scenario==="remove"){
        delay=true;
        fireEvent.click(screen.getByRole("button",{name}));
        await waitFor(()=>expect(reads).toBe(3));
        fireEvent.click(screen.getByTitle("移除商品"));
        await act(async()=>delayed.resolve({subject:current}));
        await waitFor(()=>expect(screen.queryByText(/正在核对已采用的商品版本/)).toBeNull());
        expect(screen.queryByText(/已采用组合文案的商品/)).toBeNull();
      }
    }else{
      await screen.findByText(/请重新选择商品/);
      expect(screen.queryByText(/已采用组合文案的商品/)).toBeNull();
    }
    expect(prompt).toHaveValue("这是我的草稿");
    expect(reads).toBeGreaterThanOrEqual(2);
    expect(fixture.request.mock.calls.every(([input])=>input.method==="GET")).toBe(true);
  }finally{vi.unstubAllGlobals()}
});

it.each(["running","paused","not started","unknown","missing","error","no review","ambiguous","not ours"])("shows the bound generation stage with no write or automatic review read (%s)",async scenario=>{
  const reply="33333333-3333-4333-8333-333333333333",taskId="22222222-2222-4222-8222-222222222222";
  const link={assistantMessageId:scenario==="not ours"?operationId:reply,proposalId:operationId,taskId,summary:{
    parameters:{targetLanguage:"de-DE",description:true},state:scenario==="running"?"RUNNING":scenario==="paused"?"PAUSED":scenario==="no review"?"WAITING_CONFIRMATION":"ERROR",
    reason:scenario==="unknown"?"EXECUTION_OUTCOME_UNKNOWN":scenario==="missing"?"CONTENT_EVIDENCE_MISSING":scenario==="not started"?"START_NOT_CLAIMED":undefined}};
  fixture.request.mockResolvedValue({conversation:{...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}},before:"",proposals:[],
    messages:[{ID:reply,ConversationID:conversationId,Author:"ASSISTANT",Content:"这是原回复",Sequence:2,CreatedAt:conversation.CreatedAt}],
    contentProgressLinks:[link],contentSubmissionLinks:scenario==="ambiguous"?[link]:[]});
  render(<QueryClientProvider client={client}><ChatPage mode="detail" conversationId={conversationId} productReviewAvailable/></QueryClientProvider>);
  await screen.findByText("这是原回复");
  if(scenario==="ambiguous"||scenario==="not ours"){
    expect(screen.queryByRole("region",{name:"商品文案进展"})).toBeNull();
    return;
  }
  const card=within(await screen.findByRole("region",{name:"商品文案进展"}));
  const phase:Record<string,string>={running:"生成中",paused:"已暂停","not started":"尚未启动",unknown:"结果待核实",missing:"需要补充资料",error:"生成失败","no review":"暂不可送审"};
  expect(card.getByText(phase[scenario])).toBeVisible();
  expect(card.getByText(/描述/)).toBeVisible();
  expect(card.getByRole("link")).toHaveAttribute("href","/workbench/ai/tasks/"+taskId);
  expect(screen.queryByRole("button",{name:"查看待送审文案"})).toBeNull();
  expect(fixture.request.mock.calls.some(([input])=>input.method==="POST"||input.route==="task-read")).toBe(false);
});

it("stays on an ordinary saved product confirmation and reads the original reply without another write",async()=>{
  fixture.context.aiWorkbenchExecutionKind="product.content.localize";
  const taskId="22222222-2222-4222-8222-222222222222",assistantMessageId="33333333-3333-4333-8333-333333333333";
  const parameters={targetLanguage:"en-US",description:true};
  const taskSelection={subject:{kind:"own_product",id:operationId,catalogVersion:"3",publicationId:"saved"},capability:"product.content.localize",parameters};
  const task={id:taskId,conversationId,proposalId:operationId,kind:"product.content.localize",taskSelection};
  const request=Promise.withResolvers<{task:typeof task}>();
  let confirmed=false;
  fixture.request.mockImplementation(async({route})=>{
    if(route==="confirm"){const reply=await request.promise;confirmed=true;return reply}
    if(route==="conversation-read")return {conversation:{...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}},before:"",
      messages:[{ID:operationId,ConversationID:conversationId,Author:"USER",Content:"写一段英文描述",Sequence:1,CreatedAt:conversation.CreatedAt},
        {ID:assistantMessageId,ConversationID:conversationId,Author:"ASSISTANT",Content:"原方案",Sequence:2,CreatedAt:conversation.CreatedAt}],
      proposals:[{id:operationId,digest:"a".repeat(64),sourceSequence:1,kind:"product.content.localize",goalSummary:"写描述",taskSelection,
        detailsAvailable:true,executionProfileReady:true,executionAuthorized:true,humanReviewRequired:true,confirmedTaskId:confirmed?taskId:undefined}],
      contentSubmissionLinks:confirmed?[{assistantMessageId,taskId,proposalId:operationId,summary:{parameters,state:"WAITING_CONFIRMATION"}}]:[]};
    throw new Error("unexpected request");
  });
  render(<QueryClientProvider client={client}><ChatPage mode="detail" conversationId={conversationId} productReviewAvailable/></QueryClientProvider>);
  fireEvent.click(await screen.findByRole("button",{name:"确认并创建任务"}));
  expect(await screen.findByText("正在确认任务…")).toBeVisible();
  expect(screen.queryByText("生成中")).toBeNull();
  await act(async()=>request.resolve({task}));
  expect(await screen.findByText("已生成，待送审")).toBeVisible();
  expect(screen.getByRole("button",{name:"查看待送审文案"})).toBeVisible();
  expect(fixture.push).not.toHaveBeenCalled();
  expect(fixture.request.mock.calls.filter(([r])=>r.method==="POST")).toHaveLength(1);
});

it("drops the read-only excerpt on blur and keeps it hidden after access is withdrawn",async()=>{
  const assistantMessageId="33333333-3333-4333-8333-333333333333";
  const excerpt="<b>Private</b> [Click](https://invalid.test)";
  const page={conversation:{...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}},before:"",proposals:[],
    messages:[{ID:assistantMessageId,ConversationID:conversationId,Author:"ASSISTANT",Content:"原回复",Sequence:2,CreatedAt:conversation.CreatedAt}]};
  let revoked=false;
  const again=Promise.withResolvers<typeof page>();
  fixture.request.mockImplementation(async({route})=>{
    if(route==="image-question-readiness")return {available:false};
    if(route!=="conversation-read")throw new Error("unexpected task read");
    if(revoked)return again.promise;
    return {...page,contentReviewLinks:[{assistantMessageId,proposalId:operationId,taskId:"22222222-2222-4222-8222-222222222222",
      reviewId:"44444444-4444-4444-8444-444444444444",summary:{state:"WAITING_CONFIRMATION",reviewState:"pending",
      parameters:{targetLanguage:"en-US",description:true},description:excerpt}}]};
  });
  render(<QueryClientProvider client={client}><ChatPage mode="detail" conversationId={conversationId} productReviewAvailable/></QueryClientProvider>);
  expect(await screen.findByText(excerpt)).toBeVisible();
  expect(screen.queryByRole("link",{name:"Click"})).toBeNull();
  revoked=true;
  fireEvent.blur(window);
  expect(screen.queryByText(excerpt)).toBeNull();
  fireEvent.focus(window);
  expect(screen.queryByText(excerpt)).toBeNull();
  await act(async()=>again.resolve(page));
  await waitFor(()=>expect(screen.queryByRole("button",{name:"查看商品建议"})).toBeNull());
  expect(screen.queryByText(excerpt)).toBeNull();
  const reads=fixture.request.mock.calls.map(([r])=>r);
  expect(reads.every(r=>r.method==="GET" && ["conversation-read","image-question-readiness"].includes(r.route))).toBe(true);
  expect(reads.filter(r=>r.route==="conversation-read")).toHaveLength(2);
});

it.each(["point-2","title","description","sellingPoints","point-3","clarify","stale","draft","later choice","multiple","unread","unlinked reply","greeting","planned title","planned description","wrong member","other receipt","other message","split","no access"])("offers a verified natural revision without sending (%s)",async scenario=>{
  fixture.context.aiWorkbenchExecutionKind="product.content.localize";
  if(scenario!=="no access")fixture.context.permissions.push("workbench.collection.read");
  const original=contentProposalFixture(),reviewId=original.proposal_id;
  const planned=scenario==="planned title"?"title":scenario==="planned description"?"description":undefined;
  const selection=planned?{targetLanguage:"en-US",[planned]:true}:{...original.content.selection,sellingPoints:true};
  const taskId="22222222-2222-4222-8222-222222222222",assistantMessageId="33333333-3333-4333-8333-333333333333";
  const subject={kind:"own_product",id:reviewId,catalogVersion:"1",publicationId:"publication"};
  const current={...subject,catalogVersion:"9007199254740994",publicationId:"adopted"};
  const value={field:"selling_points",value:'["First","Second"]'};
  const proposal={...original,owner:"user-a",state:"applied",revision:"3",
    content:{...original.content,selection,before:[...original.content.before,value].filter(v=>!planned||v.field===planned),
      after:[...original.content.after,value].filter(v=>!planned||v.field===planned)},
    execution:{...original.execution,ContentSelection:selection,scope:{OrganizationID:"org-a",ActorID:scenario==="wrong member"?"other":"user-a"},binding:{...original.execution.binding,ContextKind:"own_product"}},
    apply_receipt:{proposal_id:reviewId,revision:"3",product_version:current.catalogVersion,
      publication_id:scenario==="other receipt"?"different":current.publicationId,actor:"user-a",at:conversation.CreatedAt}};
  const source={ID:assistantMessageId,ConversationID:conversationId,Author:"ASSISTANT",Content:"已准备组合",Sequence:2,CreatedAt:conversation.CreatedAt};
  const anchor={assistantMessageId,taskId,proposalId:operationId,reviewId,summary:{parameters:selection,reviewState:"applied",state:"COMPLETED",
    ...(planned?{[planned]:"Suggested "+planned}:{title:"Suggested title",description:"Suggested description",firstSellingPoint:"First",sellingPointsCount:2})}};
  const hint=planned??(["title","description","sellingPoints","point-3","clarify"].includes(scenario)?scenario:"point-2");
  const requestText=hint==="title"?"标题更精炼":hint==="description"?"描述更简短":hint==="sellingPoints"?"所有卖点都简短些":"第二条写得更自然一点";
  const later={...source,ID:"44444444-4444-4444-8444-444444444444",Sequence:4};
  const competing={...anchor,assistantMessageId:scenario==="split"?assistantMessageId:later.ID,taskId:crypto.randomUUID(),reviewId:crypto.randomUUID(),proposalId:crypto.randomUUID()};
  const delayed=Promise.withResolvers<{subject:typeof current}>();
  let reads=0;
  fixture.request.mockImplementation(async({route})=>{
    if(route==="scope-options")return scopeOptions;
    if(route==="task-read"){
      reads++;
      return {task:{id:taskId,conversationId,proposalId:operationId,kind:"product.content.localize",
        reviewId,reviewState:"applied",state:"COMPLETED",agentRunId:original.execution.runId,
        projectionAvailable:true,productDetailsAvailable:true,productKey:original.input.product_key,taskSelection:{subject,capability:"product.content.localize",parameters:selection},
        chatOrigin:{messageId:operationId,before:2,appliedContent:planned?{route:"planned",subject:current}:{route:"direct",subject:current,sellingPointsCount:2}}}};
    }
    if(route==="subject-read"&&scenario==="later choice")return delayed.promise;
    if(route==="subject-read")return {subject:scenario==="stale"?{...current,publicationId:"other"}:current};
    if(route==="message")throw new AIWorkbenchError("OUTCOME_UNKNOWN");
    return {conversation:{...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}},directProductContentPurposes:planned?undefined:["product.content.title","product.content.description","product.content.selling_points","product.content.combined"],plainReplyAvailable:true,
      messages:[source,...(scenario==="multiple"||scenario==="unlinked reply"?[later]:scenario==="greeting"?[{...later,ordinaryReply:true,Content:"你好"}]:[]),{...source,ID:crypto.randomUUID(),Author:"USER",Content:requestText,Sequence:5,revisionHint:hint},
        ...(scenario==="other message"?[{...source,ID:crypto.randomUUID(),Author:"USER",Content:"另一件事",Sequence:6}]:[])],
      proposals:[],before:scenario==="unread"?"2":"",contentReviewLinks:[anchor,...(["multiple","split"].includes(scenario)?[competing]:[])]};
  });
  vi.stubGlobal("fetch",vi.fn(async()=>Response.json(proposal)));
  try{
    render(<QueryClientProvider client={client}><ChatPage mode="detail" conversationId={conversationId} productReviewAvailable/></QueryClientProvider>);
    const prompt=await screen.findByLabelText("需求");
    await screen.findByText(requestText);
    const button=()=>screen.queryByRole("button",{name:"带入本次修改"});
    if(["no access","other message","split"].includes(scenario)){
      await screen.findByRole("button",{name:"发送消息"});
      expect(button()).toBeNull();
      expect(reads).toBe(0);
      return;
    }
    if(scenario==="multiple"||scenario==="unread"||scenario==="unlinked reply"){
      const chooser=await screen.findByLabelText("选择已采用的文案");
      expect(chooser).toHaveValue("");
      expect(reads).toBe(0);
      expect(button()).toBeNull();
      fireEvent.change(chooser,{target:{value:taskId}});
    }
    if(scenario==="point-3"||scenario==="clarify"||scenario==="wrong member"||scenario==="other receipt"){
      await screen.findByText(/请在原商品建议中选择续改范围|无法核对这份文案/);
      expect(button()).toBeNull();
      return;
    }
    const action=await screen.findByRole("button",{name:"带入本次修改"});
    expect(prompt).toHaveValue("");
    expect(fixture.request.mock.calls.some(([r])=>r.route==="message")).toBe(false);
    if(scenario==="draft"){
      fireEvent.change(prompt,{target:{value:"我的草稿"}});
      expect(button()).toBeNull();
      expect(prompt).toHaveValue("我的草稿");
      return;
    }
    if(hint==="point-2")expect(screen.getByText("Second")).toBeVisible();
    fireEvent.click(action);
    if(scenario==="later choice"){
      await waitFor(()=>expect(reads).toBe(2));
      fireEvent.change(prompt,{target:{value:"保留新输入"}});
      await act(async()=>delayed.resolve({subject:current}));
      expect(prompt).toHaveValue("保留新输入");
      expect(screen.queryByTitle("移除商品")).toBeNull();
      return;
    }
    if(scenario==="stale"){
      await screen.findByText(/请重新选择商品/);
      expect(prompt).toHaveValue("");
      return;
    }
    await waitFor(()=>expect(prompt).toHaveValue(requestText));
    expect(reads).toBe(2);
    expect(fixture.request.mock.calls.some(([r])=>r.route==="message")).toBe(false);
    fireEvent.click(screen.getByRole("button",{name:planned?"生成文案方案":"发送消息"}));
    await waitFor(()=>expect(fixture.request.mock.calls.some(([r])=>r.route==="message")).toBe(true));
    const body=fixture.request.mock.calls.find(([r])=>r.route==="message")![0].body;
    expect(body.content).toBe(requestText);
    expect(body.revisionTaskId).toBe(planned?undefined:taskId);
    if(planned)expect(body).not.toHaveProperty("prepareProductContent");
    expect(body.taskSelection).toEqual({subject:current,capability:"product.content.localize",parameters:{targetLanguage:selection.targetLanguage,[hint==="point-2"?"sellingPoints":hint]:true}});
    expect(body.requestedSellingPointPosition).toBe(hint==="point-2"?2:undefined);
    expect(body.requestedSellingPointsCount).toBe(["point-2","sellingPoints"].includes(hint)?2:undefined);
  }finally{vi.unstubAllGlobals()}
});

it.each(["consumed","new draft","during apply","other proposal"])("handles the selected product after inline application (%s)",async scenario=>{
  fixture.context.aiWorkbenchExecutionKind="product.content.localize";
  fixture.context.permissions.push("workbench.collection.read","listingkit.admin.write");
  const original=contentProposalFixture(),reviewId=original.proposal_id;
  const taskId="22222222-2222-4222-8222-222222222222",assistantMessageId="33333333-3333-4333-8333-333333333333";
  const subject={kind:"own_product",id:operationId,catalogVersion:"1",publicationId:"publication"};
  const selection={targetLanguage:"en-US",description:true};
  const taskSelection={subject,capability:"product.content.localize",parameters:selection};
  const current={...subject,catalogVersion:"2",publicationId:"applied"};
  let applied=false;
  const applying=Promise.withResolvers<void>();
  const requests:unknown[]=[];
  const review=()=>({...original,owner:"user-a",state:applied?"applied":"accepted",revision:applied?"3":"2",
    content:{...original.content,selection,before:original.content.before.slice(1),after:original.content.after.slice(1)},
    execution:{...original.execution,ContentSelection:selection,scope:{OrganizationID:"org-a",ActorID:"user-a"},
      binding:{...original.execution.binding,ContextKind:"own_product",ContextID:operationId}},
    ...(applied?{apply_receipt:{proposal_id:reviewId,revision:"3",product_version:"2",publication_id:"applied",actor:"user-a",at:conversation.CreatedAt}}:{})});
  fixture.request.mockImplementation(async({route,body})=>{
    if(route==="scope-options")return scopeOptions;
    if(route==="subject-read")return {subject:applied?current:subject,productKey:original.input.product_key};
    if(route==="message"){
      requests.push(body);
      if(requests.length===2)throw new AIWorkbenchError("OUTCOME_UNKNOWN");
      return {state:"COMPLETE",proposalId:scenario==="other proposal"?crypto.randomUUID():operationId};
    }
    if(route==="task-read")return {task:{id:taskId,proposalId:operationId,conversationId,kind:taskSelection.capability,
      reviewId,reviewState:review().state,state:applied?"COMPLETED":"WAITING_CONFIRMATION",agentRunId:original.execution.runId,
      projectionAvailable:true,productDetailsAvailable:true,productKey:original.input.product_key,taskSelection,
      chatOrigin:{messageId:operationId,before:2,...(applied&&{appliedContent:{route:"direct",subject:current}})}}};
    return {conversation:{...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}},directProductContentPurposes:["product.content.description"],plainReplyAvailable:true,
      messages:requests.length?[{ID:assistantMessageId,ConversationID:conversationId,Author:"ASSISTANT",Content:"生成文案",Sequence:2,CreatedAt:conversation.CreatedAt}]:[],
      proposals:[],before:"",contentReviewLinks:requests.length?[{assistantMessageId,proposalId:operationId,taskId,reviewId}]:[]};
  });
  vi.stubGlobal("fetch",vi.fn(async(url:string)=>{
    if(url.endsWith("/apply")){
      if(scenario==="during apply")await applying.promise;
      applied=true;
    }
    return Response.json(review());
  }));
  try{
    render(<QueryClientProvider client={client}><ChatPage mode="detail" conversationId={conversationId} productReviewAvailable/></QueryClientProvider>);
    await openProductResources();
    fireEvent.click(await screen.findByRole("button",{name:"选择我的商品"}));
    await screen.findByText(/版本 1/);
    closeProductResources();
    const prompt=screen.getByLabelText("需求");
    fireEvent.change(prompt,{target:{value:"帮我写一段描述"}});
    fireEvent.click(screen.getByRole("button",{name:"发送消息"}));
    fireEvent.click(await screen.findByRole("button",{name:"查看商品建议"}));
    expect(requests[0]).toMatchObject({taskSelection});
    if(scenario==="new draft")fireEvent.change(prompt,{target:{value:"保留草稿"}});
    fireEvent.click(await screen.findByRole("button",{name:"应用到标准商品"}));
    fireEvent.click(await screen.findByRole("button",{name:"确认应用"}));
    if(scenario==="during apply"){
      expect(prompt).toBeEnabled();
      fireEvent.change(prompt,{target:{value:"保留草稿"}});
      await act(async()=>applying.resolve());
    }
    await screen.findByRole("button",{name:"继续改描述"});
    if(scenario!=="consumed"){
      expect(screen.getByTitle("移除商品")).toBeVisible();
      expect(prompt).toHaveValue(scenario==="new draft"||scenario==="during apply"?"保留草稿":"");
      return;
    }
    expect(screen.queryByTitle("移除商品")).toBeNull();
    fireEvent.change(prompt,{target:{value:"描述再改简短些"}});
    fireEvent.click(screen.getByRole("button",{name:"发送消息"}));
    await waitFor(()=>expect(requests).toHaveLength(2));
    expect(requests[1]).toEqual({content:"描述再改简短些",plainReply:"chat-plain-reply-v2"});
  }finally{vi.unstubAllGlobals()}
});

it.each(["continue","previous","restore","restore unknown","restore unknown denied","restore unknown missing","restore unknown unavailable","restore stale","restore denied","restore blur","restore retry","restore permission retry","restore slow","select multiple","cross versions","cross applied","cross wrong source","cross regrow","cross read only","cross revoked","draft after blur","draft revision changes","clarify previous","wrong targets","wrong child","removed","added","previous-point-1","previous-description","unlinked","other product","fork","wrong proof","stale","history","restricted"])("links Chat copy versions by their receipts (%s)",async scenario=>{
  fixture.context.aiWorkbenchExecutionKind="product.content.localize";
  fixture.context.permissions.push("workbench.collection.read");
  const original=contentProposalFixture();
  const key=(i:number)=>"20000000-1234-4321-8765-00000000"+String(i).padStart(4,"0");
  const subject={kind:"own_product",id:operationId,catalogVersion:"1",publicationId:"publication"};
  const mid={...subject,catalogVersion:"8",publicationId:"adopted-v8"};
  const head={...subject,catalogVersion:"9007199254740994",publicationId:"adopted-v9"};
  const selection={sellingPoints:true,targetLanguage:"en-US"};
  const version=(before:typeof subject,after:typeof subject,index:number,old:string[],now:string[])=>{
    const taskId=key(index),reviewId=key(index+1),proposalId=key(index+2),assistantMessageId=key(index+3);
    const restricted=scenario==="restricted"&&index===5;
    const v=(points:string[])=>[{field:"selling_points",value:JSON.stringify(points)}];
    const review={...original,owner:"user-a",state:"applied",revision:"3",proposal_id:reviewId,input:{...original.input,base_version:before.catalogVersion},
      content:{...original.content,selection,before:v(old),after:v(now)},...(restricted?{selling_point_position:2}:{}),
      execution:{...original.execution,runId:taskId,ContentSelection:selection,scope:{OrganizationID:"org-a",ActorID:"user-a"},
        binding:{...original.execution.binding,ContextKind:"own_product",ContextID:before.id,CatalogVersion:before.catalogVersion,PublicationID:before.publicationId}},
      apply_receipt:{proposal_id:reviewId,revision:"3",product_version:after.catalogVersion,publication_id:after.publicationId,actor:"user-a",at:conversation.CreatedAt}};
    const task={id:taskId,conversationId,proposalId,kind:"product.content.localize",state:"COMPLETED",reviewId,reviewState:"applied",
      agentRunId:taskId,projectionAvailable:true,productDetailsAvailable:true,productKey:original.input.product_key,
      taskSelection:{subject:before,capability:"product.content.localize",parameters:selection},
      chatOrigin:{messageId:operationId,before:index+1,...(index===5&&scenario!=="stale"&&{appliedContent:{subject:after,route:"direct",sellingPointsCount:now.length}})}};
    const summary={parameters:selection,reviewState:"applied",state:"COMPLETED",sellingPointsCount:now.length,
      ...(restricted?{revisedSellingPoint:now[1],sellingPointPosition:2}:{firstSellingPoint:now[0]}),
      versionChange:{before,after:scenario==="wrong proof"&&index===5?{...after,publicationId:"other"}:after}};
    return {review,task,link:{assistantMessageId,taskId,reviewId,proposalId,summary},
      message:{ID:assistantMessageId,ConversationID:conversationId,Author:"ASSISTANT",Content:"同一份摘要",Sequence:index+1,CreatedAt:conversation.CreatedAt}};
  };
  const regrow=scenario==="cross regrow";
  const step={...subject,catalogVersion:"4",publicationId:"adopted-v4"};
  const first=version(subject,regrow?step:mid,1,["Old A","Old B"],["Saved A","Saved B"]);
  const bridge=version(step,mid,10,["Saved A","Saved B"],["Saved A"]);
  bridge.message.Sequence=4;
  const start=scenario==="fork"?subject:scenario==="unlinked"?{...mid,publicationId:"different"}:scenario==="other product"?{...mid,id:key(9)}:mid;
  const last=version(start,{...head,id:start.id},5,scenario==="added"||regrow?["Saved A"]:["Saved A","Saved B"],scenario==="removed"?["New A"]:[scenario==="restricted"?"Saved A":"New A","New B"]);
  const versions=regrow?[first,bridge,last]:[first,last];
  if(scenario==="cross read only")Object.assign(last.review.execution_mode,{mode:"read_only"});
  const restore=scenario.startsWith("restore")||scenario==="wrong child";
  const cross=scenario.startsWith("cross ");
  const choose=cross||scenario.startsWith("draft ")||scenario==="select multiple"||scenario==="wrong targets"||scenario==="clarify previous";
  const hint=choose?(scenario==="clarify previous"?"clarify":"previous"):restore?"previous-point-1":["added","removed"].includes(scenario)?"previous-point-2":scenario.startsWith("previous")?scenario:"continue";
  const text=hint==="previous-point-2"?"把第二条换回来":hint==="previous-point-1"?"把第一条换回来":hint==="previous"?"还是上一版更好":"再短一点";
  const query={ID:key(9),Author:"USER",Content:text,Sequence:7,ConversationID:conversationId,CreatedAt:conversation.CreatedAt,revisionHint:hint};
  const childId=key(0);
  const prior={assistantMessageId:first.message.ID,taskId:first.task.id,reviewId:first.review.proposal_id,revision:"3",baseVersion:"1",basePublicationId:"publication",targets:{positions:[1]}};
  const child={...last.review,proposal_id:childId,execution:undefined,execution_mode:undefined,apply_receipt:undefined,revision:"1",state:"pending",
    input:{...last.review.input,base_version:head.catalogVersion},selling_point_position:choose?undefined:1,
    restored_from:{proposal_id:scenario==="wrong child"?key(3):last.review.proposal_id,revision:"3",product_version:head.catalogVersion,publication_id:head.publicationId,
      conversation_id:conversationId,task_id:last.task.id,assistant_message_id:last.message.ID,...(cross?{history:[{...prior,basePublicationId:scenario==="cross wrong source"?"wrong":"publication"}]}:{}),targets:{positions:choose?[1,2]:[1]}},
    content:{...last.review.content,before:last.review.content.after,after:[{field:"selling_points",value:cross?'["Old A","Saved B"]':choose?'["Saved A","Saved B"]':'["Saved A","New B"]'}]}};
  if(scenario==="cross applied")Object.assign(child,{state:"applied",revision:"2",apply_receipt:{
    ...last.review.apply_receipt,revision:"2",proposal_id:childId,product_version:"9007199254740995",publication_id:"applied-next"}});
  let attempts=0,checks=0,reads=0,childReads=0;
  let hideSource=false,denyOlder=false;
  const decisionKeys:string[]=[];
  const receiptKeys:string[]=[];
  let finish=()=>{};
  const slow=new Promise<void>(resolve=>{finish=resolve});
  fixture.context.permissions.push("listingkit.admin.write");
  fixture.request.mockImplementation(async({route,path})=>{
    if(route==="conversation-read"){
      if(hideSource||++reads>6)throw new AIWorkbenchError("DEPENDENCY_UNAVAILABLE");
    }
    if(route==="task-restore-copy-receipt"){
      checks++;
      if(scenario==="restore unknown denied"&&checks===1)throw new AIWorkbenchError("FORBIDDEN");
      if(scenario==="restore unknown unavailable")throw new AIWorkbenchError("DEPENDENCY_UNAVAILABLE");
      return {reviewId:scenario==="restore unknown missing"?null:childId};
    }
    if(route==="task-restore-copy"){
      attempts++;
      if(scenario.startsWith("restore unknown")&&attempts===1)throw new AIWorkbenchError("OUTCOME_UNKNOWN");
      if(scenario==="restore stale")throw new AIWorkbenchError("PROPOSAL_STALE");
      return {reviewId:childId};
    }
    if(route==="scope-options")return scopeOptions;
    if(route==="task-read")return {task:versions.find(v=>path.endsWith(v.task.id))?.task};
    if(route==="message")throw new AIWorkbenchError("OUTCOME_UNKNOWN");
    if(route==="subject-read")return {subject:head};
    return {conversation:{...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}},directProductContentPurposes:["product.content.selling_points"],
      plainReplyAvailable:true,before:"",proposals:[],messages:[...versions.map(v=>v.message),...(scenario==="history"?[]:[query])],contentReviewLinks:versions.map(v=>v.link).reverse()};
  });
  vi.stubGlobal("fetch",vi.fn(async(url:string,init?:RequestInit)=>{
    if(url.endsWith(childId+"/decisions/receipt")){
      receiptKeys.push(new Headers(init?.headers).get("Idempotency-Key")!);
      if(scenario==="restore permission retry"&&receiptKeys.length===1)return Response.json({error:"permission_denied"},{status:403});
      child.state="accepted";child.revision="2";
      return Response.json({proposal_id:childId,found:true});
    }
    if(url.endsWith(childId+"/decisions")){
      decisionKeys.push(new Headers(init?.headers).get("Idempotency-Key")!);
      if(scenario==="restore slow")await slow;
      else if(decisionKeys.length===1)throw Error("lost reply");
      child.state="accepted";child.revision="2";
      return Response.json(child);
    }
    if(url.endsWith(childId)){
      childReads++;
      if(scenario==="restore denied")return Response.json({error:"permission_denied"},{status:403});
      return Response.json(child);
    }
    if(denyOlder&&url.endsWith(first.review.proposal_id))return Response.json({error:"permission_denied"},{status:403});
    return Response.json(versions.find(v=>url.endsWith(v.review.proposal_id))?.review);
  }));
  try{
    const mount=()=>render(<QueryClientProvider client={client}><ChatPage mode="detail" conversationId={conversationId} productReviewAvailable/></QueryClientProvider>);
    const view=mount();
    const prompt=await screen.findByLabelText("需求");
    if(scenario==="cross revoked"){
      fireEvent.click(await screen.findByRole("button",{name:"查看版本 1 → 8 的差异"}));
      await screen.findByText("Old A");
      denyOlder=true;
      fireEvent.click(await screen.findByRole("button",{name:"跨版本选择"}));
      await screen.findByText("部分历史版本无法核对，已停止向前查找。");
      expect(screen.queryByText("Old A")).toBeNull();
      expect(screen.queryByRole("option",{name:"版本 1"})).toBeNull();
      expect(attempts).toBe(0);
      return;
    }
    if(scenario==="cross read only"){
      await screen.findByText("版本 8 → 9007199254740994 · en-US");
      expect(screen.queryByRole("button",{name:"跨版本选择"})).toBeNull();
      return;
    }
    if(cross){
      fireEvent.click(await screen.findByRole("button",{name:"跨版本选择"}));
      if(regrow){
        fireEvent.change(await screen.findByLabelText("第 2 条卖点取自"),{target:{value:"1"}});
        expect(screen.getByText("Old B")).toBeVisible();
        expect(screen.getByText("New B")).toBeVisible();
        expect(screen.queryByText("Saved B")).toBeNull();
        fireEvent.click(screen.getByRole("button",{name:"组合送审"}));
        await waitFor(()=>expect(attempts).toBe(1));
        expect(fixture.request.mock.calls.find(([r])=>r.route==="task-restore-copy")?.[0].body).toMatchObject({
          targets:{positions:[2]},history:[{taskId:bridge.task.id,baseVersion:"4"},{...prior,targets:{positions:[2]}}]
        });
        return;
      }
      const submit=await screen.findByRole("button",{name:"组合送审"});
      expect(submit).toBeDisabled();
      fireEvent.change(await screen.findByLabelText("第 1 条卖点取自"),{target:{value:"1"}});
      fireEvent.change(screen.getByLabelText("第 2 条卖点取自"),{target:{value:"8"}});
      expect(screen.getAllByText("Old A").length).toBeGreaterThan(0);
      expect(attempts).toBe(0);
      fireEvent.click(submit);
      await waitFor(()=>expect(childReads).toBe(1));
      const payload=fixture.request.mock.calls.find(([r])=>r.route==="task-restore-copy")?.[0].body;
      expect(payload).toMatchObject({targets:{positions:[1,2]},history:[prior]});
      expect(JSON.stringify(payload)).not.toContain("Old A");
      if(scenario==="cross applied"){
        await screen.findByRole("region",{name:"应用回执"});
        expect(screen.getByText("9007199254740995")).toBeVisible();
        expect(screen.getByText("本次组合基于版本 9007199254740994，上版为版本 8。")).toBeVisible();
        return;
      }
      if(scenario==="cross wrong source"){
        await screen.findByRole("button",{name:"重新读取当前状态"});
        expect(screen.queryByRole("button",{name:"接受提案"})).toBeNull();
        return;
      }
      await screen.findByRole("button",{name:"接受提案"});
      view.unmount();mount();
      await screen.findByRole("button",{name:"编辑内容"});
      expect(attempts).toBe(1);
      return;
    }
    if(choose){
      if(scenario==="clarify previous"){
        const open=await screen.findByRole("button",{name:"选择上版内容"});
        expect(screen.queryByRole("checkbox",{name:"第 1 条卖点"})).toBeNull();
        fireEvent.click(open);
      }
      const submit=await screen.findByRole("button",{name:"恢复所选内容并送审"});
      expect(submit).toBeDisabled();
      fireEvent.click(screen.getByRole("checkbox",{name:"第 2 条卖点"}));
      if(scenario!=="wrong targets")fireEvent.click(screen.getByRole("checkbox",{name:"第 1 条卖点"}));
      expect(attempts).toBe(0);
      fireEvent.click(submit);
      await waitFor(()=>expect(childReads).toBe(1));
      if(scenario==="wrong targets"){
        await screen.findByRole("button",{name:"重新读取当前状态"});
        expect(screen.queryByRole("button",{name:"接受提案"})).toBeNull();
        return;
      }
      await screen.findByRole("button",{name:"接受提案"});
      expect(fixture.request.mock.calls.find(([r])=>r.method==="POST")?.[0].body).toMatchObject({targets:{positions:[1,2]}});
      view.unmount();mount();
      const edit=await screen.findByRole("button",{name:"编辑内容"});
      if(scenario.startsWith("draft ")){
        fireEvent.click(edit);
        const draft="My unsaved text";
        fireEvent.change(screen.getByLabelText("编辑第 2 条卖点"),{target:{value:draft}});
        const unfocus=async()=>{await act(async()=>{window.dispatchEvent(new Event("blur"))})};
        const focus=async()=>{await act(async()=>{window.dispatchEvent(new Event("focus"))})};
        await unfocus();
        expect(screen.queryByDisplayValue(draft)).toBeNull();
        expect(JSON.stringify(sessionStorage)).not.toContain(draft);
        expect(JSON.stringify(localStorage)).toContain(draft);
        if(scenario==="draft revision changes")child.revision="2";
        await focus();
        if(scenario==="draft after blur"){
          expect(await screen.findByLabelText("编辑第 2 条卖点")).toHaveValue(draft);
          fireEvent.click(screen.getByRole("button",{name:"取消编辑"}));
          await unfocus();
          await focus();
        }
        fireEvent.click(await screen.findByRole("button",{name:"编辑内容"}));
        expect(screen.getByLabelText("编辑第 2 条卖点")).toHaveValue("Saved B");
        expect(decisionKeys).toHaveLength(0);
      }
      expect(attempts).toBe(1);
      return;
    }
    if(restore){
      const submit=await screen.findByRole("button",{name:"将第 1 条换回上版并送审"});
      expect(attempts).toBe(0);
      fireEvent.click(submit);
      if(scenario==="restore stale"){
        await screen.findByText(/无法恢复所选内容/);
        expect(attempts).toBe(1);
        view.unmount();mount();
        await screen.findByRole("button",{name:"将第 1 条换回上版并送审"});
        expect(screen.queryByRole("button",{name:"核实本次送审"})).toBeNull();
        return;
      }
      if(scenario.startsWith("restore unknown")){
        await screen.findByRole("button",{name:"核实本次送审"});
        view.unmount();mount();
        fireEvent.click(await screen.findByRole("button",{name:"核实本次送审"}));
      }
      if(scenario==="restore unknown denied"){
        await screen.findByText(/当前没有送审权限/);
        expect(screen.queryByRole("button",{name:"将第 1 条换回上版并送审"})).toBeNull();
        fireEvent.click(screen.getByRole("button",{name:"核实本次送审"}));
      }
      const requests=fixture.request.mock.calls.filter(([r])=>r.method==="POST").map(([r])=>r);
      if(scenario.startsWith("restore unknown")){
        expect(attempts).toBe(1);
        expect(requests.slice(1).map(r=>r.route)).toEqual(scenario==="restore unknown denied"?["task-restore-copy-receipt","task-restore-copy-receipt"]:["task-restore-copy-receipt"]);
        for(const read of requests.slice(1)){
          expect(read.path).toBe(requests[0].path+"-receipt");
          expect(read.body).toEqual(requests[0].body);
        }
        if(scenario==="restore unknown unavailable"){
          await screen.findByRole("button",{name:"核实本次送审"});
          expect(screen.queryByRole("button",{name:"重试原送审"})).toBeNull();
          return;
        }
        if(scenario==="restore unknown missing"){
          fireEvent.click(await screen.findByRole("button",{name:"重试原送审"}));
          const retries=fixture.request.mock.calls.filter(([r])=>r.route==="task-restore-copy");
          expect(retries).toHaveLength(2);
          expect(retries[1][0]).toMatchObject({key:requests[0].key,body:requests[0].body,path:requests[0].path});
        }
      }else expect(requests).toHaveLength(1);
      expect(new Set(requests.map(r=>r.key)).size).toBe(1);
      expect(requests[0].path).toBe("tasks/"+last.task.id+"/restore-copy");
      expect(requests[0].key).toBeTruthy();
      expect(requests[0].key).toBe(requests.at(-1)?.key);
      expect(requests[0].body).toEqual({conversationId,assistantMessageId:last.message.ID,reviewId:last.review.proposal_id,
        revision:"3",productVersion:head.catalogVersion,publicationId:head.publicationId,targets:{positions:[1]}});
      if(scenario==="restore denied"){
        await waitFor(()=>expect(childReads).toBe(1));
        await act(async()=>{await new Promise(resolve=>setTimeout(resolve,60))});
        expect(reads).toBeLessThanOrEqual(2);
        expect(screen.queryByRole("button",{name:"接受提案"})).toBeNull();
        return;
      }
      if(scenario==="wrong child"){
        await screen.findByText(/当前无法在会话中查看这项审核/);
        expect(screen.queryByRole("button",{name:"编辑内容"})).toBeNull();
        return;
      }
      await screen.findByRole("button",{name:"编辑内容"});
      if(scenario==="restore permission retry"){
        const previous=Object.getOwnPropertyDescriptor(fixture.context,"retry");
        Object.assign(fixture.context,{retry:async()=>({user:{id:"user-a"},effectiveOrganizationId:"org-a",effectiveMemberId:fixture.context.effectiveMemberId,selectionRequired:false,organizations:[{id:"org-a",roles:fixture.context.roles}]})});
        try{
          fireEvent.click(screen.getByRole("button",{name:"接受提案"}));
          fireEvent.click(await screen.findByRole("button",{name:"核实本次操作"}));
          const reauthorize=await screen.findByRole("button",{name:"重新加载企业上下文"});
          expect(screen.queryByRole("button",{name:"接受提案"})).toBeNull();
          fireEvent.click(reauthorize);
          const check=await screen.findByRole("button",{name:"核实本次操作"});
          await waitFor(()=>expect(check).toBeEnabled());
          fireEvent.click(check);
          await screen.findByRole("button",{name:"应用到标准商品"});
          expect(decisionKeys).toHaveLength(1);
          expect(receiptKeys).toEqual([decisionKeys[0],decisionKeys[0]]);
        }finally{
          if(previous)Object.defineProperty(fixture.context,"retry",previous);
          else Reflect.deleteProperty(fixture.context,"retry");
        }
        return;
      }
      if(scenario==="restore slow"){
        fireEvent.click(screen.getByRole("button",{name:"接受提案"}));
        await waitFor(()=>expect(decisionKeys).toHaveLength(1));
        await act(async()=>{window.dispatchEvent(new Event("blur"));window.dispatchEvent(new Event("focus"))});
        await waitFor(()=>expect(childReads).toBeGreaterThan(1));
        await screen.findByRole("button",{name:"接受提案"});
        finish();
        await screen.findByRole("button",{name:"应用到标准商品"});
        expect(decisionKeys).toHaveLength(1);
        return;
      }
      if(scenario==="restore blur"||scenario==="restore retry"){
        if(scenario==="restore retry"){
          fireEvent.click(screen.getByRole("button",{name:"接受提案"}));
          await screen.findByRole("button",{name:"核实本次操作"});
          hideSource=true;
        }
        await act(async()=>{window.dispatchEvent(new Event("blur"))});
        if(!hideSource)expect(screen.queryByRole("button",{name:"接受提案"})).toBeNull();
        await act(async()=>{window.dispatchEvent(new Event("focus"))});
        if(hideSource){
          await screen.findByText("会话不可用");
          hideSource=false;
          fireEvent.click(screen.getByRole("button",{name:"重试"}));
          const retry=await screen.findByRole("button",{name:"核实本次操作"});
          await waitFor(()=>expect(retry).toBeEnabled());
          fireEvent.click(retry);
          await waitFor(()=>expect(receiptKeys).toEqual([decisionKeys[0]]));
          await screen.findByRole("button",{name:"应用到标准商品"});
          expect(decisionKeys).toHaveLength(1);
          expect(screen.getByRole("button",{name:"刷新"})).toBeEnabled();
        }else{
          await screen.findByRole("button",{name:"接受提案"});
          expect(childReads).toBeGreaterThan(1);
        }
        return;
      }
      if(scenario==="restore"){
        view.unmount();mount();
        await screen.findByRole("button",{name:"编辑内容"});
        expect(attempts).toBe(1);
      }
      const card=within(screen.getByRole("region",{name:"恢复卖点建议"}));
      expect(card.getByText("第 2 条 · 未变")).toBeVisible();
      expect(card.getByText("New B")).toBeVisible();
      expect(card.getByText("Saved A")).toBeVisible();
      expect(screen.getByLabelText("需求")).toHaveValue("");
      return;
    }
    if(scenario==="history"){
      expect(fixture.request.mock.calls.some(([r])=>r.route==="task-read")).toBe(false);
      fireEvent.click(await screen.findByRole("button",{name:/版本 8 → 9007199254740994/}));
      await screen.findByText("New B");
      fireEvent.change(screen.getByLabelText("选择版本对比"),{target:{value:first.task.id}});
      await screen.findByText("Old B");
      expect(screen.getByText("Saved B")).toBeVisible();
      expect(screen.queryByText("New B")).toBeNull();
    }else if(["unlinked","other product","fork"].includes(scenario)){
      expect(await screen.findByLabelText("选择已采用的文案")).toHaveValue("");
      expect(fixture.request.mock.calls.some(([r])=>r.route==="task-read")).toBe(false);
    }else if(scenario==="wrong proof"||scenario==="stale"){
      await screen.findByText(/无法核对这份文案/);
    }else if(hint.startsWith("previous")){
      if(hint==="previous-description")await screen.findByText(/这次采用没有对应的内容/);
      else if(hint==="previous-point-2"){
        const panel=within(await screen.findByRole("region",{name:"上版文案核对"}));
        const removed=scenario==="removed";
        expect(panel.getByText(removed?"Saved B":"New B")).toBeVisible();
        expect(panel.getByRole("heading",{name:removed?/第 2 条.*已移除/:/第 2 条.*新增/})).toBeVisible();
        expect(panel.queryByText("Saved A")).toBeNull();
        expect(panel.queryByText("New A")).toBeNull();
        const copy=panel.queryByRole("button",{name:"复制上版文字"});
        expect(panel.queryByRole("button",{name:/换回上版并送审/})).toBeNull();
        if(removed){
          const writeText=vi.fn().mockResolvedValue(undefined);
          vi.stubGlobal("navigator",{clipboard:{writeText}});
          fireEvent.click(copy!);
          await panel.findByText("上版文字已复制，商品未变更。");
          expect(writeText).toHaveBeenCalledWith("Saved B");
        }else{
          expect(panel.getByText("原来没有此条")).toBeVisible();
          expect(copy).toBeNull();
        }
      }else {
        const panel=within(await screen.findByRole("region",{name:"上版文案核对"}));
        expect(await panel.findByText("Saved A")).toBeVisible();
        expect(panel.getByText("New A")).toBeVisible();
        expect(!!panel.queryByText("New B")).toBe(hint==="previous");
        expect(panel.getByRole("button",{name:"复制上版文字"})).toBeVisible();
      }
    }else{
      fireEvent.click(await screen.findByRole("button",{name:"带入本次修改"}));
      await waitFor(()=>expect(prompt).toHaveValue(text));
      fireEvent.click(screen.getByRole("button",{name:"发送消息"}));
      await waitFor(()=>expect(fixture.request.mock.calls.some(([r])=>r.route==="message")).toBe(true));
      const body=fixture.request.mock.calls.find(([r])=>r.route==="message")![0].body;
      expect(body).toMatchObject({revisionTaskId:last.task.id,taskSelection:{subject:head},requestedSellingPointsCount:2});
      expect(body.requestedSellingPointPosition).toBe(scenario==="restricted"?2:undefined);
      return;
    }
    expect(prompt).toHaveValue("");
    expect(screen.queryByRole("button",{name:"带入本次修改"})).toBeNull();
    expect(fixture.request.mock.calls.some(([r])=>r.method==="POST")).toBe(false);
  }finally{vi.unstubAllGlobals()}
});

const exactDescriptionAndPoints = "保留这件商品的原标题，只根据已保存的商品资料补一份简短的英文商品描述和 3 条英文卖点。只生成待审核草稿，不采用、不发布，也不要修改其他字段。";

async function chooseOwnDescriptionAndPoints(purposes = ["product.content.combined"], mode: {
  trial?:boolean; verification?:boolean; version?:string; result?:"UNKNOWN"|"COMPLETE"|"FAILED";
} = {}) {
  fixture.context.aiWorkbenchExecutionKind = "product.content.localize";
  const subject = {kind: "own_product", id: operationId, catalogVersion: "3", publicationId: "effective-publication"};
  const scoped = {...conversation, businessScope: {version: "workbench-scope-v1", kind: "general"}};
  fixture.request.mockImplementation(async ({route}) => {
    if (route === "conversation-read") return {
      conversation: {...scoped,businessScope:{...scoped.businessScope,trialQuoteOnly:mode.trial}},
      contentVerificationConfirmationOnly:mode.verification, before: "", directProductContentPurposes: [...purposes], messages: [], proposals: []
    };
    if (route === "subject-read") return {subject: {...subject,catalogVersion:mode.version ?? subject.catalogVersion}, productKey: "product"};
    if (route === "message") return {state: mode.result ?? "COMPLETE", userMessageId: operationId, sourceSequence: 1};
    throw new AIWorkbenchError("INVALID_REQUEST");
  });
  fixture.context.permissions.push("workbench.collection.read");
  const view = render(tree());
  await openProductResources();
  fireEvent.click(await screen.findByRole("button", {name: "选择我的商品"}));
  await screen.findByText(/版本 3/);
  fireEvent.click(screen.getByRole("checkbox", {name: "卖点"}));
  closeProductResources();
  const type = (value: string) => fireEvent.change(screen.getByLabelText("需求"), {target: {value}});
  type(exactDescriptionAndPoints);
  return {
    type, subject, view,
    quantity: () => screen.getByLabelText("卖点条数（选填）"),
    send: async () => {
      const send = screen.getByRole("button", {name: "发送消息"});
      await waitFor(() => expect(send).toBeEnabled());
      fireEvent.click(send);
      return waitFor(() => {
        const call = fixture.request.mock.calls.find(([req]) => req.route === "message");
        expect(call).toBeDefined();
        return call![0].body;
      });
    }
  };
}

it("only uses a visible confirmed count for the original description and points request", async () => {
  const {quantity, send, subject} = await chooseOwnDescriptionAndPoints();
  expect(quantity()).toHaveValue("");
  fireEvent.click(screen.getByRole("button", {name:"填入 3 条卖点"}));
  expect(quantity()).toHaveValue("3");
  expect(fixture.request.mock.calls.some(([req]) => req.route === "message")).toBe(false);
  const body = await send();
  expect(body).toMatchObject({content:exactDescriptionAndPoints,requestedSellingPointsCount:3,
    taskSelection:{subject,parameters:{description:true,sellingPoints:true,targetLanguage:"en-US"}}});
  expect(body.taskSelection.parameters.title).toBeFalsy();
  expect(body.taskSelection.parameters.seoKeywords).toBeFalsy();
});

it("keeps the planner path when a suggested count is not confirmed", async () => {
  const {send} = await chooseOwnDescriptionAndPoints();
  expect(await send()).not.toHaveProperty("requestedSellingPointsCount");
});

it("invalidates the confirmed count on edits and leaves a manually corrected count alone", async () => {
  const {type,quantity,send} = await chooseOwnDescriptionAndPoints();
  fireEvent.click(screen.getByRole("button", {name:"填入 3 条卖点"}));
  type("英文描述和 4 条卖点");
  expect(quantity()).toHaveValue("");
  fireEvent.click(screen.getByRole("button", {name:"填入 4 条卖点"}));
  fireEvent.change(quantity(), {target:{value:"5"}});
  type(exactDescriptionAndPoints);
  expect(screen.queryByRole("button", {name:/填入.*条卖点/})).not.toBeInTheDocument();
  expect(await send()).toMatchObject({requestedSellingPointsCount:5});
});

it("does not carry a confirmed count through changing and restoring the field selection", async () => {
  const {quantity} = await chooseOwnDescriptionAndPoints();
  fireEvent.click(screen.getByRole("button", {name:"填入 3 条卖点"}));
  await openProductResources();
  const title = screen.getByRole("checkbox", {name:"标题"});
  fireEvent.click(title);
  fireEvent.click(title);
  closeProductResources();
  expect(quantity()).toHaveValue("");
});


it("does not infer a combined route from two separately eligible purposes", async () => {
  const {send} = await chooseOwnDescriptionAndPoints(["product.content.description","product.content.selling_points"]);
  expect(screen.queryByRole("button", {name:/填入.*条卖点/})).not.toBeInTheDocument();
  expect(screen.queryByLabelText(/卖点条数/)).not.toBeInTheDocument();
  expect(await send()).not.toHaveProperty("requestedSellingPointsCount");
});

it.each(["purpose", "trial", "verification"])("keeps the draft but requires a new choice after a refocus loses and later regains combined eligibility: %s", async reason => {
  const purposes = ["product.content.combined"];
  const mode: {trial?:boolean; verification?:boolean} = {};
  const {quantity, send} = await chooseOwnDescriptionAndPoints(purposes,mode);
  const fill = () => screen.findByRole("button", {name:"填入 3 条卖点"});
  fireEvent.click(await fill());
  expect(quantity()).toHaveValue("3");
  const focus = async () => {
    const count = () => fixture.request.mock.calls.filter(([request]) => request.route === "conversation-read").length;
    const was = count();
    await act(async () => {
      window.dispatchEvent(new Event("blur"));
      window.dispatchEvent(new Event("focus"));
    });
    await waitFor(() => expect(count()).toBeGreaterThan(was));
  };
  if (reason === "purpose") purposes.splice(0,1,"product.content.description");
  else if (reason === "trial") mode.trial=true;
  else mode.verification=true;
  await focus();
  const submit = () => screen.getByRole("button", {name:"发送消息"});
  if (reason === "trial") {
    // A quote-only conversation hides the entire composer.
    await waitFor(() => expect(screen.queryByLabelText("需求")).toBeNull());
    expect(screen.queryByRole("button", {name:"发送消息"})).toBeNull();
  } else {
    await screen.findByText(/请重新确认卖点条数/);
    expect(screen.getByLabelText("需求")).toHaveValue(exactDescriptionAndPoints);
    if (reason === "purpose") expect(screen.queryByLabelText(/卖点条数/)).toBeNull();
    expect(submit()).toBeDisabled();
    fireEvent.click(submit());
  }
  expect(screen.queryByRole("button",{name:"填入 3 条卖点"})).toBeNull();
  purposes.splice(0,1,"product.content.combined");
  delete mode.trial; delete mode.verification;
  await focus();
  const reselect = await fill();
  expect(screen.getByLabelText("需求")).toHaveValue(exactDescriptionAndPoints);
  expect(screen.getByText(/请重新确认卖点条数/)).toBeVisible();
  expect(quantity()).toHaveValue("");
  expect(submit()).toBeDisabled();
  fireEvent.click(submit());
  expect(fixture.request.mock.calls.some(([request]) => request.route === "message")).toBe(false);
  fireEvent.click(reselect);
  expect(await send()).toMatchObject({requestedSellingPointsCount:3});
});

async function refocusCountConversation() {
  const reads = () => fixture.request.mock.calls.filter(([request])=>request.route === "conversation-read").length;
  const before = reads();
  await act(async () => {
    window.dispatchEvent(new Event("blur"));
    window.dispatchEvent(new Event("focus"));
  });
  await waitFor(() => expect(reads()).toBeGreaterThan(before));
}

it.each(["edited suggestion", "direct input"])("does not silently omit a manually set count after losing the combined route: %s", async source => {
  const purposes = ["product.content.combined"];
  const {quantity} = await chooseOwnDescriptionAndPoints(purposes);
  if (source === "edited suggestion") fireEvent.click(await screen.findByRole("button", {name:"填入 3 条卖点"}));
  fireEvent.change(quantity(), {target:{value:"5"}});
  purposes.splice(0,1,"product.content.description");
  await refocusCountConversation();
  await waitFor(() => expect(screen.queryByLabelText(/卖点条数/)).toBeNull());
  const submit = screen.getByRole("button", {name:"发送消息"});
  expect(submit).toBeDisabled();
  fireEvent.click(submit);
  expect(fixture.request.mock.calls.some(([request])=>request.route === "message")).toBe(false);
});

it("requires a fresh selection instead of restoring the manually edited count after permissions recover", async () => {
  const purposes = ["product.content.combined"];
  const {quantity,send} = await chooseOwnDescriptionAndPoints(purposes);
  fireEvent.click(await screen.findByRole("button", {name:"填入 3 条卖点"}));
  fireEvent.change(quantity(), {target:{value:"5"}});
  purposes.splice(0,1,"product.content.description");
  await refocusCountConversation();
  await waitFor(() => expect(screen.queryByLabelText(/卖点条数/)).toBeNull());
  purposes.splice(0,1,"product.content.combined");
  await refocusCountConversation();
  await screen.findByLabelText(/卖点条数/);
  expect(quantity()).toHaveValue("");
  expect(screen.getByRole("button", {name:"发送消息"})).toBeDisabled();
  fireEvent.change(quantity(), {target:{value:"4"}});
  expect(await send()).toMatchObject({requestedSellingPointsCount:4});
});

it("does not restore a manually edited count after the selected fields change and are restored", async () => {
  const {quantity} = await chooseOwnDescriptionAndPoints();
  fireEvent.click(await screen.findByRole("button", {name:"填入 3 条卖点"}));
  fireEvent.change(quantity(), {target:{value:"5"}});
  await openProductResources();
  const title = screen.getByRole("checkbox", {name:"标题"});
  fireEvent.click(title);
  fireEvent.click(title);
  closeProductResources();
  expect(quantity()).toHaveValue("");
  expect(screen.getByRole("button", {name:"发送消息"})).toBeDisabled();
});

it("does not carry a manually set count into the next successful message", async () => {
  const {quantity,type,send} = await chooseOwnDescriptionAndPoints();
  fireEvent.change(quantity(), {target:{value:"5"}});
  expect(await send()).toMatchObject({requestedSellingPointsCount:5});
  await waitFor(() => expect(screen.getByLabelText("需求")).toHaveValue(""));
  expect(quantity()).toHaveValue("");
  await waitFor(() => expect(quantity()).toBeEnabled());
  type("英文描述和 2 条卖点");
  fireEvent.click(await screen.findByRole("button", {name:"填入 2 条卖点"}));
  fireEvent.click(screen.getByRole("button", {name:"发送消息"}));
  await waitFor(() => {
    const calls = fixture.request.mock.calls.filter(([request])=>request.route === "message");
    expect(calls).toHaveLength(2);
    expect(calls[1][0].body).toMatchObject({requestedSellingPointsCount:2});
  });
});

it("does not move a manually entered count to a newly selected product version", async () => {
  const mode = {version:"3"};
  const {quantity,send} = await chooseOwnDescriptionAndPoints(["product.content.combined"],mode);
  fireEvent.change(quantity(), {target:{value:"5"}});
  mode.version = "4";
  await openProductResources();
  fireEvent.click(screen.getByRole("button", {name:"选择我的商品"}));
  await screen.findByText(/版本 4/);
  closeProductResources();
  expect(quantity()).toHaveValue("");
  fireEvent.change(quantity(), {target:{value:"2"}});
  expect(await send()).toMatchObject({requestedSellingPointsCount:2,taskSelection:{subject:{catalogVersion:"4"}}});
});

it("retries the already submitted combined request with the original count and key", async () => {
  const purposes = ["product.content.combined"];
  const mode: {result:"UNKNOWN"|"COMPLETE"} = {result:"UNKNOWN"};
  const {quantity,send} = await chooseOwnDescriptionAndPoints(purposes,mode);
  fireEvent.change(quantity(), {target:{value:"5"}});
  expect(await send()).toMatchObject({requestedSellingPointsCount:5});
  await screen.findByText(/原请求的结果尚未确认/);
  purposes.splice(0,1,"product.content.description");
  await refocusCountConversation();
  const lookup = screen.getByRole("button", {name:"重试同一消息"});
  await waitFor(() => expect(lookup).toBeEnabled());
  mode.result = "COMPLETE";
  fireEvent.click(lookup);
  await waitFor(() => {
    const sent = fixture.request.mock.calls.filter(([request])=>request.route === "message");
    expect(sent).toHaveLength(2);
    expect(sent[1][0]).toMatchObject({key:sent[0][0].key,body:sent[0][0].body});
  });
});

it("can explicitly discard an expired count instead of silently losing it", async () => {
  const purposes = ["product.content.combined"];
  const {quantity,send} = await chooseOwnDescriptionAndPoints(purposes);
  fireEvent.change(quantity(), {target:{value:"5"}});
  purposes.splice(0,1,"product.content.description");
  await refocusCountConversation();
  fireEvent.click(await screen.findByRole("button", {name:"不指定条数"}));
  expect(await send()).not.toHaveProperty("requestedSellingPointsCount");
});


it.each(["COMPLETE","FAILED"] as const)("does not carry a refreshed original count to a new request after %s", async terminal => {
  const mode: {result:"UNKNOWN"|"COMPLETE"|"FAILED"} = {result:"UNKNOWN"};
  const {quantity,send,view,type} = await chooseOwnDescriptionAndPoints(["product.content.combined"],mode);
  fireEvent.change(quantity(), {target:{value:"5"}});
  expect(await send()).toMatchObject({requestedSellingPointsCount:5});
  await screen.findByText(/原请求的结果尚未确认/);
  view.unmount();
  render(tree());
  const lookup = await screen.findByRole("button", {name:"重试同一消息"});
  await waitFor(() => expect(lookup).toBeEnabled());
  const sent = () => fixture.request.mock.calls.filter(([request])=>request.route === "message");
  expect(sent()).toHaveLength(1);
  mode.result = terminal;
  fireEvent.click(lookup);
  if (terminal === "FAILED") {
    await screen.findByText(/本次未能生成草稿/);
    expect(screen.getByLabelText("需求")).toHaveValue(exactDescriptionAndPoints);
    expect(quantity()).toHaveValue("");
    expect(screen.getByRole("button", {name:"发送消息"})).toBeDisabled();
    fireEvent.click(screen.getByRole("button",{name:"不指定条数"}));
  } else {
    await waitFor(() => expect(screen.getByLabelText("需求")).toHaveValue(""));
    expect(quantity()).toHaveValue("");
  }
  expect(sent()).toHaveLength(2);
  expect(sent()[1][0]).toMatchObject({key:sent()[0][0].key,body:sent()[0][0].body});
  await openProductResources();
  fireEvent.change(screen.getByLabelText("目标语言"),{target:{value:"de-DE"}});
  closeProductResources();
  expect(quantity()).toHaveValue("");
  type("用德语补充描述和卖点");
  const next = screen.getByRole("button",{name:"发送消息"});
  await waitFor(() => expect(next).toBeEnabled());
  fireEvent.click(next);
  await waitFor(() => expect(sent()).toHaveLength(3));
  expect(sent()[2][0].key).not.toBe(sent()[0][0].key);
  expect(sent()[2][0].body).toMatchObject({taskSelection:{parameters:{targetLanguage:"de-DE"}}});
  expect(sent()[2][0].body).not.toHaveProperty("requestedSellingPointsCount");
});


it.each(["send","clear"] as const)("does not restore a count from a different language after entering the combination: %s", async action => {
  const {quantity,send} = await chooseOwnDescriptionAndPoints();
  const setLanguage = async (value: string) => {
    await openProductResources();
    fireEvent.change(screen.getByLabelText("目标语言"),{target:{value}});
    closeProductResources();
  };
  await setLanguage("de-DE");
  fireEvent.change(quantity(),{target:{value:"9"}});
  await setLanguage("en-US");
  expect(quantity()).toHaveValue("");
  await waitFor(() => expect(quantity()).toBeEnabled());
  fireEvent.change(quantity(),{target:{value:"3"}});
  if (action === "send") {
    expect(await send()).toMatchObject({requestedSellingPointsCount:3});
    await waitFor(() => expect(screen.getByLabelText("需求")).toHaveValue(""));
  } else {
    fireEvent.change(quantity(),{target:{value:""}});
  }
  await setLanguage("de-DE");
  expect(quantity()).toHaveValue("");
});

it.each(["full","stale","revoked","points","no count","original message","pending review","scope switch","unknown","no models","points source","hold before send","unknown before send","unknown review","missing flag","not allowed","gap retry"])("checks current product gaps without implicitly sending or binding (%s)",async scenario=>{
  fixture.context.aiWorkbenchExecutionKind="product.content.localize";
  fixture.context.permissions.push("workbench.collection.read","workbench.supply.read","workbench.supply.manage");
  const subject={kind:"own_product",id:operationId,catalogVersion:"8",publicationId:"pub-8"};
  const full=scenario==="full"||scenario==="no models";
  if(scenario==="no models"){fixture.context.aiWorkbenchPlanningReadiness="UNAVAILABLE";fixture.context.aiWorkbenchExecutionReadiness="UNAVAILABLE";}
  const facts={titlePresent:true,descriptionPresent:full,sellingPointCount:full?2:0};
  const source="33333333-3333-4333-8333-333333333333",replyProduct="44444444-4444-4444-8444-444444444444";
  let writes=0,terminal=false,changed=false,release: (()=>void)|undefined,signal:AbortSignal|undefined;
  const pendingProposal={id:operationId,digest:"a".repeat(64),sourceSequence:1,goalSummary:"补齐描述",
    humanReviewRequired:true,detailsAvailable:true,titleProfileReady:false,executionAuthorized:false,
    taskSelection:{subject,capability:"product.content.localize",parameters:{description:true,targetLanguage:"en-US"}}};
  fixture.request.mockImplementation(async({route,path,signal:readSignal})=>{
    if(route==="subject-read"){
      if(scenario==="scope switch"&&changed){signal=readSignal;await new Promise<void>(resolve=>{release=resolve;});}
      if(scenario==="unknown")return {subject,productKey:"sku"};
      if(scenario==="revoked"&&changed)throw new AIWorkbenchError("FORBIDDEN");
      const inspecting=path==="chat/subjects/own_product/"+operationId+"?conversationId="+conversationId;
      return {subject:changed&&scenario==="stale"?{...subject,catalogVersion:"9",publicationId:"pub-9"}:subject,productKey:"sku",contentFacts:facts,
        ...(inspecting&&scenario!=="missing flag"&&{gapWorkState:scenario==="pending review"&&!terminal||scenario==="hold before send"&&changed?"outstanding":
          scenario==="unknown review"||scenario==="unknown before send"&&changed||scenario==="gap retry"&&writes>0?"unverified":"clear"})};
    }
    if(route==="message-listing-read")return {bound:false};
    if(route==="conversation-read")return {conversation:{...conversation,NextSequence:2,businessScope:{version:"workbench-scope-v1",kind:"general"}},before:"",
      messages:[{ID:source,ConversationID:conversationId,Sequence:1,Author:"USER",Content:"准备这个商品",CreatedAt:conversation.CreatedAt,listingManualAllowed:scenario!=="not allowed"}],
      proposals:scenario==="pending review"?[{...pendingProposal,taskSelection:{...pendingProposal.taskSelection,subject:{...subject,id:replyProduct}}}]:scenario==="points source"?[{...pendingProposal,
        taskSelection:{...pendingProposal.taskSelection,subject:{...subject,catalogVersion:"7",publicationId:"pub-7"},parameters:{sellingPoints:true,targetLanguage:"en-US"}}}]:[],messageListingAvailable:true,nativeSellingPointsAvailable:scenario!=="no models",nativeDescriptionAvailable:scenario!=="no models"};
    if(route==="message"){writes++;if(scenario==="gap retry"&&writes===1)throw new AIWorkbenchError("OUTCOME_UNKNOWN");return {state:"COMPLETE",sourceSequence:3,userMessageId:source};}
    throw new Error(route+" "+path);
  });
  const mounted=render(tree());if(scenario!=="no models")await openProductResources();
  fireEvent.click(await screen.findByRole("button",{name:"选择我的商品"}));await screen.findByText(/版本 8/);if(scenario!=="no models")closeProductResources();
  fireEvent.click(await screen.findByRole("button",{name:"检查并补齐商品资料"}));
  const panel=within(await screen.findByRole("region",{name:"商品资料缺项"}));
  if(scenario==="unknown"){
    await panel.findByText("无法读取最新资料或原审核状态，不能继续。");
    expect(panel.queryByRole("button",{name:/补英文/})).toBeNull();
    expect(fixture.request.mock.calls.filter(([r])=>r.method!=="GET")).toHaveLength(0);
    return;
  }
  await panel.findByText("标题：保留已有内容");
  expect(panel.queryByRole("button",{name:"补英文标题"})).toBeNull();
  if(full){
    expect(panel.getByText("资料已齐，无需生成。")).toBeVisible();
    expect(panel.queryByRole("button",{name:/补英文/})).toBeNull();
  }else if(scenario==="unknown review"||scenario==="missing flag"){
    expect(panel.getByRole("button",{name:"补英文卖点"})).toBeDisabled();
    expect(panel.getByRole("button",{name:"核对 Shopify 草稿"})).toBeDisabled();
    expect(panel.getByText(/暂时无法核实原方案或审核状态/)).toBeVisible();
  }else if(scenario==="not allowed"){
    fireEvent.click(panel.getByRole("button",{name:"核对 Shopify 草稿"}));
    expect(panel.getByText(/没有可选的普通消息/)).toBeVisible();expect(screen.queryByRole("button",{name:"消息操作"})).toBeNull();
  }else if(scenario==="pending review"){
    expect(panel.getByRole("button",{name:"补英文卖点"})).toBeDisabled();
    expect(panel.getByRole("button",{name:"核对 Shopify 草稿"})).toBeDisabled();
    expect(panel.getByText(/先从原消息完成审核/)).toBeVisible();
    terminal=true;fireEvent.click(panel.getByRole("button",{name:"重新检查"}));
    await waitFor(()=>expect(panel.getByRole("button",{name:"补英文卖点"})).toBeEnabled());
  }else if(scenario==="original message"||scenario==="points source"){
    fireEvent.click(panel.getByRole("button",{name:"核对 Shopify 草稿"}));
    const open=panel.getByRole("button",{name:"从所选消息进入核对"});
    expect(open).toBeDisabled();fireEvent.change(panel.getByLabelText("记录所属消息"),{target:{value:source}});
    expect(open).toBeEnabled();fireEvent.click(open);
    await waitFor(()=>expect(fixture.request.mock.calls.some(([r])=>r.method==="GET"&&r.path.endsWith("/listing/messages/"+source))).toBe(true));
  }else{
    fireEvent.click(panel.getByRole("button",{name:"补英文卖点"}));
    const count=screen.getByRole("textbox",{name:"卖点条数（必填）"});
    const send=screen.getByRole("button",{name:"发送消息"});
    expect(send).toBeDisabled();
    if(scenario!=="no count"){
      fireEvent.change(count,{target:{value:"2"}});await waitFor(()=>expect(send).toBeEnabled());changed=true;fireEvent.click(send);
      if(scenario==="gap retry"){
        await screen.findByRole("button",{name:"重试同一消息"});
        mounted.unmount();render(tree());
        const retry=await screen.findByRole("button",{name:"重试同一消息"});
        await waitFor(()=>expect(retry).toBeEnabled());
        const reads=fixture.request.mock.calls.filter(([r])=>r.route==="subject-read").length;
        fireEvent.click(retry);await waitFor(()=>expect(writes).toEqual(2));
        const sent=fixture.request.mock.calls.map(([r])=>r).filter(r=>r.route==="message");
        expect(sent[1].key).toBe(sent[0].key);expect(sent[1].body).toEqual(sent[0].body);
        expect(sent[1].body).toMatchObject({completeMissing:true,requestedSellingPointsCount:2});
        expect(fixture.request.mock.calls.filter(([r])=>r.route==="subject-read")).toHaveLength(reads);
        return;
      }
      if(scenario==="points"){
        await waitFor(()=>expect(fixture.request.mock.calls.filter(([r])=>r.route==="message")).toHaveLength(1));
        expect(fixture.request.mock.calls.find(([r])=>r.route==="message")?.[0].body).toMatchObject({completeMissing:true,requestedSellingPointsCount:2,taskSelection:{subject,parameters:{sellingPoints:true,targetLanguage:"en-US"}}});
        return;
      }
      if(scenario==="scope switch"){
        await waitFor(()=>expect(release).toBeDefined());
        fixture.context.effectiveMemberId="other-member";mounted.rerender(tree());
        expect(signal?.aborted).toBe(true);await act(async()=>release?.());
      }else await screen.findByText(/本次未发送/);
    }
  }
  expect(fixture.request.mock.calls.filter(([r])=>r.method!=="GET")).toHaveLength(0);
});


it.each([true,false])("prepares cold configured follow-up only on send; available=%s",async(available)=>{
 fixture.context.aiWorkbenchGeneralComposeAvailable=true;
 fixture.context.aiWorkbenchExecutionKind=undefined;
 const general={...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}};
 const cold={conversation:general,messages:[],proposals:[],before:"",plainReplyAvailable:false,commerceGoalUnavailable:true,commerceGoalNeedsModelRefresh:true};
 const offer={revision:"a".repeat(64),routeRevision:"b".repeat(64),model:"Configured model",billingMode:"usage_only",maxMicropoints:"0",maxModelCalls:4,textOnly:true};
 let prepared=false;
 fixture.request.mockImplementation(async({route,path})=>{
   if(route==="conversation-read"){
     if(path.includes("prepare=send")){prepared=true;return available?{...cold,commerceGoalUnavailable:undefined,commerceGoalNeedsModelRefresh:undefined,commerceGoalOffer:offer}:cold;}
     return cold;
   }
   if(route==="message")return {state:"COMPLETE",plainReply:"chat-plain-reply-v2",sourceSequence:1,userMessageId:operationId,assistantMessageId:conversationId};
   throw Error("unexpected");
 });
 render(tree());
 const notice=await screen.findByText(/发送时会自动核对当前模型的官方资料/);
 expect(notice).toBeVisible();
 expect(notice).toHaveTextContent(/企业自有模型.*最近六轮/);
 expect(notice).toHaveTextContent(/平台模型不会引用之前的问答/);
 expect(prepared).toBe(false);
 const input=screen.getByLabelText("需求");
 fireEvent.change(input,{target:{value:"下一步做什么"}});
 const send=screen.getByRole("button",{name:"发送消息"});
 await waitFor(()=>expect(send).toBeEnabled());
 expect(prepared).toBe(false);
 fireEvent.click(send);
 if(available){
   await waitFor(()=>expect(input).toHaveValue(""));
   expect(fixture.request.mock.calls.filter(([r])=>r.method==="POST").map(([r])=>r.body)).toEqual([{content:"下一步做什么",plainReply:"chat-plain-reply-v2",commerceGoalRouteRevision:offer.routeRevision}]);
 }else{
   expect(await screen.findByText(/原文已保留，尚未发送/)).toBeVisible();
   expect(input).toHaveValue("下一步做什么");
   expect(fixture.request.mock.calls.filter(([r])=>r.method==="POST")).toHaveLength(0);
 }
 expect(fixture.request.mock.calls.filter(([r])=>r.path?.includes("prepare=send"))).toHaveLength(1);
});

it("never silently switches a configured send to a different prepared route",async()=>{
 fixture.context.aiWorkbenchGeneralComposeAvailable=true;
 fixture.context.aiWorkbenchExecutionKind=undefined;
 const general={...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}};
 const offer={revision:"a".repeat(64),routeRevision:"b".repeat(64),model:"Configured model",billingMode:"usage_only",maxMicropoints:"0",maxModelCalls:4,textOnly:true};
 fixture.request.mockImplementation(async({route,path})=>{
   if(route==="conversation-read")return {conversation:general,messages:[],proposals:[],before:"",plainReplyAvailable:false,commerceGoalOffer:path.includes("prepare=send")?{...offer,routeRevision:"c".repeat(64)}:offer};
   throw Error("unexpected");
 });
 render(tree());
 const input=await screen.findByLabelText("需求");
 fireEvent.change(input,{target:{value:"保留这条需求"}});
 const send=screen.getByRole("button",{name:"发送消息"});
 await waitFor(()=>expect(send).toBeEnabled());
 fireEvent.click(send);
 expect(await screen.findByText(/原文已保留，尚未发送/)).toBeVisible();
 expect(input).toHaveValue("保留这条需求");
 expect(fixture.request.mock.calls.filter(([r])=>r.method==="POST")).toHaveLength(0);
 expect(fixture.request.mock.calls.filter(([r])=>r.path?.includes("prepare=send"))).toHaveLength(1);
});

it("shows anonymous model-document refresh for a configured cold commerce route, without requesting another paid generation",async()=>{
 fixture.context.aiWorkbenchExecutionKind="product.content.localize";
 const general={...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}};
 fixture.request.mockImplementation(async({route})=>{
   if(route==="conversation-read")return {conversation:general,messages:[],proposals:[],before:"",plainReplyAvailable:false,commerceGoalUnavailable:true,commerceGoalNeedsModelRefresh:true};
   throw Error("unexpected");
 });
 render(tree());
 expect(await screen.findByText(/暂时无法核对已配置模型的官方资料/)).toHaveTextContent("资料相同无需再次执行生成测试");
 expect(screen.queryByRole("button",{name:"同意并开始本次任务"})).toBeNull();
 expect(fixture.request.mock.calls.filter(([r])=>r.method==="POST")).toHaveLength(0);
});

it("distinguishes a disclosed input count from zero model generation and from an unresolved attempt",()=>{
 const usage={billingMode:"usage_only" as const,maxMicropoints:"0",settledMicropoints:"0",modelCalls:0};
 const view=render(<GoalUsage usage={{...usage,state:"not_sent",inputCountState:"sent"}}/>);
 expect(screen.getByLabelText("本次经营任务用量")).toHaveTextContent("已发送输入计数请求，未进行对应模型生成");
 expect(screen.getByLabelText("本次经营任务用量")).not.toHaveTextContent("未调用模型");
 view.rerender(<GoalUsage usage={{...usage,state:"unknown",inputCountState:"unknown"}}/>);
 expect(screen.getByLabelText("本次经营任务用量")).toHaveTextContent("输入计数或生成状态待核对");
 view.rerender(<GoalUsage usage={{...usage,state:"not_sent"}}/>);
 expect(screen.getByLabelText("本次经营任务用量")).toHaveTextContent("未调用模型");
});

it.each(["ready","unavailable","selection-removed"] as const)("full selected Chat first send uses only the configured route: %s",async state=>{
  fixture.context.aiWorkbenchGeneralComposeAvailable=true;
  fixture.context.aiWorkbenchCommerceRouteState="SELECTED";
  fixture.context.aiWorkbenchExecutionKind="product.content.localize";
  fixture.context.aiWorkbenchStoreChoiceSelected=true;
  fixture.context.aiWorkbenchChatTurnsReady=true;
  fixture.context.aiWorkbenchChatIntentReadiness="AVAILABLE";
  const general={...conversation,businessScope:scopeOptions.options[0].scope};
  const offer={revision:"a".repeat(64),routeRevision:"b".repeat(64),model:"Configured model",billingMode:"usage_only",maxMicropoints:"0",maxModelCalls:4,textOnly:true};
  fixture.request.mockImplementation(async({route,path})=>{
    if(route==="scope-options")return scopeOptions;
    if(route==="conversation-create")return {conversation:general};
    if(route==="conversation-read"){
      expect(path).toContain("prepare=send");
      return {conversation:general,messages:[],proposals:[],before:"",plainReplyAvailable:state==="selection-removed",
        ...(state==="ready"?{commerceGoalOffer:offer}:state==="unavailable"?{commerceGoalUnavailable:true}:{} )};
    }
    if(route==="message")return {state:"COMPLETE",plainReply:"chat-plain-reply-v2",sourceSequence:1,userMessageId:operationId,assistantMessageId:conversationId};
    throw Error("unexpected route "+route);
  });
  render(<QueryClientProvider client={client}><ChatPage mode="new"/></QueryClientProvider>);
  const input=await screen.findByLabelText("需求");
  fireEvent.change(input,{target:{value:"请帮我选品"}});
  const start=screen.getByRole("button",{name:"开始对话"});
  await waitFor(()=>expect(start).toBeEnabled());
  expect(screen.queryByText("作为经营任务")).toBeNull();
  expect(fixture.request.mock.calls.filter(([r])=>r.method==="POST")).toHaveLength(0);
  fireEvent.click(start);
  await waitFor(()=>expect(fixture.push).toHaveBeenCalledTimes(1));
  const writes=fixture.request.mock.calls.map(([r])=>r).filter(r=>r.method==="POST");
  expect(writes.map(r=>r.route)).toEqual(state==="ready"?["conversation-create","message"]:["conversation-create"]);
  if(state==="ready")expect(writes[1].body).toEqual({content:"请帮我选品",plainReply:"chat-plain-reply-v2",commerceGoalRouteRevision:offer.routeRevision});
  else expect(Object.values(sessionStorage).some(raw=>typeof raw==="string"&&raw.includes("请帮我选品")&&raw.includes("plainNotSent"))).toBe(true);
});

it("retained unselected full Chat keeps the original Choice path",async()=>{
  fixture.context.aiWorkbenchGeneralComposeAvailable=true;
  fixture.context.aiWorkbenchCommerceRouteState="UNSELECTED";
  fixture.context.aiWorkbenchExecutionKind="product.content.localize";
  fixture.context.aiWorkbenchStoreChoiceSelected=true;
  fixture.context.aiWorkbenchChatTurnsReady=true;
  fixture.context.aiWorkbenchChatIntentReadiness="AVAILABLE";
  const general={...conversation,businessScope:scopeOptions.options[0].scope};
  fixture.request.mockImplementation(async({route})=>{
    if(route==="scope-options")return scopeOptions;
    if(route==="conversation-create")return {conversation:general};
    if(route==="store-route")return {state:"COMPLETE"};
    throw Error("unexpected route "+route);
  });
  render(<QueryClientProvider client={client}><ChatPage mode="new"/></QueryClientProvider>);
  const input=await screen.findByLabelText("需求");
  fireEvent.change(input,{target:{value:"我有几个店铺"}});
  const start=screen.getByRole("button",{name:"开始对话"});
  await waitFor(()=>expect(start).toBeEnabled());
  fireEvent.click(start);
  await waitFor(()=>expect(fixture.push).toHaveBeenCalledTimes(1));
  expect(fixture.request.mock.calls.map(([r])=>r).filter(r=>r.method==="POST").map(r=>r.route)).toEqual(["conversation-create","store-route"]);
});

it.each([true,false])("retained full cold follow-up prepares only on an explicit send: %s",async available=>{
 fixture.context.aiWorkbenchGeneralComposeAvailable=true;
 fixture.context.aiWorkbenchCommerceRouteState="SELECTED";
 fixture.context.aiWorkbenchExecutionKind="product.content.localize";
 fixture.context.aiWorkbenchStoreChoiceSelected=true;
 fixture.context.aiWorkbenchChatTurnsReady=true;
 fixture.context.aiWorkbenchChatIntentReadiness="AVAILABLE";
 const general={...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}};
 const cold={conversation:general,messages:[],proposals:[],before:"",plainReplyAvailable:false,commerceGoalUnavailable:true,commerceGoalNeedsModelRefresh:true};
 const offer={revision:"a".repeat(64),routeRevision:"b".repeat(64),model:"Configured model",billingMode:"usage_only",maxMicropoints:"0",maxModelCalls:4,textOnly:true};
 fixture.request.mockImplementation(async({route,path})=>{
   if(route==="conversation-read")return path.includes("prepare=send")&&available?{...cold,commerceGoalUnavailable:undefined,commerceGoalNeedsModelRefresh:undefined,commerceGoalOffer:offer}:cold;
   if(route==="message")return {state:"COMPLETE",plainReply:"chat-plain-reply-v2",sourceSequence:1,userMessageId:operationId,assistantMessageId:conversationId};
   throw Error("unexpected route "+route);
 });
 render(tree());
 const input=await screen.findByLabelText("需求");
 fireEvent.change(input,{target:{value:"下一步做什么"}});
 const send=screen.getByRole("button",{name:"发送消息"});
 await waitFor(()=>expect(send).toBeEnabled());
 expect(fixture.request.mock.calls.filter(([r])=>r.path?.includes("prepare=send"))).toHaveLength(0);
 fireEvent.click(send);
 if(available){
   await waitFor(()=>expect(input).toHaveValue(""));
   expect(fixture.request.mock.calls.filter(([r])=>r.method==="POST").map(([r])=>r.body)).toEqual([{content:"下一步做什么",plainReply:"chat-plain-reply-v2",commerceGoalRouteRevision:offer.routeRevision}]);
 }else{
   expect(await screen.findByText(/原文已保留，尚未发送/)).toBeVisible();
   expect(input).toHaveValue("下一步做什么");
   expect(fixture.request.mock.calls.filter(([r])=>r.method==="POST")).toHaveLength(0);
 }
 expect(fixture.request.mock.calls.filter(([r])=>r.path?.includes("prepare=send"))).toHaveLength(1);
});


it("renders the complete settled long ordinary reply as safe Markdown and hides it on an unavailable reread", async()=>{
  const text="## Long reply heading\n\n"+"More ordinary reply text. ".repeat(800)+"\n\n**End of long reply** [unsafe](https://example.invalid) ![remote](https://example.invalid/a.png)";
  const ref={ID:operationId,ConversationID:conversationId,Sequence:2,Author:"ASSISTANT",Content:"\u6b64\u56de\u590d\u5df2\u4fdd\u5b58\u3002",kind:"COMMERCE_GOAL_REF",CreatedAt:conversation.CreatedAt};
  let authorized=true;
  fixture.request.mockImplementation(async ({route})=>{
    if(route!=="conversation-read")throw Error("unexpected route "+route);
    return {conversation:{...conversation,businessScope:{version:"workbench-scope-v1",kind:"general"}},messages:[authorized?{...ref,ordinaryReply:true,commerceGoal:{text,markdown:true}}:ref],proposals:[],before:""};
  });
  render(tree());
  const heading=await screen.findByRole("heading",{name:"Long reply heading"});expect(heading).toBeVisible();
  const row=heading.closest("[data-chat-message-id]")!;
  expect(within(row as HTMLElement).getByText("End of long reply").tagName).toBe("STRONG");
  expect(within(row as HTMLElement).queryByRole("link")).toBeNull();expect(within(row as HTMLElement).queryByRole("img")).toBeNull();
  authorized=false;act(()=>{window.dispatchEvent(new Event("blur"));window.dispatchEvent(new Event("focus"))});
  expect(await screen.findByText("\u5f53\u524d\u65e0\u6cd5\u67e5\u770b\u6b64\u56de\u590d\u5185\u5bb9\u3002")).toBeVisible();
  expect(screen.queryByText("End of long reply")).toBeNull();expect(fixture.request.mock.calls.some(([req])=>req.method==="POST")).toBe(false);
});
