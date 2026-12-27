import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { MemberPointLimitError } from "@/lib/api/member-ai-point-limits";
import { MemberPointLimits } from "./member-point-limits";

const api = vi.hoisted(() => ({ read: vi.fn(), write: vi.fn() }));
vi.mock("@/lib/api/member-ai-point-limits", async original => ({ ...await original<typeof import("@/lib/api/member-ai-point-limits")>(), getMemberAIPointLimits: api.read, setMemberAIPointLimit: api.write }));
const member = { organizationId: "org-1", memberId: "member-1", displayName: "成员甲", loginName: "member@example.test", roles: ["listingkit_operator"], permissions: ["product_sourcing.write","local_agent.write","listingkit.image_agent.read","listingkit.image_agent.write","workbench.agent.read","workbench.agent.use","workbench.chat.read","workbench.chat.use","workbench.task.read","workbench.knowledge.read","workbench.store.read","workbench.store.create","workbench.store.update","workbench.store.lifecycle","workbench.source_account.read","workbench.source_account.manage","workbench.organization_member.read","workbench.commercial.read"], unitVersion:"ai-micropoint-v1",configured: true, monthlyLimit: "25", consumed: "3", reserved: "2", remaining: "20", version: "1", monthStart: "2026-09-01T00:00:00Z", monthEnd: "2026-10-01T00:00:00Z" };
const snapshot = { schemaVersion: "member-ai-point-monthly-limit-v1", organizationId: "org-1", resourceType: "ai_point", timezone: "UTC", members: [member] };
let client: QueryClient;
function tree(canManage = true, org = "org-1", search = "") { return <QueryClientProvider client={client}><MemberPointLimits search={search} userId="actor-1" organizationId={org} canManage={canManage} sequence={0} /></QueryClientProvider>; }
beforeEach(() => { client = new QueryClient({ defaultOptions: { queries: { retry: false } } }); api.read.mockReset().mockResolvedValue(snapshot); api.write.mockReset().mockResolvedValue(member); });
afterEach(() => { cleanup(); client.clear(); });

it("shows actual member/month facts and saves an administrator target without a default", async () => {
  render(tree());
  expect(await screen.findByText("成员甲 · member@example.test")).toBeVisible();
  expect(screen.getByText("25 / 月")).toBeVisible();
  expect(screen.getByText(/UTC 自然月/)).toBeVisible();
  expect(screen.getByText(/已消费 3 · 预留 2 · 剩余 20/)).toBeVisible();
  const input = screen.getByRole("textbox", { name: "成员甲 · member@example.test AI 点数月度上限" });
  await userEvent.clear(input); await userEvent.type(input, "40");
  await userEvent.click(screen.getByRole("button", { name: "保存上限" }));
  await waitFor(() => expect(api.write).toHaveBeenCalledTimes(1));
  expect(api.write).toHaveBeenCalledWith({ expectedUserId: "actor-1", expectedOrganizationId: "org-1" }, "member-1", "40", "1", expect.any(String));
});
it("unconfigured is not zero balance and viewers cannot edit", async () => {
  api.read.mockResolvedValue({ ...snapshot, members: [{ ...member, unitVersion:"ai-micropoint-v1",configured: false, monthlyLimit: "0", consumed: "0", reserved: "0", remaining: "0", version: "0" }] });
  render(tree(false));
  expect(await screen.findByText("未分配，不能消费")).toBeVisible();
  expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "保存上限" })).not.toBeInTheDocument();
  expect(screen.queryByText("100 / 月")).not.toBeInTheDocument();
});
it("keeps unknown writes immutable and only manually replays the original command", async () => {
  api.write.mockRejectedValueOnce(new MemberPointLimitError(502, "RESULT_UNVERIFIED", "unknown")).mockResolvedValueOnce(member);
  render(tree()); await screen.findByText("成员甲 · member@example.test");
  await userEvent.click(screen.getByRole("button", { name: "保存上限" }));
  expect(await screen.findByRole("alert")).toHaveTextContent("结果未确认");
  expect(screen.getByRole("textbox")).toBeDisabled();
  expect(api.write).toHaveBeenCalledTimes(1);
  const original = api.write.mock.calls[0];
  await userEvent.click(screen.getByRole("button", { name: "按原请求保存上限" }));
  await waitFor(() => expect(api.write).toHaveBeenCalledTimes(2));
  expect(api.write.mock.calls[1]).toEqual(original);
});
it("keeps the original uncertain limit actionable across a filter change and reports a stale version separately",async()=>{
 api.write.mockRejectedValueOnce(new MemberPointLimitError(502,"RESULT_UNVERIFIED","unknown"))
   .mockRejectedValueOnce(new MemberPointLimitError(409,"CONFLICT"));
 const view=render(tree());
 await userEvent.click(await screen.findByRole("button",{name:"保存上限"}));
 await screen.findByRole("alert");
 view.rerender(tree(true,"org-1","different"));
 expect(screen.getByText(/仍显示.*原成员/)).toBeVisible();
 expect(screen.getByRole("textbox")).toBeDisabled();
 expect(api.write).toHaveBeenCalledOnce();
 await userEvent.click(within(screen.getByRole("row",{name:/member@example.test/})).getByRole("button"));
 expect(api.write.mock.calls[1]).toEqual(api.write.mock.calls[0]);
 expect(await screen.findByText(/上限或已用额度已变化/)).toBeVisible();
 expect(screen.getByText(/没有匹配/)).toBeVisible();
});
it("does not show stale facts after failed read or scope replacement", async () => {
  const view = render(tree()); await screen.findByText("成员甲 · member@example.test");
  api.read.mockRejectedValue(new MemberPointLimitError(403, "FORBIDDEN"));
  await userEvent.click(screen.getByRole("button", { name: "刷新点数上限" }));
  expect(await screen.findByRole("alert")).toHaveTextContent("无法读取");
  expect(screen.queryByText("成员甲 · member@example.test")).not.toBeInTheDocument();
  api.read.mockReturnValue(new Promise(() => {}));
  view.rerender(tree(true, "org-2"));
  expect(within(screen.getByRole("region", { name: "成员 AI 点数月度上限" })).getByRole("status")).toHaveTextContent("正在读取");
  expect(screen.queryByText("成员甲 · member@example.test")).not.toBeInTheDocument();
});
