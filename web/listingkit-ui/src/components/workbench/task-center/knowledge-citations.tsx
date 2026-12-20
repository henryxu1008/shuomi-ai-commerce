"use client";

import { useEffect, useEffectEvent, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import type { ProductKnowledge } from "@/lib/contracts/product-knowledge";

export type ReadCitations = (signal: AbortSignal) => Promise<ProductKnowledge | undefined>;
const hidden = <p role="status">知识当前不可用。原建议的引用仍保留；名称与摘录已隐藏。</p>;
const invalidationChannel = "workbench-knowledge-disabled";

// The signal carries no data or authority. The GET is authoritative even if
// the browser does not support messages or the change was made elsewhere.
function channel() {
  try { return new BroadcastChannel(invalidationChannel); }
  catch { return undefined; }
}

export function notifyKnowledgeDisabled() {
  const sender = channel();
  sender?.postMessage(null);
  sender?.close();
}

export function KnowledgeCitations({ knowledge, humanEdited = false, read }: {
  knowledge?: ProductKnowledge;
  humanEdited?: boolean;
  read?: ReadCitations;
}) {
  if (!knowledge) return null;
  return <section aria-label="原 AI 建议的知识出处">
    <h3 className="font-semibold">知识出处</h3>
    <p>{humanEdited ? "以下出处属于原 AI 建议，不能直接证明人工编辑后的内容。" : "企业知识仅供参考；商品事实仍需商品资料支持。"}</p>
    {knowledge.status === "uncited" ? <p>本次采用企业知识上下文，模型未标注具体出处。</p>
      : knowledge.status === "available" && read
        ? <CitationDisclosure key={knowledge.originAgentRunId} origin={knowledge.originAgentRunId} read={read} />
        : hidden}
  </section>;
}

function CitationDisclosure({ origin, read }: { origin: string; read: ReadCitations }) {
  const [open, setOpen] = useState(false);
  const root = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const parent = root.current?.closest("details");
    const collapse = () => { if (!parent?.open) setOpen(false); };
    parent?.addEventListener("toggle", collapse);
    return () => parent?.removeEventListener("toggle", collapse);
  }, []);
  return <div ref={root}>
    <Button variant="outline" type="button" aria-expanded={open} onClick={() => setOpen(!open)}>
      {open ? "收起知识出处" : "查看知识出处"}
    </Button>
    {open && <CurrentCitations origin={origin} read={read} />}
  </div>;
}

// Never use the parent query's cached names or excerpts, including on remount.
// Only the disclosure owns this short-lived, read-only projection.
function CurrentCitations({ origin, read }: { origin: string; read: ReadCitations }) {
  const [current, setCurrent] = useState<ProductKnowledge | null>();
  const load = useEffectEvent(read);
  useEffect(() => {
    let request: AbortController | undefined;
    let timer: number | undefined;
    const cancel = () => {
      window.clearTimeout(timer);
      request?.abort();
    };
    const hide = () => { cancel(); setCurrent(undefined); };
    const refresh = () => {
      hide();
      if (document.hidden) return;
      const controller = new AbortController();
      request = controller;
      timer = window.setTimeout(() => { controller.abort(); setCurrent(null); }, 10_000);
      void load(controller.signal).then(value => {
        if (controller.signal.aborted) return;
        window.clearTimeout(timer);
        if (value?.originAgentRunId !== origin || value.status !== "available") {
          setCurrent(null);
          return;
        }
        setCurrent(value);
        timer = window.setTimeout(refresh, 5_000);
      }).catch(() => {
        if (controller.signal.aborted) return;
        window.clearTimeout(timer);
        setCurrent(null);
      });
    };
    const changes = channel();
    if (changes) changes.onmessage = refresh;
    window.addEventListener("blur", hide);
    window.addEventListener("focus", refresh);
    window.addEventListener("pagehide", hide);
    window.addEventListener("pageshow", refresh);
    document.addEventListener("visibilitychange", refresh);
    refresh();
    return () => {
      cancel();
      changes?.close();
      window.removeEventListener("blur", hide);
      window.removeEventListener("focus", refresh);
      window.removeEventListener("pagehide", hide);
      window.removeEventListener("pageshow", refresh);
      document.removeEventListener("visibilitychange", refresh);
    };
  }, [origin]);
  if (current === undefined) return <p role="status">正在核实知识出处…</p>;
  if (!current) return hidden;
  return current.citations.map(citation => <div className="mt-3 rounded-lg border border-border bg-secondary p-3" key={citation.id}>
    <p>{citation.name} · {citation.state === "PARTIAL" ? "部分内容可用" : "可查看"}</p>
    <p className="mt-2 whitespace-pre-wrap">{citation.excerpt}</p>
  </div>);
}
