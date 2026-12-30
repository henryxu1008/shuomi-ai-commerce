import { QueryClient, QueryClientProvider, onlineManager } from "@tanstack/react-query";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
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
const session = (suspended=false) => <QueryClientProvider client={client}>
  <ProposalSession proposalId={proposal.proposal_id} organizationId="one" userId="owner" scope="scope"
    roles={["listingkit_admin"]} permissions={["listingkit.admin.write"]} suspended={suspended}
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
afterEach(() => { cleanup(); client.clear(); onlineManager.setOnline(true); });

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
