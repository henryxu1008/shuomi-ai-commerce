import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { OfficialAnnouncementsEntry, OfficialAnnouncementsPage } from "./official-announcements";
import type { PlatformAnnouncementScope } from "@/lib/api/notifications";

vi.mock("@/components/providers/workbench-context-provider", () => ({
  useWorkbenchContext: () => ({ user: { id: "publisher" }, effectiveOrganization: null }),
}));

const scope: PlatformAnnouncementScope = { channel: "platform/official", userId: "publisher", realm: "https://identity.example" };
const id = "4f5e1184-83c7-45b0-9dd9-c61242c9fb25";
const now = "2026-11-07T00:00:00Z";
const content = { category: "SYSTEM", title: "计划维护", summary: "维护摘要", paragraphs: ["公告正文内容", "恢复时间另行通知"], target: { kind: "none", id: "" } };
const row = { id, category: content.category, title: content.title, revision: 1, state: "PUBLISHED", publishedAt: now, withdrawnAt: null };

function mount(child = <OfficialAnnouncementsPage scope={scope} />) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(<QueryClientProvider client={client}>{child}</QueryClientProvider>);
}

beforeEach(() => {
  Object.defineProperty(HTMLDialogElement.prototype, "showModal", {
    configurable: true, value(this: HTMLDialogElement) { this.open = true; },
  });
  Object.defineProperty(HTMLDialogElement.prototype, "close", {
    configurable: true, value(this: HTMLDialogElement) { this.open = false; },
  });
});

afterEach(() => {
  cleanup();
  sessionStorage.clear();
  vi.unstubAllGlobals();
});

it("requires explicit confirmation and recovers an uncertain publication with the original request", async () => {
  let posts = 0;
  const fetch = vi.fn(async (_url: string, init: RequestInit) => {
    if (init.method !== "POST") return Response.json({ items: posts >= 2 ? [row] : [], next: "" });
    posts++;
    if (posts === 1) return Response.json({ code: "OUTCOME_UNKNOWN" }, { status: 503 });
    return Response.json({ key: new Headers(init.headers).get("Idempotency-Key"), operation: "publish", committedAt: now, resultId: id });
  });
  vi.stubGlobal("fetch", fetch);
  const page = mount();
  fireEvent.click(await screen.findByRole("button", { name: "新建公告" }));
  for (const [label, value] of [["标题", content.title], ["摘要", content.summary], ["正文", content.paragraphs.join("\n\n")]]) {
    fireEvent.change(screen.getByLabelText(label), { target: { value } });
  }
  fireEvent.click(screen.getByRole("button", { name: "核对发送范围" }));
  const confirm = await screen.findByRole("dialog", { name: "确认发布官方公告" });
  expect(within(confirm).getByText("当前登录域内的所有已登录用户")).toBeInTheDocument();
  expect(within(confirm).getByText(content.paragraphs[0])).toBeInTheDocument();
  expect(posts).toBe(0);
  fireEvent.click(within(confirm).getByRole("button", { name: "取消" }));
  expect(screen.getByLabelText("标题")).toHaveValue(content.title);
  expect(posts).toBe(0);
  fireEvent.click(screen.getByRole("button", { name: "核对发送范围" }));
  fireEvent.click(screen.getByRole("button", { name: "确认发布" }));
  await screen.findByRole("button", { name: "核实原操作" });
  page.unmount();

  mount();
  fireEvent.click(await screen.findByRole("button", { name: "核实原操作" }));
  const review = within(await screen.findByRole("dialog", { name: "核对原发布内容" }));
  expect(posts).toBe(1);
  for (const text of ["当前登录域内的所有已登录用户", "系统公告", content.title, content.summary, ...content.paragraphs, "未关联其他页面"]) {
    expect(review.getByText(text)).toBeVisible();
  }
  expect(review.getByText(/原请求尚未生效.*发布/)).toBeVisible();
  fireEvent.click(review.getByRole("button", { name: "取消" }));
  expect(posts).toBe(1);
  fireEvent.click(screen.getByRole("button", { name: "核实原操作" }));
  fireEvent.click(screen.getByRole("button", { name: "确认核实或发布" }));
  await screen.findByText(/已核实原公告的发布记录/);
  await screen.findByRole("heading", { name: content.title });
  const writes = fetch.mock.calls.filter(([, init]) => init.method === "POST");
  expect(writes).toHaveLength(2);
  expect(new Headers(writes[0][1].headers).get("Idempotency-Key")).toBeTruthy();
  expect(new Headers(writes[0][1].headers).get("Idempotency-Key")).toBe(new Headers(writes[1][1].headers).get("Idempotency-Key"));
  expect(writes[0][1].body).toBe(writes[1][1].body);
  expect(JSON.parse(String(writes[1][1].body))).toEqual(content);
});

it("checks the exact withdrawal outside the current page and blocks replay until the original detail is available", async () => {
  let posts = 0, reads = 0;
  const other = { ...row, id: crypto.randomUUID(), title: "另一条公告" };
  const fetch = vi.fn(async (url: string, init: RequestInit) => {
    if (init.method === "POST") {
      posts++;
      if (posts === 1) return Response.json({ code: "OUTCOME_UNKNOWN" }, { status: 503 });
      return Response.json({ key: new Headers(init.headers).get("Idempotency-Key"), operation: "withdraw", resultId: id, committedAt: now });
    }
    if (url.endsWith("/" + id)) {
      reads++;
      if (reads === 1) return Response.json({ code: "NOT_FOUND" }, { status: 404 });
      return Response.json({ ...content, target: { kind: "home", id: "" } });
    }
    return Response.json({ items: [posts ? other : row], next: "" });
  });
  vi.stubGlobal("fetch", fetch);
  const page = mount();
  fireEvent.click(await screen.findByRole("button", { name: "撤回公告 计划维护" }));
  fireEvent.click(screen.getByRole("button", { name: "确认撤回" }));
  await screen.findByRole("button", { name: "核实原操作" });
  page.unmount();

  mount();
  await screen.findByRole("heading", { name: other.title });
  fireEvent.click(await screen.findByRole("button", { name: "核实原操作" }));
  const review = within(await screen.findByRole("dialog", { name: "核对原撤回公告" }));
  await review.findByText("未找到公告。");
  const submit = review.getByRole("button", { name: "确认核实或撤回" });
  expect(submit).toBeDisabled();
  expect(posts).toBe(1);
  fireEvent.click(review.getByRole("button", { name: "重新读取公告" }));
  await review.findByText(content.title);
  expect(review.queryByText(other.title)).toBeNull();
  expect(review.getByText(content.paragraphs[1])).toBeVisible();
  expect(review.getByRole("link", { name: "公告关联入口" })).toHaveAttribute("href", "/workbench");
  expect(review.getByText(new RegExp(id))).toHaveTextContent("版本 1");
  expect(review.getByText(/原请求尚未生效.*撤回/)).toBeVisible();
  expect(reads).toBe(2);
  expect(posts).toBe(1);
  fireEvent.click(submit);
  await screen.findByText("官方公告已撤回。");
  const writes = fetch.mock.calls.filter(([, init]) => init.method === "POST");
  expect(writes).toHaveLength(2);
  expect(writes[0][0]).toBe("/api/notifications/platform/official/" + id + "/withdraw");
  expect(writes[1][0]).toBe(writes[0][0]);
  expect(new Headers(writes[0][1].headers).get("Idempotency-Key")).toBeTruthy();
  expect(new Headers(writes[1][1].headers).get("Idempotency-Key")).toBe(new Headers(writes[0][1].headers).get("Idempotency-Key"));
  expect(writes[1][1].body).toBe('{"revision":1}');
});

const storageKey = "resource.pending:" + JSON.stringify([scope.userId, "", "official-announcement", scope.realm]);

it("requires a new review after the stored content changes and isolates the pending command by subject and realm", async () => {
  const intent = { operation: "publish", key: crypto.randomUUID(), body: content };
  sessionStorage.setItem(storageKey, JSON.stringify(intent));
  const fetch = vi.fn(async (_url: string, init: RequestInit) => {
    if (init.method === "POST") throw Error("unexpected publish");
    return Response.json({ items: [], next: "" });
  });
  vi.stubGlobal("fetch", fetch);
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const tree = (current: PlatformAnnouncementScope) =>
    <QueryClientProvider client={client}><OfficialAnnouncementsPage scope={current} /></QueryClientProvider>;
  const view = render(tree(scope));
  fireEvent.click(await screen.findByRole("button", { name: "核实原操作" }));
  expect(screen.getByText(content.title)).toBeVisible();
  const updated = JSON.stringify({ ...intent, body: { ...content, title: "另一笔操作" } });
  sessionStorage.setItem(storageKey, updated);
  fireEvent(window, new Event("storage"));
  expect(screen.queryByRole("dialog")).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "核实原操作" }));
  expect(screen.getByText("另一笔操作")).toBeVisible();
  view.rerender(tree({ ...scope, realm: "https://another.example" }));
  expect(await screen.findByRole("button", { name: "新建公告" })).toBeEnabled();
  expect(screen.queryByText("另一笔操作")).toBeNull();
  expect(screen.queryByRole("button", { name: "核实原操作" })).toBeNull();
  view.rerender(tree({ ...scope, userId: "another-publisher" }));
  expect(screen.getByText("登录身份已变化")).toBeVisible();
  expect(sessionStorage.getItem(storageKey)).toBe(updated);
  expect(fetch.mock.calls.some(([, init]) => init.method === "POST")).toBe(false);
});

it("does not recreate a pending publication cleared while the confirmation is open", async () => {
  sessionStorage.setItem(storageKey, JSON.stringify({ operation: "publish", key: crypto.randomUUID(), body: content }));
  const fetch = vi.fn(async () => Response.json({ items: [], next: "" }));
  vi.stubGlobal("fetch", fetch);
  mount();
  fireEvent.click(await screen.findByRole("button", { name: "核实原操作" }));
  const confirm = await screen.findByRole("button", { name: "确认核实或发布" });
  sessionStorage.removeItem(storageKey);
  fireEvent.click(confirm);
  expect(fetch).toHaveBeenCalledTimes(1);
  expect(sessionStorage.getItem(storageKey)).toBeNull();
  expect(screen.queryByRole("dialog")).toBeNull();
});

it("hides a pending withdrawal after the original detail denies access, without losing the command", async () => {
  const raw = JSON.stringify({ operation: "withdraw", key: crypto.randomUUID(), id, body: { revision: 1 } });
  sessionStorage.setItem(storageKey, raw);
  const fetch = vi.fn(async (url: string, init: RequestInit) => url.endsWith("/" + id) || init.method === "POST"
    ? Response.json({ code: "FORBIDDEN" }, { status: 403 })
    : Response.json({ items: [row], next: "" }));
  vi.stubGlobal("fetch", fetch);
  mount();
  fireEvent.click(await screen.findByRole("button", { name: "核实原操作" }));
  await screen.findByText("只有平台管理员可以管理官方公告。");
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(screen.queryByText(content.title)).toBeNull();
  expect(sessionStorage.getItem(storageKey)).toBe(raw);
  expect(fetch.mock.calls.some(([, init]) => init.method === "POST")).toBe(false);
});

it("views stored content and withdraws with the expected version after confirmation", async () => {
  let withdrawn = false;
  const fetch = vi.fn(async (url: string, init: RequestInit) => {
    if (url.endsWith(id)) return Response.json({ ...content, target: { kind: "home", id: "" } });
    if (url.endsWith("/withdraw")) {
      withdrawn = true;
      return Response.json({ key: new Headers(init.headers).get("Idempotency-Key"), operation: "withdraw", committedAt: now, resultId: id });
    }
    return Response.json({ items: [withdrawn ? { ...row, revision: 2, state: "WITHDRAWN", withdrawnAt: now } : row], next: "" });
  });
  vi.stubGlobal("fetch", fetch);
  mount();
  fireEvent.click(await screen.findByRole("button", { name: "查看公告 计划维护" }));
  expect(await screen.findByText(content.paragraphs[0])).toBeInTheDocument();
  expect(screen.getByRole("link", { name: "公告关联入口" })).toHaveAttribute("href", "/workbench");
  fireEvent.click(screen.getByRole("button", { name: "关闭公告正文" }));
  fireEvent.click(screen.getByRole("button", { name: "撤回公告 计划维护" }));
  expect(withdrawn).toBe(false);
  fireEvent.click(screen.getByRole("button", { name: "确认撤回" }));
  await screen.findByText("官方公告已撤回。");
  await screen.findByText(/系统公告 · 已撤回/);
  expect(screen.queryByRole("button", { name: "撤回公告 计划维护" })).toBeNull();
  expect(fetch.mock.calls.find(([url]) => url.endsWith("/withdraw"))?.[1].body).toBe('{"revision":1}');
});

it("only displays management after the platform backend authorizes the current identity", async () => {
  const fetch = vi.fn(async () => Response.json({ code: "FORBIDDEN" }, { status: 403 }));
  vi.stubGlobal("fetch", fetch);
  const page = mount(<><OfficialAnnouncementsEntry scope={scope} /><OfficialAnnouncementsPage scope={scope} /></>);
  await screen.findByText("只有平台管理员可以管理官方公告。");
  expect(screen.queryByRole("link", { name: "官方公告管理" })).toBeNull();
  expect(screen.queryByRole("button", { name: "新建公告" })).toBeNull();
  page.unmount();

  fetch.mockImplementation(async () => Response.json({ items: [], next: "" }));
  mount(<OfficialAnnouncementsEntry scope={scope} />);
  await waitFor(() => expect(screen.getByRole("link", { name: "官方公告管理" })).toHaveAttribute("href", "/workbench/notifications/announcements"));
});

it.each(["detail", "withdraw"])("clears loaded history when a %s request reports revoked access", async action => {
  const fetch = vi.fn(async (url: string) => {
    if (url.endsWith(id) || url.endsWith("/withdraw")) return Response.json({ code: "FORBIDDEN" }, { status: 403 });
    return Response.json({ items: [row], next: "" });
  });
  vi.stubGlobal("fetch", fetch);
  mount();
  await screen.findByRole("heading", { name: content.title });
  if (action === "detail") {
    fireEvent.click(screen.getByRole("button", { name: "查看公告 计划维护" }));
  } else {
    fireEvent.click(screen.getByRole("button", { name: "撤回公告 计划维护" }));
    fireEvent.click(screen.getByRole("button", { name: "确认撤回" }));
  }
  await screen.findByText("只有平台管理员可以管理官方公告。");
  expect(screen.queryByRole("heading", { name: content.title })).toBeNull();
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(screen.queryByRole("button", { name: "新建公告" })).toBeNull();

  fireEvent.click(screen.getByRole("button", { name: "重新核对权限" }));
  await screen.findByRole("heading", { name: content.title });
  expect(fetch.mock.calls.filter(([url]) => url.endsWith("/platform/official"))).toHaveLength(2);
  expect(screen.queryByRole("dialog")).toBeNull();
});
