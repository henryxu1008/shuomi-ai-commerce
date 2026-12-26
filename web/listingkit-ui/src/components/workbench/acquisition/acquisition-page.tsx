"use client";

import Link from "next/link";
import { useEffect, useMemo, useRef, useState } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import { useWorkbenchContext, type PendingAcquisitionIntent } from "@/components/providers/workbench-context-provider";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { AcquisitionAPIError, acquire1688, readAcquisition, readAcquisitionProduct, verify1688, type AcquisitionContext } from "@/lib/api/product-acquisition";
import { canonical1688Source, isAcquisitionUUID, type AcquisitionProduct, type AcquisitionResult } from "@/lib/contracts/product-acquisition";
import { productAgentOperationHref } from "@/lib/contracts/product-agent";
import { productContextLost } from "@/lib/api/product-agent";
import { findConsoleRoute } from "@/lib/workbench/console-navigation";
import { ConsolePage, ConsoleState } from "../console/console-page";
import {ProductAgentPanel} from "./product-agent-panel";
import {ProductImageSetPanel} from "./product-image-set-panel";
import { AcquisitionPlansPage } from "./acquisition-plans-page";

type PendingIntent = PendingAcquisitionIntent;

export function AcquisitionPage({ operationId,agentEnabled=false,knowledgeAvailable=false,plansEnabled=false,shouldAutoOpen }: { operationId?: string;agentEnabled?:boolean;knowledgeAvailable?:boolean;plansEnabled?:boolean;shouldAutoOpen?:()=>boolean }) {
  const context = useWorkbenchContext();
  const agentKind = useSearchParams().get("agent_kind");
  const scope = useMemo<AcquisitionContext | null>(() => {
    const userId = context.user?.id;
    const organizationId = context.effectiveOrganization?.id;
    return userId && organizationId ? { userId, organizationId } : null;
  }, [context.effectiveOrganization?.id, context.user?.id]);

  if (context.isLoading || context.isSwitching || !context.acquisitionIntentReady) return <ConsoleState kind="loading" title="正在确认企业上下文">采集只在服务端确认的当前企业中执行。</ConsoleState>;
  if (!scope || context.selectionRequired || context.error || context.blockingError) return <ConsoleState kind="error" title="企业或登录上下文不可用">请先确认登录身份与当前企业，再提交或读取采集结果。</ConsoleState>;

  const submittedIntent = context.pendingAcquisitionIntent;
  const sameIntentScope = submittedIntent?.userId === scope.userId && submittedIntent.organizationId === scope.organizationId;
  if (plansEnabled && !operationId && !sameIntentScope) return <AcquisitionPlansPage key={`${scope.userId}:${scope.organizationId}`} scope={scope} agentKind={agentKind} />;
  // The shell preserves a submitted key through workbench navigation, but an
  // intent is rendered or replayed only after its verified scope is restored.
  // The saved product, links and both Agent panels share the live product read.
  // Withdraw them together without resetting the separate acquisition form.
  if (operationId && !context.permissions.includes("product_sourcing.write"))
    return <ConsoleState kind="error" title="当前身份没有采集或读取权限。">请确认当前企业和商品采集权限。</ConsoleState>;
  const productAuthority = operationId ? [context.effectiveMemberId, [...context.roles].sort()] : null;
  const scopeKey = JSON.stringify([scope.userId, scope.organizationId, operationId, productAuthority]);
  return <ScopedAcquisitionPage key={scopeKey} operationId={operationId} agentEnabled={agentEnabled} knowledgeAvailable={knowledgeAvailable} scope={scope} initialIntent={sameIntentScope ? submittedIntent : null} foreignIntent={!!submittedIntent && !sameIntentScope} onIntentChange={context.setPendingAcquisitionIntent} agentKind={agentKind} shouldAutoOpen={shouldAutoOpen} />;
}

function ScopedAcquisitionPage({ operationId,agentEnabled,knowledgeAvailable, scope, initialIntent, foreignIntent, onIntentChange, agentKind,shouldAutoOpen }: { operationId?: string;agentEnabled:boolean;knowledgeAvailable:boolean; scope: AcquisitionContext; initialIntent: PendingIntent | null; foreignIntent: boolean; onIntentChange: (intent: PendingIntent | null) => boolean; agentKind?: string | null;shouldAutoOpen?:()=>boolean }) {
  const router = useRouter();
  const context = useWorkbenchContext();
  const [source, setSource] = useState(initialIntent?.source ?? "");
  const [recoveryID, setRecoveryID] = useState(operationId ?? "");
  const [pending, setPending] = useState<PendingIntent | null>(initialIntent);
  const [result, setResult] = useState<AcquisitionResult | null>(null);
  const [product, setProduct] = useState<AcquisitionProduct | null>(null);
  const [contextLost, setContextLost] = useState(false);
  const [error, setError] = useState<string | null>(() => operationId && !isAcquisitionUUID(operationId) ? "INVALID_ACQUISITION" : (initialIntent?.quotaPaused ? "DATA_QUOTA_INSUFFICIENT" : initialIntent ? "OUTCOME_UNKNOWN" : null));
  const [busy, setBusy] = useState(() => Boolean(operationId && isAcquisitionUUID(operationId)));
  const active = useRef(true);
  const inFlight = useRef(false);
  const abort = useRef<AbortController | null>(null);

  useEffect(() => {
    active.current = true;
    return () => { active.current = false; abort.current?.abort(); };
  }, []);

  useEffect(
    () => context.registerOrganizationSwitchGuard(() => !inFlight.current),
    [context],
  );

  useEffect(() => {
    if (!operationId || !isAcquisitionUUID(operationId) || contextLost) return;
    const controller = new AbortController();
    let active = true;
    void readAcquisitionProduct(operationId, scope, controller.signal).then((next) => {
      if (active) setProduct(next);
    }).catch((failure: unknown) => {
      if (!active) return;
      if (failure instanceof AcquisitionAPIError && productContextLost(failure.code, failure.status)) setContextLost(true);
      else setError(codeOf(failure));
    }).finally(() => { if (active) setBusy(false); });
    return () => { active = false; controller.abort(); };
  }, [operationId, scope, contextLost]);

  if (operationId && contextLost) return <ConsoleState kind="error" title="登录身份或企业已变化，请确认后重新读取。">
    <Button variant="outline" onClick={() => { setBusy(true); setError(null); setContextLost(false); }}>重新读取采集商品</Button>
  </ConsoleState>;
  if (operationId) return <ProductDetail operationId={operationId} agentEnabled={agentEnabled} knowledgeAvailable={knowledgeAvailable}
    product={product} busy={busy} error={error} onContextLost={() => { setProduct(null); setContextLost(true); }}/>;

  async function submit(verify = false) {
    if (!active.current || inFlight.current || foreignIntent) return;
    const canonical = canonical1688Source(source);
    if (!canonical) { setError("INVALID_ACQUISITION"); return; }
    const intent: PendingIntent = pending ?? { userId: scope.userId, organizationId: scope.organizationId, key: crypto.randomUUID(), source: canonical };
    if (!onIntentChange(intent)) { setError("ACQUISITION_INTENT_STORAGE_FAILED"); return; }
    const controller = new AbortController();
    abort.current = controller; inFlight.current = true; setPending(intent); setBusy(true); setError(null);
    try {
      const next = await (verify && !intent.quotaPaused ? verify1688(intent, controller.signal) : acquire1688(intent, controller.signal));
      if (!active.current) return;
      setResult(next);
      if (isTerminalAcquisitionResult(next)) {
        if (onIntentChange(null)) setPending(null);
        else setError("ACQUISITION_INTENT_STORAGE_FAILED");
      } else {
        setPending(intent); setError("OUTCOME_UNKNOWN");
      }
      if (next.outcome === "published" && shouldAutoOpen?.() !== false) router.push(productAgentOperationHref(next.operationId, agentKind));
    } catch (failure) {
      if (!active.current) return;
      const code = codeOf(failure);
      if (code === "DATA_QUOTA_INSUFFICIENT") {
        const paused = { ...intent, quotaPaused: true };
        setPending(paused); setError(onIntentChange(paused) ? code : "ACQUISITION_INTENT_STORAGE_FAILED");
      } else if (code === "ACQUISITION_CAPACITY") {
        setPending(intent); setError(code);
      } else if (isDefinitiveSubmissionFailure(code)) {
        if (onIntentChange(null)) { setPending(null); setError(code); }
        else setError("ACQUISITION_INTENT_STORAGE_FAILED");
      } else {
        setPending(intent); setError("OUTCOME_UNKNOWN");
      }
    } finally {
      if (abort.current === controller) abort.current = null;
      inFlight.current = false;
      if (active.current) setBusy(false);
    }
  }
  async function recover() {
    if (!active.current || inFlight.current) return;
    if (!isAcquisitionUUID(recoveryID)) { setError("INVALID_ACQUISITION"); return; }
    const controller = new AbortController();
    abort.current = controller; inFlight.current = true; setBusy(true); setError(null);
    try {
      const next = await readAcquisition(recoveryID, scope, controller.signal);
      if (!active.current) return;
      setResult(next);
      if (next.outcome === "published" && shouldAutoOpen?.() !== false) router.push(productAgentOperationHref(next.operationId, agentKind));
    } catch (failure) {
      if (active.current) setError(codeOf(failure));
    } finally {
      if (abort.current === controller) abort.current = null;
      inFlight.current = false;
      if (active.current) setBusy(false);
    }
  }

  return <>
    <Card className="space-y-4 p-5"><h2 className="text-base font-semibold">采集公开商品</h2>{foreignIntent ? <p role="status">另一个企业或身份下有尚未确认的采集请求。请恢复原上下文后使用原 key 核实。</p> : null}<form className="space-y-3" onSubmit={(event) => { event.preventDefault(); void submit(); }}><label className="grid gap-2" htmlFor="acquisition-source"><span>1688 商品页或 offer ID</span><Input id="acquisition-source" value={source} onChange={(event) => setSource(event.target.value)} disabled={busy || !!pending || foreignIntent} placeholder="https://detail.1688.com/offer/123.html" /></label><div className="flex gap-2"><Button type="submit" disabled={busy || !!pending || foreignIntent}>提交采集</Button>{pending?.quotaPaused ? <Button type="button" variant="outline" disabled={busy || foreignIntent} onClick={() => void submit()}>补足额度后使用原 key 重试</Button> : pending && (error === "OUTCOME_UNKNOWN" || error === "ACQUISITION_INTENT_STORAGE_FAILED" || error === "ACQUISITION_CAPACITY") ? <><Button type="button" variant="outline" disabled={busy || foreignIntent} onClick={() => void submit(true)}>使用原 key 核实</Button><Button type="button" variant="outline" disabled={busy || foreignIntent} onClick={() => void submit()}>继续原请求</Button></> : null}</div></form>{result ? <ResultState result={result} agentKind={agentKind} /> : null}{error ? <Failure code={error} /> : null}</Card>
    <Card className="mt-5 space-y-3 p-5"><h2 className="text-base font-semibold">找回采集结果</h2><p className="text-sm text-muted-foreground">粘贴操作 ID 仅读取该 ID 在当前身份和企业下的结果；不会创建新操作。</p><form className="flex max-w-xl gap-2" onSubmit={(event) => { event.preventDefault(); void recover(); }}><Input aria-label="操作 ID" value={recoveryID} onChange={(event) => setRecoveryID(event.target.value)} disabled={busy} /><Button type="submit" variant="outline" disabled={busy}>读取</Button></form></Card>
  </>;
}

function ProductDetail({ operationId,agentEnabled,knowledgeAvailable, product, busy, error, onContextLost }: { operationId: string;agentEnabled:boolean;knowledgeAvailable:boolean; product: AcquisitionProduct | null; busy: boolean; error: string | null; onContextLost: () => void }) {
  const context = useWorkbenchContext();
  const canUseChat = context.effectiveOrganization?.capabilities?.["workbench.chat.use"] === true;
  return <ConsolePage title="采集商品" breadcrumbs={findConsoleRoute(`/workbench/supply/acquisition/operation/${operationId}`)?.trail} actions={<><Button asChild variant="outline"><Link href="/workbench/supply/acquisition">继续采集</Link></Button>{agentEnabled && context.aiWorkbenchAvailable && context.aiWorkbenchPlanningReadiness === "AVAILABLE" && canUseChat && product && !busy && !error ? <Button asChild><Link href={`/workbench/ai/chat/new?operationId=${encodeURIComponent(operationId)}`} prefetch={false}>在硕米 Chat 讨论标题</Link></Button> : null}</>} description="此页按操作回执锁定的 Catalog version 显示，不提供通用商品搜索或编辑。">
    {busy ? <ConsoleState kind="loading" title="正在读取已发布的商品">正在确认操作、授权和精确 Catalog version。</ConsoleState> : error ? <Failure code={error} /> : product ? <CatalogFacts product={product} /> : <ConsoleState kind="unavailable" title="没有可读取的采集商品">该操作尚未产生已发布的 Catalog 快照。</ConsoleState>}
    {!busy&&!error&&product&&<ProductAgentPanel enabled={agentEnabled} knowledgeAvailable={knowledgeAvailable} operationId={operationId} productKey={product.productKey} catalogVersion={product.catalogVersion}
      onAccessLost={failure => { if (failure.contextLost) onContextLost(); }}/>}
    {!busy&&!error&&product&&<ProductImageSetPanel kind="acquisition" contextId={operationId}/>}
  </ConsolePage>;
}

function ResultState({ result,agentKind }: { result: AcquisitionResult;agentKind?:string|null }) {
  if(result.outcome === "published") return <p role="status">操作 {result.operationId}：采集完成。 <Link className="underline" prefetch={false} href={productAgentOperationHref(result.operationId,agentKind)}>查看采集商品</Link></p>;
  const labels: Record<AcquisitionResult["outcome"], string> = { acquiring: "正在采集", prepared: "正在发布", outcome_unknown: "结果待核实", published: "已发布，正在打开商品", failed: "采集失败" };
  return <p role="status">操作 {result.operationId}：{labels[result.outcome]}。</p>;
}
function CatalogFacts({ product }: { product: AcquisitionProduct }) {
  return <div className="space-y-5"><Card className="p-5"><h2 className="text-xl font-semibold">{product.title || "未提供标题"}</h2><p className="mt-2 text-sm text-muted-foreground">操作 {product.operationId} · Catalog 版本 {product.catalogVersion}</p></Card><Card className="p-5"><h2 className="font-semibold">来源与采集图片</h2>{product.sources.length ? <ul className="mt-3 list-disc space-y-1 pl-5">{product.sources.map((source, index) => <li key={`${source.url}:${index}`}>{source.platform || "未标注平台"}{source.url ? <> · <a className="underline" href={source.url} rel="noreferrer" target="_blank">查看来源</a></> : null}</li>)}</ul> : <p className="mt-3 text-sm text-muted-foreground">未提供来源记录。</p>}{product.images.length ? <ul className="mt-3 list-disc space-y-1 pl-5">{product.images.map((image, index) => <li key={`${image.url}:${index}`}><a className="underline" href={image.url} rel="noreferrer" target="_blank">图片候选 {index + 1}</a>{image.role ? `（${image.role}）` : ""}</li>)}</ul> : <p className="mt-3 text-sm text-muted-foreground">未采集到图片候选。</p>}</Card><Card className="p-5"><h2 className="font-semibold">规格与缺失信息</h2>{product.specifications.length ? <dl className="mt-3 grid gap-2 sm:grid-cols-2">{product.specifications.map((item, index) => <div key={`${item.name}:${index}`}><dt className="text-sm text-muted-foreground">{item.name}</dt><dd>{item.value}</dd></div>)}</dl> : <p className="mt-3 text-sm text-muted-foreground">未提供规格。</p>}{product.missingFacts.length ? <ul className="mt-4 list-disc space-y-1 pl-5 text-sm">{product.missingFacts.map((fact, index) => <li key={`${fact.field}:${index}`}>{fact.field}：{fact.reason}{fact.count ? `（共 ${fact.count} 处）` : ""}</li>)}</ul> : null}</Card>{product.warnings.length ? <Card className="p-5"><h2 className="font-semibold">采集警告</h2><ul className="mt-3 list-disc space-y-1 pl-5 text-sm">{product.warnings.map((warning, index) => <li key={`${warning.field}:${warning.code}:${index}`}>{warning.field}：{warning.code}{warning.count ? `（共 ${warning.count} 处）` : ""}</li>)}</ul></Card> : null}</div>;
}
function Failure({ code }: { code: string }) { const labels: Record<string, string> = { ACQUISITION_INTENT_STORAGE_FAILED: "无法保留原采集请求，请恢复浏览器存储后重试。", ACQUISITION_CAPACITY: "采集器繁忙或容量暂不可用，原请求已保留；请稍后使用原 key 核实或继续。", DATA_QUOTA_INSUFFICIENT: "可用数据条数不足，原请求已保留；请由管理员补充分配后使用原 key 重试。", OUTCOME_UNKNOWN: "原请求结果尚未确定；仅当仍持有原 key 和来源时可核实。", ACQUISITION_NOT_FOUND: "当前身份和企业下未找到该操作。", FORBIDDEN: "当前身份没有采集或读取权限。", INVALID_ACQUISITION: "请输入合法的 1688 商品页、offer ID 或操作 ID。", ACQUISITION_UNAVAILABLE: "采集结果暂不可用；未据此推断其已失败。" }; return <ConsoleState kind="error" title={labels[code] ?? "采集请求未完成"}>{code}</ConsoleState>; }
function codeOf(failure: unknown) { return failure instanceof AcquisitionAPIError ? failure.code : "ACQUISITION_UNAVAILABLE"; }
function isDefinitiveSubmissionFailure(code: string) {
  return code === "INVALID_ACQUISITION" || code === "SOURCE_TOO_LARGE" || code === "ACQUISITION_NOT_FOUND" || code === "SOURCE_UNAVAILABLE";
}
function isTerminalAcquisitionResult(result: AcquisitionResult) { return result.outcome === "published" || result.outcome === "failed"; }
