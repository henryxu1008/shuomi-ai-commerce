"use client";
import { useId } from "react";
import { useQuery } from "@tanstack/react-query";
import { Button } from "@/components/ui/button";
import { readMarket, type MarketIntent, type MarketScope, type PriorMarketIntent } from "@/lib/api/supply-market";
import type { MarketCommand, MarketView } from "@/lib/contracts/supply-market";
import { actionNames } from "./market-actions";

type Selection = Extract<MarketCommand, {action:"select_release"}>;
export type RecheckRelease = () => Promise<boolean>;
type Controls = {
  busy: boolean;
  verify: () => void;
  retry: (recheck?: RecheckRelease) => void;
};

function eligible(view: MarketView | undefined, target: Selection) {
  return view?.id === target.id && view.revision === target.expectedRevision &&
    view.active && view.added === false ? view : undefined;
}

function SelectionRecovery({ scope, target, requestKey, busy, verify, retry }: Controls & {
  scope: MarketScope; target: Selection; requestKey: string;
}) {
  const details = useId();
  const item = useQuery({
    queryKey: ["supply-market", scope.userId, scope.organizationId, "pending-selection", requestKey, target.id, target.expectedRevision],
    queryFn: ({signal}) => readMarket(scope, target.id, signal),
    retry: false, gcTime: 0, refetchOnMount: "always",
  });
  const original = item.isSuccess && !item.isFetching ? eligible(item.data, target) : undefined;

  // The browser lock may outlive the preview. Recheck while holding it.
  async function stillEligible() {
    const latest = await item.refetch();
    return !!original && latest.isSuccess && eligible(latest.data, target)?.product.title === original.product.title;
  }

  return <>
    <div id={details} className="space-y-1 break-words">
      <p>加入我的数据{original ? <> · {original.product.title}</> : null}</p>
      <p className="break-all">原商品 {target.id} · 版本 {target.expectedRevision}</p>
      <p>核实只查询原操作的结果。{original ? "重试可能将这件商品加入我的数据。"
        : item.isFetching ? "正在核对商品和选用状态…" : "原商品当前不可选用或资料已变化，仅可核实原结果。"}</p>
    </div>
    <div className="flex flex-wrap gap-2">
      <Button variant="outline" aria-describedby={details} disabled={busy} onClick={verify}>核实原操作</Button>
      {original && <Button variant="outline" aria-describedby={details} disabled={busy} onClick={() => retry(stillEligible)}>重试原操作</Button>}
      {!original && !item.isFetching && <Button variant="outline" disabled={busy} onClick={() => void item.refetch()}>重新核对商品</Button>}
    </div>
  </>;
}

export function CommandRecovery({ scope, intent, verifyOnly, busy, verify, retry }: Controls & {
  scope: MarketScope; intent: MarketIntent | PriorMarketIntent; verifyOnly: boolean;
}) {
  const details = useId();
  const c = intent.command;
  if (c.action === "select_release" && !verifyOnly) return <SelectionRecovery scope={scope} requestKey={intent.key}
    target={c} busy={busy} verify={verify} retry={retry}/>;
  return <>
    <div id={details} className="space-y-1 break-all">
      <p>{actionNames[c.action]}{"id" in c && <> · {c.id} · 版本 {c.expectedRevision}</>}</p>
      {"selection" in c && <p>原商品 {c.selection.itemId} · 版本 {c.selection.expectedRevision} · 资料版本 {c.selection.effectiveVersion}</p>}
      {!verifyOnly && "connection" in c && <p>原申请 {c.connection.name}</p>}
      {"categoryName" in c && <p>类目名称 {c.categoryName}{c.action === "category_create" && c.parentCategoryId && <> · 上级类目 {c.parentCategoryId}</>}</p>}
      {"category" in c && <p>类目 {c.category.id} · 版本 {c.category.revision} · 上级版本 {c.category.parentRevision}</p>}
      <p>核实只查询原操作的结果。{verifyOnly ? "当前仅可核实原结果。" : "重试会再次提交原请求，如果此前未完成，本次可能生效。"}</p>
    </div>
    <div className="flex flex-wrap gap-2">
      <Button variant="outline" aria-describedby={details} disabled={busy} onClick={verify}>核实原操作</Button>
      {!verifyOnly && <Button variant="outline" aria-describedby={details} disabled={busy} onClick={() => retry()}>重试原操作</Button>}
    </div>
  </>;
}
