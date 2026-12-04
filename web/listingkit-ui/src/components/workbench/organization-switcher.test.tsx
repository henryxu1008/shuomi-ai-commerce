import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";

import { WorkbenchContextProvider } from "@/components/providers/workbench-context-provider";
import { OrganizationSwitcher } from "@/components/workbench/organization-switcher";

const MULTI_ORG_CONTEXT = {
  user: { id: "user-1" },
  homeOrganizationId: "org-a",
  effectiveOrganizationId: "org-a",
  selectionRequired: false,
  organizations: [
    { id: "org-a", name: "硕米科技", roles: ["role-a"], permissions: [] },
    { id: "org-b", name: "星海贸易", roles: ["role-b"], permissions: [] },
  ],
};

function renderSwitcher() {
  const queryClient = new QueryClient({
    defaultOptions: {
      queries: { retry: false },
      mutations: { retry: false },
    },
  });
  render(
    <QueryClientProvider client={queryClient}>
      <WorkbenchContextProvider>
        <OrganizationSwitcher />
      </WorkbenchContextProvider>
    </QueryClientProvider>,
  );
}

describe("OrganizationSwitcher", () => {
  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it("renders one accessible Organization as a non-interactive global label", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn<typeof fetch>().mockResolvedValue(
        Response.json({
          ...MULTI_ORG_CONTEXT,
          organizations: [MULTI_ORG_CONTEXT.organizations[0]],
        }),
      ),
    );

    renderSwitcher();

    expect(await screen.findByText("硕米科技")).toBeInTheDocument();
    expect(screen.getByText("当前企业")).toBeInTheDocument();
    expect(screen.queryByRole("searchbox")).not.toBeInTheDocument();
  });

  it("filters available enterprises and confirms only a visible, selected enterprise", async () => {
    let resolveSwitch!: (response: Response) => void;
    const switchResponse = new Promise<Response>((resolve) => {
      resolveSwitch = resolve;
    });
    const fetchMock = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(Response.json(MULTI_ORG_CONTEXT))
      .mockReturnValueOnce(switchResponse);
    vi.stubGlobal("fetch", fetchMock);
    const user = userEvent.setup();

    renderSwitcher();
    const search = await screen.findByRole("searchbox", { name: "搜索企业" });
    expect(screen.getByRole("radio", { name: /硕米科技/ })).toBeChecked();
    expect(screen.getAllByText("使用中")).toHaveLength(2);

    const confirm = screen.getByRole("button", { name: "确认切换" });
    expect(confirm).toBeDisabled();
    await user.type(search, "星海");
    expect(screen.queryByRole("radio", { name: /硕米科技/ })).not.toBeInTheDocument();
    expect(screen.getByText("硕米科技")).toBeVisible();
    await user.click(screen.getByRole("radio", { name: /星海贸易/ }));
    expect(confirm).toBeEnabled();

    await user.clear(search);
    await user.type(search, "没有匹配的企业");
    expect(screen.getByText("没有找到匹配的企业")).toBeVisible();
    expect(confirm).toBeDisabled();

    await user.clear(search);
    expect(screen.getByRole("radio", { name: /星海贸易/ })).toBeChecked();
    expect(fetchMock).toHaveBeenCalledTimes(1);
    await user.click(confirm);

    expect(search).toBeDisabled();
    expect(screen.getByRole("radio", { name: /星海贸易/ })).toBeDisabled();
    resolveSwitch(
      Response.json({ ...MULTI_ORG_CONTEXT, effectiveOrganizationId: "org-b" }),
    );
    expect(await screen.findByRole("radio", { name: /星海贸易.*使用中/ })).toBeChecked();
    expect(fetchMock).toHaveBeenLastCalledWith(
      "/api/workbench/context/effective-organization",
      expect.objectContaining({ method: "PUT", body: JSON.stringify({ organizationId: "org-b" }) }),
    );
  });

  it("shows a non-selected prompt when Organization selection is required", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn<typeof fetch>().mockResolvedValue(
        Response.json({
          ...MULTI_ORG_CONTEXT,
          effectiveOrganizationId: null,
          selectionRequired: true,
        }),
      ),
    );

    renderSwitcher();

    expect(await screen.findByText("尚未选择企业")).toBeVisible();
    expect(screen.getByRole("radio", { name: /硕米科技/ })).not.toBeChecked();
    expect(screen.getByRole("radio", { name: /星海贸易/ })).not.toBeChecked();
    expect(screen.getByRole("button", { name: "确认切换" })).toBeDisabled();
  });

  it("announces a stable-code-based access error after a rejected switch", async () => {
    vi.stubGlobal(
      "fetch",
      vi
        .fn<typeof fetch>()
        .mockResolvedValueOnce(Response.json(MULTI_ORG_CONTEXT))
        .mockResolvedValueOnce(
          Response.json(
            {
              code: "ORGANIZATION_ACCESS_DENIED",
              message: "raw backend text must not be required",
              requestId: "req-denied",
              fieldErrors: [],
            },
            { status: 403 },
          ),
        ),
    );

    renderSwitcher();
    await userEvent.click(await screen.findByRole("radio", { name: /星海贸易/ }));
    await userEvent.click(screen.getByRole("button", { name: "确认切换" }));

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "你没有访问所选企业的权限",
    );
    expect(screen.queryByText(/raw backend text/)).not.toBeInTheDocument();
  });
});
