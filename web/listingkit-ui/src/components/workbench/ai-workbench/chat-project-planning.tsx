"use client";

import Link from "next/link";
import { useInfiniteQuery, useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback, useEffect, useRef, useState } from "react";
import { z } from "zod";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import { AIWorkbenchError, requestAIWorkbench, type AIScope } from "@/lib/api/ai-workbench";
import { basesSchema, knowledgeRequest } from "@/lib/api/knowledge";
import { ProjectError, projectRequest } from "@/lib/api/project-center";
import { isProjectPlanPilotKey, isProjectPlanRequestKey, type ProjectPlanJob } from "@/lib/contracts/ai-workbench";
import {
  createFromProjectPlan, projectPlanRequirement, receipt, type CreateFromProjectPlan, type ProjectPlanDraft,
} from "@/lib/contracts/project-center";
import { ProjectFields } from "../project-center/project-fields";
import { ChatStorePicker, type ChatStoreState } from "./chat-store-picker";

export const projectPlanExamples = [
  {
    title: "美国市场杯子选品项目",
    description: "品牌知识与竞品价格调研",
    requirement: "帮我创建美国市场杯子选品项目，分阶段整理品牌和产品类型、对比价格、筛选候选商品。优先使用已有的美国市场杯子品牌资料，列出待核对的来源和供货条件。",
  },
  {
    title: "亚马逊 T 恤商品优化项目",
    description: "商品资料、标题与图片",
    requirement: "帮我规划亚马逊美国站 T 恤商品优化项目，分阶段检查商品资料、规划标题优化和轮播图，再核对修改建议。先整理计划供我确认。",
  },
];

const qwenProjectPlanExample = {
  title: "合成保温杯英文标题与卖点",
  description: "先审核采纳英文标题，再拟写英文卖点",
  requirement: "请为【合成示例】600mL 不锈钢保温杯拟两步计划：先基于已有商品资料拟写英文标题，由我审核采纳；再用采纳后的商品版本拟写英文卖点，由我审核。",
};

function storageKey(scope: AIScope, member: string, conversation: string, draft?: string) {
  return "shuomi-project-plan:" + JSON.stringify([scope.userId, scope.organizationId, member, conversation, draft]);
}

type Generation = { key: string; requirement: string; started: boolean };

function readGeneration(key: string): Generation | undefined {
  const raw = sessionStorage.getItem(key);
  if (!raw) return;
  const entry = JSON.parse(raw) as Partial<Generation>;
  if (!entry || !isProjectPlanRequestKey(entry.key ?? "") || typeof entry.started !== "boolean" ||
    !projectPlanRequirement.safeParse({ requirement: entry.requirement }).success) {
    throw new Error("invalid stored project generation");
  }
  return entry as Generation;
}

export function stageProjectPlanGeneration(scope: AIScope, member: string, conversation: string, key: string, requirement: string) {
  const slot = storageKey(scope, member, conversation);
  const current = readGeneration(slot);
  if (current && (current.key !== key || current.requirement !== requirement)) throw new Error("existing project plan request");
  if (!current) sessionStorage.setItem(slot, JSON.stringify({ key, requirement, started: false }));
}

export function useProjectPlanAvailability(scope: AIScope, authorizationKey: string, enabled: boolean, details?: { conversation: string; member: string }) {
  return useQuery({
    queryKey: ["project-plan-availability", scope.userId, scope.organizationId, authorizationKey, details?.member, details?.conversation],
    enabled, retry: false, gcTime: 0,
    queryFn: ({ signal }) => requestAIWorkbench({
      route: "project-plan-readiness", method: "GET",
      path: `chat/conversations/project-plans${details ? `?conversationId=${encodeURIComponent(details.conversation)}` : ""}`, scope, signal,
    }),
  });
}

type PlanningProps = {
  scope: AIScope;
  authorizationKey: string;
  member: string;
  conversation: string;
  canManage: boolean;
  requested: boolean;
  qwenTrialOnly?: boolean;
};

const terminalMessage: Partial<Record<ProjectPlanJob["state"], string>> = {
  PROCESSING: "正在生成计划。可以核对这次请求的结果。",
  NOT_SENT: "这次需求未发送，可以修改后重新生成。",
  INPUT_LIMIT: "需求超过当前模型可处理的长度。请缩短后再生成。",
  INVALID: "生成内容无法整理成项目计划。请调整需求后再试。",
  UNKNOWN: "这次生成的结果无法确认。请核对用量后，再决定是否重新生成。",
};

const pilotTerminalMessage: Partial<Record<ProjectPlanJob["state"], string>> = {
  NOT_SENT: "这次试用需求未发送。请联系试用负责人核对。",
  INPUT_LIMIT: "这次试用需求超过当前用量上限，未发送给千问。",
  INVALID: "千问回复无法整理成项目计划。请联系试用负责人核对。",
  UNKNOWN: "这次试用结果无法确认。请先核对用量和原请求。",
};

export function ChatProjectPlanning({ scope, authorizationKey, member, conversation, canManage, requested, qwenTrialOnly = false }: PlanningProps) {
  const path = `chat/conversations/${conversation}/project-plans`;
  const slot = storageKey(scope, member, conversation);
  const historyKey = ["chat-project-plan-history", slot, authorizationKey] as const;
  const client = useQueryClient();
  const [restoredRequest, setRestoredRequest] = useState(false);
  const [hasTrialIntent, setHasTrialIntent] = useState(false);
  const showRequest = requested || restoredRequest;
  const availability = useProjectPlanAvailability(scope, authorizationKey, canManage && showRequest, { conversation, member });
  const pilotKey = availability.data?.pilotKey;
  const history = useInfiniteQuery({
    queryKey: historyKey, initialPageParam: "", retry: false, gcTime: 0,
    queryFn: ({ signal, pageParam }) => requestAIWorkbench({
      route: "project-plan-list", method: "GET", path: pageParam ? `${path}?after=${pageParam}` : path, scope, signal,
    }),
    getNextPageParam: page => page.next || undefined,
  });
  const [requirement, setRequirement] = useState("");
  const [pending, setPending] = useState<Generation>();
  const [currentID, setCurrentID] = useState("");
  const [latestJob, setLatestJob] = useState<ProjectPlanJob>();
  const [error, setError] = useState("");
  const [hydrated, setHydrated] = useState(false);
  const [activity, setActivity] = useState<"check" | "generate">();
  const busy = activity !== undefined;
  const active = useRef<AbortController | undefined>(undefined);
  const projectInput = useRef<HTMLTextAreaElement>(null);

  useEffect(() => {
    let mounted = true;
    queueMicrotask(() => {
      if (!mounted) return;
      try {
        const request = readGeneration(slot);
        setPending(request);
        setRestoredRequest(Boolean(request));
        if (request) {
          setRequirement(request.requirement);
          setHasTrialIntent(isProjectPlanPilotKey(request.key));
        }
        setHydrated(true);
      } catch {
        setError("无法读取原生成请求，请检查浏览器存储。");
      }
    });
    return () => { mounted = false; active.current?.abort(); };
  }, [slot]);

  const run = useCallback(async (intent: Generation, read: boolean) => {
    if (active.current) return;
    if (isProjectPlanPilotKey(intent.key)) setHasTrialIntent(true);
    const controller = new AbortController();
    active.current = controller;
    const { signal } = controller;
    setActivity(read ? "check" : "generate");
    setError("");
    try {
      if (!read) {
        const recorded = { ...intent, started: true };
        sessionStorage.setItem(slot, JSON.stringify(recorded));
        setPending(recorded);
      }
      const job = read
        ? await requestAIWorkbench({ route: "project-plan-read", method: "GET", path: `${path}/${intent.key}`, scope, signal })
        : await requestAIWorkbench({ route: "project-plan-generate", method: "POST", path, scope, signal,
          key: intent.key, body: { requirement: intent.requirement } });
      if (signal.aborted) return;
      setCurrentID(job.id);
      setLatestJob(job);
      void client.invalidateQueries({ queryKey: ["chat-project-plan-history", slot, authorizationKey] });
      if (job.state !== "PROCESSING") {
        sessionStorage.removeItem(slot);
        setPending(undefined);
      }
    } catch (cause) {
      if (signal.aborted) return;
      if (read && cause instanceof AIWorkbenchError && cause.code === "NOT_FOUND") {
        setError(canManage && !isProjectPlanPilotKey(intent.key) ? "还没有找到这次生成记录。可以用原需求重试。" : "还没有找到这次生成记录。");
      } else if (!read && (!intent.started || isProjectPlanPilotKey(intent.key)) && cause instanceof AIWorkbenchError &&
        ["INVALID_REQUEST", "INPUT_TOO_LARGE"].includes(cause.code)) {
        try {
          sessionStorage.removeItem(slot);
          setPending(undefined);
          setError(isProjectPlanPilotKey(intent.key) ? "这次需求未发送。请重新选择试用示例。" : "这次需求未发送。请检查内容和长度后重新生成。");
        } catch {
          setError("无法更新浏览器里的生成记录，请先核对原请求。");
        }
      } else if (cause instanceof AIWorkbenchError && ["FORBIDDEN", "CONVERSATION_ARCHIVED"].includes(cause.code)) {
        setError("当前会话暂不能生成计划，已保留原需求。");
      } else {
        setError("结果暂未确认。请先核对这次生成请求。");
      }
    } finally {
      if (active.current === controller) active.current = undefined;
      if (!signal.aborted) setActivity(undefined);
    }
  }, [authorizationKey, canManage, client, path, scope, slot]);

  useEffect(() => {
    if (!requested || qwenTrialOnly || pilotKey || !hydrated || !pending || isProjectPlanPilotKey(pending.key) || pending.started || !canManage || !availability.data?.available) return;
    // The new-conversation button recorded this explicit generation intent.
    // A remount can only submit the same key and immutable requirement.
    let active = true;
    queueMicrotask(() => { if (active) void run(pending, false); });
    return () => { active = false; };
  }, [availability.data?.available, canManage, hydrated, pending, pilotKey, qwenTrialOnly, requested, run]);

  const listedJobs = history.data?.pages.flatMap(page => page.plans) ?? [];
  const jobs = latestJob && !listedJobs.some(job => job.id === latestJob.id &&
    (job.state !== "PROCESSING" || latestJob.state === "PROCESSING"))
    ? [latestJob, ...listedJobs.filter(job => job.id !== latestJob.id)] : listedJobs;
  if (!showRequest && jobs.length === 0) return null;
  const current = jobs.find(job => job.id === currentID) ?? jobs[0];
  const trial = qwenTrialOnly || hasTrialIntent || !!pilotKey;
  const canGenerate = canManage && availability.data?.available === true && (!trial || !!pilotKey);
  const canRetry = pending && canManage && (isProjectPlanPilotKey(pending.key) ? pending.key === pilotKey : !trial && canGenerate);
  const input = projectPlanRequirement.safeParse({ requirement });
  const canSubmit = canGenerate && input.success && (!trial || input.data.requirement === qwenProjectPlanExample.requirement);
  const status = current && ((trial ? pilotTerminalMessage[current.state] : undefined) ?? terminalMessage[current.state]);
  const generate = () => {
    if (!canSubmit || !input.success || pending || !hydrated) return;
    void run({ key: pilotKey ?? crypto.randomUUID(), requirement: input.data.requirement, started: false }, false);
  };

  return <Card className="grid gap-4 p-4 sm:p-5">
    <h2 className="text-lg font-semibold">项目计划</h2>
    {showRequest && (canManage || pending) && <div className="grid gap-3">
      <label>项目需求<Textarea ref={projectInput} value={requirement} rows={3} readOnly={trial} disabled={!canManage || busy || !!pending}
        onChange={event => setRequirement(event.target.value)} placeholder="描述希望完成的项目和阶段成果" /></label>
      {!pending && <div className="flex flex-wrap gap-2">
        {(trial ? [qwenProjectPlanExample] : projectPlanExamples).map(example => <Button key={example.title} type="button" variant="outline"
          onClick={() => { setRequirement(example.requirement); projectInput.current?.focus(); }}>{example.title}</Button>)}
      </div>}
      {canManage && !canGenerate && !availability.isPending && <p role="status">{trial ? "这个会话暂不能用千问生成计划。你仍可查看已有计划。" : "项目规划服务暂不可用。"}</p>}
      <div className="flex flex-wrap gap-2">
        {pending ? <>
          <Button type="button" variant="outline" disabled={busy} onClick={() => void run(pending, true)}>核对原生成请求</Button>
          {canManage && <Button type="button" variant="outline" disabled={busy || !canRetry} onClick={() => void run(pending, false)}>重试原生成请求</Button>}
        </> : <Button type="button" disabled={busy || !hydrated || !canSubmit}
          onClick={generate}>{busy ? "正在生成…" : trial ? "用千问生成项目计划" : "生成项目计划"}</Button>}
      </div>
    </div>}
    {busy && <p role="status">{activity === "check" ? "正在核对原生成请求…" : "正在生成项目计划…"}</p>}
    {error && <p role="alert">{error}</p>}
    {history.isError && <p role="status">暂时无法读取计划。<Button type="button" variant="outline" onClick={() => void history.refetch()}>重新读取</Button></p>}
    {jobs.length > 1 && <label>查看计划
      <Select value={current?.id ?? ""} onChange={event => setCurrentID(event.target.value)}>
        {jobs.map(job => <option key={job.id} value={job.id}>{job.draft?.title ?? job.requirement.slice(0, 42)}</option>)}
      </Select>
    </label>}
    {history.hasNextPage && <Button type="button" variant="outline" className="w-fit" disabled={history.isFetching}
      onClick={() => void history.fetchNextPage()}>查看更多历史计划</Button>}
    {!busy && current && status && <p role="status">{status}
      {!pending && current.state === "PROCESSING" && <Button type="button" variant="outline" onClick={() => void history.refetch()}>刷新状态</Button>}
    </p>}
    {current?.draft && <ConfirmProjectPlan key={current.id} {...{ scope, authorizationKey, member, conversation, canManage }} id={current.id} original={current.draft} />}
  </Card>;
}

const editableStage = z.strictObject({title:z.string().max(256),description:z.string().max(1024),outcome:z.string().max(1024).optional()});
const editablePlan = createFromProjectPlan.extend({
  title:z.string().max(256),goal:z.string().max(4096),dueDate:z.string().max(10),
  plan:z.strictObject({version:z.literal(1),stages:z.array(editableStage).min(1).max(10),
    unverified:z.array(z.string().max(512)).max(10).optional()}),
});

function ConfirmProjectPlan({ scope, authorizationKey, member, conversation, canManage, id, original }: Omit<PlanningProps, "requested"> & { id: string; original: ProjectPlanDraft }) {
  const endpoint = `/from-chat/${conversation}/${id}`;
  const slot = storageKey(scope, member, conversation, id);
  const [draft, setDraft] = useState<CreateFromProjectPlan>(original);
  const [pending, setPending] = useState<CreateFromProjectPlan>();
  const [busy, setBusy] = useState(false);
  const [hydrated, setHydrated] = useState(false);
  const [error, setError] = useState("");
  const [selectKnowledge, setSelectKnowledge] = useState(false);
  const [store, setStore] = useState<ChatStoreState>({ choice: undefined, ready: false });
  const active = useRef<AbortController | undefined>(undefined);
  const client = useQueryClient();
  const receiptKey = ["chat-project-plan-receipt", slot, authorizationKey] as const;
  const result = useQuery({
    queryKey: receiptKey, retry: false, gcTime: 0,
    queryFn: async ({ signal }) => {
      try { return await projectRequest(scope, endpoint, receipt, signal); }
      catch (cause) { if (cause instanceof ProjectError && cause.code === "NOT_FOUND") return null; throw cause; }
    },
  });
  const knowledge = useInfiniteQuery({
    enabled: canManage && selectKnowledge, initialPageParam: 1, retry: false, gcTime: 0,
    queryKey: ["chat-context-knowledge", scope.userId, scope.organizationId, authorizationKey],
    queryFn: ({ signal, pageParam }) => knowledgeRequest(scope, `knowledge-bases?pageSize=100&page=${pageParam}`, basesSchema, { signal }),
    getNextPageParam: page => page.pagination.page * page.pagination.pageSize < page.pagination.total ? page.pagination.page + 1 : undefined,
  });

  useEffect(() => {
    let mounted = true;
    queueMicrotask(() => {
      if (!mounted) return;
      try {
        const raw = sessionStorage.getItem(slot);
        if (raw) {
          const state = JSON.parse(raw) as { draft: unknown; pending?: unknown };
          const draft = editablePlan.parse(state.draft);
          setDraft(draft);
          if (state.pending) setPending(createFromProjectPlan.parse(state.pending));
        }
        setHydrated(true);
      } catch {
        setError("原计划确认记录无法读取，请保留记录并检查浏览器存储。");
      }
    });
    return () => { mounted = false; active.current?.abort(); };
  }, [slot]);

  const persist = (value: CreateFromProjectPlan, sent?: CreateFromProjectPlan) => {
    sessionStorage.setItem(slot, JSON.stringify({ draft: value, pending: sent }));
  };
  const edit = (value: CreateFromProjectPlan) => {
    setDraft(value);
    try { persist(value); setError(""); }
    catch { setError("浏览器未能保存这次编辑，请检查存储设置。"); }
  };
  const save = async () => {
    if (active.current || !canManage || !hydrated || result.data !== null) return;
    const selected = store.choice?.kind === "store" && store.ready ? store.choice.storeId : undefined;
    const payload = createFromProjectPlan.safeParse(pending ?? { ...draft, storeId: selected });
    if (!payload.success) { setError("请核对项目名称、目标、阶段及字数后再确认。"); return; }
    const controller = new AbortController();
    active.current = controller;
    setBusy(true);
    setError("");
    try {
      persist(payload.data, payload.data);
      setPending(payload.data);
      const saved = await projectRequest(scope, endpoint, receipt, controller.signal, {
        path: endpoint, method: "POST", key: id, body: payload.data,
      });
      if (controller.signal.aborted) return;
      client.setQueryData(receiptKey, saved);
      sessionStorage.removeItem(slot);
      setPending(undefined);
    } catch (cause) {
      if (controller.signal.aborted) return;
      if (cause instanceof ProjectError && ["INVALID_REQUEST", "NOT_FOUND"].includes(cause.code)) {
        try { persist(payload.data); setPending(undefined); }
        catch { setError("原确认记录无法更新，请先核对保存结果。"); return; }
        setError("请核对原会话或所选资料是否仍可用，调整后再确认。");
      } else {
        setError("请先核对保存结果，再决定是否重试原确认。");
        void result.refetch();
      }
    } finally {
      if (active.current === controller) active.current = undefined;
      if (!controller.signal.aborted) setBusy(false);
    }
  };

  if (result.data) return <div className="grid gap-2">
    <p role="status">项目已创建，计划已保存。</p>
    <Link className="w-fit text-primary underline" href={`/workbench/ai/projects/${result.data.id}`}>查看项目</Link>
  </div>;
  if (!canManage) return <div className="grid gap-2">
    <h3 className="font-semibold">{original.title}</h3>
    <p>{original.goal}</p>
    <ol className="list-inside list-decimal">{original.plan.stages.map((stage, index) => <li key={index}>{stage.title}</li>)}</ol>
  </div>;

  const disabled = busy || !!pending || !hydrated;
  const reference = draft.references?.find(item => item.kind === "KNOWLEDGE_BASE");
  const bases = knowledge.data?.pages.flatMap(page => page.items.filter(base => base.state === "ACTIVE")) ?? [];
  const setStages = (stages: CreateFromProjectPlan["plan"]["stages"]) => edit({ ...draft, plan: { ...draft.plan, stages } });
  return <form className="grid gap-3" onSubmit={event => { event.preventDefault(); void save(); }}>
    <ProjectFields body={draft} disabled={disabled} onChange={(key, value) => edit({ ...draft, [key]: value })} />
    <fieldset disabled={disabled} className="grid gap-3">
      <legend className="font-semibold">计划阶段</legend>
      {draft.plan.stages.map((stage, index) => <div key={index} className="grid gap-2 rounded-md border p-3">
        <label>第 {index + 1} 阶段
          <Input value={stage.title} required maxLength={256}
            onChange={event => setStages(draft.plan.stages.map((item, i) => i === index ? { ...item, title: event.target.value } : item))} />
        </label>
        <label>工作说明<Textarea value={stage.description} required maxLength={1024}
          onChange={event => setStages(draft.plan.stages.map((item, i) => i === index ? { ...item, description: event.target.value } : item))} /></label>
        <label>预期成果（可选）<Input value={stage.outcome ?? ""} maxLength={1024}
          onChange={event => setStages(draft.plan.stages.map((item, i) => i === index ? { ...item, outcome: event.target.value || undefined } : item))} /></label>
        <div className="flex flex-wrap gap-2">
          {index > 0 && <Button type="button" variant="outline" onClick={() => {
            const stages = [...draft.plan.stages];
            [stages[index - 1], stages[index]] = [stages[index], stages[index - 1]];
            setStages(stages);
          }}>上移第 {index + 1} 阶段</Button>}
          {draft.plan.stages.length > 1 && <Button type="button" variant="ghost" onClick={() => setStages(draft.plan.stages.filter((_, i) => i !== index))}>移除第 {index + 1} 阶段</Button>}
        </div>
      </div>)}
      {draft.plan.stages.length < 10 && <Button type="button" variant="outline" className="w-fit"
        onClick={() => setStages([...draft.plan.stages, { title: "", description: "" }])}>添加阶段</Button>}
    </fieldset>
    {!!draft.plan.unverified?.length && <section>
      <h3 className="font-semibold">待核对的资料与条件</h3>
      <ul className="list-inside list-disc">{draft.plan.unverified.map((item, index) => <li key={index}>{item}</li>)}</ul>
    </section>}
    <ChatStorePicker scope={scope} authorizationKey={authorizationKey} context={`project-plan:${member}:${conversation}:${id}`}
      disabled={disabled} onChange={setStore} />
    <div className="grid gap-2">
      <Button type="button" variant="outline" className="w-fit" disabled={disabled} onClick={() => setSelectKnowledge(true)}>选择知识库</Button>
      {(selectKnowledge || reference) && <label>关联知识库<Select value={reference?.targetId ?? ""} disabled={disabled}
        onChange={event => edit({ ...draft, references: event.target.value ? [{ kind: "KNOWLEDGE_BASE", targetId: event.target.value }] : undefined })}>
        <option value="">暂不关联</option>
        {reference && !bases.some(base => base.id === reference.targetId) && <option value={reference.targetId}>此前选择的知识库</option>}
        {bases.map(base => <option key={base.id} value={base.id}>{base.name}</option>)}
      </Select></label>}
      {selectKnowledge && knowledge.isError && <p role="status">暂时无法读取知识库。<Button type="button" variant="outline" onClick={() => void knowledge.refetch()}>重试</Button></p>}
      {knowledge.hasNextPage && <Button type="button" variant="outline" disabled={disabled || knowledge.isFetchingNextPage} onClick={() => void knowledge.fetchNextPage()}>查看更多知识库</Button>}
    </div>
    {error && <p role="alert">{error}</p>}
    {result.isError && <p role="status">暂时无法核对是否已创建项目。</p>}
    <div className="flex flex-wrap gap-2">
      {(pending || result.isError) && <Button type="button" variant="outline" disabled={result.isFetching || busy}
        onClick={() => void result.refetch()}>核对保存结果</Button>}
      <Button type="submit" disabled={!hydrated || busy || result.data !== null || result.isFetching || (!pending && !store.ready)}>
        {busy ? "正在保存…" : pending ? "重试原确认" : "确认创建项目"}
      </Button>
    </div>
  </form>;
}
