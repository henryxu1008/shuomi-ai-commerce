"use client";

import Link from "next/link";
import { useWorkbenchContext } from "@/components/providers/workbench-context-provider";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { fulfillmentNeedsConfiguration, type FulfillmentScope } from "@/lib/api/fulfillment";
import { sheinDraftPreparationHref } from "@/lib/workbench/listing-navigation";
import { availableStoreCenterEntries, type StoreCenterEntryId } from "@/lib/workbench/console-navigation";
import { useFulfillmentEntryCapability } from "../fulfillment/fulfillment-navigation";
import { ConsolePage, ConsoleState } from "./console-page";
import overviewStyles from "./primary-overview.module.css";
import styles from "./module-overview.module.css";
import { OverviewGuide } from "./overview-guide";

const entryDetails = {
  stores: { accent: "blue", description: "绑定和授权店铺，查看站点、服务与连接状态。", action: "管理我的店铺" },
  listing: { accent: "teal", description: "准备刊登资料、处理缺项，查看商品发布进度。", action: "进入刊登管理" },
  products: { accent: "purple", description: "查看平台商品、刊登状态、库存和最近同步结果。", action: "查看店铺商品" },
  orders: { accent: "amber", description: "查看平台订单、物流和异常。", action: "进入订单履约" },
  purchase: { accent: "blue", description: "按订单需求安排采购，登记到货并跟进缺货。", action: "进入采购管理" },
} satisfies Record<StoreCenterEntryId, { accent: string; description: string; action: string }>;

const steps = [
  { title: "绑定店铺", description: "选择平台和站点，完成店铺授权。" },
  { title: "准备并刊登商品", description: "补齐刊登资料，确认后提交发布。" },
  { title: "查看店铺商品", description: "核对在线商品和库存信息。" },
  { title: "查看平台订单", description: "核对订单商品、处理时限和物流记录。" },
  { title: "按需采购与发货准备", description: "开通履约后，可登记采购与收货，核对装箱及发货资料。" },
];

export function StoreCenterEntry({ listingAvailable, productCollectionsAvailable = false }: { listingAvailable: boolean; productCollectionsAvailable?: boolean }) {
  const context = useWorkbenchContext();
  const organization = context.effectiveOrganization;
  const permissions = organization?.permissions ?? [];
  const scope = { organizationId: organization?.id ?? "", userId: context.user?.id ?? "" };
  const hasError = context.error || context.blockingError;
  const isLoading = context.isLoading || context.isSwitching;
  if (hasError) return <ConsoleState kind="error" title="暂时无法读取当前企业"><Button onClick={() => void context.retry()}>重试</Button></ConsoleState>;
  if (isLoading) return <ConsoleState kind="loading" title="正在读取店铺中心…" />;
  if (context.selectionRequired || !organization) return <ConsoleState kind="unavailable" title="请先选择可访问的企业" />;

  const access = { permissions, listingAvailable, productCollectionsAvailable, storeObservationsAvailable: context.storeObservationsAvailable };
  if (scope.organizationId && scope.userId && permissions.includes("workbench.fulfillment.read")) {
    return <FulfillmentStoreCenterContent scope={scope} {...access} />;
  }
  return <StoreCenterContent {...access} />;
}

type StoreCenterContentProps = {
  permissions: string[];
  listingAvailable: boolean;
  productCollectionsAvailable: boolean;
  storeObservationsAvailable: boolean;
};

function FulfillmentStoreCenterContent({ scope, ...access }: StoreCenterContentProps & { scope: FulfillmentScope }) {
  const fulfillment = useFulfillmentEntryCapability(scope, access.permissions);
  return <StoreCenterContent {...access} fulfillment={fulfillment} />;
}

function StoreCenterContent({ fulfillment, ...access }: StoreCenterContentProps & {
  fulfillment?: ReturnType<typeof useFulfillmentEntryCapability>;
}) {
  const current = fulfillment?.isSuccess && fulfillment.isFetchedAfterMount && !fulfillment.isFetching ? fulfillment.data : undefined;
  const fulfillmentAvailable = current?.available === true;
  const fulfillmentPreparationAvailable = fulfillmentNeedsConfiguration(current);
  const entries = availableStoreCenterEntries({ ...access, fulfillmentAvailable, fulfillmentPreparationAvailable });
  const canPrepareSheinDraft = access.productCollectionsAvailable && access.permissions.includes("workbench.collection.read");
  const sheinDraftLink = canPrepareSheinDraft && (
    <Button asChild variant="outline"><Link href={sheinDraftPreparationHref} prefetch={false}>SHEIN 草稿准备</Link></Button>
  );

  return (
    <ConsolePage
      className={`${overviewStyles.alignedPage} ${styles.page}`}
      breadcrumbs={[{ label: "店铺中心" }]}
      title="店铺中心"
      description="从店铺授权、商品刊登到订单处理，集中办理日常店铺业务。"
      layout="overview"
    >
      <div className={styles.content}>
        <section aria-labelledby="store-center-entries">
          <h2 className="sr-only" id="store-center-entries">核心业务入口</h2>
          {entries.length || canPrepareSheinDraft ? (
            <div className={styles.entries} data-layout="store">
              {entries.map(({ id, label, href }) => {
                const { accent, description, action } = entryDetails[id];
                const needsSetup = id === "orders" && fulfillmentPreparationAvailable && !fulfillmentAvailable;
                return (
                  <Card key={id} className={styles.entry} data-accent={accent}>
                    <h3>{needsSetup ? "履约管理 · 待配置" : label}</h3>
                    <p>{needsSetup ? "查看 ERPNext 与正式店铺应用的接入要求，当前未开启采购或发货。" : id === "orders" && fulfillmentAvailable ? "处理订单需求，跟进采购、装箱和发货准备。" : description}</p>
                    <Button asChild variant="outline">
                      <Link href={href} prefetch={false}>{needsSetup ? "查看履约配置要求" : action}</Link>
                    </Button>
                    {id === "listing" && sheinDraftLink}
                  </Card>
                );
              })}
              {canPrepareSheinDraft && !entries.some(({ id }) => id === "listing") && (
                <Card className={styles.entry} data-accent="teal">
                  <h3>刊登管理</h3>
                  <p>预览已采用的自有商品版本，查看 SHEIN 美国站本地草稿。</p>
                  {sheinDraftLink}
                </Card>
              )}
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

        <OverviewGuide
          headingId="store-center-flow"
          title="店铺业务如何流转"
          description="从店铺授权、商品刊登到订单处理，按顺序了解各环节。"
          steps={steps}
          layout="store"
        />

        <div className={styles.notes}>
          <Card className={styles.note}>
            <h2>店铺业务如何协同</h2>
            <p>从「我的店铺」管理授权，从「刊登管理」准备并发布商品，在「店铺商品」查看同步和库存。</p>
            <p>在「订单履约」查看订单和物流。开通相应服务后，可进入「采购管理」跟进到货和缺货。</p>
          </Card>
          <Card className={styles.note}>
            <h2>经营分析与 AI 任务</h2>
            <p>在「运营驾驶舱」查看经营数据与预警，在「AI 工作台」处理商品优化与运营任务。</p>
          </Card>
        </div>
      </div>
    </ConsolePage>
  );
}
