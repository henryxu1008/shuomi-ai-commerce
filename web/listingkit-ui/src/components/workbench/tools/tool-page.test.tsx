import { beforeEach, expect, it, vi } from "vitest";
import { render, screen, waitFor, fireEvent, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { ToolPage } from "./tool-page";
import { freezeToolIntent } from "./pending";
const navigation = vi.hoisted(() => ({ push: vi.fn() }));
vi.mock("next/navigation", () => ({ useRouter: () => navigation }));
const switchGuards = vi.hoisted(() => new Set<() => boolean>());
const context = vi.hoisted(() => ({
  user: { id: "actor" },
  effectiveOrganization: { id: "org-a", name: "A企业" } as {
    id: string;
    name: string;
  } | null,
  permissions: [
    "workbench.tools.read",
    "workbench.tools.manage",
    "workbench.tools.customize",
  ],
  isLoading: false,
  isSwitching: false,
  selectionRequired: false,
  error: null,
  blockingError: null,
  retry: vi.fn(),
  registerOrganizationSwitchGuard: (guard: () => boolean) => {
    switchGuards.add(guard);
    return () => {
      switchGuards.delete(guard);
    };
  },
}));
vi.mock("@/components/providers/workbench-context-provider", () => ({
  useWorkbenchContext: () => context,
}));
vi.mock("next/link", () => ({
  default: ({
    href,
    children,
    ...props
  }: React.AnchorHTMLAttributes<HTMLAnchorElement>) => (
    <a href={href} {...props}>
      {children}
    </a>
  ),
}));
const tool = {
  id: "product-acquisition",
  version: "0.1.0",
  name: "商品采集插件",
  category: "采集",
  description: "采集1688商品资料",
  status: "AVAILABLE",
  reason: "",
  activation: null,
  localCapture: true,
  onlineCapture: true,
  download: true,
};
const fullDemand = {
  scenario: "商品管理",
  contactName: "测试联系人",
  contactMethod: "test-wechat",
  consent: true as const,
};
const fullRequest = {
  ...fullDemand,
  createdBy: "actor",
  consentVersion: "tool-customization-contact-v1",
  attachments: [],
};
const summary = (record: Record<string, unknown>) =>
  Object.fromEntries(
    [
      "id",
      "organizationId",
      "kind",
      "title",
      "stage",
      "revision",
      "createdAt",
      "updatedAt",
    ].map((key) => [key, record[key]]),
  );

it("combines official keyword and category filters and resets without rereading the directory", async () => {
  const future = { ...tool, id: "image-processing", name: "图片处理工具", description: "批量裁切", category: "图片",
    status: "DEVELOPING", localCapture: false, onlineCapture: false, download: false };
  const fetch = vi.fn(async () => Response.json({ tools: [tool, future], canManage: false, canCustomize: false }));
  vi.stubGlobal("fetch", fetch);
  mount("official");
  await screen.findByRole("heading", { name: "商品采集插件" });
  const search = screen.getByRole("searchbox", { name: "搜索官方工具" });
  fireEvent.click(screen.getByRole("button", { name: "采集" }));
  fireEvent.change(search, { target: { value: " 裁切 " } });
  fireEvent.click(screen.getByRole("button", { name: "搜索" }));
  expect(screen.getByRole("heading", { name: "未找到符合条件的工具" })).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "图片" }));
  expect(screen.getByRole("heading", { name: "图片处理工具" })).toBeVisible();
  expect(screen.queryByRole("button", { name: "介绍" })).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "重置" }));
  expect(search).toHaveValue("");
  expect(screen.getByRole("heading", { name: "商品采集插件" })).toBeVisible();
  expect(fetch).toHaveBeenCalledTimes(1);
});

it("shows the available tool facts in a read-only introduction and returns focus", async () => {
  Object.defineProperty(HTMLDialogElement.prototype, "showModal", {
    configurable: true, value: function (this: HTMLDialogElement) { this.open = true; },
  });
  Object.defineProperty(HTMLDialogElement.prototype, "close", {
    configurable: true, value: function (this: HTMLDialogElement) { this.open = false; },
  });
  const fetch = vi.fn(async () => Response.json({ tools: [tool], canManage: false, canCustomize: false }));
  vi.stubGlobal("fetch", fetch);
  mount("official");
  const trigger = await screen.findByRole("button", { name: "介绍" });
  trigger.focus();
  fireEvent.click(trigger);
  const dialog = within(screen.getByRole("dialog", { name: "商品采集插件" }));
  expect(dialog.getByText(tool.description)).toBeVisible();
  expect(dialog.queryByRole("button", { name: "立即启用" })).not.toBeInTheDocument();
  fireEvent.click(dialog.getByRole("button", { name: "关闭" }));
  expect(trigger).toHaveFocus();
  expect(fetch).toHaveBeenCalledTimes(1);
});

it("keeps customization progress and introduction available without offering an unauthorized form", async () => {
  const fetch = vi.fn(async (url: string) => Response.json(url.includes("/requests")
    ? { items: [], nextCursor: "" }
    : { tools: [], canManage: false, canCustomize: false }));
  vi.stubGlobal("fetch", fetch);
  mount("progress");
  expect(screen.getByRole("heading", { name: "我的工具定制需求", level: 1 })).toBeVisible();
  expect(within(screen.getByRole("navigation", { name: "面包屑" })).getByRole("link", { name: "工具定制" }))
    .toHaveAttribute("href", "/workbench/tools/custom");
  const view = within(await screen.findByRole("navigation", { name: "工具定制页面" }));
  expect(view.getByRole("link", { name: "查看进度" })).toHaveAttribute("aria-current", "page");
  expect(view.getByRole("link", { name: "定制介绍" })).toHaveAttribute("href", "/workbench/tools/custom");
  await screen.findByText("暂无定制需求。");
  expect(view.queryByRole("link", { name: "提交需求" })).not.toBeInTheDocument();
});

it("blocks organization switching while reference files are read and never dispatches after unmount", async () => {
  const fetch = vi.fn(async () =>
    Response.json({ tools: [tool], canManage: true, canCustomize: true }),
  );
  vi.stubGlobal("fetch", fetch);
  const readers: { result: string | null; onload: (() => void) | null }[] = [];
  vi.stubGlobal(
    "FileReader",
    class {
      result: string | null = null;
      onload: (() => void) | null = null;
      onerror = null;
      readAsDataURL() {
        readers.push(this);
      }
    },
  );
  const view = mount("submit");
  expect(screen.getByRole("heading", { name: "提交工具定制需求", level: 1 })).toBeVisible();
  expect(within(screen.getByRole("navigation", { name: "面包屑" })).getByRole("link", { name: "工具定制" }))
    .toHaveAttribute("href", "/workbench/tools/custom");
  await waitFor(() =>
    expect(screen.getByRole("button", { name: "提交定制需求" })).toBeEnabled(),
  );
  for (const [label, value] of [
    ["工具需求名称 *", "采集需求"],
    ["工具功能与执行规则 *", "采集商品资料"],
    ["使用场景 *", "商品管理"],
    ["联系人 *", "测试联系人"],
    ["手机或微信 *", "test"],
  ])
    fireEvent.change(screen.getByLabelText(label), { target: { value } });
  fireEvent.click(screen.getByRole("checkbox"));
  fireEvent.change(screen.getByLabelText("上传参考资料"), {
    target: { files: [new File(["test"], "flow.txt", { type: "text/plain" })] },
  });
  fireEvent.click(screen.getByRole("button", { name: "提交定制需求" }));
  await waitFor(() => expect(readers).toHaveLength(1));
  expect([...switchGuards].some((guard) => !guard())).toBe(true);
  view.unmount();
  readers[0].result = "data:text/plain;base64,dGVzdA==";
  readers[0].onload?.();
  await Promise.resolve();
  await Promise.resolve();
  expect(
    fetch.mock.calls.filter(
      (call: unknown[]) =>
        (call[1] as RequestInit | undefined)?.method === "POST",
    ),
  ).toHaveLength(0);
});
beforeEach(() => {
  sessionStorage.clear();
  vi.unstubAllGlobals();
  switchGuards.clear();
  navigation.push.mockReset();
  context.user.id = "actor";
  context.retry.mockReset().mockResolvedValue({user:context.user, effectiveOrganizationId:"org-a"});
  context.effectiveOrganization = { id: "org-a", name: "A企业" };
});
const mount = (
  mode: "official" | "mine" | "custom" | "submit" | "progress" | "admin",
  requestId?: string,
) => {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const content = (
    mode: Parameters<typeof ToolPage>[0]["mode"],
    requestId?: string,
  ) => (
    <QueryClientProvider client={client}>
      <ToolPage mode={mode} requestId={requestId} />
    </QueryClientProvider>
  );
  const view = render(content(mode, requestId));
  return {
    ...view,
    navigate: (
      mode: Parameters<typeof ToolPage>[0]["mode"],
      requestId?: string,
    ) => view.rerender(content(mode, requestId)),
  };
};
it("enables a real enterprise choice and rereads server state", async () => {
  let enabled = false;
  const fetch = vi.fn(async (_url: string, init?: RequestInit) => {
    if (init?.method === "PUT") {
      enabled = true;
      const h = new Headers(init.headers);
      return Response.json({
        commandId: h.get("Idempotency-Key"),
        operation: "activation",
        id: tool.id,
        revision: "1",
        committedAt: "2026-10-09T00:00:00Z",
      });
    }
    return Response.json({
      tools: [
        {
          ...tool,
          activation: enabled
            ? {
                toolId: tool.id,
                enabled: true,
                revision: "1",
                updatedAt: "2026-10-09T00:00:00Z",
              }
            : null,
        },
      ],
      canManage: true,
      canCustomize: true,
    });
  });
  vi.stubGlobal("fetch", fetch);
  mount("official");
  fireEvent.click(await screen.findByRole("button", { name: "立即启用" }));
  await screen.findByRole("button", { name: "已启用" });
  expect(
    fetch.mock.calls.some(
      (c) =>
        new Headers(c[1]?.headers).get("X-Expected-Organization-ID") ===
        "org-a",
    ),
  ).toBe(true);
});
it("specialists without enterprise membership record versioned progress", async () => {
  context.effectiveOrganization = null;
  const id = "aa1043df-c64c-499d-9c99-57598f7bff18",
    now = "2026-10-09T00:00:00Z";
  let updated = false;
  const writes: RequestInit[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      if (init?.method === "POST") {
        writes.push(init);
        updated = true;
        return Response.json({
          commandId: new Headers(init.headers).get("Idempotency-Key"),
          operation: "progress",
          id,
          revision: "2",
          committedAt: now,
        });
      }
      const record = {
        ...fullRequest,
        id,
        organizationId: "customer-org",
        kind: "DATA",
        title: "采购商品资料",
        description: "保存授权来源商品资料",
        stage: updated ? "EVALUATING" : "SUBMITTED",
        revision: updated ? "2" : "1",
        createdAt: now,
        updatedAt: now,
      };
      if (url.endsWith("/" + id))
        return Response.json({
          request: record,
          nextEventsBefore: "",
          events: [
            {
              revision: record.revision,
              stage: record.stage,
              note: updated ? "正在核实采集范围" : "需求已保存",
              occurredAt: now,
            },
          ],
        });
      return Response.json({
        items: [summary(record)],
        nextCursor: "",
      });
    }),
  );
  mount("admin");
  fireEvent.click(
    await screen.findByRole("button", { name: /采购商品资料.*待评估/ }),
  );
  fireEvent.change(await screen.findByLabelText("处理阶段"), {
    target: { value: "EVALUATING" },
  });
  fireEvent.change(screen.getByLabelText("真实处理进度 / 关闭原因"), {
    target: { value: "正在核实采集范围" },
  });
  // The textarea already contains the note; only the timeline proves it was saved.
  const storedNote = { selector: "li > p" };
  expect(screen.queryByText("正在核实采集范围", storedNote)).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "记录进度" }));
  await waitFor(() => expect(writes).toHaveLength(1));
  expect(await screen.findByText("正在核实采集范围", storedNote)).toBeVisible();
  expect(writes).toHaveLength(1);
  expect(new Headers(writes[0].headers).get("If-Match")).toBe('"1"');
  expect(new Headers(writes[0].headers).get("X-Expected-Organization-ID")).toBe(
    "",
  );
});
it("unknown response retains its original key through remount", async () => {
  const keys: string[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (_url: string, init?: RequestInit) => {
      if (init?.method === "PUT") {
        keys.push(new Headers(init.headers).get("Idempotency-Key")!);
        throw new Error("lost");
      }
      return Response.json({
        tools: [tool],
        canManage: true,
        canCustomize: true,
      });
    }),
  );
  const first = mount("official");
  fireEvent.click(await screen.findByRole("button", { name: "立即启用" }));
  await screen.findByRole("button", { name: "重试原操作" });
  first.unmount();
  mount("official");
  const retry = await screen.findByRole("button", { name: "重试原操作" });
  const summary = retry.closest('[role="status"]')!;
  for (const text of ["A企业", "启用", "商品采集插件", "可能", "不会安装"]) expect(summary).toHaveTextContent(text);
  expect(keys).toHaveLength(1);
  fireEvent.click(retry);
  await waitFor(() => expect(keys).toHaveLength(2));
  expect(keys[0]).toBe(keys[1]);
});

const retryName = { name: "重试原操作" };
const toolSlot = "resource.pending:" + JSON.stringify(["actor", "org-a", "tool-market", "enterprise"]);
const progressSlot = "resource.pending:" + JSON.stringify(["actor", "", "tool-market", "platform"]);
const requestId = "aa1043df-c64c-499d-9c99-57598f7bff18", now = "2026-10-09T00:00:00Z";

it("confirms the original disable from either list even after removal, gated by current authority", async () => {
  const writes: {path: string; body: unknown; key: string | null; version: string | null}[] = [];
  let allowed = true;
  const active = {...tool, activation:{toolId: tool.id, enabled:true, revision:"7", updatedAt:now}};
  vi.stubGlobal("fetch", vi.fn(async (path: string, init: RequestInit) => {
    if (init.method === "PUT") {
      const headers = new Headers(init.headers);
      writes.push({path, body:init.body, key:headers.get("Idempotency-Key"), version:headers.get("If-Match")});
      if (writes.length === 1) throw new Error("lost");
      return Response.json({commandId:writes[0].key, operation:"activation", id:tool.id, revision:"8", committedAt:now});
    }
    return Response.json({tools:path.endsWith("/mine") ? writes.length ? [] : [active] : [tool], canManage:allowed, canCustomize:true});
  }));
  const first = mount("mine");
  fireEvent.click(await screen.findByRole("button", {name:"从清单停用"}));
  await screen.findByRole("button", retryName);
  first.unmount();
  allowed = false;
  const denied = mount("official");
  await screen.findByRole("button", {name:"立即启用"});
  expect(screen.queryByRole("button", retryName)).not.toBeInTheDocument();
  denied.unmount();
  allowed = true;
  const page = mount("mine");
  await screen.findByText("当前企业尚未启用工具");
  const original = (await screen.findByRole("button", retryName)).closest('[role="status"]')!;
  for (const text of ["停用", "商品采集插件", "版本 7", "可能", "不会卸载"]) expect(original).toHaveTextContent(text);
  page.navigate("official");
  const retry = await screen.findByRole("button", retryName);
  expect(retry.closest('[role="status"]')).toHaveTextContent("停用");
  expect(writes).toHaveLength(1);
  fireEvent.click(retry);
  await waitFor(() => expect(writes).toHaveLength(2));
  expect(writes[0].version).toBe('"7"');
  expect(JSON.parse(String(writes[0].body))).toEqual({enabled:false});
  expect(writes[1]).toEqual(writes[0]);
  await waitFor(() => expect(sessionStorage.getItem(toolSlot)).toBeNull());
});

it("keeps a pending demand private on other pages and binds retry to its authorized form and exact files", async () => {
  const body = JSON.stringify({...fullDemand, title:"企业专属需求", kind:"OUTPUT", description:"原始说明", files:[{name:"sample.txt", data:btoa("private file")}]});
  const intent = {key: crypto.randomUUID(), path:"requests", absent:true, body};
  sessionStorage.setItem(toolSlot, JSON.stringify(await freezeToolIntent(toolSlot, intent)));
  const writes: RequestInit[] = [];
  let allowed = false;
  vi.stubGlobal("fetch", vi.fn(async (_path: string, init: RequestInit) => {
    if (init.method === "POST") {
      writes.push(init);
      return Response.json({commandId:intent.key, operation:"create", id:requestId, revision:"1", committedAt:now});
    }
    return Response.json({tools:[tool], canManage:true, canCustomize:allowed});
  }));
  const page = mount("official");
  await screen.findByRole("button", {name:"立即启用"});
  expect(screen.queryByRole("button", retryName)).not.toBeInTheDocument();
  expect(document.body).not.toHaveTextContent("企业专属需求");
  page.navigate("submit");
  await screen.findByText(/当前成员没有提交工具定制需求的权限/);
  expect(document.body).not.toHaveTextContent("企业专属需求");
  expect(screen.queryByRole("button", retryName)).not.toBeInTheDocument();
  page.unmount();
  allowed = true;
  context.user.id = "another";
  const other = mount("submit");
  await waitFor(() => expect(screen.getByRole("button", {name:"提交定制需求"})).toBeEnabled());
  expect(document.body).not.toHaveTextContent("企业专属需求");
  other.unmount();
  context.user.id = "actor";
  const form = mount("official");
  await screen.findByRole("link", {name:"返回提交需求页面"});
  expect(document.body).not.toHaveTextContent("企业专属需求");
  form.navigate("submit");
  const retry = await screen.findByRole("button", retryName);
  const original = retry.closest('[role="status"]')!;
  for (const text of ["A企业", "企业专属需求", "其他", "商品管理", "已同意", "1 份", "可能提交"]) expect(original).toHaveTextContent(text);
  for (const text of [fullDemand.contactName, fullDemand.contactMethod, btoa("private file")]) expect(original).not.toHaveTextContent(text);
  expect(screen.getByRole("checkbox")).not.toBeChecked();
  expect(writes).toHaveLength(0);
  fireEvent.click(retry);
  await waitFor(() => expect(navigation.push).toHaveBeenCalledWith("/workbench/tools/custom/progress?request="+requestId));
  expect(writes).toHaveLength(1);
  expect(writes[0].body).toBe(body);
  expect(new Headers(writes[0].headers).get("Idempotency-Key")).toBe(intent.key);
  expect(new Headers(writes[0].headers).get("If-None-Match")).toBe("*");
});

it("reveals a pending specialist note only after reading the matching request, even at a later final stage", async () => {
  context.effectiveOrganization = null;
  const path = "admin/requests/" + requestId + "/progress";
  const body = JSON.stringify({stage:"CLOSED", note:"人工确认终止"});
  const intent = {key:crypto.randomUUID(), path, revision:"3", body};
  sessionStorage.setItem(progressSlot, JSON.stringify(await freezeToolIntent(progressSlot, intent)));
  const a = {...fullRequest,id:requestId,organizationId:"customer-a",kind:"DATA",title:"原客户资料",description:"采集",stage:"CLOSED",revision:"4",createdAt:now,updatedAt:now};
  const b = {...a,id:crypto.randomUUID(),title:"其他客户",organizationId:"customer-b",stage:"SUBMITTED"};
  const reads = Promise.withResolvers<Response>();
  const writes: RequestInit[] = [];
  let denied = true;
  vi.stubGlobal("fetch", vi.fn(async (url: string, init: RequestInit) => {
    if (init.method === "POST") {
      expect(url).toBe("/api/tool-market/" + path);
      writes.push(init);
      if (writes.length === 1) return Response.json({code:"FORBIDDEN"}, {status:403});
      return Response.json({commandId:intent.key, operation:"progress", id:a.id, revision:"4", committedAt:now});
    }
    if (url.endsWith(a.id)) {
      if (denied) return Response.json({code:"FORBIDDEN"},{status:403});
      return writes.length ? Response.json({request:a,events:[],nextEventsBefore:""}) : reads.promise;
    }
    if (url.endsWith(b.id)) return Response.json({request:b,events:[],nextEventsBefore:""});
    return Response.json({items:[summary(b)], nextCursor:""});
  }));
  const wrong = mount("admin", b.id);
  await screen.findByLabelText("处理阶段");
  expect(screen.queryByRole("button", retryName)).not.toBeInTheDocument();
  expect(document.body).not.toHaveTextContent("人工确认终止");
  fireEvent.click(await screen.findByRole("button", {name:"查看原需求"}));
  await screen.findByText(/当前身份没有操作权限/);
  expect(screen.queryByRole("button", retryName)).not.toBeInTheDocument();
  expect(document.body).not.toHaveTextContent("人工确认终止");
  wrong.unmount();
  denied = false;
  mount("admin", a.id);
  await screen.findByText("正在读取原需求与进度");
  expect(screen.queryByRole("button", retryName)).not.toBeInTheDocument();
  reads.resolve(Response.json({request:a,events:[],nextEventsBefore:""}));
  const retry = await screen.findByRole("button", retryName);
  for (const text of ["customer-a", "原客户资料", "版本 3", "关闭", "人工确认终止", "可能"]) expect(retry.closest('[role="status"]')).toHaveTextContent(text);
  expect(writes).toHaveLength(0);
  fireEvent.click(retry);
  const confirm = await screen.findByRole("button", {name:"重新确认身份与权限"});
  expect(document.body).not.toHaveTextContent(/原客户资料|人工确认终止|customer-a/);
  expect(screen.queryByRole("button", retryName)).not.toBeInTheDocument();
  expect(sessionStorage.getItem(progressSlot)).toBeTruthy();
  denied = true;
  fireEvent.click(confirm);
  await screen.findByText(/当前身份没有操作权限/);
  expect(screen.queryByRole("button", retryName)).not.toBeInTheDocument();
  expect(document.body).not.toHaveTextContent("人工确认终止");
  expect(writes).toHaveLength(1);
  denied = false;
  // Re-open with a new response, including when the server already closed the request.
  const retryRead = await screen.findByRole("button", {name:"重新读取原需求"});
  fireEvent.click(retryRead);
  fireEvent.click(await screen.findByRole("button", retryName));
  await waitFor(() => expect(sessionStorage.getItem(progressSlot)).toBeNull());
  expect(writes).toHaveLength(2);
  for (const write of writes) {
    expect(write.body).toBe(body);
    expect(new Headers(write.headers).get("If-Match")).toBe('"3"');
    expect(new Headers(write.headers).get("Idempotency-Key")).toBe(intent.key);
  }
});

it.each([
  [401, "AUTHENTICATION_REQUIRED"], [403, "FORBIDDEN"],
  [409, "ORGANIZATION_CONTEXT_CHANGED"], [409, "IDENTITY_CONTEXT_CHANGED"],
] as const)("removes pending demand details after %s %s and rereads authority before offering retry", async (status, code) => {
  const intent = {key:crypto.randomUUID(),path:"requests",absent:true,
    body:JSON.stringify({...fullDemand, title:"未决名称", kind:"DATA", description:"未决说明"})};
  const original = JSON.stringify(await freezeToolIntent(toolSlot, intent));
  sessionStorage.setItem(toolSlot, original);
  let allowed = true, writes = 0;
  vi.stubGlobal("fetch", vi.fn(async (_url: string, init: RequestInit) => {
    if (init.method === "POST") {
      writes++;
      return Response.json({code}, {status});
    }
    return Response.json({tools:[tool], canManage:true, canCustomize:allowed});
  }));
  const page = mount("submit");
  fireEvent.click(await screen.findByRole("button", retryName));
  const confirm = await screen.findByRole("button", {name:"重新确认身份与权限"});
  expect(screen.queryByRole("button", retryName)).not.toBeInTheDocument();
  expect(document.body).not.toHaveTextContent("未决名称");
  expect(screen.queryByLabelText("手机或微信 *")).not.toBeInTheDocument();
  expect(sessionStorage.getItem(toolSlot)).toBe(original);
  allowed = false;
  fireEvent.click(confirm);
  await screen.findByText(/当前成员没有提交工具定制需求的权限/);
  expect(screen.queryByRole("button", retryName)).not.toBeInTheDocument();
  expect(document.body).not.toHaveTextContent("未决名称");
  page.unmount();
  allowed = true;
  mount("submit");
  await screen.findByRole("button", retryName);
  expect(writes).toBe(1);
  expect(sessionStorage.getItem(toolSlot)).toBe(original);
});

it("allows switching after an unknown outcome and retries only the restored original scope", async () => {
  const writes: { key: string; organization: string }[] = [];
  const lost = Promise.withResolvers<Response>();
  vi.stubGlobal(
    "fetch",
    vi.fn(async (_url: string, init?: RequestInit) => {
      if (init?.method === "PUT") {
        const headers = new Headers(init.headers);
        writes.push({
          key: headers.get("Idempotency-Key")!,
          organization: headers.get("X-Expected-Organization-ID")!,
        });
        if (writes.length === 1) return lost.promise;
        return Response.json({
          commandId: headers.get("Idempotency-Key"),
          operation: "activation",
          id: tool.id,
          revision: "1",
          committedAt: "2026-10-09T00:00:00Z",
        });
      }
      return Response.json({
        tools: [tool],
        canManage: true,
        canCustomize: true,
      });
    }),
  );
  const first = mount("official");
  fireEvent.click(await screen.findByRole("button", { name: "立即启用" }));
  await waitFor(() => expect(writes).toHaveLength(1));
  expect(switchGuards.size).toBeGreaterThan(0);
  expect(
    [...switchGuards].every((guard) => guard()),
    "in-flight dispatch must block switching",
  ).toBe(false);
  lost.reject(new Error("response lost"));
  await screen.findByRole("button", { name: "重试原操作" });
  await waitFor(() =>
    expect(
      [...switchGuards].every((guard) => guard()),
      "retained unknown intent must allow switching away",
    ).toBe(true),
  );
  first.unmount();
  context.effectiveOrganization = { id: "org-b", name: "B企业" };
  const second = mount("official");
  await screen.findByRole("button", { name: "立即启用" });
  expect(
    screen.queryByRole("button", { name: "重试原操作" }),
  ).not.toBeInTheDocument();
  expect(
    writes,
    "entering another enterprise must not replay the retained command",
  ).toHaveLength(1);
  second.unmount();
  context.effectiveOrganization = { id: "org-a", name: "A企业" };
  mount("official");
  fireEvent.click(await screen.findByRole("button", { name: "重试原操作" }));
  await waitFor(() => expect(writes).toHaveLength(2));
  expect(writes[1]).toEqual(writes[0]);
});
it("readonly members cannot enable the enterprise tool", async () => {
  vi.stubGlobal(
    "fetch",
    vi
      .fn()
      .mockResolvedValue(
        Response.json({ tools: [tool], canManage: false, canCustomize: false }),
      ),
  );
  mount("official");
  expect(
    await screen.findByRole("button", { name: "立即启用" }),
  ).toBeDisabled();
});
it("online-only enabled tools do not expose an unavailable local receiver", async () => {
  const activation = {
    toolId: tool.id,
    enabled: true,
    revision: "1",
    updatedAt: "2026-10-09T00:00:00Z",
  };
  vi.stubGlobal(
    "fetch",
    vi.fn().mockResolvedValue(
      Response.json({
        tools: [{ ...tool, activation, localCapture: false, download: false }],
        canManage: true,
        canCustomize: true,
      }),
    ),
  );
  mount("mine");
  await screen.findByRole("heading", { name: "商品采集插件" });
  expect(
    screen.queryByRole("link", { name: "打开插件接收页" }),
  ).not.toBeInTheDocument();
  expect(screen.getByText("本地接收入口未开放。")).toBeInTheDocument();
  expect(screen.getByRole("link", { name: "在线采集" })).toBeInTheDocument();
});
it("customization submission opens its persisted demand and progress", async () => {
  const id = "aa1043df-c64c-499d-9c99-57598f7bff18",
    now = "2026-10-09T00:00:00Z";
  let demand: { kind: string; title: string; description: string } | null =
    null;
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      if (init?.method === "POST") {
        demand = JSON.parse(String(init.body));
        return Response.json({
          commandId: new Headers(init.headers).get("Idempotency-Key"),
          operation: "create",
          id,
          revision: "1",
          committedAt: now,
        });
      }
      if (url.endsWith("/market"))
        return Response.json({
          tools: [tool],
          canManage: true,
          canCustomize: true,
        });
      const record = {
        ...fullRequest,
        id,
        organizationId: "org-a",
        kind: "DATA",
        title: "采购商品资料",
        description: "保存授权来源的商品资料",
        stage: "SUBMITTED",
        revision: "1",
        createdAt: now,
        updatedAt: now,
      };
      if (url.endsWith("/requests/" + id))
        return Response.json({
          request: record,
          nextEventsBefore: "",
          events: [
            {
              revision: "1",
              stage: "SUBMITTED",
              note: "需求已保存，待硕米专员评估",
              occurredAt: now,
            },
          ],
        });
      return Response.json({ items: [summary(record)], nextCursor: "" });
    }),
  );
  const view = mount("submit");
  await waitFor(() =>
    expect(screen.getByRole("button", { name: "提交定制需求" })).toBeEnabled(),
  );
  fireEvent.change(screen.getByLabelText("工具需求名称 *"), {
    target: { value: "采购商品资料" },
  });
  fireEvent.change(screen.getByLabelText("工具功能与执行规则 *"), {
    target: { value: "保存授权来源的商品资料" },
  });
  fireEvent.change(screen.getByLabelText("使用场景 *"), {
    target: { value: fullDemand.scenario },
  });
  fireEvent.change(screen.getByLabelText("联系人 *"), {
    target: { value: fullDemand.contactName },
  });
  fireEvent.change(screen.getByLabelText("手机或微信 *"), {
    target: { value: fullDemand.contactMethod },
  });
  expect(screen.getByRole("checkbox")).not.toBeChecked();
  fireEvent.submit(
    screen.getByRole("button", { name: "提交定制需求" }).closest("form")!,
  );
  expect(await screen.findByRole("alert")).toHaveTextContent("明确同意");
  expect(demand).toBeNull();
  fireEvent.click(screen.getByRole("checkbox"));
  fireEvent.click(screen.getByRole("button", { name: "提交定制需求" }));
  await waitFor(() =>
    expect(navigation.push).toHaveBeenCalledWith(
      "/workbench/tools/custom/progress?request=" + id,
    ),
  );
  view.navigate("progress", id);
  await screen.findByText("需求已保存，待硕米专员评估");
  expect(demand).toEqual({
    ...fullDemand,
    kind: "DATA",
    title: "采购商品资料",
    description: "保存授权来源的商品资料",
  });
});

it("loads earlier progress without losing current detail or its write revision", async () => {
  context.effectiveOrganization = null;
  const id = "aa1043df-c64c-499d-9c99-57598f7bff18";
  const record = {
    ...fullRequest,
    id,
    organizationId: "customer-org",
    kind: "DATA",
    title: "长历史需求",
    description: "保存授权来源商品资料",
    stage: "SUBMITTED",
    revision: "100",
    createdAt: "2026-10-09T00:00:00Z",
    updatedAt: "2026-10-09T00:00:00Z",
  };
  let failEarlier = true;
  let denyEarlier = false;
  const writes: RequestInit[] = [];
  const fetch = vi.fn(async (url: string, init?: RequestInit) => {
    if (init?.method === "POST") {
      writes.push(init);
      return Response.json({
        commandId: new Headers(init.headers).get("Idempotency-Key"),
        operation: "progress",
        id,
        revision: "101",
        committedAt: record.updatedAt,
      });
    }
    if (url.endsWith("/requests"))
      return Response.json({
        items: [summary(record)],
        nextCursor: "",
      });
    const earlier = url.endsWith("?eventsBefore=85");
    if (url.includes("?eventsBefore=") && denyEarlier)
      return Response.json({ code: "FORBIDDEN" }, { status: 403 });
    if (earlier && failEarlier) throw new Error("temporarily unavailable");
    return Response.json({
      request: record,
      nextEventsBefore: earlier ? "69" : "85",
      events: Array.from({ length: 16 }, (_, i) => {
        const revision = (earlier ? 69 : 85) + i;
        return {
          revision: String(revision),
          stage: "SUBMITTED",
          note: "进度记录 " + revision,
          occurredAt: record.updatedAt,
        };
      }),
    });
  });
  vi.stubGlobal("fetch", fetch);
  mount("admin");
  fireEvent.click(await screen.findByRole("button", { name: /长历史需求/ }));
  await screen.findByText("进度记录 100");
  expect(screen.queryByText("进度记录 84")).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "加载更早进度" }));
  await screen.findByText(/更早进度暂时无法读取/);
  expect(screen.getByText("进度记录 100")).toBeInTheDocument();
  failEarlier = false;
  fireEvent.click(screen.getByRole("button", { name: "加载更早进度" }));
  await screen.findByText("进度记录 84");
  const notes = screen
    .getAllByText(/^进度记录 /)
    .map((element) => element.textContent);
  expect(notes[0]).toBe("进度记录 69");
  expect(notes.at(-1)).toBe("进度记录 100");
  fireEvent.change(screen.getByLabelText("真实处理进度 / 关闭原因"), {
    target: { value: "新的进度说明" },
  });
  fireEvent.click(screen.getByRole("button", { name: "记录进度" }));
  await waitFor(() => expect(writes).toHaveLength(1));
  expect(new Headers(writes[0].headers).get("If-Match")).toBe('"100"');
  expect(
    fetch.mock.calls.some(([url]) => url.endsWith("?eventsBefore=85")),
  ).toBe(true);
  await waitFor(() =>
    expect(screen.getByLabelText("真实处理进度 / 关闭原因")).toHaveValue(""),
  );
  denyEarlier = true;
  fireEvent.click(screen.getByRole("button", { name: "加载更早进度" }));
  await screen.findByText("当前身份没有操作权限。");
  expect(screen.queryByText("进度记录 100")).not.toBeInTheDocument();
});

it.each([
  { localCapture: false, onlineCapture: false, download: false, status: "UNAVAILABLE", expected: ["未开放", "不可下载", "未开放"] },
  { localCapture: true, onlineCapture: false, download: false, status: "AVAILABLE", expected: ["入口已配置", "不可下载", "未开放"] },
  { localCapture: true, onlineCapture: false, download: true, status: "AVAILABLE", expected: ["入口已配置", "可下载", "未开放"] },
  { localCapture: false, onlineCapture: true, download: false, status: "AVAILABLE", expected: ["未开放", "不可下载", "入口已配置"] },
])("shows actual install facts in both official box and introduction: %j", async ({expected, ...capability}) => {
  Object.defineProperty(HTMLDialogElement.prototype, "showModal", {
    configurable: true, value: function (this: HTMLDialogElement) { this.open = true; },
  });
  Object.defineProperty(HTMLDialogElement.prototype, "close", {
    configurable: true, value: function (this: HTMLDialogElement) { this.open = false; },
  });
  const fetch = vi.fn(async () => Response.json({ tools: [{...tool, ...capability}], canManage: true, canCustomize: false }));
  vi.stubGlobal("fetch", fetch);
  mount("official");
  const trigger = await screen.findByRole("button", {name: "介绍"});
  const readFacts = (root: HTMLElement) => ["本地接收", "插件包下载", "在线采集"].map(label =>
    within(root).getByText(label, {selector: "dt"}).nextElementSibling?.textContent);
  expect(readFacts(screen.getByLabelText("采集配置状态"))).toEqual(expected);
  expect(screen.queryByText("已开放")).not.toBeInTheDocument();
  if (capability.status === "UNAVAILABLE") expect(screen.queryByRole("button", {name:"立即启用"})).not.toBeInTheDocument();
  fireEvent.click(trigger);
  const dialog = within(screen.getByRole("dialog",{name:"商品采集插件"}));
  expect(readFacts(dialog.getByLabelText("采集配置状态"))).toEqual(expected);
  expect(dialog.getByText(/不代表本机已安装插件或已验证采集/)).toBeVisible();
  expect(fetch).toHaveBeenCalledTimes(1);
});

it("does not advertise an installed plugin or link to a disabled online tool in an existing enterprise list",async()=>{
  const fetch=vi.fn(async()=>Response.json({tools:[{...tool,onlineCapture:false,download:false,
    activation:{toolId:tool.id,enabled:true,revision:"1",updatedAt:"2026-12-18T08:00:00Z"}}],canManage:true,canCustomize:true}));
  vi.stubGlobal("fetch",fetch);
  mount("mine");
  expect(await screen.findByText(/本地接收入口已配置，不代表浏览器已安装插件/)).toBeVisible();
  expect(screen.getByRole("button",{name:"当前安装未配置插件包"})).toBeDisabled();
  expect(screen.getByRole("button",{name:"当前安装未开放在线采集"})).toBeDisabled();
  expect(screen.queryByRole("link",{name:"在线采集"})).not.toBeInTheDocument();
  expect(screen.queryByText(/按实际成功采集数据条数扣除额度/)).not.toBeInTheDocument();
  expect(fetch).toHaveBeenCalledTimes(1);
});
