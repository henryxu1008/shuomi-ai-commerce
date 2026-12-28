"use client";
import Link from "next/link";
import Image from "next/image";
import { useSearchParams } from "next/navigation";
import { Suspense, useEffect, useRef, useState, type FormEvent, type ReactNode, type RefObject } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowLeft, Plus, Target } from "lucide-react";
import { z } from "zod";
import { useWorkbenchContext } from "@/components/providers/workbench-context-provider";
import { ConsolePage, ConsoleState } from "../console/console-page";
import { ResourceDialog } from "../resources/resource-dialog";
import { useResourcePending } from "../resources/resource-pending";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { cockpitRequest, cockpitErrorText, CockpitError, type CockpitScope } from "@/lib/api/operations-cockpit";
import { cockpitID, cockpitCapabilities, cockpitDetail, cockpitEndpoint, cockpitGoal, cockpitGoals, cockpitHead, cockpitMatrix, cockpitRecord, cockpitReceipt, cockpitRules, centsInput, moneyCents, moneyText, ratioText, type CockpitCapabilities, type CockpitGoalConfig, type CockpitRecord, type CockpitRule } from "@/lib/contracts/operations-cockpit";
import styles from "./cockpit.module.css";

type Mode = "goals" | "settings" | "stores" | "alerts" | "advice";
type Period = { startDate: string; endDate: string };
const names = { goals: "目标管理", settings: "设置经营目标", stores: "店铺矩阵", alerts: "经营预警", advice: "经营建议" };
const stateNames: Record<string, string> = { loss: "亏损", break_even: "收支平衡", recorded_complete: "录入完整", data_incomplete: "数据不完整", normal: "正常", attention: "需关注", abnormal: "异常", not_started: "尚未开始", pending_data: "待完整数据" };
const fields = ["revenue", "refunds", "procurement", "logistics", "platform", "advertising", "other"] as const;
const labels = ["销售收入（退款前）", "退款", "本期已销售商品采购成本", "物流成本", "平台费用", "广告成本", "其他成本"];
function addDays(day: string, count: number) { const d = new Date(day + "T00:00:00Z"); d.setUTCDate(d.getUTCDate() + count); return d.toISOString().slice(0, 10); }
function lastPeriod(today: string): Period { return { startDate: addDays(today, -7), endDate: addDays(today, -1) }; }
function naturalPeriod(day: string, frequency: CockpitGoalConfig["frequency"]): Period {
 const d = new Date(day + "T00:00:00Z");
 if (frequency === "day") return { startDate: day, endDate: day };
 if (frequency === "week") { const startDate = addDays(day, -(d.getUTCDay() + 6) % 7); return { startDate, endDate: addDays(startDate, 6) }; }
 const startDate = day.slice(0, 7) + "-01", next = new Date(Date.UTC(d.getUTCFullYear(), d.getUTCMonth() + 1, 1)).toISOString().slice(0, 10); return { startDate, endDate: addDays(next, -1) };
}
function periodQuery(p: Period) { return new URLSearchParams(p).toString(); }
function linkedPeriod(today: string, query: URLSearchParams): Period {
 const startDate = query.get("startDate") ?? "", endDate = query.get("endDate") ?? "";
 if(z.iso.date().safeParse(startDate).success && z.iso.date().safeParse(endDate).success && startDate<=endDate && endDate<today && (Date.parse(endDate)-Date.parse(startDate))/86400000<366)return {startDate,endDate};
 return lastPeriod(today);
}
const intentSchema = z.strictObject({ key: z.uuid(), path: z.enum(["facts", "goals", "goals/restore"]), body: z.string().max(16384) }).refine(v => { try { return cockpitEndpoint(v.path, "POST")?.input?.safeParse(JSON.parse(v.body)).success === true; } catch { return false; } });
type Intent = z.infer<typeof intentSchema>;
const factIntent=intentSchema.refine(v=>v.path==="facts");
const goalIntent=intentSchema.refine(v=>v.path!=="facts");
const maintenanceIntent=intentSchema.refine(v=>v.path==="goals");
function useCommands(scope: CockpitScope, object: "facts"|"goals", capabilities:CockpitCapabilities|undefined) {
 const context = useWorkbenchContext(), live = useRef(context), mounted = useRef(true), running = useRef(false), client = useQueryClient(), [busy, setBusy] = useState(false), [message, setMessage] = useState(""), [lastSaved, setLastSaved] = useState<z.infer<typeof cockpitReceipt> | null>(null);
 // Read the render's current identity before accepting a late result.
 useEffect(() => {live.current = context;},[context]);
 useEffect(() => {mounted.current=true;return () => { mounted.current = false; };}, []);
 const pending = useResourcePending({ expectedUserId: scope.userId, expectedOrganizationId: scope.organizationId }, ["operations-cockpit",object], object==="facts"?factIntent:goalIntent, { maxLength: 32768 });
 const goalPending = useResourcePending({ expectedUserId: scope.userId, expectedOrganizationId: scope.organizationId }, ["operations-cockpit", "current-goal-maintenance"], maintenanceIntent, { maxLength: 32768 });
 const [deniedKey,setDeniedKey]=useState(""),[maintenanceGoal,setMaintenanceGoal]=useState("");
 useEffect(() => context.registerOrganizationSwitchGuard(() => !running.current && !pending.error && !goalPending.error), [context, pending.error,goalPending.error]);
 function stillCurrent() { const c = live.current; return mounted.current && c.user?.id === scope.userId && c.effectiveOrganization?.id === scope.organizationId && !c.error && !c.blockingError && !c.isLoading && !c.isSwitching; }
 async function execute(intent: Intent,maintenance=false) {
  const slot=maintenance?goalPending:pending;
  if (!stillCurrent() || running.current || !slot.ready || maintenance && intent.path==="facts") return false;
  try {
   slot.persist(intentSchema.parse(intent)); running.current = true; setBusy(true); setMessage("");
   const receipt = await cockpitRequest(scope, intent.path, cockpitReceipt, { method: "POST", headers: { "Content-Type": "application/json", "Idempotency-Key": intent.key }, body: intent.body });
   const body = JSON.parse(intent.body); if (receipt.commandId !== intent.key || receipt.id !== body.id) throw new CockpitError("OUTCOME_UNKNOWN");
   if (!stillCurrent()) return false;
   slot.clear(intent);
   await client.invalidateQueries({ queryKey: ["operations-cockpit", scope.userId, scope.organizationId] });
   if (!stillCurrent()) return false; setLastSaved(receipt); setMessage(`已保存，回执版本 V${receipt.revision}。`); return true;
  } catch (error) {
   if (stillCurrent() && error instanceof CockpitError && ["INVALID_REQUEST", "PERIOD_OVERLAP", "REVISION_MISMATCH", "AMOUNT_OUT_OF_RANGE"].includes(error.code)) { try { slot.clear(intent); } catch {} }
   if(error instanceof CockpitError && error.code==="FORBIDDEN" && stillCurrent()) {if(!maintenance)setDeniedKey(intent.key);void client.invalidateQueries({queryKey:["operations-cockpit",scope.userId,scope.organizationId]});}
   if (stillCurrent()) setMessage(cockpitErrorText(error)); return false;
  } finally { running.current = false; if (mounted.current) setBusy(false); }
 }
 function canMaintain(head:z.infer<typeof cockpitHead>|null){
  const original=pending.command;
  if(!head?.canReconfigure || !original || !capabilities?.access.goalsRead || goalPending.command || goalPending.error) return false;
  const body=commandBody(original);
  if(body.id!==head.goalId || "fact" in body) return false;
  // An invalid head prevents reading the restore source. Only the head grants
  // reconfiguration, never access to the missing version or a restore replay.
  return deniedKey===original.key || !head.scopeValid && ("sourceRevision" in body || !storeScope(capabilities,body.goal.storeIds));
 }
 const goalsPending=maintenanceGoal || goalPending.command || goalPending.error || !goalPending.ready ? goalPending:pending;
 function save(path:Intent["path"],body:{id:string} & Record<string,unknown>) {
  if(path!=="facts" && (!goalsPending.ready || goalsPending.command)) return Promise.resolve(false);
  return execute({path,key:crypto.randomUUID(),body:JSON.stringify(body)},path!=="facts" && body.id===maintenanceGoal);
 }
 return { scope,capabilities,busy,message,pending,goalPending,goalsPending,canMaintain,lastSaved,execute,save,
  beginMaintenance:(head:z.infer<typeof cockpitHead>)=>{
   if(stillCurrent()&&!running.current&&canMaintain(head))setMaintenanceGoal(head.goalId);
  },
 };
}
type Commands = ReturnType<typeof useCommands>;
type GoalData = z.infer<typeof cockpitGoals>;
function commandBody(intent:Intent) {
 return cockpitEndpoint(intent.path,"POST")!.input!.parse(JSON.parse(intent.body));
}
function storeScope(caps:CockpitCapabilities, ids:string[]) {
 const stores=ids.map(id=>caps.stores.find(store=>store.id===id));
 if (!stores.every(store=>store!==undefined)) return null;
 return stores.map(store=>store.name+"（"+store.platform.toUpperCase()+" · "+store.region+"）").join("、");
}
function GoalSummary({goal}:{goal:CockpitGoalConfig}) {
 return <>
  <p>{{day:"每日",week:"每周",month:"每月"}[goal.frequency]} · {goal.period.startDate} 至 {goal.period.endDate}</p>
  <p>目标净利润 <strong>{moneyText(goal.profit)}</strong>，最低净利润率 {goal.minimumMarginBps===null?"未启用":goal.minimumMarginBps/100+"%"}</p>
  <p>正常阈值 {goal.normalBps/100}%，关注阈值 {goal.attentionBps/100}%</p>
 </>;
}
function useGoalHistory(scope:CockpitScope, before:string, enabled:boolean) {
 const history=useQuery({
  queryKey:["operations-cockpit",scope.userId,scope.organizationId,"goal-history",before],
  queryFn:({signal})=>cockpitRequest(scope,"goals/history"+(before?"?beforeRevision="+before:""),z.array(cockpitGoal).max(20),{signal}),
  enabled, retry:false, staleTime:0, gcTime:0,
 });
 const pending=enabled && (history.isFetching || !history.isFetchedAfterMount);
 return {isPending:pending, error:enabled && history.error, data:enabled && !pending && history.isSuccess?history.data:undefined};
}
function PendingCommand({commands,intent,goals,maintenance=false,storeId}:{
 commands:Commands; intent:Intent; goals?:GoalData; maintenance?:boolean; storeId?:string;
}) {
 const {scope,capabilities}=commands, body=commandBody(intent);
 const source="sourceRevision" in body?body.sourceRevision:null;
 // Restore requests contain only a reference. Never substitute the current goal or a nearby version.
 const before=source?(BigInt(source)+BigInt(1)).toString():"";
 const history=useGoalHistory(scope,before,!!source && !!capabilities?.access.goalsRead && goals?.goal?.id===body.id);
 const version=history.data?.find(v=>v.id===body.id && v.revision===source);
 const goal="goal" in body?body.goal:version?.config;
 const fact="fact" in body?body.fact:null;
 const ids="storeId" in body?[body.storeId]:goal?.storeIds;
 const stores=capabilities && ids?storeScope(capabilities,ids):null;
 const title=maintenance?"当前目标维护结果待确认":"保存结果待确认";
 const create=body.expectedRevision==="0";
 const canRead=fact?capabilities?.access.storesRead:capabilities?.access.goalsRead && !!goals;
 const canRetry=fact?capabilities?.access.factsWrite:
  goals?.head?.canReconfigure && goals.head.goalId===body.id ||
  create && !goals?.head && !goals?.goal && !goals?.goalUnavailable && capabilities?.access.goalsCreate;
 return <Card role="region" aria-label={title} className={styles.panel}>
  <h2>{title}</h2>
  {!capabilities||history.isPending?<p>正在核对原操作权限…</p>:
   !canRead||!stores?<p>暂时无法核实原操作的店铺范围或访问权限。原请求已保留，请确认权限后刷新数据。</p>:
   "storeId" in body && storeId && body.storeId!==storeId?<p>另有经营记录待确认，请返回店铺矩阵核对。</p>:<>
    {maintenance && commands.pending.command && <p>这是独立的当前目标维护，另一次待确认的原操作仍单独保留。</p>}
    <p><strong>{fact?create?"新增经营记录":"修正经营记录":source?"恢复历史目标 V"+source+" 为新版本":create?"新建经营目标":"修改经营目标"}</strong>
     {!create && <> · 基于 V{body.expectedRevision}</>}</p>
    <p>店铺：{stores}</p>
    {goal && <GoalSummary goal={goal}/>}
    {fact && <>
     {!create && <p>记录编号：{body.id}</p>}
     <p>{fact.period.startDate} 至 {fact.period.endDate}</p>
     <p>{fields.map((f,i)=>labels[i]+" "+moneyText(fact.amounts[f])).join("，")}</p>
     <p className="whitespace-pre-wrap">备注：{fact.note||"无"}</p>
    </>}
    <p>操作编号：{intent.key}</p>
    {canRetry?<><p>重试将按以上内容重新提交。若上次未保存，此次可能完成保存。</p>
     <Button disabled={commands.busy} onClick={()=>void commands.execute(intent,maintenance)}>{maintenance?"重试当前目标维护":"重试原操作"}</Button></>:
     <p>当前无法提交这项操作。原请求已保留，请核对权限和当前版本。</p>}
   </>}
 </Card>;
}
function CommandFeedback({ commands, goals, storeId }: { commands: Commands; goals?:GoalData; storeId?:string }) {
 return <>
  {commands.message && <p role="status" className={styles.message}>{commands.message}</p>}
  {commands.pending.error && <ConsoleState kind="error" title="原操作无法读取，请保留本浏览器状态并联系管理员" />}
  {commands.pending.command && <PendingCommand commands={commands} intent={commands.pending.command} goals={goals} storeId={storeId}/>}
  {goals && commands.goalPending.error && <ConsoleState kind="error" title="当前目标维护操作无法读取，请保留本浏览器状态并联系管理员" />}
  {goals && commands.goalPending.command && <PendingCommand commands={commands} intent={commands.goalPending.command} goals={goals} maintenance/>}
 </>;
}
function Panel({ title, children, className = "" }: { title: string; children: ReactNode; className?: string }) { return <Card className={`${styles.panel} ${className}`}><h2>{title}</h2>{children}</Card>; }
function DesignDot({ asset, size }: { asset: string; size: number }) {
 return <span className={styles.designDot} aria-hidden="true"><Image className={styles.assetDark} src={`/figma/cockpit/${asset}-dark.svg`} alt="" width={size} height={size}/><Image className={styles.assetLight} src={`/figma/cockpit/${asset}-light.svg`} alt="" width={size} height={size}/></span>;
}
function Badge({ state }: { state: string }) { return <span className={styles.badge} data-state={state}>{stateNames[state] ?? state}</span>; }
function ruleState(level: CockpitRule["level"]) { return level === "critical" ? "abnormal" : level === "data" ? "data_incomplete" : "attention"; }
function Empty({ title, children }: { title: string; children?: ReactNode }) { return <ConsoleState kind="empty" title={title}>{children}</ConsoleState>; }

function CockpitMetric({ label, value, note, tone }: { label: string; value: ReactNode; note: string; tone: "info" | "data" | "danger" | "warning" | "goal" }) {
 return (
  <Card className={`${styles.alertStat} ${styles.cockpitMetric}`} data-tone={tone} role="group" aria-label={label}>
   <strong>{value}</strong>
   <div><b>{label}</b><small>{note}</small></div>
  </Card>
 );
}
function CockpitFrame({ mode, actions, children }: { mode: Mode; actions?: ReactNode; children: ReactNode }) {
 const isSettings = mode === "settings";
 const breadcrumbs = [
  { label: "运营驾驶舱", href: "/workbench" },
  ...(isSettings ? [{ label: "目标管理", href: "/workbench/overview/goals" }] : []),
  { label: names[mode] },
 ];
 const descriptions: Record<Mode, string> = {
  settings: "选择店铺、周期和利润目标，保存后启用。金额均为人民币。",
  goals: "查看当前利润目标、完成进度和历史版本。",
  stores: "比较店铺在同一周期内的收入、利润和数据完整度。",
  alerts: "查看需要关注的经营问题、判断依据和对应建议。",
  advice: "核对经营问题的判断依据，再前往对应页面处理。",
 };
 return (
  <ConsolePage
   layout={isSettings ? undefined : "overview"}
   className={isSettings ? `${styles.cockpit} ${styles.settingsPage}` : styles.cockpit}
   title={names[mode]}
   description={descriptions[mode]}
   breadcrumbs={breadcrumbs}
   actions={actions}
  >
   {isSettings ? children : <div className={styles.body}>{children}</div>}
  </ConsolePage>
 );
}

function cockpitStatus(mode: Mode, state: ReactNode) {
 return mode === "settings" ? state : <CockpitFrame mode={mode}>{state}</CockpitFrame>;
}

export function CockpitPage({ mode }: { mode: Mode }) {
 const context = useWorkbenchContext();
 if (context.isLoading || context.isSwitching) return cockpitStatus(mode, <ConsoleState kind="loading" title="正在确认当前企业" />);
 if (context.error || context.blockingError) return cockpitStatus(mode, <ConsoleState kind="error" title="身份上下文不可用"><Button onClick={() => void context.retry()}>重新确认</Button></ConsoleState>);
 if (!context.user || !context.effectiveOrganization || context.selectionRequired) return cockpitStatus(mode, <ConsoleState kind="unavailable" title="请先选择企业" />);
 const moduleName = mode === "settings" ? "goals" : mode;
 if (!context.operationsCockpitAvailable) return cockpitStatus(mode, <ConsoleState kind="unavailable" title="当前实例尚未开放运营驾驶舱" />);
 if (!context.permissions.includes(`workbench.cockpit.${moduleName}.read`)) return cockpitStatus(mode, <ConsoleState kind="unavailable" title="请申请该经营模块的访问权限" />);
 const scope = { userId: context.user.id, organizationId: context.effectiveOrganization.id };
 const authority = JSON.stringify([scope, mode, context.effectiveMemberId, context.permissions]);
 return <Suspense fallback={<ConsoleState kind="loading" title="正在读取经营范围" />}>
  <CockpitLocation key={authority} authority={authority} mode={mode} scope={scope} />
 </Suspense>;
}
type CockpitProps = { mode: Mode; scope: CockpitScope; authority: string };
function CockpitLocation(props: CockpitProps) {
 const search = useSearchParams()?.toString() ?? "";
 const linked = new URLSearchParams(search);
 const ids = ["stores", "alerts", "advice"].includes(props.mode) ? linked.getAll("storeId") : [];
 if (props.mode !== "stores" && ids.length > 1 || new Set(ids).size !== ids.length || ids.some(id => !cockpitID.safeParse(id).success)) {
  return cockpitStatus(props.mode, <ConsoleState kind="unavailable" title="店铺范围无效，请重新选择店铺" />);
 }
 const path = ids.length === 1 ? "capabilities?storeId=" + ids[0] : "capabilities";
 return <ScopedCockpit key={path} {...props} path={path} linked={linked} />;
}
function ScopedCockpit({ mode, scope, authority, path, linked }: CockpitProps & {path: string; linked: URLSearchParams}) {
 const client = useQueryClient();
 const capabilities = useQuery({
  queryKey: ["operations-cockpit", scope.userId, scope.organizationId, path, authority],
  queryFn: ({ signal }) => cockpitRequest(scope, path, cockpitCapabilities, { signal }),
  retry: false, staleTime: 0, gcTime: 0,
 });
 const commands=useCommands(scope,mode==="stores"?"facts":"goals",capabilities.isFetching||capabilities.error?undefined:capabilities.data);
 if (capabilities.isPending || !capabilities.isFetchedAfterMount) return cockpitStatus(mode, <ConsoleState kind="loading" title="正在读取店铺与当前权限" />);
 if (capabilities.error) return cockpitStatus(mode, <ConsoleState kind="error" title={cockpitErrorText(capabilities.error)}><Button onClick={() => void capabilities.refetch()}>重新读取</Button></ConsoleState>);
 if (!capabilities.data) return null;
 const access = capabilities.data.access;
 if (mode === "stores" && !access.storesRead || mode === "alerts" && !access.alertsRead || mode === "advice" && !access.adviceRead) {
  return cockpitStatus(mode, <ConsoleState kind="unavailable" title="当前经营模块的读取权限已变化，请确认权限" />);
 }
 const renderPage = (body: ReactNode, action?: ReactNode, goals?:GoalData) => <CockpitFrame mode={mode} actions={<><Button variant="outline" onClick={() => void client.invalidateQueries({ queryKey: ["operations-cockpit", scope.userId, scope.organizationId] })}>刷新数据</Button>{action}</>}>
  {goals && <CommandFeedback commands={commands} goals={goals}/>}
  {mode!=="goals" && mode!=="settings" && capabilities.data?.access.goalsRead &&
   (commands.goalPending.command || mode!=="stores" && commands.pending.command) &&
   <p>有经营目标待确认，<Link href="/workbench/overview/goals">前往目标管理核对</Link>。</p>}
  {body}
 </CockpitFrame>;
 return mode === "goals" || mode === "settings"
   ? <Goals mode={mode} scope={scope} capabilities={capabilities.data} commands={commands} renderPage={renderPage} />
   : renderPage(mode === "stores"
    ? <Matrix key={JSON.stringify([linked.toString(),capabilities.data.stores.map(store=>store.id)])} scope={scope} authority={authority} capabilities={capabilities.data} commands={commands} linked={linked} />
    : <Rules key={linked.toString()} mode={mode} authority={authority} scope={scope} capabilities={capabilities.data} linked={linked} />);
}
function useCockpitGoal(scope: CockpitScope, today: string, enabled = true, authority?: string) {
 return useQuery({
  queryKey: ["operations-cockpit", scope.userId, scope.organizationId, "goals", today, authority],
  queryFn: ({ signal }) => cockpitRequest(scope, "goals?" + periodQuery(lastPeriod(today)), cockpitGoals, { signal }),
  enabled,
  retry: false, staleTime: 0, gcTime: 0,
 });
}

function Goals({ mode, scope, capabilities, commands, renderPage:frame }: { mode: "goals" | "settings"; scope: CockpitScope; capabilities: CockpitCapabilities; commands: Commands; renderPage: (body: ReactNode, action?: ReactNode, goals?:GoalData) => ReactNode }) {
 const [before,setBefore]=useState("");
 const goals = useCockpitGoal(scope, capabilities.today);
 const history=useGoalHistory(scope,before,mode==="goals" && !!goals.data?.goal && !!commands.capabilities?.access.goalsRead);
 const renderPage=(body:ReactNode,action?:ReactNode)=>frame(body,action,goals.isFetching||goals.error?undefined:goals.data);
 if (goals.isPending || !goals.isFetchedAfterMount) return renderPage(<ConsoleState kind="loading" title="正在读取经营目标" />);
 if (goals.error) return renderPage(<ConsoleState kind="error" title={cockpitErrorText(goals.error)} />);
 const data = goals.data!;
 if (mode === "settings") return renderPage(<GoalForm key={(data.goal?.revision ?? data.head?.revision ?? "new") + data.goalUnavailable} scope={scope} capabilities={capabilities} data={data} commands={commands} />);
 const goal = data.goal;
 const evaluation = goal ? data.evaluation : null;
 const canEdit = data.head?.canReconfigure || !goal && !data.goalUnavailable && capabilities.access.goalsCreate;
 const goalAction = canEdit ? (
  <Button asChild><Link href="/workbench/overview/goals/settings">
   {goal || data.head ? <Target size={16} aria-hidden="true" /> : <Plus size={16} aria-hidden="true" />}
   {goal || data.head ? "维护经营目标" : "设置经营目标"}
  </Link></Button>
 ) : null;
 const completeProfit = evaluation && ["normal", "attention", "abnormal"].includes(evaluation.state)
  ? moneyText(evaluation.totals.netProfit) : "—";
 const missingValue = data.goalUnavailable ? "无法读取" : "—";
 return renderPage(<>
  <div className={`${styles.alertStats} ${styles.goalMetrics}`}>
   <CockpitMetric label="适用店铺" value={goal?.config.storeIds.length ?? missingValue} note={goal ? "当前目标范围" : "暂无可读目标范围"} tone="info" />
   <CockpitMetric label="已完成期间净利润" value={goal ? completeProfit : missingValue} note={evaluation?.through ? `截至 ${evaluation.through}` : "尚无完整评估期间"} tone="goal" />
   <CockpitMetric label="利润进度" value={goal ? ratioText(evaluation?.completion) : missingValue} note={evaluation ? stateNames[evaluation.state] : "暂无可用进度"} tone="warning" />
  </div>
  <Panel title="当前经营目标" className={styles.goalTablePanel}>
   {goal ? (
    <div className={styles.alertTableScroll} role="region" aria-label="经营目标表" tabIndex={0}>
     <table className={styles.goalTable}>
      <thead><tr>{["目标", "适用店铺", "目标周期", "目标净利润", "评估状态"].map(label => <th key={label} scope="col">{label}</th>)}</tr></thead>
      <tbody><tr>
       <th scope="row">企业利润目标 <small>V{goal.revision}</small></th>
       <td>{goal.config.storeIds.map(id => capabilities.stores.find(store => store.id === id)?.name ?? "授权店铺").join("、")}</td>
       <td>{goal.config.period.startDate} 至 {goal.config.period.endDate}</td>
       <td><strong>{moneyText(goal.config.profit)}</strong></td>
       <td><Badge state={evaluation?.state ?? "pending_data"} /></td>
      </tr></tbody>
     </table>
    </div>
   ) : <div className={styles.emptyVersion}>{data.goalUnavailable ? "当前目标关联店铺不可访问" : "尚未启用经营目标"}</div>}
  </Panel>
  <div className={`${styles.twoColumns} ${styles.goalGrid}`}>
   <Panel title="评判规则">
    <div className={styles.ruleCaption}>
     {goal ? "当前保存的规则" : data.goalUnavailable ? "当前规则不可读取，以下为默认标准" : "默认评判标准"}
     <span>完成度 = 实际利润 ÷ 期间应达利润</span>
    </div>
    <div className={styles.ruleLine}><span><DesignDot asset="goal-normal" size={7} />正常</span><strong>≥ {goal ? goal.config.normalBps / 100 : 90}%</strong></div>
    <div className={styles.ruleLine}><span><DesignDot asset="goal-attention" size={7} />需关注</span><strong>≥ {goal ? goal.config.attentionBps / 100 : 70}%</strong></div>
    <div className={styles.ruleLine}><span><DesignDot asset="goal-abnormal" size={7} />异常</span><strong>低于 {goal ? goal.config.attentionBps / 100 : 70}%</strong></div>
    <p className={styles.ruleNotice}>最低利润率 {goal?.config.minimumMarginBps != null ? `${goal.config.minimumMarginBps / 100}%` : "未启用"}。净收入不大于 0 时不评价利润率。</p>
   </Panel>
   <Panel title="如何核查">
    <div className={styles.policyLine}><span aria-hidden="true">✓</span><div><strong>查看评估结果</strong><small>利润进度按已过去的完整自然日计算。</small></div></div>
    <div className={styles.policyLine}><span aria-hidden="true">↗</span><div><strong>核对收入和成本</strong><small>打开店铺矩阵查看计算依据和缺失日期。</small></div></div>
    <div className={styles.policyLine}><span aria-hidden="true">＋</span><div><strong>补齐经营记录</strong><small>有权限的成员可以录入或修正经营数据。</small></div></div>
    <Link className={styles.secondaryLink} href="/workbench/overview/stores">查看收入与成本明细 →</Link>
   </Panel>
   <Panel title="版本记录">
    {history.isPending && goal ? <p>正在读取版本…</p> : history.error ? <p role="alert">{cockpitErrorText(history.error)}</p> : history.data?.length ? history.data.map(version => (
     <div className={styles.version} data-current={version.revision === goal?.revision} key={version.revision}>
      <div><strong>V{version.revision} · {moneyText(version.config.profit)}</strong><p>{version.config.period.startDate} 至 {version.config.period.endDate} · {version.updatedAt}</p></div>
      {version.revision === goal?.revision ? <span className={styles.badge}>当前生效</span> : data.head?.canReconfigure ? (
       <Button variant="outline" disabled={commands.busy || !!commands.goalsPending.command || commands.goalsPending.error} onClick={() => void commands.save("goals/restore", { id: version.id, expectedRevision: data.head!.revision, sourceRevision: version.revision })}>恢复为新版本</Button>
      ) : null}
     </div>
    )) : <div className={styles.emptyVersion}>{data.goalUnavailable ? "版本记录不可读取，原目标仍保留。" : "尚无版本记录。设置并保存目标后，可在这里查看修订。"}</div>}
    {(before || history.data?.length === 20) && <div className={styles.inline}>
     <Button variant="outline" disabled={!before} onClick={() => setBefore("")}>最新版本</Button>
     <Button variant="outline" disabled={history.data?.length !== 20} onClick={() => setBefore(history.data!.at(-1)!.revision)}>更早版本</Button>
    </div>}
   </Panel>
   <Panel title="评估依据" className={styles.goalEvidence}>
    {data.basis.length ? data.basis.map(basis => (
     <details key={basis.storeId}>
      <summary>
       <strong>{capabilities.stores.find(store => store.id === basis.storeId)?.name ?? "授权店铺"}</strong>
       <Badge state={basis.complete ? "recorded_complete" : "data_incomplete"} />
       <small>{basis.period.startDate} 至 {basis.period.endDate}</small>
      </summary>
      <p>已录入部分净利润 {moneyText(basis.totals.netProfit)}。计入 {basis.recordCount} 条记录，缺少 {basis.gapCount} 个区间，未计入跨期记录 {basis.excludedCount} 条。</p>
      <p>计入的记录（最多 20 条）{basis.records.map(record => `${record.period.startDate} 至 ${record.period.endDate} · V${record.revision}`).join("、") || "无"}</p>
      <p>缺少的日期（最多 20 个）{basis.gaps.map(gap => `${gap.startDate} 至 ${gap.endDate}`).join("、") || "无"}</p>
      <p>跨期的记录（最多 20 条）{basis.excluded.map(record => `${record.period.startDate} 至 ${record.period.endDate} · V${record.revision}`).join("、") || "无"}</p>
      <Link className={styles.secondaryLink} href={`/workbench/overview/stores?storeId=${basis.storeId}&${periodQuery(basis.period)}`}>查看该店铺的经营明细 →</Link>
     </details>
    )) : <div className={styles.emptyVersion}>当前暂无可查看的评估依据。</div>}
   </Panel>
  </div>
  <p className={styles.note}>数据读取时间 {data.capturedAt}</p>
 </>, goalAction);
}
function GoalForm({ capabilities, data, commands }: { scope: CockpitScope; capabilities: CockpitCapabilities; data: z.infer<typeof cockpitGoals>; commands: Commands }) {
 const current = data.goal?.config, id = useRef(crypto.randomUUID()), [storeIds, setStoreIds] = useState(current?.storeIds ?? []), [frequency, setFrequency] = useState<CockpitGoalConfig["frequency"]>(current?.frequency ?? "month"), [day, setDay] = useState(current?.period.startDate ?? capabilities.today), [profit, setProfit] = useState(current ? centsInput(current.profit) : ""), [margin, setMargin] = useState(current?.minimumMarginBps != null ? String(current.minimumMarginBps / 100) : ""), [normal, setNormal] = useState(String((current?.normalBps ?? 9000) / 100)), [attention, setAttention] = useState(String((current?.attentionBps ?? 7000) / 100)), [error, setError] = useState("");
 const period = day ? naturalPeriod(day, frequency) : null, canSave = !!data.head?.canReconfigure || !data.goal && !data.goalUnavailable && capabilities.access.goalsCreate;
 async function submit(event: FormEvent) {
  event.preventDefault(); const amount = moneyCents(profit), normalBps = moneyCents(normal), attentionBps = moneyCents(attention), minimumMarginBps = margin === "" ? null : moneyCents(margin);
  if (!period || !storeIds.length || storeIds.length > 50 || amount == null || amount <= 0 || normalBps == null || attentionBps == null || attentionBps <= 0 || attentionBps >= normalBps || normalBps > 10000 || margin !== "" && (minimumMarginBps == null || minimumMarginBps > 10000)) { setError("请选择 1–50 家店铺，填写正利润目标及有效百分比；关注阈值须低于正常阈值。"); return; }
  setError(""); await commands.save("goals", { id: data.goal?.id ?? data.head?.goalId ?? id.current, expectedRevision: data.goal?.revision ?? data.head?.revision ?? "0", goal: { storeIds, frequency, period, profit: amount, minimumMarginBps, normalBps, attentionBps } });
 }
 return <>
  {commands.canMaintain(data.head) && <Panel title="原操作的结果仍待确认">
   <p>当前权限无法重试原操作。可以保留原操作记录，并用当前可访问的店铺重新设置目标。</p>
   <Button disabled={commands.busy} onClick={() => commands.beginMaintenance(data.head!)}>保留原操作并维护当前版本</Button>
  </Panel>}
  <form className={styles.settingsForm} onSubmit={event => void submit(event)}>
   <div className={styles.settings}>
    <Panel title="目标配置">
     <fieldset>
      <legend>适用店铺</legend>
      <p>目标按所选店铺的利润合计评估。</p>
      {capabilities.stores.length ? <div className={styles.storeChoices}>
       {capabilities.stores.map(store => <label key={store.id}>
        <input type="checkbox" checked={storeIds.includes(store.id)} onChange={event => setStoreIds(event.target.checked ? [...storeIds, store.id] : storeIds.filter(id => id !== store.id))} />
        <span>{store.name}<small>{store.platform.toUpperCase()} · {store.region}</small></span>
       </label>)}
      </div> : <p>没有可选店铺。请先在店铺中心创建或申请访问。</p>}
     </fieldset>
     <fieldset>
      <legend>目标周期</legend>
      <div className={styles.goalPeriod}>
       <div className={styles.segments}>
        {(["day", "week", "month"] as const).map((value, index) => (
         <button key={value} type="button" aria-pressed={value === frequency} onClick={() => setFrequency(value)}>{["每日", "每周", "每月"][index]}</button>
        ))}
       </div>
       <label>周期内日期<Input type="date" value={day} onChange={event => setDay(event.target.value)} required /></label>
      </div>
      <p>每周从周一开始，每月按自然月计算。</p>
     </fieldset>
     <fieldset>
      <legend>利润目标</legend>
      <label>目标净利润（人民币元）<Input inputMode="decimal" value={profit} onChange={event => setProfit(event.target.value)} placeholder="输入目标金额" required /></label>
     </fieldset>
     <fieldset>
      <legend>评判标准</legend>
      <div className={styles.goalThresholds}>
       <label>正常阈值（%）<Input value={normal} onChange={event => setNormal(event.target.value)} inputMode="decimal" required /></label>
       <label>关注阈值（%）<Input value={attention} onChange={event => setAttention(event.target.value)} inputMode="decimal" required /></label>
       <label>最低净利润率（%）<Input inputMode="decimal" value={margin} onChange={event => setMargin(event.target.value)} placeholder="选填" /></label>
      </div>
     </fieldset>
    </Panel>
    <Panel title="目标预览" className={styles.goalPreview}>
     <dl>
      <dt>适用店铺</dt><dd>{storeIds.map(id => capabilities.stores.find(store => store.id === id)?.name).join("、") || "尚未选择"}</dd>
      <dt>目标期间</dt><dd>{period ? `${period.startDate} 至 ${period.endDate}` : "请选择日期"}</dd>
      <dt>目标净利润</dt><dd>{moneyCents(profit) != null ? moneyText(moneyCents(profit)!) : "待填写"}</dd>
      <dt>最低净利润率</dt><dd>{margin ? `${margin}%` : "未启用"}</dd>
     </dl>
     <div className={styles.previewNotice}><strong>保存后启用</strong><p>新设置会成为当前目标，历史版本仍可查看。</p></div>
     {data.goalUnavailable && <p>旧目标关联的店铺已无法访问。请完整选择新的店铺范围并填写目标。</p>}
    </Panel>
   </div>
   {error && <p role="alert" className={styles.formError}>{error}</p>}
   <footer className={styles.footer}>
    <p>{canSave ? "保存后，配置将作为当前经营目标。" : "现有目标仅可由创建人或有目标管理权限的成员维护。"}</p>
    <Button asChild variant="outline"><Link href="/workbench/overview/goals"><ArrowLeft size={15} aria-hidden="true" />取消</Link></Button>
    <Button type="submit" disabled={!canSave || commands.busy || !!commands.goalsPending.command || commands.goalsPending.error || !commands.goalsPending.ready}>保存并启用</Button>
   </footer>
  </form>
 </>;
}

function PeriodToolbar({ period, setPeriod, today, searchControl, children }: { period: Period; setPeriod: (value: Period) => void; today: string; searchControl: ReactNode; children?: ReactNode }) {
 const [custom, setCustom] = useState(false);
 const presets = [lastPeriod(today), { startDate: addDays(today, -30), endDate: addDays(today, -1) }, { startDate: today.slice(0,7)+"-01", endDate: addDays(today,-1) }];
 const active = custom ? -1 : presets.findIndex(p => p.startDate === period.startDate && p.endDate === period.endDate);
 const labels = ["近7个完整日", "近30个完整日", "本月至昨日"];
 function choosePreset(index: number) {
  if (index < 0) {
   setCustom(true);
   return;
  }
  setCustom(false);
  setPeriod(presets[index]);
 }
 return <Card className={styles.ruleToolbar} role="group" aria-label="筛选经营范围">
  <div className={styles.ruleFilters}>
   {searchControl}
   <label>统计周期<select value={active} onChange={event => choosePreset(Number(event.target.value))}>
    {labels.map((label, index) => <option key={label} value={index} disabled={presets[index].startDate > presets[index].endDate}>{label}</option>)}
    <option value={-1}>自定义</option>
   </select></label>
   {children}
  </div>
  {(custom || active < 0) && <div className={styles.inline}><label>开始日期<Input type="date" max={period.endDate} value={period.startDate} onChange={e => setPeriod({ ...period, startDate: e.target.value })} /></label><label>结束日期<Input type="date" min={period.startDate} max={addDays(today,-1)} value={period.endDate} onChange={e => setPeriod({ ...period, endDate: e.target.value })} /></label></div>}
 </Card>;
}
function Matrix({ scope, capabilities, commands, linked, authority }: { authority: string; scope: CockpitScope; capabilities: CockpitCapabilities; commands: Commands; linked: URLSearchParams }) {
 const [period, setPeriod] = useState(()=>linkedPeriod(capabilities.today, linked)), [page, setPage] = useState(1), [search, setSearch] = useState(""), [state, setState] = useState(""), [platform,setPlatform]=useState(""),[region,setRegion]=useState(""), [selected, setSelected] = useState<string[]>([]), [compare, setCompare] = useState(false);
 const [linkedStores,setLinkedStores]=useState(()=>linked.getAll("storeId"));
 const [storeId,setStoreId]=useState(()=>linkedStores.length===1?linkedStores[0]:"");
 const query = new URLSearchParams({ ...period, page: String(page), search, state, platform, region, sort: "profit" });
 (compare ? selected : linkedStores).forEach(id => query.append("storeId", id));
 const matrix = useQuery({ queryKey: ["operations-cockpit", scope.userId, scope.organizationId, "matrix", query.toString(), authority], staleTime: 0, gcTime: 0, queryFn: ({ signal }) => cockpitRequest(scope, "stores?" + query, cockpitMatrix, { signal }), retry: false });
 function changePeriod(p: Period) { setPeriod(p); setPage(1); setCompare(false); setSelected([]); }
 const singleStore = linkedStores.length === 1;
 function restartList() { setPage(1); setCompare(false); if (!singleStore) setLinkedStores([]); setStoreId(""); }
 function filter(action:()=>void) { action(); restartList(); setSelected([]); }
 function removeSelection(id:string) { setCompare(false); setSelected(current => current.filter(value => value !== id)); }
 const data = matrix.isSuccess && !matrix.isFetching ? matrix.data : undefined;
 const states = data?.states;
 const completeStores = states ? states.loss + states.break_even + states.recorded_complete : 0;
 const detailTrigger = useRef<HTMLButtonElement | null>(null);

 return <>
  {singleStore && <p>当前只显示 {capabilities.stores[0]?.name} · <Link href={"/workbench/overview/stores?" + periodQuery(period)}>查看全部店铺</Link></p>}
  {!storeId && <CommandFeedback commands={commands} />}
  {states && <div className={styles.alertStats} aria-label="店铺经营统计">
   <CockpitMetric label="当前授权店铺" value={Object.values(states).reduce((sum, value) => sum + value, 0)} note="所选平台与站点" tone="info" />
   <CockpitMetric label="录入完整" value={completeStores} note="完整覆盖所选期间" tone="data" />
   <CockpitMetric label="数据不完整" value={states.data_incomplete} note="补齐期间后再评判" tone="warning" />
   <CockpitMetric label="本期亏损" value={states.loss} note="完整数据下净利润为负" tone="danger" />
  </div>}
  <section className={styles.matrixWorkspace} aria-label="店铺经营表现">
   <PeriodToolbar today={capabilities.today} period={period} setPeriod={changePeriod} searchControl={
    <label className={styles.search}>搜索店铺<Input value={search} onChange={e => {setSearch(e.target.value); restartList();}} maxLength={100} placeholder="搜索店铺名称" /></label>
   }>
    <label>平台<select value={platform} onChange={e => filter(() => setPlatform(e.target.value))}>
     <option value="">全部平台</option>
     {[...new Set(capabilities.stores.map(store => store.platform))].sort().map(value => <option value={value} key={value}>{value.toUpperCase()}</option>)}
    </select></label>
    <label>站点<select value={region} onChange={e => filter(() => setRegion(e.target.value))}>
     <option value="">全部站点</option>
     {[...new Set(capabilities.stores.map(store => store.region))].sort().map(value => <option value={value} key={value}>{value}</option>)}
    </select></label>
    <label>经营数据状态<select value={state} onChange={e => filter(() => setState(e.target.value))}>
     {["", "loss", "break_even", "recorded_complete", "data_incomplete"].map(value => <option key={value} value={value}>{stateNames[value] ?? "全部状态"}</option>)}
    </select></label>
    <Button variant="outline" onClick={() => filter(() => { setPlatform(""); setRegion(""); setState(""); setSearch(""); })}>重置</Button>
   </PeriodToolbar>
   {matrix.isPending || matrix.isFetching ? <ConsoleState kind="loading" title="正在读取同周期经营数据" /> : matrix.error ? <ConsoleState kind="error" title={cockpitErrorText(matrix.error)} /> : data ? <>
    <header className={styles.listHeader}>
     <div><h2>{compare ? "已选店铺同周期比较" : "店铺经营表现"}</h2><p>{period.startDate} 至 {period.endDate}</p></div>
     <div className={styles.matrixTotal}>
      <span>{data.summaryComplete ? "所选店铺合计净利润" : "完整录入店铺的合计净利润"}</span>
      <strong>{completeStores > 0 ? moneyText(data.summary.netProfit) : "暂无可汇总数据"}</strong>
     </div>
    </header>
    <div className={`${styles.tableScroll} ${styles.matrixTable}`} role="region" aria-label="店铺经营数据表" tabIndex={0}>
     <table>
      <thead><tr>{["选择", "店铺 / 平台 · 站点", "净收入", "净利润", "利润率", "较前一等长期间", "经营数据状态", "操作"].map(label => <th key={label} scope="col">{label}</th>)}</tr></thead>
      <tbody>{data.rows.map(row => (
       <tr key={row.store.id} data-selected={selected.includes(row.store.id)}>
        <td><input type="checkbox" aria-label={`选择${row.store.name}`} checked={selected.includes(row.store.id)} disabled={!selected.includes(row.store.id) && selected.length >= 5} onChange={e => {
         setCompare(false);
         setSelected(e.target.checked ? [...selected, row.store.id] : selected.filter(id => id !== row.store.id));
        }} /></td>
        <th scope="row">
         {row.store.name}
         <small>{row.store.platform.toUpperCase()} · {row.store.region} · {row.store.status === "active" ? "已启用" : "已停用"}</small>
        </th>
        <td data-number>{row.complete ? moneyText(row.totals.netRevenue) : "已录入部分 " + moneyText(row.totals.netRevenue)}</td>
        <td data-number>{row.complete ? moneyText(row.totals.netProfit) : "待完整数据"}</td>
        <td data-number>{row.complete ? ratioText(row.totals.margin) : "—"}</td>
        <td data-number>{ratioText(row.growth)}</td>
        <td><Badge state={row.state} /></td>
        <td><Button size="sm" variant="outline" aria-haspopup="dialog" onClick={event => {
          detailTrigger.current = event.currentTarget;
          setStoreId(row.store.id);
         }}>查看分析</Button></td>
       </tr>
      ))}</tbody>
     </table>
    </div>
    {!data.rows.length && <p className={styles.emptyList}>所选范围暂无店铺。</p>}
    <div className={styles.pagination}><span>共 {data.total} 家 · 第 {page} 页</span><Button variant="outline" disabled={page === 1} onClick={() => setPage(page - 1)}>上一页</Button><Button variant="outline" disabled={page * 50 >= data.total} onClick={() => setPage(page + 1)}>下一页</Button></div>
    <div className={styles.selection}>
     <span>已选 {selected.length} 家店铺，支持 2–5 家对比。</span>
     {selected.map(id => {
      const name = capabilities.stores.find(store => store.id === id)?.name;
      return <Button key={id} size="sm" variant="outline" onClick={() => removeSelection(id)} aria-label={`移除${name ?? "所选店铺"}`}>{name ?? "所选店铺"} ×</Button>;
     })}
     <Button variant="outline" onClick={() => { setSelected([]); setCompare(false); }}>取消选择</Button>
     <Button disabled={selected.length < 2 || selected.length > 5} onClick={() => { setCompare(true); setSearch(""); setState(""); setPage(1); }}>开始对比</Button>
    </div>
    <p className={styles.note}>统计覆盖当前店铺、平台与站点范围。名称和数据状态筛选只影响列表。单店状态依据已录入的经营数据。</p>
    <p className={styles.note}>数据读取时间：{data.capturedAt}。前一等长期间完整且利润为正时才提供变化比例。</p>
   </> : null}
  </section>
  {storeId && <StoreDetail
   key={storeId + period.startDate + period.endDate}
   scope={scope}
   storeId={storeId}
   authority={authority}
   storeHint={capabilities.stores.find(store => store.id === storeId)}
   period={period}
   today={capabilities.today}
   canReadGoal={capabilities.access.goalsRead}
   canWrite={capabilities.access.factsWrite}
   commands={commands}
   returnFocusRef={detailTrigger}
   close={() => { detailTrigger.current = null; setStoreId(""); }}
  />}
 </>;
}
function StoreDetail({ scope, authority, storeId, storeHint, period, today, canReadGoal, canWrite, commands, returnFocusRef, close }: {
 scope: CockpitScope;
 storeId: string;
 authority: string;
 storeHint?: CockpitCapabilities["stores"][number];
 period: Period;
 today: string;
 canReadGoal: boolean;
 canWrite: boolean;
 commands: Commands;
 returnFocusRef: RefObject<HTMLButtonElement | null>;
 close: () => void;
}) {
 const [recordPage, setRecordPage] = useState(1), [edit, setEdit] = useState<CockpitRecord | null>(null), [form, setForm] = useState(false), [formReceipt, setFormReceipt] = useState(commands.lastSaved), [historyID, setHistoryID] = useState(""), [before, setBefore] = useState("");
 const detail = useQuery({ queryKey: ["operations-cockpit", scope.userId, scope.organizationId, "store", storeId, period, authority], staleTime: 0, gcTime: 0, queryFn: ({ signal }) => cockpitRequest(scope, `stores/${storeId}?${periodQuery(period)}`, cockpitDetail, { signal }), retry: false });
 const records = useQuery({ queryKey: ["operations-cockpit", scope.userId, scope.organizationId, "facts", storeId, recordPage, authority], staleTime: 0, gcTime: 0, queryFn: ({ signal }) => cockpitRequest(scope, `facts?storeId=${storeId}&page=${recordPage}`, z.array(cockpitRecord).max(50), { signal }), retry: false });
 const history = useQuery({ queryKey: ["operations-cockpit", scope.userId, scope.organizationId, "fact-history", historyID, before, authority], staleTime: 0, gcTime: 0, queryFn: ({ signal }) => cockpitRequest(scope, `facts/${historyID}/history${before ? "?beforeRevision=" + before : ""}`, z.array(cockpitRecord).max(20), { signal }), retry: false, enabled: !!historyID });
 const goals = useCockpitGoal(scope, today, canReadGoal, authority);
 const store = detail.isError ? undefined : detail.data?.store ?? storeHint;
 const aggregate = detail.data?.aggregate;
 const totals = aggregate?.totals;
 const amount = (value: number) => aggregate?.records.length ? moneyText(value) : "—";
 const growth = detail.data?.growth;
 const goal = goals.data?.goal;
 const relatedGoal = goal?.config.storeIds.includes(storeId) ? goal : null;
 const evaluation = goals.data?.evaluation;
 const formOpen = form && formReceipt === commands.lastSaved;

 return (
  <ResourceDialog
   title={store ? `${store.name} · 经营分析` : "店铺经营分析"}
   subtitle={<p className={styles.storeAnalysisSubtitle}>{store ? `${store.platform.toUpperCase()} · ${store.region} · ` : ""}{period.startDate} 至 {period.endDate}</p>}
   closeLabel="关闭经营分析"
   className={styles.storeAnalysisDialog}
   onClose={close}
   locked={commands.busy}
   dismissOnBackdrop={!formOpen}
   returnFocusRef={returnFocusRef}
  >
   {detail.isPending ? <p role="status">正在读取经营数据…</p> : detail.error ? <p role="alert">{cockpitErrorText(detail.error)}</p> : aggregate && totals && <>
    <dl className={styles.storeAnalysisMetrics}>
     <div><dt>{aggregate.complete ? "净收入" : "已录入净收入"}</dt><dd>{amount(totals.netRevenue)}</dd></div>
     <div><dt>{aggregate.complete ? "净利润" : "已录入净利润"}</dt><dd>{amount(totals.netProfit)}</dd></div>
     <div><dt>净利率</dt><dd>{aggregate.complete ? ratioText(totals.margin) : "—"}</dd></div>
     <div><dt>净利润环比</dt><dd>{ratioText(growth)}</dd></div>
    </dl>
    <div className={styles.storeAnalysisPanels}>
     {canReadGoal && <section className={styles.storeAnalysisPanel}>
      <h3>经营目标进度</h3>
      {goals.isPending ? <p role="status">正在读取经营目标…</p> : goals.error || goals.data?.goalUnavailable ? <p>当前经营目标不可读取。</p> : relatedGoal ? (
       <div className={styles.storeAnalysisGoal}>
        <div><strong>目标净利润 {moneyText(relatedGoal.config.profit)}</strong><small>{relatedGoal.config.period.startDate} 至 {relatedGoal.config.period.endDate} · {relatedGoal.config.storeIds.length} 家店铺合计</small></div>
        <div><strong>{ratioText(evaluation?.completion)}</strong><small>{evaluation?.through ? `截至 ${evaluation.through}` : "待完整数据"}</small></div>
       </div>
      ) : <p>暂无适用于这家店铺的经营目标。</p>}
      <Button asChild variant="outline" size="sm"><Link href="/workbench/overview/goals" prefetch={false}>前往目标管理</Link></Button>
     </section>}
     <section className={styles.storeAnalysisPanel}>
      <h3>经营趋势</h3>
      <div className={styles.storeAnalysisTrend}>
       {growth ? <p>净利润较前一等长期间 <strong>{ratioText(growth)}</strong></p> : <p>暂无可比较的净利润环比</p>}
      </div>
      <p className={styles.storeAnalysisNote}>所选期间和前一等长期间均完整，且前期净利润为正时，可比较环比。</p>
     </section>
    </div>
    <dl className={styles.storeAnalysisMetrics} aria-label="已录入费用">
     <div><dt>退款</dt><dd>{amount(totals.refunds)}</dd></div>
     <div><dt>售出商品采购成本</dt><dd>{amount(totals.procurement)}</dd></div>
     <div><dt>物流费用</dt><dd>{amount(totals.logistics)}</dd></div>
     <div><dt>平台费用</dt><dd>{amount(totals.platform)}</dd></div>
    </dl>
    <details className={styles.storeAnalysisCoverage} open={!aggregate.complete || aggregate.excluded.length > 0}>
     <summary><span>数据核算与覆盖</span><Badge state={aggregate.complete ? totals.netProfit < 0 ? "loss" : "recorded_complete" : "data_incomplete"} /></summary>
     <p>净利润 = 退款前收入 − 退款 − 本期售出采购成本 − 物流 − 平台费用 − 广告 − 其他成本。</p>
     {aggregate.gaps.length > 0 && <p>未覆盖区间 {aggregate.gaps.map(p => `${p.startDate} 至 ${p.endDate}`).join("、")}</p>}
     {aggregate.excluded.length > 0 && <p>跨所选期间未计入 {aggregate.excluded.map(r => `${r.period.startDate} 至 ${r.period.endDate}（V${r.revision}）`).join("、")}</p>}
    </details>
   </>}
   {!detail.isError && <section className={styles.storeAnalysisRecords} aria-label="当前已保存记录">
    <header className={styles.storeAnalysisRecordHeader}>
     <div><h3>当前已保存记录</h3><p>按录入区间显示，包含所选期间之外的记录。修正会保留旧版本。</p></div>
     {canWrite && <Button size="sm" disabled={commands.busy || !!commands.pending.command} onClick={() => { setEdit(null); setFormReceipt(commands.lastSaved); setForm(true); }}>录入经营数据</Button>}
    </header>
    <CommandFeedback commands={commands} storeId={storeId}/>
  {formOpen && <FactForm key={edit?.id + ":" + edit?.revision + ":" + commands.lastSaved?.commandId} record={edit} storeId={storeId} period={period} today={today} commands={commands} close={() => setForm(false)} />}
  {records.isPending ? <p>正在读取记录…</p> : records.error ? <p role="alert">{cockpitErrorText(records.error)}</p> : !records.data?.length ? <p>暂无已保存记录。</p> : records.data.map(record => <div className={styles.version} key={record.id}><div><strong>{record.period.startDate} 至 {record.period.endDate} · V{record.revision}</strong><p>收入 {moneyText(record.amounts.revenue)}，退款 {moneyText(record.amounts.refunds)}；录入人 {record.updatedBy}</p><small>{record.updatedAt}</small></div><div className={styles.inline}>{canWrite && <Button variant="outline" disabled={commands.busy || !!commands.pending.command} onClick={() => { setEdit(record); setFormReceipt(commands.lastSaved); setForm(true); }}>修正</Button>}<Button variant="outline" onClick={() => { setHistoryID(record.id); setBefore(""); }}>历史</Button></div></div>)}{(recordPage > 1 || (records.data?.length ?? 0) >= 50) && <div className={styles.pagination}><span>记录第{recordPage}页</span><Button variant="outline" disabled={recordPage === 1} onClick={() => setRecordPage(recordPage - 1)}>上一页</Button><Button variant="outline" disabled={!records.data || records.data.length < 50} onClick={() => setRecordPage(recordPage + 1)}>下一页</Button></div>}
  {historyID && <div className={styles.history}><h3>历史版本</h3><Button variant="outline" onClick={() => setHistoryID("")}>收起</Button>{history.isPending ? <p>正在读取历史…</p> : history.error ? <p role="alert">{cockpitErrorText(history.error)}</p> : history.data?.map(v => <div key={v.revision}><strong>V{v.revision} · {v.period.startDate} 至 {v.period.endDate}</strong><p>{fields.map((key, i) => `${labels[i]} ${moneyText(v.amounts[key])}`).join("；")}</p><p>{v.note || "无备注"} · {v.updatedBy} · {v.updatedAt}</p></div>)}{history.data?.length === 20 && <Button variant="outline" onClick={() => setBefore(history.data!.at(-1)!.revision)}>更早版本</Button>}</div>}
   </section>}
   {detail.isSuccess && <footer className={styles.storeAnalysisFooter}>数据读取时间 {detail.data.capturedAt}</footer>}
  </ResourceDialog>
 );
}
function FactForm({ record, storeId, period, today, commands, close }: { record: CockpitRecord | null; storeId: string; period: Period; today: string; commands: Commands; close: () => void }) {
 const id = useRef(crypto.randomUUID()), [start, setStart] = useState(record?.period.startDate ?? period.startDate), [end, setEnd] = useState(record?.period.endDate ?? (period.endDate < today ? period.endDate : addDays(today, -1))), [values, setValues] = useState(() => fields.map(key => record ? centsInput(record.amounts[key]) : "")), [note, setNote] = useState(record?.note ?? ""), [error, setError] = useState("");
 const firstDate = useRef<HTMLInputElement>(null);
 useEffect(() => { firstDate.current?.focus(); }, []);
 async function submit(event: FormEvent) {
  event.preventDefault(); const parsed = values.map(moneyCents);
  const days = (new Date(end + "T00:00:00Z").getTime() - new Date(start + "T00:00:00Z").getTime()) / 86400000 + 1;
  if (parsed.some(v => v === null) || !start || !end || end >= today || days < 1 || days > 366 || !Number.isFinite(days) || [...note].length > 1000) { setError("请填写已完成且不超过366天的区间及全部收入、成本。没有发生的项目请明确填写0，金额最多两位小数。"); return; }
  setError(""); const amounts = Object.fromEntries(fields.map((field, index) => [field, parsed[index]]));
  if (await commands.save("facts", { id: record?.id ?? id.current, storeId, expectedRevision: record?.revision ?? "0", fact: { period: { startDate: start, endDate: end }, amounts, note } })) close();
 }
 return <form className={styles.factForm} onSubmit={e => void submit(e)}><h3>{record ? `修正记录 · 当前V${record.revision}` : "录入经营数据"}</h3><p>人民币元，人工录入。采购成本填写本期已经销售商品的成本。</p><div className={styles.inline}><label>开始日期<Input ref={firstDate} type="date" required value={start} onChange={e => setStart(e.target.value)} max={addDays(today, -1)} /></label><label>结束日期<Input type="date" required value={end} onChange={e => setEnd(e.target.value)} max={addDays(today, -1)} /></label></div><div className={styles.amountGrid}>{fields.map((key, i) => <label key={key}>{labels[i]}<Input inputMode="decimal" required value={values[i]} placeholder="未发生请填0" onChange={e => setValues(values.map((v, j) => i === j ? e.target.value : v))} /></label>)}</div><label>备注<textarea value={note} maxLength={2000} onChange={e => setNote(e.target.value)} /></label>{error && <p role="alert">{error}</p>}<div className={styles.inline}><Button type="button" variant="outline" onClick={close}>取消</Button><Button type="submit" disabled={commands.busy || !!commands.pending.command || !commands.pending.ready || commands.pending.error}>{record ? "保存为新版本" : "保存经营数据"}</Button></div></form>;
}

function RuleDetail({ rule, name }: { rule: CockpitRule; name?: string }) {
 return <><div className={styles.inline}><Badge state={ruleState(rule.level)} /><span>{name ?? "企业目标"} · 人工经营规则</span></div><h2>{rule.title}</h2><p>{rule.reason}</p><div className={styles.stats}><div>依据区间<strong>{rule.period.startDate} 至 {rule.period.endDate}</strong></div><div>完整净利润<strong>{rule.profit != null ? moneyText(rule.profit) : "待完整数据"}</strong></div></div>{rule.goalBasis && <p>目标 V{rule.goalRevision}：{moneyText(rule.goalBasis.target)}；正常阈值 {rule.goalBasis.normalBps / 100}%，关注阈值 {rule.goalBasis.attentionBps / 100}%，截至 {rule.goalBasis.evaluation.through} 的利润进度 {ratioText(rule.goalBasis.evaluation.completion)}，净利润率 {ratioText(rule.goalBasis.evaluation.totals.margin)}。</p>}{!rule.goalBasis && <p>当前保存记录 {rule.recordCount ?? 0} 条；缺口 {rule.gapCount ?? 0} 个，跨界排除 {rule.excludedCount ?? 0} 条。</p>}<div className={styles.previewNotice}><h3>建议处理</h3><p>{rule.advice}</p><Link className={styles.primaryLink} href={rule.actionPath}>{rule.actionLabel} →</Link></div><p className={styles.note}>依据读取时间：{rule.capturedAt}。规则不保存处理状态；核查后刷新当前事实。</p></>;
}
type OrderCoverage = z.infer<typeof cockpitRules>["observations"];
const orderCoverageTime = new Intl.DateTimeFormat("zh-CN", {
 timeZone: "Asia/Shanghai", dateStyle: "medium", timeStyle: "short", hourCycle: "h23",
});

function OrderExceptionSummary({ coverage, stores, storeId }: {
 coverage: OrderCoverage;
 stores: CockpitCapabilities["stores"];
 storeId: string;
}) {
 const { state, sources, latest, exceptional } = coverage;
 const hasData = sources.length > 0 && (state === "available" || state === "incomplete" || state === "latest_incomplete");
 const status = {
  available: "已同步范围完整",
  incomplete: hasData ? "统计范围不完整" : "当前范围暂无已同步订单",
  latest_incomplete: hasData ? "最近同步未完成，显示已保存范围" : "最近同步未完成，暂无已保存订单数据",
  unavailable: "暂时无法读取订单数据",
  permission_required: "需要订单与店铺访问权限",
  no_active_store: "当前范围没有已启用的 SHEIN 店铺",
 }[state];
 const formatTime = (value: string) => orderCoverageTime.format(new Date(value));
 const range = (source: OrderCoverage["sources"][number]) =>
  source.start && source.end ? `${formatTime(source.start)} 至 ${formatTime(source.end)}` : "平台未提供";
 const ranges = new Set(sources.map(range));
 const lastSync = Math.max(...sources.flatMap(source => source.observedAt ? [Date.parse(source.observedAt)] : []));
 const coveredStores = new Set(sources.map(source => source.storeId)).size;
 const storeNames = new Map(stores.map(store => [store.id, store.name]));
 const incompleteStores = state === "latest_incomplete" ? new Set(
  latest.filter(sync => ["failed", "suspended", "partial"].includes(sync.status))
   .map(sync => storeNames.get(sync.storeId) ?? "授权店铺"),
 ) : new Set<string>();
 const params = new URLSearchParams({ status: "exceptional" });
 if (storeId) params.set("storeId", storeId);

 return (
  <section className={styles.orderException} aria-labelledby="order-exception-heading">
   <div className={styles.orderExceptionSummary}>
    <div>
     <h2 id="order-exception-heading">订单履约异常</h2>
     <p className={styles.orderExceptionScope}>{hasData ? `仅统计已同步的 SHEIN 订单 · 覆盖 ${coveredStores} 家店铺` : "当前统计来源为 SHEIN"} · {status}</p>
    </div>
    <div className={styles.orderExceptionAction}>
     <strong>{hasData ? `${exceptional.toLocaleString("zh-CN")} 笔` : "暂无数据"}</strong>
     {hasData && <Button asChild size="sm" variant="outline"><Link href={coverage.actionPath + "/records?" + params} prefetch={false}>查看异常订单</Link></Button>}
    </div>
   </div>
   {hasData && <>
    <p className={styles.orderExceptionScope}>
     订单统计区间 {ranges.size === 1 ? range(sources[0]) : "按店铺查看"} · 已保存数据最近同步 {Number.isFinite(lastSync) ? <time dateTime={new Date(lastSync).toISOString()}>{orderCoverageTime.format(lastSync)}（UTC+8）</time> : "平台未提供"}
    </p>
    <details className={styles.orderExceptionDetails}>
     <summary>查看店铺与统计范围</summary>
     <ul>
      {sources.map(source => <li key={source.syncId}>
       <strong>{storeNames.get(source.storeId) ?? "授权店铺"}</strong> · 订单区间 {range(source)} · 同步时间 {source.observedAt ? formatTime(source.observedAt) : "平台未提供"}
      </li>)}
     </ul>
    </details>
   </>}
   {incompleteStores.size > 0 &&
    <p className={styles.orderExceptionScope}>
     最近同步未完成的店铺包括 {[...incompleteStores].join("、")}。
    </p>
   }
  </section>
 );
}

function Rules({ mode, scope, authority, capabilities, linked }: { authority: string; mode: "alerts" | "advice"; scope: CockpitScope; capabilities: CockpitCapabilities; linked: URLSearchParams }) {
 const [period, setPeriod] = useState(()=>linkedPeriod(capabilities.today, linked)), [page, setPage] = useState(1), [level, setLevel] = useState(()=>["critical","attention","data"].includes(linked.get("level")??"")?linked.get("level")!:""), [kind, setKind] = useState(()=>["period_loss","goal_assessment","data_missing"].includes(linked.get("kind")??"")?linked.get("kind")!:""), [storeId, setStoreId] = useState(()=>linked.get("storeId")??""), [search,setSearch]=useState(""), [selected, setSelected] = useState(()=>linked.get("ruleId")?.slice(0,250)??"");
 const query = new URLSearchParams({ ...period, page: String(page), level, kind, search }); if (storeId) query.append("storeId", storeId);
 const rules = useQuery({ queryKey: ["operations-cockpit", scope.userId, scope.organizationId, mode, query.toString(), authority], staleTime: 0, gcTime: 0, queryFn: ({ signal }) => cockpitRequest(scope, mode + "?" + query, cockpitRules, { signal }), retry: false });
 const data = rules.isSuccess && !rules.isFetching ? rules.data : undefined;
 const matchedRule = data?.rules.find(rule => rule.id === selected);
 const current = matchedRule ?? data?.rules[0];
 function update(action: () => void) { action(); setPage(1); setSelected(""); }
 function linkedRulePath(target: "alerts" | "advice", rule: CockpitRule) {
  const params = new URLSearchParams({ ...period, kind: rule.kind, level: rule.level, ruleId: rule.id });
  if (rule.storeId) params.set("storeId", rule.storeId);
  return "/workbench/overview/" + target + "?" + params;
 }
 const searchControl = <label className={styles.search}>{mode === "alerts" ? "搜索预警或店铺" : "搜索建议或店铺"}<Input value={search} maxLength={100} placeholder="输入标题或店铺" onChange={event => update(() => setSearch(event.target.value))}/></label>;
 const scopedLink = linked.has("storeId");
 const toolbar = <PeriodToolbar today={capabilities.today} period={period} setPeriod={p => update(() => setPeriod(p))} searchControl={searchControl}>
  {scopedLink ? <p>当前只显示 {capabilities.stores[0]?.name} · <Link href={`/workbench/overview/${mode}?` + periodQuery(period)}>查看全部店铺</Link></p> :
  <label>店铺<select value={storeId} onChange={event => update(() => setStoreId(event.target.value))}><option value="">全部当前授权店铺</option>{capabilities.stores.map(store => <option key={store.id} value={store.id}>{store.name}</option>)}</select></label>}
  <label>等级<select value={level} onChange={event => update(() => setLevel(event.target.value))}><option value="">全部等级</option><option value="critical">目标异常</option><option value="attention">需关注</option><option value="data">数据提醒</option></select></label>
  <label>类型<select value={kind} onChange={event => update(() => setKind(event.target.value))}><option value="">全部类型</option><option value="period_loss">经营亏损</option><option value="goal_assessment">目标评判</option><option value="data_missing">录入缺失</option></select></label>
  <Button variant="outline" onClick={() => update(() => {if(!scopedLink)setStoreId("");setKind("");setLevel("");setSearch("");})}>重置</Button>
 </PeriodToolbar>;
 const pagination = data && <div className={styles.pagination}><span>共 {data.total} 条 · 第 {page} 页</span>
  <Button variant="outline" size="sm" disabled={page === 1} onClick={() => {setPage(page - 1);setSelected("");}}>上一页</Button>
  <Button variant="outline" size="sm" disabled={page * 50 >= data.total} onClick={() => {setPage(page + 1);setSelected("");}}>下一页</Button>
 </div>;
 const storeName = (rule: CockpitRule) => capabilities.stores.find(store => store.id === rule.storeId)?.name ?? "企业目标";
 return <>
  {mode === "alerts" && data && !rules.error && <div className={styles.alertStats}>
   {([
    ["全部预警", data.summary.total, "当前筛选结果", "warning"],
    ["目标异常", data.summary.critical, "优先核查判断依据", "danger"],
    ["需关注", data.summary.attention, "核查收入成本和进度", "info"],
    ["数据提醒", data.summary.data, "先补齐经营数据", "data"],
   ] as const).map(([label, count, note, tone]) => <Card className={styles.alertStat} data-tone={tone} key={label} role="group" aria-label={label}>
    <strong>{count}</strong><div><b>{label}</b><small>{note}</small></div>
   </Card>)}
  </div>}
  {mode === "alerts" && data && !rules.error && <OrderExceptionSummary coverage={data.observations} stores={capabilities.stores} storeId={storeId} />}
  {mode === "advice" && toolbar}
  {mode === "alerts" && <div className={styles.alertPanel}>
   {toolbar}
   {data && !rules.error && <>
    <header className={styles.listHeader}><div><h2>经营预警列表</h2><p>按规则等级排序 · 核对经营数据及判断依据</p></div><span>共 {data.total} 条预警</span></header>
    {selected && !matchedRule && !rules.isFetching && <p className={styles.note} role="status">当前结果中没有这条原预警。</p>}
    {data.rules.length ? <div className={styles.alertTable} role="table" aria-label="经营预警表">
     <div className={styles.alertTableHead} role="row">
      <span role="columnheader">预警事项</span>
      <span role="columnheader">所属店铺与期间</span>
      <span role="columnheader">关键指标与判断依据</span>
      <span role="columnheader">操作</span>
     </div>
     {data.rules.map(rule => {
      const name = storeName(rule);
      const expanded = selected === rule.id;
      return <div className={styles.alertEntry} role="rowgroup" key={rule.id}>
       <div className={styles.alertRow} role="row">
        <div className={styles.alertSubject} role="rowheader">
         <Badge state={ruleState(rule.level)} />
         <strong>{rule.title}</strong>
        </div>
        <div className={styles.alertScope} role="cell">
         <div><span className={styles.alertMobileLabel} aria-hidden="true">所属店铺</span>{name}</div>
         <div className={styles.alertPeriod}>
          <span className={styles.alertMobileLabel} aria-hidden="true">依据期间</span>
          <time dateTime={rule.period.startDate}>{rule.period.startDate}</time>{" 至 "}<time dateTime={rule.period.endDate}>{rule.period.endDate}</time>
         </div>
        </div>
        <div className={styles.alertEvidence} role="cell">
         <span className={styles.alertMobileLabel} aria-hidden="true">关键指标</span>
         <strong>{rule.profit != null ? `净利润 ${moneyText(rule.profit)}` : `记录 ${rule.recordCount ?? 0} 条，缺口 ${rule.gapCount ?? 0} 个`}</strong>
         <p>{rule.reason}</p>
        </div>
        <div className={styles.alertTableActions} role="cell">
         <Button variant="outline" size="sm" aria-expanded={expanded} onClick={() => setSelected(expanded ? "" : rule.id)}>查看依据</Button>
         <Button asChild variant="ghost" size="sm"><Link href={linkedRulePath("advice", rule)}>查看建议</Link></Button>
        </div>
       </div>
       {expanded && <div role="row"><div className={styles.ruleExpansion} role="cell" aria-colspan={4}><RuleDetail rule={rule} name={name} /></div></div>}
      </div>;
     })}
    </div> : <div className={styles.emptyList}>当前已读取范围没有触发经营规则；这不代表缺失数据或不可读目标已经完成评判。</div>}
    {pagination}
   </>}
  </div>}
  {rules.isPending || rules.isFetching ? <ConsoleState kind="loading" title="正在读取当前规则依据" /> : rules.error ? <ConsoleState kind="error" title={cockpitErrorText(rules.error)} /> : data ? <>
   {data.goalUnavailable && <p role="status">企业当前目标或关联店铺不可访问，目标评判暂不可用。</p>}
   {mode === "advice" && <>
    <div className={styles.advice}>
     <section className={styles.advicePanel} aria-labelledby="advice-queue-label">
      <header className={styles.adviceQueueHeader}><h2 id="advice-queue-label">建议队列</h2><span>{data.total} 条</span></header>
      {data.rules.map(rule => <button className={styles.queueItem} aria-pressed={current?.id === rule.id} key={rule.id} onClick={() => setSelected(rule.id)}>
       <strong>{rule.title}</strong><small>{storeName(rule)}</small><Badge state={ruleState(rule.level)} />
      </button>)}
      {!data.rules.length && <p className={styles.note}>当前筛选没有建议。</p>}
     </section>
     <section className={`${styles.advicePanel} ${styles.adviceDetail}`} aria-labelledby="advice-detail-label">
      <header className={styles.adviceHeader}>
       {current && <span className={styles.adviceStore}>{storeName(current)}</span>}
       <h2 id="advice-detail-label">经营建议 · 规则依据</h2>
       {current && <p>{current.title}</p>}
      </header>
      {current ? <>
       {capabilities.access.alertsRead && <Button asChild variant="outline" size="sm"><Link href={linkedRulePath("alerts", current)} prefetch={false}>查看原预警</Link></Button>}
       <div className={styles.adviceQuestion}>
        <span>本次关注</span>
        <p>{current.title} · {current.period.startDate} 至 {current.period.endDate}</p>
       </div>
       <div className={styles.adviceEvidence}><RuleDetail rule={current} name={storeName(current)} /></div>
      </> : <Empty title="当前范围没有触发经营规则">可调整筛选条件查看其他经营期间或店铺。</Empty>}
     </section>
    </div>
    {pagination}
   </>}
   <p className={styles.note}>人工经营事实读取时间：{data.capturedAt} · AI方案与确认后自动创建任务尚未开放。</p>
  </> : null}
 </>;
}
