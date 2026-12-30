"use client";

import { titleReportHref } from "@/lib/contracts/report-center";
import { sheinDraftPreparationHref } from "@/lib/workbench/listing-navigation";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import Link from "next/link";
import { useWorkbenchContext } from "@/components/providers/workbench-context-provider";
import { Button } from "@/components/ui/button";
import { canRepeatReviewAction, contentValueLabels, ValueDisplay } from "./content-review-presentation";
import { readProductReviewReceipt, applyProductTitleProposal, decideProductTitleProposal, fetchProductTitleProposal, ProductTitleReviewError } from "@/lib/api/product-title-review-client";
import { ConsoleState } from "../console/console-page";
import { reviewDraftRevoked, reviewAccessDenied as denied, reviewDraftIdentity, reviewTarget, sameReviewVersion, useReviewDraft } from "./review-draft";
import { TitleReviewControls, TitleReviewDetail } from "./title-review-detail";
import type { ContentValue, ProductContentProposal, ProductTitleProposal } from "@/lib/api/product-title-review";
import { isAcquisitionUUID } from "@/lib/contracts/product-acquisition";

const queryPolicy = { gcTime: 0, staleTime: 0, retry: false, refetchOnWindowFocus: false, refetchOnReconnect: false, refetchInterval: false } as const;
const errorCode = (error: unknown) => error instanceof ProductTitleReviewError ? error.code : "DEPENDENCY_UNAVAILABLE";
type Intent = { target: string; product: ProductTitleProposal["input"]; originalState: ProductTitleProposal["state"] } & ({ kind: "decision"; request: Omit<Parameters<typeof decideProductTitleProposal>[0], "signal"> } | { kind: "apply"; request: Omit<Parameters<typeof applyProductTitleProposal>[0], "signal"> });

function canRetry(intent: Intent, proposal: ProductTitleProposal, permissions: string[], userId: string) {
  if (intent.request.input.expected_revision !== proposal.revision || intent.originalState !== proposal.state ||
      intent.target !== reviewTarget(proposal) || intent.product.base_version !== proposal.input.base_version) return false;
  const action = intent.kind === "apply" ? "apply" : intent.request.input.action;
  return canRepeatReviewAction(proposal,action,permissions,userId);
}

function OriginalReviewAction({intent}: {intent: Intent}) {
  const input = intent.kind === "decision" ? intent.request.input : undefined;
  const label = input ? {accept:"接受提案",reject:"拒绝提案",edit:"保存编辑"}[input.action] : "应用到标准商品";
  return <div className="my-2 space-y-1 break-words">
    <p>原操作为{label}，提案修订 {intent.request.input.expected_revision}。</p>
    <p>原商品 {intent.product.product_key}，版本 {intent.product.base_version}。</p>
    {input?.action === "edit" && ("title" in input ? <p>原编辑标题为 {input.title}</p> :
      input.content.map(item=><div key={item.field}><strong>{contentValueLabels[item.field]}</strong><ValueDisplay {...item}/></div>))}
    {!input && <p>重新提交将尝试把该修订应用到标准商品，可能生成新的商品版本。</p>}
  </div>;
}

type AppliedOwnTitle = { itemId: string; version: string; title: string };
type AppliedOwnDescription = { itemId: string; version: string; description: string; reviewId: string; publicationId: string };
export type AppliedOwnCopy = AppliedOwnTitle | AppliedOwnDescription;
type AppliedContentAction = (proposal: ProductContentProposal) => ReactNode;
type AppliedCopyAction = (adopted: AppliedOwnCopy) => ReactNode;

type ProposalSessionProps = {
  proposalId: string; organizationId: string; scope: string; userId: string; roles: string[]; permissions:string[];
  onLocked: (locked: boolean) => void; onDenied: (error: unknown) => void; onChanged: (proposal: ProductTitleProposal) => void;
  titleReportAvailable?:boolean;
  interactionLocked?: boolean;
  recoveryOnly?: boolean;
  suspended?: boolean;
  acceptsProposal?: (proposal: ProductTitleProposal) => boolean;
  renderAppliedCopyAction?: AppliedCopyAction;
  renderAppliedContentAction?: AppliedContentAction;
};

export function ProposalSession(props: ProposalSessionProps) {
  const { effectiveMemberId } = useWorkbenchContext();
  const authority = reviewDraftIdentity(props.userId,props.organizationId,effectiveMemberId,props.proposalId,props.roles,props.permissions);
  return <AuthorizedReview key={authority} {...props} authority={authority} />;
}

function AuthorizedReview({ authority, proposalId, organizationId, scope, userId, roles, permissions, onLocked, onDenied, onChanged, titleReportAvailable = false, interactionLocked = false, recoveryOnly = false, suspended=false, acceptsProposal, renderAppliedCopyAction, renderAppliedContentAction }: ProposalSessionProps & { authority: string }) {
  const [read, setRead] = useState(0);
  const queryClient = useQueryClient();
  const [accessError, setAccessError] = useState<unknown>();
  const [writeError, setWriteError] = useState<unknown>();
  const [citationProblem, setCitationProblem] = useState<{error?:unknown}>();
  const [pending, setPending] = useState(false);
  const [advanced, setAdvanced] = useState(false);
  const [operation, setOperation] = useState<Intent>();
  const uncertain = !!operation;
  const [check, setCheck] = useState<"checking" | "failed" | {missingIn: string}>();

  const writing = useRef(false);
  const mounted = useRef(false);
  const abort = useRef<AbortController | undefined>(undefined);
  const latestScope = useRef(scope);
  useLayoutEffect(() => { latestScope.current = scope; }, [scope]);
  const queryKey = ["workbench", scope, "title-proposal", proposalId, read, authority];
  const query = useQuery({ ...queryPolicy, queryKey, enabled:!suspended, refetchOnReconnect: !pending, queryFn: ({ signal }) => fetchProductTitleProposal({ userId, organizationId, proposalId, signal }) });
  useEffect(() => { mounted.current = true; return () => { mounted.current = false; abort.current?.abort(); }; }, []);
  useEffect(() => { if (query.isError && denied(query.error)) onDenied(query.error); }, [query.isError, query.error, onDenied]);
  const data = query.data?.proposal_id === proposalId && (!acceptsProposal || acceptsProposal(query.data)) ? query.data : undefined;
  const reviewed = !suspended && !recoveryOnly && !interactionLocked && query.isSuccess && query.fetchStatus === "idle";
  const {copyDraft, previous, editCommitted, ready, blocked, original, markSent, unsent} = useReviewDraft(authority, reviewed && query.isFetchedAfterMount ? data : undefined, userId, permissions,
    [query.error,writeError,accessError,citationProblem?.error].some(reviewDraftRevoked));
  useLayoutEffect(() => {
    if (!original || !data || pending || operation || writing.current) return;
    setOperation({kind:"decision",target:reviewTarget(data),product:data.input,originalState:data.state,
      request:{userId,organizationId,proposalId,...original}});
    onLocked(true);
  },[original,data,pending,operation,userId,organizationId,proposalId,onLocked]);
  function reread() {
    if (writing.current) return;
    setAccessError(undefined); setCheck(undefined); setCitationProblem(undefined);
    setWriteError(undefined);
    setRead((old) => old + 1);
  }
  const sameTarget = operation && operation.request.userId === userId && operation.request.organizationId === organizationId &&
    operation.request.proposalId === proposalId;
  const missing = typeof check === "object" && check.missingIn === scope;
  const needsRead = check === "failed" || check === "checking" || !missing && (
    !!writeError && uncertain || writeError instanceof ProductTitleReviewError && (writeError.status === 404 || writeError.status >= 500));
  const visible = sameTarget && data && reviewed && !citationProblem && !needsRead && canRetry(operation, data, permissions, userId);
  const retry = visible && missing;

  async function verify() {
    if (!operation || !sameTarget || writing.current || interactionLocked || query.fetchStatus !== "idle") return;
    writing.current = true;
    setCheck("checking");
    const controller = new AbortController();
    abort.current = controller;
    try {
      const receipt = await readProductReviewReceipt({...operation.request, signal:controller.signal});
      if (!mounted.current || latestScope.current !== scope) return;
      // A receipt describes a past revision. Only a fresh authorized detail
      // can update the editor or the downstream Chat / listing actions.
      const current = await query.refetch({throwOnError:true});
      if (!mounted.current || latestScope.current !== scope || controller.signal.aborted) return;
      if (!current.data || (acceptsProposal && !acceptsProposal(current.data))) {
        setCheck("failed");
        return;
      }
      setCitationProblem(undefined);
      if (!receipt.found && current.data.revision === operation.request.input.expected_revision) {
        setCheck({missingIn:scope});
        return;
      }
      // A newer revision also closes this intent. The original expected
      // revision can no longer be applied, regardless of who advanced it.
      setAdvanced(!receipt.found);
      if (operation.kind === "decision" && operation.request.input.action === "edit") {
        editCommitted(operation.request.idempotencyKey);
      }
      setOperation(undefined); setWriteError(undefined); setCheck(undefined);
      onLocked(false); onChanged(current.data);
    } catch (error) {
      if (!mounted.current || latestScope.current !== scope) return;
      setCheck("failed");
      if (denied(error)) { setAccessError(error); onDenied(error); }
    } finally {
      writing.current = false;
      if (mounted.current) setCheck(previous => previous === "checking" ? "failed" : previous);
    }
  }
  async function submit(intent: Intent) {
    if (writing.current || interactionLocked || (operation && (operation !== intent || !retry))) return;
    const editing = intent.kind === "decision" && intent.request.input.action === "edit";
    if (editing && !uncertain && !markSent({key:intent.request.idempotencyKey})) return;
    writing.current = true; setAdvanced(false); setCheck(undefined); setPending(true); onLocked(true); setWriteError(undefined);
    const controller = new AbortController(); abort.current = controller;
    try {
      const next = intent.kind === "decision" ? await decideProductTitleProposal({ ...intent.request, signal: controller.signal }) : await applyProductTitleProposal({ ...intent.request, signal: controller.signal });
      if (!mounted.current) return;
      // A same-key retry can return an earlier committed revision.
      const current = uncertain && latestScope.current === scope ? (await query.refetch({throwOnError:true})).data : next;
      if (!mounted.current) return;
      setOperation(undefined); if (editing) editCommitted(intent.request.idempotencyKey); onLocked(false);
      if (latestScope.current !== scope) { setRead((old) => old + 1); return; }
      if (!uncertain) queryClient.setQueryData(queryKey, next);
      if (current && (!acceptsProposal || acceptsProposal(current))) onChanged(current);
    } catch (error) {
      if (!mounted.current) return;
      if (denied(error)) {
        if (editing && !uncertain && error instanceof ProductTitleReviewError && error.outcome !== "unknown") unsent();
        if (!uncertain && error instanceof ProductTitleReviewError && error.status === 403 && ["permission_denied", "PERMISSION_DENIED"].includes(error.code)) {
          onLocked(false);setWriteError(error);void query.refetch();return;
        }
        setAccessError(error);
        onLocked(uncertain);
        onDenied(error); return;
      }
      const rejectedConflict = error instanceof ProductTitleReviewError && error.outcome === "rejected" &&
        (error.code === "stale_product_version" || error.code === "operation_conflict");
      const unknown = (uncertain && !rejectedConflict) || !(error instanceof ProductTitleReviewError) || error.outcome === "unknown";
      if (editing && !unknown) unsent();
      setOperation(unknown ? intent : undefined); setWriteError(error); onLocked(unknown);
    } finally { if (mounted.current) { writing.current = false; setPending(false); } }
  }
  function decide(action: "accept" | "edit" | "reject", title?: string, content?: ContentValue[]) {
    if (!data || interactionLocked || uncertain || writing.current || query.isFetching) return;
    void submit({ target: reviewTarget(data), product: data.input, originalState: data.state, kind: "decision", request: { userId, organizationId, proposalId, idempotencyKey: crypto.randomUUID(), input: action === "edit" ? data.policy === "product-content-review-v1" ? {action,expected_revision:data.revision,content:content??[]} : { action, expected_revision: data.revision, title: title ?? "" } : { action, expected_revision: data.revision } } });
  }
  function apply() {
    if (!data || interactionLocked || data.state !== "accepted" || uncertain || writing.current || query.isFetching) return;
    void submit({ target: reviewTarget(data), product: data.input, originalState: data.state, kind: "apply", request: { userId, organizationId, proposalId, idempotencyKey: crypto.randomUUID(), input: { expected_revision: data.revision } } });
  }
  const conflict = writeError && ["stale_product_version", "operation_conflict"].includes(errorCode(writeError)) && !uncertain;
  const authorityError = accessError || (query.isError && denied(query.error) ? query.error : undefined);
  if(suspended)return null;
  if (authorityError) return <ReviewError error={authorityError} recover={reread} />;
  return <>
    {advanced && !recoveryOnly && <p role="status">提案修订已变化，原操作没有匹配的回执。请核对当前内容。</p>}
    {operation && <ConsoleState kind="error" title="结果待核实">
      <p>核实只查询原回执，不会重新提交。</p>
      {visible && <OriginalReviewAction intent={operation} />}
      {check === "failed" && <p>暂时无法核实，请稍后再查。</p>}
      {missing && <p>暂未查到原回执，原请求仍可能在处理中。{!retry && "当前无法确认原修订或权限，已暂停重提。"}</p>}
      <div className="flex flex-wrap gap-2">
        <Button variant="outline" disabled={!sameTarget || pending || check === "checking" || query.fetchStatus !== "idle" || interactionLocked} onClick={verify}>核实本次操作</Button>
        {retry && <Button disabled={pending} onClick={()=>void submit(operation)}>重新提交原操作</Button>}
      </div>
    </ConsoleState>}
    {pending ? <p role="status" className="my-4 text-sm">正在提交；停止等待不撤销服务器事实。<Button variant="outline" onClick={() => abort.current?.abort()}>停止等待</Button></p> : null}
    {!recoveryOnly && <>
    <Button variant="outline" className="mt-3" disabled={pending || query.isFetching} onClick={reread}>重新读取当前状态</Button>
    {query.isPending || query.fetchStatus !== "idle" ? <ConsoleState kind="loading" title="正在读取提案详情">重新校验访问权限和当前修订。</ConsoleState>
      : query.isError ? <ReviewError error={query.error} recover={reread} content />
      : citationProblem ? citationProblem.error ? <ReviewError error={citationProblem.error} content /> :
        <p role="status">提案修订已变化，请重新读取当前状态。</p>
      : conflict || needsRead && !uncertain ? <ReviewError error={writeError} recover={reread} />
      : needsRead ? null
      : data ? <>
        {!uncertain && previous}
        {writeError && !uncertain ? <ReviewError error={writeError} content={data.policy==="product-content-review-v1"} /> : null}
        {!uncertain && reviewed && query.isFetchedAfterMount && ready && !blocked && !denied(writeError) ? <TitleReviewControls key={JSON.stringify([reviewTarget(data),data.input.base_version,data.revision,data.state,read])} copyDraft={copyDraft} proposal={data} roles={roles} permissions={permissions} userId={userId} pending={pending || interactionLocked} decide={decide} apply={apply} /> : null}
        <TitleReviewDetail key={JSON.stringify([scope,proposalId,data.revision])} proposal={data} readCitations={async signal => {
          try {
            const fresh = await fetchProductTitleProposal({ userId, organizationId, proposalId, signal });
            if (signal.aborted || !mounted.current || latestScope.current !== scope) return;
            if (sameReviewVersion(data, fresh) && (!acceptsProposal || acceptsProposal(fresh))) return fresh.knowledge;
            setCitationProblem({});
          } catch (error) {
            if (signal.aborted || !mounted.current || latestScope.current !== scope) return;
            if (denied(error)) { setAccessError(error); onDenied(error); }
            else setCitationProblem({error});
          }
        }} />
        {titleReportAvailable && !pending && !uncertain && !interactionLocked && !writeError &&
          data.policy==="title-review-v1" && data.owner===userId &&
          permissions.includes("workbench.report.read") && permissions.includes("workbench.report.manage") &&
          <Button asChild variant="outline"><Link prefetch={false} href={titleReportHref(data.proposal_id,data.revision,data.state)}>保存为报告</Link></Button>}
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
    IDENTITY_CONTEXT_CHANGED: "登录身份已变化，请重新核对当前账号",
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
    if (next && !next.selectionRequired && next.effectiveMemberId === context.effectiveMemberId && next.user.id === context.user?.id && org?.id === context.effectiveOrganization?.id && JSON.stringify(org?.roles) === JSON.stringify(context.roles)) recover?.();
  }
  return <ConsoleState kind="error" title={messages[errorCode(error)] ??
    (error instanceof ProductTitleReviewError && error.status === 503 ? "商品文案审核服务暂不可用" : "商品文案审核请求失败")}>
    {error instanceof ProductTitleReviewError && error.status >= 500
      ? <p>请稍后重新读取当前状态。无需重新生成文案，系统不会自动重提操作。</p>
      : errorCode(error) === "stale_product_version"
      ? <p>原建议基于旧版本，未写入当前商品。请核对最新商品资料，只为仍缺少的内容重新发起请求。</p>
      : <p>未取得可用的当前结果。请重新授权读取；不会自动重发写请求。</p>}
    {recover && denied(error) ? <Button variant="outline" disabled={recovering} onClick={restore}>重新加载企业上下文</Button> : null}
  </ConsoleState>;
}

export { queryPolicy as reviewQueryPolicy, denied as reviewAccessDenied };
