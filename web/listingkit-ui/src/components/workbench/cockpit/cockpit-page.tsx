"use client";
import Link from "next/link";
import Image from "next/image";
import { useSearchParams } from "next/navigation";
import { Fragment, Suspense, useEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { z } from "zod";
import { useWorkbenchContext } from "@/components/providers/workbench-context-provider";
import { ConsolePage, ConsoleState } from "../console/console-page";
import { useResourcePending } from "../resources/resource-pending";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { cockpitRequest, cockpitErrorText, CockpitError, type CockpitScope } from "@/lib/api/operations-cockpit";
import { cockpitCapabilities, cockpitDetail, cockpitEndpoint, cockpitGoal, cockpitGoals, cockpitHead, cockpitMatrix, cockpitRecord, cockpitReceipt, cockpitRules, centsInput, moneyCents, moneyText, ratioText, type CockpitCapabilities, type CockpitGoalConfig, type CockpitRecord, type CockpitRule } from "@/lib/contracts/operations-cockpit";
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
function useCommands(scope: CockpitScope, object: "facts"|"goals") {
 const context = useWorkbenchContext(), live = useRef(context), mounted = useRef(true), running = useRef(false), client = useQueryClient(), [busy, setBusy] = useState(false), [message, setMessage] = useState(""), [lastSaved, setLastSaved] = useState<z.infer<typeof cockpitReceipt> | null>(null);
 // Read the render's current identity before accepting a late result.
 useEffect(() => {live.current = context;},[context]);
 useEffect(() => {mounted.current=true;return () => { mounted.current = false; };}, []);
 const pending = useResourcePending({ expectedUserId: scope.userId, expectedOrganizationId: scope.organizationId }, ["operations-cockpit",object], intentSchema, { maxLength: 32768 });
 const goalPending = useResourcePending({ expectedUserId: scope.userId, expectedOrganizationId: scope.organizationId }, ["operations-cockpit", "current-goal-maintenance"], intentSchema, { maxLength: 32768 });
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
   slot.clear(intent);
   if (!stillCurrent()) return false;
   await client.invalidateQueries({ queryKey: ["operations-cockpit", scope.userId, scope.organizationId] });
   if (!stillCurrent()) return false; setLastSaved(receipt); setMessage(`已保存，当前版本 V${receipt.revision}。`); return true;
  } catch (error) {
   if (error instanceof CockpitError && ["INVALID_REQUEST", "PERIOD_OVERLAP", "REVISION_MISMATCH", "AMOUNT_OUT_OF_RANGE"].includes(error.code)) { try { slot.clear(intent); } catch {} }
   if(!maintenance && error instanceof CockpitError && error.code==="FORBIDDEN" && stillCurrent()) {setDeniedKey(intent.key);void client.invalidateQueries({queryKey:["operations-cockpit",scope.userId,scope.organizationId]});}
   if (stillCurrent()) setMessage(cockpitErrorText(error)); return false;
  } finally { running.current = false; if (mounted.current) setBusy(false); }
 }
 function canMaintain(head:z.infer<typeof cockpitHead>|null){const original=pending.command;return !!head?.canReconfigure && !!original && original.path!=="facts" && deniedKey===original.key && JSON.parse(original.body).id===head.goalId;}
 return { busy, message, pending,goalPending,goalsPending:maintenanceGoal?goalPending:pending,canMaintain,beginMaintenance:(head:z.infer<typeof cockpitHead>)=>{if(stillCurrent()&&!running.current&&canMaintain(head))setMaintenanceGoal(head.goalId);}, lastSaved, execute, save: (path: Intent["path"], body: unknown) => execute({ path, key: crypto.randomUUID(), body: JSON.stringify(body) },path!=="facts" && (body as {id:string}).id===maintenanceGoal) };
}
type Commands = ReturnType<typeof useCommands>;
function Panel({ title, children, className = "" }: { title: string; children: ReactNode; className?: string }) { return <Card className={`${styles.panel} ${className}`}><h2>{title}</h2>{children}</Card>; }
function DesignDot({ asset, size }: { asset: string; size: number }) {
 return <span className={styles.designDot} aria-hidden="true"><Image className={styles.assetDark} src={`/figma/cockpit/${asset}-dark.svg`} alt="" width={size} height={size}/><Image className={styles.assetLight} src={`/figma/cockpit/${asset}-light.svg`} alt="" width={size} height={size}/></span>;
}
function Badge({ state }: { state: string }) { return <span className={styles.badge} data-state={state}>{stateNames[state] ?? state}</span>; }
function ruleState(level: CockpitRule["level"]) { return level === "critical" ? "abnormal" : level === "data" ? "data_incomplete" : "attention"; }
function Empty({ title, children }: { title: string; children?: ReactNode }) { return <ConsoleState kind="empty" title={title}>{children}</ConsoleState>; }
export function CockpitPage({ mode }: { mode: Mode }) {
 const context = useWorkbenchContext();
 if (context.isLoading || context.isSwitching) return <ConsoleState kind="loading" title="正在确认当前企业" />;
 if (context.error || context.blockingError) return <ConsoleState kind="error" title="身份上下文不可用"><Button onClick={() => void context.retry()}>重新确认</Button></ConsoleState>;
 if (!context.user || !context.effectiveOrganization || context.selectionRequired) return <ConsoleState kind="unavailable" title="请先选择企业" />;
 const moduleName = mode === "settings" ? "goals" : mode;
 if (!context.operationsCockpitAvailable) return <ConsoleState kind="unavailable" title="当前实例尚未开放运营驾驶舱" />;
 if (!context.permissions.includes(`workbench.cockpit.${moduleName}.read`)) return <ConsoleState kind="unavailable" title="请申请该经营模块的访问权限" />;
 const scope = { userId: context.user.id, organizationId: context.effectiveOrganization.id };
 return <ScopedCockpit key={JSON.stringify([scope, mode, context.permissions])} mode={mode} scope={scope} />;
}
function ScopedCockpit({ mode, scope }: { mode: Mode; scope: CockpitScope }) {
 const commands = useCommands(scope,mode==="stores"?"facts":"goals"), client = useQueryClient();
 const capabilities = useQuery({ queryKey: ["operations-cockpit", scope.userId, scope.organizationId, "capabilities"], queryFn: ({ signal }) => cockpitRequest(scope, "capabilities", cockpitCapabilities, { signal }), retry: false });
 if (capabilities.isPending) return <ConsoleState kind="loading" title="正在读取店铺与当前权限" />;
 if (capabilities.error) return <ConsoleState kind="error" title={cockpitErrorText(capabilities.error)}><Button onClick={() => void capabilities.refetch()}>重新读取</Button></ConsoleState>;
 if (!capabilities.data) return null;
 return <ConsolePage className={styles.cockpit} title={names[mode]} description={{ settings: "选择经营店铺、目标周期和利润目标，保存后启用。金额均为人民币。", goals: "设置经营目标、评判标准与人工处理方式，按当前生效规则核查目标进度。", stores: "统一比较不同店铺在同一周期内的经营表现，查看完整利润与数据缺口。", alerts: "查看需要关注的经营问题、判断依据和对应建议。", advice: "核对经营问题的判断依据，再前往对应页面处理。" }[mode]} breadcrumbs={[{ label: "运营驾驶舱" }, { label: names[mode] }]} actions={<Button variant="outline" onClick={() => void client.invalidateQueries({ queryKey: ["operations-cockpit", scope.userId, scope.organizationId] })}>刷新数据</Button>}>
  {commands.message && <p role="status" className={styles.message}>{commands.message}</p>}
  {commands.pending.error && <ConsoleState kind="error" title="原操作无法读取，请保留本浏览器状态并联系管理员" />}
  {commands.pending.command && <Panel title="保存结果待确认"><p>原操作及编号已保存在本浏览器当前身份、企业下。请重试确认原结果。</p><Button disabled={commands.busy} onClick={() => void commands.execute(commands.pending.command!)}>重试原操作</Button></Panel>}
  {commands.goalPending.error && <ConsoleState kind="error" title="当前目标维护操作无法读取，请保留本浏览器状态并联系管理员" />}
  {commands.goalPending.command && <Panel title="当前目标维护结果待确认"><p>此操作使用新范围与当时的目标版本，原未知操作仍单独保留。</p><Button disabled={commands.busy} onClick={()=>void commands.execute(commands.goalPending.command!,true)}>重试当前目标维护</Button></Panel>}
  {mode === "goals" || mode === "settings"
   ? <Goals mode={mode} scope={scope} capabilities={capabilities.data} commands={commands} />
   : <Suspense fallback={<ConsoleState kind="loading" title="正在读取经营范围" />}>
      <LinkedCockpit mode={mode} scope={scope} capabilities={capabilities.data} commands={commands} />
     </Suspense>}
 </ConsolePage>;
}
function LinkedCockpit({ mode, scope, capabilities, commands }: {
 mode: "stores" | "alerts" | "advice"; scope: CockpitScope; capabilities: CockpitCapabilities; commands: Commands;
}) {
 const search = useSearchParams()?.toString() ?? "";
 const linked = new URLSearchParams(search);
 return mode === "stores"
  ? <Matrix key={search} scope={scope} capabilities={capabilities} commands={commands} linked={linked} />
  : <Rules key={search} mode={mode} scope={scope} capabilities={capabilities} linked={linked} />;
}
function Goals({ mode, scope, capabilities, commands }: { mode: "goals" | "settings"; scope: CockpitScope; capabilities: CockpitCapabilities; commands: Commands }) {
 const [before,setBefore]=useState("");
 const period = lastPeriod(capabilities.today), goals = useQuery({ queryKey: ["operations-cockpit", scope.userId, scope.organizationId, "goals"], queryFn: ({ signal }) => cockpitRequest(scope, "goals?" + periodQuery(period), cockpitGoals, { signal }), retry: false });
 const history = useQuery({ queryKey: ["operations-cockpit", scope.userId, scope.organizationId, "goal-history",before], queryFn: ({ signal }) => cockpitRequest(scope, "goals/history"+(before?"?beforeRevision="+before:""), z.array(cockpitGoal).max(20), { signal }), retry: false, enabled: mode === "goals" && !!goals.data?.goal });
 if (goals.isPending) return <ConsoleState kind="loading" title="正在读取经营目标" />;
 if (goals.error) return <ConsoleState kind="error" title={cockpitErrorText(goals.error)} />;
 const data = goals.data!;
 if (mode === "settings") return <GoalForm key={(data.goal?.revision ?? data.head?.revision ?? "new") + data.goalUnavailable} scope={scope} capabilities={capabilities} data={data} commands={commands} />;
 return <>
  <Card className={styles.goalBanner}>
   <div className={styles.bannerHeader}><div>{data.goal ? <Badge state={data.evaluation?.state ?? "pending_data"}/> : <span className={styles.badge}>{data.goalUnavailable?"不可访问":"未启用"}</span>}<strong>{data.goal ? `当前经营规则 V${data.goal.revision}` : data.goalUnavailable ? "当前目标关联店铺不可访问" : "尚未启用经营目标"}</strong></div>{data.head?.canReconfigure || !data.goal && !data.goalUnavailable && capabilities.access.goalsCreate ? <Link className={styles.primaryLink} href="/workbench/overview/goals/settings">{data.goal || data.head ? "维护经营目标" : "设置经营目标"}</Link> : null}</div>
   <div className={styles.configSummary}>{[
    ["当前目标",data.goal?moneyText(data.goal.config.profit):data.goalUnavailable?"无法读取":"尚未设置"],
    ["适用范围",data.goal?data.goal.config.storeIds.map(id=>capabilities.stores.find(s=>s.id===id)?.name??"授权店铺").join("、"):"暂无可读目标范围"],
    ["目标周期",data.goal?`${data.goal.config.period.startDate} 至 ${data.goal.config.period.endDate}`:data.goalUnavailable?"无法读取":"尚未设置"],
    ["处理策略","规则提供依据，由人核查处理"],
   ].map(([label,value])=><div key={label}><span>{label}</span><strong>{value}</strong></div>)}</div>
  </Card>
  <div className={`${styles.twoColumns} ${styles.goalGrid}`}>
   <Panel title="经营目标"><p>明确经营范围、目标周期和利润目标。</p><div className={styles.goalSteps}>{["管哪些店","多久完成","想赚多少"].map((s,i)=><span key={s}><b>{i+1}</b>{s}</span>)}</div><div className={styles.goalScope}><span>经营范围</span><strong>{data.goal?`已选 ${data.goal.config.storeIds.length} 家店铺`:data.goalUnavailable?"当前目标范围不可访问":"尚未选择经营范围"}</strong></div><div className={styles.stats}><div>利润目标<strong>{data.goal ? moneyText(data.goal.config.profit) : "—"}</strong></div><div>已完成期间净利润<strong>{data.evaluation && ["normal", "attention", "abnormal"].includes(data.evaluation.state) ? moneyText(data.evaluation.totals.netProfit) : data.goalUnavailable ? "无法读取" : "待完整数据"}</strong></div><div>利润进度<strong>{ratioText(data.evaluation?.completion)}</strong></div></div><p>评判截止日：{data.evaluation?.through || (data.goalUnavailable ? "无法读取" : "尚无已完成自然日")}。未完整覆盖期间时保留待判断状态。</p></Panel>
   <Panel title="评判规则"><p>按截至当前已完成自然日应达成的利润进度判断。</p><div className={styles.ruleCaption}>{data.goal?"当前保存规则":data.goalUnavailable?"当前规则不可读取；下方为默认标准":"默认评判标准"}<span>完成度 = 实际利润 ÷ 期间应达利润</span></div><div className={styles.ruleLine}><span><DesignDot asset="goal-normal" size={7}/>正常</span><strong>≥ {data.goal ? data.goal.config.normalBps / 100 : 90}%</strong></div><div className={styles.ruleLine}><span><DesignDot asset="goal-attention" size={7}/>需关注</span><strong>≥ {data.goal ? data.goal.config.attentionBps / 100 : 70}%</strong></div><div className={styles.ruleLine}><span><DesignDot asset="goal-abnormal" size={7}/>异常</span><strong>低于 {data.goal ? data.goal.config.attentionBps / 100 : 70}%</strong></div><p className={styles.ruleNotice}>最低利润率：{data.goal?.config.minimumMarginBps != null ? `${data.goal.config.minimumMarginBps / 100}%` : "未启用"}；净收入≤0时不评价利润率。</p></Panel>
   <Panel title="处理策略"><p>规则提供判断依据，经营操作由人核查后处理。</p><div className={styles.policyLine}><span>✓</span><div><strong>规则判断</strong><small>按已保存收入成本与目标计算</small></div><span className={styles.badge}>只读判断</span></div><div className={styles.policyLine}><span>↗</span><div><strong>人工处理</strong><small>查看依据后进入现有业务页面</small></div><span className={styles.badge}>人工确认</span></div><div className={styles.policyLine}><span>＋</span><div><strong>经营数据维护</strong><small>由有权限的人录入和修订区间数据</small></div><span className={styles.badge}>权限控制</span></div><Link className={styles.secondaryLink} href="/workbench/overview/stores">查看收入与成本明细 →</Link></Panel>
   <Panel title="版本记录"><p>保留当前目标的真实版本，可由合法维护者恢复为新版本。</p>{history.isPending && data.goal ? <p>正在读取版本…</p> : history.error ? <p>{cockpitErrorText(history.error)}</p> : history.data?.length ? history.data.map(v => <div className={styles.version} data-current={v.revision === data.goal?.revision} key={v.revision}><div><strong>V{v.revision} · {moneyText(v.config.profit)}</strong><p>{v.config.period.startDate} 至 {v.config.period.endDate} · {v.updatedAt}</p></div>{v.revision === data.goal?.revision ? <span className={styles.badge}>当前生效</span> : data.head?.canReconfigure ? <Button variant="outline" disabled={commands.busy || !!commands.goalsPending.command || commands.goalsPending.error} onClick={() => void commands.save("goals/restore", { id: v.id, expectedRevision: data.head!.revision, sourceRevision: v.revision })}>恢复为新版本</Button> : null}</div>) : <div className={styles.emptyVersion}>{data.goalUnavailable?"版本记录不可读取，原目标仍保留。":"尚无版本记录。设置并保存目标后，可在这里查看修订。"}</div>}</Panel>
  </div>
  {(before||history.data?.length===20)&&<div className={styles.inline}><Button variant="outline" disabled={!before} onClick={()=>setBefore("")}>最新版本</Button><Button variant="outline" disabled={history.data?.length!==20} onClick={()=>setBefore(history.data!.at(-1)!.revision)}>更早版本</Button></div>}
  <Panel title="目标所用经营事实">{data.basis.length ? data.basis.map(b=><details key={b.storeId}><summary>{capabilities.stores.find(s=>s.id===b.storeId)?.name??"授权店铺"} · {b.complete?"完整覆盖":"数据不完整"} · {b.period.startDate} 至 {b.period.endDate}</summary><p>已录入部分净利润 {moneyText(b.totals.netProfit)}；纳入 {b.recordCount} 条记录，缺口 {b.gapCount} 个，跨界排除 {b.excludedCount} 条。</p><p>纳入记录（最多展示20条）：{b.records.map(r=>`${r.period.startDate} 至 ${r.period.endDate} · V${r.revision} · ${r.id}`).join("；")||"无"}</p><p>缺口（最多展示20个）：{b.gaps.map(p=>`${p.startDate} 至 ${p.endDate}`).join("；")||"无"}</p><p>跨界记录（最多展示20条）：{b.excluded.map(r=>`${r.period.startDate} 至 ${r.period.endDate} · V${r.revision}`).join("；")||"无"}</p><Link className={styles.secondaryLink} href={`/workbench/overview/stores?storeId=${b.storeId}&${periodQuery(b.period)}`}>核查本店该期间的记录与历史 →</Link></details>):<p>目标尚未开始、尚未设置或范围不可访问时，暂无可用评判依据。</p>}</Panel>
  <p className={styles.note}>数据读取时间：{data.capturedAt} · 经营事实保存在当前实例的专用数据库中。</p>
 </>;
}
function GoalForm({ capabilities, data, commands }: { scope: CockpitScope; capabilities: CockpitCapabilities; data: z.infer<typeof cockpitGoals>; commands: Commands }) {
 const current = data.goal?.config, id = useRef(crypto.randomUUID()), [storeIds, setStoreIds] = useState(current?.storeIds ?? []), [frequency, setFrequency] = useState<CockpitGoalConfig["frequency"]>(current?.frequency ?? "month"), [day, setDay] = useState(current?.period.startDate ?? capabilities.today), [profit, setProfit] = useState(current ? centsInput(current.profit) : ""), [margin, setMargin] = useState(current?.minimumMarginBps != null ? String(current.minimumMarginBps / 100) : ""), [normal, setNormal] = useState(String((current?.normalBps ?? 9000) / 100)), [attention, setAttention] = useState(String((current?.attentionBps ?? 7000) / 100)), [error, setError] = useState("");
 const period = day ? naturalPeriod(day, frequency) : null, canSave = !!data.head?.canReconfigure || !data.goal && !data.goalUnavailable && capabilities.access.goalsCreate;
 async function submit(event: FormEvent) {
  event.preventDefault(); const amount = moneyCents(profit), normalBps = moneyCents(normal), attentionBps = moneyCents(attention), minimumMarginBps = margin === "" ? null : moneyCents(margin);
  if (!period || !storeIds.length || storeIds.length > 50 || amount == null || amount <= 0 || normalBps == null || attentionBps == null || attentionBps <= 0 || attentionBps >= normalBps || normalBps > 10000 || margin !== "" && (minimumMarginBps == null || minimumMarginBps > 10000)) { setError("请选择 1–50 家店铺，填写正利润目标及有效百分比；关注阈值须低于正常阈值。"); return; }
  setError(""); await commands.save("goals", { id: data.goal?.id ?? data.head?.goalId ?? id.current, expectedRevision: data.goal?.revision ?? data.head?.revision ?? "0", goal: { storeIds, frequency, period, profit: amount, minimumMarginBps, normalBps, attentionBps } });
 }
 return <><div>{commands.canMaintain(data.head)&&<Panel title="原范围操作无权限回放"><p>原请求与编号保留，结果仍未知。可明确维护当前目标版本；新范围提交为独立操作，以当前版本检查冲突，不重发原请求。</p><Button disabled={commands.busy} onClick={()=>commands.beginMaintenance(data.head!)}>保留原操作并维护当前版本</Button></Panel>}</div><form onSubmit={event => void submit(event)}><div className={styles.settings}><Panel title="目标配置"><fieldset><legend>1　经营范围</legend><p>仅列出当前有权限的店铺；目标按所选店铺合计评判。</p><div className={styles.storeChoices}>{capabilities.stores.map(s => <label key={s.id}><input type="checkbox" checked={storeIds.includes(s.id)} onChange={e => setStoreIds(e.target.checked ? [...storeIds, s.id] : storeIds.filter(id => id !== s.id))} />{s.name} · {s.region}</label>)}</div>{!capabilities.stores.length && <p>暂无获授权店铺，请先在店铺中心创建或申请访问。</p>}</fieldset><fieldset><legend>2　目标周期与日期</legend><div className={styles.inline}>{(["day", "week", "month"] as const).map((v, i) => <Button key={v} type="button" variant={v === frequency ? "default" : "outline"} onClick={() => setFrequency(v)}>{["每日", "每周", "每月"][i]}</Button>)}<label>周期内日期<Input type="date" value={day} onChange={e => setDay(e.target.value)} required /></label></div><p>{period?.startDate} 至 {period?.endDate}；按自然日、周一开始的一周或完整自然月生效。</p></fieldset><fieldset><legend>3　利润目标</legend><label>目标净利润（人民币元）<Input inputMode="decimal" value={profit} onChange={e => setProfit(e.target.value)} placeholder="输入目标金额" required /></label></fieldset><fieldset><legend>4　利润率底线（可选）</legend><label>最低净利润率（%）<Input inputMode="decimal" value={margin} onChange={e => setMargin(e.target.value)} placeholder="不填写则不启用" /></label><div className={styles.inline}><label>正常阈值（%）<Input value={normal} onChange={e => setNormal(e.target.value)} inputMode="decimal" required /></label><label>关注阈值（%）<Input value={attention} onChange={e => setAttention(e.target.value)} inputMode="decimal" required /></label></div></fieldset></Panel><Panel title="配置结果预览"><dl><dt>经营店铺</dt><dd>{storeIds.map(id => capabilities.stores.find(s => s.id === id)?.name).join("、") || "尚未选择"}</dd><dt>目标期间</dt><dd>{period ? `${period.startDate} 至 ${period.endDate}` : "请选择日期"}</dd><dt>利润目标</dt><dd>{moneyCents(profit) != null ? moneyText(moneyCents(profit)!) : "待填写"}</dd><dt>利润率底线</dt><dd>{margin ? `${margin}%` : "未启用"}</dd></dl><div className={styles.previewNotice}><strong>保存后启用</strong><p>创建新版本，保留创建人及历史。目标设置不自动创建任务或修改平台商品。</p></div>{data.goalUnavailable && <p>旧范围不可访问。此次提交完整新范围和配置，以当前版本安全重配。</p>}</Panel></div>{error && <p role="alert">{error}</p>}<footer className={styles.footer}><p>修改仅为本页草稿；点击保存后才成为当前经营目标。</p><Link href="/workbench/overview/goals">取消</Link><Button type="submit" disabled={!canSave || commands.busy || !!commands.goalsPending.command || commands.goalsPending.error || !commands.goalsPending.ready}>保存并启用</Button></footer>{!canSave && <p>当前身份可查看目标。维护需创建人身份或当前目标管理权限。</p>}</form></>;
}

function PeriodToolbar({ period, setPeriod, today, searchControl, children }: { period: Period; setPeriod: (value: Period) => void; today: string; searchControl?: ReactNode; children?: ReactNode }) {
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
 return <Card className={searchControl ? styles.ruleToolbar : styles.toolbar}>
  {searchControl ? <div className={styles.ruleFilters}>
   {searchControl}
   <label>统计周期<select value={active} onChange={event => choosePreset(Number(event.target.value))}>
    {labels.map((label, index) => <option key={label} value={index} disabled={presets[index].startDate > presets[index].endDate}>{label}</option>)}
    <option value={-1}>自定义</option>
   </select></label>
   {children}
  </div> : <div className={styles.periodBar}><span>统计周期</span><div className={styles.segments}>{labels.map((label, i) => <button key={label} type="button" aria-pressed={active === i} disabled={presets[i].startDate > presets[i].endDate} onClick={() => choosePreset(i)}>{label}</button>)}<button type="button" aria-pressed={active < 0} onClick={() => choosePreset(-1)}>自定义</button></div><span className={styles.periodCaption}>{period.startDate} 至 {period.endDate}</span></div>}
  {(custom || active < 0) && <div className={styles.inline}><label>开始日期<Input type="date" max={period.endDate} value={period.startDate} onChange={e => setPeriod({ ...period, startDate: e.target.value })} /></label><label>结束日期<Input type="date" min={period.startDate} max={addDays(today,-1)} value={period.endDate} onChange={e => setPeriod({ ...period, endDate: e.target.value })} /></label></div>}
  {!searchControl && <div className={styles.filters}>{children}</div>}
 </Card>;
}
function Matrix({ scope, capabilities, commands, linked }: { scope: CockpitScope; capabilities: CockpitCapabilities; commands: Commands; linked: URLSearchParams }) {
 const [period, setPeriod] = useState(()=>linkedPeriod(capabilities.today, linked)), [page, setPage] = useState(1), [search, setSearch] = useState(""), [state, setState] = useState(""), [platform,setPlatform]=useState(""),[region,setRegion]=useState(""), [selected, setSelected] = useState<string[]>([]), [compare, setCompare] = useState(false);
 const [linkedStores,setLinkedStores]=useState(()=>linked.getAll("storeId"));
 const [storeId,setStoreId]=useState(()=>linkedStores.length===1?linkedStores[0]:"");
 const query = new URLSearchParams({ ...period, page: String(page), search, state, platform, region, sort: "profit" });
 (compare ? selected : linkedStores).forEach(id => query.append("storeId", id));
 const matrix = useQuery({ queryKey: ["operations-cockpit", scope.userId, scope.organizationId, "matrix", query.toString()], queryFn: ({ signal }) => cockpitRequest(scope, "stores?" + query, cockpitMatrix, { signal }), retry: false });
 function changePeriod(p: Period) { setPeriod(p); setPage(1); setCompare(false); setSelected([]); }
 function filter(action:()=>void) { action();setPage(1);setCompare(false);setSelected([]);setLinkedStores([]);setStoreId(""); }
 return <>
  <PeriodToolbar today={capabilities.today} period={period} setPeriod={changePeriod}><label>平台<select value={platform} onChange={e=>filter(()=>setPlatform(e.target.value))}><option value="">全部平台</option>{[...new Set(capabilities.stores.map(s=>s.platform))].sort().map(v=><option value={v} key={v}>{v.toUpperCase()}</option>)}</select></label><label>站点<select value={region} onChange={e=>filter(()=>setRegion(e.target.value))}><option value="">全部站点</option>{[...new Set(capabilities.stores.map(s=>s.region))].sort().map(v=><option value={v} key={v}>{v}</option>)}</select></label><label>经营数据状态<select value={state} onChange={e => filter(()=>setState(e.target.value))}>{["", "loss", "break_even", "recorded_complete", "data_incomplete"].map(v => <option key={v} value={v}>{stateNames[v] ?? "全部状态"}</option>)}</select></label><label className={styles.search}>搜索店铺<Input value={search} onChange={e => filter(()=>setSearch(e.target.value))} maxLength={100} placeholder="搜索店铺名称" /></label><Button variant="outline" onClick={()=>filter(()=>{setPlatform("");setRegion("");setState("");setSearch("");})}>重置</Button></PeriodToolbar>
  {matrix.isPending ? <ConsoleState kind="loading" title="正在读取同周期经营事实" /> : matrix.error ? <ConsoleState kind="error" title={cockpitErrorText(matrix.error)} /> : matrix.data ? <>
   <div className={styles.fourStats}>{[ ["当前授权店铺", Object.values(matrix.data.states).reduce((a, b) => a + b, 0),"当前平台与站点范围"], ["录入完整", matrix.data.states.loss + matrix.data.states.break_even + matrix.data.states.recorded_complete,"完整覆盖所选期间"], ["本期亏损", matrix.data.states.loss,"完整数据下净利润为负"], ["数据不完整", matrix.data.states.data_incomplete,"补齐期间后再评判"] ].map(([label,value,note],i) => <Card data-stat key={label} className={styles.stat}><span><i className={styles.statDot} data-tone={i}/>{label}</span><div><strong>{value}</strong><small>{note}</small></div></Card>)}</div><p className={styles.scopeNote}>统计覆盖当前店铺、平台与站点范围；名称和数据状态筛选只影响下方列表。</p>
   <Panel title={compare ? "已选店铺同周期比较" : "店铺经营对比"}><p>{matrix.data.summaryComplete ? "完整覆盖的所选店铺合计净利润" : "完整录入店铺部分的合计净利润"}：{moneyText(matrix.data.summary.netProfit)}。单店状态仅依据人工经营数据。</p><div className={`${styles.tableScroll} ${styles.matrixTable}`}><table><thead><tr><th>选择</th><th>店铺</th><th>平台 · 站点</th><th>净收入</th><th>净利润</th><th>利润率</th><th>较前一等长期间</th><th>经营数据状态</th><th>操作</th></tr></thead><tbody>{matrix.data.rows.map(row => <tr key={row.store.id}><td><input type="checkbox" aria-label={`选择${row.store.name}`} checked={selected.includes(row.store.id)} disabled={!selected.includes(row.store.id) && selected.length >= 5} onChange={e => { setCompare(false); setSelected(e.target.checked ? [...selected, row.store.id] : selected.filter(id => id !== row.store.id)); }} /></td><td><strong>{row.store.name}</strong><small>{row.store.status === "active" ? "店铺记录启用" : "店铺记录停用"}</small></td><td>{row.store.platform.toUpperCase()} · {row.store.region}</td><td>{row.complete ? moneyText(row.totals.netRevenue) : "已录入部分 " + moneyText(row.totals.netRevenue)}</td><td>{row.complete ? moneyText(row.totals.netProfit) : "待完整数据"}</td><td>{row.complete ? ratioText(row.totals.margin) : "—"}</td><td>{ratioText(row.growth)}</td><td><Badge state={row.state} /></td><td><Button variant="outline" onClick={() => setStoreId(row.store.id)}>查看 / 录入</Button></td></tr>)}</tbody></table></div>{!matrix.data.rows.length && <p>所选范围暂无店铺。</p>}<div className={styles.pagination}><span>共{matrix.data.total}家 · 第{page}页</span><Button variant="outline" disabled={page === 1} onClick={() => setPage(page - 1)}>上一页</Button><Button variant="outline" disabled={page * 50 >= matrix.data.total} onClick={() => setPage(page + 1)}>下一页</Button></div></Panel>
   <div className={styles.selection}><span>已选 {selected.length} 家店铺，支持 2–5 家比较。</span><Button variant="outline" onClick={() => { setSelected([]); setCompare(false); }}>取消选择</Button><Button disabled={selected.length < 2 || selected.length > 5} onClick={() => { setCompare(true); setSearch(""); setState(""); setPage(1); }}>开始对比</Button></div><p className={styles.note}>数据读取时间：{matrix.data.capturedAt} · 前一等长期间完整且利润为正时才提供变化比例。</p>
  </> : null}
  {storeId && <StoreDetail key={storeId + period.startDate + period.endDate} scope={scope} storeId={storeId} period={period} today={capabilities.today} canWrite={capabilities.access.factsWrite} commands={commands} close={() => setStoreId("")} />}
 </>;
}
function StoreDetail({ scope, storeId, period, today, canWrite, commands, close }: { scope: CockpitScope; storeId: string; period: Period; today: string; canWrite: boolean; commands: Commands; close: () => void }) {
 const [recordPage, setRecordPage] = useState(1), [edit, setEdit] = useState<CockpitRecord | null>(null), [form, setForm] = useState(false), [formReceipt, setFormReceipt] = useState(commands.lastSaved), [historyID, setHistoryID] = useState(""), [before, setBefore] = useState("");
 const detail = useQuery({ queryKey: ["operations-cockpit", scope.userId, scope.organizationId, "store", storeId, period], queryFn: ({ signal }) => cockpitRequest(scope, `stores/${storeId}?${periodQuery(period)}`, cockpitDetail, { signal }), retry: false });
 const records = useQuery({ queryKey: ["operations-cockpit", scope.userId, scope.organizationId, "facts", storeId, recordPage], queryFn: ({ signal }) => cockpitRequest(scope, `facts?storeId=${storeId}&page=${recordPage}`, z.array(cockpitRecord).max(50), { signal }), retry: false });
 const history = useQuery({ queryKey: ["operations-cockpit", scope.userId, scope.organizationId, "fact-history", historyID, before], queryFn: ({ signal }) => cockpitRequest(scope, `facts/${historyID}/history${before ? "?beforeRevision=" + before : ""}`, z.array(cockpitRecord).max(20), { signal }), retry: false, enabled: !!historyID });
 return <Panel title={detail.data?.store.name ?? "经营明细"}><div className={styles.inline}><Button variant="outline" onClick={close}>关闭明细</Button>{canWrite && <Button disabled={commands.busy || !!commands.pending.command} onClick={() => { setEdit(null); setFormReceipt(commands.lastSaved); setForm(true); }}>录入经营数据</Button>}</div>{detail.isPending ? <p>正在读取经营期间…</p> : detail.error ? <p role="alert">{cockpitErrorText(detail.error)}</p> : detail.data ? <><p><Badge state={detail.data.aggregate.complete ? detail.data.aggregate.totals.netProfit < 0 ? "loss" : "recorded_complete" : "data_incomplete"} /> · {period.startDate} 至 {period.endDate}</p><div className={styles.stats}><div>已录入净收入<strong>{moneyText(detail.data.aggregate.totals.netRevenue)}</strong></div><div>已录入净利润<strong>{moneyText(detail.data.aggregate.totals.netProfit)}</strong></div></div><p>净利润 = 退款前收入 − 退款 − 本期售出采购成本 − 物流 − 平台费用 − 广告 − 其他成本。</p>{detail.data.aggregate.gaps.length > 0 && <p>未覆盖区间：{detail.data.aggregate.gaps.map(p => `${p.startDate} 至 ${p.endDate}`).join("；")}</p>}{detail.data.aggregate.excluded.length > 0 && <p>跨查询边界、未计入：{detail.data.aggregate.excluded.map(r => `${r.period.startDate} 至 ${r.period.endDate}（V${r.revision}）`).join("；")}</p>}<p className={styles.note}>读取时间：{detail.data.capturedAt}</p></> : null}
  {form && formReceipt === commands.lastSaved && <FactForm key={edit?.id + ":" + edit?.revision + ":" + commands.lastSaved?.commandId} record={edit} storeId={storeId} period={period} today={today} commands={commands} close={() => setForm(false)} />}
  <h3>当前已保存记录</h3><p>按录入区间显示，包含所选查询期间之外的记录；日期和金额修正会保留历史。</p>{records.isPending ? <p>正在读取记录…</p> : records.error ? <p role="alert">{cockpitErrorText(records.error)}</p> : records.data?.map(record => <div className={styles.version} key={record.id}><div><strong>{record.period.startDate} 至 {record.period.endDate} · V{record.revision}</strong><p>收入 {moneyText(record.amounts.revenue)}，退款 {moneyText(record.amounts.refunds)}；录入人 {record.updatedBy}</p><small>{record.updatedAt}</small></div><div className={styles.inline}>{canWrite && <Button variant="outline" disabled={commands.busy || !!commands.pending.command} onClick={() => { setEdit(record); setFormReceipt(commands.lastSaved); setForm(true); }}>修正</Button>}<Button variant="outline" onClick={() => { setHistoryID(record.id); setBefore(""); }}>历史</Button></div></div>)}<div className={styles.pagination}><span>记录第{recordPage}页</span><Button variant="outline" disabled={recordPage === 1} onClick={() => setRecordPage(recordPage - 1)}>上一页</Button><Button variant="outline" disabled={!records.data || records.data.length < 50} onClick={() => setRecordPage(recordPage + 1)}>下一页</Button></div>
  {historyID && <div className={styles.history}><h3>不可变版本记录</h3><Button variant="outline" onClick={() => setHistoryID("")}>收起</Button>{history.isPending ? <p>正在读取历史…</p> : history.error ? <p>{cockpitErrorText(history.error)}</p> : history.data?.map(v => <div key={v.revision}><strong>V{v.revision} · {v.period.startDate} 至 {v.period.endDate}</strong><p>{fields.map((key, i) => `${labels[i]} ${moneyText(v.amounts[key])}`).join("；")}</p><p>{v.note || "无备注"} · {v.updatedBy} · {v.updatedAt}</p></div>)}{history.data?.length === 20 && <Button variant="outline" onClick={() => setBefore(history.data!.at(-1)!.revision)}>更早版本</Button>}</div>}
 </Panel>;
}
function FactForm({ record, storeId, period, today, commands, close }: { record: CockpitRecord | null; storeId: string; period: Period; today: string; commands: Commands; close: () => void }) {
 const id = useRef(crypto.randomUUID()), [start, setStart] = useState(record?.period.startDate ?? period.startDate), [end, setEnd] = useState(record?.period.endDate ?? (period.endDate < today ? period.endDate : addDays(today, -1))), [values, setValues] = useState(() => fields.map(key => record ? centsInput(record.amounts[key]) : "")), [note, setNote] = useState(record?.note ?? ""), [error, setError] = useState("");
 async function submit(event: FormEvent) {
  event.preventDefault(); const parsed = values.map(moneyCents);
  const days = (new Date(end + "T00:00:00Z").getTime() - new Date(start + "T00:00:00Z").getTime()) / 86400000 + 1;
  if (parsed.some(v => v === null) || !start || !end || end >= today || days < 1 || days > 366 || !Number.isFinite(days) || [...note].length > 1000) { setError("请填写已完成且不超过366天的区间及全部收入、成本。没有发生的项目请明确填写0，金额最多两位小数。"); return; }
  setError(""); const amounts = Object.fromEntries(fields.map((field, index) => [field, parsed[index]]));
  if (await commands.save("facts", { id: record?.id ?? id.current, storeId, expectedRevision: record?.revision ?? "0", fact: { period: { startDate: start, endDate: end }, amounts, note } })) close();
 }
 return <form className={styles.factForm} onSubmit={e => void submit(e)}><h3>{record ? `修正记录 · 当前V${record.revision}` : "录入经营数据"}</h3><p>人民币元，人工录入。采购成本填写本期已经销售商品的成本。</p><div className={styles.inline}><label>开始日期<Input type="date" required value={start} onChange={e => setStart(e.target.value)} max={addDays(today, -1)} /></label><label>结束日期<Input type="date" required value={end} onChange={e => setEnd(e.target.value)} max={addDays(today, -1)} /></label></div><div className={styles.amountGrid}>{fields.map((key, i) => <label key={key}>{labels[i]}<Input inputMode="decimal" required value={values[i]} placeholder="未发生请填0" onChange={e => setValues(values.map((v, j) => i === j ? e.target.value : v))} /></label>)}</div><label>备注<textarea value={note} maxLength={2000} onChange={e => setNote(e.target.value)} /></label>{error && <p role="alert">{error}</p>}<div className={styles.inline}><Button type="button" variant="outline" onClick={close}>取消</Button><Button type="submit" disabled={commands.busy || !!commands.pending.command || !commands.pending.ready || commands.pending.error}>{record ? "保存为新版本" : "保存经营数据"}</Button></div></form>;
}

function RuleDetail({ rule, name }: { rule: CockpitRule; name?: string }) {
 return <><div className={styles.inline}><Badge state={ruleState(rule.level)} /><span>{name ?? "企业目标"} · 人工经营规则</span></div><h2>{rule.title}</h2><p>{rule.reason}</p><div className={styles.stats}><div>依据区间<strong>{rule.period.startDate} 至 {rule.period.endDate}</strong></div><div>完整净利润<strong>{rule.profit != null ? moneyText(rule.profit) : "待完整数据"}</strong></div></div>{rule.goalBasis && <p>目标 V{rule.goalRevision}：{moneyText(rule.goalBasis.target)}；正常阈值 {rule.goalBasis.normalBps / 100}%，关注阈值 {rule.goalBasis.attentionBps / 100}%，截至 {rule.goalBasis.evaluation.through} 的利润进度 {ratioText(rule.goalBasis.evaluation.completion)}，净利润率 {ratioText(rule.goalBasis.evaluation.totals.margin)}。</p>}{!rule.goalBasis && <p>当前保存记录 {rule.recordCount ?? 0} 条；缺口 {rule.gapCount ?? 0} 个，跨界排除 {rule.excludedCount ?? 0} 条。</p>}<div className={styles.previewNotice}><h3>建议处理</h3><p>{rule.advice}</p><Link className={styles.primaryLink} href={rule.actionPath}>{rule.actionLabel} →</Link></div><p className={styles.note}>依据读取时间：{rule.capturedAt}。规则不保存处理状态；核查后刷新当前事实。</p></>;
}
function Rules({ mode, scope, capabilities, linked }: { mode: "alerts" | "advice"; scope: CockpitScope; capabilities: CockpitCapabilities; linked: URLSearchParams }) {
 const [period, setPeriod] = useState(()=>linkedPeriod(capabilities.today, linked)), [page, setPage] = useState(1), [level, setLevel] = useState(()=>["critical","attention","data"].includes(linked.get("level")??"")?linked.get("level")!:""), [kind, setKind] = useState(()=>["period_loss","goal_assessment","data_missing"].includes(linked.get("kind")??"")?linked.get("kind")!:""), [storeId, setStoreId] = useState(()=>linked.get("storeId")??""), [search,setSearch]=useState(""), [selected, setSelected] = useState(()=>linked.get("ruleId")?.slice(0,250)??"");
 const query = new URLSearchParams({ ...period, page: String(page), level, kind, search }); if (storeId) query.append("storeId", storeId);
 const rules = useQuery({ queryKey: ["operations-cockpit", scope.userId, scope.organizationId, mode, query.toString()], queryFn: ({ signal }) => cockpitRequest(scope, mode + "?" + query, cockpitRules, { signal }), retry: false });
 const matchedRule = rules.data?.rules.find(rule => rule.id === selected);
 const current = matchedRule ?? rules.data?.rules[0];
 function update(action: () => void) { action(); setPage(1); setSelected(""); }
 function linkedRulePath(target: "alerts" | "advice", rule: CockpitRule) {
  const params = new URLSearchParams({ ...period, kind: rule.kind, level: rule.level, ruleId: rule.id });
  if (rule.storeId) params.set("storeId", rule.storeId);
  return "/workbench/overview/" + target + "?" + params;
 }
 const searchControl = <label className={styles.search}>{mode === "alerts" ? "搜索预警或店铺" : "搜索建议或店铺"}<Input value={search} maxLength={100} placeholder="输入标题或店铺" onChange={event => update(() => setSearch(event.target.value))}/></label>;
 const toolbar = <PeriodToolbar today={capabilities.today} period={period} setPeriod={p => update(() => setPeriod(p))} searchControl={searchControl}>
  <label>店铺<select value={storeId} onChange={event => update(() => setStoreId(event.target.value))}><option value="">全部当前授权店铺</option>{capabilities.stores.map(store => <option key={store.id} value={store.id}>{store.name}</option>)}</select></label>
  <label>等级<select value={level} onChange={event => update(() => setLevel(event.target.value))}><option value="">全部等级</option><option value="critical">目标异常</option><option value="attention">需关注</option><option value="data">数据提醒</option></select></label>
  <label>类型<select value={kind} onChange={event => update(() => setKind(event.target.value))}><option value="">全部类型</option><option value="period_loss">经营亏损</option><option value="goal_assessment">目标评判</option><option value="data_missing">录入缺失</option></select></label>
  <Button variant="outline" onClick={() => update(() => {setStoreId("");setKind("");setLevel("");setSearch("");})}>重置</Button>
 </PeriodToolbar>;
 const data = rules.data;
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
  {mode === "advice" && toolbar}
  {mode === "alerts" && <div className={styles.alertPanel}>
   {toolbar}
   {data && !rules.error && <>
    <header className={styles.listHeader}><div><h2>经营预警列表</h2><p>按规则等级排序 · 核对经营数据及判断依据</p></div><span>共 {data.total} 条预警</span></header>
    {selected && !matchedRule && !rules.isFetching && <p className={styles.note} role="status">当前结果中没有这条原预警。</p>}
    {data.rules.length ? <div className={styles.alertTableScroll} tabIndex={0} role="region" aria-label="经营预警表">
     <table className={styles.alertTable}>
      <thead><tr><th scope="col">风险等级</th><th scope="col">预警事项</th><th scope="col">所属店铺</th><th scope="col">关键指标</th><th scope="col">判断依据</th><th scope="col">依据期间</th><th scope="col">操作</th></tr></thead>
      <tbody>{data.rules.map(rule => <Fragment key={rule.id}>
       <tr>
        <td><Badge state={ruleState(rule.level)} /></td>
        <th scope="row">{rule.title}</th>
        <td>{storeName(rule)}</td>
        <td>{rule.profit != null ? `净利润 ${moneyText(rule.profit)}` : `记录 ${rule.recordCount ?? 0} 条，缺口 ${rule.gapCount ?? 0} 个`}</td>
        <td>{rule.reason}</td>
        <td className={styles.alertPeriod}><time>{rule.period.startDate}</time><span>至</span><time>{rule.period.endDate}</time></td>
        <td><div className={styles.alertTableActions}><Button variant="outline" size="sm" aria-expanded={selected === rule.id} onClick={() => setSelected(selected === rule.id ? "" : rule.id)}>查看依据</Button>
         <Button asChild variant="outline" size="sm"><Link href={linkedRulePath("advice", rule)}>查看建议</Link></Button></div></td>
       </tr>
       {selected === rule.id && <tr><td colSpan={7} className={styles.ruleExpansion}><RuleDetail rule={rule} name={storeName(rule)} /></td></tr>}
      </Fragment>)}</tbody>
     </table>
    </div> : <div className={styles.emptyList}>当前已读取范围没有触发经营规则；这不代表缺失数据或不可读目标已经完成评判。</div>}
    {pagination}
   </>}
  </div>}
  {rules.isPending ? <ConsoleState kind="loading" title="正在读取当前规则依据" /> : rules.error ? <ConsoleState kind="error" title={cockpitErrorText(rules.error)} /> : data ? <>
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
      </> : <Empty title="当前范围没有触发经营规则">这仅表示已读取范围内没有规则结果；缺少平台观察仍按下方状态显示。</Empty>}
     </section>
    </div>
    {pagination}
   </>}
   <Panel title="平台订单观察 · 独立于人工经营期间"><p>来源：已有 SHEIN 订单观察；这里只读保存事实。其观察日期和范围与上方经营期间独立。</p><p>观察状态：{{ unavailable: "当前未取得观察能力", permission_required: "需要订单观察 / 店铺权限", no_active_store: "暂无可观察的启用店铺", available: "已保存观察范围完整", incomplete: "已保存观察范围不完整", latest_incomplete: "最新获取未完成，已有事实保留原时间" }[rules.data.observations.state]}。</p>{["available", "incomplete", "latest_incomplete"].includes(rules.data.observations.state) && <p>已保存范围内平台异常订单：{rules.data.observations.exceptional}；{rules.data.observations.complete ? "范围完整" : "范围不完整，不代表店铺全部订单"}。</p>}<details><summary>查看来源、观察时间与范围</summary>{rules.data.observations.sources.map(source => <p key={source.syncId}>{capabilities.stores.find(s => s.id === source.storeId)?.name ?? "授权店铺"} · {source.status} · {source.observedAt ?? "无完成时间"}<br />{source.start ?? "范围未知"} 至 {source.end ?? "范围未知"} · 观察编号 {source.syncId}</p>)}{rules.data.observations.latest.map(source => <p key={"latest" + source.syncId}>最近获取：{source.status} {source.errorCode} · {source.observedAt ?? "尚无完成时间"}</p>)}</details><Link className={styles.secondaryLink} href={rules.data.observations.actionPath}>到订单履约核查，发货 / 售后由人到平台处理 →</Link></Panel><p className={styles.note}>人工经营事实读取时间：{rules.data.capturedAt} · AI方案与确认后自动创建任务尚未开放。</p>
  </> : null}
 </>;
}
