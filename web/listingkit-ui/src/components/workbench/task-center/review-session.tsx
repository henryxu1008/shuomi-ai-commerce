"use client";

import { sheinDraftPreparationHref } from "@/lib/workbench/listing-navigation";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import Link from "next/link";
import { useWorkbenchContext } from "@/components/providers/workbench-context-provider";
import { Button } from "@/components/ui/button";
import { applyProductTitleProposal, decideProductTitleProposal, fetchProductTitleProposal, ProductTitleReviewError } from "@/lib/api/product-title-review-client";
import { ConsoleState } from "../console/console-page";
import { TitleReviewControls, TitleReviewDetail } from "./title-review-detail";
import type { ContentValue, ProductContentProposal, ProductTitleProposal } from "@/lib/api/product-title-review";
import { isAcquisitionUUID } from "@/lib/contracts/product-acquisition";

const queryPolicy = { gcTime: 0, staleTime: 0, retry: false, refetchOnWindowFocus: false, refetchOnReconnect: false, refetchInterval: false } as const;
const errorCode = (error: unknown) => error instanceof ProductTitleReviewError ? error.code : "DEPENDENCY_UNAVAILABLE";
const denied = (error: unknown) => error instanceof ProductTitleReviewError && (error.status === 401 || error.status === 403 || error.code.startsWith("ORGANIZATION_"));

type Intent = { kind: "decision"; request: Omit<Parameters<typeof decideProductTitleProposal>[0], "signal"> } | { kind: "apply"; request: Omit<Parameters<typeof applyProductTitleProposal>[0], "signal"> };
export type AppliedOwnTitle = { itemId: string; version: string; title: string };
export type AppliedOwnDescription = { itemId: string; version: string; description: string; reviewId: string; publicationId: string };
export type AppliedOwnCopy = AppliedOwnTitle | AppliedOwnDescription;
type AppliedContentAction = (proposal: ProductContentProposal) => ReactNode;
type AppliedCopyAction = (adopted: AppliedOwnCopy) => ReactNode;

export function ProposalSession({ proposalId, organizationId, scope, userId, roles, permissions, onLocked, onDenied, onChanged, interactionLocked = false, recoveryOnly = false, suspended=false, acceptsProposal, renderAppliedCopyAction, renderAppliedContentAction }: {
  proposalId: string; organizationId: string; scope: string; userId: string; roles: string[]; permissions:string[];
  onLocked: (locked: boolean) => void; onDenied: (error: unknown) => void; onChanged: (proposal: ProductTitleProposal) => void;
  interactionLocked?: boolean;
  recoveryOnly?: boolean;
  suspended?: boolean;
  acceptsProposal?: (proposal: ProductTitleProposal) => boolean;
  renderAppliedCopyAction?: AppliedCopyAction;
  renderAppliedContentAction?: AppliedContentAction;
}) {
  const [read, setRead] = useState(0);
  // A focus check unmounts the editor. Keep only this session's unsaved
  // restoration fields, never the confirmation dialog or a persisted draft.
  const [draft,setDraft]=useState<{key:string;values:Record<string,string>}>();
  const queryClient = useQueryClient();
  const [accessError, setAccessError] = useState<unknown>();
  const [writeError, setWriteError] = useState<unknown>();
  const [pending, setPending] = useState(false);
  const [uncertain, setUncertain] = useState(false);
  const operation = useRef<Intent | undefined>(undefined);
  const writing = useRef(false);
  const mounted = useRef(false);
  const abort = useRef<AbortController | undefined>(undefined);
  const latestScope = useRef(scope);
  useLayoutEffect(() => { latestScope.current = scope; }, [scope]);
  const queryKey = ["workbench", scope, "title-proposal", proposalId, read];
  const query = useQuery({ ...queryPolicy, queryKey, enabled:!suspended, queryFn: ({ signal }) => fetchProductTitleProposal({ organizationId, proposalId, signal }) });
  useEffect(() => { mounted.current = true; return () => { mounted.current = false; abort.current?.abort(); operation.current = undefined; }; }, []);
  useEffect(() => { if (query.isError && denied(query.error)) onDenied(query.error); }, [query.isError, query.error, onDenied]);
  const data = query.data && (!acceptsProposal || acceptsProposal(query.data)) ? query.data : undefined;
  const draftKey=data?.policy==="product-content-review-v1"&&data.restored_from?
    JSON.stringify([userId,organizationId,roles,permissions,data.proposal_id,data.revision,data.state,data.restored_from]):undefined;
  const copyDraft=draftKey?{
    values:draft?.key===draftKey?draft.values:undefined,
    update:(values?:Record<string,string>)=>setDraft(values?{key:draftKey,values}:undefined),
  }:undefined;
  function reread() {
    if (writing.current) return;
    setAccessError(undefined);
    if (!uncertain) setWriteError(undefined);
    setRead((old) => old + 1);
  }
  async function submit(intent: Intent) {
    if (writing.current || interactionLocked) return;
    writing.current = true; operation.current = intent; setPending(true); onLocked(true); setWriteError(undefined);
    const controller = new AbortController(); abort.current = controller;
    try {
      const next = intent.kind === "decision" ? await decideProductTitleProposal({ ...intent.request, signal: controller.signal }) : await applyProductTitleProposal({ ...intent.request, signal: controller.signal });
      if (!mounted.current) return;
      operation.current = undefined; setDraft(undefined); setUncertain(false); onLocked(false);
      // A newer scope may have read the previous revision while this write was in flight.
      if (uncertain || latestScope.current !== scope) setRead((old) => old + 1);
      else queryClient.setQueryData(queryKey, next);
      onChanged(next);
    } catch (error) {
      if (!mounted.current) return;
      if (denied(error)) {
        if (!uncertain && error instanceof ProductTitleReviewError && error.status === 403 && ["permission_denied", "PERMISSION_DENIED"].includes(error.code)) {
          operation.current = undefined;
          setUncertain(false);onLocked(false);setWriteError(error);void query.refetch();return;
        }
        if (!uncertain) operation.current = undefined;
        setAccessError(error);
        onLocked(uncertain);
        onDenied(error); return;
      }
      const unknown = uncertain || !(error instanceof ProductTitleReviewError) || error.outcome === "unknown";
      setUncertain(unknown); setWriteError(error); onLocked(unknown);
      if (!unknown) operation.current = undefined;
    } finally { if (mounted.current) { writing.current = false; setPending(false); } }
  }
  function decide(action: "accept" | "edit" | "reject", title?: string, content?: ContentValue[]) {
    if (!data || interactionLocked || uncertain || writing.current || query.isFetching) return;
    void submit({ kind: "decision", request: { organizationId, proposalId, idempotencyKey: crypto.randomUUID(), input: action === "edit" ? data.policy === "product-content-review-v1" ? {action,expected_revision:data.revision,content:content??[]} : { action, expected_revision: data.revision, title: title ?? "" } : { action, expected_revision: data.revision } } });
  }
  function apply() {
    if (!data || interactionLocked || data.state !== "accepted" || uncertain || writing.current || query.isFetching) return;
    void submit({ kind: "apply", request: { organizationId, proposalId, idempotencyKey: crypto.randomUUID(), input: { expected_revision: data.revision } } });
  }
  const conflict = writeError && ["stale_product_version", "operation_conflict"].includes(errorCode(writeError)) && !uncertain;
  const authorityError = accessError || (query.isError && denied(query.error) ? query.error : undefined);
  if(suspended)return null;
  if (authorityError) return <ReviewError error={authorityError} recover={reread} />;
  return <>
    {uncertain ? <ConsoleState kind="error" title="结果待核实"><p>请求可能已经提交。重新读取未看到回执也不能证明没有提交。只能显式核实本次操作。</p><Button variant="outline" disabled={pending || query.isFetching || interactionLocked} onClick={() => { if (operation.current) void submit(operation.current); }}>核实本次操作</Button></ConsoleState> : null}
    {pending ? <p role="status" className="my-4 text-sm">正在提交；停止等待不撤销服务器事实。<Button variant="outline" onClick={() => abort.current?.abort()}>停止等待</Button></p> : null}
    {!recoveryOnly && <>
    <Button variant="outline" className="mt-3" disabled={pending || query.isFetching} onClick={reread}>重新读取当前状态</Button>
    {query.isPending || query.isFetching ? <ConsoleState kind="loading" title="正在读取提案详情">重新校验访问权限和当前修订。</ConsoleState>
      : query.isError ? <ReviewError error={query.error} recover={reread} />
      : conflict ? <ReviewError error={writeError} recover={reread} />
      : data ? <>
        {writeError && !uncertain ? <ReviewError error={writeError} content={data.policy==="product-content-review-v1"} /> : null}
        {!uncertain ? <TitleReviewControls key={`${data.revision}:${read}`} copyDraft={copyDraft} proposal={data} roles={roles} permissions={permissions} userId={userId} pending={pending || interactionLocked} decide={decide} apply={apply} /> : null}
        <TitleReviewDetail key={JSON.stringify([scope,proposalId,data.revision])} proposal={data} readCitations={async signal => {
          const fresh = await fetchProductTitleProposal({ userId, organizationId, proposalId, signal });
          return fresh.revision === data.revision && (!acceptsProposal || acceptsProposal(fresh)) ? fresh.knowledge : undefined;
        }} />
        {!uncertain && !pending && !writeError ? <OwnProductApplyReturn proposal={data} organizationId={organizationId} userId={userId}
          canReadOwnProducts={permissions.includes("workbench.collection.read")}
          renderAppliedCopyAction={interactionLocked ? undefined : renderAppliedCopyAction}
          renderAppliedContentAction={interactionLocked ? undefined : renderAppliedContentAction} /> : null}
      </> : <p role="status">当前无法在会话中查看这项审核，请打开原任务。</p>}
    </>}
  </>;
}

function OwnProductApplyReturn({ proposal, organizationId, userId, canReadOwnProducts, renderAppliedCopyAction, renderAppliedContentAction }: {
  proposal: ProductTitleProposal; organizationId: string; userId: string; canReadOwnProducts: boolean; renderAppliedCopyAction?: AppliedCopyAction;
  renderAppliedContentAction?: AppliedContentAction;
}) {
  // The authorized Review response already carries the immutable own binding.
  // Never accept a caller-provided return URL or infer own identity from a key.
  const own = proposal.policy === "product-content-review-v1" && proposal.state === "applied" && proposal.apply_receipt &&
    proposal.execution?.scope.OrganizationID === organizationId && proposal.execution.scope.ActorID === userId &&
    proposal.execution.binding.ContextKind === "own_product" && proposal.execution.binding.TargetPlatform === "product" &&
    isAcquisitionUUID(proposal.execution.binding.ContextID) ? proposal.execution.binding.ContextID : undefined;
  const client = useQueryClient();
  const refreshEligibility = useCallback(() => {
    void client.invalidateQueries({ queryKey: ["supply-market", userId, organizationId] });
  }, [client, userId, organizationId]);
  useEffect(() => { if (own) refreshEligibility(); }, [own, proposal.apply_receipt?.publication_id, refreshEligibility]);
  if (!own || !proposal.apply_receipt || proposal.policy !== "product-content-review-v1") return null;
  const fields = proposal.content.after;
  const listingAction = fields.length === 1 && proposal.apply_receipt.actor === userId
    ? fields[0].field === "title"
      ? renderAppliedCopyAction?.({itemId:own, version:proposal.apply_receipt.product_version, title:fields[0].value})
      : fields[0].field === "description" && proposal.apply_receipt.proposal_id === proposal.proposal_id
        ? renderAppliedCopyAction?.({itemId:own, version:proposal.apply_receipt.product_version, description:fields[0].value,
          reviewId:proposal.proposal_id, publicationId:proposal.apply_receipt.publication_id})
        : null
    : null;
  const contentAction = renderAppliedContentAction?.(proposal);
  return <section aria-label="自有商品应用结果" className="mt-4 space-y-3">
    <p>{listingAction ? (fields[0].field === "description" ? "描述已应用到自有商品。现在可以核对刊登资料。" : "标题已应用到自有商品。现在可以核对刊登资料。") : renderAppliedContentAction ? "文案已应用到自有商品。" : "自有商品内容已应用，返回优选申请后会重新核对当前资格。"}</p>
    {contentAction}
    <div className="flex flex-wrap gap-3">
      {listingAction}
      <Button asChild variant={listingAction ? "outline" : "default"}><Link href="/workbench/supply/applications/new" prefetch={false} onClick={refreshEligibility}>返回优选申请并刷新资格</Link></Button>
      <Button asChild variant="outline"><Link href={`/workbench/data/mine/own/${own}`} prefetch={false}>查看自有商品</Link></Button>
      {canReadOwnProducts && <Button asChild variant="outline">
        <Link href={{ pathname: sheinDraftPreparationHref, query: { item: own, version: proposal.apply_receipt.product_version } }} prefetch={false}>SHEIN 草稿准备</Link>
      </Button>}
    </div>
  </section>;
}

export function ReviewError({ error, recover, content }: { error: unknown; recover?: () => void; content?:boolean }) {
  const context = useWorkbenchContext();
  const alive = useRef(false);
  const [recovering, setRecovering] = useState(false);
  useEffect(() => { alive.current = true; return () => { alive.current = false; }; }, []);
  const messages: Record<string, string> = {
    PERMISSION_DENIED: content?"当前身份没有商品文案审核权限":"当前身份没有标题审核权限", permission_denied: content?"当前身份没有商品文案审核权限":"当前身份没有标题审核权限",
    AUTHENTICATION_REQUIRED: "登录状态已失效", ORGANIZATION_ACCESS_REVOKED: "当前企业访问已撤销", ORGANIZATION_ACCESS_DENIED: "当前企业访问被拒绝",
    ORGANIZATION_SUSPENDED: "当前企业已暂停访问", ORGANIZATION_CONTEXT_CHANGED: "企业上下文已变化", ORGANIZATION_SELECTION_REQUIRED: "请重新选择企业",
    stale_product_version: "资料已变化，请重新读取", operation_conflict: "资料已变化，请重新读取",
    INVALID_REQUEST: content?"请检查提交的商品文案":"请求内容不合法，请检查标题与提案标识", invalid_request: content?"请检查提交的商品文案":"请求内容不合法，请检查标题与提案标识", input_too_large: content?"文案或请求内容过长":"标题或请求内容过长", INPUT_TOO_LARGE: content?"文案或请求内容过长":"标题或请求内容过长",
    not_found: "提案不存在或当前身份不可读取", INVALID_UPSTREAM_RESPONSE: "提案响应不合法", DEADLINE_EXCEEDED: "读取提案超时", deadline_exceeded: "读取提案超时",
    DEPENDENCY_UNAVAILABLE: content?"商品文案审核服务暂不可用":"标题提案服务暂不可用", unavailable: content?"商品文案审核服务暂不可用":"标题提案服务暂不可用",
  };
  async function restore() {
    setRecovering(true); const next = await context.retry();
    if (!alive.current) return; setRecovering(false);
    const org = next?.organizations.find((item) => item.id === next.effectiveOrganizationId);
    if (next && !next.selectionRequired && next.user.id === context.user?.id && org?.id === context.effectiveOrganization?.id && JSON.stringify(org?.roles) === JSON.stringify(context.roles)) recover?.();
  }
  return <ConsoleState kind="error" title={messages[errorCode(error)] ?? "标题提案请求失败"}>
    {errorCode(error) === "stale_product_version"
      ? <p>原建议基于旧版本，未写入当前商品。请核对最新商品资料，只为仍缺少的内容重新发起请求。</p>
      : <p>未取得可用的当前结果。请重新授权读取；不会自动重发写请求。</p>}
    {recover && denied(error) ? <Button variant="outline" disabled={recovering} onClick={restore}>重新加载企业上下文</Button> : null}
  </ConsoleState>;
}

export { queryPolicy as reviewQueryPolicy, denied as reviewAccessDenied };
