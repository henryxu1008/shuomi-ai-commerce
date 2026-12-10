"use client";

import Link from "next/link";
import { useWorkbenchContext } from "@/components/providers/workbench-context-provider";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { ConsolePage, ConsoleState } from "@/components/workbench/console/console-page";
import overviewStyles from "@/components/workbench/console/primary-overview.module.css";
import { availableDataServiceEntries } from "@/lib/workbench/console-navigation";
import type { ConsolePrimaryCapabilities } from "@/lib/workbench/console-primary-entry";
import styles from "./data-services-overview.module.css";
import landingStyles from "./data-services-landing.module.css";

const entries = [
  { id: "market", title: "数据市场", description: "了解服务支持的站点和字段，选择实时采集或申请定制数据集。", action: "浏览数据市场", href: "/workbench/data/market", capability: "dataServicesAvailable", tone: "blue" },
  { id: "mine", title: "我的数据", description: "管理已保存的采集批次、定制交付批次和自有商品，按需筛选、导出或继续适配。", action: "查看我的数据", href: "/workbench/data/mine", capability: "productCollectionsAvailable", tone: "purple" },
] as const;

const api = {
  id: "api", title: "API 管理", description: "管理密钥与调用额度，查看调用记录和费用。",
  action: "管理 API", href: "/workbench/data/api", capability: "dataServicesAvailable", tone: "teal",
} as const;

const steps = [
  { title: "选择数据服务", description: "在数据市场查找所需的服务，确认支持的站点和数据范围。" },
  { title: "核对字段与计费", description: "核对字段和计费方式。定制规格与报价由专员线下确认。" },
  { title: "配置与调用", description: "在数据市场按权限发起采集，或按 API 文档接入业务系统。" },
  { title: "保存并复用", description: "在「我的数据」查看成功保存的结果，按需导出或继续处理。" },
];

type DataEntry = typeof entries[number] | typeof api;
type Capabilities = Pick<ConsolePrimaryCapabilities, "dataServicesAvailable" | "productCollectionsAvailable">;

function DataEntryCard({ entry, canOpen, mounted }: { entry: DataEntry; canOpen: boolean; mounted?: boolean }) {
  return (
    <Card className={`${styles.entry} ${landingStyles.entry}`} data-tone={entry.tone}>
      <h2 id={"data-services-entry-" + entry.id}>{entry.title}</h2>
      <p>{entry.description}</p>
      {canOpen ? (
        <Button asChild variant="outline" className={landingStyles.action}>
          <Link href={entry.href} prefetch={false}>{entry.action}</Link>
        </Button>
      ) : <span className={landingStyles.unavailable}>{mounted ? "当前身份无访问权限" : "暂未启用"}</span>}
    </Card>
  );
}

export function DataServicesOverview({ capabilities }: { capabilities: Capabilities }) {
  const context = useWorkbenchContext();
  const checking = context.isLoading || context.isSwitching;
  const needsContext = !context.effectiveOrganization || context.selectionRequired || context.error || context.blockingError;
  const available = availableDataServiceEntries({ ...capabilities, permissions: context.permissions });

  return (
    <ConsolePage
      className={`${styles.page} ${overviewStyles.alignedPage} ${landingStyles.page}`}
      breadcrumbs={[{ label: "数据服务" }]}
      title="让数据成为可调用、可管理、可复用的业务资产"
      description="从数据市场选择服务或通过 API 获取数据，在「我的数据」查看已保存的结果。"
      layout="overview"
    >
      {checking ? <ConsoleState kind="loading" title="正在确认当前企业" /> : needsContext ? (
        <ConsoleState kind="unavailable" title="请先确认登录身份与当前企业" />
      ) : (
        <div className={landingStyles.content}>
          <div className={landingStyles.entryArea}>
            <nav className={landingStyles.primaryEntries} aria-label="数据服务主要入口">
              {entries.map(entry => (
                <DataEntryCard key={entry.id} entry={entry} canOpen={available[entry.id]} mounted={capabilities[entry.capability]} />
              ))}
            </nav>
            <section className={landingStyles.api} aria-labelledby="data-services-entry-api">
              <DataEntryCard entry={api} canOpen={available.api} mounted={capabilities[api.capability]} />
            </section>
          </div>

          <section className={landingStyles.guide} aria-labelledby="data-services-start">
            <h2 id="data-services-start">如何开始使用</h2>
            <ol className={landingStyles.steps} role="list">
              {steps.map((step, index) => (
                <li key={step.title}>
                  <div>
                    <span aria-hidden="true">{String(index + 1).padStart(2, "0")}</span>
                    <h3>{step.title}</h3>
                  </div>
                  <p>{step.description}</p>
                </li>
              ))}
            </ol>
          </section>

          <div className={landingStyles.notes}>
            <Card className={landingStyles.note}>
              <h2>数据服务如何协同</h2>
              <dl>
                <div><dt>获取数据</dt><dd>从数据市场查看服务范围，按支持的方式采集或调用。</dd></div>
                <div><dt>查看交付</dt><dd>在「我的数据」核对保存的采集、API 和定制结果。</dd></div>
              </dl>
            </Card>
            <Card className={landingStyles.note}>
              <h2>调用前明确计费与权限</h2>
              <dl>
                <div><dt>计费方式</dt><dd>实时抓取与 API 按成功保存的数据条数消耗预付资源。定制费用由专员确认。</dd></div>
                <div><dt>密钥和账单</dt><dd>在「API 管理」核对密钥权限、调用额度与费用明细，避免公开密钥。</dd></div>
              </dl>
            </Card>
          </div>
        </div>
      )}
    </ConsolePage>
  );
}
