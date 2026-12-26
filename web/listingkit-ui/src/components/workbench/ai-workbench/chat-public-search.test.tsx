import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, it, expect, vi } from "vitest";
import { ChatPublicSearch } from "./chat-public-search";

afterEach(() => {
  sessionStorage.clear();
  vi.unstubAllGlobals();
});

it.each(["held", "claimed", "failure", "hidden", "wrong key", "other member", "missing"])(
  "only offers to abandon a search on the latest confirmed miss (%s)", async status => {
    const scope = { userId: "abc", organizationId: "org" };
    const member = "mem", id = "13759951-63b5-46e0-a10f-2ee21a0084a0", sent: string[] = [];
    const base = { organizationId: scope.organizationId, actorId: scope.userId, memberId: member, conversationId: id };
    const option = { source: "owned", name: "Brave", available: true, limit: 100, preview: "a".repeat(64) };
    const lookup = Promise.withResolvers<Response>();
    let checks = 0;
    vi.stubGlobal("fetch", vi.fn(async (path: string, init: RequestInit) => {
      if (init.method === "POST") {
        sent.push(new Headers(init.headers).get("Idempotency-Key")!);
        throw new Error("transport lost");
      }
      if (path.endsWith(id)) return Response.json({ ...base, option, result: [] });
      if (path.endsWith(sent[0])) return ++checks === 1
        ? Response.json({ ...base, result: { key: sent[0], missing: true } }) : lookup.promise;
      throw new Error("unexpected URL");
    }));
    const client = new QueryClient();
    render(<QueryClientProvider client={client}><ChatPublicSearch scope={scope} member={member} id={id} canUse /></QueryClientProvider>);
    fireEvent.click(await screen.findByRole("button", { name: "查公开资料" }));
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "table" } });
    fireEvent.click(screen.getByRole("button", { name: "确认搜索" }));
    await screen.findByText(/本次搜索结果待核实/);
    const check = screen.getByRole("button", { name: "查看原请求" });
    fireEvent.click(check);
    await screen.findByRole("button", { name: "放弃核对" });
    fireEvent.click(check);
    await waitFor(() => expect(checks).toBe(2));
    expect(screen.queryByRole("button", { name: "放弃核对" })).toBeNull();
    const row = { key: status === "wrong key" ? id : sent[0], query: "table", source: "owned",
      status: status === "wrong key" ? "complete" : status, startedAt: new Date().toISOString(), usage: null };
    lookup.resolve(status === "hidden" || status === "failure"
      ? Response.json({ code: "NOT_FOUND" }, { status: status === "hidden" ? 404 : 503 })
      : status === "missing" || status === "other member"
        ? Response.json({ ...base, memberId: status === "missing" ? member : "other", result: { key: sent[0], missing: true } })
        : Response.json({ ...base, result: row }));
    const confirm = screen.getByRole("button", { name: "确认搜索" });
    if (status === "missing") {
      fireEvent.click(await screen.findByRole("button", { name: "放弃核对" }));
      await waitFor(() => expect(confirm).toBeEnabled());
    } else {
      await screen.findByText(status === "held" ? "正在准备搜索" : status === "claimed" ? "正在核对搜索结果" : /暂时无法确认原请求/);
      expect(screen.queryByRole("button", { name: "放弃核对" })).toBeNull();
      expect(confirm).toBeDisabled();
      fireEvent.click(confirm);
    }
    expect(sent).toHaveLength(1);
    client.clear();
  },
);
