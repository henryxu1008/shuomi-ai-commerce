import { createContext, useCallback, useContext, useLayoutEffect, useState } from "react";
import type { ContentValue, ProductTitleProposal } from "@/lib/api/product-title-review";
import { ProductTitleReviewError } from "@/lib/api/product-title-review-client";
import { canRepeatReviewAction, contentValueLabels, type CopyDraft } from "./content-review-presentation";

export const reviewAccessDenied = (error: unknown) => error instanceof ProductTitleReviewError &&
  (error.status === 401 || error.status === 403 || error.status === 409 &&
    ["IDENTITY_CONTEXT_CHANGED","ORGANIZATION_CONTEXT_CHANGED","ORGANIZATION_SELECTION_REQUIRED"].includes(error.code));
export const inaccessible = (error: unknown) => reviewAccessDenied(error) ||
  error instanceof ProductTitleReviewError && error.status === 404;

export function reviewReadProblem(error: unknown) {
  if (error instanceof ProductTitleReviewError) {
    if (error.status === 503) return "商品文案审核服务暂不可用。";
    if (error.status === 504) return "商品文案审核请求超时。";
  }
  return "";
}

type Draft = { target: string; version: string; values: Record<string,string>; scope?: string };
type Drafts = Record<string, Draft>;

// A transient conversation read failure unmounts the message list. Its owner
// can keep edits alive in memory until this conversation or membership ends.
export function useReviewDrafts(revoked = false) {
  const [drafts,setDrafts] = useState<Drafts>({});
  if (revoked && Object.keys(drafts).length) setDrafts({});
  return {drafts, setDrafts};
}
export const ReviewDraftContext = createContext<ReturnType<typeof useReviewDrafts> | undefined>(undefined);

export function reviewTarget(data: ProductTitleProposal) {
  return JSON.stringify([data.proposal_id, data.owner, data.policy, data.input.product_key,
    data.execution?.runId, data.execution?.binding,
    data.policy === "product-content-review-v1" && [data.content.selection, data.selling_point_position, data.restored_from]]);
}

export function sameReviewVersion(before: ProductTitleProposal, current: ProductTitleProposal) {
  return current.revision === before.revision && current.state === before.state &&
    current.input.base_version === before.input.base_version && reviewTarget(current) === reviewTarget(before);
}

export function useReviewDraft(id: string, data: ProductTitleProposal | undefined, userId: string,
  permissions: readonly string[], clear = false) {
  const local = useReviewDrafts();
  const { drafts, setDrafts } = useContext(ReviewDraftContext) ?? local;
  const draft = drafts[id];
  const target = data && reviewTarget(data);
  const version = data && JSON.stringify([data.input.base_version, data.revision, data.state]);
  const editable = data && canRepeatReviewAction(data, "edit", permissions, userId);
  const discard = useCallback(() => setDrafts(old => {
    if (!old[id]) return old;
    const next = {...old};
    delete next[id];
    return next;
  }), [id, setDrafts]);
  const rejected = clear || !!data && (!editable || draft?.target !== target);
  useLayoutEffect(() => { if (draft && rejected) discard(); }, [draft, rejected, discard]);
  const matching = !rejected && draft?.target === target ? draft : undefined;
  const current = matching?.version === version ? matching : undefined;
  const copyDraft: CopyDraft | undefined = target && version && editable && !clear ? {
    values: current?.values, scope: current?.scope,
    update: (values, scope) => values ? setDrafts(old => ({...old,[id]:{target,version,values,scope}})) : discard(),
  } : undefined;
  const previous = matching && !current ? <details className="my-2">
    <summary>提案修订已变化，查看旧版未提交的修改</summary>
    <p>请核对当前内容。旧修改不会自动填入或提交。</p>
    {Object.entries(matching.values).map(([field,value]) => <p key={field} className="whitespace-pre-wrap break-words">
      {contentValueLabels[field as ContentValue["field"]] ?? "卖点"}：{value}
    </p>)}
  </details> : null;
  return { copyDraft, previous, discard };
}
