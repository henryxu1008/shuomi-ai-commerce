"use client";

import Link from "next/link";
import { ClipboardList, Package, ShoppingCart, Store, Truck } from "lucide-react";
import { useWorkbenchContext } from "@/components/providers/workbench-context-provider";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import type { FulfillmentScope } from "@/lib/api/fulfillment";
import { availableStoreCenterEntries, type StoreCenterEntryId } from "@/lib/workbench/console-navigation";
import styles from "../data-services/data-services-overview.module.css";
import { useFulfillmentEntryCapability } from "../fulfillment/fulfillment-navigation";
import { ConsolePage, ConsoleState } from "./console-page";
import overviewStyles from "./primary-overview.module.css";
import storeStyles from "./store-center-entry.module.css";

const entryDetails = {
  stores: { icon: Store, description: "绑定和授权店铺，查看站点、服务与连接状态。", action: "管理我的店铺", topics: ["店铺授权", "服务状态"] },
  listing: { icon: ClipboardList, description: "准备刊登资料、处理缺项，查看商品发布进度。", action: "进入刊登管理", topics: ["刊登准备", "资料补全"] },
  products: { icon: Package, description: "查看平台商品、刊登状态、库存和最近同步结果。", action: "查看店铺商品", topics: ["刊登状态", "库存同步"] },
  orders: { icon: Truck, description: "查看平台订单、物流和异常。", action: "进入订单履约", topics: ["订单记录", "物流跟踪"] },
  purchase: { icon: ShoppingCart, description: "按订单需求安排采购，登记到货并跟进缺货。", action: "进入采购管理", topics: ["到货登记", "缺货跟进"] },
} satisfies Record<StoreCenterEntryId, { icon: typeof Store; description: string; action: string; topics: readonly string[] }>;

const steps = [
  { title: "绑定店铺", description: "选择平台和站点，完成店铺授权。" },
  { title: "准备并刊登商品", description: "补齐刊登资料，确认后提交发布。" },
  { title: "查看店铺商品", description: "核对在线商品和库存信息。" },
  { title: "查看平台订单", description: "核对订单商品、处理时限和物流记录。" },
  { title: "按需采购与发货准备", description: "开通履约后，可登记采购与收货，核对装箱及发货资料。" },
];

export function StoreCenterEntry({ listingAvailable }: { listingAvailable: boolean }) {
  const context = useWorkbenchContext();
  const organization = context.effectiveOrganization;
  const permissions = organization?.permissions ?? [];
  const scope = { organizationId: organization?.id ?? "", userId: context.user?.id ?? "" };
  const hasError = context.error || context.blockingError;
  const isLoading = context.isLoading || context.isSwitching;
  if (hasError) return <ConsoleState kind="error" title="暂时无法读取当前企业"><Button onClick={() => void context.retry()}>重试</Button></ConsoleState>;
  if (isLoading) return <ConsoleState kind="loading" title="正在读取店铺中心…" />;
  if (context.selectionRequired || !organization) return <ConsoleState kind="unavailable" title="请先选择可访问的企业" />;

  const access = { permissions, listingAvailable, storeObservationsAvailable: context.storeObservationsAvailable };
  if (scope.organizationId && scope.userId && permissions.includes("workbench.fulfillment.read")) {
    return <FulfillmentStoreCenterContent scope={scope} {...access} />;
  }
  return <StoreCenterContent {...access} />;
}

type StoreCenterContentProps = {
  permissions: string[];
  listingAvailable: boolean;
  storeObservationsAvailable: boolean;
};

function FulfillmentStoreCenterContent({ scope, ...access }: StoreCenterContentProps & { scope: FulfillmentScope }) {
  const fulfillment = useFulfillmentEntryCapability(scope, access.permissions);
  return <StoreCenterContent {...access} fulfillment={fulfillment} />;
}

function StoreCenterContent({ fulfillment, ...access }: StoreCenterContentProps & {
  fulfillment?: ReturnType<typeof useFulfillmentEntryCapability>;
}) {
  const fulfillmentAvailable = fulfillment?.data?.available === true;
  const entries = availableStoreCenterEntries({ ...access, fulfillmentAvailable });

  return (
    <ConsolePage
      className={`${styles.page} ${overviewStyles.alignedPage} ${storeStyles.page}`}
      breadcrumbs={[{ label: "店铺中心" }]}
      title="统一管理店铺、刊登、商品与订单"
      description="从店铺授权、商品刊登到订单处理，集中办理日常店铺业务。"
      layout="overview"
    >
      <div className={storeStyles.content}>
        <section className={styles.flow} aria-labelledby="store-center-entries">
          <h2 className={`${styles.flowHeading} ${storeStyles.heading}`} id="store-center-entries">核心业务入口</h2>
          {entries.length ? (
            <div className={storeStyles.entries}>
              {entries.map(({ id, label, href }) => {
                const { icon: Icon, description, action, topics } = entryDetails[id];
                return (
                  <Card key={id} className={`${styles.entry} ${storeStyles.entry}`}>
                    <span className={storeStyles.icon}><Icon size={21} aria-hidden="true" /></span>
                    <h3>{label}</h3>
                    <p className={styles.description}>{id === "orders" && fulfillmentAvailable ? "处理订单需求，跟进采购、装箱和发货准备。" : description}</p>
                    <ul className={storeStyles.topics} role="list">
                      {topics.map(topic => <li key={topic}>{topic}</li>)}
                    </ul>
                    <Button asChild className={storeStyles.action}>
                      <Link href={href} prefetch={false}>{action}</Link>
                    </Button>
                  </Card>
                );
              })}
            </div>
          ) : fulfillment?.isFetching ? (
            <ConsoleState kind="loading" title="正在确认可用的业务入口…" />
          ) : fulfillment?.isError ? (
            <ConsoleState kind="error" title="暂时无法确认订单履约是否可用">
              <Button onClick={() => void fulfillment.refetch()}>重试</Button>
            </ConsoleState>
          ) : (
            <ConsoleState kind="unavailable" title="当前没有可用的店铺业务入口">
              <p>如需办理店铺业务，请联系企业管理员确认权限和开通状态。</p>
            </ConsoleState>
          )}
        </section>

        <section className={styles.flow} aria-labelledby="store-center-flow">
          <h2 className={`${styles.flowHeading} ${storeStyles.heading}`} id="store-center-flow">店铺业务如何流转</h2>
          <ol className={`${styles.steps} ${storeStyles.steps}`} role="list">
            {steps.map(({ title, description }, index) => (
              <li key={title}>
                <Card className={`${styles.step} ${storeStyles.step}`}>
                  <span className={storeStyles.stepNumber} aria-hidden="true">{String(index + 1).padStart(2, "0")}</span>
                  <h3>{title}</h3>
                  <p>{description}</p>
                </Card>
              </li>
            ))}
          </ol>
        </section>

        <div className={`${styles.notes} ${storeStyles.notes}`}>
          <Card className={`${styles.note} ${storeStyles.note}`}>
            <h2>店铺业务如何协同</h2>
            <p className={styles.description}>企业可用的入口取决于开通情况和成员权限。</p>
            <dl>
              <div><dt>店铺运营</dt><dd>维护店铺授权、刊登资料及商品状态</dd></div>
              <div><dt>采购与仓库</dt><dd>按订单需求跟进到货、装箱与发货准备</dd></div>
            </dl>
          </Card>
          <Card className={`${styles.note} ${storeStyles.note}`}>
            <h2>经营分析与 AI 任务</h2>
            <p className={styles.description}>需要分析经营表现或优化商品时，可进入对应页面。</p>
            <dl>
              <div><dt>运营驾驶舱</dt><dd>查看经营数据与预警</dd></div>
              <div><dt>AI 工作台</dt><dd>处理商品优化与运营任务</dd></div>
            </dl>
          </Card>
        </div>
      </div>
    </ConsolePage>
  );
}
