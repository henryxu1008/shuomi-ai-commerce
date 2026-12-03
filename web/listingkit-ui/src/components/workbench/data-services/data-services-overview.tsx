"use client";

import Link from "next/link";
import { useWorkbenchContext } from "@/components/providers/workbench-context-provider";
import { Card } from "@/components/ui/card";
import { ConsolePage, ConsoleState } from "@/components/workbench/console/console-page";
import { availableDataServiceEntries } from "@/lib/workbench/console-navigation";
import type { ConsolePrimaryCapabilities } from "@/lib/workbench/console-primary-entry";
import styles from "./data-services-overview.module.css";

const entries = [
  { id: "market", title: "数据市场", description: "了解支持的站点和字段，选择实时采集或申请定制数据集。", action: "浏览数据市场", href: "/workbench/data/market", capability: "dataServicesAvailable", tone: "teal" },
  { id: "api", title: "API 管理", description: "管理 API 密钥与调用额度，查看调用记录和费用。", action: "管理 API", href: "/workbench/data/api", capability: "dataServicesAvailable", tone: "blue" },
  { id: "mine", title: "我的数据", description: "查看已保存的采集结果、定制交付批次和自有商品。", action: "查看我的数据", href: "/workbench/data/mine", capability: "productCollectionsAvailable", tone: "purple" },
] as const;

const steps = [
  { title: "选择数据服务", description: "在数据市场查找所需的数据能力", tone: "teal" },
  { title: "查看字段与价格", description: "确认支持的字段和计费方式；定制规格与报价由专员线下确认", tone: "blue" },
  { title: "获取数据", description: "在数据市场发起采集，或按 API 文档接入业务系统", tone: "green" },
  { title: "保存到我的数据", description: "成功保存的结果可在我的数据中查看、导出和复用", tone: "purple" },
] as const;

export function DataServicesOverview({ capabilities }: { capabilities: Pick<ConsolePrimaryCapabilities, "dataServicesAvailable" | "productCollectionsAvailable"> }) {
  const context = useWorkbenchContext();
  const checking = context.isLoading || context.isSwitching;
  const needsContext = !context.effectiveOrganization || context.selectionRequired || context.error || context.blockingError;
  const available = availableDataServiceEntries({ ...capabilities, permissions: context.permissions });
  return <ConsolePage className={styles.page} breadcrumbs={[{ label: "数据服务" }]}
    title="让数据成为可调用、可管理、可复用的业务资产"
    description="从数据市场选择服务或通过 API 获取数据，在「我的数据」查看已保存的结果。">
    {checking ? <ConsoleState kind="loading" title="正在确认当前企业" /> : needsContext ?
      <ConsoleState kind="unavailable" title="请先确认登录身份与当前企业" /> :
    <div className={styles.content}>
      <div className={styles.entries}>
        {entries.map(entry => {
          const canOpen = available[entry.id];
          const content = <>
            <h2>{entry.title}</h2>
            <p className={styles.description}>{entry.description}</p>
            <span className={styles.action}>{canOpen
              ? <>{entry.action} <span aria-hidden="true">→</span></>
              : capabilities[entry.capability] ? "当前身份无访问权限" : "暂未启用"}</span>
          </>;
          return canOpen
            ? <Link key={entry.href} href={entry.href} prefetch={false} className={styles.entry} data-tone={entry.tone}>{content}</Link>
            : <Card key={entry.href} className={styles.entry} data-tone={entry.tone} data-state="unavailable">{content}</Card>;
        })}
      </div>

      <section className={styles.flow} aria-labelledby="data-services-start">
        <h2 id="data-services-start" className={styles.flowHeading}>如何开始使用</h2>
        <ol className={styles.steps}>
          {steps.map((step, index) => <li key={step.title}><Card className={styles.step} data-tone={step.tone}>
            <span className={styles.number}>{String(index + 1).padStart(2, "0")}</span>
            <h3>{step.title}</h3><p>{step.description}</p>
          </Card></li>)}
        </ol>
      </section>

      <div className={styles.notes}>
        <Card className={`${styles.note} ${styles.dataFlow}`} data-tone="teal">
          <h2>在哪里查看交付</h2>
          <p className={styles.description}>成功保存的采集、API 和定制结果可以在「我的数据」查看。</p>
        </Card>
        <Card className={styles.note} data-tone="purple">
          <h2>调用前查看额度与计费</h2>
          <p className={styles.description}>实时抓取与API按成功保存的数据条数消耗预付资源，支持密钥权限与额度限制；定制费用线下确认。</p>
          <p className={styles.noteFooter}>调用记录与费用明细可在「API 管理」查看</p>
        </Card>
      </div>
    </div>}
  </ConsolePage>;
}
