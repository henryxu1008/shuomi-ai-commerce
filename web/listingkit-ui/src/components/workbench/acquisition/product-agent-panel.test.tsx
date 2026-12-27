import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import {useEffect} from "react";
import { ProductAgentPanel } from "./product-agent-panel";
import { ProductAgentError } from "@/lib/api/product-agent";
const fixture = vi.hoisted(() => ({ request: vi.fn(), preview:vi.fn(), knowledge:vi.fn(), params: new URLSearchParams(), context: { user: { id: "actor" }, effectiveOrganization: { id: "org" }, roles:["listingkit_operator"], permissions: ["product_sourcing.write","local_agent.write","listingkit.image_agent.read","listingkit.image_agent.write","workbench.agent.read","workbench.agent.use","workbench.chat.read","workbench.chat.use","workbench.task.read","workbench.knowledge.read","workbench.store.read","workbench.store.create","workbench.store.update","workbench.store.lifecycle","workbench.source_account.read","workbench.source_account.manage","workbench.organization_member.read","workbench.commercial.read"], isLoading: false, isSwitching: false, error: null, blockingError: null, selectionRequired: false, registerOrganizationSwitchGuard: vi.fn(() => () => { }) } }));
vi.mock("@/lib/api/knowledge",async original=>({...await original<typeof import("@/lib/api/knowledge")>(),knowledgeRequest:fixture.knowledge}));
vi.mock("@/lib/api/product-agent", async (importOriginal) => ({ ...await importOriginal<typeof import("@/lib/api/product-agent")>(), requestProductAgent: fixture.request,previewProductAgent:fixture.preview }));
vi.mock("next/navigation", () => ({ useSearchParams: () => fixture.params }));
vi.mock("../agents/agent-configuration-hooks",()=>({useConfigurationRead:(_scope:unknown,path:string)=>({data:{subject:{kind:"registered_agent",id:path.split("/").at(-1)},definition:{id:path.split("/").at(-1),version:"v1.0.0"},mode:"default",revision:"0",policyVersion:"agent-execution-policy-v1",canConfigure:false,updatedAt:"2026-10-12T00:00:00Z",updatedBy:""}})}));
vi.mock("@/components/providers/workbench-context-provider", () => ({ useWorkbenchContext: () => fixture.context }));
vi.mock("./title-agent-templates",()=>({TitleAgentTemplates:({onReady}:{onReady:(v:boolean)=>void})=>{useEffect(()=>onReady(true),[onReady]);return null}}));
beforeEach(()=>{
  localStorage.clear();
  fixture.preview.mockReset().mockResolvedValue({modelId:"text-B",billingMode:"usage_only",digest:"b".repeat(64)});
  Object.defineProperty(navigator,"locks",{configurable:true,value:{
    request: async (_name:string,_options:unknown,callback:(lock:object)=>unknown)=>callback({}),
  }});
});
afterEach(()=>{localStorage.clear();Reflect.deleteProperty(navigator,"locks")});
beforeEach(() => { fixture.context.roles=["listingkit_operator"];fixture.request.mockReset();fixture.knowledge.mockReset(); fixture.params = new URLSearchParams(); window.history.replaceState(null, "", "/"); Object.defineProperty(HTMLDialogElement.prototype,"showModal",{configurable:true,value:function(this:HTMLDialogElement){this.open=true}});Object.defineProperty(HTMLDialogElement.prototype,"close",{configurable:true,value:function(this:HTMLDialogElement){this.open=false}}); });
afterEach(cleanup);
const op = "11111111-1111-4111-8111-111111111111";
const props = { enabled: true, operationId: op, productKey: "product", catalogVersion: "1" };

async function confirmGeneration(){
  const confirm=screen.getByRole("button",{name:"确认生成"});
  await waitFor(()=>expect(confirm).toBeEnabled());
  fireEvent.click(confirm);
}
it("holds the command until the execution model is readable and never reuses a cancelled preview",async()=>{
  let resolve!: (model:unknown)=>void;
  fixture.preview.mockImplementationOnce(()=>new Promise(r=>{resolve=r})).mockRejectedValueOnce(new ProductAgentError("PRODUCT_AGENT_UNAVAILABLE"));
  render(<ProductAgentPanel {...props}/>);
  fireEvent.change(screen.getByLabelText("素材查询平台"),{target:{value:"shein"}});
  fireEvent.click(screen.getByText("生成标题建议"));
  expect(screen.getByText("确认生成")).toBeDisabled();
  fireEvent.click(screen.getByText("取消"));
  fireEvent.click(screen.getByText("生成标题建议"));
  resolve({modelId:"stale",billingMode:"platform_points",digest:"a".repeat(64)});
  expect(await screen.findByRole("alert")).toHaveTextContent(/无法读取.*模型/);
  expect(screen.queryByText(/stale/)).toBeNull();
  expect(screen.getByText("确认生成")).toBeDisabled();
  expect(fixture.request).not.toHaveBeenCalled();
  fireEvent.click(screen.getByText("重新读取模型"));
  expect(await screen.findByText(/text-B/)).toBeInTheDocument();
  expect(screen.getByText("素材查询平台 · SHEIN")).toBeVisible();
  expect(screen.getByText("确认生成")).toBeEnabled();
  expect(fixture.request).not.toHaveBeenCalled();
});
it("drops the displayed profile immediately when the member loses start access",async()=>{
  const permissions=fixture.context.permissions;
  try {
    const view=render(<ProductAgentPanel {...props}/>);
    fireEvent.change(screen.getByLabelText("素材查询平台"),{target:{value:"shein"}});
    fireEvent.click(screen.getByText("生成标题建议"));
    await screen.findByText(/text-B/);
    fixture.context.permissions=permissions.filter(permission=>permission!=="workbench.agent.use");
    view.rerender(<ProductAgentPanel {...props}/>);
    expect(screen.queryByText(/text-B/)).toBeNull();
    expect(screen.queryByText("确认生成")).toBeNull();
    expect(fixture.request).not.toHaveBeenCalled();
  } finally { fixture.context.permissions=permissions }
});
it("ignores a denial from a cancelled preview after a new confirmation opens", async () => {
  const first=Promise.withResolvers<never>();
  fixture.preview.mockReturnValueOnce(first.promise);
  const onAccessLost=vi.fn();
  render(<ProductAgentPanel {...props} ownSource={{catalogVersion:"1",publicationId:"original"}} onAccessLost={onAccessLost}/>);
  fireEvent.click(screen.getByText("生成内容建议"));
  fireEvent.click(screen.getByText("取消"));
  fireEvent.click(screen.getByText("生成内容建议"));
  await screen.findByText(/text-B/);
  expect(screen.getByText("素材查询平台 · 标准商品（不指定平台）")).toBeVisible();
  await act(async()=>first.reject(new ProductAgentError("IDENTITY_CONTEXT_CHANGED",409)));
  expect(onAccessLost).not.toHaveBeenCalled();
  expect(screen.getByText("确认生成")).toBeEnabled();
  expect(fixture.preview).toHaveBeenCalledTimes(2);
  expect(fixture.request).not.toHaveBeenCalled();
});

async function lostStart(own=false){
  fixture.request.mockRejectedValue(new ProductAgentError("OUTCOME_UNKNOWN"));
  const source=own?{ownSource:{catalogVersion:"1",publicationId:"original"}}:{};
  const view=render(<ProductAgentPanel {...props} {...source}/>);
  if(!own)fireEvent.change(screen.getByLabelText("素材查询平台"),{target:{value:"shein"}});
  fireEvent.click(screen.getByText(own?"生成内容建议":"生成标题建议"));
  await confirmGeneration();
  await screen.findByRole("alert");
  const first=fixture.request.mock.calls[0];
  expect(first[0]).toBe("start");
  expect(first[5].start.expectedModelDigest).toBe("b".repeat(64));
  expect(window.location.search).not.toContain("b".repeat(64));
  expect(first[5].own).toBe(own);
  view.unmount();
  window.history.replaceState(null,"","/");
  return first;
}

it.each(["SKILL_FORBIDDEN","KNOWLEDGE_FORBIDDEN"])("keeps the specific pre-start rejection for %s",async code=>{
  fixture.request.mockRejectedValueOnce(new ProductAgentError(code,403));
  const onAccessLost=vi.fn();
  render(<ProductAgentPanel {...props} ownSource={{catalogVersion:"1",publicationId:"original"}} onAccessLost={onAccessLost}/>);
  fireEvent.click(screen.getByText("生成内容建议"));
  await confirmGeneration();
  await screen.findByRole("alert");
  expect(onAccessLost).not.toHaveBeenCalled();
  expect(screen.getByText(code==="SKILL_FORBIDDEN"?"重新确认配置":"生成内容建议")).toBeEnabled();
  expect(fixture.request).toHaveBeenCalledOnce();
});

it.each([true,false])("ordinary reopen after a lost start is read-only until exact missing receipt, own=%s",async own=>{
  const first=await lostStart(own);
  render(<ProductAgentPanel {...props} ownSource={own?{catalogVersion:"1",publicationId:"original"}:undefined}/>);
  expect(screen.getByText(new RegExp(first[2]))).toBeInTheDocument();
  expect(screen.queryByRole("button",{name:/生成(标题|内容)建议/})).toBeNull();
  for(const code of ["DEPENDENCY_UNAVAILABLE","NOT_FOUND","AGENT_CONFLICT","AGENT_RUN_NOT_FOUND","FORBIDDEN","AGENT_RUN_NOT_FOUND"]){
    fixture.request.mockRejectedValueOnce(new ProductAgentError(code));
    fireEvent.click(screen.getByText("读取当前结果"));
    await waitFor(()=>expect(screen.getByText("读取当前结果")).toBeEnabled());
    expect(fixture.request.mock.calls.at(-1)?.slice(0,3)).toEqual(["read",op,first[2]]);
    expect(!!screen.queryByText("重试原启动")).toBe(code==="AGENT_RUN_NOT_FOUND");
  }
  fireEvent.click(screen.getByText("重试原启动"));
  await waitFor(()=>expect(fixture.request.mock.calls.filter(c=>c[0]==="start")).toHaveLength(2));
  const last=fixture.request.mock.calls.at(-1)!;
  expect(last.slice(0,4)).toEqual(first.slice(0,4));
  expect(last[5].start).toEqual(first[5].start);
  expect(fixture.preview).toHaveBeenCalledOnce();
  expect(screen.queryByText("重试原启动")).toBeNull();
});

it.each([
  ["execution_outcome_unknown","observed"],["usage_unknown","unknown_reserved"],
  ["model_outcome_unknown","unknown_reserved"],["tool_error","unknown_reserved"],
])("keeps a stopped receipt with uncertain outcome %s/%s across normal entry",async(stopReason,usageStatus)=>{
  const first=await lostStart();
  fixture.request.mockResolvedValueOnce({runId:op,requestKey:first[2],operationId:op,productKey:"product",catalogVersion:"1",targetPlatform:"shein",
    phase:"stopped",revision:"2",stopReason,canSubmitReview:false,candidate:{Changes:[]},confidence:[],unresolved:[],steps:[],tokens:0,estimatedCostMicros:0,currency:"CNY",usageStatus});
  const view=render(<ProductAgentPanel {...props}/>);
  fireEvent.click(screen.getByText("读取当前结果"));
  await waitFor(()=>expect(fixture.request).toHaveBeenCalledTimes(2));
  expect(screen.getByText(/状态：.*待核实/)).toBeVisible();
  expect(screen.queryByText(/已观测 0/)).toBeNull();
  view.unmount();
  render(<ProductAgentPanel {...props}/>);
  expect(screen.getByText(new RegExp(first[2]))).toBeInTheDocument();
  expect(screen.queryByRole("button",{name:"生成标题建议"})).toBeNull();
});

it("does not resubmit when the original permission changes after the missing lookup",async()=>{
  await lostStart();
  const view=render(<ProductAgentPanel {...props}/>);
  fixture.request.mockRejectedValueOnce(new ProductAgentError("AGENT_RUN_NOT_FOUND"));
  fireEvent.click(screen.getByText("读取当前结果"));
  await screen.findByText("重试原启动");
  const permissions=fixture.context.permissions;
  try{
    fixture.context.permissions=permissions.filter(p=>p!=="local_agent.write");
    view.rerender(<ProductAgentPanel {...props}/>);
    expect(screen.queryByText("重试原启动")).toBeNull();
    expect(screen.getByText("读取当前结果")).toBeEnabled();
  } finally {fixture.context.permissions=permissions}
  expect(fixture.request.mock.calls.map(c=>c[0])).toEqual(["start","read"]);
});

it("does not overwrite a different pending command while acquiring the start lock",async()=>{
  const first=await lostStart();
  const storageKey=Object.keys(localStorage).find(k=>k.startsWith("resource.pending:"))!;
  const saved=localStorage.getItem(storageKey)!;
  localStorage.clear();
  navigator.locks.request=vi.fn(async (_key:string,_options:unknown,callback:(lock:object)=>unknown)=>{
    localStorage.setItem(storageKey,saved);
    return callback({});
  }) as unknown as LockManager["request"];
  render(<ProductAgentPanel {...props}/>);
  fireEvent.change(screen.getByLabelText("素材查询平台"),{target:{value:"shein"}});
  fireEvent.click(screen.getByText("生成标题建议"));await confirmGeneration();
  await screen.findByRole("alert");
  expect(fixture.request).toHaveBeenCalledOnce();
  expect(localStorage.getItem(storageKey)).toContain(first[2]);
});


it.each([
    ["succeeded", "技能处理完成", "Portable storage bag"],
    ["not_dispatched", "技能未执行", null],
    ["outcome_unknown", "技能处理结果待确认", null],
] as const)("presents the own title receipt %s with the appropriate next action", async (outcome, heading, processedTitle) => {
    const canSubmitReview = outcome === "succeeded";
    const originalTitle = "Storage bag";
    const unconfirmedTitle = "Unconfirmed output";
    fixture.params = new URLSearchParams({ agent_key: op, agent_actor: "actor", agent_org: "org" });
    fixture.request.mockResolvedValue({
        runId: op, requestKey: op, operationId: op, productKey: "product", catalogVersion: "1",
        publicationId: "original", targetPlatform: "product", executionMode: "default", modeRevision: "0",
        phase: canSubmitReview ? "human_review_required" : "stopped", revision: "2",
        stopReason: canSubmitReview ? undefined : "tool_error", canSubmitReview,
        contentSelection: { targetLanguage: "en-US", title: true },
        scriptOriginalTitle: originalTitle,
        scriptReceipt: {
            outcome, cleanup: outcome === "not_dispatched" ? "not_needed" : "completed",
            reason: outcome === "not_dispatched" ? "control_unavailable" : "execution_unconfirmed",
        },
        candidate: { Changes: [{
            Field: "title", Value: outcome === "outcome_unknown" ? unconfirmedTitle : processedTitle ?? originalTitle,
            EvidenceIDs: ["source"],
        }] },
        confidence: [], unresolved: [], steps: [{ step: 1, callId: "model-call" }],
        tokens: 60, estimatedCostMicros: 100, currency: "CNY", usageStatus: "observed",
    });

    render(<ProductAgentPanel {...props} ownSource={{ catalogVersion: "1", publicationId: "original" }}/>);
    expect(fixture.request).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "读取当前结果" }));
    await screen.findByRole("heading", { name: heading });
    expect(screen.getAllByText(originalTitle)).toHaveLength(1);
    expect(fixture.request.mock.calls[0].slice(0, 3)).toEqual(["read", op, op]);
    if (processedTitle) {
        expect(screen.getByText("技能处理前")).toBeInTheDocument();
        expect(screen.getByText("技能处理后")).toBeInTheDocument();
        expect(screen.getByText(processedTitle)).toBeInTheDocument();
        expect(screen.getByRole("button", { name: "提交人工审核" })).toBeEnabled();
    } else {
        expect(screen.queryByText("技能处理后")).toBeNull();
        expect(screen.queryByText(unconfirmedTitle)).toBeNull();
        expect(screen.queryByRole("button", { name: "提交人工审核" })).toBeNull();
        expect(screen.getByText(/暂不能采用/)).toBeInTheDocument();
    }
    if (outcome === "not_dispatched") {
        expect(screen.getByRole("status")).toHaveTextContent("请联系管理员");
        expect(screen.queryByText(/工具处理失败/)).toBeNull();
    }
    const details = screen.getByText("查看本次详情").closest("details")!;
    expect(details).not.toHaveAttribute("open");
    expect(within(details).getByText(op, { exact: false })).toBeInTheDocument();
    expect(within(details).getByText(/model-call/)).toBeInTheDocument();
    expect(screen.queryByText(/费用估算|预算估价/)).toBeNull();
    expect(within(details).getByText(/已记录用量 60 tokens/)).toBeInTheDocument();
    expect(fixture.request).toHaveBeenCalledOnce();
    fireEvent.click(screen.getByRole("button", { name: "重新查看本次结果" }));
    await waitFor(() => expect(fixture.request).toHaveBeenCalledTimes(2));
    expect(fixture.request.mock.calls[1].slice(0, 3)).toEqual(["read", op, op]);
});
it("keeps the full translation preview when preparing image text for an own product", async () => {
    const ownSource = { catalogVersion: "1", publicationId: "original" };
    const contentSelection = { targetLanguage: "en", title: true, sellingPoints: true };
    const start = { expectedModeRevision: "0", targetPlatform: "product" as const, manualReviewOnly: true as const, contentSelection, ownSource };
    fixture.request.mockResolvedValue({
        runId: op, requestKey: op, operationId: op, productKey: "product", ...ownSource,
        targetPlatform: "product", phase: "human_review_required", revision: "2", canSubmitReview: true,
        contentSelection, candidate: { Changes: [
            { Field: "title", Value: "Storage bag", EvidenceIDs: ["source"] },
            { Field: "selling_points", Value: "Folds flat", EvidenceIDs: ["source"] },
        ] },
        confidence: [], unresolved: [], steps: [], tokens: 30, estimatedCostMicros: 20, currency: "CNY", usageStatus: "observed",
    });

    render(<ProductAgentPanel {...props} ownSource={ownSource} imageTranslation={{
        language: "en", original: { key: op, start }, persist: vi.fn(), onReview: vi.fn(),
    }}/>);
    fireEvent.click(screen.getByRole("button", { name: "读取当前结果" }));
    await screen.findByText("selling_points：Folds flat");
    expect(screen.getByText("title：Storage bag")).toBeInTheDocument();
    expect(screen.queryByText(/费用估算|预算估价/)).toBeNull();
    const details=screen.getByText("查看调用记录").closest("details")!;expect(details).not.toHaveAttribute("open");expect(within(details).getByText(/已记录用量 30 tokens/)).toBeInTheDocument();
    expect(screen.getByText(/自动翻译后人工审核，不应用商品/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "提交人工审核" })).toBeEnabled();
    expect(screen.queryByRole("heading", { name: "标题建议结果" })).toBeNull();
    expect(fixture.request.mock.calls[0].slice(0, 3)).toEqual(["read", op, op]);
});

it("reconfirms a restored manual-only rejection only after preserving the original request",async()=>{
 const start={expectedModeRevision:"0",targetPlatform:"product" as const,manualReviewOnly:true as const,contentSelection:{targetLanguage:"en",title:true,sellingPoints:true}};
 const reset=vi.fn(),persist=vi.fn();fixture.request.mockRejectedValueOnce(new ProductAgentError("AGENT_RUN_NOT_FOUND")).mockRejectedValueOnce(new ProductAgentError("MANUAL_REVIEW_REQUIRED"));
 render(<ProductAgentPanel {...props} imageTranslation={{language:"en",original:{key:op,start},reset,persist,onReview:vi.fn()}}/>);
 fireEvent.click(screen.getByRole("button",{name:"读取当前结果"}));
 fireEvent.click(await screen.findByText("重试原启动"));
 await screen.findByText(/本次没有开始模型调用/);
 expect(fixture.request.mock.calls[0][2]).toBe(op);expect(fixture.request.mock.calls[0][5].start.contentSelection).toEqual(start.contentSelection);expect(fixture.request.mock.calls[0][5].start.manualReviewOnly).toBe(true);
 fireEvent.click(screen.getByRole("button",{name:"重新确认配置"}));
 expect(reset).toHaveBeenCalledOnce();expect(persist).toHaveBeenCalledWith(op,start);expect(fixture.request.mock.calls.map(c=>c[0])).toEqual(["read","start"]);
 expect(screen.getByRole("button",{name:"生成内容建议"})).toBeEnabled();
});
it("restores an image translation with its exact language and manual-only flag, preserving general Agent URL intent",async()=>{
 fixture.params=new URLSearchParams({agent_key:"22222222-2222-4222-8222-222222222222",agent_platform:"shein"});
 window.history.replaceState(null,"","/?agent_key=22222222-2222-4222-8222-222222222222&agent_platform=shein");
 fixture.request.mockRejectedValue(new ProductAgentError("OUTCOME_UNKNOWN"));
 const start={expectedModeRevision:"0",targetPlatform:"product" as const,manualReviewOnly:true as const,contentSelection:{targetLanguage:"en",title:true,sellingPoints:true}};
 render(<ProductAgentPanel {...props} imageTranslation={{language:"en",original:{key:op,start},persist:vi.fn(),onReview:vi.fn()}}/>);
 fireEvent.click(screen.getByText("读取当前结果"));await screen.findByRole("alert");
 expect(fixture.request.mock.calls[0].slice(0,3)).toEqual(["read",op,op]);
 expect(fixture.request.mock.calls[0][5].start.contentSelection).toEqual(start.contentSelection);
 expect(fixture.request.mock.calls[0][5].start.manualReviewOnly).toBe(true);
 expect(new URL(window.location.href).searchParams.get("agent_platform")).toBe("shein");
 expect(screen.queryByRole("button",{name:"重新确认配置"})).toBeNull();
});
it("restores an own run's original sealed version instead of the latest preview",async()=>{
 fixture.params=new URLSearchParams({agent_key:op,agent_actor:"actor",agent_org:"org",agent_kind:"content",agent_mode_revision:"0",agent_platform:"product",agent_content:JSON.stringify({targetLanguage:"zh-CN",title:true}),agent_own_version:"1",agent_own_publication:"original-publication"});
 fixture.request.mockRejectedValue(new ProductAgentError("OUTCOME_UNKNOWN"));
 render(<ProductAgentPanel {...props} catalogVersion="3" ownSource={{catalogVersion:"3",publicationId:"later-apply"}}/>);
 fireEvent.click(screen.getByText("读取当前结果"));
 await screen.findByRole("alert");
 expect(fixture.request.mock.calls[0][0]).toBe("read");
 expect(fixture.request.mock.calls[0][5].start.ownSource).toEqual({catalogVersion:"1",publicationId:"original-publication"});
 expect(fixture.request.mock.calls[0][5].start.skillSelection).toBeUndefined();
 expect(screen.queryByRole("option",{name:"标题优化"})).toBeNull();
});
it("does not restore another organization's own request",()=>{
 fixture.params=new URLSearchParams({agent_key:op,agent_actor:"actor",agent_org:"other"});
 render(<ProductAgentPanel {...props} ownSource={{catalogVersion:"1",publicationId:"original"}}/>);
 expect(screen.queryByText("读取当前结果")).toBeNull();
 expect(fixture.request).not.toHaveBeenCalled();
});
it("keeps a closed capability explicit and never dispatches on mount", () => {
    render(<ProductAgentPanel {...props} enabled={false}/>);
    expect(screen.getByText("当前环境尚未开放 Product Agent。")).toBeInTheDocument();
    expect(fixture.request).not.toHaveBeenCalled();
});
it.each(["OUTCOME_UNKNOWN", "AGENT_CONFLICT"])("retains one request key after %s without automatically retrying", async code => {
    fixture.request.mockRejectedValue(new ProductAgentError(code));
    render(<ProductAgentPanel {...props}/>);
    expect(screen.getByText("生成标题建议")).toBeDisabled();
    fireEvent.change(screen.getByLabelText("素材查询平台"), { target: { value: "shein" } });
    fireEvent.click(screen.getByText("生成标题建议"));
    expect(fixture.request).not.toHaveBeenCalled();
    expect(screen.getByRole("dialog",{name:"确认标题优化"})).toBeInTheDocument();
    await screen.findByText(/text-B/);
    expect(screen.getByRole("dialog")).toHaveTextContent(/企业自有账号.*向服务商付费.*不扣.*点数/);
    await confirmGeneration();
    await screen.findByRole("alert");
    expect(fixture.request).toHaveBeenCalledTimes(1);
    expect(fixture.request.mock.calls[0][5].start.targetPlatform).toBe("shein");
    const key = fixture.request.mock.calls[0][2];
    expect(new URL(window.location.href).searchParams.get("agent_key")).toBe(key);
    fireEvent.click(screen.getByText("读取当前结果"));
    await waitFor(() => expect(fixture.request).toHaveBeenCalledTimes(2));
    expect(fixture.request.mock.calls[1].slice(0, 3)).toEqual(["read", op, key]);
    expect(screen.queryByText("生成标题建议")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", {name:"重新确认配置"})).toBeNull();
});

it.each(["PRECONDITION_REQUIRED","CONFIGURATION_CHANGED", "TEMPLATE_ARCHIVED", "AGENT_NOT_ENABLED", "AGENT_DEFINITION_UNAVAILABLE"])("offers explicit new confirmation only after a zero-Claim Start rejection: %s", async code => {
    fixture.request.mockRejectedValueOnce(new ProductAgentError(code)).mockRejectedValueOnce(new ProductAgentError("OUTCOME_UNKNOWN"));
    render(<ProductAgentPanel {...props}/>);
    fireEvent.change(screen.getByLabelText("素材查询平台"), { target: { value: "shein" } });
    fireEvent.click(screen.getByText("生成标题建议"));
    await confirmGeneration();
    await screen.findByRole("alert");
    const firstKey = fixture.request.mock.calls[0][2];
    expect(fixture.request).toHaveBeenCalledTimes(1);
    expect(new URL(window.location.href).searchParams.get("agent_key")).toBe(firstKey);
    fireEvent.click(screen.getByRole("button", {name:"重新确认配置"}));
    expect(new URL(window.location.href).searchParams.has("agent_key")).toBe(false);
    expect(fixture.request).toHaveBeenCalledTimes(1);
    fireEvent.change(screen.getByLabelText("素材查询平台"), { target: { value: "shein" } });
    fireEvent.click(screen.getByText("生成标题建议"));
    await confirmGeneration();
    await waitFor(() => expect(fixture.request).toHaveBeenCalledTimes(2));
    expect(fixture.request.mock.calls[1][2]).not.toBe(firstKey);
    await screen.findByRole("alert");
    expect(screen.queryByRole("button", {name:"重新确认配置"})).toBeNull();
});

it.each(["PRECONDITION_REQUIRED","CONFIGURATION_CHANGED", "AGENT_DEFINITION_UNAVAILABLE"])("preserves an interrupted run after %s on Resume", async code => {
    fixture.request.mockResolvedValueOnce({runId:op,requestKey:op,operationId:op,productKey:"product",catalogVersion:"1",targetPlatform:"shein",phase:"interrupted",revision:"2",canResume:true,canSubmitReview:false,candidate:{Changes:[]},confidence:[],unresolved:[],steps:[],tokens:0,estimatedCostMicros:0,currency:"CNY",usageStatus:"observed"}).mockRejectedValueOnce(new ProductAgentError(code));
    render(<ProductAgentPanel {...props}/>);
    fireEvent.change(screen.getByLabelText("素材查询平台"), { target: { value: "shein" } });
    fireEvent.click(screen.getByText("生成标题建议"));await confirmGeneration();
    await screen.findByText("状态：需要补充说明");
    const firstKey = fixture.request.mock.calls[0][2];
    fireEvent.change(screen.getByLabelText("补充说明"), {target:{value:"继续"}});
    fireEvent.click(screen.getByText("继续本次诊断"));
    await screen.findByRole("alert");
    expect(fixture.request.mock.calls[1][0]).toBe("resume");
    expect(new URL(window.location.href).searchParams.get("agent_key")).toBe(firstKey);
    expect(screen.queryByRole("button", {name:"重新确认配置"})).toBeNull();
});

it.each(["PRECONDITION_REQUIRED","CONFIGURATION_CHANGED", "AGENT_DEFINITION_UNAVAILABLE", "CONTENT_QUOTE_LIMIT"])("allows reconfirmation after an original restored Start receives a definite zero-Claim response: %s", async code => {
    const first=await lostStart();
    fixture.request.mockClear();
    fixture.params = new URLSearchParams({agent_key:first[2],agent_mode_revision:"0",agent_platform:"shein",agent_actor:"actor",agent_org:"org"});
    window.history.replaceState(null,"",`/?${fixture.params}`);
    fixture.request.mockRejectedValueOnce(new ProductAgentError("AGENT_RUN_NOT_FOUND")).mockRejectedValueOnce(new ProductAgentError(code));
    render(<ProductAgentPanel {...props}/>);
    fireEvent.click(screen.getByText("读取当前结果"));
    fireEvent.click(await screen.findByText("重试原启动"));
    const alert = await screen.findByRole("alert");
    if (code === "CONTENT_QUOTE_LIMIT") expect(alert).toHaveTextContent("本次预计费用超过任务预算，尚未开始生成");
    expect(new URL(window.location.href).searchParams.get("agent_key")).toBe(first[2]);
    fireEvent.click(screen.getByRole("button", {name:"重新确认配置"}));
    expect(new URL(window.location.href).searchParams.has("agent_key")).toBe(false);
    expect(fixture.request.mock.calls.map(c=>c[0])).toEqual(["read","start"]);
    expect(screen.getByText("生成标题建议")).toBeInTheDocument();
});
it("only admits a validated candidate to existing human review", async () => {
    fixture.request.mockResolvedValue({ runId: op, requestKey: op, operationId: op, productKey: "product", catalogVersion: "1", targetPlatform: "shein", phase: "human_review_required", revision: "2", canSubmitReview: true, candidate: { Changes: [{ Field: "title", Value: "建议标题", EvidenceIDs: ["evidence"] }] }, confidence: [], unresolved: [], steps: [], tokens: 30, estimatedCostMicros: 20, currency: "CNY", usageStatus: "observed" });
    render(<ProductAgentPanel {...props}/>);
    expect(screen.getByText("生成标题建议")).toBeDisabled();
    fireEvent.change(screen.getByLabelText("素材查询平台"), { target: { value: "shein" } });
    fireEvent.click(screen.getByText("生成标题建议"));
    await confirmGeneration();
    await screen.findByText("title：建议标题");
    expect(screen.getByText("状态：候选已通过校验，等待人工审核")).toBeInTheDocument();
    expect(screen.queryByText("自动应用")).not.toBeInTheDocument();
    fixture.request.mockResolvedValue({ proposalId: op });
    fireEvent.click(screen.getByText("提交人工审核"));
    expect(await screen.findByRole("link", { name: "打开标题审核" })).toHaveAttribute("href", `/workbench/ai/tasks/pending/other?proposal_id=${op}`);
    expect(fixture.request.mock.calls[1][0]).toBe("review");
});

it("shows an invalid repair-limit candidate without claiming validation or offering review", async () => {
    fixture.request.mockResolvedValue({ runId: op, requestKey: op, operationId: op, productKey: "product", catalogVersion: "1", targetPlatform: "shein", phase: "human_review_required", revision: "2", stopReason: "repair_limit", canSubmitReview: false, candidate: { Changes: [{ Field: "title", Value: "无效标题", EvidenceIDs: ["evidence"] }] }, confidence: [], unresolved: ["标题证据不足"], steps: [], tokens: 30, estimatedCostMicros: 20, currency: "CNY", usageStatus: "observed" });
    render(<ProductAgentPanel {...props}/>);
    fireEvent.change(screen.getByLabelText("素材查询平台"), { target: { value: "shein" } });
    fireEvent.click(screen.getByText("生成标题建议"));
    await confirmGeneration();
    await screen.findByText("title：无效标题");
    expect(screen.getByText("状态：候选未通过校验，不能提交人工审核")).toBeInTheDocument();
    expect(screen.getByText("两次修复后仍未通过校验")).toBeInTheDocument();
    expect(screen.queryByText("状态：候选已通过校验，等待人工审核")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "提交人工审核" })).not.toBeInTheDocument();
    expect(fixture.request).toHaveBeenCalledTimes(1);
});
it("restores the original normalized Start after refresh and explicitly retries the same key and selection",async()=>{
 fixture.request.mockRejectedValueOnce(new ProductAgentError("DEPENDENCY_UNAVAILABLE"));
 fixture.knowledge.mockResolvedValueOnce({items:[{id:op,name:"Private guide",state:"ACTIVE"}]}).mockResolvedValueOnce({items:[{id:op,knowledgeBaseId:op,name:"Private source",state:"ACTIVE",currentReadableRevision:{id:op,number:1,state:"AVAILABLE"}}]});
 const view=render(<ProductAgentPanel {...props} knowledgeAvailable/>);
 fireEvent.change(screen.getByLabelText("素材查询平台"),{target:{value:"shein"}});fireEvent.click(screen.getByText("生成标题建议"));fireEvent.click(screen.getByLabelText("使用企业知识（可选）"));await screen.findByText("Private guide");fireEvent.change(screen.getByLabelText("企业知识库"),{target:{value:op}});await screen.findByText("Private source · v1 · 可读");await confirmGeneration();await screen.findByRole("alert");
 const first=fixture.request.mock.calls[0];expect(first[5].start.knowledgeSelection.knowledgeBaseId).toBe(op);
 expect(window.location.href).not.toContain("Private");view.unmount();fixture.params=new URL(window.location.href).searchParams;
 render(<ProductAgentPanel {...props} knowledgeAvailable/>);expect(fixture.request).toHaveBeenCalledTimes(1);expect(screen.queryByText("Private guide")).toBeNull();
 fixture.request.mockRejectedValueOnce(new ProductAgentError("KNOWLEDGE_DISABLED"));fireEvent.click(screen.getByText("读取当前结果"));await waitFor(()=>expect(fixture.request).toHaveBeenCalledTimes(2));await screen.findByRole("alert");
 expect(fixture.request.mock.calls[1].slice(0,4)).toEqual(["read",...first.slice(1,4)]);expect(fixture.request.mock.calls[1][5].start.targetPlatform).toBe("shein");expect(fixture.request.mock.calls[1][5].start.knowledgeSelection.knowledgeBaseId).toBe(op);expect(new URL(window.location.href).searchParams.get("agent_key")).toBe(first[2]);expect(screen.queryByText("生成标题建议")).toBeNull();expect(screen.getByRole("alert")).not.toHaveTextContent("本次未启动");
});
it.each(["other actor","other org","invalid selection"])("does not restore Start intent from another scope or malformed URL: %s",variant=>{
 fixture.params=new URLSearchParams({agent_key:op,agent_mode_revision:"0",agent_platform:"shein",agent_actor:variant==="other actor"?"other":"actor",agent_org:variant==="other org"?"other":"org",agent_knowledge_base:variant==="invalid selection"?"invalid":op});render(<ProductAgentPanel {...props}/>);expect(screen.queryByText("重试原启动")).toBeNull();expect(screen.getByText("读取当前结果")).toBeInTheDocument();expect(fixture.request).not.toHaveBeenCalled();
});
it("only rereads the same run when opening citations after a source was disabled",async()=>{
 const response={runId:op,requestKey:op,operationId:op,productKey:"product",catalogVersion:"1",targetPlatform:"shein",phase:"human_review_required",revision:"2",canSubmitReview:true,candidate:{Changes:[]},confidence:[],unresolved:[],steps:[],tokens:30,estimatedCostMicros:20,currency:"CNY",usageStatus:"observed",knowledge:{status:"available",originAgentRunId:op,citations:[{id:op,sourceId:op,revisionId:op,name:"Protected company guide",location:"text",excerpt:"Private wording",state:"AVAILABLE"}]}};
 fixture.request.mockResolvedValueOnce(response).mockResolvedValue({...response,knowledge:{...response.knowledge,status:"unavailable",citations:[]}});
 render(<ProductAgentPanel {...props}/>);
 fireEvent.change(screen.getByLabelText("素材查询平台"),{target:{value:"shein"}});
 fireEvent.click(screen.getByText("生成标题建议"));await confirmGeneration();
 await screen.findByText(/候选已通过校验/);
 expect(screen.queryByText("Private wording")).toBeNull();
 const open=await screen.findByRole("button",{name:"查看知识出处"});
 fireEvent.click(open);
 await screen.findByText(/名称与摘录已隐藏/);
 expect(screen.queryByText(/Protected company guide/)).toBeNull();
 const [start,read]=fixture.request.mock.calls;
 expect(fixture.request).toHaveBeenCalledTimes(2);
 expect(read.slice(0,4)).toEqual(["read",...start.slice(1,4)]);
 expect(new URL(window.location.href).searchParams.get("agent_key")).toBe(start[2]);
});
it.each([false,true])("hides protected results after same-role permission downgrade including late response=%s without losing key",async(late)=>{
 const original=fixture.context.permissions;
 const response={runId:op,requestKey:op,operationId:op,productKey:"product",catalogVersion:"1",targetPlatform:"shein",phase:"human_review_required",revision:"2",canSubmitReview:true,candidate:{Changes:[]},confidence:[],unresolved:[],steps:[],tokens:30,estimatedCostMicros:20,currency:"CNY",usageStatus:"observed",knowledge:{status:"available",originAgentRunId:op,citations:[{id:op,sourceId:op,revisionId:op,name:"Protected company guide",location:"text",excerpt:"Private wording",state:"AVAILABLE"}]}};
 let resolve!:(value:typeof response)=>void;fixture.request.mockImplementation(()=>new Promise(r=>{resolve=r}));
 const view=render(<ProductAgentPanel {...props}/>);fireEvent.change(screen.getByLabelText("素材查询平台"),{target:{value:"shein"}});fireEvent.click(screen.getByText("生成标题建议"));await confirmGeneration();
 const key=fixture.request.mock.calls[0][2];
 if(!late){resolve(response);await screen.findByRole("button",{name:"查看知识出处"})}
 fixture.context.permissions=original.filter(permission=>permission!=="workbench.knowledge.read");view.rerender(<ProductAgentPanel {...props}/>);
 if(late)resolve(response);
 await screen.findByText(/知识当前不可用/);expect(screen.queryByText("Protected company guide · 可查看")).toBeNull();expect(screen.queryByText("Private wording")).toBeNull();expect(new URL(window.location.href).searchParams.get("agent_key")).toBe(key);
 fixture.context.permissions=original;view.rerender(<ProductAgentPanel {...props}/>);expect(screen.queryByText("Protected company guide · 可查看")).toBeNull();expect(fixture.request).toHaveBeenCalledTimes(1);
});
it("cannot revive an old protected response after downgrade and regrant before completion",async()=>{
 const response={runId:op,requestKey:op,operationId:op,productKey:"product",catalogVersion:"1",targetPlatform:"shein",phase:"human_review_required",revision:"2",canSubmitReview:true,candidate:{Changes:[]},confidence:[],unresolved:[],steps:[],tokens:30,estimatedCostMicros:20,currency:"CNY",usageStatus:"observed",knowledge:{status:"available",originAgentRunId:op,citations:[{id:op,sourceId:op,revisionId:op,name:"Old protected guide",location:"text",excerpt:"Old protected excerpt",state:"AVAILABLE"}]}};
 let resolve!:(value:typeof response)=>void;fixture.request.mockImplementation(()=>new Promise(r=>{resolve=r}));const view=render(<ProductAgentPanel {...props}/>);fireEvent.change(screen.getByLabelText("素材查询平台"),{target:{value:"shein"}});fireEvent.click(screen.getByText("生成标题建议"));await confirmGeneration();const key=fixture.request.mock.calls[0][2];
 fixture.context.roles=["listingkit_viewer"];view.rerender(<ProductAgentPanel {...props}/>);fixture.context.roles=["listingkit_operator"];view.rerender(<ProductAgentPanel {...props}/>);resolve(response);
 await screen.findByText(/知识当前不可用/);expect(screen.queryByText("Old protected guide · 可读")).toBeNull();expect(screen.queryByText("Old protected excerpt")).toBeNull();expect(new URL(window.location.href).searchParams.get("agent_key")).toBe(key);expect(fixture.request).toHaveBeenCalledTimes(1);
});
it("does not dispatch if the Chat return location cannot retain the original title request",async()=>{
 const retain=vi.fn(()=>{throw Error("storage unavailable")});render(<ProductAgentPanel {...props} onRequestLocation={retain}/>);
 fireEvent.change(screen.getByLabelText("素材查询平台"),{target:{value:"shein"}});fireEvent.click(await screen.findByRole("button",{name:"生成标题建议"}));await confirmGeneration();
 await screen.findByText("原请求无法完整保留，本次未发送。");expect(retain).toHaveBeenCalledOnce();expect(fixture.request).not.toHaveBeenCalled();
});
it("keeps reading an original request available when the newly selected skill is unavailable",async()=>{
 fixture.params=new URLSearchParams({agent_key:op,agent_actor:"actor",agent_org:"org"});fixture.request.mockRejectedValue(new ProductAgentError("OUTCOME_UNKNOWN"));render(<ProductAgentPanel {...props} initialSkillReady={false}/>);
 fireEvent.click(screen.getByRole("button",{name:"读取当前结果"}));await waitFor(()=>expect(fixture.request.mock.calls[0]?.slice(0,4)).toEqual(["read",op,op,{userId:"actor",organizationId:"org"}]));
});
