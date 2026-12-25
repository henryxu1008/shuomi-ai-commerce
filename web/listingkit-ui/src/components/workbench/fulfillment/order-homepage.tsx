"use client";
import Link from "next/link";
import { useQuery } from "@tanstack/react-query";
import { z } from "zod";
import { useWorkbenchContext } from "@/components/providers/workbench-context-provider";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { getWorkbenchStore } from "@/lib/api/workbench-stores";
import { fulfillmentCapabilities, fulfillmentNeedsConfiguration, fulfillmentDetail, fulfillmentRequest, type FulfillmentScope } from "@/lib/api/fulfillment";
import type { OrderBusinessCase } from "@/lib/contracts/order-business-case";
import { findConsoleRoute } from "@/lib/workbench/console-navigation";
import { ConsolePage, ConsoleState } from "../console/console-page";
import { PrimaryIntroduction } from "../console/primary-introduction";
import styles from "../console/primary-introduction.module.css";
import fulfillmentStyles from "./fulfillment.module.css";

export function OrderHomepage({ businessCase }: { businessCase?: OrderBusinessCase }) {
  const context = useWorkbenchContext();
  const organizationId = context.effectiveOrganization?.id ?? "";
  const userId = context.user?.id ?? "";
  const permissions = context.permissions ?? [];
  const readable = permissions.includes("workbench.fulfillment.read");
  const ready = !!organizationId && !!userId && !context.isLoading && !context.isSwitching && !context.selectionRequired && !context.error && !context.blockingError;
  const canReadRecords = ready && context.storeObservationsAvailable
    && permissions.includes("workbench.store.read") && permissions.includes("workbench.store.orders.read");
  const scope = { organizationId, userId };
  const capabilities = useQuery({
    queryKey: ["orders-home", organizationId, userId, context.permissions],
    enabled: ready && readable,
    queryFn: ({ signal }) => fulfillmentRequest(scope, "capabilities", fulfillmentCapabilities, signal),
    retry: false,
    refetchOnMount: "always",
  });
  const current = ready && readable && capabilities.isSuccess && capabilities.isFetchedAfterMount && !capabilities.isFetching ? capabilities.data : undefined;
  const available = current?.available === true;
  const needsSetup = fulfillmentNeedsConfiguration(current);
  const recordsAction = canReadRecords ? (
    <Button asChild variant={available ? "outline" : "default"}>
      <Link href="/workbench/store-orders/records" prefetch={false}>平台订单记录</Link>
    </Button>
  ) : undefined;

  if (available) {
    return (
      <PrimaryIntroduction kind="orders" actions={recordsAction}>
        {businessCase?.organizationId === organizationId
          ? <SavedCase key={`${organizationId}:${userId}`} reference={businessCase} scope={scope} />
          : null}
      </PrimaryIntroduction>
    );
  }

  return (
    <ConsolePage layout="overview" title={needsSetup ? "履约管理 · 待配置" : "订单履约"} breadcrumbs={findConsoleRoute("/workbench/store-orders")?.trail}>
      {recordsAction ? (
        <Card className={fulfillmentStyles.recordsEntry} role="region" aria-labelledby="available-order-records">
          <div>
            <h2 id="available-order-records">平台订单记录</h2>
            <p>查看已保存的平台订单、商品和物流记录。</p>
          </div>
          {recordsAction}
        </Card>
      ) : null}
      {context.isLoading || context.isSwitching ? <ConsoleState kind="loading" title="正在确认当前企业…" />
        : !ready ? <ConsoleState kind="unavailable" title="请先确认当前企业" />
        : !readable ? <ConsoleState kind="unavailable" title="当前成员没有办理订单履约的权限" />
        : capabilities.isPending || capabilities.isFetching ? <ConsoleState kind="loading" title="正在确认订单履约是否可用…" />
        : capabilities.isError ? <ConsoleState kind="error" title="暂时无法确认订单履约是否可用">
            <Button variant="outline" onClick={() => void capabilities.refetch()}>重试</Button>
          </ConsoleState>
        : needsSetup ? <ConsoleState kind="unavailable" title="履约服务尚未接入"><p>请管理员配置企业独立的 ERPNext HTTPS 站点及 API，并接入具有相应履约权限的正式店铺应用。当前不开放采购、收货、发货及面单操作。</p></ConsoleState>
        : <ConsoleState kind="unavailable" title="当前环境未开放订单履约" />}
    </ConsolePage>
  );
}

function caseLink(reference: OrderBusinessCase, step: string) {
  return `/workbench/store-orders/fulfill?${new URLSearchParams({ storeId: reference.storeId, sourceId: reference.sourceId, kind: reference.kind, step })}`;
}

function SavedCase({ reference, scope }: { reference: OrderBusinessCase; scope: FulfillmentScope }) {
  const query = useQuery({
    queryKey: ["order-business-case", scope.organizationId, scope.userId, reference.storeId, reference.kind, reference.sourceId],
    retry: false,
    queryFn: async ({ signal }) => {
      // Use the normal Store owner first, including live connection observation.
      const store = await getWorkbenchStore(reference.storeId, scope.organizationId);
      signal.throwIfAborted();
      const read = <T,>(action: "find_demand" | "details", payload: Record<string, unknown>, schema: z.ZodType<T>) => fulfillmentRequest(scope, {
        store: reference.storeId, kind: reference.kind, source_id: reference.sourceId,
        operation_id: crypto.randomUUID(), action, payload,
      }, schema, signal);
      const found = await read("find_demand", {}, z.object({ demand: z.string().nullable() }).strict());
      if (!found.demand) return { store, detail: null };
      const detail = await read("details", { demand: found.demand }, fulfillmentDetail);
      return { store, detail };
    },
  });
  if (query.isPending) return <ConsoleState kind="loading" title="正在读取业务案例…" />;
  if (query.isError) return <ConsoleState kind="error" title="业务案例暂时无法读取"><p>未能核对当前权限或原生单据。已保存的事实不会因此重新创建。</p><Button variant="outline" onClick={() => void query.refetch()}>重新读取案例</Button></ConsoleState>;
  const { store, detail } = query.data;
  if (!detail) return <ConsoleState kind="unavailable" title="业务案例尚未准备"><p>当前原单没有已保存的履约需求。</p></ConsoleState>;
  const quantity = detail.lines.reduce((sum, line) => sum + line.qty, 0);
  const reserved = detail.lines.reduce((sum, line) => sum + line.reserved_qty, 0);
  const handed = detail.lines.reduce((sum, line) => sum + line.delivered_qty, 0);
  return <Card className={styles.caseSummary} role="region" aria-label="当前业务案例">
    <div>
      <header><p>合成业务案例 · {reference.kind === "platform_supply" ? "原授权供应商备货，销售市场未知" : "消费者订单自发货"}</p><h2>{reference.title}</h2></header>
      <p>原需求 {detail.name} · 需求 {quantity} 件 · 当前预留 {reserved} 件 · 已移交 {handed} 件</p>
      {detail.purchases.map(purchase => {
        const ordered = purchase.lines.reduce((sum, line) => sum + line.qty, 0);
        const accepted = purchase.has_more_receipts ? null : purchase.receipts.reduce((sum, receipt) => sum + receipt.lines.filter(line => purchase.lines.some(original => original.line === line.purchase_line)).reduce((total, line) => total + line.accepted_qty, 0), 0);
        return <div key={purchase.name} className={styles.caseFacts}>
          <strong>{purchase.name}</strong>
          {accepted === null ? <p>合格收货数量需翻页核对</p> : <><p>采购 {ordered} 件 · 合格收货 {accepted} 件</p><p>尚未合格收货 {Math.max(0, ordered - accepted)} 件</p></>}
          <p>累计到货 {purchase.lines.reduce((sum, line) => sum + line.received_qty, 0)} 件（含拒收）</p>
        </div>;
      })}
      {detail.has_more_purchases ? <p>当前展示首批采购单，更多单据请进入采购页核对。</p> : null}
      {detail.operations.some(operation => operation.stage === "UNKNOWN") ? <p role="status">存在结果未知的原操作，请先核实，勿另建操作重发。</p> : null}
      <p className={styles.caseOrigin}>{store.name} · 原单 {reference.sourceId} · 全部交接和平台回执仅供合成试用。</p>
    </div>
    <Button asChild><Link href={caseLink(reference, "purchase")} prefetch={false}>打开采购与收货</Link></Button>
  </Card>;
}
