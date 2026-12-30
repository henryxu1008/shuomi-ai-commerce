import { QueryClient, QueryClientProvider, onlineManager } from "@tanstack/react-query";
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { ProductTitleReviewError } from "@/lib/api/product-title-review-client";
import { contentProposalFixture } from "@/test/product-content-review-fixture";
import { titleProposalFixture } from "@/test/product-title-review-fixture";
import { ProposalSession } from "./review-session";

const calls = vi.hoisted(() => ({ member: "member", get: vi.fn(), decide: vi.fn(), receipt: vi.fn(), denied: vi.fn(), applied: vi.fn() }));
vi.mock("@/components/providers/workbench-context-provider", () => ({ useWorkbenchContext: () => ({ effectiveMemberId: calls.member }) }));
vi.mock("@/lib/api/product-title-review-client", async (original) => ({
  ...await original<object>(), fetchProductTitleProposal: calls.get, decideProductTitleProposal: calls.decide,
  readProductReviewReceipt: calls.receipt, applyProductTitleProposal: calls.applied,
}));
let client: QueryClient;
const proposal = titleProposalFixture();
const session = (suspended=false, organizationId="one", userId="owner", permissions=["listingkit.admin.write"]) => <QueryClientProvider client={client}>
  <ProposalSession proposalId={proposal.proposal_id} organizationId={organizationId} userId={userId} scope="scope"
    roles={["listingkit_admin"]} permissions={permissions} suspended={suspended}
    onDenied={calls.denied} onLocked={vi.fn()} onChanged={vi.fn()} />
</QueryClientProvider>;
const failure = (status: number, code: string) => new ProductTitleReviewError(status, code, {
  code, message: "private raw error", requestId: "", fieldErrors: [],
}, "unknown");
const click = async (name: string) => userEvent.click(await screen.findByRole("button", { name }));
const edit = async () => {
  await click("编辑标题");
  fireEvent.change(screen.getByRole("textbox"), { target: { value: "未提交标题" } });
};
beforeEach(() => {
  client = new QueryClient();
  calls.member = "member";
  vi.resetAllMocks();
  calls.get.mockResolvedValue(proposal);
});
afterEach(() => { cleanup(); localStorage.clear(); client.clear(); onlineManager.setOnline(true); });

it("keeps title edits private across a temporary authority outage and resumes by reading only", async () => {
  render(session());
  await edit();
  calls.get.mockRejectedValueOnce(failure(503, "ORGANIZATION_UNAVAILABLE"));
  await click("重新读取当前状态");
  await screen.findByText(/审核服务暂不可用/);
  expect(calls.denied).not.toHaveBeenCalled();
  expect(screen.queryByText("Original title")).toBeNull();
  expect(screen.queryByDisplayValue("未提交标题")).toBeNull();
  await click("重新读取当前状态");
  expect(await screen.findByDisplayValue("未提交标题")).toBeVisible();
  expect(calls.get).toHaveBeenCalledTimes(3);
  expect(calls.decide).not.toHaveBeenCalled();
  expect(calls.applied).not.toHaveBeenCalled();
});

it("restores the selected point and edits after a timed out reconnect without saving", async () => {
  const p = contentProposalFixture();
  calls.get.mockResolvedValue({ ...p, content: { ...p.content,
    selection: { ...p.content.selection, sellingPoints: true },
    before: [...p.content.before, {field:"selling_points", value:JSON.stringify(["First","Second"])}],
    after: [...p.content.after, {field:"selling_points", value:JSON.stringify(["One","Two"])}],
  } });
  render(session());
  await click("编辑内容");
  await userEvent.selectOptions(screen.getByRole("combobox"), "point-2");
  fireEvent.change(screen.getByRole("textbox"), {target:{value:"第二条改动"}});
  calls.get.mockRejectedValueOnce(failure(504,"deadline_exceeded"));
  const reconnect = () => act(() => { onlineManager.setOnline(false); onlineManager.setOnline(true); });
  reconnect();
  await screen.findByText(/读取提案超时/);
  expect(screen.queryByText("Suggested description")).toBeNull();
  expect(screen.queryByDisplayValue("第二条改动")).toBeNull();
  reconnect();
  expect(await screen.findByRole("combobox")).toHaveValue("point-2");
  expect(screen.getByRole("textbox")).toHaveValue("第二条改动");
  expect(calls.decide).not.toHaveBeenCalled();
});

it("requires a receipt and a fresh readable revision before offering any replay after a 503", async () => {
  calls.decide.mockRejectedValue(failure(503,"unavailable"));
  calls.receipt.mockRejectedValueOnce(failure(504,"deadline_exceeded")).mockResolvedValue({found:false});
  render(session());
  await edit();
  await click("保存为待审核提案");
  await screen.findByText("结果待核实");
  expect(screen.queryByText(/未提交标题|Original title/)).toBeNull();
  await click("核实本次操作");
  await screen.findByText(/暂时无法核实/);
  expect(screen.queryByText(/未提交标题|Original title|重新提交原操作/)).toBeNull();
  await click("核实本次操作");
  expect(await screen.findByText(/原编辑标题为 未提交标题/)).toBeVisible();
  expect(screen.getByText("重新提交原操作")).toBeEnabled();
  expect(calls.decide).toHaveBeenCalledOnce();
  expect(calls.receipt.mock.calls[1][0].idempotencyKey).toBe(calls.decide.mock.calls[0][0].idempotencyKey);
});

it("keeps an old unsent edit separate from a newer revision", async () => {
  render(session());
  await edit();
  calls.get.mockResolvedValue({...proposal,revision:"2",after:"New title"});
  await click("重新读取当前状态");
  await screen.findByText("New title");
  expect(screen.queryByRole("textbox")).toBeNull();
  expect(screen.getByText(/修订已变化/)).toBeVisible();
  await click("编辑标题");
  expect(screen.getByRole("textbox")).toHaveValue("New title");
  expect(calls.decide).not.toHaveBeenCalled();
});

it("never returns a draft to a different membership or after hidden not-found", async () => {
  const page = render(session());
  await edit();
  page.rerender(session(true));
  calls.member = "other";
  page.rerender(session());
  await waitFor(()=>expect(calls.get).toHaveBeenCalledTimes(2));
  expect(screen.queryByDisplayValue("未提交标题")).toBeNull();
  await edit();
  calls.get.mockRejectedValueOnce(failure(404,"not_found"));
  await click("重新读取当前状态");
  await screen.findByText(/提案不存在/);
  await click("重新读取当前状态");
  await screen.findByText("Original title");
  expect(screen.queryByDisplayValue("未提交标题")).toBeNull();
});

it("only restores an uncertain edit to the same authorized product after a fresh read", async () => {
  calls.decide.mockRejectedValue(failure(503,"unavailable"));
  render(session());
  await edit();
  await click("保存为待审核提案");
  await screen.findByText("结果待核实");
  calls.get.mockResolvedValue({...proposal,input:{...proposal.input,product_key:"different"}});
  await click("重新读取当前状态");
  await screen.findByText("Original title");
  expect(screen.queryByText(/原编辑标题为 未提交标题/)).toBeNull();
  expect(screen.queryByText("重新提交原操作")).toBeNull();
  expect(calls.decide).toHaveBeenCalledOnce();
});

it("offers only a fresh read when the review service did not send the edit", async () => {
  calls.decide.mockRejectedValue(new ProductTitleReviewError(503, "DEPENDENCY_UNAVAILABLE",
    {code:"DEPENDENCY_UNAVAILABLE",message:"",requestId:"",fieldErrors:[]}, "not_sent"));
  render(session());
  await edit();
  await click("保存为待审核提案");
  await screen.findByText(/服务暂不可用/);
  expect(screen.queryByText(/未提交标题|Original title|结果待核实/)).toBeNull();
  await click("重新读取当前状态");
  expect(await screen.findByDisplayValue("未提交标题")).toBeVisible();
  expect(calls.decide).toHaveBeenCalledOnce();
  expect(calls.receipt).not.toHaveBeenCalled();
});

it.each(["timeout","denied","new revision"])("blocks stale editing when a citation reread reports %s",async reason=>{
  const p={...proposal,knowledge:{status:"available",originAgentRunId:proposal.proposal_id,citations:[]}};
  calls.get.mockResolvedValue(p);
  render(session());
  await edit();
  if(reason==="new revision")calls.get.mockResolvedValueOnce({...p,revision:"2"});
  else calls.get.mockRejectedValueOnce(reason==="timeout"?failure(504,"deadline_exceeded"):failure(403,"permission_denied"));
  await click("查看知识出处");
  await waitFor(()=>expect(screen.queryByRole("textbox")).toBeNull());
  expect(screen.queryByText("Original title")).toBeNull();
  expect(screen.queryByText("保存为待审核提案")).toBeNull();
  if(reason==="timeout"){
    await click("重新读取当前状态");
    expect(await screen.findByDisplayValue("未提交标题")).toBeVisible();
  }
  expect(calls.decide).not.toHaveBeenCalled();
});

function close(page: ReturnType<typeof render>) {
  page.unmount();
  client.clear();
  client = new QueryClient();
}

it("reopens only the same account, organization, membership, grant and proposal after a fresh read", async () => {
  const page = render(session());
  await edit();
  close(page);
  expect(JSON.stringify(localStorage)).not.toContain("Original title");
  for (const other of [session(false,"two"), session(false,"one","other"), session(false,"one","owner",["local_agent.write"])]) {
    const view = render(other);
    await screen.findByText("Original title");
    expect(screen.queryByDisplayValue("未提交标题")).toBeNull();
    close(view);
  }
  calls.get.mockRejectedValueOnce(failure(503,"unavailable"));
  const retry = render(session());
  await screen.findByText(/服务暂不可用/);
  expect(screen.queryByDisplayValue("未提交标题")).toBeNull();
  await click("重新读取当前状态");
  expect(await screen.findByDisplayValue("未提交标题")).toBeVisible();
  await click("取消编辑");
  close(retry);
  render(session());
  await screen.findByRole("button",{name:"编辑标题"});
  expect(screen.queryByDisplayValue("未提交标题")).toBeNull();
  expect(calls.decide).not.toHaveBeenCalled();
});

it("restores unfinished multi-field edits including empty text on reopen but never adopts a changed base", async () => {
  const p = contentProposalFixture();
  calls.get.mockResolvedValue(p);
  const page = render(session());
  await click("编辑内容");
  const [title,description] = screen.getAllByRole("textbox");
  fireEvent.change(title,{target:{value:"新标题"}});
  fireEvent.change(description,{target:{value:""}});
  close(page);
  const reopened = render(session());
  expect(await screen.findByDisplayValue("新标题")).toBeVisible();
  expect(screen.getAllByRole("textbox")[1]).toHaveValue("");
  close(reopened);
  calls.get.mockResolvedValue({...p,input:{...p.input,base_version:"2"}});
  render(session());
  await screen.findByText(/修订已变化/);
  expect(screen.queryByRole("textbox")).toBeNull();
  await click("编辑内容");
  expect(screen.getAllByRole("textbox")[0]).toHaveValue("Suggested title");
  expect(calls.decide).not.toHaveBeenCalled();
});

it("keeps the original receipt key when closed immediately after submitting an edit", async () => {
  calls.decide.mockReturnValue(new Promise(()=>{}));
  calls.receipt.mockResolvedValue({found:false});
  const page = render(session());
  await edit();
  await click("保存为待审核提案");
  close(page);
  render(session());
  await screen.findByText("结果待核实");
  expect(screen.queryByRole("textbox")).toBeNull();
  expect(calls.receipt).not.toHaveBeenCalled();
  await click("核实本次操作");
  await screen.findByText("重新提交原操作");
  const {idempotencyKey,input} = calls.decide.mock.calls[0][0];
  expect(calls.receipt.mock.calls[0][0]).toMatchObject({idempotencyKey,input});
  expect(calls.decide).toHaveBeenCalledOnce();
});

it("reports a failed browser save while keeping even incomplete edits in the current page", async () => {
  render(session());
  const save = vi.spyOn(Storage.prototype,"setItem").mockImplementation(()=>{throw new Error("quota")});
  try {
    await edit();
    expect(screen.getByRole("textbox")).toHaveValue("未提交标题");
    expect(screen.getByText(/仅保留在当前页面/)).toBeVisible();
  } finally { save.mockRestore(); }
  fireEvent.change(screen.getByRole("textbox"),{target:{value:"恢复成功"}});
  expect(screen.queryByText(/仅保留在当前页面/)).toBeNull();
  expect(screen.getByText(/已自动保存/)).toBeVisible();
});

it("keeps concurrent edits separate and a late cancel removes only the local branch", async () => {
  const first = render(session());
  await edit();
  const one = within(first.container);
  const second = render(session());
  const two = within(second.container);
  await two.findByDisplayValue("未提交标题");
  fireEvent.change(one.getByRole("textbox"),{target:{value:"来自第一窗口"}});
  fireEvent.change(two.getByRole("textbox"),{target:{value:"来自第二窗口"}});
  const third = render(session());
  const three = within(third.container);
  await three.findByText(/其他窗口保留/);
  expect([three.getByRole("textbox").getAttribute("value") ?? three.getByRole("textbox").textContent,
    three.getByText(/标题：来自/).textContent?.split("：").at(-1)].sort()).toEqual(["来自第一窗口","来自第二窗口"]);
  third.unmount();
  fireEvent.click(two.getByRole("button",{name:"取消编辑"}));
  second.unmount();
  close(first);
  render(session());
  expect(await screen.findByDisplayValue("来自第一窗口")).toBeVisible();
  expect(screen.queryByText(/其他窗口保留/)).toBeNull();
  expect(calls.decide).not.toHaveBeenCalled();
});

it("an earlier successful submission does not delete another editor's newer work", async () => {
  const first = render(session());
  await edit();
  const second = render(session());
  const one = within(first.container), two = within(second.container);
  await two.findByDisplayValue("未提交标题");
  let finish!: (value:unknown)=>void;
  calls.decide.mockImplementation(()=>new Promise(resolve=>{finish=resolve;}));
  fireEvent.click(one.getByRole("button",{name:"保存为待审核提案"}));
  fireEvent.change(two.getByRole("textbox"),{target:{value:"继续修改"}});
  const next = {...proposal,revision:"2",after:"Updated"};
  calls.get.mockResolvedValue(next);
  await act(async()=>{finish(next);});
  await one.findByText("Updated");
  second.unmount();
  close(first);
  render(session());
  await screen.findByText(/修订已变化/);
  expect(screen.getByText(/标题：继续修改/)).toBeInTheDocument();
  expect(screen.queryByRole("textbox")).toBeNull();
  expect(calls.decide).toHaveBeenCalledOnce();
});

it("ignores malformed, misbound and out-of-scope browser records", async () => {
  const page = render(session());
  await edit();
  close(page);
  const key = Object.keys(localStorage).find(k=>k.startsWith("listingkit.review-draft.v1:"))!;
  const record = JSON.parse(localStorage.getItem(key)!);
  for (const raw of ["{", JSON.stringify({...record,identity:"other"}),
    JSON.stringify({...record,values:{title:"错误标题",description:"越界字段"}})]) {
    localStorage.setItem(key,raw);
    const reopen = render(session());
    await screen.findByRole("button",{name:"编辑标题"});
    expect(screen.queryByRole("textbox")).toBeNull();
    close(reopen);
  }
  localStorage.setItem(key,JSON.stringify(record));
  calls.get.mockRejectedValueOnce(failure(403,"permission_denied"));
  const revoked = render(session());
  await screen.findByText(/当前身份没有/);
  expect(screen.queryByDisplayValue("未提交标题")).toBeNull();
  close(revoked);
  expect(localStorage.getItem(key)).toBeNull();
});

it("a context switch hides the original draft until the original membership is verified again", async () => {
  const view = render(session());
  await edit();
  calls.get.mockRejectedValueOnce(failure(409,"ORGANIZATION_CONTEXT_CHANGED"));
  await click("重新读取当前状态");
  await screen.findByText(/企业上下文已变化/);
  expect(screen.queryByDisplayValue("未提交标题")).toBeNull();
  close(view);
  render(session());
  expect(await screen.findByDisplayValue("未提交标题")).toBeVisible();
});

it("keeps the saved draft unsent when storage fails at the moment of submit", async () => {
  const view = render(session());
  await edit();
  const save = vi.spyOn(Storage.prototype,"setItem").mockImplementation(()=>{throw new Error("quota")});
  try {
    await click("保存为待审核提案");
    expect(calls.decide).not.toHaveBeenCalled();
    expect(screen.getByText(/未能记录本次操作/)).toBeVisible();
  } finally { save.mockRestore(); }
  close(view);
  render(session());
  expect(await screen.findByDisplayValue("未提交标题")).toBeVisible();
});

it("a receipt for revision one cannot retire another tab's draft for revision two", async () => {
  calls.decide.mockRejectedValue(failure(503,"unavailable"));
  calls.receipt.mockResolvedValue({found:true});
  const originalClient = client;
  const first = render(session());
  await edit();
  await click("保存为待审核提案");
  await screen.findByText("结果待核实");
  client = new QueryClient();
  calls.get.mockResolvedValue({...proposal,revision:"2",after:"已保存修改"});
  const other = render(session());
  await click("编辑标题");
  fireEvent.change(screen.getByRole("textbox"),{target:{value:"新版未交稿"}});
  close(other);
  client = originalClient;
  await click("重新读取当前状态");
  await screen.findByText("已保存修改");
  await click("核实本次操作");
  await waitFor(()=>expect(screen.queryByText("结果待核实")).toBeNull());
  close(first);
  render(session());
  expect(await screen.findByDisplayValue("新版未交稿")).toBeVisible();
  expect(calls.decide).toHaveBeenCalledOnce();
});

it("checking an earlier accept cannot remove a pending edit at the next revision", async () => {
  calls.decide.mockRejectedValue(failure(503,"unavailable"));
  calls.receipt.mockResolvedValue({found:true});
  const originalClient = client;
  const first = render(session());
  await click("接受提案");
  await screen.findByText("结果待核实");
  client = new QueryClient();
  calls.get.mockResolvedValue({...proposal,state:"accepted",revision:"2",after:"已接受标题"});
  const other = render(session());
  await edit();
  await click("保存为待审核提案");
  await within(other.container).findByText("结果待核实");
  const secondKey = calls.decide.mock.calls[1][0].idempotencyKey;
  close(other);
  client = originalClient;
  await click("重新读取当前状态");
  await screen.findByText("已接受标题");
  await click("核实本次操作");
  await waitFor(()=>expect(calls.receipt).toHaveBeenCalledOnce());
  await waitFor(()=>expect(calls.get).toHaveBeenCalledTimes(4));
  close(first);
  render(session());
  await screen.findByText("结果待核实");
  await click("核实本次操作");
  await waitFor(()=>expect(calls.receipt).toHaveBeenCalledTimes(2));
  expect(calls.receipt.mock.calls[1][0].idempotencyKey).toBe(secondKey);
  expect(calls.decide).toHaveBeenCalledTimes(2);
});
