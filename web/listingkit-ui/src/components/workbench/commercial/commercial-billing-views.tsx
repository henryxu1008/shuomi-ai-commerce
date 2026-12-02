"use client";

import Link from "next/link";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import type { CommercialOrder, CommercialOrderPage, CommercialOrderSummary, CommercialWallet, CommercialWalletEntryPage } from "@/lib/api/commercial-billing";
import { ConsoleState } from "../console/console-page";
import styles from "./commercial.module.css";
import subpageStyles from "./commercial-subpages.module.css";
import { WalletTopUpEntry } from "./wallet-topup";
import { ResourcePurchaseAnchor } from "./resource-purchase-anchor";
import { walletBalanceId } from "./resource-catalog-display";

const entryLabels: Record<string, string> = { TOP_UP_CREDIT: "钱包充值", PURCHASE_RESERVE: "资源购买预留", PURCHASE_COMMIT: "资源购买", PURCHASE_RELEASE: "购买释放", REFUND_RESERVE: "退款冻结", REFUND_CONFIRM: "退款确认", REFUND_RELEASE: "退款冻结释放", REFUND_REVERSAL: "退款冲正", CHARGEBACK_REVERSAL: "拒付冲正", DEBT_REPAYMENT: "欠款偿还" };
const orderKindLabels: Record<CommercialOrder["kind"], string> = { WALLET_TOP_UP: "钱包充值", RESOURCE_PURCHASE: "资源购买", STORAGE_CAPACITY_PURCHASE:"存储扩容" };
const orderStatusLabels: Record<CommercialOrder["status"], string> = { PENDING: "待处理", FUNDS_RESERVED: "资金已预留", FULFILLING: "履约中", FULFILLED: "已完成", CANCELLED: "已取消", RECONCILIATION_REQUIRED: "待核对" };
const orderProductLabels: Record<CommercialOrder["items"][number]["product_kind"], string> = {
  STORE_RENEWAL_PERIOD: "店铺服务",
  AI_POINT: "AI 点数",
  DATA_ROW: "数据资源",
  STORAGE_CAPACITY_PACK: "企业存储扩容",
};
const orderFailureLabels: Record<NonNullable<CommercialOrder["failure_code"]>, string> = {
  INSUFFICIENT_FUNDS: "企业钱包余额不足",
  RESOURCE_GRANT_REJECTED: "资源未能发放",
};

function minorAmount(minor: string, currency = "CNY") {
  const value = BigInt(minor);
  const negative = value < 0;
  const absolute = negative ? -value : value;
  const major = (absolute / BigInt(100)).toLocaleString("zh-CN");
  const cents = (absolute % BigInt(100)).toString().padStart(2, "0");
  return `${negative ? "−" : ""}${currency === "CNY" ? "¥" : `${currency} `}${major}.${cents}`;
}

function timeLabel(value: string) {
  return new Intl.DateTimeFormat("zh-CN", { dateStyle: "medium", timeStyle: "short", timeZone: "Asia/Shanghai" }).format(new Date(value));
}

function shanghaiDayBoundary(value: string, dayOffset = 0) {
  const [year, month, day] = value.split("-").map(Number);
  return new Date(Date.UTC(year, month - 1, day + dayOffset, -8)).toISOString();
}

function Panel({ title, children, className = "" }: { title: string; children: React.ReactNode; className?: string }) {
  return <Card role="region" aria-label={title} className={`${subpageStyles.panel} ${className}`}>
    <h2 className={subpageStyles.title}>{title}</h2>
    {children}
  </Card>;
}

function Stat({ label, value, tone = "teal" }: { label: string; value: string; tone?: "blue" | "teal" | "purple" }) {
  return <Card className={`${subpageStyles.tile} ${styles[tone]}`}>
    <h3>{label}</h3>
    <strong className={subpageStyles.figure}>{value}</strong>
  </Card>;
}

export function WalletView({
  wallet, walletState, entries, entriesState, onNext, userId, organizationName, permissions, purchase,
}: {
  wallet?: CommercialWallet;
  walletState?: React.ReactNode;
  entries?: CommercialWalletEntryPage;
  entriesState?: React.ReactNode;
  onNext: () => void;
  userId: string;
  organizationName: string;
  permissions: string[];
  purchase: React.ReactNode;
}) {
  return (
    <div className={styles.walletPage}>
      <ResourcePurchaseAnchor id={walletBalanceId}>
      {wallet ? (
      <Card role="region" aria-labelledby="wallet-balance-title" className={`${subpageStyles.panel} ${styles.walletHero}`}>
        <div>
          <h2 id="wallet-balance-title">企业钱包可用余额</h2>
          <strong className={styles.walletBalance}>{minorAmount(wallet.available_minor, wallet.currency)}</strong>
          <p className={styles.subtle}>可用于购买店铺服务、AI 点数和数据资源。</p>
        </div>
        <dl className={styles.walletTotals}>
          <div><dt>累计充值</dt><dd>{minorAmount(wallet.lifetime_topup_minor, wallet.currency)}</dd></div>
          <div><dt>累计支出</dt><dd>{minorAmount(wallet.lifetime_spend_minor, wallet.currency)}</dd></div>
        </dl>
        <WalletTopUpEntry
          userId={userId}
          organizationId={wallet.organization_id}
          organizationName={organizationName}
          permissions={permissions}
        />
        <div className={styles.walletMeta}>
          <dl className={styles.walletFacts}>
            <div><dt>预留金额</dt><dd>{minorAmount(wallet.reserved_minor, wallet.currency)}</dd></div>
            <div><dt>待偿欠款</dt><dd>{minorAmount(wallet.debt_minor, wallet.currency)}</dd></div>
          </dl>
          <p>数据截至 {timeLabel(wallet.observed_at)}</p>
        </div>
      </Card>
      ) : walletState}
      </ResourcePurchaseAnchor>
      <section className={styles.walletPurchase} aria-labelledby="wallet-purchase">
        <h2 id="wallet-purchase" className={subpageStyles.title}>使用充值余额</h2>
        {purchase}
      </section>
      <div className={styles.walletHistory}>
        <Panel title="钱包流水" className={styles.billingPanel}>
          <p className={styles.subtle}>查看企业钱包的充值、支出及其他变动。</p>
          {!entries ? entriesState : entries.items.length === 0 ? (
            <p className={styles.walletEmpty}>暂无钱包流水</p>
          ) : (
            <div className={styles.billingTableWrap} role="region" aria-label="钱包流水明细" tabIndex={0}>
              <table className={styles.walletTable}>
                <caption className="sr-only">企业钱包流水</caption>
                <thead>
                  <tr><th scope="col">时间</th><th scope="col">类型</th><th scope="col">金额变动</th><th scope="col">变动后余额</th><th scope="col">关联订单</th></tr>
                </thead>
                <tbody>
                  {entries.items.map(row => (
                    <tr key={row.entry_id}>
                      <td>{timeLabel(row.occurred_at)}</td>
                      <td>{entryLabels[row.entry_type] ?? "其他变动"}</td>
                      <td>
                        <span>可用 {minorAmount(row.available_delta_minor, row.currency)}</span>
                        {row.reserved_delta_minor !== "0" ? <small>预留 {minorAmount(row.reserved_delta_minor, row.currency)}</small> : null}
                        {row.debt_delta_minor !== "0" ? <small>欠款 {minorAmount(row.debt_delta_minor, row.currency)}</small> : null}
                      </td>
                      <td>{minorAmount(row.available_after_minor, row.currency)}</td>
                      <td>{row.order_id ? <Link href={`/workbench/plans/orders/${encodeURIComponent(row.order_id)}`} aria-label={`查看订单 ${row.order_id}`} prefetch={false}>查看订单</Link> : "—"}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          {entries?.next_cursor ? (
            <div className={styles.pagination}>
              <span>当前页 {entries.items.length} 条</span>
              <Button variant="outline" size="sm" onClick={onNext}>下一页流水</Button>
            </div>
          ) : null}
        </Panel>
        <Panel title="充值与购买说明" className={styles.walletGuide}>
          <ul className={styles.walletRules}>
            <li>有欠款时，充值金额优先用于还款；支付手续费由平台承担。</li>
            <li>充值后可另行购买资源，套餐不会自动开通。</li>
            <li>关闭付款页面不会取消订单。</li>
            <li>请到订单详情查看付款和入账结果。</li>
          </ul>
          <div className={styles.walletGuideAction}>
            <Button asChild variant="outline" size="sm"><Link href="/workbench/plans/orders" prefetch={false}>查看账单与订单</Link></Button>
          </div>
        </Panel>
      </div>
    </div>
  );
}

export type OrderFilterForm = {query:string;kind:string;status:string;from:string;until:string};
export function OrdersView({ summary, page, form, onFormChange, onFilter, onNext }: { summary: CommercialOrderSummary; page: CommercialOrderPage; form:OrderFilterForm; onFormChange:(form:OrderFilterForm)=>void; onFilter: (filters: OrderFilterForm) => void; onNext: () => void }) {
  const {query,kind,status,from,until}=form;
  const setQuery=(query:string)=>onFormChange({...form,query});
  const setKind=(kind:string)=>onFormChange({...form,kind});
  const setStatus=(status:string)=>onFormChange({...form,status});
  const setFrom=(from:string)=>onFormChange({...form,from});
  const setUntil=(until:string)=>onFormChange({...form,until});
  const submit = (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const fromISO = from ? shanghaiDayBoundary(from) : "";
    const untilISO = until ? shanghaiDayBoundary(until, 1) : "";
    onFilter({ query: query.trim(), kind, status, from: fromISO, until: untilISO });
  };
  return <div className={subpageStyles.stack}>
    <section className={subpageStyles.section} aria-labelledby="order-spend-title">
      <div className={subpageStyles.sectionHeader}>
        <h2 className={subpageStyles.title} id="order-spend-title">支出概览</h2>
        <p className={subpageStyles.muted}>{timeLabel(summary.from)} – {timeLabel(summary.until)}（UTC+8）</p>
      </div>
      <div className={styles.billingStats}>
        <Stat label="近 30 天支出" value={minorAmount(summary.spend_minor, summary.currency)} />
        <Stat tone="blue" label="店铺服务" value={minorAmount(summary.store_renewal_spend_minor, summary.currency)} />
        <Stat label="AI 点数" value={minorAmount(summary.ai_point_spend_minor, summary.currency)} />
        <Stat tone="purple" label="数据资源" value={minorAmount(summary.data_row_spend_minor, summary.currency)} />
      </div>
    </section>
    <Panel title="订单记录" className={styles.billingPanel}>
      <form aria-label="订单筛选" className={styles.billingFilters} onSubmit={submit}>
        <label>搜索订单<input aria-label="搜索订单" maxLength={128} value={query} onChange={event => setQuery(event.target.value)} placeholder="订单号或内容" /></label>
        <label>开始日期<input aria-label="开始日期" type="date" value={from} onChange={event => setFrom(event.target.value)} /></label>
        <label>结束日期<input aria-label="结束日期" type="date" value={until} onChange={event => setUntil(event.target.value)} /></label>
        <label>订单类型<select aria-label="订单类型" value={kind} onChange={event => setKind(event.target.value)}><option value="">全部类型</option><option value="RESOURCE_PURCHASE">资源购买</option><option value="STORAGE_CAPACITY_PURCHASE">存储扩容</option><option value="WALLET_TOP_UP">钱包充值</option></select></label>
        <label>订单状态<select aria-label="订单状态" value={status} onChange={event => setStatus(event.target.value)}><option value="">全部状态</option>{Object.entries(orderStatusLabels).map(([value, label]) => <option key={value} value={value}>{label}</option>)}</select></label>
        <div className={styles.actions}>
          <Button type="submit">筛选</Button>
          <Button type="button" variant="outline" onClick={() => { const empty={query:"",kind:"",status:"",from:"",until:""};onFormChange(empty);onFilter(empty); }}>重置</Button>
        </div>
      </form>
      {page.items.length === 0 ? (
        <ConsoleState kind="empty" title="没有匹配的订单">调整搜索或筛选条件后重试。</ConsoleState>
      ) : (
        <div className={styles.billingTableWrap} role="region" aria-label="订单列表" tabIndex={0}>
          <table className={styles.billingTable}>
            <caption className="sr-only">企业账单与订单</caption>
            <thead><tr>{["时间", "类型", "内容", "金额", "状态", "详情"].map(label => <th key={label} scope="col">{label}</th>)}</tr></thead>
            <tbody>{page.items.map(order => (
              <tr key={order.order_id}>
                <td>{timeLabel(order.created_at)}</td>
                <td>{orderKindLabels[order.kind]}</td>
                <td className="break-words">{order.description}</td>
                <td>{minorAmount(order.total_minor, order.currency)}</td>
                <td>{orderStatusLabels[order.status]}</td>
                <td><Button asChild variant="outline" size="sm"><Link href={`/workbench/plans/orders/${encodeURIComponent(order.order_id)}`} prefetch={false}>详情</Link></Button></td>
              </tr>
            ))}</tbody>
          </table>
        </div>
      )}
      <div className={styles.pagination}><span>显示 {page.items.length} 条 · 每页最多 50 条</span>{page.next_cursor ? <Button variant="outline" onClick={onNext}>下一页</Button> : null}</div>
      <p className={subpageStyles.muted} role="note">导出、发票管理和退款暂未开放。</p>
    </Panel>
  </div>;
}

export function OrderDetailView({ order }: { order: CommercialOrder }) {
  return <div className={subpageStyles.stack}>
    <Panel title="订单信息">
      <dl className={styles.orderFacts}>
        <div><dt>订单编号</dt><dd>{order.order_id}</dd></div>
        <div><dt>类型</dt><dd>{orderKindLabels[order.kind]}</dd></div>
        <div><dt>状态</dt><dd>{orderStatusLabels[order.status]}</dd></div>
        <div><dt>金额</dt><dd>{minorAmount(order.total_minor, order.currency)}</dd></div>
        <div><dt>创建时间</dt><dd>{timeLabel(order.created_at)}</dd></div>
        <div><dt>更新时间</dt><dd>{timeLabel(order.updated_at)}</dd></div>
        <div><dt>说明</dt><dd>{order.description}</dd></div>
        {order.failure_code ? <div><dt>失败原因</dt><dd>{orderFailureLabels[order.failure_code]}</dd></div> : null}
      </dl>
    </Panel>
    <Panel title="订单项目">
      {order.items.length === 0 ? <p className={subpageStyles.muted}>暂无订单项目明细。</p> : (
        <div className={styles.billingTableWrap}>
          <table className={styles.orderItemsTable}>
            <caption className="sr-only">订单项目明细</caption>
            <thead><tr><th scope="col">资源类型</th><th scope="col">数量</th><th scope="col">金额</th></tr></thead>
            <tbody>{order.items.map(item => (
              <tr key={item.order_item_id}>
                <td>{orderProductLabels[item.product_kind]}</td>
                <td>{item.resource_quantity}</td>
                <td>{minorAmount(item.amount_minor, order.currency)}</td>
              </tr>
            ))}</tbody>
          </table>
        </div>
      )}
    </Panel>
    <Button className="justify-self-start" asChild variant="outline"><Link href="/workbench/plans/orders" prefetch={false}>返回账单与订单</Link></Button>
  </div>;
}
