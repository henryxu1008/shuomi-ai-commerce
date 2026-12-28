"use client";

import Link from "next/link";
import {useSearchParams} from "next/navigation";
import { useInfiniteQuery, useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback, useEffect, useId, useRef, useState, type ReactNode } from "react";
import {fetchTaskCenterSummary} from "@/lib/api/task-center-summary";
import {reviewInScope,taskRunKey,taskFilter,taskFilterQuery,type TaskScopeKind} from "@/lib/contracts/task-center-summary";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { useWorkbenchContext } from "@/components/providers/workbench-context-provider";
import { WorkScopePicker, scopeLabel } from "./work-scope-picker";
import type { WorkScopeOption } from "@/lib/contracts/ai-workbench";
import { AIWorkbenchError, requestAIWorkbench, type AIScope } from "@/lib/api/ai-workbench";
import { fetchProductTitleProposals } from "@/lib/api/product-title-review-client";
import { contentSelectionLabel } from "@/lib/contracts/content-selection";
import { findConsoleRoute } from "@/lib/workbench/console-navigation";
import { ConsolePage, ConsoleState } from "../console/console-page";
import {WorkbenchViewNav} from "../console/workbench-view-nav";
import { ProposalSession, ReviewError, reviewQueryPolicy, reviewAccessDenied } from "../task-center/review-session";
import { TaskDetail } from "./task-detail";
import {ScheduleManager} from "./schedule-manager";
import { errorText, filters, projectTaskState, taskState, taskReason, taskPrimaryAction, reviewPrimaryAction, type TaskMode } from "./task-presentation";
import { PlannedProjectSteps } from "./planned-project-steps";
import {useNativeRuns} from "./use-native-runs";
import {NativeRunDetail,NativeRunReadStatus} from "./native-run-view";
import type {NativeRunDestinations} from "@/lib/agent-run-destination";
import layout from "../task-center/task-center.module.css";
import styles from "./task-browser.module.css";
import records from "../console/workbench-record-list.module.css";

type Selection = { kind: "task" | "review" | "native"; id: string };
type Row = Selection & {
  title: string;
  caption: string;
  summary: string;
  outcome?: string;
  projectName?: string;
  storeName?: string;
  createdAt?: string;
  state?: string;
  label?: string;
  available: boolean;
  action: string;
};

const dateAndTime = new Intl.DateTimeFormat("zh-CN", {dateStyle:"short",timeStyle:"short"});
const rowKindLabel: Record<Selection["kind"], string> = {task:"业务任务",review:"待确认事项",native:"运行记录"};

function recordStatus(row: Row) {
  return row.available ? row.label ?? taskState[row.state ?? ""] ?? "状态未知" : "状态暂不可用";
}

export function TaskBrowser({ scope, authorizationKey, mode, tasksAvailable, productReviewAvailable, titleReportAvailable, sheinRecordsAvailable, nativeRunsAvailable = false, nativeRunDestinations, initialProposalId }: {
  scope: AIScope; authorizationKey: string; mode: TaskMode; tasksAvailable: boolean; productReviewAvailable: boolean; titleReportAvailable?:boolean; sheinRecordsAvailable: boolean; nativeRunsAvailable?:boolean; nativeRunDestinations?:NativeRunDestinations; initialProposalId?: string;
}) {
  const context = useWorkbenchContext(), client = useQueryClient();
  const [schedulesView,setSchedulesView]=useState(false);
  const scheduleSearch=useSearchParams()?.toString()??(typeof window==="undefined"?"":window.location.search);
  useEffect(()=>{let active=true;queueMicrotask(()=>{if(active)setSchedulesView(new URLSearchParams(scheduleSearch).get("view")==="schedules")});return()=>{active=false}},[scheduleSearch]);
  const schedules=useQuery({queryKey:["ai-schedule-availability",scope.userId,scope.organizationId,authorizationKey],enabled:tasksAvailable && context.aiWorkbenchAvailable,queryFn:({signal})=>requestAIWorkbench({route:"schedule-availability",method:"GET",path:"schedules/availability",scope,signal}),retry:false,refetchOnWindowFocus:false});
  function showSchedules(value:boolean){setSchedulesView(value);const url=new URL(window.location.href);if(value)url.searchParams.set("view","schedules");else{url.searchParams.delete("view");url.searchParams.delete("schedule_id");url.searchParams.delete("schedule_proposal");}window.history.replaceState(null,"",url);}
  const filter = taskFilter(new URLSearchParams(scheduleSearch));
  const {kind:filterKind,id:filterId} = filter;
  const filterQuery = taskFilterQuery(filter);
  const canFilter = tasksAvailable && context.aiWorkbenchAvailable;
  const needsOption = filterKind==="project" || filterKind==="store";
  const [selection, setSelection] = useState<Selection | undefined>(initialProposalId && !needsOption && filterKind!=="invalid" ? {kind:"review", id:initialProposalId} : undefined);
  const [search, setSearch] = useState("");
  const [reviewRef, setReviewRef] = useState<string>();
  const [pausedOnly, setPausedOnly] = useState(false);
  const [projectView, setProjectView] = useState<"waiting"|"stopped">();
  const showProjectSteps = context.projectExecutionAvailable && context.permissions.includes("workbench.project.read");
  const [reviewLocked, setReviewLocked] = useState(false);
  const [taskLocked, setTaskLocked] = useState(false);
  const locked = reviewLocked || taskLocked;
  const [generation, setGeneration] = useState(0);
  const restored=useQuery({
    queryKey:["ai-task-scope",scope.userId,scope.organizationId,authorizationKey,mode,filterKind,filterId,generation],
    enabled:canFilter && needsOption && !!filterId,
    queryFn:async({signal})=>{
      const query = new URLSearchParams({kind:filterKind,[filterKind+"Id"]:filterId!});
      const page=await requestAIWorkbench({route:"task-scope-options",method:"GET",scope,signal,path:"tasks/scopes?"+query});
      const [row]=page.options;
      if(page.incomplete || page.next || page.options.length!==1 || row.scope.kind!==filterKind ||
        (filterKind==="project"?row.scope.projectId:row.scope.storeId)!==filterId) return null;
      return row;
    },
    retry:false,gcTime:0,staleTime:0,refetchOnMount:"always",refetchOnWindowFocus:false,refetchOnReconnect:false,
  });
  const filterScope=canFilter && restored.isFetchedAfterMount && restored.isSuccess && !restored.isFetching ? restored.data ?? undefined : undefined;
  const filterReady=filterKind==="all" || canFilter && filterKind!=="invalid" && (!needsOption || !!filterScope);
  const checking=canFilter && needsOption && !!filterId && restored.isFetching;
  const unavailable=!filterReady && !checking && (!canFilter || filterKind==="invalid" || !!filterId);
  const native=useNativeRuns(scope,authorizationKey,nativeRunsAvailable && filterReady && (filterKind==="all"||filterKind==="unrecorded"),generation);
  const [reviewPosition, setReviewPosition] = useState({ cursors:[undefined] as (string | undefined)[], page:1 });
  const [accessError, setAccessError] = useState<unknown>();
  const detailDialog = useRef<HTMLDialogElement>(null);
  const detailTitleId = useId();
  const detailHeading = useRef<HTMLHeadingElement>(null);
  const listHeading = useRef<HTMLHeadingElement>(null);
  const rowButtons = useRef(new Map<string, HTMLButtonElement>());
  const returnRow = useRef<string | undefined>(undefined);
  useEffect(() => {
    const dialog = detailDialog.current;
    if (selection && dialog) {
      returnRow.current = selection.kind+selection.id;
      if (!dialog.open) dialog.showModal();
      detailHeading.current?.focus({preventScroll:true});
      return () => { if (dialog.open) dialog.close(); };
    }
    if (returnRow.current !== undefined) {
      const row = rowButtons.current.get(returnRow.current);
      (row ?? listHeading.current)?.focus({preventScroll:true});
      returnRow.current = undefined;
    }
  }, [selection]);
  const showNative = native.enabled && !projectView;
  const showReviews = filterReady && !pausedOnly && !projectView && (filterKind==="all"||filterKind==="unrecorded"||filterKind==="general") && productReviewAvailable && (mode === "all" || mode === "pending");
  const canWriteReview = context.permissions.includes("listingkit.admin.write");
  const tasks = useInfiniteQuery({
    queryKey: ["ai-tasks", scope.userId, scope.organizationId, authorizationKey, mode, generation,filterQuery.toString()], enabled: tasksAvailable && filterReady,
    initialPageParam: "", queryFn: ({signal, pageParam}) => requestAIWorkbench({route:"task-list", method:"GET", path:`tasks?limit=50&${filterQuery}${pageParam ? `&after=${pageParam}` : ""}`, scope, signal}),
    getNextPageParam: (last, _pages, lastParam) => last.next && last.next !== lastParam ? last.next : undefined,
    retry:false, staleTime:0, gcTime:0, refetchOnWindowFocus:false, refetchOnReconnect:false,
    refetchInterval: query => !selection && !locked && query.state.status === "success" && query.state.data?.pages.length === 1 && query.state.data.pages[0].tasks?.some(item => item.projectionAvailable && item.state === "RUNNING") ? 15_000 : false,
  });
  // The list can lose access after the picker succeeds (including on a
  // background poll or the next page). Discard its selection and totals.
  const denied=tasks.error instanceof AIWorkbenchError &&
    ["FORBIDDEN","PERMISSION_DENIED","AUTHENTICATION_REQUIRED","UNAUTHORIZED","NOT_FOUND","IDENTITY_CONTEXT_CHANGED","ORGANIZATION_CONTEXT_CHANGED"].includes(tasks.error.code);
  const scopeLost=needsOption && denied;
  const reviews = useQuery({ ...reviewQueryPolicy,
    queryKey:["workbench", scope.userId, scope.organizationId, authorizationKey, "task-center-reviews", generation, reviewPosition],
    enabled:showReviews && !accessError,
    queryFn: ({signal}) => fetchProductTitleProposals({organizationId:scope.organizationId,limit:20,cursor:reviewPosition.cursors.at(-1),signal}),
  });
  if (reviewAccessDenied(reviews.error) && accessError !== reviews.error) {
    setAccessError(reviews.error); setReviewLocked(false);
    if (!taskLocked) setSelection(undefined);
  }
  const page = !filterReady || tasks.isError ? [] : Array.from(new Map(tasks.data?.pages.flatMap(part => part.tasks ?? []).map(item => [item.id, item]) ?? []).values());
  const incomplete = tasks.data?.pages.some(page=>page.incomplete) ?? false;
  const matchesMode = (state?: string) => pausedOnly ? state === "PAUSED" : mode === "all" ||
    mode === "pending" && state === "WAITING_CONFIRMATION" || mode === "running" && state === "RUNNING" ||
    mode === "completed" && state === "COMPLETED" || mode === "errors" && state === "ERROR";
  const taskRows: Row[] = page.filter(item => projectView === "stopped" ? item.projectExecutionState === "stopped" : matchesMode(item.state) || pausedOnly && item.projectExecutionState === "paused").map(item => ({
    kind:"task",id:item.id,title:item.title,caption:item.businessScope ? scopeLabel(item.businessScope) : "未记录工作范围",
    summary:[projectTaskState[item.projectExecutionState ?? ""],item.projectionAvailable ? taskReason(item.reason ?? "", item.kind) ?? item.goalSummary ?? "" : "状态暂不可用"].filter(Boolean).join(" · "),
    projectName:item.businessScope?.projectName,storeName:item.businessScope?.storeName,createdAt:item.createdAt,
    state:item.state,available:item.projectionAvailable,
    action:taskPrimaryAction(item, {available:productReviewAvailable && !accessError,writable:canWriteReview}),
  }));
  // Correlation only removes a proposal when its task is actually in this visible page.
  const matchesSearch = (row: Row) => `${row.title} ${row.caption} ${row.summary} ${row.outcome??""}`.toLocaleLowerCase().includes(search.trim().toLocaleLowerCase());
  const visibleTaskRows = taskRows.filter(matchesSearch);
  const linked = new Set(page.filter(item => visibleTaskRows.some(row => row.id === item.id)).map(item => item.reviewId).filter(Boolean));
  const reviewRows: Row[] = !showReviews || accessError || reviews.isError || reviews.isFetching ? [] : (reviews.data?.items ?? []).filter(item => reviewInScope(item,filterKind) && !linked.has(item.proposal_id)).map(item => ({
    kind:"review",id:item.proposal_id,title:"restoration" in item && item.restoration?"恢复与组合文案":"policy" in item && item.policy === "product-content-review-v1" ? "完善与本地化标准商品内容" : "调整标准商品标题",
    caption:`${item.product_key} · ${item.workbench_scoped?"硕米 Chat":"未记录工作范围"}`,summary:`${item.state === "accepted" ? "已接受，待应用" : "提案待审核"} · 基线 ${item.base_version} · 提案修订 ${item.proposal_revision}${"content_selection" in item ? ` · ${contentSelectionLabel(item.content_selection)}` : ""}`,
    state:"WAITING_CONFIRMATION",available:true,action:reviewPrimaryAction(item.state,canWriteReview),
  }));
  const linkedRuns=new Set(page.map(taskRunKey).filter(Boolean));
  const nativeRows:Row[]=!showNative ? [] : native.items.filter(item=>!linkedRuns.has(item.key)&&matchesMode(item.state)).map(item=>({kind:"native",id:item.key,title:item.title,caption:`${item.caption} · 未记录工作范围`,summary:item.summary,outcome:item.outcome,label:item.label,state:item.state,available:true,action:"查看运行记录"}));
  const rows = [...visibleTaskRows, ...reviewRows.filter(matchesSearch), ...nativeRows.filter(matchesSearch)];
  rows.sort((a,b) => Number(b.state === "WAITING_CONFIRMATION") - Number(a.state === "WAITING_CONFIRMATION"));
  const searching = filterReady && !incomplete && tasksAvailable && projectView !== "waiting" && (mode !== "all" || pausedOnly || projectView === "stopped") && !tasks.isPending && !tasks.isFetching && !tasks.isError && taskRows.length === 0 && tasks.hasNextPage;
  const fetchNextPage = tasks.fetchNextPage, loadedPages = tasks.data?.pages.length ?? 0;
  useEffect(() => { if (searching && !locked) void fetchNextPage(); }, [searching, locked, fetchNextPage, loadedPages]);
  const moreSources = [
    tasksAvailable && filterReady && !denied && tasks.hasNextPage && "更早任务",
    showReviews && !accessError && reviews.data?.next_cursor && "下一页提案",
    showReviews && !accessError && reviewPosition.cursors.length>1 && "上一页提案",
    ...(showNative ? native.sources : []).filter(source=>source.next && !source.loading && !source.error).map(source=>source.entry.name+"的运行记录"),
    showNative && native.catalog.hasNextPage && "更多任务来源",
  ].filter(Boolean);
  const refetchReviews = reviews.refetch;
  const reviewChanged = useCallback(() => {
    if(showReviews && !accessError) void refetchReviews();
    void client.invalidateQueries({queryKey:["ai-task",scope.userId,scope.organizationId,authorizationKey]});
    void client.invalidateQueries({queryKey:["ai-tasks",scope.userId,scope.organizationId,authorizationKey]});
    void client.invalidateQueries({queryKey:["task-center-summary",scope.userId,scope.organizationId,authorizationKey]});
  }, [showReviews, accessError, refetchReviews, client, scope.userId, scope.organizationId, authorizationKey]);
  // A partial Task projection cannot discard the Review owner's unknown intent.
  const observeReview = useCallback((id?: string) => { if (id && !locked) setReviewRef(id); }, [locked, setReviewRef]);
  function select(next?: Selection, nextFilter?: URLSearchParams) {
    if (locked) return;
    setSelection(next); setReviewRef(next?.kind === "task" ? page.find(item=>item.id===next.id)?.reviewId : undefined);
    const url = new URL(window.location.href);
    if (next?.kind === "review") url.searchParams.set("proposal_id", next.id); else url.searchParams.delete("proposal_id");
    if (nextFilter) {
      for(const name of ["scopeKind","projectId","storeId"]) url.searchParams.delete(name);
      if(nextFilter.get("scopeKind")!=="all") nextFilter.forEach((value,name)=>url.searchParams.set(name,value));
    }
    window.history.replaceState(null,"",url);
  }
  function changeFilter(kind:TaskScopeKind, option?:WorkScopeOption) {
    if (locked) return;
    const id=kind==="project"?option?.scope.projectId:option?.scope.storeId;
    select(undefined,taskFilterQuery({kind,id}));
    setReviewPosition({cursors:[undefined],page:1});
  }
  function refresh() {
    if (locked) return;
    if (selection?.kind !== "task") select();
    setGeneration(value=>value+1); setReviewPosition({cursors:[undefined],page:1}); setAccessError(undefined);
    refreshTaskDetail();
  }
  function refreshTaskDetail() {
    if (locked || selection?.kind !== "task") return;
    void client.invalidateQueries({queryKey:["ai-task",scope.userId,scope.organizationId,authorizationKey,selection.id]});
    if (reviewRef) void client.invalidateQueries({queryKey:["workbench",JSON.stringify([scope,authorizationKey]),"title-proposal",reviewRef]});
  }
  const renderReview = (id: string) => <ProposalSession key={id} titleReportAvailable={titleReportAvailable && !reviews.data?.items.some(p=>p.proposal_id===id && p.workbench_scoped)} proposalId={id} organizationId={scope.organizationId} scope={JSON.stringify([scope,authorizationKey])}
    userId={scope.userId} roles={context.roles} permissions={context.permissions} onLocked={setReviewLocked} interactionLocked={taskLocked}
    onDenied={error=>{setReviewLocked(false);setAccessError(error);if(!taskLocked)setSelection(undefined);}} onChanged={reviewChanged} />;
  const canChat = tasksAvailable && context.aiWorkbenchAvailable && context.effectiveOrganization?.capabilities?.["workbench.chat.use"] === true && context.aiWorkbenchPlanningReadiness === "AVAILABLE";
  const available = tasksAvailable || nativeRunsAvailable || productReviewAvailable || sheinRecordsAvailable && (mode === "all" || mode === "completed");
  const [summaryOpen,setSummaryOpen]=useState(false);
  let detail: ReactNode = <ConsoleState kind="empty" title="选择一条任务或待确认事项">查看当前状态、建议与依据，再决定下一步操作。</ConsoleState>;
  if (selection?.kind === "task" && tasksAvailable) detail = <><TaskDetail key={selection.id} scope={scope} authorizationKey={authorizationKey} taskId={selection.id} embedded interactionLocked={reviewLocked} onLocked={setTaskLocked} onChanged={reviewChanged} onReviewReference={productReviewAvailable ? observeReview : undefined} />{productReviewAvailable && reviewRef ? <section aria-label="商品建议" className={styles.reviewSection}><h3>商品建议</h3>{renderReview(reviewRef)}</section> : null}</>;
  if (selection?.kind === "review" && productReviewAvailable) detail = renderReview(selection.id);
  const selectedNative=selection?.kind==="native"?native.items.find(item=>item.key===selection.id):undefined;
  if(selectedNative)detail=<NativeRunDetail record={selectedNative} locked={locked} scope={scope} destinations={nativeRunDestinations}/>;
  const statusLink = (filter: (typeof filters)[number]) => <Link key={filter.mode} href={filterKind==="all"?filter.href:filter.href+"?"+filterQuery}
    aria-current={!projectView && !pausedOnly && mode===filter.mode ? "page" : undefined}
    aria-disabled={locked || undefined} tabIndex={locked ? -1 : undefined} prefetch={false}
    onClick={event=>{
      if(locked)event.preventDefault();
      else if(pausedOnly||projectView){select();setPausedOnly(false);setProjectView(undefined);}
    }}>{filter.mode==="running"?"进行中":filter.mode==="errors"?"异常任务":filter.label}</Link>;
  if(schedulesView&&context.aiWorkbenchAvailable)return <ScheduleManager key={JSON.stringify([scope,authorizationKey])} scope={scope} authorizationKey={authorizationKey} canUse={context.permissions.includes("workbench.agent.use")} onBack={()=>showSchedules(false)}/>;
  return <ConsolePage layout="overview" title="任务中心" description={canChat ? "通过硕米 Chat 发起任务，在这里跟踪进展、处理确认事项并查看成果。" : "在这里跟踪任务进展、处理确认事项并查看成果。"} breadcrumbs={findConsoleRoute(filters.find(item=>item.mode===mode)!.href)?.trail}
    actions={canChat ? <Button asChild><Link href="/workbench/ai/chat/new" prefetch={false} aria-disabled={locked || undefined}
      tabIndex={locked ? -1 : undefined} onClick={event=>{if(locked)event.preventDefault();}}>＋ 新建任务</Link></Button> : undefined}>
    <WorkbenchViewNav className={records.segments} label="任务状态">
      {statusLink(filters[0])}
      {showProjectSteps && <Button variant="outline" disabled={locked} aria-pressed={projectView==="waiting"} onClick={()=>{select();setPausedOnly(false);setProjectView(value=>value==="waiting"?undefined:"waiting");}}>待启动</Button>}
      {filters.slice(1).filter(filter=>tasksAvailable || nativeRunsAvailable || filter.mode==="pending" && productReviewAvailable || filter.mode==="completed" && sheinRecordsAvailable).map(statusLink)}
      {tasksAvailable || nativeRunsAvailable ? <Button variant="outline" disabled={locked} aria-pressed={pausedOnly} onClick={()=>{select();setProjectView(undefined);setPausedOnly(value=>!value);}}>已暂停</Button> : null}
      {showProjectSteps && tasksAvailable && <Button variant="outline" disabled={locked} aria-pressed={projectView==="stopped"} onClick={()=>{select();setPausedOnly(false);setProjectView(value=>value==="stopped"?undefined:"stopped");}}>已停止</Button>}
      {schedules.data?.enabled?<Button variant="outline" disabled={locked} onClick={()=>showSchedules(true)}>定时任务</Button>:null}
    </WorkbenchViewNav>
    <Card className={styles.filterBar}>
      <input className={styles.search} type="search" aria-label="搜索已加载记录" placeholder="搜索已加载记录中的任务、店铺或项目"
        value={search} disabled={locked} onChange={event=>setSearch(event.target.value)} />
      <Button variant="outline" size="sm" disabled={locked || !search} onClick={()=>setSearch("")}>清除搜索</Button>
      <Button variant="outline" size="sm" disabled={locked} onClick={refresh}>刷新状态</Button>
      {canFilter ? <label className={styles.scopeFilter}>工作范围<select aria-label="工作范围筛选" value={filterKind} disabled={locked} onChange={event=>changeFilter(event.target.value as TaskScopeKind)}>{filterKind==="invalid" && <option value="invalid" disabled>范围无效</option>}<option value="all">全部范围</option><option value="general">通用业务</option><option value="project">项目</option><option value="store">店铺</option><option value="unrecorded">未记录工作范围</option></select></label> : null}
      {canFilter && needsOption ? <WorkScopePicker key={filterKind+generation} initialKind={filterKind} fixedKind scope={scope} authorizationKey={JSON.stringify([authorizationKey,mode,generation,scopeLost])} disabled={locked} selected={scopeLost?undefined:filterScope} onSelect={value=>changeFilter(filterKind,value)}/> : null}
      {checking && <p role="status">正在核对原工作范围…</p>}
      {(unavailable || scopeLost) && <p role="status">原工作范围不可用，请重新选择。{!canFilter && <Button variant="outline" disabled={locked} onClick={()=>changeFilter("all")}>查看全部可见任务</Button>}</p>}
    </Card>
    <details className={styles.filterHelp} open={summaryOpen} onToggle={event=>setSummaryOpen(event.currentTarget.open)}>
      <summary>任务统计和说明</summary>
      {summaryOpen && <TaskStatistics scope={scope} authorizationKey={authorizationKey} generation={generation}
        filter={filterQuery.toString()} available={available} filterReady={filterReady && !denied}/>}
    </details>
    {projectView==="waiting" ? filterReady && !denied && ["all","project","store"].includes(filterKind)
      ? <PlannedProjectSteps scope={scope} authorizationKey={authorizationKey} generation={generation} search={search} locked={locked} projectId={filterScope?.scope.projectId} storeId={filterScope?.scope.storeId}/>
      : <ConsoleState kind="empty" title="请选择包含项目的工作范围" />
    : !available ? <ConsoleState kind="unavailable" title="暂未启用">当前应用未启用硕米 Chat 与业务任务。</ConsoleState> :
    <>
      {selection && <dialog ref={detailDialog} className={styles.detailDialog} aria-labelledby={detailTitleId}
        onCancel={event=>{
          // Nested previews and confirmations own their own Escape dismissal.
          if (event.target !== event.currentTarget) return;
          event.preventDefault();
          select();
        }}>
        <header className={styles.detailHeader}><h2 id={detailTitleId} tabIndex={-1} ref={detailHeading}>任务详情</h2>
          <div className={styles.detailActions}>
            {selection.kind==="task" && <Button size="sm" variant="outline" disabled={locked} onClick={refreshTaskDetail}>刷新详情</Button>}
            <Button size="sm" variant="outline" disabled={locked} onClick={()=>select()}>返回列表</Button>
          </div>
        </header>
        <div className={styles.detailBody}>{detail}</div>
      </dialog>}
      <Card className={records.panel}><header className={records.panelHeader}><h2 tabIndex={-1} ref={listHeading}>任务列表</h2><span className={records.muted}>已显示 {rows.length} 项</span></header>
        {tasksAvailable && filterReady && tasks.isPending ? <ConsoleState kind="loading" title={mode==="all" ? "正在读取任务" : "正在查找符合筛选的任务"} /> : null}
        {tasksAvailable && filterReady && !scopeLost && tasks.isError ? <ConsoleState kind="error" title={tasks.data ? "部分任务读取失败" : "任务读取失败"}>{errorText(tasks.error)} <Button variant="outline" disabled={locked} onClick={()=>void(tasks.isFetchNextPageError ? tasks.fetchNextPage() : tasks.refetch())}>重试</Button></ConsoleState> : null}
        {showReviews && (reviews.isPending || reviews.isFetching) && !accessError ? <ConsoleState kind="loading" title="正在读取内容提案">正在校验当前授权范围。</ConsoleState> : null}
        {accessError || showReviews && reviews.isError ? <ReviewError error={accessError ?? reviews.error} recover={refresh} /> : null}
        {rows.length>0 && <div className={records.scroll} tabIndex={0} role="region" aria-label="任务列表">
          <table className={records.table} aria-label="业务任务与待确认事项">
            <thead><tr>{["任务名称","关联项目","关联范围","创建时间","执行状态","操作"].map(label=><th scope="col" key={label}>{label}</th>)}</tr></thead>
            <tbody>{rows.map(row=><tr key={row.kind+row.id}>
              <td><strong>{row.title}</strong><small className={records.muted}>{rowKindLabel[row.kind]}</small>
                {row.summary && <small className={records.muted}>{row.summary}</small>}
                {row.outcome && <small className={records.muted}>{row.outcome}</small>}</td>
              <td>{row.projectName ?? "—"}</td>
              <td>{row.storeName ?? (row.projectName ? "项目" : row.caption)}</td>
              <td>{row.createdAt?<time dateTime={row.createdAt}>{dateAndTime.format(new Date(row.createdAt))}</time>:"—"}</td>
              <td><span className={records.pill} data-state={row.state}>{recordStatus(row)}</span></td>
              <td><Button size="sm" variant="outline"
                ref={element=>{if(element)rowButtons.current.set(row.kind+row.id,element);else rowButtons.current.delete(row.kind+row.id);}}
                disabled={locked} aria-haspopup="dialog" aria-label={[row.title,row.caption,recordStatus(row),row.action].join(" ")} onClick={()=>select(row)}>{row.action}</Button></td>
            </tr>)}</tbody>
          </table>
        </div>}
        {searching || tasks.isFetchingNextPage ? <ConsoleState kind="loading" title="正在查找符合筛选的任务" /> : null}
        {incomplete ? <ConsoleState kind="unavailable" title="部分任务暂不可读">请核对权限，或刷新当前范围。</ConsoleState> : null}
        {filterReady && !incomplete && !rows.length && !searching && !tasks.isFetching && (!showReviews || !reviews.isFetching) && moreSources.length>0 &&
          <p className={styles.summaryNote} role="status">{search.trim()?"已加载记录中没有匹配项。":"已加载记录中没有符合筛选的任务。"}还可继续查找{moreSources.join("、")}。</p>}
        {filterReady && !incomplete && !rows.length && !searching && !moreSources.length && (!showNative || native.ready) && (!tasksAvailable || !tasks.isPending && !tasks.isError) && (!showReviews || reviews.isSuccess && !reviews.isFetching) ? <ConsoleState kind="empty" title={search ? "已加载记录中没有匹配项" : "当前筛选无任务"}>任务沿原业务入口发起；已生成建议的运行保留在全部记录，待确认提案按原审核权限读取。</ConsoleState> : null}
        <section aria-label="继续查找记录">
          {showNative && <NativeRunReadStatus runs={native} locked={locked}/>}
          {tasksAvailable && filterReady && !denied && tasks.hasNextPage && !searching ? <Button variant="outline" disabled={locked || tasks.isFetching} onClick={()=>void tasks.fetchNextPage()}>加载更早任务</Button> : null}
          {showReviews && !accessError ? <div className={styles.pagination}><span>提案第 {reviewPosition.page} 页</span>
            <Button variant="outline" size="sm" disabled={locked || reviews.isFetching || reviewPosition.cursors.length<=1} onClick={()=>{select();setReviewPosition(old=>({cursors:old.cursors.slice(0,-1),page:old.page-1}));}}>上一页提案</Button>
            <Button variant="outline" size="sm" disabled={locked || reviews.isFetching || !reviews.data?.next_cursor} onClick={()=>{const cursor=reviews.data?.next_cursor;if(cursor){select();setReviewPosition(old=>({cursors:[...old.cursors,cursor].slice(-50),page:old.page+1}));}}}>下一页提案</Button>
            <p>提案每页最多 20 条。翻页只切换提案，已加载的业务任务和运行记录保留。</p>
          </div> : null}
        </section>
      </Card>

    </>}
    {sheinRecordsAvailable && (mode==="all" || mode==="completed") ? <Card className={styles.history}><h2>历史已完成工作记录</h2><p>本地资料准备记录仍由原业务来源读取。</p><Button asChild variant="outline"><Link href="/workbench/ai/tasks/completed/history" prefetch={false} aria-disabled={locked || undefined} tabIndex={locked ? -1 : undefined} onClick={event=>{if(locked)event.preventDefault();}}>查看历史记录</Link></Button></Card> : null}
  </ConsolePage>;
}

function TaskStatistics({scope,authorizationKey,generation,filter,available,filterReady}:{
  scope:AIScope; authorizationKey:string; generation:number; filter:string; available:boolean; filterReady:boolean;
}){
  const summary=useQuery({queryKey:["task-center-summary",scope.userId,scope.organizationId,authorizationKey,generation,filter],enabled:available&&filterReady,queryFn:({signal})=>fetchTaskCenterSummary(scope,filter,signal),retry:false,staleTime:0,gcTime:0,refetchOnWindowFocus:false,refetchOnReconnect:false});
  const metrics = [
    {label:"待确认",state:"WAITING_CONFIRMATION"},
    {label:"执行中",state:"RUNNING"},
    {label:"已完成",state:"COMPLETED"},
    {label:"异常",state:"ERROR"},
    {label:"已暂停",state:"PAUSED"},
  ] as const;
  const summaryReady=available&&filterReady&&summary.isSuccess&&!summary.isFetching&&summary.data.status==="complete";
  return <>
      <div className={layout.metrics} aria-label="当前范围任务统计">
        {metrics.map(metric=><Card className={layout.metric} key={metric.state}><h2>{metric.label}</h2><strong className={styles.metricNumber} data-state={metric.state}>{summaryReady?summary.data.counts?.[metric.state]:!available?"未启用":!filterReady?"待选择":summary.isPending||summary.isFetching?"读取中":"暂不可用"}</strong></Card>)}
      </div>
      <p className={styles.summaryNote} role="status">{summaryReady?
        "统计覆盖当前权限和工作范围，不受分页影响"+(summary.data.excluded?"；另有 "+summary.data.excluded+" 条记录可在“全部”中查看。":"。")
        : !available?"当前没有已启用的任务来源。":!filterReady?"请选择项目或店铺后查看统计。"
        : summary.isPending||summary.isFetching?"正在统计当前范围内的任务…":"部分任务来源暂不可用，当前无法给出完整统计，请刷新重试。"}</p>
      <p className={styles.summaryNote}>搜索仅查找已加载记录。任务完成后，应用建议或发布商品仍需单独确认。</p>
  </>;
}
