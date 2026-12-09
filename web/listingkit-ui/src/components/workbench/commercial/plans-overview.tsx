import { ArrowRight, BadgeCheck, ChartNoAxesCombined, Layers, ReceiptText, Wallet } from "lucide-react";
import Link from "next/link";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import type { CommercialOverview } from "@/lib/api/commercial";
import type { CommercialResources } from "@/lib/api/commercial-billing";
import type { getStorageSummary } from "@/lib/api/storage-capacity";
import { formatMicropoints, parseDisplayPoints } from "@/lib/contracts/ai-points";
import { formatStorageCapacity } from "@/lib/utils/format-storage-capacity";
import { EntitlementTime } from "./entitlement-time";
import { walletPath } from "./resource-catalog-display";
import styles from "./plans-overview.module.css";

const entries = [
  { title: "套餐方案", description: "查看店铺服务与按需计费规则。", href: "/workbench/plans/options", icon: Layers, tone: "purple" },
  { title: "我的权益", description: "查看店铺服务期限和企业已购资源。", href: "/workbench/plans/entitlements", icon: BadgeCheck, tone: "blue" },
  { title: "用量明细", description: "按时间查看 AI 点数、数据及店铺使用记录。", href: "/workbench/plans/usage", icon: ChartNoAxesCombined, tone: "purple" },
  { title: "充值中心", description: "为企业钱包充值，按需购买资源。", href: walletPath, icon: Wallet, tone: "amber" },
  { title: "账单与订单", description: "查看企业费用、充值和购买记录。", href: "/workbench/plans/orders", icon: ReceiptText, tone: "green" },
] as const;

type StorageSummary = Awaited<ReturnType<typeof getStorageSummary>>["summary"];
export type PlansStorage =
  | { state: "loading" }
  | { state: "unavailable" }
  | { state: "available"; summary: StorageSummary };

function pointsAmount(value: string) {
  const [whole, fraction] = formatMicropoints(parseDisplayPoints(value)).split(".");
  const integer = BigInt(whole).toLocaleString("zh-CN");
  return fraction ? `${integer}.${fraction} 点` : `${integer} 点`;
}

function wholeAmount(value: bigint, unit: "条" | "期") {
  return `${value.toLocaleString("zh-CN")} ${unit}`;
}

function planBalances(resources: CommercialResources["resources"]) {
  const periods = resources.find(resource => resource.resource_type === "store_renewal_period");
  const points = resources.find(resource => resource.resource_type === "ai_point");
  const data = resources.find(resource => resource.resource_type === "data_row");
  const missing = (resource: CommercialResources["resources"][number] | undefined, label = "余额") =>
    resource?.state === "not_recorded" ? `尚无${label}记录` : "暂不可用";

  return {
    periods: periods?.state === "recorded" ? {
      balance: wholeAmount(BigInt(periods.available), "期"),
      detail: `可分配 · 成员可用 ${wholeAmount(BigInt(periods.allocated), "期")}`,
    } : { balance: missing(periods), detail: "店铺服务续费期数" },
    points: points?.state === "recorded" ? {
      balance: pointsAmount(points.available),
      used: `累计已使用 ${pointsAmount(points.consumed)}`,
    } : { balance: missing(points), used: missing(points, "用量") },
    data: data?.state === "recorded" ? {
      balance: wholeAmount(BigInt(data.available) + BigInt(data.allocated), "条"),
      used: `累计已使用 ${wholeAmount(BigInt(data.consumed), "条")}`,
    } : { balance: missing(data), used: missing(data, "用量") },
  };
}

export function PlansOverview({ data, storage }: { data: CommercialOverview; storage?: PlansStorage }) {
  const stores = data.store_services.state === "available" ? data.store_services.value : undefined;
  const { periods, points, data: dataRows } = planBalances(
    data.resources.state === "available" ? data.resources.value.resources : [],
  );
  const capacity = storage?.state === "available" ? storage.summary : undefined;
  const storageStatus = storage?.state === "loading" ? "正在读取存储容量…" : "暂时无法读取存储容量";
  const storageRemaining = capacity ? formatStorageCapacity(capacity.remaining_bytes) : storageStatus;
  const storageOccupied = capacity && formatStorageCapacity(capacity.occupied_bytes);
  const storageRatio = capacity && capacity.quota_bytes !== "0"
    ? Math.min(1, Number(capacity.occupied_bytes) / Number(capacity.quota_bytes))
    : undefined;

  const metrics = [
    { title: "店铺服务期数", value: periods.balance, detail: periods.detail, tone: "purple" },
    { title: "AI 点数余额", value: points.balance, detail: "企业可用点数 · 不按月清零", tone: "blue" },
    { title: "数据额度", value: dataRows.balance, detail: "企业可用条数 · 含成员可用额度", tone: "amber" },
    ...(storage ? [{
      title: "企业存储剩余容量",
      value: storageRemaining,
      detail: capacity
        ? `总容量 ${formatStorageCapacity(capacity.quota_bytes)} · 为上传、生成等操作暂留 ${formatStorageCapacity(capacity.reserved_bytes)}`
        : "前往「我的权益」查看容量详情。",
      tone: "green",
    }] : []),
  ];

  return (
    <div className={styles.stack}>
      <Card className={`${styles.panel} ${styles.billingPanel}`} role="region" aria-labelledby="plans-billing-model">
        <header>
          <p className={styles.eyebrow}>当前计费方式</p>
          <h2 id="plans-billing-model">{data.base_plan.name} · 按需使用</h2>
          <p className={styles.description}>
            店铺服务每 {data.base_plan.store_period_days} 天为一期，AI 点数和数据额度预付使用。
            {storage ? "企业存储扩容单独计费。" : ""}
          </p>
        </header>
        <dl className={styles.metrics}>
          {metrics.map(({ title, value, detail, tone }) => (
            <div className={styles.metric} key={title} data-tone={tone}>
              <dt>{title}</dt>
              <dd><strong>{value}</strong><small>{detail}</small></dd>
            </div>
          ))}
        </dl>
      </Card>

      <Card className={styles.panel} role="region" aria-labelledby="plans-management">
        <h2 id="plans-management">管理入口</h2>
        <div className={styles.entries}>
          {entries.map(({ title, description, href, icon: Icon, tone }) => (
            <article className={styles.entry} key={href} data-tone={tone}>
              <header>
                <span className={styles.entryIcon}><Icon size={19} aria-hidden="true" /></span>
                <h3>{title}</h3>
              </header>
              <p className={styles.description}>{description}</p>
              <Button asChild size="sm" variant="outline">
                <Link href={href} prefetch={false}>进入{title}<ArrowRight size={14} aria-hidden="true" /></Link>
              </Button>
            </article>
          ))}
        </div>
      </Card>

      <div className={styles.columns}>
        <Card className={styles.panel} role="region" aria-labelledby="plans-usage">
          <header className={styles.sectionActions}>
            <div>
              <h2 id="plans-usage">用量概览</h2>
              <p className={styles.description}>近 30 天用量可在「用量明细」按日期查看。</p>
            </div>
            <Link className={styles.textLink} href="/workbench/plans/usage" prefetch={false}>查看用量明细</Link>
          </header>
          <dl className={styles.rows}>
            <div><dt>AI 点数</dt><dd>{points.used}</dd></div>
            <div><dt>数据服务</dt><dd>{dataRows.used}</dd></div>
            <div>
              <dt>店铺服务</dt>
              <dd>{stores ? <><strong>{stores.active} 家生效中</strong><small>共 {stores.records} 家店铺</small></> : "暂不可用"}</dd>
            </div>
            {storage ? (
              <div>
                <dt>企业存储</dt>
                <dd className={styles.storageUsage}>
                  <span>{capacity ? `已占用 ${storageOccupied}` : storage.state === "loading" ? "读取中" : "暂不可用"}</span>
                  {capacity && storageRatio !== undefined ? (
                    <meter
                      className={styles.storageMeter}
                      aria-label="企业存储占用比例"
                      aria-valuetext={`已占用 ${storageOccupied}，总容量 ${formatStorageCapacity(capacity.quota_bytes)}`}
                      min={0}
                      max={1}
                      value={storageRatio}
                    />
                  ) : null}
                </dd>
              </div>
            ) : null}
          </dl>
        </Card>

        <Card className={styles.panel} role="region" aria-labelledby="plans-reminders">
          <h2 id="plans-reminders">费用与提醒</h2>
          <ul className={styles.rows}>
            <li>
              <div>
                <strong>店铺服务</strong>
                <p>{stores ? `7 天内到期 ${stores.expiring_soon} 家 · 已到期 ${stores.expired} 家` : "暂时无法读取到期情况。"}</p>
              </div>
              <Link className={styles.textLink} href="/workbench/plans/entitlements" prefetch={false}>查看权益</Link>
            </li>
            <li>
              <div><strong>资源补充</strong><p>可按需购买店铺期数、AI 点数或数据额度。</p></div>
              <Link className={styles.textLink} href={walletPath} prefetch={false}>前往充值</Link>
            </li>
          </ul>
          <Link className={styles.textLink} href="/workbench/plans/orders" prefetch={false}>查看账单与订单</Link>
        </Card>
      </div>

      <details className={styles.details}>
        <summary>计费规则与数据时间</summary>
        <p>店铺服务需先连接平台，再开通或续费。企业已购预付资源不按月清零，成员 AI 点数月度上限按 UTC 自然月计算。</p>
        <p>方案与店铺摘要读取于 <EntitlementTime value={data.observed_at} /></p>
        {capacity ? <p>存储容量读取于 <EntitlementTime value={capacity.observed_at} /></p> : null}
      </details>
    </div>
  );
}
