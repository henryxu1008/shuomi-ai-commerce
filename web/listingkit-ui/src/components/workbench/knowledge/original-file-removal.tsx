"use client";

import Link from "next/link";
import { useEffect, useId, useRef, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Button } from "@/components/ui/button";
import { KnowledgeError, knowledgeRequest, originalFileSchema, type KnowledgeScope, type OriginalFile, type OriginalFileSummary } from "@/lib/api/knowledge";

type Intent = { key: string; file: OriginalFile };

function sameOriginal(a: OriginalFileSummary, b: OriginalFileSummary) {
  return a.sourceId === b.sourceId && a.sourceVersion === b.sourceVersion &&
    a.revisionId === b.revisionId && a.revisionNumber === b.revisionNumber && a.bytes === b.bytes;
}

function Facts({ file, confirm = false, status }: { file: OriginalFile; confirm?: boolean; status?: string }) {
  return <dl className="knowledge-original-facts">
    <div><dt>资料编号</dt><dd>{file.sourceId}</dd></div>
    <div><dt>资料版本</dt><dd>v{file.revisionNumber}</dd></div>
    <div><dt>原文件大小</dt><dd>{file.bytes.toLocaleString("zh-CN")} 字节</dd></div>
    {confirm && <div><dt>资料状态</dt><dd>已停用</dd></div>}
    {status && <div><dt>容量状态</dt><dd>{status}</dd></div>}
  </dl>;
}

function Confirmation({ file, close, submit }: { file: OriginalFile; close: () => void; submit: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const cancel = useRef<HTMLButtonElement>(null);
  const title = useId();
  const warning = useId();
  useEffect(() => {
    const previous = document.activeElement;
    const element = dialog.current;
    element?.showModal();
    cancel.current?.focus();
    return () => {
      if (element?.open) element.close();
      if (previous instanceof HTMLElement && previous.isConnected) previous.focus();
    };
  }, []);

  return <dialog ref={dialog} className="knowledge-original-dialog" aria-labelledby={title} aria-describedby={warning}
    onCancel={event => { event.preventDefault(); close(); }}>
    <h3 id={title}>永久删除原文件？</h3>
    <p id={warning} className="knowledge-original-warning">原文件将永久删除，无法恢复。</p>
    <Facts file={file} confirm />
    <p className="console-description">只有确认原文件已删除并取得容量回执后，才显示已释放。</p>
    <div className="knowledge-actions">
      <Button ref={cancel} variant="outline" onClick={close}>取消</Button>
      <Button variant="destructive" onClick={submit}>确认永久删除</Button>
    </div>
  </dialog>;
}

const copy = {
  ready: ["原文件管理", "符合条件的原文件可由当前企业的知识库管理员永久删除。", "按资料编号、版本和大小核对原文件。已停用资料的正文仍不可查看。"],
  pending: ["删除待核实", "原文件删除结果待核实。确认前，这份文件仍计入企业已用容量。", "继续核实会先查原文件。只有已登记的删除操作才会接着处理。"],
  capacity: ["容量待确认", "原文件已确认删除，容量释放结果尚未确认。容量请以「资源与额度」的实际读数为准。", "继续核实只查询或接续原容量释放。"],
  released: ["已释放", "", "该资料保持停用，操作记录可核对。"],
};

// A concurrent administrator may have advanced this operation while a POST
// response was in flight. Never replace a newer persisted stage with an older one.
const progress = { FENCED: 1, DELETE_DISPATCHED: 2, OBJECT_ABSENCE_PROVEN: 3, RELEASED: 4 };

type RemovalProps = {
  summary?: OriginalFileSummary;
  selected?: boolean;
  select?: () => void;
  refresh?: () => void;
  scope: KnowledgeScope;
  sourceId: string;
  onAuthorityError: (error: unknown) => void;
};

export function OriginalFileRemoval(props: RemovalProps) {
  const { scope, sourceId } = props;
  return <RemovalSession key={JSON.stringify([scope.userId,scope.organizationId,sourceId])} {...props} />;
}

function RemovalSession({ scope, sourceId, onAuthorityError, summary, selected, select, refresh }: RemovalProps) {
  const client = useQueryClient();
  const path = "knowledge-sources/" + sourceId + "/original-file";
  const queryKey = ["knowledge-original-file", scope.userId, scope.organizationId, sourceId];
  const request = useRef<AbortController | null>(null);
  const [confirmation, setConfirmation] = useState<OriginalFile | null>(null);
  const [intent, setIntent] = useState<Intent | null>(null);
  const [missing, setMissing] = useState(false);
  const [busy, setBusy] = useState(false);
  const [readingAgain, setReadingAgain] = useState(false);
  const [notice, setNotice] = useState("");
  const title = useId();
  useEffect(() => () => request.current?.abort(), []);

  const read = async (signal: AbortSignal) => {
    const result = await knowledgeRequest(scope, path, originalFileSchema, { signal });
    if (result.sourceId !== sourceId) throw new KnowledgeError("INVALID_UPSTREAM_RESPONSE");
    return result;
  };
  const current = useQuery({
    queryKey,
    enabled: !summary || (!!selected && !summary.operationId),
    queryFn: async ({ signal }) => {
      try { return await read(signal); }
      catch (error) { if (!signal.aborted) onAuthorityError(error); throw error; }
    },
    retry: false, gcTime: 0, refetchOnWindowFocus: false, refetchOnReconnect: false,
  });
  const direct = current.data;
  const file = summary?.state && (!direct?.state || progress[summary.state] >= progress[direct.state])
    ? { ...summary, canDelete: false } : direct;

  async function advance(action: { kind: "delete"; confirmed: Intent } | { kind: "verify"; original: OriginalFile }) {
    if (request.current) return;
    const controller = new AbortController();
    const { signal } = controller;
    request.current = controller;
    select?.();
    setBusy(true);
    setNotice("");
    setMissing(false);
    if (action.kind === "delete") setIntent(action.confirmed);
    try {
      await client.cancelQueries({ queryKey, exact: true });
      signal.throwIfAborted();
      let result: OriginalFile;
      if (action.kind === "delete") {
        // This is the only path allowed to create a deletion. It requires
        // the destructive confirmation dialog, including on a same-key retry.
        const { key, file: target } = action.confirmed;
        result = await knowledgeRequest(scope, path + "/" + target.revisionId + "/delete", originalFileSchema,
          { method: "POST", headers: { "Idempotency-Key": key, "If-Match": '"' + target.sourceVersion + '"' }, signal });
        if (!sameOriginal(result, target) || !result.operationId) throw new KnowledgeError("OUTCOME_UNKNOWN");
      } else {
        const target = await read(signal);
        signal.throwIfAborted();
        const original = action.original;
        if (!sameOriginal(target, original) || (original.operationId && original.operationId !== target.operationId) ||
            (original.state && (!target.state || progress[target.state] < progress[original.state]))) {
          setNotice("原文件或操作单已变化，已暂停处理。请刷新原文件状态。");
          return;
        }
        if (!target.operationId) {
          client.setQueryData(queryKey, target);
          setMissing(!!intent && target.canDelete);
          setNotice(target.canDelete ? "暂未查到删除操作，原请求仍可能在处理中。重新提交需要再次确认永久删除。" :
            "原文件当前无法删除，请稍后核实。");
          return;
        }
        // Preserve the persisted operation even if its continuation fails.
        client.setQueryData(queryKey, target);
        result = target.state === "RELEASED" ? target :
          await knowledgeRequest(scope, path + "/" + target.operationId + "/continue", originalFileSchema,
            { method: "POST", headers: { "Idempotency-Key": target.operationId }, signal });
        if (!sameOriginal(result, target) || result.operationId !== target.operationId ||
            (target.state && (!result.state || progress[result.state] < progress[target.state]))) {
          throw new KnowledgeError("OUTCOME_UNKNOWN");
        }
      }
      if (signal.aborted) return;
      client.setQueryData(queryKey, result);
      setIntent(null);
    } catch (error) {
      if (signal.aborted) return;
      onAuthorityError(error);
      if (error instanceof KnowledgeError && error.status < 500 && error.code !== "OUTCOME_UNKNOWN" && action.kind === "delete" && !intent) {
        setIntent(null);
        setNotice("原文件状态或权限已变化，请重新核对。");
        void client.invalidateQueries({ queryKey, exact: true });
      } else {
        setNotice("暂时无法核实，请稍后继续。");
      }
    } finally {
      request.current = null;
      if (!signal.aborted) {
        setBusy(false);
        refresh?.();
      }
    }
  }

  if (summary && !summary.operationId && !selected && !intent && !file?.operationId) {
    return <section className="knowledge-original-panel" aria-labelledby={title}>
      <h4 id={title}>已停用资料</h4>
      <Facts file={{...summary,canDelete:false}} />
      <Button variant="outline" onClick={select}>核对原文件</Button>
    </section>;
  }
  const readUnavailable = current.error instanceof KnowledgeError &&
    current.error.status >= 500 && current.error.code !== "REQUEST_CANCELLED";
  if (!intent && !file?.operationId && (readUnavailable || readingAgain)) {
    return <section className="knowledge-original-panel" aria-labelledby={title}>
      <h4 id={title}>原文件管理</h4>
      <p role="status">{readingAgain ? "正在读取原文件状态…" : "暂时无法读取原文件状态。"}</p>
      <div className="knowledge-original-actions">
        <Button variant="outline" disabled={readingAgain} onClick={() => {
          setReadingAgain(true);
          void current.refetch().finally(() => setReadingAgain(false));
        }}>重新读取原文件状态</Button>
      </div>
    </section>;
  }

  if (!file || (!file.canDelete && !file.operationId && !intent)) {
    if (!summary) return null;
    return <p role="status">{current.isFetching ? "正在核对原文件…" : "这份资料当前无法删除原文件。"}</p>;
  }
  const state = file.state === "RELEASED" ? "released" : file.state === "OBJECT_ABSENCE_PROVEN" ? "capacity"
    : intent || file.operationId ? "pending" : "ready";
  const [label, description, note] = copy[state];
  const eligible = !busy && !current.isError && !current.isFetching && file.canDelete && !file.operationId &&
    (!summary || sameOriginal(file, summary));
  const retry = eligible && missing && intent && sameOriginal(file, intent.file);
  return <section className="knowledge-original-panel" data-state={state} aria-labelledby={title}>
    <div aria-live="polite">
      {file.operationId && <p className="knowledge-original-operation">操作单号 {file.operationId}</p>}
      <h4 id={title}>{label}</h4>
      <p>{state === "released" ? "已收到容量释放回执。该文件的 " + file.bytes.toLocaleString("zh-CN") + " 字节已从企业已用容量和知识库分类用量中扣除。" : description}</p>
    </div>
    <Facts file={file} status={state === "released" ? "已释放容量" : state === "capacity" ? "释放待确认" : "计入已用容量"} />
    <div className="knowledge-original-actions">
      <p className="console-description">{note}</p>
      {state === "released"
        ? <Button asChild variant="outline"><Link href="/workbench/account/organization/resources" prefetch={false}>查看资源与额度</Link></Button>
        : state === "ready"
          ? <Button variant="outline" disabled={!eligible} className="knowledge-original-delete" onClick={() => setConfirmation(file)}>永久删除原文件</Button>
          : <Button variant="outline" disabled={busy} onClick={() => void advance({ kind: "verify", original: file })}>{busy ? "正在核实…" : "继续核实"}</Button>}
      {retry && <Button variant="destructive" onClick={() => setConfirmation(intent.file)}>重新确认永久删除</Button>}
    </div>
    {notice && <p role="status" className="knowledge-reason">{notice}</p>}
    {confirmation && eligible && sameOriginal(confirmation,file) && (state === "ready" || retry) && <Confirmation file={confirmation} close={() => setConfirmation(null)} submit={() => {
      setConfirmation(null);
      void advance({ kind: "delete", confirmed: intent ?? { key: crypto.randomUUID(), file: confirmation } });
    }} />}
  </section>;
}
