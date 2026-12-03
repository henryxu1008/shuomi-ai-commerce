"use client";

import Link from "next/link";
import { useQuery } from "@tanstack/react-query";
import { useWorkbenchContext } from "@/components/providers/workbench-context-provider";
import { ConsolePage } from "@/components/workbench/console/console-page";
import { Card } from "@/components/ui/card";
import { readApplicationOverview } from "@/lib/api/supply-market";
import { supplyApplicationDestination, supplyApplicationsHref } from "@/lib/workbench/console-navigation";
import { MarketReadError } from "./shared";
import styles from "./supply-overview.module.css";

const steps = [
  { title: "发现货源", detail: "浏览硕米自营、硕米优选和第三方货盘" },
  { title: "筛选商品", detail: "查看商品信息和供货条件" },
  { title: "货盘对接", detail: "按需提交货盘对接申请" },
  { title: "优选合作", detail: "符合条件的自有商品可提交优选申请" },
];

const features = [
  {
    title: "硕米自营", tone: "teal", action: "浏览硕米自营", href: "/workbench/supply/official",
    description: "查看已发布的自营商品，按类目与供货条件筛选。",
  },
  {
    title: "硕米优选", tone: "blue", action: "浏览硕米优选", href: "/workbench/supply/selected",
    description: "浏览通过平台审核的商品，比较供应商和供货信息。",
  },
  {
    title: "货盘集成", tone: "green", action: "查看货盘集成", href: "/workbench/supply/catalogs",
    description: "查看第三方货盘的仓库、服务区域和接入状态，按需申请对接。",
  },
] as const;

export function SupplyOverview({ marketAvailable }: { marketAvailable: boolean }) {
  const context = useWorkbenchContext();
  const scope = context.user && context.effectiveOrganization
    ? { userId: context.user.id, organizationId: context.effectiveOrganization.id }
    : null;
  const checking = context.isLoading || context.isSwitching;
  const permission = context.permissions.includes("workbench.supply-market.read");
  const ready = marketAvailable && !!scope && !checking && !context.selectionRequired
    && !context.error && !context.blockingError && permission;
  const applicationHref = supplyApplicationDestination(context.permissions);
  const canReadApplicationOverview = applicationHref === supplyApplicationsHref;
  const featureCards = [...features, {
    title: "优选申请", tone: "pink", href: applicationHref,
    action: canReadApplicationOverview ? "查看优选申请" : "查看申请进度",
    description: !ready || canReadApplicationOverview
      ? "为符合条件的自有商品提交优选申请，并查看审核进展和结果。"
      : "查看已有优选申请的审核进展。",
  }];
  const summary = useQuery({
    queryKey: ["supply-market", scope?.userId, scope?.organizationId, "application-overview"],
    queryFn: ({ signal }) => readApplicationOverview(scope!, signal),
    enabled: ready && canReadApplicationOverview,
    retry: false,
  });
  const availability = !marketAvailable ? "供应市场暂未开放"
    : checking ? "正在确认当前企业"
    : !scope || context.selectionRequired || context.error || context.blockingError ? "请先确认登录身份与当前企业"
    : "当前身份无权查看供应市场";

  return <ConsolePage
    className={styles.overview}
    title="发现优质货源，连接多元供货渠道"
    description="浏览硕米自营、硕米优选和第三方货盘，按需选品、申请货盘对接或提交优选合作申请。"
    breadcrumbs={[{ label: "供应市场" }]}
  >
    <Card className={styles.flow}>
      <ol aria-label="供应市场使用流程">{steps.map(step => <li key={step.title}>
        <h2>{step.title}</h2>
        <p>{step.detail}</p>
      </li>)}</ol>
    </Card>
    {!ready ? <p className={styles.availability} role="status">{availability}</p> : null}
    <div className={styles.features}>{featureCards.map(feature => <Card
      key={feature.href}
      className={`${styles.feature} ${styles[feature.tone]}`}
    >
      <h2>{feature.title}</h2>
      <p className={styles.copy}>{feature.description}</p>
      {ready ? <Link href={feature.href} prefetch={false}>
        {feature.action} <span aria-hidden="true">→</span>
      </Link> : null}
    </Card>)}</div>
    {ready && canReadApplicationOverview ? <Card className={styles.usage}>
      <h2>优选申请概况</h2>
      {summary.isPending ? <p role="status">正在读取申请概况</p>
        : summary.isError ? <MarketReadError error={summary.error} retry={() => void summary.refetch()} />
        : <dl className={styles.metrics}>{[
          { label: "可申请商品", value: summary.data.eligibleProducts },
          { label: "审核中", value: summary.data.reviewing },
          { label: "需补充资料", value: summary.data.supplementRequired },
          { label: "已通过", value: summary.data.approved },
        ].map(item => <div key={item.label}>
          <dt>{item.label}</dt>
          <dd aria-label={`${item.label}数量`}>{item.value}</dd>
        </div>)}</dl>}
    </Card> : null}
  </ConsolePage>;
}
