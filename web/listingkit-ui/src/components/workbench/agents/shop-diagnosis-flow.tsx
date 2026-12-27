"use client";
import Link from "next/link";
import { useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore } from "react";
import { useQueries, useQuery, useQueryClient } from "@tanstack/react-query";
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
  inspectDiagnosis,
  prepareDiagnosis,
  executeDiagnosis,
  readDiagnosisRun,
} from "@/lib/api/shop-diagnosis";
import {
  diagnosisIntentSchema,
  diagnosisInputSchema,
  diagnosisPrepareSchema,
  diagnosisSavedPreparationSchema,
  diagnosisRecentSchema,
  type DiagnosisIntent,
  type DiagnosisInspection,
  type DiagnosisPreparation,
} from "@/lib/contracts/shop-diagnosis";
import {
  cockpitCapabilities,
  moneyText,
} from "@/lib/contracts/operations-cockpit";
import { cockpitRequest, cockpitErrorText } from "@/lib/api/operations-cockpit";
import type { CatalogEntry } from "@/lib/contracts/agent-configuration";
import { executionModeViewSchema } from "@/lib/contracts/execution-mode";

import { canLeaveResumeVerification, canRetryResume, matchesDecisionRequest } from "@/lib/contracts/product-selection";
import { decisionAccess, decisionAccessDenied, preparedRunActions } from "./prepared-run";
import { useResourcePending } from "../resources/resource-pending";
import { configurationError } from "./agent-configuration-hooks";
import { executionModeLabels } from "./execution-mode-settings";
import styles from "./agents.module.css";

type ShopDiagnosisProps = {
  scope: ConfigurationScope;
  entry: CatalogEntry;
  nonce: number;
};

export function ShopDiagnosisFlow(props: ShopDiagnosisProps) {
  const access = decisionAccess(props.scope, useWorkbenchContext(), "shops");
  if (!access.canInspect) return <p role="status">请确认当前身份、智能体使用和经营明细与经营建议读取权限。</p>;
  return <ScopedShopDiagnosisFlow key={access.authority} {...props} {...access}/>;
}

function ScopedShopDiagnosisFlow({
  scope, entry, nonce, authority, canRead,
}: ShopDiagnosisProps & {authority: string; canRead: boolean}) {
  const context = useWorkbenchContext();
  const queries = useQueryClient();
  const pending = useResourcePending(
    {
      expectedUserId: scope.userId,
      expectedOrganizationId: scope.organizationId,
    },
    ["shop-diagnosis"],
    diagnosisIntentSchema,
    { storage: "local", maxLength: 16384 },
  );
  const [shopPage, setShopPage] = useState(1);
  const [selected, setSelected] = useState(""),
    [startDate, setStartDate] = useState(""),
    [endDate, setEndDate] = useState(""),
    [goal, setGoal] = useState(
      "请根据本店已录入经营事实，用中文提出可核对的建议并说明缺失信息。",
    ),
    [facts, setFacts] = useState<DiagnosisInspection>(),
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
    "shop.operations-diagnosis.prepared:" +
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
  let saved: DiagnosisPreparation | undefined,
    cacheFailed = false;
  if (cacheRaw) {
    try {
      if (cacheRaw.length > 16384) throw new Error();
      saved = diagnosisSavedPreparationSchema.parse(JSON.parse(cacheRaw));
    } catch {
      cacheFailed = true;
    }
  }
  useLayoutEffect(() => {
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
  const keys = ["shop-diagnosis", authority];
  const mode = useQuery({
    queryKey: [...keys, "mode", nonce],
    queryFn: ({ signal }) =>
      configurationRequest(
        scope,
        "execution-modes/registered_agent/shop.operations-diagnosis.agent",
        executionModeViewSchema,
        { signal },
      ),
    enabled: canRead && entry.agent.activation !== "NOT_ENABLED",
  });
  const recent = useQuery({
    queryKey: [...keys, "recent", after, nonce],
    queryFn: ({ signal }) =>
      configurationRequest(
        scope,
        "shop.operations-diagnosis.agent/recent-runs?pageSize=20" +
          (after ? "&cursor=" + after : ""),
        diagnosisRecentSchema,
        { signal },
      ),
    enabled: canRead && entry.canReadRuns,
    staleTime: 0, gcTime: 0,
  });
  const waiting = pending.command?.kind === "prepare" ? pending.command : null;
  const decision = pending.command?.kind !== "prepare" ? pending.command : null;
  // An unresolved action owns the viewer even if another tab was browsing history.
  const currentPointer = waiting ? null : decision ?? chosenRun ?? (saved
    ? { contextId: saved.prepared.contextId, key: saved.prepared.requestKey }
    : null);
  const run = useQuery({
    queryKey: [...keys, "run", currentPointer?.contextId, currentPointer?.key],
    queryFn: async ({ signal }) => {
      const result = await readDiagnosisRun(scope, currentPointer!.contextId, currentPointer!.key, signal);
      if (decision && !matchesDecisionRequest(decision, result))
        throw new MarketAPIError("OUTCOME_UNKNOWN", 502);
      return result;
    },
    retry: false,
    enabled: canRead && !!currentPointer,
    staleTime: 0,
    // A denial stops polling, but reopening the original request can recheck access.
    refetchInterval: (q) => q.state.data?.phase === "running" && !decisionAccessDenied(q.state.error) ? 3000 : false,
    refetchIntervalInBackground: false,
  });
  const actions = preparedRunActions(saved?.prepared, currentPointer, run);
  const unavailable = busy || !pending.ready || pending.error || cacheFailed;
  const locked = unavailable || !!pending.command;
  const textReady = entry.capabilities.some(
    (c) => c.id === "text.generate" && c.readiness === "AVAILABLE",
  );
  const factsReady = entry.capabilities.some(c => c.id === "shop.operations-diagnosis.inspect" && c.readiness === "AVAILABLE");
  const goalCheck = diagnosisPrepareSchema.shape.goalSummary.safeParse(goal.trim());
  const input = () =>
    diagnosisInputSchema.parse({
      contextId: crypto.randomUUID(),
      storeId: selected,
      startDate,
      endDate,
    });
  const preparedFactsMatch = !!saved && !!facts &&
    facts.ref.StoreID === saved.prepared.inspectionRef.StoreID &&
    facts.ref.StartDate === saved.prepared.inspectionRef.StartDate &&
    facts.ref.EndDate === saved.prepared.inspectionRef.EndDate &&
    facts.ref.EvidenceDigest === saved.prepared.inspectionRef.EvidenceDigest;
  const currentMode = !mode.error && !mode.isFetching ? mode.data : undefined;
  const preparedModeMatch = !!saved && !!currentMode &&
    saved.input.expectedModeRevision === saved.prepared.modeRevision &&
    saved.prepared.modeRevision === currentMode.revision;
  const canAnalyze = canRead && entry.canUse && entry.agent.activation === "ENABLED" && textReady && factsReady && !!currentMode;
  const receivedRun = run.isSuccess && run.isFetchedAfterMount && !run.isFetching && (!decision || matchesDecisionRequest(decision, run.data))
    ? run.data : undefined;
  const resumeRef = receivedRun?.inspection?.ref;
  const shops = useQuery({
    queryKey: [...keys, "shops", shopPage, nonce],
    staleTime: 0, gcTime: 0, retry: false,
    queryFn: ({ signal }) =>
      cockpitRequest(scope, "capabilities?storePage=" + shopPage, cockpitCapabilities, { signal }),
  });
  const page = shops.isSuccess && !shops.isFetching && shops.data.access.storesRead && shops.data.access.adviceRead
    ? shops.data : undefined;
  // The selected store or the original action may be on another page. Check only those IDs.
  const pinned = page ? [...new Set([selected, waiting?.body.storeId, saved?.input.storeId, resumeRef?.StoreID])]
    .filter((id): id is string => !!id && !page.stores.some(store => store.id === id)) : [];
  const checked = useQueries({
    queries: pinned.map(id => ({
      queryKey: [...keys, "shop", id, nonce],
      queryFn: ({signal}: {signal: AbortSignal}) =>
        cockpitRequest(scope, "capabilities?storeId=" + id, cockpitCapabilities, { signal }),
      staleTime: 0, gcTime: 0, retry: false,
    })),
  });
  const authorizedShops = page && [
    ...page.stores,
    ...checked.flatMap((query, index) =>
      query.isSuccess && !query.isFetching && query.data.access.storesRead && query.data.access.adviceRead
        ? query.data.stores.filter(s => s.id === pinned[index]) : []),
  ];
  const accessibleShop = (storeId?: string) =>
    authorizedShops?.find(s => s.status === "active" && s.id === storeId);
  const validInput =
    diagnosisInputSchema.safeParse({
      contextId: "11111111-1111-4111-8111-111111111111",
      storeId: selected,
      startDate,
      endDate,
    }).success && !!accessibleShop(selected);
  const resumeShop = accessibleShop(resumeRef?.StoreID);
  const originalRun = page && (!resumeRef || resumeShop) ? receivedRun : undefined;
  const showDetails = !actions.current || actions.canStart || !!originalRun;
  const pendingShop = accessibleShop(waiting?.body.storeId);
  const preparedShop = accessibleShop(saved?.input.storeId);
  const showPreparation = saved && preparedShop && !waiting &&
    (!decision || (decision.kind === "start" && matchesDecisionRequest(decision, saved.prepared)));
  const canStart = !!showPreparation && canAnalyze && actions.canStart && preparedFactsMatch && preparedModeMatch;

  const canResume = canAnalyze && !run.isFetching && originalRun?.phase === "interrupted" &&
    originalRun.canResume === true && originalRun.usageStatus === "observed" &&
    originalRun.modeRevision === currentMode?.revision && originalRun.executionMode === currentMode?.mode &&
    (!resumeRef || !!resumeShop);
  const canRetry = !unavailable && (waiting
    ? !saved && !!pendingShop && canAnalyze && waiting.body.expectedModeRevision === currentMode?.revision
    : decision?.kind === "resume"
      ? canResume && !!resumeShop && !!originalRun && canRetryResume(decision, originalRun) &&
        decision.body.feedback === originalRun.goalSummary
      : decision?.kind === "start" && canStart);

  function savePreparation(value: DiagnosisPreparation) {
    const raw = JSON.stringify(diagnosisSavedPreparationSchema.parse(value));
    localStorage.setItem(cacheKey, raw);
    if (localStorage.getItem(cacheKey) !== raw)
      throw new Error("无法保留原准备结果");
    window.dispatchEvent(new Event("resource-pending"));
  }
  async function inspect() {
    if (flight.current || !factsReady || !currentIntent()) return;
    flight.current = true;
    setBusy(true);
    setFailure(undefined);
    const abort = new AbortController();
    controller.current = abort;
    try {
      const original = saved?.input;
      setFacts(undefined);
      const result = await inspectDiagnosis(scope, original ? {
        contextId: original.contextId, storeId: original.storeId,
        startDate: original.startDate, endDate: original.endDate,
      } : input(), abort.signal);
      if (active.current) {
        setFacts(result);
        setChosenRun(null);
      }
    } catch (e) {
      if (active.current) setFailure(e);
    } finally {
      flight.current = false;
      if (active.current) setBusy(false);
    }
  }
  async function send(intent: DiagnosisIntent) {
    if (flight.current || !active.current || !pending.ready) return;
    const verifying = !!pending.command;
    const allowed = verifying ? canRetry :
      intent.kind === "start" ? canStart : intent.kind === "resume" ? canResume : prepareAllowed;
    if (!allowed || !currentIntent()) {
      setFailure(new Error("请重新核实原请求、经营事实和当前权限。"));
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
        const prepared = await prepareDiagnosis(scope, intent, abort.signal);
        if (
          prepared.contextId !== intent.body.contextId ||
          prepared.requestKey !== intent.key ||
          prepared.modeRevision !== intent.body.expectedModeRevision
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
        const result = await executeDiagnosis(scope, intent, abort.signal);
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
          if (entry.canReadRuns) await recent.refetch();
        }
      }
    } catch (e) {
      if (active.current) {
        setFailure(e);
        if (e instanceof MarketAPIError && e.status === 409 && ["REVISION_MISMATCH", "CONFIGURATION_CHANGED"].includes(e.code)) void mode.refetch();
        if (
          e instanceof MarketAPIError &&
          e.code !== "OUTCOME_UNKNOWN" &&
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
    if (!decision || flight.current || !currentIntent()) return;
    flight.current = true;
    setBusy(true);
    setFailure(undefined);
    try {
      const {data: result} = await run.refetch({throwOnError:true});
      if (!active.current || !currentIntent()) return;
      if (!result || !matchesDecisionRequest(decision, result)) throw new MarketAPIError("OUTCOME_UNKNOWN", 502);
      setChosenRun({ contextId: decision.contextId, key: decision.key });
      if (decision.kind === "start" || BigInt(result.revision) > BigInt(decision.body.revision) ||
          (leave && canLeaveResumeVerification(decision, result)))
        pending.clear(decision);
      else if (!canLeaveResumeVerification(decision, result))
        setFailure(new Error("原继续请求尚未确认，请稍后再次核实。"));
    } catch (e) {
      if (active.current) setFailure(e);
    } finally {
      flight.current = false;
      if (active.current) setBusy(false);
    }
  }
  function currentIntent(expected: DiagnosisIntent | null = pending.command) {
    try {
      return JSON.stringify(pending.read()) === JSON.stringify(expected && diagnosisIntentSchema.parse(expected)) &&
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
  const display = run.error && (run.data || !actions.canStart) ? undefined : run.data ? originalRun?.inspection :
    decision?.kind === "resume" || (decision && !showPreparation) || (chosenRun && !actions.current) ||
      !accessibleShop(facts?.ref.StoreID) ? undefined : facts;
  const prepareAllowed =
    canAnalyze &&
    !locked &&
    !saved &&
    run.data?.phase !== "running" &&
    run.data?.usageStatus !== "unknown_reserved" &&
    validInput && goalCheck.success &&
    facts?.ref.StoreID === selected &&
    facts?.ref.StartDate === startDate &&
    facts?.ref.EndDate === endDate;
  if (!canRead && (pending.command || saved)) return <p role="status">当前身份无法读取经营诊断运行，请重新确认权限。</p>;
  return (
    <Card className={styles.panel}>
      <h2>店铺经营诊断</h2>
      <p>
        选择一个店铺和 1–366
        天的经营周期，先读取已录入事实，再确认生成建议。人工财务金额和平台保存观察分别呈现，未知数据保持未知。
      </p>
      {failure ? (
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
      {!saved && !pending.command ? (
        <>
          {shops.error ? (
            <p role="alert">{cockpitErrorText(shops.error)}</p>
          ) : null}
          {shops.data &&
          (!shops.data.access.storesRead || !shops.data.access.adviceRead) ? (
            <p role="alert">需要经营明细与经营建议两项读取权限。</p>
          ) : null}
          {(shopPage > 1 || page?.nextStorePage) && (
            <div className="flex flex-wrap items-center gap-2">
              <Button variant="outline" disabled={locked || shopPage === 1 || shops.isFetching}
                onClick={() => setShopPage(shopPage - 1)}>上一页店铺</Button>
              <span>店铺第 {shopPage} 页</span>
              <Button variant="outline" disabled={locked || !page?.nextStorePage}
                onClick={() => page?.nextStorePage && setShopPage(page.nextStorePage)}>下一页店铺</Button>
            </div>
          )}
          {selected && page && !accessibleShop(selected) && !checked.some(q => q.isFetching) &&
            <p role="alert">原店铺暂不可用，请核对访问权限或重新选择店铺。</p>}
          <div className="grid gap-3 md:grid-cols-3">
            <label>
              店铺
              <select
                aria-label="店铺"
                className="mt-2 w-full rounded-md border bg-background p-2"
                value={selected}
                disabled={locked}
                onChange={(e) => {
                  setSelected(e.target.value);
                  setFacts(undefined);
                }}
              >
                <option value="">请选择可访问店铺</option>
                {authorizedShops
                  ?.filter((s) => s.status === "active")
                  .map((s) => (
                    <option key={s.id} value={s.id}>
                      {s.name} · {s.platform}
                    </option>
                  ))}
              </select>
            </label>
            <label>
              开始日期
              <Input
                aria-label="开始日期"
                type="date"
                value={startDate}
                disabled={locked}
                onChange={(e) => {
                  setStartDate(e.target.value);
                  setFacts(undefined);
                }}
              />
            </label>
            <label>
              结束日期
              <Input
                aria-label="结束日期"
                type="date"
                value={endDate}
                disabled={locked}
                onChange={(e) => {
                  setEndDate(e.target.value);
                  setFacts(undefined);
                }}
              />
            </label>
          </div>
          <Button
            variant="outline"
            disabled={
              locked ||
              !factsReady ||
              !validInput ||
              run.data?.phase === "running" ||
              run.data?.usageStatus === "unknown_reserved"
            }
            onClick={() => void inspect()}
          >
            读取经营事实
          </Button>
          <label className="mt-4 block">
            本次诊断目标
            <Input
              aria-label="本次诊断目标"
              value={goal}
              disabled={locked}
              onChange={(e) => setGoal(e.target.value)}
            />
          </label>
          {!goalCheck.success ? <p>请填写简短、明确的诊断目标；内容过长时请精简。</p> : null}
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
      {!factsReady ? <p>事实读取需要当前企业的智能体使用、经营明细和所选店铺读取权限。</p> : null}
      {!textReady && factsReady ? (
        <p>AI 分析需要当前企业的独立模型配置；可以先读取经营事实。</p>
      ) : null}
      {saved && !pending.command && !preparedShop ? (
        <>
          <p role="status">暂时无法核实原店铺的读取权限，已保留原准备。</p>
          {actions.canClear && <Button variant="outline" disabled={locked} onClick={clearPreparation}>
            准备另一项诊断
          </Button>}
        </>
      ) : null}
      {showPreparation && saved && preparedShop ? (
        <section className="space-y-3 rounded-xl border p-4">
          <h3>{showDetails ? "确认本次分析" : "本次分析待核实"}</h3>
          {showDetails && <>
          <p className="break-all">店铺 {preparedShop.name} · {preparedShop.platform} · {preparedShop.id}</p>
          <p className="break-all">{saved.input.goalSummary}</p>
          <p>
            周期 {saved.input.startDate} 至 {saved.input.endDate} · 准备权限版本 {saved.prepared.modeRevision} · 当前模式{" "}
            {currentMode ? executionModeLabels[currentMode.mode] : "待核对"}
          </p>
          {!busy&&decision?.kind==="start"&&decision.key===saved.prepared.requestKey&&decision.contextId===saved.prepared.contextId&&<p>
            单次调用最多{" "}
            {(saved.prepared.maximumCallCostMicros / 1000000).toFixed(6)}{" "}
            {saved.prepared.currency} · 本次总预算最多{" "}
            {(saved.prepared.maximumCostMicros / 1000000).toFixed(6)}{" "}
            {saved.prepared.currency}
          </p>}
          </>}
          <p>
            建议保存在原运行历史，所有模式均只提供建议，不修改店铺、财务或商品。
          </p>
          {!preparedModeMatch ? <p role="alert">权限模式已变化或待核对，请重新准备；原请求编号和运行保留。</p> : null}
          {!actions.current ? (
            <Button variant="outline" disabled={locked} onClick={() => setChosenRun({contextId:saved!.prepared.contextId,key:saved!.prepared.requestKey})}>
              返回待确认的诊断
            </Button>
          ) : null}
          {!run.data && !preparedFactsMatch ? <>
            <p>请核对本次准备结果对应的经营事实；事实已变化时，重新准备分析。</p>
            <Button variant="outline" disabled={unavailable || !factsReady || (!!decision && !actions.canStart)} onClick={() => void inspect()}>
              核对确认依据
            </Button>
          </> : null}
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
              核实本次诊断
            </Button>
          )}
          <Button
            variant="outline"
            disabled={locked || !actions.canClear}
            onClick={clearPreparation}
          >
            准备另一项诊断
          </Button>
        </section>
      ) : null}
      {pending.command ? (
        <section className="space-y-3 rounded-xl border p-4">
          <p className="break-all">保留原请求 {pending.command.key}。不会自动发起另一笔分析。</p>
          {waiting ? <>
            {pendingShop ? <>
              <p className="break-all">原店铺 {pendingShop.name} · {pendingShop.platform} · {pendingShop.id}</p>
              <p>周期 {waiting.body.startDate} 至 {waiting.body.endDate} · 准备权限版本 {waiting.body.expectedModeRevision}</p>
              <p className="break-all">原诊断目标 {waiting.body.goalSummary}</p>
            </> : <p>暂时无法核实原店铺的读取权限。</p>}
            <p>准备结果尚未确认。重试会按原内容再次提交准备，不会启动分析。</p>
            {currentMode && waiting.body.expectedModeRevision !== currentMode.revision &&
              <p>权限模式已变化，请放弃本页准备后重新选择。</p>}
          </> : <>
            {decision?.kind === "start" && !showPreparation &&
              <p>无法核实原店铺或准备依据。未查到运行也不能确定未执行，请保留原请求并继续核实。</p>}
            {decision?.kind === "resume" && originalRun && <>
              {resumeShop && resumeRef && <p className="break-all">
                原店铺 {resumeShop.name} · {resumeShop.platform} · {resumeShop.id} · 周期 {resumeRef.StartDate} 至 {resumeRef.EndDate}
              </p>}
              {resumeShop ? <p className="break-all">继续原运行的第 {decision.body.revision} 版，原目标 {decision.body.feedback}</p> :
                <p>暂时无法核实原店铺和周期，只能查询原运行。</p>}
            </>}
            {!busy&&<p>核实只查询原运行。重试会按原请求{decision?.kind === "resume" ? "继续" : "启动"}分析，可能产生费用。</p>}
            <Button disabled={busy} onClick={() => void verify()}>
              核实原请求
            </Button>
            {decision?.kind === "resume" && originalRun && !run.isFetching &&
              canLeaveResumeVerification(decision, originalRun) && <>
                <p>原运行已无法继续。退出仅关闭本页提示，保留原记录。</p>
                <Button variant="outline" disabled={busy} onClick={() => void verify(true)}>保留记录并退出核实</Button>
              </>}
          </>}
          <Button variant="outline" disabled={!canRetry} onClick={() => void send(pending.command!)}>
            {waiting ? "重试原准备" : decision?.kind === "resume" ? "重试原继续请求" : "重试原启动"}
          </Button>
          {pending.command.kind === "prepare" ? <Button variant="outline" disabled={busy || !pending.ready} onClick={() => {
            const intent = pending.command;
            if (!intent || intent.kind !== "prepare" || flight.current) return;
            try {
              pending.clear(intent);
              setAbandonedPreparation(intent.key);
              setSelected("");
              setFacts(undefined);
              setChosenRun(null);
              setFailure(undefined);
            } catch (error) { setFailure(error); }
          }}>放弃本页准备</Button> : null}
        </section>
      ) : null}
      {busy ? <p role="status">正在处理原请求…</p> : null}
      {receivedRun && !originalRun && !shops.isFetching && !checked.some(q => q.isFetching) &&
        <p role="alert">暂时无法核实原店铺的读取权限，已隐藏诊断内容。</p>}
      {display ? <FactTable inspection={display} /> : null}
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
          {run.data.stopReason ? <p>停止原因：{run.data.stopReason}</p> : null}
          {run.data.usageStatus === "unknown_reserved" && (
            <p>原操作结果或费用待核实，请保留原请求。</p>
          )}
          {run.data.validated && run.data.proposal ? (
            <>
              <p>AI 建议：{run.data.proposal.overview}</p>
              {run.data.proposal.recommendations.map((a, index) => (
                <section key={index} className="rounded-lg border p-3">
                  <h4>建议 {index + 1}</h4>
                  <p>{a.advice}</p>
                  <ul>
                    {a.evidenceIds.map((id) => {
                      const f = run.data!.inspection?.facts.find(
                        (f) => f.id === id,
                      );
                      return (
                        <li key={id}>
                          依据：{f ? factLabel(f.path) : "未知"} ·{" "}
                          {f ? factValue(f.path, f.value) : "未知"}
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
          {run.data.canResume === true && run.data.phase === "interrupted" ? (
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
      {canRead && entry.canReadRuns ? (
        <section className="space-y-2">
          <h3>本人诊断历史</h3>
          {recent.error ? (
            <p role="alert">{configurationError(recent.error)}</p>
          ) : recent.data?.items.length ? (
            <ul>
              {recent.data.items.map((r) => (
                <li key={r.runId}>
                  <Button
                    className="h-auto max-w-full text-left break-all whitespace-normal"
                    variant="ghost"
                    disabled={locked}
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
                      : r.phase} · {r.runId}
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
function factLabel(path: string): string {
  const labels: Record<string, string> = {
    "store.name": "店铺名称",
    "store.platform": "平台",
    "financial.period": "人工财务周期（UTC+8）",
    "financial.unit": "金额单位",
    "financial.source": "财务来源",
    "financial.complete": "财务完整覆盖",
    "financial.record_count": "有效财务记录数",
    "financial.source_digest": "原财务版本依据",
    "financial.records": "财务记录与版本",
    "financial.excluded": "跨区间排除记录",
    "financial.gaps": "未覆盖日期",
    "financial.complete_coverage": "财务完整覆盖",
    "financial.amounts": "尚无已录入金额",
    "financial.revenue": "已录入收入",
    "financial.refunds": "已录入退款",
    "financial.procurement": "采购成本",
    "financial.logistics": "物流成本",
    "financial.platform": "平台费用",
    "financial.advertising": "广告成本",
    "financial.other": "其他成本",
    "financial.net_revenue": "已录入净收入",
    "financial.net_profit": "已录入净利润",
    "financial.margin": "原生利润率分数",
    "financial.growth": "上一个等长周期利润变化（精确分数）",
    "observations.source_digest": "原平台观察版本依据",
  };
  if (labels[path]) return labels[path];
  if (path.startsWith("financial.rule.")) return "现有经营规则";
  const m =
    /^observations\.(products|orders)\.(state|complete|source|latest|counts)$/.exec(
      path,
    );
  if (m)
    return (
      (m[1] === "products" ? "已保存商品" : "已保存订单") +
      (
        {
          state: "数据状态",
          complete: "观察完整性",
          source: "来源范围及时间",
          latest: "最新同步状态与范围",
          counts: "原范围计数",
        } as Record<string, string>
      )[m[2]]
    );
  return path;
}
function factValue(path: string, value: string): string {
  if (path === "financial.unit") return "人民币 · 分（显示为元）";
  if (path === "financial.source") return "人工录入";
  if (path.endsWith(".complete")) return value === "true" ? "完整" : "不完整";
  if (path.endsWith(".state"))
    return (
      (
        {
          available: "有保存观察",
          incomplete: "保存观察不完整",
          latest_incomplete: "最新观察未完整完成",
          unavailable: "尚无可用保存观察",
          permission_required: "需要平台观察读取权限",
          unsupported: "暂不支持离线观察",
          offline_unavailable: "暂不支持离线读取；未查询平台",
        } as Record<string, string>
      )[value] ?? value
    );
  if (
    /^financial\.(revenue|refunds|procurement|logistics|platform|advertising|other|net_revenue|net_profit)$/.test(
      path,
    ) &&
    /^-?\d+$/.test(value) &&
    Number.isSafeInteger(Number(value))
  )
    return moneyText(Number(value));
  try {
    const decoded: unknown = JSON.parse(value);
    if (path.endsWith(".source") || path.endsWith(".latest")) {
      if (Array.isArray(decoded))
        return decoded.length
          ? decoded
              .map(
                (v: Record<string, unknown>) =>
                  "同步 " +
                  String(v.SyncID) +
                  " · 状态 " +
                  String(v.Status) +
                  (v.ObservedAt
                    ? " · 观察时间 " + String(v.ObservedAt)
                    : " · 尚无观察时间") +
                  (v.Start && v.End
                    ? " · 原范围 " + String(v.Start) + " 至 " + String(v.End)
                    : " · 未提供原范围"),
              )
              .join("；")
          : "暂无保存来源";
    }
    if (path.endsWith(".counts") && decoded && typeof decoded === "object") {
      const v = decoded as Record<string, unknown>;
      return [
        "Total",
        "Active",
        "OffShelf",
        "Pending",
        "Transit",
        "Exceptional",
        "Unknown",
      ]
        .map(
          (key, i) =>
            ["总数", "在售", "已下架", "待处理", "运输中", "异常", "未知状态"][
              i
            ] +
            "：" +
            String(v[key]),
        )
        .join(" · ");
    }
    if (
      path.startsWith("financial.rule.") &&
      decoded &&
      typeof decoded === "object"
    )
      return String((decoded as Record<string, unknown>).Reason);
    if (
      (path === "financial.margin" || path === "financial.growth") &&
      decoded &&
      typeof decoded === "object"
    ) {
      const v = decoded as Record<string, unknown>;
      return (
        String(v.numerator) + " / " + String(v.denominator) + "（原生精确分数）"
      );
    }
  } catch {}
  return value;
}
function FactTable({ inspection }: { inspection: DiagnosisInspection }) {
  const ref = inspection.ref,
    complete =
      inspection.facts.find((f) => f.path === "financial.complete")?.value ===
      "true";
  return (
    <section className="space-y-3">
      <h3>已保存经营事实</h3>
      <p>
        {complete
          ? "所选人工财务周期已完整覆盖。"
          : "人工财务数据不足：已录入金额仅代表部分事实，不能评价完整利润或店铺健康。"}
      </p>
      <p>
        平台观察的原同步范围独立于所选财务周期；计数不代表该周期销量或收入。
      </p>
      <div className="flex flex-wrap gap-3">
        <Link
          href={
            "/workbench/overview/stores?storeId=" +
            ref.StoreID +
            "&startDate=" +
            ref.StartDate +
            "&endDate=" +
            ref.EndDate
          }
        >
          查看原经营明细
        </Link>
        <Link href={`/workbench/store-products?storeId=${ref.StoreID}`}>查看保存商品</Link>
        <Link href={`/workbench/store-orders/records?storeId=${ref.StoreID}`}>查看保存订单</Link>
      </div>
      <div className="overflow-x-auto">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>事实</TableHead>
              <TableHead>保存值及依据</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {inspection.facts.map((f) => (
              <TableRow key={f.id}>
                <TableCell>{factLabel(f.path)}</TableCell>
                <TableCell className="break-all whitespace-normal">
                  {factValue(f.path, f.value)}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
      <p>
        缺失信息：
        {inspection.missing.length
          ? inspection.missing.map(factLabel).join("；")
          : "上述来源未报告其他缺口，仍需人工判断建议。"}
      </p>
    </section>
  );
}
