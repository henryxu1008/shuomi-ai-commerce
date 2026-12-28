"use client";
import { readTemuOrderAmount } from "@/lib/api/temu-order-amount";

import Link from "next/link";
import { Store } from "lucide-react";
import { useState, type ReactNode } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import type { z } from "zod";
import { Card } from "@/components/ui/card";
import { EChart } from "@/components/ui/chart";
import { Button } from "@/components/ui/button";
import { Select } from "@/components/ui/select";
import { cockpitRequest, cockpitErrorText, type CockpitScope } from "@/lib/api/operations-cockpit";
import { cockpitCapabilities, cockpitMatrix, cockpitRules, moneyText, type CockpitCapabilities } from "@/lib/contracts/operations-cockpit";
import { readSavedOrderAmount } from "@/lib/api/shein-order-amount";
import { readTikTokOrderAmount } from "@/lib/api/tiktok-order-amount";
import { readWalmartOrderAmount } from "@/lib/api/walmart-order-amount";
import type { SavedOrderAmountMetrics } from "@/lib/contracts/shein-order-amount";
import { readCockpitMetrics } from "@/lib/api/cockpit-metrics";
import { listingMetrics, publicationMetrics, taskMetrics, storeSubmissionMetrics, submissionOverviewMetrics, type SubmissionOverview, type TaskCounts } from "@/lib/contracts/cockpit-metrics";
import { CockpitTaskDistribution } from "./cockpit-task-distribution";
import { CockpitEarth } from "./cockpit-earth";
import { SheinSupplyOrders } from "./shein-supply-orders";
import { StoreOrderSync } from "./store-order-sync";
import styles from "./cockpit-overview.module.css";
import theme from "./cockpit-theme.module.css";

type Matrix = z.infer<typeof cockpitMatrix>;
type Rules = z.infer<typeof cockpitRules>;
type Rule = Rules["rules"][number];

const statuses = {
  loss: "亏损",
  break_even: "收支平衡",
  recorded_complete: "录入完整",
  data_incomplete: "数据不完整",
};
const metrics = [
  ["总 GMV", "GMV 数据待接入", "info"],
  ["活跃店铺", "所选范围内已启用的授权店铺", "success"],
  ["待处理商品", "商品统计待接入", "warning"],
  ["待审核商品", "审核统计待接入", "accent"],
  ["待核实操作次数", "提交与创建统计暂不可用", "info"],
] as const;
const stages = [
  ["商品采集", "来源与原始版本", "success"],
  ["AI 处理", "内容与图片", "success"],
  ["人工审核", "明确应用结果", "accent"],
  ["平台上传", "提交与结果确认", "warning"],
  ["经营观察", "店铺经营反馈", "success"],
] as const;
const periods = [[1, "昨日"], [7, "近7天"], [30, "近30天"]] as const;

function dayOffset(day: string, days: number) {
  const date = new Date(day + "T00:00:00Z");
  date.setUTCDate(date.getUTCDate() + days);
  return date.toISOString().slice(0, 10);
}

function Panel({ title, detail, link, children, id, className = "" }: {
  title: string; detail: string; link?: { href: string; label: string }; children: ReactNode; id?: string; className?: string;
}) {
  return <Card id={id} className={`${styles.panel} ${className}`}>
    <header className={styles.panelHeader}>
      <h2>{title}</h2>
      {link ? <Link href={link.href} prefetch={false} className={styles.textLink}>{link.label} →</Link> : <small>{detail}</small>}
    </header>
    {link && <p className={styles.panelNote}>{detail}</p>}
    {children}
  </Card>;
}

export function CockpitOverview({ scope, permissions, enabled, observationHistoryReadOnly }: { scope?: CockpitScope; permissions?: readonly string[]; enabled: boolean; observationHistoryReadOnly?: boolean }) {
  if (!enabled || !scope) return <OverviewPanels message={enabled ? "没有运营驾驶舱查看权限" : "经营数据暂未接入"} />;
  return <ReadOverview scope={scope} permissions={permissions} observationHistoryReadOnly={observationHistoryReadOnly} />;
}

// A scope can be unmounted and replaced in the same render cycle. Let that
// cancellation reach the query before dispatching a directory or a group of reads.
async function checkOverviewRead(signal: AbortSignal) {
  await Promise.resolve();
  signal.throwIfAborted();
}

function overviewKey(scope: CockpitScope, permissions?: readonly string[]) {
  return ["operations-cockpit", scope.userId, scope.organizationId, scope.memberId, permissions];
}

function ReadOverview({ scope, permissions, observationHistoryReadOnly }: { scope: CockpitScope; permissions?: readonly string[]; observationHistoryReadOnly?: boolean }) {
  const query = useQuery({
    queryKey: [...overviewKey(scope, permissions), "home-capabilities"],
    queryFn: async ({ signal }) => { await checkOverviewRead(signal); return cockpitRequest(scope, "capabilities", cockpitCapabilities, { signal }); },
    retry: false, gcTime: 0,
  });
  if (query.isPending) return <OverviewPanels message="正在读取店铺与当前权限…" />;
  if (query.error || !query.data) return <OverviewPanels message={cockpitErrorText(query.error)}
    filters={<Button variant="outline" onClick={() => void query.refetch()} disabled={query.isFetching}>重新读取</Button>} />;
  return <ConnectedOverview key={JSON.stringify([scope, query.data.access])}
    scope={scope} capabilities={query.data} refreshing={query.isFetching} permissions={permissions} observationHistoryReadOnly={observationHistoryReadOnly} />;
}

function ConnectedOverview({ scope, capabilities, refreshing, permissions, observationHistoryReadOnly }: {
  scope: CockpitScope; capabilities: CockpitCapabilities; refreshing: boolean; permissions?: readonly string[]; observationHistoryReadOnly?: boolean;
}) {
  const client = useQueryClient();
  const [platform, setPlatform] = useState("");
  const [region, setRegion] = useState("");
  const [store, setStore] = useState("");
  const [days, setDays] = useState(7);
  const [supplyApplicableStore, setSupplyApplicableStore] = useState("");
  const platformStores = capabilities.stores.filter(s => !platform || s.platform === platform);
  const regionStores = platformStores.filter(s => !region || s.region === region);
  const selected = regionStores.filter(s => !store || s.id === store);
  const narrowed = Boolean(platform || region || store);
  const period = { startDate: dayOffset(capabilities.today, -days), endDate: dayOffset(capabilities.today, -1) };
  const params = new URLSearchParams({ ...period, page: "1", sort: "profit" });
  if (narrowed) selected.forEach(s => params.append("storeId", s.id));
  const query = params.toString();
  const tooLarge = query.length >= 16000;
  const valid = !tooLarge && (!narrowed || selected.length > 0);
  const statsFilter = { ...period, storeIds: selected.map(item => item.id).sort() };
  const orderQuery = selected.length === 1 ? new URLSearchParams({...period, storeId:selected[0].id}).toString() : "";
  const statsScopeMessage = selected.length > 500 ? "范围较大，请按店铺筛选"
    : selected.length === 0 ? "所选范围暂无店铺" : undefined;
  const listingAllowed = permissions?.includes("workbench.supply.read") ?? false;
  const tasksAllowed = permissions?.includes("workbench.task.read") ?? false;
  const singleUSStore = Boolean(store) && selected.length === 1 && selected[0].region === "US";
  const selectedPlatform = singleUSStore ? selected[0].platform : undefined;
  const submissionOwner = selectedPlatform === "walmart" ? "walmart-feed" : selectedPlatform === "tiktokshop" ? "tiktok-publish" : undefined;
  const submissionAllowed = Boolean(submissionOwner) && listingAllowed;
  const countOwner = selectedPlatform === "shein" ? "shein-publish"
    : store && selected.length === 1 && selected[0].platform === "temu" ? "temu-create" : undefined;
  const publicationAllowed = Boolean(countOwner) && listingAllowed;
  const ordersAllowed = !observationHistoryReadOnly && (permissions?.includes("workbench.store.orders.read") ?? false);
  const supplyStore = store && selected.length === 1 && selected[0].platform === "shein" ? store : undefined;
  const showOrderAmount = !observationHistoryReadOnly && store !== supplyApplicableStore && (selectedPlatform === "temu" || selectedPlatform === "shein" || selectedPlatform === "walmart" || selectedPlatform === "tiktokshop");
  const access = capabilities.access;
  const key = overviewKey(scope, permissions);
  const matrix = useQuery({ queryKey: [...key, "home-matrix", query, access.storesRead], queryFn: async ({ signal }) => { await checkOverviewRead(signal); return cockpitRequest(scope, "stores?" + query, cockpitMatrix, { signal }); }, enabled: access.storesRead && valid, retry: false, gcTime: 0 });
  const alerts = useQuery({ queryKey: [...key, "home-alerts", query, access.alertsRead], queryFn: async ({ signal }) => { await checkOverviewRead(signal); return cockpitRequest(scope, "alerts?" + query, cockpitRules, { signal }); }, enabled: access.alertsRead && valid, retry: false, gcTime: 0 });
  const advice = useQuery({ queryKey: [...key, "home-advice", query, access.adviceRead], queryFn: async ({ signal }) => { await checkOverviewRead(signal); return cockpitRequest(scope, "advice?" + query, cockpitRules, { signal }); }, enabled: access.adviceRead && valid, retry: false, gcTime: 0 });

  const stats = useQuery({
    queryKey: [...key, "home-metrics", statsFilter, listingAllowed, tasksAllowed, submissionOwner, submissionAllowed, countOwner, publicationAllowed, ordersAllowed, showOrderAmount],
    enabled: !refreshing && !statsScopeMessage && (listingAllowed || tasksAllowed || (ordersAllowed && showOrderAmount)),
    retry: false,
    gcTime: 0,
    queryFn: async ({ signal }) => {
      await checkOverviewRead(signal);
      const [listing, tasks, submission, publication, overview, orderAmount] = await Promise.allSettled([
        listingAllowed ? readCockpitMetrics(scope, "supply-preparations", statsFilter, listingMetrics, signal) : undefined,
        tasksAllowed ? readCockpitMetrics(scope, "tasks", statsFilter, taskMetrics, signal) : undefined,
        listingAllowed && submissionOwner ? readCockpitMetrics(scope, submissionOwner, statsFilter, storeSubmissionMetrics, signal) : undefined,
        listingAllowed && countOwner ? readCockpitMetrics(scope, countOwner, statsFilter, publicationMetrics, signal) : undefined,
        listingAllowed ? readCockpitMetrics(scope, "submission-overview", statsFilter, submissionOverviewMetrics, signal) : undefined,
        showOrderAmount && ordersAllowed ? (selectedPlatform === "temu" ? readTemuOrderAmount(scope,orderQuery,signal) : selectedPlatform === "tiktokshop" ? readTikTokOrderAmount(scope,orderQuery,signal) : selectedPlatform === "walmart" ? readWalmartOrderAmount(scope,orderQuery,signal) : readSavedOrderAmount(scope, orderQuery, signal)) : undefined,
      ] as const);
      return { listing, tasks, submission, publication, overview, orderAmount };
    },
  });
  const listingRead = stats.data?.listing.status === "fulfilled" ? stats.data.listing.value : undefined;
  const taskRead = stats.data?.tasks.status === "fulfilled" ? stats.data.tasks.value : undefined;
  function metricsMessage(allowed: boolean, read?: { message?: string; result?: { status: string } }) {
    if (!allowed) return "当前身份无查看权限";
    if (statsScopeMessage) return statsScopeMessage;
    if (refreshing || stats.isFetching || stats.isPending) return "正在读取所选范围统计…";
    if (read?.result?.status === "complete") return undefined;
    if (read?.result?.status === "limited") return "记录较多，请缩小日期或店铺范围";
    return read?.message ?? "统计暂不可用";
  }
  const listingMessage = metricsMessage(listingAllowed, listingRead);
  const taskMessage = metricsMessage(tasksAllowed, taskRead);
  const submissionRead = stats.data?.submission.status === "fulfilled" ? stats.data.submission.value : undefined;
  const submissionMessage = metricsMessage(submissionAllowed, submissionRead);
  const publicationRead = stats.data?.publication.status === "fulfilled" ? stats.data.publication.value : undefined;
  const publicationMessage = metricsMessage(publicationAllowed, publicationRead);
  const publicationCounts = !publicationMessage && publicationRead?.result?.status === "complete" ? publicationRead.result.counts : undefined;
  const submissionCounts = !submissionMessage && submissionRead?.result?.status === "complete" ? submissionRead.result.counts : undefined;

  const overviewRead = stats.data?.overview.status === "fulfilled" ? stats.data.overview.value : undefined;
  const overviewMessage = !listingAllowed || statsScopeMessage || refreshing || stats.isFetching || stats.isPending
    ? metricsMessage(listingAllowed, overviewRead)
    : overviewRead?.result ? undefined : overviewRead?.message ?? "统计暂不可用";
  const overview = !overviewMessage ? overviewRead?.result : undefined;

  const orderAmountRead = stats.data?.orderAmount.status === "fulfilled" ? stats.data.orderAmount.value : undefined;
  const orderAmountMessage = !ordersAllowed ? "当前身份无查看订单权限"
    : statsScopeMessage || refreshing || stats.isFetching || stats.isPending ? metricsMessage(ordersAllowed, orderAmountRead)
    : orderAmountRead?.result ? undefined : orderAmountRead?.message ?? "已保存订单金额暂不可用";

  function readState(allowed: boolean, fetching: boolean, error: unknown) {
    if (refreshing) return "正在刷新经营事实…";
    if (!allowed) return "当前身份无查看权限";
    if (!valid) return tooLarge ? "范围较大，请按店铺筛选" : "所选范围暂无店铺";
    if (fetching) return "正在读取经营事实…";
    return error ? cockpitErrorText(error) : undefined;
  }
  const matrixState = readState(access.storesRead, matrix.isFetching, matrix.error);
  const alertState = readState(access.alertsRead, alerts.isFetching, alerts.error);
  const adviceState = readState(access.adviceRead, advice.isFetching, advice.error);
  const matrixHref = !refreshing && access.storesRead && valid ? "/workbench/overview/stores?" + query : undefined;
  const ruleParams = new URLSearchParams(period);
  if (narrowed && selected.length === 1) ruleParams.set("storeId", selected[0].id);
  const broaderRules = narrowed && selected.length > 1;
  const ruleLinkLabel = broaderRules ? "查看期间全部" : "查看全部";
  const alertLink = !refreshing && access.alertsRead && valid ? { href: "/workbench/overview/alerts?" + ruleParams, label: ruleLinkLabel } : undefined;
  const adviceLink = !refreshing && access.adviceRead && valid ? { href: "/workbench/overview/advice?" + ruleParams, label: ruleLinkLabel } : undefined;

  function actionFor(rule: Rule) {
    if (refreshing) return undefined;
    return (rule.actionPath === "/workbench/overview/goals" ? access.goalsRead : access.storesRead)
      ? rule.actionPath : undefined;
  }

  const filters = <fieldset className={styles.filters} disabled={refreshing}>
    <legend className="sr-only">经营数据范围</legend>
    <div className={`${styles.filterField} ${styles.dateFilter}`}>
      <span id="cockpit-period-label">统计周期</span>
      <div className={styles.periods} role="group" aria-labelledby="cockpit-period-label">
        {periods.map(([length, label]) => <Button key={length} type="button" variant={days === length ? "default" : "ghost"}
          size="sm" aria-pressed={days === length} onClick={() => setDays(length)}>{label}</Button>)}
      </div>
    </div>
    <label className={styles.filterField}>平台
      <Select value={platform} onChange={e => { setPlatform(e.target.value); setRegion(""); setStore(""); }}>
        <option value="">全部平台</option>
        {[...new Set(capabilities.stores.map(s => s.platform))].map(value => <option key={value} value={value}>{value.toUpperCase()}</option>)}
      </Select>
    </label>
    <label className={styles.filterField}>站点
      <Select value={region} onChange={e => { setRegion(e.target.value); setStore(""); }}>
        <option value="">全部站点</option>
        {[...new Set(platformStores.map(s => s.region))].map(value => <option key={value} value={value}>{value}</option>)}
      </Select>
    </label>
    <label className={styles.filterField}>店铺
      <Select value={store} onChange={e => setStore(e.target.value)}>
        <option value="">全部店铺</option>
        {regionStores.map(s => <option key={s.id} value={s.id}>{s.name}</option>)}
      </Select>
    </label>
    <Button size="sm" onClick={() => void client.invalidateQueries({ queryKey: key })}>
      {refreshing ? "刷新中…" : "刷新"}
    </Button>
  </fieldset>;
  return <OverviewPanels
    filters={filters}
    message={refreshing ? "正在刷新经营事实…" : undefined}
    activeStores={refreshing ? undefined : selected.filter(s => s.status === "active").length}
    listingCounts={!listingMessage && listingRead?.result?.status === "complete" ? listingRead.result.counts : undefined}
    taskCounts={!taskMessage && taskRead?.result?.status === "complete" ? taskRead.result.counts : undefined}
    listingMessage={listingMessage}
    taskMessage={taskMessage}
    periodLabel={periods.find(([length]) => length === days)?.[1]}
    submissionOverview={overview}
    submissionOverviewMessage={overviewMessage}
    storeOrderAmount={<>{(selectedPlatform==="walmart"||selectedPlatform==="tiktokshop"||selectedPlatform==="temu"||selectedPlatform==="shein"&&showOrderAmount&&!!orderAmountRead?.result)&&ordersAllowed&&<StoreOrderSync platform={selectedPlatform} visible={selectedPlatform!=="shein"||!orderAmountMessage} key={JSON.stringify([scope.organizationId,scope.userId,store])} scope={scope} storeId={store} startDate={period.startDate} endDate={period.endDate} permissions={permissions??[]}/ >}{supplyStore && ordersAllowed && <SheinSupplyOrders key={supplyStore} scope={scope} storeId={supplyStore} startDate={period.startDate} endDate={period.endDate} onApplicable={setSupplyApplicableStore}/ >}{showOrderAmount && <SavedOrderAmounts platform={selectedPlatform} data={!orderAmountMessage ? orderAmountRead?.result : undefined} message={orderAmountMessage} />}</>}
    storeSubmission={countOwner
      ? <PublicationCounts platform={countOwner === "temu-create" ? "temu" : "shein"} counts={publicationCounts} message={publicationMessage} />
      : submissionOwner ? <StoreSubmissionRate owner={submissionOwner} counts={submissionCounts} message={submissionMessage} /> : undefined}
    platforms={refreshing ? undefined : [...new Set(selected.map(s => s.platform))].sort()}
    matrix={matrixState ? undefined : matrix.data}
    matrixState={matrixState}
    matrixHref={matrixHref}
    rowHref={id => "/workbench/overview/stores?" + new URLSearchParams({ ...period, storeId: id })}
    alerts={<RuleList data={alertState ? undefined : alerts.data} state={alertState} mode="alerts" actionFor={actionFor} />}
    advice={<RuleList data={adviceState ? undefined : advice.data} state={adviceState} mode="advice" actionFor={actionFor} />}
    alertSummary={alertState ? undefined : alerts.data?.summary}
    alertLink={alertLink}
    adviceLink={adviceLink}
  />;
}

function RuleList({ data, state, mode, actionFor }: {
  data?: Rules; state?: string; mode: "alerts" | "advice"; actionFor: (rule: Rule) => string | undefined;
}) {
  if (state) return <p className={styles.empty}>{state}</p>;
  return <>
    {data?.goalUnavailable && <p className={styles.empty}>企业当前目标或关联店铺不可访问，目标评判暂不可用。</p>}
    {data?.rules.length ? <ul className={styles.list}>{data.rules.slice(0, 3).map(rule => {
      const href = actionFor(rule);
      const tone = rule.level === "critical" ? "danger" : rule.level === "attention" ? "warning" : "info";
      return <li className={`${styles.item} ${styles.ruleItem}`} key={rule.id}>
        <span className={styles.mark} data-tone={tone} aria-hidden="true">●</span>
        <div><strong>{rule.title}</strong><p>{mode === "alerts" ? rule.reason : rule.advice}</p></div>
        {href && <Button asChild variant="outline" size="sm"><Link href={href} aria-label={`${rule.title} · ${rule.actionLabel}`} prefetch={false}>查看</Link></Button>}
      </li>;
    })}</ul> : data && !data.goalUnavailable && <p className={styles.empty}>
      {mode === "alerts" ? "当前范围暂无规则预警" : "当前范围暂无人工处理建议"}
    </p>}
  </>;
}

function SubmissionOverviewPanel({ data, message }: { data?: SubmissionOverview; message?: string }) {
  const labels = [
    ["walmart", "Walmart US", "Feed 提交尝试", "已受理", "明确拒绝", "结果未知"],
    ["tiktokshop", "TikTok Shop US", "全球商品发布到美国站的最后一步", "已提交审核", "明确失败", "结果未知"],
    ["shein", "SHEIN US", "正式商品发布尝试", "已确认提交", "明确失败", "结果待核实"],
    ["temu", "Temu", "正式商品创建尝试 · 多站点只计一次", "已确认创建", "明确失败", "结果待核实"],
  ] as const;
  return <Panel title="提交与创建概览" detail="当前企业内本人可读 · 按原尝试日期统计">
    <p className={styles.panelNote}>各平台阶段分别展示，仅合计待核实操作次数，不代表商品数或上架结果。</p>
    {message ? <p className={styles.empty} role="status">{message}</p> : <div className={styles.tableWrap} tabIndex={0} role="region" aria-label="各平台提交与创建数量">
      <table>
        <thead><tr><th scope="col">平台 / 统计对象</th><th scope="col">已确认结果</th><th scope="col">明确失败</th><th scope="col">待核实</th></tr></thead>
        <tbody>{labels.map(([platform, title, unit, confirmed, rejected, unknown]) => {
          const row = data?.rows?.find(item => item.platform === platform);
          const counts = row?.status === "complete" ? row.counts : undefined;
          const state = row?.status === "empty" ? "所选范围无适用店铺"
            : row?.status === "limited" ? "记录较多，请缩小日期或店铺范围" : "统计暂不可用";
          return <tr key={platform}>
            <th scope="row">{title}<small className={styles.platformUnit}>{unit}{row?.stores ? ` · ${row.stores} 家店铺` : ""}</small></th>
            {counts ? <>
              <td><span>{confirmed}</span><strong className={styles.platformCount}>{counts.confirmed}</strong></td>
              <td>{"rejected" in counts ? <><span>{rejected}</span><strong className={styles.platformCount}>{String(counts.rejected)}</strong></> : "口径未覆盖"}</td>
              <td><span>{unknown}</span><strong className={styles.platformCount}>{counts.unknown}</strong></td>
            </> : <><td colSpan={platform === "shein" || platform === "temu" ? 1 : 3}>{state}</td>
              {(platform === "shein" || platform === "temu") && <><td>口径未覆盖</td><td>{state}</td></>}</>}
          </tr>;
        })}</tbody>
      </table>
    </div>}
    {data?.status === "incomplete" && <p className={styles.panelNote} role="status">统计未完整覆盖，待核实合计暂不可用。{data.excludedStores > 0 ? ` 所选范围有 ${data.excludedStores} 家店铺的统计口径尚未覆盖。` : "请查看各平台读取状态。"}</p>}
  </Panel>;
}

function SavedOrderAmounts({data,message,platform}:{data?:SavedOrderAmountMetrics;message?:string;platform?:string}){
  const coverageMessage=data?.status==="coverage_incomplete" ? {
    no_saved_sync:"尚无已保存订单同步结果，暂不显示金额。",
    sync_incomplete:"订单同步尚未完整完成，暂不显示金额。",
    newer_sync_incomplete:"存在更新的未完成同步，暂不显示此前批次金额。",
    range_not_covered:"原同步范围未覆盖所选完整日期，暂不显示金额。",
  }[data.reason] : undefined;
  const timeText=(value:string)=>new Date(value).toLocaleString("zh-CN",{timeZone:"Asia/Shanghai",hour12:false});
  return <Panel title="已保存订单商品金额（原币）" detail={platform==="temu"?"Temu US · 本土 / 半托管 · 按父订单创建时间 · UTC+8 完整日":platform==="tiktokshop"?"TikTok Shop US · 按订单创建时间 · UTC+8 完整日":platform==="walmart"?"Walmart US · 按 orderDate · UTC+8 完整日":"按平台订单列表时间 · UTC+8 完整日"}>
    {message ? <p className={styles.empty} role="status">{message}</p>
      : data?.status==="complete" ? data.matchedOrderCount===0 ? <p className={styles.empty}>所选期间暂无已保存订单。</p>
        : <><dl className={`${styles.publicationCounts} ${styles.orderAmounts}`} aria-label="各原币订单商品金额">
          {data.amounts.map(item=><div key={item.currency}><dt>{item.currency}</dt><dd>{item.amount}</dd><small>{item.orderCount} 笔订单</small></div>)}
        </dl><p className={styles.panelNote}>已匹配 {data.matchedOrderCount} 笔订单，按订单去重，各币种分别展示。</p></>
      : data?.status==="missing_fields" ? <p className={styles.empty} role="status">已匹配 {data.matchedOrderCount} 笔订单；缺金额 {data.missing.amountCount} 笔，缺币种 {data.missing.currencyCount} 笔，列表时间不明 {data.missing.unknownTimeCount} 笔。字段不完整，暂不显示金额。</p>
      : <p className={styles.empty} role="status">{coverageMessage ?? (data?.status==="limited" ? "记录较多，请缩小日期范围后再查看金额。" : "已保存订单金额暂不可用")}</p>}
    {!message&&data?.source&&<p className={styles.panelNote}>
      {data.source.range&&<>原同步范围：{timeText(data.source.range.start)} 至 {timeText(data.source.range.end)}（UTC+8）。</>}
      {data.source.observedAt&&<> 取得时间：{timeText(data.source.observedAt)}（UTC+8）。</>}
    </p>}
    <p className={styles.panelNote}>{platform==="temu"?"按父订单号去重，累计原商品促销总价；子单、数量、包裹和站点不重复计价。按原币精确计算，不含税运费，不代表 GMV、实际付款或结算。":platform==="tiktokshop"?"按订单 ID 去重，累计已保存的原商品小计，包含原订单状态；不再扣减折扣或按数量、商品行、包裹重复计算。不含税费、运费及供货成本，不推断实际付款或净成交，不做汇率换算。":platform==="walmart"?"按 purchaseOrderId 去重，拆分 PO 分别计数。累计原 PRODUCT 费用，不再乘订单行数量；缺金额项也包括费用待核实。完整统计须覆盖卖家自发货、WFS及3PL，不含税费、运费或供货成本，不推断支付或净成交，不做汇率换算。":"仅已保存订单的商品金额，包含原保存订单状态；非支付或结算金额，不含供货成本，不做汇率换算。"}</p>
  </Panel>;
}

function PublicationCounts({ platform, counts, message }: {
  platform: "shein" | "temu";
  counts?: { confirmed: number; unknown: number };
  message?: string;
}) {
  const title = platform === "temu" ? "Temu 商品创建" : "SHEIN US 商品发布";
  const detail = platform === "temu" ? "按正式商品创建的原尝试统计" : "按正式发布的原尝试统计";
  return <Panel title={title} detail={detail}>
    {counts ? <dl className={styles.publicationCounts} aria-live="polite">
      <div><dt>{platform === "temu" ? "已确认创建" : "已确认提交"}</dt><dd>{counts.confirmed}</dd></div>
      <div><dt>结果待核实</dt><dd>{counts.unknown}</dd></div>
    </dl> : <p className={styles.empty} role="status">{message}</p>}
  </Panel>;
}

function StoreSubmissionRate({ owner, counts, message }: {
  owner: "walmart-feed" | "tiktok-publish";
  counts?: { accepted: number; rejected: number; unknown: number };
  message?: string;
}) {
  const denominator = counts ? counts.accepted + counts.rejected : 0;
  const rate = counts && denominator > 0
    ? (100 * counts.accepted / denominator).toFixed(1) + "%"
    : "暂无已确认结果";
  const labels = owner === "walmart-feed"
    ? { title: "Walmart Feed 提交受理率", detail: "按原 Feed 提交尝试统计", accepted: "已受理", rejected: "明确拒绝" }
    : { title: "TikTok Shop US 提交审核率", detail: "按全球商品发布到美国站的原尝试统计", accepted: "已提交审核", rejected: "明确失败" };
  return <Panel title={labels.title} detail={labels.detail}>
    {counts ? <div className={styles.profit} aria-live="polite">
      <strong>{rate}</strong>
      <small>{labels.accepted} {counts.accepted} · {labels.rejected} {counts.rejected} · 结果未知 {counts.unknown}</small>
    </div> : <p className={styles.empty} role="status">{message}</p>}
  </Panel>;
}
function OverviewPanels({ filters, message, activeStores, listingCounts, taskCounts, listingMessage, taskMessage, periodLabel, storeSubmission, storeOrderAmount, submissionOverview, submissionOverviewMessage, platforms, matrix, matrixState, matrixHref, rowHref, alerts, advice, alertSummary, alertLink, adviceLink }: {
  filters?: ReactNode;
  message?: string;
  activeStores?: number;
  listingCounts?: { pending: number; review: number };
  taskCounts?: TaskCounts;
  listingMessage?: string;
  taskMessage?: string;
  periodLabel?: string;
  storeSubmission?: ReactNode;
  storeOrderAmount?: ReactNode;
  submissionOverview?: SubmissionOverview;
  submissionOverviewMessage?: string;
  platforms?: readonly string[];
  matrix?: Matrix;
  matrixState?: string;
  matrixHref?: string;
  rowHref?: (id: string) => string;
  alerts?: ReactNode;
  advice?: ReactNode;
  alertSummary?: Rules["summary"];
  alertLink?: { href: string; label: string };
  adviceLink?: { href: string; label: string };
}) {
  const values = [undefined, activeStores, listingCounts?.pending, listingCounts?.review, submissionOverview?.status === "complete" ? submissionOverview.unknownTotal : undefined];
  const notes = [undefined, undefined, listingMessage ?? (listingCounts && "期间新增刊登资料 · 仍待补全或上传"),
    listingMessage ?? (listingCounts && "期间新增刊登资料 · 仍待人工审核"), submissionOverviewMessage ?? (submissionOverview?.status === "complete" ? "当前企业内本人可读 · 原尝试次数" : "统计未完整覆盖，合计暂不可用")];
  const profit = matrix?.summaryComplete && matrix.total > 0 ? moneyText(matrix.summary.netProfit) : undefined;
  const profitNote = matrix ? profit ? "人工收入与成本 · 完整覆盖所选店铺"
    : "待完整数据，未按部分录入推定完整利润" : matrixState ?? message ?? "待完整数据";
  const shortcuts = [
    ["商品采集", "供应市场", "/workbench/supply", "info"],
    ["AI 工作台", "执行与审核", "/workbench/ai", "accent"],
    ["经营预警", "查看判断依据", alertLink?.href, "warning"],
    ["经营建议", "核查与人工处理", adviceLink?.href, "success"],
    ["店铺中心", "店铺与商品", "/workbench/store-center", "info"],
    ["套餐与权益", "资源使用", "/workbench/plans", "accent"],
  ] as const;
  return <section className={`console-page ${styles.page} ${theme.palette}`} aria-labelledby="cockpit-home">
    <div className={styles.content}>
      <div className={styles.heroGrid}>
        <header className={styles.hero}>
          <div className={styles.heroCopy}>
            <p className={styles.heroLabel}>运营总览 <span lang="en">OPERATIONS OVERVIEW</span></p>
            <h1 id="cockpit-home">经营全局 · 一屏掌握</h1>
            <p>按平台、站点及日期查看店铺经营、商品刊登和任务进度。</p>
            <p className={styles.heroScope}>{activeStores === undefined ? "当前店铺范围待确认" : `${activeStores} 家活跃店铺`}{periodLabel ? ` · ${periodLabel}` : ""}</p>
            <nav className={styles.heroLinks} aria-label="运营总览页内导航">
              <Link href="#cockpit-performance" prefetch={false}>经营表现</Link>
              <Link href="#cockpit-attention" prefetch={false}>经营关注与待办</Link>
              <Link href="#cockpit-store-performance" prefetch={false}>店铺表现</Link>
            </nav>
          </div>
          <CockpitEarth />
        </header>
        <Card className={styles.taskPanel}>
          <header className={styles.taskHeader}><h2>AI 执行与待办</h2><span>店铺任务{periodLabel && ` · ${periodLabel}`}</span></header>
          <div className={styles.taskMetrics}>
            {([["待确认", taskCounts?.WAITING_CONFIRMATION], ["执行中", taskCounts?.RUNNING], ["异常任务", taskCounts?.ERROR], ["已完成", taskCounts?.COMPLETED]] as const).map(([label, count]) => <div className={styles.taskMetric} key={label}>
              <div><h2>{label}</h2></div><strong>{count ?? "—"}</strong>
            </div>)}
          </div>
          <div className={styles.taskList}>
            {([["待处理商品", values[2], notes[2] ?? metrics[2][1]], ["待审核商品", values[3], notes[3] ?? metrics[3][1]], ["待核实操作次数", values[4], notes[4] ?? metrics[4][1]]] as const).map(([label, count, note]) => <div className={styles.taskRow} key={label}>
              <div><h2>{label}</h2><small>{note}</small></div><strong>{count ?? "—"}</strong>
            </div>)}
          </div>
          <footer className={styles.taskFooter}>
            <span>{taskMessage ?? message ?? "按当前日期和店铺范围统计"}</span>
            {taskCounts && <Button asChild variant="outline" size="sm"><Link href="/workbench/ai/tasks" prefetch={false}>查看任务中心</Link></Button>}
          </footer>
        </Card>
      </div>
      {filters}
      {message && <p className={styles.notice} role="status">{message}</p>}

      <div className={styles.heroGrid}>
        <Panel id="cockpit-performance" title="经营表现" detail={periodLabel ? `${periodLabel} · 按当前筛选汇总` : "按当前筛选汇总"}>
          <div className={styles.trend}>
            <div className={styles.profit}><span>净利润</span><strong>{profit ?? "—"}</strong><small>{profitNote}</small></div>
            <p className={styles.chartNote}><strong>日趋势暂未接入</strong><span>经营数据按录入区间保存，无法按天拆分。</span></p>
          </div>
          <div className={styles.performanceMetrics}>
            {metrics.slice(0, 2).map(([title, note, tone], i) => <div className={styles.metric} key={title}>
              <div className={styles.metricTop}><h2>{title}</h2><span className={styles.dot} data-tone={tone} aria-hidden="true" /></div>
              <strong>{values[i] ?? "—"}</strong><small>{note}</small>
            </div>)}
          </div>
          {matrixHref && <Link className={styles.textLink} href={matrixHref} prefetch={false}>查看真实经营明细 →</Link>}
        </Panel>
        <Panel id="cockpit-attention" className={styles.attention} title="经营关注与待办" detail="基于已保存的经营数据" link={alertLink}>
          {alertSummary && <div className={styles.attentionCount}><strong>{alertSummary.total}</strong><span>条经营预警</span></div>}
          <div className={styles.attentionItems} data-has-chart={!!alertSummary?.total}>
            {alerts ?? <p className={styles.empty}>{message}</p>}
            {alertSummary && alertSummary.total > 0 && <div className={styles.attentionChart}>
              <EChart ariaLabel={`异常预警 ${alertSummary.critical} 条，共 ${alertSummary.total} 条预警`} className={styles.attentionRing} option={{
                series: [{ type: "pie", radius: ["77%", "93%"], label: { show: false }, emphasis: { disabled: true }, data: [
                  { value: alertSummary.critical, itemStyle: { color: "#7367f0" } },
                  { value: alertSummary.total - alertSummary.critical, itemStyle: { color: "#8784a266" } },
                ] }],
              }} />
              <div className={styles.attentionChartLabel} aria-hidden="true"><small>异常预警占比</small><strong>{Math.round(alertSummary.critical / alertSummary.total * 100)}%</strong></div>
            </div>}
          </div>
        </Panel>
      </div>

        <Panel id="cockpit-store-performance" title="店铺矩阵" detail={matrix ? `所选期间经营数据 · ${matrix.total} 家店铺` : "按当前筛选查看店铺经营数据"}
          link={matrixHref ? { href: matrixHref, label: "查看全部店铺" } : undefined}>
          {matrix?.rows.length ? <div className={styles.tableWrap} tabIndex={0} role="region" aria-label="店铺表现表">
            <table>
              <thead><tr><th scope="col">店铺</th><th scope="col">平台 / 站点</th><th scope="col">净利润</th><th scope="col">数据状态</th><th scope="col">详情</th></tr></thead>
              <tbody>{matrix.rows.slice(0, 3).map(row => <tr key={row.store.id}>
                <th scope="row"><span className={styles.storeName}><Store size={15} aria-hidden="true" />{row.store.name}</span></th>
                <td>{row.store.platform.toUpperCase()} · {row.store.region}</td>
                <td>{row.complete ? moneyText(row.totals.netProfit) : "待完整数据"}</td>
                <td><span className={styles.storeStatus} data-state={row.state}>{statuses[row.state]}</span></td>
                <td>{rowHref && <Link className={styles.textLink} href={rowHref(row.store.id)} prefetch={false} aria-label={"查看 " + row.store.name}>查看</Link>}</td>
              </tr>)}</tbody>
            </table>
          </div> : <p className={styles.empty}>{matrixState ?? message ?? "当前范围暂无店铺"}</p>}
        </Panel>

      <SubmissionOverviewPanel data={submissionOverview} message={submissionOverviewMessage ?? message} />
      {storeSubmission}
      {storeOrderAmount}
      <div className={styles.heroGrid}>
        <Panel title="执行状态分布" detail="期间创建的本人店铺任务 · 当前状态">
          <CockpitTaskDistribution counts={taskCounts} message={taskMessage ?? message} />
        </Panel>
        <Panel title="待办与经营建议" detail="根据所选日期和店铺查看当前建议" link={adviceLink}>
          {advice ?? <p className={styles.empty}>{message}</p>}
        </Panel>
      </div>
      <div className={styles.heroGrid}>
        <Panel title="平台与来源" detail="当前授权店铺的平台">
          {platforms?.length ? <ul className={styles.list}>{platforms.map(platform =>
            <li className={styles.item} key={platform}><span className={styles.dot} data-tone="success" aria-hidden="true" />
              <strong>{platform.toUpperCase()}</strong><small className={styles.sourceNote}>店铺目录</small>
            </li>)}</ul> : <p className={styles.empty}>{message ?? "当前范围暂无平台来源"}</p>}
        </Panel>
        <Panel title="快捷开始" detail="常用工作入口">
          <ul className={styles.shortcuts}>{shortcuts.map(([title, note, href, tone]) => href && <li key={title}>
            <Link href={href} className={styles.shortcut} prefetch={false}>
              <span className={styles.mark} data-tone={tone} aria-hidden="true">↗</span>
              <span><strong>{title}</strong><small>{note}</small></span>
            </Link>
          </li>)}</ul>
        </Panel>
      </div>

      <Panel title="跨境电商业务链路" detail="从采集到经营反馈">
        <ol className={styles.stages}>{stages.map(([label, note, tone], i) => <li className={styles.item} key={label}>
          <span className={styles.mark} data-tone={tone} aria-hidden="true">{String(i + 1).padStart(2, "0")}</span>
          <div><strong>{label}</strong><p>{note}</p></div>
        </li>)}</ol>
      </Panel>
      <p className={styles.footer}>经营事实以已保存的人工录入为准，店铺范围以当前授权为准。</p>
    </div>
  </section>;
}
