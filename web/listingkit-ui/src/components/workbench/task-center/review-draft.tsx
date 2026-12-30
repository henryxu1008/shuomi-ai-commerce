import { createContext, useCallback, useContext, useLayoutEffect, useRef, useState } from "react";
import type { ContentValue, ProductTitleProposal } from "@/lib/api/product-title-review";
import { ProductTitleReviewError } from "@/lib/api/product-title-review-client";
import { canRepeatReviewAction, contentValueLabels, type CopyDraft } from "./content-review-presentation";

import { clearInaccessible, originalEdit, readDrafts, removeEntry, removeImageSubmission, reviewTarget, reviewVersion, saveDraft,
  type Draft, type Entry } from "./review-draft-storage";
export { reviewTarget, reviewDraftIdentity } from "./review-draft-storage";

export const reviewAccessDenied = (error: unknown) => error instanceof ProductTitleReviewError &&
  (error.status === 401 || error.status === 403 || error.status === 409 &&
    ["IDENTITY_CONTEXT_CHANGED","ORGANIZATION_CONTEXT_CHANGED","ORGANIZATION_SELECTION_REQUIRED"].includes(error.code));
export const reviewDraftRevoked = (error: unknown) => error instanceof ProductTitleReviewError &&
  (error.status === 403 || error.status === 404);
export const inaccessible = (error: unknown) => reviewAccessDenied(error) ||
  error instanceof ProductTitleReviewError && error.status === 404;

export function reviewReadProblem(error: unknown) {
  if (error instanceof ProductTitleReviewError) {
    if (error.status === 503) return "商品文案审核服务暂不可用。";
    if (error.status === 504) return "商品文案审核请求超时。";
  }
  return "";
}

type Editor = { binding: string; active?: Entry; others: Entry[]; failed?: boolean; markFailed?: boolean };

// Chat may temporarily unmount the message list. Keep the in-memory copy
// (including edits made with unavailable storage) inside its authority boundary.
export function useReviewDrafts(revoked = false) {
  const [editors] = useState(() => new Map<string,Editor>());
  useLayoutEffect(() => {
    if (!revoked) return;
    editors.forEach((_, id) => clearInaccessible(id));
    editors.clear();
  }, [editors, revoked]);
  return editors;
}
export const ReviewDraftContext = createContext<ReturnType<typeof useReviewDrafts> | undefined>(undefined);

export function sameReviewVersion(before: ProductTitleProposal, current: ProductTitleProposal) {
  return reviewVersion(current) === reviewVersion(before) && reviewTarget(current) === reviewTarget(before);
}

function openEditor(id: string, data: ProductTitleProposal, binding: string, before?: Editor): Editor {
  const version = reviewVersion(data);
  const target = reviewTarget(data);
  let entries: Entry[] = [];
  let failed = false;
  try { entries = readDrafts(id, data); } catch { failed = true; }
  // Preserve unsaved in-memory changes across transient outages. Never let
  // a different window's latest write silently replace the active editor.
  const current = before?.active;
  if (current && current.draft.target === target &&
      (failed || current.failed || entries.some(e => e.key === current.key))) {
    entries = [current,...entries.filter(e => e.key !== current.key)];
  }
  const same = entries.filter(e => e.draft.version === version);
  const active = same.find(e => e.draft.sent) ?? same[0];
  return {binding, active, others:entries.filter(e => e !== active), failed};
}

export function useReviewDraft(id: string, data: ProductTitleProposal | undefined, userId: string,
  permissions: readonly string[], clear = false) {
  const local = useReviewDrafts();
  const editors = useContext(ReviewDraftContext) ?? local;
  const [editor,setEditor] = useState<Editor>();
  const target = data && reviewTarget(data);
  const version = data && reviewVersion(data);
  const editable = data && canRepeatReviewAction(data, "edit", permissions, userId);
  const binding = editable && !clear ? JSON.stringify([id,target,version]) : undefined;
  if (editor && editor.binding !== binding) setEditor(undefined);
  const publish = useCallback((next: Editor) => {
    editors.set(id,next);
    setEditor(next);
  },[editors,id]);
  // A receipt can arrive after a refetch has already opened a newer edit.
  // Pin the submitted record, independently of the currently visible revision.
  const submitted = useRef<Entry | undefined>(undefined);
  const retire = useCallback((record?: Entry) => {
    if (!record || record.draft.identity !== id) return;
    const removed = removeEntry(record);
    const held = editors.get(id);
    if (!held) return;
    const same = (e?: Entry) => e === record || !!e?.key && e.key === record.key;
    if (same(held.active)) publish({...held,active:undefined,failed:!removed,markFailed:false});
    else if (held.others.some(same)) publish({...held,others:held.others.filter(e=>!same(e))});
  },[id, editors, publish]);
  const discard = useCallback(() => {
    retire(submitted.current);
    submitted.current = undefined;
  },[retire]);

  function editCommitted(key: string) {
    const held = editors.get(id);
    const record = [submitted.current,held?.active,...(held?.others ?? [])].find(entry => {
      const sent = entry?.draft.sent;
      return sent && "key" in sent && sent.key === key;
    });
    if (record && record === submitted.current) discard();
    else retire(record);
  }
  function imageCommitted(key: string) {
    const sent = submitted.current?.draft.sent;
    if (sent && "image" in sent && sent.image === key) discard();
    else removeImageSubmission(id,key);
  }

  useLayoutEffect(() => {
    if (submitted.current && submitted.current.draft.identity !== id) submitted.current = undefined;
    if (clear) {
      clearInaccessible(id);
      submitted.current = undefined;
      editors.delete(id);
    }
    if (!binding || !data || editor?.binding === binding) return;
    let current = true;
    queueMicrotask(() => {
      if (!current) return;
      const next = openEditor(id,data,binding,editors.get(id));
      if (next.active?.draft.sent && !submitted.current) submitted.current = next.active;
      publish(next);
    });
    return () => { current = false; };
  },[binding,clear,data,editor?.binding,editors,id,publish]);

  const ready = !binding || editor?.binding === binding;
  const visible = binding && ready ? editor : undefined;
  const entry = visible?.active;
  const current = entry?.draft;
  const blocked = !!current?.sent;
  function markSent(sent: NonNullable<Draft["sent"]>) {
    if (!visible || !entry) return true;
    const active = saveDraft({...entry.draft, sent, updated:Date.now()},entry);
    if (active.failed && entry.key) {
      publish({...visible,markFailed:true});
      return false;
    }
    submitted.current = active;
    publish({...visible,active,failed:active.failed,markFailed:false});
    return true;
  }
  function unsent() {
    const held = editors.get(id);
    const record = submitted.current;
    submitted.current = undefined;
    if (!record || held?.active !== record) return;
    const active = saveDraft({...record.draft, sent:undefined, updated:Date.now()},record);
    publish({...held,active,failed:active.failed});
  }
  const copyDraft: CopyDraft | undefined = visible && target && version && !blocked ? {
    values: current?.values, scope: current?.scope,
    update: (values, scope) => {
      if (!values || !Object.keys(values).length) return retire(entry);
      const active = saveDraft({identity:id,target,version,values,scope,updated:Date.now()},entry);
      publish({...visible,active,failed:active.failed,markFailed:false});
    },
  } : undefined;
  const request = current && data ? originalEdit(data,current) : undefined;
  const listing = typeof current?.sent === "object" && "listing" in current.sent;
  const previous = visible ? <>
    {visible.markFailed ? <p role="alert">未能记录本次操作，修改尚未提交。请检查浏览器存储空间后重试。</p> :
      visible.failed || entry?.failed ? <p role="alert">浏览器存储不可用或空间不足，最新修改仅保留在当前页面。</p> :
      blocked ? <p role="status">修改已提交，请先在{listing?"刊登":current?.sent && "image" in current.sent?"图片译文":"任务中心"}核实原操作。</p> :
      entry && <p className="text-sm text-muted-foreground">{entry.restored?"已恢复上次未提交的修改":"草稿已自动保存到此浏览器"}</p>}
    {visible.others.filter(e=>!e.draft.sent).map(({draft,key})=><details key={key ?? draft.updated} className="my-2">
      <summary>{draft.version===version?"查看其他窗口保留的修改":"提案修订已变化，查看旧版未提交的修改"}</summary>
      <p>请核对当前内容。旧修改不会自动填入或提交。</p>
      {Object.entries(draft.values).map(([field,value]) => <p key={field} className="whitespace-pre-wrap break-words">
        {contentValueLabels[field as ContentValue["field"]] ?? "卖点"}：{value}
      </p>)}
    </details>)}
  </> : null;
  return { copyDraft, previous, discard, ready, blocked, markSent, unsent, imageCommitted, editCommitted,
    original: listing ? undefined : request, listing: listing ? request : undefined };
}
