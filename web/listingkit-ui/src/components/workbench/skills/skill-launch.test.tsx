import { afterEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, renderHook, screen, waitFor } from "@testing-library/react";
import { useLaunchVersion } from "./skill-launch";
import { SkillPicker } from "./skill-picker";

const scope = { userId: "actor", organizationId: "org-a" };
const time = "2026-10-11T00:00:00Z";
const id = (n: number) => "11111111-1111-4111-8111-" + String(n).padStart(12, "0");
const selection = { skillId: id(100), version: 2, digest: "a".repeat(64) };
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

it.each(["product-title", "product-image"] as const)(
  "rechecks a selected %s version beyond 50 candidates at launch and confirmation",
  async (target) => {
    const row = (i: number) => ({
      skill: { id: id(i), owner: i === 100 ? { kind: "PLATFORM", id: "official" } : { kind: "ORGANIZATION", id: "org-a" },
        creator: "actor", headVersion: 3, revision: 3, createdAt: time, updatedAt: time },
      version: 2, state: "ENABLED", visibility: "SHARED", allowCopy: false, allowExport: false, createdAt: time,
      package: { name: "method-" + i, description: "整理", target, digest: selection.digest, files: null },
    });
    const items = Array.from({ length: 49 }, (_, i) => row(i + 1));
    items.push({ ...row(100), version: 3 });
    let enabled = true;
    const path = "/api/workbench/skills/organization/" + (target === "product-image" ? "image-candidates" : "candidates");
    const exact = path + "?skillId=" + selection.skillId + "&version=2&digest=" + selection.digest;
    const get = vi.fn(async (url: string, init: RequestInit) => {
      if ((init.method ?? "GET") !== "GET") throw Error("unexpected write");
      if (url === path) return Response.json({ items });
      if (url === exact) return Response.json({ items: enabled ? [row(100)] : [] });
      throw Error("unexpected candidate URL");
    });
    vi.stubGlobal("fetch", get);
    const { result } = renderHook(() => useLaunchVersion({ ...scope, target, selection }, scope));
    await waitFor(() => expect(result.current.version).toEqual(row(100)));
    const changed = vi.fn();
    render(<SkillPicker scope={scope} target={target} initialSelection={selection} onChange={changed} />);
    await waitFor(() => expect(changed).toHaveBeenLastCalledWith(selection, true));
    expect(screen.getByRole("combobox")).toHaveDisplayValue("method-100 · 官方 · v2");
    expect(screen.getByRole("option", { name: "method-100 · 官方 · v3" })).toBeEnabled();
    expect(get.mock.calls.filter(([url]) => url === exact)).toHaveLength(2);
    enabled = false;
    fireEvent.click(screen.getByRole("button", { name: "刷新技能版本" }));
    await screen.findByRole("alert");
    expect(changed).toHaveBeenLastCalledWith(selection, false);
    expect(screen.getByRole("combobox")).toHaveValue(selection.skillId + ":2");
  },
);
