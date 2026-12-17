"use client";

import { useEffect, useRef, useState } from "react";
import { ChevronRight, History } from "lucide-react";

import { Button } from "@/components/ui/button";
import { AccountDialog } from "@/components/workbench/account/account-dialog";
import { AIWorkbenchError, requestAIWorkbench, type AIScope } from "@/lib/api/ai-workbench";
import type { ShopTitleReceipt } from "@/lib/contracts/ai-workbench";
import type { ChatStoreChoice } from "./chat-store-picker";

const labels = {
  not_started: "尚未开始",
  not_reviewable: "没有可审核的结果",
  paused: "已中断",
  expired: "已过期",
  unknown: "结果待确认",
  pending_review: "等待审核",
  accepted: "已通过审核",
  applied: "已采用",
  rejected: "未采用",
  running: "处理中",
  stopped: "已停止",
} satisfies Record<ShopTitleReceipt["status"], string>;

type ReceiptPage =
  | { kind: "loading" }
  | { kind: "list"; rows: ShopTitleReceipt[] }
  | { kind: "detail"; row: ShopTitleReceipt }
  | { kind: "error"; text: string };

function ReceiptLine({ row }: { row: ShopTitleReceipt }) {
  return (
    <span className="grid gap-1 text-left">
      <strong className="whitespace-normal">{labels[row.status]}</strong>
      <span className="text-xs font-normal text-muted-foreground">
        <time dateTime={row.createdAt}>{new Date(row.createdAt).toLocaleString("zh-CN", { hour12: false })}</time>
        {" · 任务尾号 "}{row.taskId.slice(-6)}
      </span>
    </span>
  );
}

// Mounted for one member, one conversation and one confirmed store version.
// Never place receipts in Chat history, the draft cache, or browser storage.
export function ChatShopTitleReceipts({ scope, member, anchor, choice, shop }: {
  scope: AIScope;
  member: string;
  anchor: string;
  choice: Extract<ChatStoreChoice, { kind: "store" }>;
  shop: string;
}) {
  const [page, setPage] = useState<ReceiptPage>();
  const [selection, setSelection] = useState<string>();
  const active = useRef<AbortController | null>(null);
  useEffect(() => () => active.current?.abort(), []);

  async function read(taskId?: string) {
    active.current?.abort();
    const request = new AbortController();
    active.current = request;
    setPage({ kind: "loading" });
    setSelection(taskId);
    const params = new URLSearchParams({
      storeId: choice.storeId,
      scopeConfirmation: choice.scopeConfirmation,
      connectionVersion: String(choice.connectionVersion),
    });
    const path = `chat/conversations/${anchor}/title-receipts${taskId ? "/" + taskId : ""}?${params}`;
    const input = { method: "GET" as const, path, scope, expectedMember: member, signal: request.signal };
    try {
      if (taskId) {
        const { receipt } = await requestAIWorkbench({ ...input, route: "shop-title-receipt" });
        if (receipt.taskId !== taskId) throw new Error("receipt mismatch");
        if (!request.signal.aborted) setPage({ kind: "detail", row: receipt });
      } else {
        const { receipts } = await requestAIWorkbench({ ...input, route: "shop-title-receipts" });
        if (!request.signal.aborted) setPage({ kind: "list", rows: receipts });
      }
    } catch (error) {
      if (request.signal.aborted) return;
      const unavailable = error instanceof AIWorkbenchError && error.code === "NOT_FOUND";
      setPage({ kind: "error", text: unavailable
        ? taskId ? "这条记录已不可查看。" : "当前店铺不可查看，请重新选择。"
        : "暂时无法读取任务记录，请稍后重试。" });
    }
  }

  return <>
    <Button type="button" variant="outline" aria-haspopup="dialog" aria-expanded={!!page} onClick={() => void read()}>
      <History aria-hidden size={16}/>本店标题任务
    </Button>
    {page && <AccountDialog title={selection ? "任务回执" : "本店标题任务"} onClose={() => {
      active.current?.abort();
      setPage(undefined);
    }}>
      <div className="grid min-w-0 gap-4 text-sm">
        <p className="break-all font-medium">{shop} · 自有商品标题</p>
        {page.kind === "loading" && <p role="status">正在读取任务记录…</p>}
        {page.kind === "error" && <p role="alert">{page.text}</p>}
        {page.kind === "list" && <>
          <p className="text-muted-foreground">{page.rows.length
            ? "仅显示本次连接的近期任务。选择一条查看回执。"
            : "本店在本次连接期间，近期没有可查看的标题任务。"}</p>
          <ul className="divide-y divide-border" aria-label="近期标题任务">
            {page.rows.map(row => <li key={row.taskId}>
              <Button type="button" variant="ghost" className="h-auto w-full justify-between px-2 py-3"
                onClick={() => void read(row.taskId)}>
                <ReceiptLine row={row}/><ChevronRight aria-hidden size={16}/>
              </Button>
            </li>)}
          </ul>
        </>}
        {page.kind === "detail" && <div className="grid gap-3 rounded-lg bg-muted p-4" role="status">
          <ReceiptLine row={page.row}/>
          {page.row.status === "unknown" && <p>暂时无法确认上次执行的结果。刷新只查看原记录，不会再次发送。</p>}
        </div>}
        <div className="flex flex-wrap justify-between gap-2">
          {selection && <Button type="button" variant="ghost" onClick={() => void read()}>返回列表</Button>}
          {page.kind !== "loading" && <Button type="button" variant="outline" onClick={() => void read(selection)}>
            {selection ? "刷新回执" : "刷新列表"}
          </Button>}
        </div>
      </div>
    </AccountDialog>}
  </>;
}
