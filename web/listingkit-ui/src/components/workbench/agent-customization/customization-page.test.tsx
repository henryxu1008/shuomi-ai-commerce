import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { webcrypto } from "node:crypto";
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { CustomizationPage } from "./customization-page";
import { freezeCustomization, forgetCustomization, restoreCustomization } from "./pending";
const ctx = vi.hoisted(() => ({ user: { id: "member" }, effectiveOrganization: { id: "org-a", name: "企业A" }, permissions: ["workbench.agent.read", "workbench.agent.use"], roles: ["listingkit_operator"], isLoading: false, isSwitching: false, error: null, blockingError: null, selectionRequired: false, retry: vi.fn() }));
vi.mock("@/components/providers/workbench-context-provider", () => ({ useWorkbenchContext: () => ctx }));
vi.mock("next/link", () => ({ default: ({ children, href, prefetch, ...props }: React.ComponentProps<"a"> & { prefetch?: boolean }) => {
    void prefetch;
    return <a href={href} {...props}>{children}</a>;
} }));
beforeEach(() => {
    vi.stubGlobal("crypto", webcrypto);
    ctx.retry.mockReset().mockResolvedValue({user: ctx.user, effectiveOrganizationId: "org-a", organizations: [{id: "org-a", permissions: ctx.permissions}]});
});
afterEach(() => { cleanup(); sessionStorage.clear(); vi.unstubAllGlobals(); ctx.user.id = "member"; ctx.effectiveOrganization = { id: "org-a", name: "企业A" }; ctx.permissions = ["workbench.agent.read", "workbench.agent.use"]; });
const id = "11111111-1111-4111-8111-111111111111";
const at = "2026-10-09T00:00:00Z";
it("marks the current customization page and offers the existing form and progress routes", () => {
    const fetch = vi.fn(async () => Response.json({ items: [], nextCursor: "" }));
    vi.stubGlobal("fetch", fetch);
    const page = render(<CustomizationPage mode="intro"/>);
    const nav = () => within(screen.getByRole("navigation", { name: "智能体定制页面" }));
    expect(nav().getByRole("link", { name: "定制介绍" })).toHaveAttribute("aria-current", "page");
    expect(nav().getByRole("link", { name: "提交需求" })).toHaveAttribute("href", "/workbench/agents/custom/new");
    page.rerender(<CustomizationPage mode="new"/>);
    expect(screen.getByRole("heading", { name: "提交定制需求", level: 1 })).toBeVisible();
    expect(within(screen.getByRole("navigation", { name: "面包屑" })).getByRole("link", { name: "智能体定制" }))
        .toHaveAttribute("href", "/workbench/agents/custom");
    expect(nav().getByRole("link", { name: "提交需求" })).toHaveAttribute("aria-current", "page");
    page.rerender(<CustomizationPage mode="progress"/>);
    expect(screen.getByRole("heading", { name: "定制进度", level: 1 })).toBeVisible();
    expect(within(screen.getByRole("navigation", { name: "面包屑" })).getByRole("link", { name: "智能体定制" }))
        .toHaveAttribute("href", "/workbench/agents/custom");
    expect(nav().getByRole("link", { name: "查看进度" })).toHaveAttribute("aria-current", "page");
});

it("keeps introduction and progress visible to readers while the direct form stays guarded", () => {
    ctx.permissions = ["workbench.agent.read"];
    const page = render(<CustomizationPage mode="intro"/>);
    const nav = within(screen.getByRole("navigation", { name: "智能体定制页面" }));
    expect(nav.getByRole("link", { name: "查看进度" })).toHaveAttribute("href", "/workbench/agents/custom/progress");
    expect(nav.queryByRole("link", { name: "提交需求" })).not.toBeInTheDocument();
    page.rerender(<CustomizationPage mode="new"/>);
    expect(screen.getByRole("heading", { name: "当前身份没有智能体定制权限" })).toBeVisible();
});

it("records offline confirmation before development without rewriting the proposal", async () => {
    const request = { id, organizationId: "org-a", createdBy: "member", input: { name: "需求", scenario: "场景", direction: "OTHER", description: "说明", contactName: "联系人", contactMethod: "test", consent: true }, stage: "PROPOSED", version: "3", proposal: "方案与报价", offlineConfirmation: "", consentVersion: "agent-customization-contact-v1", attachments: [], createdAt: at, updatedAt: at };
    const fetch = vi.fn().mockImplementation(async (_url: string, init: RequestInit) => {
        if (init.method === "POST") {
            const key = new Headers(init.headers).get("Idempotency-Key");
            return Response.json({ requestId: id, key, version: "4", stage: "DEVELOPING", at });
        }
        return Response.json(String(_url).endsWith(id) ? { request, events: [], nextEventVersion: "" } : { items: [request], nextCursor: "" });
    });
    vi.stubGlobal("fetch", fetch);
    render(<CustomizationPage mode="admin"/>);
    fireEvent.click(await screen.findByRole("button", { name: "查看需求" }));
    await screen.findByText("记录本次跟进");
    fireEvent.change(screen.getByLabelText("本次阶段"), { target: { value: "DEVELOPING" } });
    fireEvent.change(screen.getByLabelText("跟进说明 *"), { target: { value: "开始开发" } });
    fireEvent.change(screen.getByLabelText(/线下确认记录（/), { target: { value: "客户在线下确认方案与费用" } });
    fireEvent.click(screen.getByRole("button", { name: "保存跟进记录" }));
    await waitFor(() => expect(fetch.mock.calls.some(([, init]) => init.method === "POST")).toBe(true));
    const call = fetch.mock.calls.find(([, init]) => init.method === "POST")!;
    expect(JSON.parse(String(call[1].body))).toEqual({ stage: "DEVELOPING", note: "开始开发", offlineConfirmation: "客户在线下确认方案与费用" });
    expect(new Headers(call[1].headers).get("If-Match")).toBe('"3"');
});
function fill() { for (const [label, value] of [["需求名称 *", "标题需求"], ["主要使用场景 *", "商品维护"], ["希望智能体完成什么？*", "形成标题建议"], ["联系人 *", "测试联系人"], ["手机或微信 *", "test-contact"]])
    fireEvent.change(screen.getByLabelText(label), { target: { value } }); fireEvent.click(screen.getByLabelText("其他")); }
it("requires explicit consent and retains exact intent after unknown submission", async () => { const fetch = vi.fn().mockRejectedValue(new Error("lost")); vi.stubGlobal("fetch", fetch); render(<CustomizationPage mode="new"/>); fill(); expect(screen.getByLabelText(/我同意平台专员/)).not.toBeChecked(); fireEvent.click(screen.getByRole("button", { name: "提交定制需求" })); expect(fetch).not.toHaveBeenCalled(); fireEvent.click(screen.getByLabelText(/我同意平台专员/)); fireEvent.click(screen.getByRole("button", { name: "提交定制需求" })); await screen.findByText(/操作结果尚未确认/); const first = fetch.mock.calls[0][1]; fireEvent.click(screen.getByRole("button", { name: "核实同一次操作" })); await waitFor(() => expect(fetch).toHaveBeenCalledTimes(2)); expect(fetch.mock.calls[1][1].body).toBe(first.body); expect(new Headers(fetch.mock.calls[1][1].headers).get("Idempotency-Key")).toBe(new Headers(first.headers).get("Idempotency-Key")); });
it("restores an unknown request after leaving and returning without creating a new intent", async () => {
    const fetch = vi.fn().mockRejectedValue(new Error("lost"));
    vi.stubGlobal("fetch", fetch);
    const page = render(<CustomizationPage mode="new"/>);
    fill();
    const file = new File(["private sample bytes"], "参考.txt", { type: "text/plain" });
    fireEvent.change(screen.getByLabelText(/参考资料（选填/), { target: { files: [file] } });
    fireEvent.click(screen.getByLabelText(/我同意平台专员/));
    fireEvent.click(screen.getByRole("button", { name: "提交定制需求" }));
    await screen.findByText(/操作结果尚未确认/);
    const original = fetch.mock.calls[0][1];
    page.unmount();
    const reopened = render(<CustomizationPage mode="new"/>);
    expect(screen.getByRole("button", { name: "提交定制需求" })).toBeDisabled();
    expect(screen.getByLabelText(/我同意平台专员/)).not.toBeChecked();
    const summary = (await screen.findByRole("button", { name: "核实同一次操作" })).closest('[role="status"]')!;
    for (const text of ["企业A", "标题需求", "商品维护", "其他", "1 份", "已同意", "可能提交"]) {
        expect(summary).toHaveTextContent(text);
    }
    expect(summary).not.toHaveTextContent(/测试联系人|test-contact|private sample bytes/);
    expect(document.body).not.toHaveTextContent(JSON.parse(original.body).files[0].data);
    for (const update of [
        () => { ctx.user.id = "another"; },
        () => { ctx.user.id = "member"; ctx.effectiveOrganization = {id: "org-b", name: "企业B"}; },
        () => { ctx.effectiveOrganization = {id: "org-a", name: "企业A"}; ctx.permissions = ["workbench.agent.read"]; },
    ]) {
        update();
        reopened.rerender(<CustomizationPage mode="new"/>);
        expect(screen.queryByRole("button", { name: "核实同一次操作" })).not.toBeInTheDocument();
        expect(document.body).not.toHaveTextContent("标题需求");
    }
    ctx.permissions = ["workbench.agent.read", "workbench.agent.use"];
    reopened.rerender(<CustomizationPage mode="new"/>);
    expect(fetch).toHaveBeenCalledTimes(1);
    fireEvent.click(await screen.findByRole("button", { name: "核实同一次操作" }));
    await waitFor(() => expect(fetch).toHaveBeenCalledTimes(2));
    expect(fetch.mock.calls[1][1].body).toBe(original.body);
    expect(new Headers(fetch.mock.calls[1][1].headers).get("Idempotency-Key")).toBe(new Headers(original.headers).get("Idempotency-Key"));
});
const enterpriseSlot = "resource.pending:" + JSON.stringify(["member", "org-a", "agent-customization", "enterprise"]);
const delivery = { id, organizationId: "org-a", createdBy: "member", input: { name: "原客户需求", scenario: "场景", direction: "OTHER", description: "说明", contactName: "联系人", contactMethod: "test", consent: true }, stage: "DEVELOPING", version: "4", proposal: "原方案", offlineConfirmation: "已确认", consentVersion: "agent-customization-contact-v1", attachments: [], createdAt: at, updatedAt: at };
const second = { ...delivery, id: "22222222-2222-4222-8222-222222222222", organizationId: "org-b", input: {...delivery.input, name: "另一客户需求"} };
const retryName = { name: "核实同一次操作" };

it("never submits an unresolved enterprise request from an unrelated read-only detail", async () => {
    const record = await freezeCustomization(enterpriseSlot, { key: id, path: "", body: JSON.stringify({...delivery.input, name: "私人草稿"}) });
    sessionStorage.setItem(enterpriseSlot, JSON.stringify(record));
    const fetch = vi.fn(async (url: string) => Response.json(url.endsWith(id) ? { request: delivery, events: [], nextEventVersion: "" } : { items: [delivery], nextCursor: "" }));
    vi.stubGlobal("fetch", fetch);
    ctx.permissions = ["workbench.agent.read"];
    render(<CustomizationPage mode="progress"/>);
    fireEvent.click(await screen.findByRole("button", { name: "查看需求" }));
    await screen.findByText("原客户需求");
    expect(screen.queryByRole("button", retryName)).not.toBeInTheDocument();
    expect(document.body).not.toHaveTextContent("私人草稿");
    fireEvent.click(screen.getByRole("button", { name: "返回需求列表" }));
    await screen.findByRole("button", { name: "查看需求" });
    expect(sessionStorage.getItem(enterpriseSlot)).toBe(JSON.stringify(record));
});

it("retries private delivery only on its original authorized detail, including after version changes", async () => {
    const posts: {url: string; body: unknown; key: string | null; version: string | null}[] = [];
    let denied = false;
    vi.stubGlobal("fetch", vi.fn(async (url: string, init: RequestInit) => {
        if (init.method === "POST") {
            const headers = new Headers(init.headers);
            posts.push({url, body: init.body, key: headers.get("Idempotency-Key"), version: headers.get("If-Match")});
            if (posts.length === 1) throw new Error("lost");
            if (posts.length === 2) return Response.json({code:"CUSTOMIZATION_FORBIDDEN"}, {status:403});
            return Response.json({requestId: id, key: posts[0].key, stage: "DELIVERED", version: "5", at});
        }
        const request = [delivery, second].find(r => url.endsWith(r.id));
        if (!request) return Response.json({items: [delivery, second], nextCursor: ""});
        if (denied) return Response.json({code: "CUSTOMIZATION_FORBIDDEN"}, {status: 403});
        return Response.json({request: {...request, version: posts.length ? "5" : "4"}, events: [], nextEventVersion: ""});
    }));
    const open = async (index: number) => fireEvent.click((await screen.findAllByRole("button", { name: "查看需求" }))[index]);
    const page = render(<CustomizationPage mode="admin"/>);
    await open(0);
    fireEvent.change(await screen.findByLabelText("本次阶段"), {target: {value: "DELIVERED"}});
    fireEvent.change(screen.getByLabelText("跟进说明 *"), {target: {value: "专属交付记录"}});
    fireEvent.click(screen.getByLabelText(/交付平台草稿资料质检/));
    fireEvent.click(screen.getByRole("button", {name: "保存跟进记录"}));
    await screen.findByText(/操作结果尚未确认/);
    page.unmount();
    render(<CustomizationPage mode="admin"/>);
    await open(1);
    await screen.findByText("另一客户需求");
    expect(screen.queryByRole("button", retryName)).not.toBeInTheDocument();
    expect(document.body).not.toHaveTextContent(/原客户需求|专属交付记录/);
    expect(screen.getByRole("button", {name: "保存跟进记录"})).toBeDisabled();
    fireEvent.click(screen.getByRole("button", {name: "返回需求列表"}));
    denied = true;
    await open(0);
    await screen.findByRole("button", {name: "重新读取"});
    expect(screen.queryByRole("button", retryName)).not.toBeInTheDocument();
    expect(document.body).not.toHaveTextContent("专属交付记录");
    denied = false;
    fireEvent.click(screen.getByRole("button", {name: "重新读取"}));
    const retry = await screen.findByRole("button", retryName);
    const summary = retry.closest('[role="status"]')!;
    for (const text of ["org-a", "原客户需求", "专属交付记录", "交付使用", "质检智能体", "2.0.0", "版本 4", "可能"]) {
        expect(summary).toHaveTextContent(text);
    }
    expect(posts).toHaveLength(1);
    fireEvent.click(retry);
    await waitFor(() => expect(posts).toHaveLength(2));
    expect(posts[0].url).toContain("/" + id + "/progress");
    expect(posts[0].version).toBe('"4"');
    expect(posts[1]).toEqual(posts[0]);
    const confirm = await screen.findByRole("button", {name: "重新确认身份与权限"});
    expect(screen.queryByRole("button", retryName)).not.toBeInTheDocument();
    expect(document.body).not.toHaveTextContent(/专属交付记录|原客户需求|org-a/);
    expect(sessionStorage.length).toBe(1);
    denied = true;
    fireEvent.click(confirm);
    await screen.findByRole("button", {name: "重新读取"});
    expect(screen.queryByRole("button", retryName)).not.toBeInTheDocument();
    expect(document.body).not.toHaveTextContent("专属交付记录");
    denied = false;
    fireEvent.click(screen.getByRole("button", {name: "重新读取"}));
    fireEvent.click(await screen.findByRole("button", retryName));
    await waitFor(() => expect(sessionStorage.length).toBe(0));
    expect(posts[2]).toEqual(posts[0]);
});

it.each([
    [401, "AUTHENTICATION_REQUIRED"], [403, "CUSTOMIZATION_FORBIDDEN"],
    [409, "ORGANIZATION_CONTEXT_CHANGED"], [409, "IDENTITY_CONTEXT_CHANGED"],
] as const)("hides enterprise inputs and requires fresh authority after %s %s", async (status, code) => {
    const fetch = vi.fn().mockRejectedValueOnce(new Error("lost"))
        .mockResolvedValueOnce(Response.json({code}, {status}));
    vi.stubGlobal("fetch", fetch);
    render(<CustomizationPage mode="new"/>);
    fill();
    fireEvent.click(screen.getByLabelText(/我同意平台专员/));
    fireEvent.click(screen.getByRole("button", {name:"提交定制需求"}));
    const retry = await screen.findByRole("button", retryName);
    const saved = sessionStorage.getItem(enterpriseSlot);
    fireEvent.click(retry);
    const confirm = await screen.findByRole("button", {name:"重新确认身份与权限"});
    expect(document.body).not.toHaveTextContent(/标题需求|测试联系人/);
    expect(screen.queryByLabelText("手机或微信 *")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", retryName)).not.toBeInTheDocument();
    expect(sessionStorage.getItem(enterpriseSlot)).toBe(saved);
    ctx.retry.mockResolvedValueOnce(null);
    await act(async () => fireEvent.click(confirm));
    expect(screen.queryByRole("button", retryName)).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", {name:"重新确认身份与权限"}));
    await screen.findByRole("button", retryName);
    expect(fetch).toHaveBeenCalledTimes(2);
    expect(sessionStorage.getItem(enterpriseSlot)).toBe(saved);
});

it("does not clear another pending operation when an older rejection arrives", async () => {
    let finish!: (response: Response) => void;
    const fetch = vi.fn(() => new Promise<Response>(resolve => { finish = resolve; }));
    vi.stubGlobal("fetch", fetch);
    render(<CustomizationPage mode="new"/>);
    fill();
    fireEvent.click(screen.getByLabelText(/我同意平台专员/));
    fireEvent.click(screen.getByRole("button", {name: "提交定制需求"}));
    await waitFor(() => expect(fetch).toHaveBeenCalledOnce());
    const replacement = await freezeCustomization(enterpriseSlot, {key: id, path: "", body: JSON.stringify(delivery.input)});
    sessionStorage.setItem(enterpriseSlot, JSON.stringify(replacement));
    await act(async () => finish(Response.json({code: "CUSTOMIZATION_INVALID"}, {status: 400})));
    expect(sessionStorage.getItem(enterpriseSlot)).toBe(JSON.stringify(replacement));
    expect(screen.getByRole("button", { name: "提交定制需求" })).toBeDisabled();
});

it("does not reveal a rejected request when the workbench still has a cached grant on return", async () => {
    const fetch = vi.fn().mockResolvedValueOnce(Response.json({code:"CUSTOMIZATION_FORBIDDEN"}, {status:403}));
    vi.stubGlobal("fetch", fetch);
    const page = render(<CustomizationPage mode="new"/>);
    fill();
    fireEvent.click(screen.getByLabelText(/我同意平台专员/));
    fireEvent.click(screen.getByRole("button", {name:"提交定制需求"}));
    await screen.findByRole("button", {name:"重新确认身份与权限"});
    const marker = sessionStorage.getItem(enterpriseSlot);
    page.rerender(<CustomizationPage mode="intro"/>);
    const fresh = Promise.withResolvers<unknown>();
    ctx.retry.mockReturnValueOnce(fresh.promise);
    page.rerender(<CustomizationPage mode="new"/>);
    expect(screen.queryByRole("button", retryName)).not.toBeInTheDocument();
    expect(document.body).not.toHaveTextContent("标题需求");
    await act(async () => fresh.resolve({user:ctx.user,effectiveOrganizationId:"org-a",organizations:[{id:"org-a",permissions:["workbench.agent.read"]}]}));
    expect(document.body).not.toHaveTextContent("标题需求");
    expect(screen.queryByRole("button", retryName)).not.toBeInTheDocument();
    expect(sessionStorage.getItem(enterpriseSlot)).toBe(marker);
    fireEvent.click(await screen.findByRole("button", {name:"重新确认身份与权限"}));
    expect((await screen.findByRole("button", retryName)).closest('[role="status"]')).toHaveTextContent("标题需求");
    expect(fetch).toHaveBeenCalledTimes(1);
});

it("fails closed without exposing an invalid stored contact consent", async () => {
    const record = await freezeCustomization(enterpriseSlot, {key: id, path: "", body: JSON.stringify(delivery.input)});
    sessionStorage.setItem(enterpriseSlot, JSON.stringify({...record, body: JSON.stringify({...delivery.input, consent: false})}));
    render(<CustomizationPage mode="new"/>);
    expect(screen.getByRole("button", { name: "提交定制需求" })).toBeDisabled();
    expect(screen.queryByRole("button", retryName)).not.toBeInTheDocument();
    expect(document.body).not.toHaveTextContent("原客户需求");
});
it("keeps an unresolved marker locked if large attachment bytes cannot be recovered", async () => {
    const storageKey = 'resource.pending:' + JSON.stringify(["member", "org-a", "agent-customization", "enterprise"]), key = "22222222-2222-4222-8222-222222222222";
    const body = JSON.stringify({ name: "需求", scenario: "场景", direction: "OTHER", description: "说明", contactName: "联系人", contactMethod: "test", consent: true, files: [{ name: "参考.txt", data: Buffer.from("x".repeat(150000)).toString("base64") }] });
    const record = await freezeCustomization(storageKey, { key, body, path: "" });
    expect(record.body).toBeUndefined();
    expect(restoreCustomization(storageKey, record)?.body).toBe(body);
    sessionStorage.setItem(storageKey, JSON.stringify(record));
    forgetCustomization(storageKey, key);
    const fetch = vi.fn();
    vi.stubGlobal("fetch", fetch);
    render(<CustomizationPage mode="new"/>);
    await screen.findByText(/附件载荷已无法恢复/);
    expect(screen.getByRole("button", { name: "提交定制需求" })).toBeDisabled();
    expect(screen.queryByRole("button", { name: "核实同一次操作" })).not.toBeInTheDocument();
    expect(fetch).not.toHaveBeenCalled();
});
it("releases a known 412 rejection so the specialist can read and confirm a new version", async () => {
    const request = { id, organizationId: "org-a", createdBy: "member", input: { name: "需求", scenario: "场景", direction: "OTHER", description: "说明", contactName: "联系人", contactMethod: "test", consent: true }, stage: "SUBMITTED", version: "1", proposal: "", offlineConfirmation: "", consentVersion: "agent-customization-contact-v1", attachments: [], createdAt: at, updatedAt: at };
    let posts = 0;
    const fetch = vi.fn().mockImplementation(async (url: string, init: RequestInit) => { if (init.method === "POST") {
        posts++;
        if (posts === 1) {
            request.stage = "EVALUATING";
            request.version = "2";
            return Response.json({ code: "CUSTOMIZATION_REVISION_MISMATCH" }, { status: 412 });
        }
        return Response.json({ requestId: id, key: new Headers(init.headers).get("Idempotency-Key"), version: "3", stage: "PROPOSED", at });
    } return Response.json(url.endsWith(id) ? { request, events: [], nextEventVersion: "" } : { items: [request], nextCursor: "" }); });
    vi.stubGlobal("fetch", fetch);
    render(<CustomizationPage mode="admin"/>);
    fireEvent.click(await screen.findByRole("button", { name: "查看需求" }));
    await screen.findByText("记录本次跟进");
    fireEvent.change(screen.getByLabelText("本次阶段"), { target: { value: "EVALUATING" } });
    fireEvent.change(screen.getByLabelText("跟进说明 *"), { target: { value: "评估" } });
    fireEvent.click(screen.getByRole("button", { name: "保存跟进记录" }));
    await screen.findByText(/进度已被更新/);
    expect(screen.getByRole("button", { name: "保存跟进记录" })).not.toBeDisabled();
    fireEvent.click(screen.getByRole("button", { name: "刷新进度" }));
    await waitFor(() => expect(screen.getByLabelText("本次阶段")).toHaveValue("EVALUATING"));
    fireEvent.change(screen.getByLabelText("本次阶段"), { target: { value: "PROPOSED" } });
    fireEvent.change(screen.getByLabelText("跟进说明 *"), { target: { value: "提交方案" } });
    fireEvent.change(screen.getByLabelText(/方案与报价（/), { target: { value: "方案报价" } });
    fireEvent.click(screen.getByRole("button", { name: "保存跟进记录" }));
    await waitFor(() => expect(posts).toBe(2));
    const calls = fetch.mock.calls.filter(([, init]) => init.method === "POST");
    expect(new Headers(calls[1][1].headers).get("If-Match")).toBe('"2"');
    expect(new Headers(calls[1][1].headers).get("Idempotency-Key")).not.toBe(new Headers(calls[0][1].headers).get("Idempotency-Key"));
});
it("does not invent progress from an empty persisted list", async () => { vi.stubGlobal("fetch", vi.fn().mockResolvedValue(Response.json({ items: [], nextCursor: "" }))); render(<CustomizationPage mode="progress"/>); await screen.findByText("当前企业暂无定制需求"); expect(screen.queryByText(/98%|126|运行中/)).not.toBeInTheDocument(); });
it("drops a late enterprise A response after switching to B", async () => { let finish: (v: Response) => void = () => { }; const fetch = vi.fn().mockImplementationOnce(() => new Promise<Response>(resolve => { finish = resolve; })).mockResolvedValue(Response.json({ items: [], nextCursor: "" })); vi.stubGlobal("fetch", fetch); const page = render(<CustomizationPage mode="progress"/>); ctx.effectiveOrganization = { id: "org-b", name: "企业B" }; page.rerender(<CustomizationPage mode="progress"/>); await screen.findByText("当前企业暂无定制需求"); await act(async () => finish(Response.json({ items: [], nextCursor: "" }))); expect(screen.getByText(/企业B/)).toBeInTheDocument(); expect(screen.queryByText(/企业A/)).not.toBeInTheDocument(); });
