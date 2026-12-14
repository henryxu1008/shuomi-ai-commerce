"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { z } from "zod";
import { Button } from "@/components/ui/button";
import type { MemberResourceScope } from "@/lib/api/member-resources";
import type { WorkbenchStore } from "@/lib/api/workbench-stores";

const pendingInstall = z.object({
  domain: z.string(),
  purpose: z.enum(["inventory", "inventory_channel","delivery_channel"]).optional(),
  attempt: z.uuid().optional(),
  version: z.number().int().min(1).optional(),
});

export function ShopifyConnection({store, scope, canWrite, onChanged}: {
  store: WorkbenchStore;
  scope: MemberResourceScope;
  canWrite: boolean;
  onChanged: () => Promise<unknown>;
}) {
  const [purpose, setPurpose] = useState("");
  const [working, setWorking] = useState(false);
  const [message, setMessage] = useState("");
  const issue = typeof window === "undefined" ? null : new URLSearchParams(window.location.search).get("shopify");
  const pending = useQuery({
    enabled: canWrite,
    queryKey: ["shopify-pairing", scope.expectedUserId, scope.expectedOrganizationId, store.id, issue === "selected"],
    queryFn: async ({signal}) => {
      const query = new URLSearchParams({ store: store.id });
      if (issue === "selected") query.set("flow", "selected");
      const response = await fetch("/api/shopify/pending?" + query, {signal, cache: "no-store"});
      if (!response.ok) return null;
      const result = pendingInstall.safeParse(await response.json());
      return result.success ? result.data : null;
    },
    retry: false,
    gcTime: 0,
  });
  async function run() {
    if (working) return;
    const selection = pending.data;
    const action = selection?.attempt ? "confirm-install" : selection ? "confirm" : "begin";
    const body = action === "begin" ? { store: store.id, version: store.version, purpose: purpose || undefined } : action === "confirm-install"
      ? { store: store.id, attempt: selection?.attempt, version: selection?.version } : { store: store.id };
    setWorking(true);
    setMessage("");
    try {
      const response = await fetch(`/api/shopify/${action}`, {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          "X-Expected-User-ID": scope.expectedUserId,
          "X-Expected-Organization-ID": scope.expectedOrganizationId,
        },
        body: JSON.stringify(body),
      });
      if (!response.ok) {
        setMessage(action === "begin" ? "暂时无法连接 Shopify，请稍后重试。" : "无法确认这次授权。请重新连接 Shopify。");
        return;
      }
      if (action === "begin") {
        const data = await response.json();
        if (typeof data.authorizationUrl !== "string") throw new Error("missing installation link");
        window.location.assign(data.authorizationUrl);
        return;
      }
      await onChanged();
      await pending.refetch();
      setMessage("Shopify 店铺已连接。");
    } catch {
      setMessage("暂时无法确认连接状态，请刷新后查看。");
    } finally {
      setWorking(false);
    }
  }
  return <div className="grid gap-3">
    <p>{store.connectionStatus === "connected"
      ? "Shopify 店铺已连接。"
      : store.connectionStatus === "unavailable"
        ? "暂时无法核实 Shopify 授权，请稍后刷新。"
        : "请由 Shopify 店主授权，然后回到这里确认店铺。"}</p>
    {issue === "owner" ? <p role="alert">请让具备商品管理权限的 Shopify 店主重新授权。</p> : null}
    {issue === "restart" ? <p role="alert">这次授权未完成，请重新连接 Shopify。</p> : null}
    {pending.data ? <p>请确认连接 Shopify 店铺 <strong>{pending.data.domain}</strong>。</p> : null}
    {canWrite && store.recordStatus === "active" ? <div>
      {!pending.data && <label className="mb-2 grid gap-1">连接用途
        <select className="w-full rounded border p-2" value={purpose} onChange={event => setPurpose(event.target.value)} disabled={working || pending.isPending}>
          <option value="">按原设置连接</option>
          <option value="inventory">创建草稿并设置首次库存</option>
          <option value="inventory_channel">设置首次库存和授权在线商店发布</option>
          <option value="delivery_channel">首次库存、配送检查与在线商店发布（需开放时段）</option>
        </select>
      </label>}
      {(pending.data ? pending.data.purpose : purpose) && <p className="mb-2 text-sm">
        请由店主授权读取地点和本次新商品的库存。只在创建草稿时设置库存。
        {(pending.data?.purpose??purpose)==="delivery_channel" ? "还会读取市场、配送设置和系列范围。仅在你单独确认后，将本次新草稿加入指定的已有系列。配送检查、调整系列和发布需要有效店铺服务，发布另行确认。" : null}
        {(pending.data?.purpose ?? purpose) === "inventory_channel" ? "还需在指定时段授权发布。实际发布另行确认，需有效店铺服务期。" : (pending.data?.purpose??purpose)==="inventory"?"本次连接不含发布授权。":null}
      </p>}
      <Button disabled={working || pending.isPending} onClick={() => void run()}>
        {pending.data ? "确认连接店铺" : store.connectionStatus === "connected" ? "重新连接 Shopify" : "连接 Shopify"}
      </Button>
    </div> : null}
    {message ? <p role="status">{message}</p> : null}
  </div>;
}
