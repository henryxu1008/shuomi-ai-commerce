"use client";
import Link from "next/link";
import { analysisStopMessage, canLeaveResumeVerification, canRetryResume, matchesDecisionRequest, ownedDecisionUsage } from "@/lib/contracts/product-selection";
import { useEffect, useRef, useState, useSyncExternalStore } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Card } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  Table,
  TableHeader,
  TableHead,
  TableBody,
  TableRow,
  TableCell,
} from "@/components/ui/table";
import { useWorkbenchContext } from "@/components/providers/workbench-context-provider";
import {
  configurationRequest,
  type ConfigurationScope,
} from "@/lib/api/agent-configuration";
import { MarketAPIError } from "@/lib/api/supply-market";
import {
  inspectSelection,
  prepareSelection,
  readSelectionPreparation,
  executeSelection,
  readSelectionRun,
} from "@/lib/api/product-selection";
import {
  matchesSelectionInput,
  selectionIntentSchema,
  selectionInputSchema,
  selectionPrepareSchema,
  selectionPointerSchema,
  selectionSavedPreparationSchema,
  selectionRecentSchema,
  type SelectionIntent,
  type SelectionInspection,
  type SelectionPreparation,
} from "@/lib/contracts/product-selection";
import type { CollectionItem } from "@/lib/contracts/product-collection";
import type { CatalogEntry } from "@/lib/contracts/agent-configuration";
import { executionModeViewSchema } from "@/lib/contracts/execution-mode";
import { CollectionPicker } from "../pod/collection-picker";
import { CollectionProductImage } from "../collections/collection-product-image";
import productGrid from "../collections/product-grid.module.css";
import { preparedRunActions } from "./prepared-run";
import { useResourcePending } from "../resources/resource-pending";
import { configurationError } from "./agent-configuration-hooks";
import { executionModeLabels } from "./execution-mode-settings";
import styles from "./agents.module.css";

export function ProductSelectionFlow({
  scope,
  entry,
  nonce,
  initialItems = [],
  productLayout,
}: {
  scope: ConfigurationScope;
  entry?: CatalogEntry;
  nonce: number;
  initialItems?: CollectionItem[];
  productLayout?: "grid";
}) {
  const context = useWorkbenchContext();
  const queries = useQueryClient();
  const pending = useResourcePending(
    {
      expectedUserId: scope.userId,
      expectedOrganizationId: scope.organizationId,
    },
    ["product-selection"],
    selectionIntentSchema,
    { storage: "local", maxLength: 16384 },
  );
  const [selected, setSelected] = useState<CollectionItem[]>(() => initialItems.filter(item => item.source.kind !== "shein_us_data")),
    [goal, setGoal] = useState(
      "请根据真实事实，用中文比较商品并指出缺失信息。",
    ),
    [facts, setFacts] = useState<SelectionInspection>(),
    [busy, setBusy] = useState(false),
    [failure, setFailure] = useState<unknown>(),
    [abandonedPreparation, setAbandonedPreparation] = useState(""),
    [after, setAfter] = useState(""),
    [chosenRun, setChosenRun] = useState<{
      contextId: string;
      key: string;
    } | null>(null);
  const active = useRef(true),
    flight = useRef(false),
    controller = useRef<AbortController | null>(null);
  const cacheKey =
    "product.selection.prepared:" +
    JSON.stringify([scope.userId, scope.organizationId]);
  const cacheRaw = useSyncExternalStore(
    (listener) => {
      window.addEventListener("storage", listener);
      window.addEventListener("resource-pending", listener);
      return () => {
        window.removeEventListener("storage", listener);
        window.removeEventListener("resource-pending", listener);
      };
    },
    () => {
      try {
        return localStorage.getItem(cacheKey) ?? "";
      } catch {
        return "unreadable";
      }
    },
    () => "",
  );
  let cached: Pick<SelectionPreparation,"input"> | undefined,
    cacheFailed = false;
  if (cacheRaw) {
    try {
      if (cacheRaw.length > 16384) throw new Error();
      cached = selectionPointerSchema.parse(JSON.parse(cacheRaw));
    } catch {
      cacheFailed = true;
    }
  }
  useEffect(() => {
    active.current = true;
    return () => {
      active.current = false;
      controller.current?.abort();
    };
  }, []);
  const register = context.registerOrganizationSwitchGuard;
  useEffect(
    () => register(() => !flight.current && !pending.command && !pending.error),
    [register, pending.command, pending.error],
  );
  const keys = ["product-selection", scope.userId, scope.organizationId, context.effectiveMemberId];
  const mode = useQuery({
    queryKey: [...keys, "mode", nonce],
    queryFn: ({ signal }) =>
      configurationRequest(
        scope,
        "execution-modes/registered_agent/product.selection.agent",
        executionModeViewSchema,
        { signal },
      ),
    enabled: !!entry && entry.agent.activation !== "NOT_ENABLED",
  });
  const recent = useQuery({
    queryKey: [...keys, "recent", after, nonce],
    queryFn: ({ signal }) =>
      configurationRequest(
        scope,
        "product.selection.agent/recent-runs?pageSize=20" +
          (after ? "&cursor=" + after : ""),
        selectionRecentSchema,
        { signal },
      ),
    enabled: !entry || entry.canReadRuns,
    retry:false,
  });
  // Reopening a tab must reauthorize the member and every original source.
  // The local cache only identifies the intent, never the execution authority.
  const restored = useQuery({
    queryKey: [...keys, "receipt", cached?.input.contextId, cached?.input.requestKey],
    queryFn: ({signal}) => readSelectionPreparation(scope,cached!.input.contextId,cached!.input.requestKey,signal),
    enabled: !!cached,
    retry:false,
    staleTime: Infinity,
    gcTime:0,
  });
  const waiting = entry && pending.command?.kind === "prepare" ? pending.command : null;
  const decision = entry && pending.command?.kind !== "prepare" ? pending.command : null;
  const saved = cached && restored.data && !restored.error && !waiting &&
    matchesSelectionInput(cached.input, restored.data.input) &&
    (!decision || (decision.kind === "start" && matchesDecisionRequest(decision, restored.data)))
    ? {input:cached.input, prepared:restored.data} : undefined;
  const currentPointer = waiting ? null : decision ?? chosenRun ?? (saved
    ? {contextId:saved.prepared.contextId, key:saved.prepared.requestKey}
    : null);
  const run = useQuery({
    queryKey: [...keys, "run", currentPointer?.contextId, currentPointer?.key],
    queryFn: async ({ signal }) => {
      const result = await readSelectionRun(scope, currentPointer!.contextId, currentPointer!.key, signal);
      if (decision && !matchesDecisionRequest(decision, result))
        throw new MarketAPIError("OUTCOME_UNKNOWN", 502);
      return result;
    },
    enabled: !!currentPointer,
    staleTime: 0,
    retry:false,
    refetchInterval: (q) => (q.state.data?.phase === "running" ? 3000 : false),
    refetchIntervalInBackground: false,
  });
  const actions = preparedRunActions(saved?.prepared, currentPointer, run);
  const unavailable = busy || !pending.ready || pending.error || cacheFailed;
  const locked = unavailable || !!pending.command || (!!cached && !saved);
  const textReady = !!entry && entry.capabilities.some(
    (c) => c.id === "text.generate" && c.readiness === "AVAILABLE",
  );
  const factsReady = !!entry && entry.capabilities.some(c => c.id === "product.selection.inspect" && c.readiness === "AVAILABLE");
  const goalCheck = selectionPrepareSchema.shape.goalSummary.safeParse(goal.trim());
  const input = () => selectionInput(selected);
  const selectedFactsMatch = selected.length >= 2 && matchesFacts(facts, selected.map(candidate));
  const preparedFactsMatch = !!saved && matchesFacts(facts, saved.input.candidates);
  const currentMode = !mode.error && !mode.isFetching ? mode.data : undefined;
  const preparedModeMatch = !!saved && saved.prepared.modeRevision === currentMode?.revision;
  const canAnalyze = !!entry?.canUse && entry.agent.activation === "ENABLED" && textReady && factsReady && !!currentMode;
  const canStart = canAnalyze && !restored.isFetching && actions.canStart && preparedFactsMatch && preparedModeMatch;
  const originalRun = run.data && !run.error && (!decision || matchesDecisionRequest(decision, run.data))
    ? run.data : undefined;
  const canResume = canAnalyze && !run.isFetching && originalRun?.phase === "interrupted" &&
    originalRun.canResume === true && (originalRun.usageStatus === "observed" || originalRun.usageStatus === "not_sent") &&
    originalRun.modeRevision === currentMode?.revision && originalRun.executionMode === currentMode?.mode;
  // A run may pause before its first provider call. Only the owner's frozen
  // input can identify the candidates when no inspection has been recorded.
  const earlyResume = decision?.kind === "resume" && originalRun?.usageStatus === "not_sent" &&
    !originalRun.inspection && canRetryResume(decision, originalRun) ? decision : null;
  const prior = useQuery({
    queryKey: [...keys, "receipt", earlyResume?.contextId, earlyResume?.key],
    queryFn: ({signal}) => readSelectionPreparation(scope, earlyResume!.contextId, earlyResume!.key, signal),
    enabled: !!earlyResume, retry: false, gcTime: 0,
  });
  const resumeInput = earlyResume && prior.data && !prior.error && !prior.isFetching &&
    matchesDecisionRequest(earlyResume, prior.data) && prior.data.billingMode === "usage_only" &&
    prior.data.modeRevision === originalRun?.modeRevision && prior.data.input.goalSummary === originalRun.goalSummary
    ? prior.data.input : undefined;
  const runFacts = originalRun?.inspection ?? (resumeInput && matchesFacts(facts, resumeInput.candidates) ? facts : undefined);
  function savePreparation(value: SelectionPreparation) {
    selectionSavedPreparationSchema.parse(value);
    const raw = JSON.stringify(selectionPointerSchema.parse(value));
    queries.setQueryData([...keys,"receipt",value.input.contextId,value.input.requestKey],value.prepared);
    localStorage.setItem(cacheKey, raw);
    if (localStorage.getItem(cacheKey) !== raw)
      throw new Error("无法保留原准备结果");
    window.dispatchEvent(new Event("resource-pending"));
  }
  const conflictingPreparation = cacheFailed || (!!waiting && !!cached && !matchesSelectionInput(cached.input, waiting.body));
  const receipt = useQuery({
    queryKey:[...keys,"preparation",waiting?.body.contextId,waiting?.key],
    queryFn:async ({signal})=>{
      if(!waiting) throw new Error("当前没有待核实的准备。");
      const data=await readSelectionPreparation(scope,waiting.body.contextId,waiting.key,signal);
      signal.throwIfAborted();
      if(!active.current || flight.current || conflictingPreparation || !currentIntent(waiting)) return data;
      if(!matchesSelectionInput(waiting.body,data.input)) throw new Error("原准备与当前商品或目标不一致，请保留原请求并核实。");
      savePreparation({input:waiting.body,prepared:data});
      pending.clear(waiting);
      return data;
    },
    enabled:!!waiting && !busy && !conflictingPreparation,
    retry:false,
    gcTime:0,
    refetchOnWindowFocus:false,
  });
  const missingReceipt = !cached && !receipt.data && receipt.fetchStatus === "idle" &&
    receipt.error instanceof MarketAPIError && receipt.error.status === 404 && receipt.error.code === "NOT_FOUND";
  const waitingFactsMatch = !!waiting && factsReady && missingReceipt && matchesFacts(facts, waiting.body.candidates);
  const canRetry = !unavailable && (waiting
    ? waitingFactsMatch && canAnalyze && waiting.body.expectedModeRevision === currentMode?.revision
    : decision?.kind === "resume"
      ? canResume && !!originalRun && !!runFacts && canRetryResume(decision, originalRun) &&
        decision.body.feedback === originalRun.goalSummary
      : decision?.kind === "start" && canStart);

  async function inspect() {
    if (flight.current || !factsReady || !currentIntent()) return;
    flight.current = true;
    setBusy(true);
    setFailure(undefined);
    const abort = new AbortController();
    controller.current = abort;
    try {
      // A project can open the same viewer with a completely different group of items.
      const original = waiting?.body ?? resumeInput ?? saved?.input;
      const request = original ? {contextId:original.contextId,candidates:original.candidates} : input();
      setFacts(undefined);
      const result = await inspectSelection(scope, request, abort.signal);
      if (!matchesFacts(result, request.candidates))
        throw new Error("商品或版本与原请求不一致，请核实原资料。");
      if (active.current) {
        setChosenRun(null);
        setFacts(result);
      }
    } catch (e) {
      if (active.current) setFailure(e);
    } finally {
      flight.current = false;
      if (active.current) setBusy(false);
    }
  }
  async function send(intent: SelectionIntent) {
    if (!entry || flight.current || !active.current || !pending.ready) return;
    const verifying = !!pending.command;
    const allowed = verifying ? canRetry :
      intent.kind === "start" ? canStart : intent.kind === "resume" ? canResume : prepareAllowed;
    if (!allowed || !currentIntent()) {
      setFailure(new Error("请核对原商品、比较目标和当前权限。"));
      return;
    }
    flight.current = true;
    setBusy(true);
    setFailure(undefined);
    const abort = new AbortController();
    controller.current = abort;
    try {
      if (!verifying) pending.persist(intent);
      if (intent.kind === "prepare") {
        const prepared = await prepareSelection(scope, intent, abort.signal);
        if (
          prepared.contextId !== intent.body.contextId ||
          prepared.requestKey !== intent.key
        )
          throw new MarketAPIError("OUTCOME_UNKNOWN", 502);
        // Another tab can abandon this free preparation while its POST is in flight.
        if (active.current && currentIntent(intent)) {
          savePreparation({ input: intent.body, prepared });
          setChosenRun({
            contextId: prepared.contextId,
            key: prepared.requestKey,
          });
          pending.clear(intent);
        }
      } else {
        setChosenRun({ contextId: intent.contextId, key: intent.key });
        const result = await executeSelection(scope, intent, abort.signal);
        if (
          !matchesDecisionRequest(intent, result) ||
          (intent.kind === "resume" && BigInt(result.revision) <= BigInt(intent.body.revision))
        )
          throw new MarketAPIError("OUTCOME_UNKNOWN", 502);
        if (active.current && currentIntent(intent)) {
          queries.setQueryData(
            [...keys, "run", intent.contextId, intent.key],
            result,
          );
          pending.clear(intent);
          await recent.refetch();
        }
      }
    } catch (e) {
      if (active.current) {
        setFailure(e);
        if (e instanceof MarketAPIError && e.status === 409 && ["REVISION_MISMATCH", "CONFIGURATION_CHANGED"].includes(e.code)) void mode.refetch();
        if (
          e instanceof MarketAPIError &&
          e.code !== "OUTCOME_UNKNOWN" &&
          (intent.kind !== "prepare" || ["REVISION_MISMATCH","CONFIGURATION_CHANGED","INVALID_REQUEST"].includes(e.code)) &&
          !verifying && currentIntent(intent) &&
          [400, 403, 404, 409, 412, 422].includes(e.status)
        )
          pending.clear(intent);
        else if (intent.kind !== "prepare") {
          // A 404 observed before the POST cannot authorize another dispatch.
          await run.refetch();
        }
      }
    } finally {
      flight.current = false;
      if (active.current) setBusy(false);
    }
  }
  async function verify(leave = false) {
    const intent = pending.command;
    if (!intent || flight.current || !currentIntent()) return;
    if (intent.kind === "prepare") {
      if (conflictingPreparation) return;
      await receipt.refetch();
      return;
    }
    flight.current = true;
    setBusy(true);
    setFailure(undefined);
    try {
      const contextId = intent.contextId;
      const {data: result} = await run.refetch({throwOnError:true});
      if (!active.current || !currentIntent()) return;
      if (!result || !matchesDecisionRequest(intent, result)) throw new MarketAPIError("OUTCOME_UNKNOWN", 502);
      setChosenRun({ contextId, key: intent.key });
      if (
        intent.kind === "start" ||
        BigInt(result.revision) > BigInt(intent.body.revision) ||
        (leave && canLeaveResumeVerification(intent, result))
      )
        pending.clear(intent);
      else if (!canLeaveResumeVerification(intent, result)) {
        if (earlyResume && !resumeInput) await prior.refetch();
        if (active.current) setFailure(new Error("原继续请求尚未确认，请稍后再次核实。"));
      }
    } catch (e) {
      if (active.current) setFailure(e);
    } finally {
      flight.current = false;
      if (active.current) setBusy(false);
    }
  }
  function currentIntent(expected: SelectionIntent | null = pending.command) {
    try {
      return JSON.stringify(pending.read()) === JSON.stringify(expected && selectionIntentSchema.parse(expected)) &&
        (localStorage.getItem(cacheKey) ?? "") === cacheRaw;
    } catch {
      return false;
    }
  }
  function clearPreparation() {
    if (locked || !actions.canClear || !currentIntent()) return;
    localStorage.removeItem(cacheKey);
    window.dispatchEvent(new Event("resource-pending"));
    setChosenRun(null);
    setFacts(undefined);
  }
  const display = run.data ? runFacts :
    waiting ? (waitingFactsMatch ? facts : undefined) :
    (decision && (!actions.canStart || !preparedFactsMatch)) || (cached && !saved) || (run.error && !actions.canStart) ||
      (chosenRun && !actions.current) ? undefined : facts;
  const prepareAllowed =
    canAnalyze &&
    !locked &&
    !saved &&
    selectedFactsMatch && goalCheck.success;
  return (
    <Card className={styles.panel}>
      {entry ? <><h2>选品对比</h2>
      <p>
        选择 2–5
        个已保存商品，先查看原始事实，再生成有引用的建议。缺少销量、完整成本或当前供货事实时会明确列出。
      </p></> : null}
      {failure && !(saved && !pending.command && failure instanceof MarketAPIError && failure.code==="OUTCOME_UNKNOWN") ? (
        <p role="alert">
          {failure instanceof Error && !(failure instanceof MarketAPIError)
            ? failure.message
            : configurationError(failure)}
        </p>
      ) : null}
      {cacheFailed || pending.error ? (
        <p role="alert">原请求记录无法读取，请恢复浏览器存储后再继续。</p>
      ) : null}
      {abandonedPreparation ? <p role="status">已放弃本页准备 {abandonedPreparation}。不会启动分析，也不会删除已形成的原回执。</p> : null}
      {cached && !saved && !waiting && decision?.kind !== "resume" ? <p role="status">{restored.isFetching ? "正在核实原准备…" : "暂时无法核实原准备，已保留请求编号。"}<Button disabled={restored.isFetching} onClick={()=>void restored.refetch()}>核实原准备</Button></p> : null}
      {entry && !cached && !pending.command && !cacheFailed ? (
        <>
          <SelectionPicker scope={scope} productLayout={productLayout} selected={selected}
            locked={locked} factsReady={factsReady} inspect={inspect}
            onChange={(items) => { setSelected(items); setFacts(undefined); }} />
          <label className="mt-4 block">
            本次比较目标
            <Input
              aria-label="本次比较目标"
              value={goal}
              disabled={locked}
              onChange={(e) => setGoal(e.target.value)}
            />
          </label>
          {!goalCheck.success ? <p>请填写简短、明确的比较目标；内容过长时请精简。</p> : null}
          <Button
            disabled={!prepareAllowed}
            onClick={() => {
              const key = crypto.randomUUID();
              void send({
                kind: "prepare",
                key,
                body: {
                  ...input(),
                  requestKey: key,
                  expectedModeRevision: mode.data!.revision,
                  goalSummary: goalCheck.success ? goalCheck.data : "",
                },
              });
            }}
          >
            准备分析
          </Button>
        </>
      ) : null}
      {entry && !factsReady ? <p>事实读取需要当前企业的智能体使用和我的数据读取权限。</p> : null}
      {!textReady && factsReady ? (
        <p>AI 分析需要当前企业的独立模型配置；可以先读取候选事实。</p>
      ) : null}
      {!entry && saved ? <p>已找回原准备。比较目标为“{saved.input.goalSummary}”。本页仅供查看。</p> : null}
      {entry && saved ? (
        <section className="space-y-3 rounded-xl border p-4">
          <h3>确认本次分析</h3>
          <p>{saved.input.goalSummary}</p>
          <p>
            候选 {saved.input.candidates.length} 个 · 准备权限版本 {saved.prepared.modeRevision} · 当前模式{" "}
            {currentMode ? executionModeLabels[currentMode.mode] : "待核对"} ·
            {saved.prepared.billingMode==="usage_only" ? <>最多调用 2 次，处理上限 {saved.prepared.maximumTokens} tokens。企业自有模型由企业向厂商付费，不消耗硕米 AI 点数。</> : <>单次调用费用估算最多{" "}
            {(saved.prepared.maximumCallCostMicros / 1000000).toFixed(6)}{" "}
            {saved.prepared.currency} · 本次费用估算上限{" "}
            {(saved.prepared.maximumCostMicros / 1000000).toFixed(6)}{" "}
            {saved.prepared.currency}</>}
          </p>
          {saved.prepared.billingMode==="platform_points" && saved.prepared.referencePriceVersion ? <p>参考价版本：{saved.prepared.referencePriceVersion}。估算不代表厂商最终账单。</p> : null}
          <p>建议保存在原运行历史，所有模式均只分析，不采购或修改商品。</p>
          {!preparedModeMatch ? <p role="alert">权限模式已变化或待核对，请重新准备；原请求编号和运行保留。</p> : null}
          {!run.data && !preparedFactsMatch ? <><p>请先核对本次准备对应的商品事实。</p><Button variant="outline" disabled={unavailable || !factsReady || (!!decision && !actions.canStart)} onClick={()=>void inspect()}>核对确认依据</Button></> : null}
          {!actions.current ? (
            <Button variant="outline" disabled={locked} onClick={() => setChosenRun({contextId:saved!.prepared.contextId,key:saved!.prepared.requestKey})}>
              返回待确认的对比
            </Button>
          ) : null}
          <Button
            disabled={locked || !canStart}
            onClick={() =>
              void send({
                kind: "start",
                key: saved!.prepared.requestKey,
                contextId: saved!.prepared.contextId,
                body: {
                  configurationSnapshotRef:
                    saved!.prepared.configurationSnapshotRef,
                },
              })
            }
          >
            确认生成建议
          </Button>
          {actions.unavailable && <p role="status">暂时无法核实本次运行，已保留原请求。</p>}
          {actions.current && !actions.canClear && (
            <Button variant="outline" disabled={locked || run.isFetching} onClick={() => void run.refetch()}>
              核实本次对比
            </Button>
          )}
          <Button
            variant="outline"
            disabled={locked || !actions.canClear}
            onClick={clearPreparation}
          >
            准备另一组对比
          </Button>
        </section>
      ) : null}
      {entry && pending.command ? (
        <section className="space-y-3 rounded-xl border p-4">
          <p className="break-all">保留原请求 {pending.command.key}。核实只查询原结果，不会自动发起另一笔分析。</p>
          {waiting ? <>
            {conflictingPreparation && <p>当前还保留着另一份准备，不能覆盖。请先核对其他页面的记录。</p>}
            {receipt.error ? <p role="status">{missingReceipt
              ? "暂未查到准备回执，原请求可能仍在处理。重试只提交原准备，不会启动分析或产生模型费用。"
              : "暂时无法核实原准备，已保留请求编号。"}</p> : null}
            {missingReceipt && <>
              {waitingFactsMatch ? <>
                <p className="break-all">原比较目标 {waiting.body.goalSummary}</p>
                <p>原候选 {waiting.body.candidates.length} 个，详见已保存原始事实。准备权限版本 {waiting.body.expectedModeRevision}。</p>
                {currentMode && waiting.body.expectedModeRevision !== currentMode.revision &&
                  <p>权限模式已变化，请放弃本页准备后重新选择。</p>}
              </> : <>
                <p>请先按原请求核对 {waiting.body.candidates.length} 个商品及其版本。</p>
                <Button variant="outline" disabled={unavailable || !factsReady} onClick={() => void inspect()}>核对原商品</Button>
              </>}
            </>}
          </> : <>
            {decision?.kind === "start" && !saved && <p>未核实原准备和预算，只能查询原运行。</p>}
            {decision?.kind === "resume" && originalRun && (runFacts
              ? <p className="break-all">继续原运行的第 {decision.body.revision} 版，原目标 {decision.body.feedback}</p>
              : resumeInput ? <Button variant="outline" disabled={unavailable || !factsReady} onClick={() => void inspect()}>核对原商品</Button>
                : <p>暂时无法核实原商品，只能查询原运行。</p>)}
            <p>重试会按原请求{decision?.kind === "resume" ? "继续" : "启动"}分析，可能产生费用。</p>
          </>}
          {display && <ul aria-label="原请求商品" className="space-y-1">
            {display.products.map(({ref, facts}) => (
              <li key={ref.ItemID} className="break-all">
                <Link className="underline" prefetch={false} href={"/workbench/data/mine?item=" + ref.ItemID}>
                  {String(facts.find(f => f.path === "title")?.value ?? ref.ItemID)}
                </Link>{" "}· 商品修订 {ref.ItemRevision} · 原资料版本 {ref.CatalogVersion}
              </li>
            ))}
          </ul>}
          <Button disabled={busy || (!!waiting && conflictingPreparation)} onClick={() => void verify()}>
            核实原请求
          </Button>
          <Button variant="outline" disabled={!canRetry} onClick={() => void send(pending.command!)}>
            {waiting ? "重试原准备" : "重试原请求"}
          </Button>
          {pending.command.kind === "resume" && run.data && !run.error && !run.isFetching &&
            canLeaveResumeVerification(pending.command, run.data) ? <>
              <p>上次继续请求是否生效仍需查看原记录。退出只关闭本页提示，不会再次提交。</p>
              <Button variant="outline" disabled={busy} onClick={() => void verify(true)}>保留记录并退出核实</Button>
            </> : null}
          {pending.command.kind === "prepare" ? <Button variant="outline" disabled={busy || !pending.ready} onClick={() => {
            const intent = pending.command;
            if (!intent || intent.kind !== "prepare" || flight.current) return;
            try {
              pending.clear(intent);
              setAbandonedPreparation(intent.key);
              setSelected([]);
              setFacts(undefined);
              setChosenRun(null);
              setFailure(undefined);
            } catch (error) { setFailure(error); }
          }}>放弃本页准备</Button> : null}
        </section>
      ) : null}
      {busy ? <p role="status">正在处理原请求…</p> : null}
      {display ? <FactTable inspection={display} productLayout={productLayout} /> : null}
      {run.data && originalRun ? (
        <section className="space-y-3">
          <h3>
            {run.data.validated
              ? "建议已生成"
              : run.data.phase === "running"
                ? "分析执行中"
                : "分析尚未完成"}
          </h3>
          <p>
            {run.data.goalSummary} ·{" "}
            {executionModeLabels[run.data.executionMode]}
          </p>
          {run.data.stopReason ? <p>{analysisStopMessage(run.data.stopReason)}</p> : null}
          {run.data.billingMode==="usage_only" ? <p>企业自有模型，不消耗硕米 AI 点数。{ownedDecisionUsage(run.data)}</p> : run.data.usageStatus === "unknown_reserved" ? (
            <p>原操作结果或费用待核实，请保留原请求。</p>
          ) : (
            <p>
              已观察 {run.data.tokens} tokens，费用估算{" "}
              {(run.data.costMicros / 1000000).toFixed(6)} {run.data.currency}
            </p>
          )}
          {run.data.validated && run.data.proposal ? (
            <>
              <p>AI 建议：{run.data.proposal.overview}</p>
              {run.data.proposal.recommendedItemId ? (
                <p>
                  建议优先核实：
                  {String(
                    run.data.inspection?.products
                      .find(
                        (p) =>
                          p.ref.ItemID ===
                          run.data!.proposal!.recommendedItemId,
                      )
                      ?.facts.find((f) => f.path === "title")?.value ??
                      run.data.proposal.recommendedItemId,
                  )}
                </p>
              ) : null}
              {run.data.proposal.assessments.map((a) => (
                <section key={a.itemId}>
                  <h4>
                    {(run
                      .data!.inspection?.products.find(
                        (p) => p.ref.ItemID === a.itemId,
                      )
                      ?.facts.find((f) => f.path === "title")
                      ?.value as string) || a.itemId}
                  </h4>
                  <p>{a.advice}</p>
                  <ul>
                    {a.evidenceIds.map((id) => {
                      const f = run
                        .data!.inspection?.products.find(
                          (p) => p.ref.ItemID === a.itemId,
                        )
                        ?.facts.find((f) => f.id === id);
                      return (
                        <li key={id}>
                          依据：{f ? factLabel(f.path) : "未知"} ·{" "}
                          {savedFactValue(f)}
                        </li>
                      );
                    })}
                  </ul>
                </section>
              ))}
            </>
          ) : null}
          {run.data.unresolved.length ? (
            <p>未解决信息：{run.data.unresolved.join("；")}</p>
          ) : null}
          {run.data.phase === "interrupted" && run.data.canResume === false ? (
            <p role="status" aria-label="分析已暂停">
              本次分析已暂停，无法继续。请先核对缺失信息。如需重新分析，请重新选择商品并确认预算。
            </p>
          ) : null}
          {entry && run.data.canResume === true && run.data.phase === "interrupted" ? (
            <Button
              disabled={locked || !canResume}
              onClick={() =>
                void send({
                  kind: "resume",
                  key: run.data!.requestKey,
                  contextId: run.data!.contextId,
                  body: {
                    configurationSnapshotRef:
                      run.data!.configurationSnapshotRef,
                    revision: run.data!.revision,
                    feedback: run.data!.goalSummary,
                  },
                })
              }
            >
              按原请求继续分析
            </Button>
          ) : null}
        </section>
      ) : run.error &&
        !(run.error instanceof MarketAPIError && run.error.status === 404) ? (
        <p role="alert">{configurationError(run.error)}</p>
      ) : null}
      {!entry || entry.canReadRuns ? (
        <section className="space-y-2">
          <h3>本人对比历史</h3>
          {recent.error ? (
            <p role="alert">{configurationError(recent.error)}</p>
          ) : recent.data?.items.length ? (
            <ul>
              {recent.data.items.map((r) => (
                <li key={r.runId}>
                  <Button
                    className="h-auto max-w-full text-left break-all whitespace-normal"
                    variant="ghost"
                    disabled={!!entry && locked}
                    onClick={() =>
                      setChosenRun({
                        contextId: r.operationId,
                        key: r.requestKey,
                      })
                    }
                  >
                    {new Date(r.startedAt).toLocaleString("zh-CN")} ·{" "}
                    {r.phase === "human_review_required"
                      ? "查看分析结果"
                      : r.phase==="stopped" ? "分析已停止" : r.phase==="interrupted" ? "分析已暂停" : "分析中"} · {r.runId}
                  </Button>
                </li>
              ))}
            </ul>
          ) : (
            <p>暂无对比历史。</p>
          )}
          {recent.data?.nextCursor ? (
            <Button
              variant="outline"
              onClick={() => setAfter(recent.data!.nextCursor)}
            >
              下一页历史
            </Button>
          ) : null}
          {after ? (
            <Button variant="outline" onClick={() => setAfter("")}>
              返回第一页
            </Button>
          ) : null}
        </section>
      ) : null}
    </Card>
  );
}
const missingNames: Record<string, string> = {
  title: "名称",
  brand: "品牌",
  category_path: "类目",
  description: "描述",
  selling_points: "卖点",
  specifications: "规格",
  review: "源资料审核提示",
  warnings: "源资料提醒",
  variants: "SKU",
  additional_attributes: "其他属性未展示",
  additional_variants: "其他 SKU 未展示",
  additional_facts_omitted: "更多完整字段因展示预算省略",
  sales: "销量",
  market_demand: "市场需求",
  shipping: "运费",
  commission: "佣金",
  tax: "税费",
  landed_cost: "完整到岸成本",
};
export function factLabel(path: string): string {
  if (missingNames[path]) return missingNames[path];
  const sku = /^variants\.(\d+)\.(.+)$/.exec(path);
  const skuNames: Record<string, string> = {
    sku: "编号",
    attributes: "属性",
    price: "原币价格",
    stock: "已保存库存",
    uncertainty: "待核实",
  };
  if (sku) return `SKU ${Number(sku[1]) + 1} · ${skuNames[sku[2]] ?? sku[2]}`;
  const attr = /^attributes\.(\d+)(\.uncertainty)?$/.exec(path);
  return attr
    ? `属性 ${Number(attr[1]) + 1}${attr[2] ? " · 待核实" : ""}`
    : path;
}
export function savedFactValue(fact: SelectionInspection["products"][number]["facts"][number] | undefined) {
  if (!fact) return "未知";
  if (fact.path.endsWith(".uncertainty")) return "源资料由 AI 推断或待审核，需核实";
  const v = fact.value;
  if (typeof v === "boolean") return v ? "是" : "否";
  if (typeof v !== "object") return String(v) || "未知";
  if (Array.isArray(v)) {
    return v.map(item => {
      if (typeof item === "string") return item;
      if (Array.isArray(item)) return item.join("：");
      return item.message;
    }).filter(Boolean).join("；") || "未知";
  }
  if ("amount" in v) return v.amount + " " + v.currency;
  if ("Name" in v) return v.Name + "：" + v.Value;
  if ("needs_review" in v) {
    return [v.needs_review ? "需要核实" : "无需复核", ...(v.reasons ?? [])].join("；");
  }
  const parts: string[] = [];
  const dimensions = v.dimensions, weight = v.weight;
  function measures(label: string, d: typeof dimensions, mass: typeof weight) {
    if (d) {
      for (const [title, value] of [["长", d.length], ["宽", d.width], ["高", d.height]] as const) {
        if (value !== undefined) parts.push(label + title + " " + value + (d.unit ? " " + d.unit : ""));
      }
    }
    if (mass?.value !== undefined) parts.push(label + "重量 " + mass.value + (mass.unit ? " " + mass.unit : ""));
  }
  measures("商品", dimensions, weight);
  if (v.package) {
    measures("包装", v.package.dimensions, v.package.weight);
    if (v.package.quantity !== undefined) parts.push("包装数量 " + v.package.quantity);
  }
  for (const [name, value] of Object.entries(v.technical ?? {})) parts.push(name + "：" + value);
  return parts.join("；") || "未知";
}

export function FactTable({ inspection, productLayout }: { inspection: SelectionInspection; productLayout?: "grid" }) {
  const paths = [
    ...new Set(inspection.products.flatMap((p) => p.facts.map((f) => f.path))),
  ];
  if (productLayout === "grid") {
    const fields = paths.filter(path => path !== "title");
    return (
      <section className="space-y-3">
        <h3>已保存原始事实</h3>
        <p>按原币种显示价格。当前库存和供货条件仍需核实。</p>
        <ul className={productGrid.grid} role="list" aria-label="商品资料与缺项">
          {inspection.products.map(product => (
            <li key={product.ref.ItemID} className={productGrid.card}>
              <h4 className="font-semibold">{String(product.facts.find(fact => fact.path === "title")?.value ?? "未命名商品")}</h4>
              {fields.length > 0 ? <dl className="grid gap-2">
                {fields.map(path => <div key={path}>
                  <dt className="text-muted-foreground">{factLabel(path)}</dt>
                  <dd>{savedFactValue(product.facts.find(fact => fact.path === path))}</dd>
                </div>)}
              </dl> : null}
              {product.missing.length ? <p>缺项：{product.missing.map(factLabel).join("；")}</p> : null}
              <Link className="justify-self-start underline" prefetch={false} href={"/workbench/data/mine?item=" + product.ref.ItemID}>
                查看原资料 · 版本 {product.ref.CatalogVersion}
              </Link>
            </li>
          ))}
        </ul>
      </section>
    );
  }
  return (
    <section className="space-y-3">
      <h3>已保存原始事实</h3>
      <p>
        价格保留原币种，不换算或推测利润；原始资料不保证今日库存和供货条件。
      </p>
      <div className="overflow-x-auto">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>事实</TableHead>
              {inspection.products.map((p) => (
                <TableHead key={p.ref.ItemID}>
                  {String(
                    p.facts.find((f) => f.path === "title")?.value ??
                      p.ref.ProductKey,
                  )}
                  <br />
                  <Link prefetch={false} href={"/workbench/data/mine?item=" + p.ref.ItemID}>
                    原商品 · 版本 {p.ref.CatalogVersion}
                  </Link>
                </TableHead>
              ))}
            </TableRow>
          </TableHeader>
          <TableBody>
            {paths.map((path) => (
              <TableRow key={path}>
                <TableCell>{factLabel(path)}</TableCell>
                {inspection.products.map((p) => {
                  const f = p.facts.find((f) => f.path === path);
                  return (
                    <TableCell key={p.ref.ItemID}>
                      {savedFactValue(f)}
                    </TableCell>
                  );
                })}
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
      {inspection.products.map((p) => (
        <p key={p.ref.ItemID}>
          {String(
            p.facts.find((f) => f.path === "title")?.value ?? p.ref.ProductKey,
          )}{" "}
          缺项：{p.missing.map(factLabel).join("；")}
        </p>
      ))}
    </section>
  );
}

function candidate(item: CollectionItem) {
  return {
    itemId: item.id,
    expectedRevision: String(item.revision),
    originalPublicationId: item.source.publicationId,
    originalVersion: item.source.version,
  };
}

function selectionInput(items: CollectionItem[]) {
  return selectionInputSchema.parse({
    contextId: crypto.randomUUID(),
    candidates: items.map(candidate),
  });
}

function matchesFacts(facts: SelectionInspection | undefined, candidates: SelectionPreparation["input"]["candidates"]) {
  return !!facts && facts.products.length === candidates.length &&
    candidates.every(c => facts.products.some(p =>
      p.ref.ItemID === c.itemId && p.ref.ItemRevision === c.expectedRevision &&
      p.ref.PublicationID === c.originalPublicationId && p.ref.CatalogVersion === c.originalVersion));
}

function SelectionPicker({ scope, selected, productLayout, locked, factsReady, onChange, inspect }: {
  scope: ConfigurationScope;
  selected: CollectionItem[];
  productLayout?: "grid";
  locked: boolean;
  factsReady: boolean;
  onChange: (items: CollectionItem[]) => void;
  inspect: () => Promise<void>;
}) {
  return (
    <>
      <CollectionPicker
        scope={scope}
        kind="product"
        authorizationKey="product-selection"
        productLayout={productLayout}
        disabled={locked || selected.length >= 5}
        isEligible={(item) => item.source.kind !== "shein_us_data"}
        onSelect={(item) => {
          if (locked || selected.length >= 5 || item.source.kind === "shein_us_data" || selected.some((i) => i.id === item.id)) return;
          onChange([...selected, item]);
        }}
      />
      <ul className={productLayout === "grid" ? productGrid.grid : undefined} role="list">
        {selected.map((i) => (
          <li key={i.id} className={productLayout === "grid" ? productGrid.card : undefined}>
            {productLayout === "grid" ? <CollectionProductImage url={i.thumbnailUrl} alt="" /> : null}
            {i.title || i.source.productKey}
            <Button
              variant="ghost"
              disabled={locked}
              onClick={() => {
                onChange(selected.filter((p) => p.id !== i.id));
              }}
            >
              移除候选
            </Button>
          </li>
        ))}
      </ul>
      <Button
        variant="outline"
        disabled={locked || !factsReady || selected.length < 2}
        onClick={() => void inspect()}
      >
        读取事实对比
      </Button>
    </>
  );
}

export function SavedProductComparison({ scope }: { scope: ConfigurationScope }) {
  const [open, setOpen] = useState(false);
  const [history,setHistory]=useState(false);
  return (
    <Card className={styles.panel}>
      <div className={styles.actions}>
        <Button variant="outline" aria-expanded={open} onClick={() => setOpen(!open)}>
          {open ? "收起商品对比" : "比较已保存商品"}
        </Button>
        <p>从“我的数据”选 2–5 件商品，核对价格、规格和缺失信息。无需 AI，不消耗点数。</p>
      </div>
      {open && <SavedFacts scope={scope} />}
      <Button variant="ghost" aria-expanded={history} onClick={()=>setHistory(!history)}>{history?"收起选品历史":"查看选品历史"}</Button>
      {history && <ProductSelectionFlow scope={scope} nonce={0}/>}
    </Card>
  );
}

function SavedFacts({ scope }: { scope: ConfigurationScope }) {
  const [selected, setSelected] = useState<CollectionItem[]>([]);
  const [facts, setFacts] = useState<SelectionInspection>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const request = useRef<AbortController | null>(null);
  useEffect(() => () => request.current?.abort(), []);

  async function inspect() {
    if (request.current) return;
    const controller = new AbortController();
    request.current = controller;
    setBusy(true);
    setFacts(undefined);
    setError("");
    try {
      const input = selectionInput(selected);
      const result = await inspectSelection(scope, input, controller.signal);
      if (controller.signal.aborted) return;
      if (matchesFacts(result, input.candidates)) setFacts(result);
      else setError("商品版本已变化，请重新选择商品。");
    } catch (e) {
      if (!controller.signal.aborted) {
        setError(e instanceof MarketAPIError && (e.status === 403 || e.status === 401)
          ? "请确认当前企业的智能体使用权限和商品读取权限。"
          : "暂时无法比较这些商品，请重新选择或稍后重试。");
      }
    } finally {
      request.current = null;
      if (!controller.signal.aborted) setBusy(false);
    }
  }

  return (
    <>
      <SelectionPicker scope={scope} selected={selected} locked={busy} factsReady inspect={inspect}
        onChange={(items) => { setSelected(items); setFacts(undefined); setError(""); }} />
      <p role="status">{busy ? "正在读取商品资料…" : "已选 " + selected.length + " 件，最多 5 件。"}</p>
      {error && <p role="alert">{error}</p>}
      {facts && <FactTable inspection={facts} />}
    </>
  );
}
