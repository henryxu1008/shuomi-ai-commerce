"use client";

import { useQuery } from "@tanstack/react-query";
import Link from "next/link";
import { useState, type ReactNode } from "react";
import { useWorkbenchContext } from "@/components/providers/workbench-context-provider";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { getCommercialOverview } from "@/lib/api/commercial";
import {
  getCommercialOrder,
  getCommercialOrderSummary,
  getCommercialOrders,
  getCommercialWallet,
  getCommercialWalletEntries,
  type CommercialOrderFilters,
} from "@/lib/api/commercial-billing";
import { getResourceOffers } from "@/lib/api/resource-purchase";
import { getStorageSummary } from "@/lib/api/storage-capacity";
import {
  getResourceEvents,
  getOwnedModelUsage,
  type ResourceEventFilters,
} from "@/lib/api/resource-events";
import { ConsolePage, ConsoleState } from "../console/console-page";
import { EntitlementsOverview } from "./commercial-views";
import { EnterpriseResources } from "./enterprise-resources";
import { EnterpriseStorage } from "../resources/enterprise-storage";
import { ResourcePurchasePanel } from "./resource-purchase-panel";
import { PlanOptionsView } from "./plan-options-view";
import { ResourcePurchaseAnchor } from "./resource-purchase-anchor";
import { storagePurchaseId } from "./resource-catalog-display";
import subpageStyles from "./commercial-subpages.module.css";
import {
  CommercialOverviewView,
  UsageDetailsView,
  UsageEventTime,
  usagePurposes,
} from "./commercial-module-views";
import {
  OrderDetailView,
  OrdersView,
  type OrderFilterForm,
  WalletView,
} from "./commercial-billing-views";
import styles from "./commercial.module.css";
import overviewStyles from "../console/primary-overview.module.css";
import { TopUpPaymentPanel } from "./wallet-topup";
import type { PlansStorage } from "./plans-overview";

export type PageKind =
  | "overview"
  | "options"
  | "entitlements"
  | "usage"
  | "top-up"
  | "orders"
  | "order-detail";

export function CommercialPage({
  page,
  orderId,
}: {
  page: PageKind;
  orderId?: string;
}) {
  const context = useWorkbenchContext();
  const organization = context.effectiveOrganization;
  if (context.isSwitching || context.isLoading)
    return (
      <PageFrame page={page}>
        <ConsoleState
          kind="loading"
          title={context.isSwitching ? "正在切换企业" : "正在确认当前企业"}
        >
          确认后将显示当前企业的数据。
        </ConsoleState>
      </PageFrame>
    );
  if (
    context.error ||
    context.blockingError ||
    !context.user ||
    !organization ||
    context.selectionRequired
  )
    return (
      <PageFrame page={page}>
        <ConsoleState kind="unavailable" title="暂时无法查看套餐与权益">
          请确认已登录并选择了企业。
        </ConsoleState>
      </PageFrame>
    );
  const scope = JSON.stringify([
    context.user.id,
    organization.id,
    context.permissions,
    context.permissions,
  ]);
  return (
    <ScopedCommercial
      key={`${page}:${scope}:${orderId ?? ""}`}
      page={page}
      scope={scope}
      userId={context.user.id}
      organizationId={organization.id}
      organizationName={organization.name}
      permissions={context.permissions}
      storageAvailable={context.storageCapacityAvailable===true}
      orderId={orderId}
    />
  );
}

function PageFrame({
  page,
  actions,
  children,
}: {
  page: PageKind;
  actions?: ReactNode;
  children: ReactNode;
}) {
  const titles: Record<PageKind, string> = {
    overview: "套餐与权益",
    options: "套餐方案",
    entitlements: "我的权益",
    usage: "用量明细",
    "top-up": "充值中心",
    orders: "账单与订单",
    "order-detail": "订单详情",
  };
  const title = titles[page];
  const isOrderDetail = page === "order-detail";
  const breadcrumbs =
    page === "overview"
      ? [{ label: title }]
      : isOrderDetail
        ? [
            { label: "套餐与权益", href: "/workbench/plans" },
            { label: "账单与订单", href: "/workbench/plans/orders" },
            { label: title },
          ]
        : [{ label: "套餐与权益", href: "/workbench/plans" }, { label: title }];
  const descriptions: Record<PageKind, string> = {
    overview: "查看当前企业的计费方式、资源余额和费用记录。",
    options: "查看各项服务的收费方式和当前价格。",
    entitlements: "查看店铺服务期限和企业已购资源。",
    usage: "按资源和日期查看扣除记录及其他额度变动。",
    "top-up": "查看企业钱包余额，充值或按需购买资源。",
    orders: "查看企业支出，按日期、类型和状态查找订单。",
    "order-detail": "查看当前企业的订单状态及明细。",
  };
  return (
    <ConsolePage
      className={page === "overview"
        ? overviewStyles.alignedPage
        : isOrderDetail ? `${styles.page} ${subpageStyles.orderDetailPage}` : styles.page}
      title={title}
      breadcrumbs={breadcrumbs}
      description={descriptions[page]}
      layout={isOrderDetail ? undefined : "overview"}
      actions={actions}
    >
      {children}
    </ConsolePage>
  );
}

function ScopedCommercial({
  page,
  scope,
  userId,
  organizationId,
  organizationName,
  permissions,
  storageAvailable,
  orderId,
}: {
  page: PageKind;
  scope: string;
  userId: string;
  organizationId: string;
  organizationName: string;
  permissions: string[];
  storageAvailable:boolean;
  orderId?: string;
}) {
  const [sequence, setSequence] = useState(0);
  const refresh = () => setSequence((value) => value + 1);
  if (page === "usage") {
    return (
      <PageFrame
        page={page}
        actions={
          <>
            <Button asChild variant="outline">
              <Link href="/workbench/plans/orders" prefetch={false}>账单与订单</Link>
            </Button>
            <Button variant="outline" onClick={refresh}>刷新数据</Button>
          </>
        }
      >
        <ResourceUsageRequest userId={userId} organizationId={organizationId} sequence={sequence} />
      </PageFrame>
    );
  }
  if (page === "top-up" || page === "orders" || page === "order-detail") {
    return (
      <PageFrame
        page={page}
        actions={
          <Button variant="outline" onClick={refresh}>
            刷新数据
          </Button>
        }
      >
        <BillingRequest
          key={sequence}
          page={page}
          scope={scope}
          userId={userId}
          organizationId={organizationId}
          organizationName={organizationName}
          permissions={permissions}
          storageAvailable={storageAvailable}
          orderId={orderId}
        />
      </PageFrame>
    );
  }
  const content = (
    <CommercialRequest
      key={sequence}
      page={page}
      scope={scope}
      userId={userId}
      organizationId={organizationId}
      organizationName={organizationName}
      permissions={permissions}
      storageAvailable={storageAvailable}
      sequence={sequence}
    />
  );
  return (
    <PageFrame
      page={page}
      actions={
        <>
          {page === "options" ? (
            <>
              <Button asChild variant="outline">
                <Link prefetch={false} href="/workbench/plans/entitlements">
                  查看我的权益
                </Link>
              </Button>
              <Button asChild>
                <Link prefetch={false} href="/workbench/plans/top-up">
                  充值中心
                </Link>
              </Button>
            </>
          ) : page === "overview" ? null : (
            <Button asChild variant="outline">
              <Link prefetch={false} href="/workbench/plans/options">
                查看套餐方案
              </Link>
            </Button>
          )}
          <Button variant="outline" onClick={refresh}>
            刷新数据
          </Button>
        </>
      }
    >
      {page === "entitlements" ? (
        <div className={subpageStyles.stack}>
          <EnterpriseResources userId={userId} organizationId={organizationId} scope={scope}
            sequence={sequence} showSummary storagePanel={storageAvailable ? (
              <EnterpriseStorage userId={userId} organizationId={organizationId} scope={scope}
                sequence={sequence} canPurchase={false} readOnly emphasizeAvailability />
            ) : undefined} />
          {content}
        </div>
      ) : content}
    </PageFrame>
  );
}

function CommercialRequest({
  page,
  scope,
  userId,
  organizationId,
  organizationName,
  permissions,
  storageAvailable,
  sequence,
}: {
  page: PageKind;
  scope: string;
  userId: string;
  organizationId: string;
  organizationName: string;
  permissions: string[];
  storageAvailable: boolean;
  sequence: number;
}) {
  const response = useQuery({
    queryKey: [
      "workbench",
      organizationId,
      "commercial",
      page,
      scope,
      sequence,
    ],
    queryFn: ({ signal }) => getCommercialOverview(organizationId, signal),
    enabled: page !== "options",
    gcTime: 0,
    staleTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    refetchInterval: false,
  });
  const showStorage = page === "overview" && storageAvailable && permissions.includes("workbench.commercial.read");
  const storage = useQuery({
    queryKey: ["workbench", userId, organizationId, scope, "storage", sequence],
    queryFn: ({ signal }) => getStorageSummary(userId, organizationId, signal),
    enabled: showStorage,
    staleTime: 0,
    gcTime: 0,
    retry: false,
  });
  if (page === "options")
    return (
      <ResourceCatalog
        userId={userId}
        organizationId={organizationId}
        organizationName={organizationName}
        permissions={permissions}
        priceGuide={{ storageAvailable }}
        sequence={sequence}
      />
    );
  if (response.isPending || response.isFetching)
    return (
      <ConsoleState kind="loading" title="正在读取商业数据">
        正在校验当前企业权限，旧结果已隐藏。观察时间与周期尚未取得。
      </ConsoleState>
    );
  if (response.isError) return <ReadError error={response.error} />;
  if (!response.data || response.data.organization_id !== organizationId)
    return <ReadError error={{ code: "INVALID_UPSTREAM_RESPONSE" }} />;
  if (page === "overview") {
    let capacity: PlansStorage | undefined;
    if (showStorage) {
      if (storage.isPending || storage.isFetching) capacity = { state: "loading" };
      else if (!storage.isError && storage.data?.organization_id === organizationId)
        capacity = { state: "available", summary: storage.data.summary };
      else capacity = { state: "unavailable" };
    }
    return <CommercialOverviewView data={response.data} storage={capacity} />;
  }
  return <EntitlementsOverview data={response.data} />;
}

function BillingRequest({
  page,
  scope,
  userId,
  organizationId,
  organizationName,
  orderId,
  permissions,
  storageAvailable,
}: {
  page: "top-up" | "orders" | "order-detail";
  scope: string;
  userId: string;
  organizationId: string;
  organizationName: string;
  orderId?: string;
  permissions: string[];
  storageAvailable: boolean;
}) {
  const [filters, setFilters] = useState<CommercialOrderFilters>({});
  const [orderForm,setOrderForm]=useState<OrderFilterForm>({query:"",kind:"",status:"",from:"",until:""});
  const [cursor, setCursor] = useState("");
  const [walletCursor, setWalletCursor] = useState("");
  const wallet = useQuery({
    queryKey: ["workbench", organizationId, "commercial-wallet", userId],
    queryFn: ({ signal }) =>
      getCommercialWallet(userId, organizationId, signal),
    enabled: page === "top-up",
    gcTime: 0,
    staleTime: 0,
    retry: false,
  });
  const entries = useQuery({
    queryKey: [
      "workbench",
      organizationId,
      "commercial-wallet-entries",
      userId,
      walletCursor,
    ],
    queryFn: ({ signal }) =>
      getCommercialWalletEntries(
        userId,
        organizationId,
        signal,
        walletCursor || undefined,
      ),
    enabled: page === "top-up",
    gcTime: 0,
    staleTime: 0,
    retry: false,
  });
  const summary = useQuery({
    queryKey: ["workbench", organizationId, "commercial-order-summary", userId],
    queryFn: ({ signal }) =>
      getCommercialOrderSummary(userId, organizationId, signal),
    enabled: page === "orders",
    gcTime: 0,
    staleTime: 0,
    retry: false,
  });
  const orders = useQuery({
    queryKey: [
      "workbench",
      organizationId,
      "commercial-orders",
      userId,
      filters,
      cursor,
    ],
    queryFn: ({ signal }) =>
      getCommercialOrders(
        userId,
        organizationId,
        { ...filters, cursor: cursor || undefined },
        signal,
      ),
    enabled: page === "orders",
    gcTime: 0,
    staleTime: 0,
    retry: false,
  });
  const detail = useQuery({
    queryKey: [
      "workbench",
      organizationId,
      "commercial-order",
      userId,
      orderId,
    ],
    queryFn: ({ signal }) =>
      getCommercialOrder(userId, organizationId, orderId ?? "", signal),
    enabled: page === "order-detail" && Boolean(orderId),
    gcTime: 0,
    staleTime: 0,
    retry: false,
  });
  if (page === "top-up") {
    const visibleWallet = wallet.isError ? undefined : wallet.data;
    const visibleEntries = entries.isError ? undefined : entries.data;
    return (
      <WalletView
        wallet={visibleWallet}
        walletState={wallet.isError ? <BillingReadError error={wallet.error} /> : <ConsoleState kind="loading" title="正在读取钱包余额" />}
        entries={visibleEntries}
        entriesState={entries.isError ? <BillingReadError error={entries.error} /> : <ConsoleState kind="loading" title="正在读取钱包流水" />}
        userId={userId}
        organizationName={organizationName}
        permissions={permissions}
        onNext={() => setWalletCursor(visibleEntries?.next_cursor ?? "")}
        purchase={
          <>
            <ResourceCatalog
              userId={userId}
              organizationId={organizationId}
              organizationName={organizationName || "当前企业"}
              permissions={permissions}
              sequence={0}
            />
            {storageAvailable ? (
              <ResourcePurchaseAnchor id={storagePurchaseId}>
                <EnterpriseStorage userId={userId} organizationId={organizationId} scope={scope} sequence={0}
                  canPurchase={permissions.includes("workbench.commercial.purchase")} inWallet />
              </ResourcePurchaseAnchor>
            ) : null}
          </>
        }
      />
    );
  }
  if (page === "orders") {
    if (summary.isPending || orders.isPending)
      return (
        <ConsoleState kind="loading" title="正在读取账单与订单">
          正在读取当前企业的支出和订单记录。
        </ConsoleState>
      );
    if (summary.isError) return <BillingReadError error={summary.error} />;
    if (orders.isError) return <BillingReadError error={orders.error} />;
    if (!summary.data || !orders.data)
      return (
        <ConsoleState kind="error" title="未能读取账单与订单">
          本次未取得当前企业的账单，请刷新重试。
        </ConsoleState>
      );
    return (
      <OrdersView
        form={orderForm}
        onFormChange={setOrderForm}
        summary={summary.data}
        page={orders.data}
        onFilter={(value) => {
          setFilters({
            query: value.query || undefined,
            kind: (value.kind as CommercialOrderFilters["kind"]) || undefined,
            status:
              (value.status as CommercialOrderFilters["status"]) || undefined,
            from: value.from || undefined,
            until: value.until || undefined,
          });
          setCursor("");
        }}
        onNext={() => setCursor(orders.data.next_cursor)}
      />
    );
  }
  if (!orderId)
    return (
      <ConsoleState kind="error" title="订单编号无效">
        无法读取未提供编号的订单详情。
      </ConsoleState>
    );
  if (detail.isPending)
    return (
      <ConsoleState kind="loading" title="正在读取订单详情">
        正在读取当前企业的订单。
      </ConsoleState>
    );
  if (detail.isError) return <BillingReadError error={detail.error} />;
  return detail.data ? (
    <>
      {detail.data.kind === "WALLET_TOP_UP" ? (
        <TopUpPaymentPanel
          key={detail.data.order_id}
          userId={userId}
          organizationId={organizationId}
          permissions={permissions}
          initialOrder={detail.data}
        />
      ) : null}
      <OrderDetailView order={detail.data} />
    </>
  ) : (
    <ConsoleState kind="error" title="未能读取订单详情">
      请刷新后重试，或返回列表查看其他订单。
    </ConsoleState>
  );
}

function BillingReadError({ error, usage = false }: { error: unknown; usage?: boolean }) {
  const code =
    error &&
    typeof error === "object" &&
    "code" in error &&
    typeof error.code === "string"
      ? error.code
      : "UNKNOWN";
  const messages: Record<string, string> = {
    PERMISSION_DENIED: "无查看权限",
    AUTHENTICATION_REQUIRED: "登录已失效",
    IDENTITY_CONTEXT_CHANGED: "登录身份已变化",
    ORGANIZATION_ACCESS_REVOKED: "企业访问已撤销",
    ORGANIZATION_ACCESS_DENIED: "企业访问被拒绝",
    ORGANIZATION_SUSPENDED: "企业已暂停访问",
    ORGANIZATION_CONTEXT_CHANGED: "当前企业已切换",
    ORGANIZATION_SELECTION_REQUIRED: "请选择当前企业",
    DEPENDENCY_UNAVAILABLE: usage ? "暂时无法读取用量明细" : "账单服务暂不可用",
    FEATURE_UNAVAILABLE: "此功能暂未开放",
    DEADLINE_EXCEEDED: usage ? "用量明细读取超时" : "账单读取超时",
    INVALID_UPSTREAM_RESPONSE: usage ? "未能读取用量明细" : "未能读取账单数据",
  };
  return (
    <ConsoleState kind="error" title={messages[code] ?? (usage ? "用量明细读取失败" : "账单数据读取失败")}>
      {usage ? <p>未取得当前企业的用量记录。可确认企业后刷新重试。</p> : (
        <>
          <p>本次未取得当前企业的数据。请确认所选企业后刷新重试。</p>
        </>
      )}
    </ConsoleState>
  );
}

function ReadError({ error }: { error: unknown }) {
  const code =
    error &&
    typeof error === "object" &&
    "code" in error &&
    typeof error.code === "string"
      ? error.code
      : "UNKNOWN";
  const messages: Record<string, string> = {
    PERMISSION_DENIED: "无查看权限",
    AUTHENTICATION_REQUIRED: "登录已失效",
    ORGANIZATION_ACCESS_REVOKED: "企业访问已撤销",
    ORGANIZATION_ACCESS_DENIED: "企业访问被拒绝",
    ORGANIZATION_SUSPENDED: "企业已暂停访问",
    ORGANIZATION_CONTEXT_CHANGED: "企业上下文已变化",
    ORGANIZATION_SELECTION_REQUIRED: "请选择当前企业",
    INVALID_REQUEST: "商业数据请求无效",
    DEPENDENCY_UNAVAILABLE: "商业数据依赖暂不可用",
    FEATURE_UNAVAILABLE: "该商业能力暂未开放",
    DEADLINE_EXCEEDED: "商业数据读取超时",
    INVALID_UPSTREAM_RESPONSE: "商业数据响应无效",
  };
  return (
    <ConsoleState kind="error" title={messages[code] ?? "商业数据读取失败"}>
      <p>本次未取得基础方案和店铺服务摘要。企业资源余额以上方读取结果为准。</p>
      <p>可重新选择企业或刷新数据，再由服务端确认访问权限。</p>
    </ConsoleState>
  );
}

function ResourceCatalog({
  userId,
  organizationId,
  organizationName,
  permissions,
  priceGuide,
  sequence,
}: {
  userId: string;
  organizationId: string;
  organizationName: string;
  permissions: string[];
  priceGuide?: { storageAvailable: boolean };
  sequence: number;
}) {
  const result = useQuery({
    queryKey: [
      "workbench",
      organizationId,
      "resource-offers",
      userId,
      sequence,
    ],
    queryFn: ({ signal }) => getResourceOffers(userId, organizationId, signal),
    gcTime: 0,
    staleTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  });
  if (result.isPending)
    return (
      <ConsoleState kind="loading" title="正在读取资源价格">
        正在确认当前企业的价格配置。
      </ConsoleState>
    );
  if (result.isError) return <BillingReadError error={result.error} />;
  if (!result.data || result.data.organization_id !== organizationId)
    return <BillingReadError error={{ code: "INVALID_UPSTREAM_RESPONSE" }} />;
  if (priceGuide)
    return <PlanOptionsView offers={result.data} userId={userId} organizationId={organizationId} storageAvailable={priceGuide.storageAvailable} />;
  return (
    <ResourcePurchasePanel
      userId={userId}
      organizationId={organizationId}
      organizationName={organizationName}
      permissions={permissions}
      offers={result.data}
    />
  );
}
function ResourceUsageRequest({
  userId,
  organizationId,
  sequence,
}: {
  userId: string;
  organizationId: string;
  sequence: number;
}) {
  const [navigation, setNavigation] = useState<{ filters: ResourceEventFilters; cursors: string[] }>({
    filters: { deductionsOnly: true },
    cursors: [""],
  });
  const { filters, cursors } = navigation;
  const cursor = cursors.at(-1) || undefined;
  const result = useQuery({
    queryKey: [
      "workbench",
      organizationId,
      "resource-events",
      userId,
      sequence,
      filters,
      cursor,
    ],
    queryFn: ({ signal }) =>
      getResourceEvents(
        userId,
        organizationId,
        { ...filters, cursor },
        signal,
      ),
    gcTime: 0,
    staleTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  });
  const loading = result.isPending || result.isFetching;
  const page = !loading && !result.isError && result.data?.organization_id === organizationId
    ? result.data
    : undefined;
  const next = page?.next_cursor;
  const notice = loading ? <ConsoleState kind="loading" title="正在读取用量明细" />
    : !page ? <BillingReadError usage error={result.error ?? { code: "INVALID_UPSTREAM_RESPONSE" }} />
    : undefined;
  return (
    <div className={subpageStyles.stack}>
      <UsageDetailsView
        scope={{ userId, organizationId }}
        page={page}
        notice={notice}
        filters={filters}
        pageNumber={cursors.length}
        onFilter={(newFilters) => setNavigation({ filters: newFilters, cursors: [""] })}
        onPrevious={cursors.length > 1 ? () => setNavigation({ filters, cursors: cursors.slice(0, -1) }) : undefined}
        onNext={next && !cursors.includes(next) ? () => setNavigation({ filters, cursors: [...cursors, next] }) : undefined}
      />
      <OwnedModelUsage key={userId + ":" + organizationId + ":" + sequence} userId={userId} organizationId={organizationId} />
    </div>
  );
}

const ownedUsagePurposes: Record<string, string> = {
  aiworkbench_chat_plan: "聊天",
  "commerce.goal.decision": "聊天",
  aiworkbench_chat_image_question: "图片提问",
  "product.image.analysis": usagePurposes.product_image_analysis,
  "product.own.intake.generate": usagePurposes.own_product_intake,
  aiworkbench_chat_intent: "需求识别",
  aiworkbench_skill_authoring: "创建技能",
  aiworkbench_project_plan: "生成项目计划",
  aiworkbench_store_route: "聊天店铺查询",
  product_agent_decision: "商品处理",
  "product.content.decision": "商品内容",
  "listing.materials.decision": "刊登资料",
  "product.research.decision": "市场调研",
  "product.selection.decision": "商品选品",
  "shop.diagnosis.decision": "店铺诊断",
};

function OwnedModelUsage({ userId, organizationId }: { userId: string; organizationId: string }) {
  const [open, setOpen] = useState(false);
  const [cursors, setCursors] = useState([""]);
  const cursor = cursors.at(-1) ?? "";
  const query = useQuery({
    queryKey: ["workbench", organizationId, userId, "owned-model-usage", cursor],
    queryFn: ({ signal }) => getOwnedModelUsage(userId, organizationId, cursor, signal),
    enabled: open, gcTime: 0, retry: false,
  });
  const page = !query.isFetching && !query.isError && query.data?.organization_id === organizationId ? query.data : undefined;
  const next = page?.next_cursor;
  return (
    <Card role="region" className={`${subpageStyles.panel} ${styles.usageDetails}`} aria-labelledby="owned-model-usage">
      <h2 id="owned-model-usage" className={subpageStyles.title}>企业自有渠道用量</h2>
      <p className={subpageStyles.muted}>查看你在本企业使用自有模型的记录。费用由厂商向企业计收。</p>
      <Button className="justify-self-start" variant="outline" aria-expanded={open} aria-controls="owned-model-usage-results" onClick={() => setOpen(!open)}>
        {open ? "收起自有渠道用量" : "查看自有渠道用量"}
      </Button>
      <div id="owned-model-usage-results" hidden={!open}>
        {open && (query.isFetching ? <p role="status">正在读取自有渠道用量…</p>
          : !page ? <><p role="status">暂时无法读取自有渠道用量。</p><Button variant="outline" onClick={() => void query.refetch()}>重新读取</Button></>
          : page.items.length === 0 ? <p>暂无自有渠道记录。</p>
          : <div className="overflow-x-auto">
            <table className={styles.usageDetailTable}>
              <thead><tr><th scope="col">时间（UTC）</th><th>用途</th><th>型号</th><th>用量</th></tr></thead>
              <tbody>{page.items.map(item => <tr key={item.invocation_id}>
                <td><UsageEventTime timestamp={item.started_at} showFractionalSeconds={false} /></td>
                <td>{item.usage_purpose ? usagePurposes[item.usage_purpose] : ownedUsagePurposes[item.purpose] ?? "企业文本任务"}</td>
                <td>{item.model}</td>
                <td>{item.status === "observed" ? `输入 ${item.input_tokens} · 输出 ${item.output_tokens} Token`
                  : item.status === "not_sent" ? "未发送" : "用量待核实"}</td>
              </tr>)}</tbody>
            </table>
          </div>)}
        {open && cursors.length > 1 && <Button variant="outline" onClick={() => setCursors(cursors.slice(0, -1))}>上一页</Button>}
        {open && next && !cursors.includes(next) && <Button variant="outline" onClick={() => setCursors([...cursors, next])}>下一页</Button>}
      </div>
    </Card>
  );
}
