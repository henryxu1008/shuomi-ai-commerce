"use client";
import { useEffect, useMemo, useRef, useState } from "react";
import { useSearchParams } from "next/navigation";
import Image from "next/image";
import {TemuProductFacts} from "./temu-product";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { z } from "zod";
import { RefreshCw, ExternalLink, Copy, X, ShoppingBag } from "lucide-react";
import { useWorkbenchContext } from "@/components/providers/workbench-context-provider";
import {
  ConsolePage,
  ConsoleToolbar,
  ConsoleState,
} from "@/components/workbench/console/console-page";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import {
  Table,
  TableHeader,
  TableBody,
  TableRow,
  TableHead,
  TableCell,
} from "@/components/ui/table";
import {
  getWorkbenchStore,
  listWorkbenchStores,
  type WorkbenchStore,
} from "@/lib/api/workbench-stores";
import {
  observationRequest,
  observationBeginSchema,
  observationCapabilitiesSchema,
  observationCommandSchema,
  observationID,
  observationListSchema,
  observationRecordSchema,
  observationSyncSchema,
  observationTracksSchema,
  ObservationError,
  orderStatus,
  orderSalesArea,
  orderProblems,
  type ObservationKind,
  type ObservationRecord,
  type AmazonObservedOrder,
  type ShopifyObservedOrder,
  type ObservationScope,
  type ObservationPrice,
  type ObservationSync,
} from "@/lib/api/store-observations";
import styles from "./observation-page.module.css";
import { findConsoleRoute } from "@/lib/workbench/console-navigation";
import {SelectedStoreReadiness} from "../stores/store-readiness";
const intentSchema = z
  .object({ key: observationID, input: observationBeginSchema })
  .strict();
type Intent = z.infer<typeof intentSchema>;
const terminal = (s: ObservationSync) =>
  !["pending", "running"].includes(s.status);
const statusLabels: Record<ObservationSync["status"], string> = {
  pending: "等待启动",
  running: "正在同步",
  completed: "遍历完成",
  partial: "部分结果",
  failed: "同步失败",
  suspended: "同步暂停",
};
const platformURL = "https://sellerhub.shein.com/";
const productPlatforms = [
  { value: "shein", label: "SHEIN" },
  { value: "temu", label: "TEMU" },
  { value: "walmart", label: "Walmart US" },
];
const productDescription = "查看已同步的店铺商品、平台状态与库存。";
const inaccessibleReceipt = (error: unknown) =>
  error instanceof ObservationError &&
  ((error.status === 404 && error.code === "NOT_FOUND") ||
    (error.status === 403 && error.code === "PERMISSION_DENIED"));
export function ObservationPage({ kind }: { kind: ObservationKind }) {
  const context = useWorkbenchContext();
  const searchParams=useSearchParams();
  const requestedStore=searchParams?.getAll("storeId").length===1?searchParams.get("storeId"):null;
  const initialStore=observationID.safeParse(requestedStore).success?requestedStore!:"";
  const requestedStatuses = searchParams?.getAll("status");
  const initialStatus = kind === "orders" && requestedStatuses?.length === 1 && requestedStatuses[0] === "exceptional" ? "exceptional" : "";
  const org = context.effectiveOrganization?.id ?? "",
    user = context.user?.id ?? "";
  if (context.error || context.blockingError)
    return <ConsoleState kind="error" title="企业上下文不可用"><Button onClick={() => void context.retry()}>重新确认</Button></ConsoleState>;
  if (context.isLoading || context.isSwitching)
    return <ConsoleState kind="loading" title="正在切换企业数据…" />;
  if (!org || !user || context.selectionRequired)
    return <ConsoleState kind="unavailable" title="请先选择可访问的企业" />;
  if (searchParams?.has("storeId") && !initialStore)
    return <ConsoleState kind="unavailable" title="店铺范围无效，请重新选择店铺" />;
  if (!context.storeObservationsAvailable) {
    const route = findConsoleRoute(kind === "products" ? "/workbench/store-products" : "/workbench/store-orders/records")!;
    return <ConsolePage layout={kind === "products" ? "overview" : undefined} title={route.node.label} className={kind === "products" ? styles.productsPage : undefined} breadcrumbs={route.trail} description={kind === "products" ? productDescription : "同步并查看店铺的平台商品、订单、物流和异常记录。"}><ConsoleState kind="unavailable" title="店铺同步尚未配置">当前没有取得可用的同步入口，请核对运行配置和当前成员权限。</ConsoleState><SelectedStoreReadiness storeId={initialStore} scope={{organizationId:org,userId:user}} permissions={context.permissions} caps={{admitted:false}} kind={kind}/></ConsolePage>;
  }
  return (
    <ScopedPage
      key={JSON.stringify([org, user, context.effectiveMemberId, context.permissions, kind, initialStore, initialStatus, context.storeObservationsHistoryReadOnly])}
      member={context.effectiveMemberId}
      historyContext={context.storeObservationsHistoryReadOnly === true}
      initialStore={initialStore}
      initialStatus={initialStatus}
      kind={kind}
      scope={{ organizationId: org, userId: user }}
      permissions={context.permissions}
    />
  );
}
function ScopedPage({
  initialStore,
  initialStatus,
  kind,
  scope,
  permissions,
  member,
  historyContext,
}: {
  member?: string | null;
  initialStore:string;
  initialStatus: string;
  kind: ObservationKind;
  scope: ObservationScope;
  permissions: string[];
  historyContext: boolean;
}) {
  const queryClient = useQueryClient();
  const prefix = useMemo(
    () => [historyContext ? "store-observations-history" : "store-observations", scope.organizationId, scope.userId, kind, member],
    [scope.organizationId, scope.userId, kind, historyContext, member],
  );
  const lifetime = useRef(new AbortController());
  const [store, setStore] = useState(initialStore),
    [storePage, setStorePage] = useState(1),
    [platform,setPlatform]=useState(""),
    [status, setStatus] = useState(initialStatus),
    [search, setSearch] = useState(""),
    [keyword, setKeyword] = useState(""),
    [after, setAfter] = useState(""),
    [history, setHistory] = useState<string[]>([]),
    [selected, setSelected] = useState<ObservationRecord | null>(null),
    [partial, setPartial] = useState("");
  const [intent, setIntent] = useState<Intent | null>(null),
    [hydrated, setHydrated] = useState(false),
    [storageFailed, setStorageFailed] = useState(false);
  const storageKey = `store-observations:${scope.organizationId}:${scope.userId}:${kind}`;
  useEffect(() => {
    let active = true;
    const controller = new AbortController();
    lifetime.current = controller;
    void Promise.resolve().then(() => {
      if (!active) return;
      try {
        const raw = sessionStorage.getItem(storageKey);
        if (raw) {
          const parsed = intentSchema.safeParse(JSON.parse(raw));
          if (parsed.success && parsed.data.input.kind === kind)
            setIntent(parsed.data);
        }
      } catch {
        setStorageFailed(true);
      }
      setHydrated(true);
    });
    return () => {
      active = false;
      controller.abort();
      void queryClient.cancelQueries({ queryKey: prefix });
      queryClient.removeQueries({ queryKey: prefix });
    };
  }, [queryClient, storageKey, kind, prefix]);
  const caps = useQuery({
    queryKey: [...prefix, "capabilities", permissions],
    queryFn: ({ signal }) =>
      observationRequest(
        `${kind}/capabilities`,
        scope,
        observationCapabilitiesSchema,
        signal,
      ),
    retry: false,
  });
  const historyReadOnly = historyContext || caps.data?.historyReadOnly === true;
  const shopifyOrders = !historyReadOnly && kind === "orders" && caps.data?.shopifyOrders === true;
  const amazonOrders = !historyReadOnly && kind === "orders" && caps.data?.amazonOrders === true;
  const orderPlatform =
    amazonOrders && platform === "amazon" ? "amazon" :
    shopifyOrders && platform === "shopify" ? "shopify" : "shein";
  const singleStoreOrder = orderPlatform !== "shein";
  const orderPlatformName = orderPlatform === "amazon" ? "Amazon 美国站" : "Shopify";
  const directoryKey = [...prefix, "stores", kind === "orders" ? orderPlatform : "", permissions, historyReadOnly];
  const storeMatches = (shop: WorkbenchStore) => shop.recordStatus === "active" && (
    historyReadOnly ? shop.platform === "shein" && shop.region === "US" :
    kind === "products" || (shop.platform === orderPlatform && (orderPlatform !== "amazon" || shop.region === "US"))
  );
  const stores = useQuery({
    queryKey: [...directoryKey, storePage],
    enabled: caps.data?.available === true,
    queryFn: async ({ signal }) => {
      const out: WorkbenchStore[] = [];
      let total: number | undefined;
      // Only a complete, bounded directory can supply a platform-wide sync.
      for (let page = storePage; ; page++) {
        const result = await listWorkbenchStores(
          { page, pageSize: 100, ...(historyReadOnly ? { platform: "shein" as const } : kind === "orders" && orderPlatform !== "amazon" ? { platform: orderPlatform } : {}), status: "active" },
          scope.organizationId, signal,
        );
        total ??= result.pagination.total;
        if (result.pagination.total !== total || (total && (result.pagination.page !== page || result.pagination.pageSize !== 100)) ||
            result.items.length !== Math.min(100, Math.max(0, total - (page - 1) * 100))) {
          throw new ObservationError("DEPENDENCY_UNAVAILABLE", 503);
        }
        out.push(...result.items);
        const paged = total > 500 || storePage !== 1;
        if (paged || page * 100 >= total) {
          if (new Set(out.map(s => s.id)).size !== out.length) throw new ObservationError("DEPENDENCY_UNAVAILABLE", 503);
          return {items: out.filter(storeMatches), paged, hasNext: page * 100 < total};
        }
      }
    },
    retry: false, gcTime: 0,
  });
  const directory = stores.isSuccess && !stores.isFetching ? stores.data : undefined;
  const onPage = directory?.items.find(shop => shop.id === store);
  const direct = useQuery({
    queryKey: [...directoryKey, "store", store],
    enabled: caps.data?.available === true && !!store && !stores.isFetching && !onPage,
    queryFn: async ({signal}) => {
      const shop = await getWorkbenchStore(store, scope.organizationId, signal);
      if (shop.id !== store || !storeMatches(shop)) throw new ObservationError("NOT_FOUND", 404);
      return shop;
    },
    retry: false, staleTime: 0, gcTime: 0,
  });
  const selectedShop = onPage ?? (!stores.isFetching && direct.isSuccess && !direct.isFetching ? direct.data : undefined);
  const options = directory?.items ?? [];
  const visibleShops = !onPage && selectedShop ? [selectedShop, ...options] : options;
  const needsStore = singleStoreOrder || !!stores.data?.paged || storePage > 1;
  const hasSelectedStores = store ? !!selectedShop && (!platform || selectedShop.platform === platform) :
    !!directory && !needsStore && (!platform || options.some(shop => shop.platform === platform));
  const params = new URLSearchParams({ limit: "20" });
  if (!historyReadOnly && (singleStoreOrder || kind === "products" && platform)) params.set("platform", platform);
  if (store) params.set("storeId", store);
  if (status) params.set("status", status);
  if (keyword) params.set("keyword", keyword);
  if (after) params.set("after", after);
  if (partial && store) params.set("syncId", partial);
  const canReadList = caps.isSuccess && caps.data.available &&
    (store ? !!selectedShop : !needsStore && !stores.isPending);
  const list = useQuery({
    queryKey: [...prefix, "list", params.toString(), permissions, storePage],
    staleTime: 0, gcTime: 0,
    enabled: canReadList,
    queryFn: ({ signal }) =>
      observationRequest(
        `${kind}?${params}`,
        scope,
        observationListSchema,
        signal,
      ),
    retry: false,
    refetchInterval: (q) =>
      !historyReadOnly && q.state.data?.latest.some((s) => !terminal(s)) ? 3000 : false,
  });
  const commandKey = [...prefix, "command", intent?.key, permissions];
  const command = useQuery({
    queryKey: commandKey,
    enabled: hydrated && intent !== null && caps.data?.available === true && !historyReadOnly,
    queryFn: ({ signal }) =>
      observationRequest(
        `${kind}/commands/${intent!.key}`,
        scope,
        observationCommandSchema,
        signal,
      ),
    retry: false,
    refetchInterval: (q) =>
      !historyReadOnly && q.state.data?.syncs.some((s) => !terminal(s)) ? 3000 : false,
  });
  const sync = useMutation({
    mutationFn: (captured: Intent) =>
      observationRequest(
        `${kind}/syncs`,
        scope,
        observationCommandSchema,
        lifetime.current.signal,
        { key: captured.key, input: captured.input },
      ),
    retry: false,
    onSuccess: (receipt, captured) => {
      if (lifetime.current.signal.aborted) return;
      queryClient.setQueryData([...prefix, "command", captured.key, permissions], receipt);
      void queryClient.invalidateQueries({ queryKey: [...prefix, "list"] });
    },
    onError: () => {
      if (!historyReadOnly && !lifetime.current.signal.aborted) void command.refetch();
    },
  });
  const ensure = useMutation({
    mutationFn: (id: string) =>
      observationRequest(
        `${kind}/syncs/${id}/ensure`,
        scope,
        observationSyncSchema,
        lifetime.current.signal,
        {},
      ),
    onSuccess: () => {
      if (lifetime.current.signal.aborted) return;
      void command.refetch();
      if (canReadList) void list.refetch();
    },
    retry: false,
  });
  const receipt = historyReadOnly || inaccessibleReceipt(command.error) ? undefined : command.data;
  const isActive = receipt?.syncs.some((s) => !terminal(s)) ?? false;
  const canDiscardIntent =
    intent !== null &&
    !receipt &&
    !command.isFetching &&
    inaccessibleReceipt(command.error) &&
    !sync.isPending &&
    (!sync.error || inaccessibleReceipt(sync.error));
  const discardIntent = () => {
    if (!canDiscardIntent) return;
    try {
      sessionStorage.removeItem(storageKey);
    } catch {
      setStorageFailed(true);
      return;
    }
    setStorageFailed(false);
    setIntent(null);
    sync.reset();
    ensure.reset();
    queryClient.removeQueries({ queryKey: commandKey, exact: true });
  };
  const begin = () => {
    if (historyReadOnly || !caps.data?.canSync || intent && !receipt) return;
    if (isActive || !hasSelectedStores) return;
    const captured: Intent = {
      key: crypto.randomUUID(),
      input: { kind, stores: store ? [store] : platform ? options.filter(s=>s.platform===platform).map(s=>s.id) : [] },
    };
    try {
      sessionStorage.setItem(storageKey, JSON.stringify(captured));
      setStorageFailed(false);
    } catch {
      setStorageFailed(true);
      return;
    }
    setIntent(captured);
    sync.mutate(captured);
  };
  const resetPage = () => {
    setAfter("");
    setHistory([]);
    setPartial("");
  };
  const names = new Map(visibleShops.map((s) => [s.id, s.name]));
  const data = canReadList && list.isSuccess ? list.data : undefined;
  const canStart =
    !historyReadOnly && caps.isSuccess && !caps.isFetching && caps.data.canSync === true &&
    hydrated &&
    !sync.isPending &&
    !isActive &&
    (!intent || Boolean(receipt));
  const known = Boolean(data?.syncs.length);
  const metric = (n: number | undefined) =>
    known ? `${n ?? 0}${data?.complete ? "" : " 已取得"}` : "—";
  const metrics =
    kind === "products"
      ? [
          ["平台商品 / SKC", metric(data?.summary.total)],
          ["在售", metric(data?.summary.active)],
          ["状态待核实", metric(data?.summary.unknown)],
          ["已下架", metric(data?.summary.offShelf)],
        ]
      : [
          [
            !caps.data || historyReadOnly ? "今日下单（已保存）" : "今日下单（截至同步）",
            data?.summary.todayUnknown
              ? "平台未提供完整时间"
              : metric(data?.summary.today),
          ],
          ["待处理 / 待发货", metric(data?.summary.pending)],
          ["已发货 / 待揽收", metric(data?.summary.transit)],
          ["平台异常", metric(data?.summary.exceptional)],
        ];
  if (!caps.isError && caps.data && !caps.data.available) {
    const route = findConsoleRoute(kind === "products" ? "/workbench/store-products" : "/workbench/store-orders/records")!;
    return <ConsolePage layout={kind === "products" ? "overview" : undefined} title={route.node.label} className={kind === "products" ? styles.productsPage : undefined} breadcrumbs={route.trail} description={kind === "products" ? productDescription : "同步并查看店铺的平台商品、订单、物流和异常记录。"}><ConsoleState kind="unavailable" title={caps.isFetching?"正在确认店铺同步状态":caps.data.runtimeReady?(kind==="products"?"店铺同步内部已就绪，平台待配置":"店铺同步内部已就绪，SHEIN 待配置"):"店铺同步暂不可用"}>配置和本店资格齐备后才开放平台读取与同步；当前没有发起同步。</ConsoleState><SelectedStoreReadiness storeId={store} scope={scope} permissions={permissions} caps={caps} kind={kind}/></ConsolePage>;
  }
  const selectedPlatform = productPlatforms.find(option => option.value === platform);
  const productStoreGroup = historyReadOnly ? "全部可查看的 SHEIN 美国站店铺" : selectedPlatform ? `${selectedPlatform.label} 店铺` : "全部可查看店铺";
  const productScope = store ? names.get(store) ?? "指定店铺" : needsStore ? "请选择一家店铺" : productStoreGroup;
  const syncButton = !caps.data || historyReadOnly ? null : (
    <Button disabled={!canStart || !hasSelectedStores} onClick={begin}>
      <RefreshCw aria-hidden="true" />
      {kind === "products" ? "同步商品" : "同步订单"}
    </Button>
  );
  const storePicker = (
    <>
    <label>
      店铺
      <Select
        aria-label="店铺"
        value={store}
        onChange={(e) => {
          setStore(e.target.value);
          resetPage();
        }}
      >
        <option value="">{directory?.paged ? "请选择一家店铺" : kind === "products" ? productStoreGroup : singleStoreOrder ? `请选择 ${orderPlatformName} 店铺` : "全部授权店铺"}</option>
        {store && !selectedShop && <option value={store} disabled>指定店铺</option>}
        {visibleShops.filter(s=>!platform||s.platform===platform).map((s) => (
          <option key={s.id} value={s.id}>
            {s.name}
          </option>
        ))}
      </Select>
    </label>
    {(directory?.paged || storePage > 1) && <div className="flex flex-wrap items-center gap-2">
      <Button variant="outline" disabled={storePage === 1 || stores.isFetching} onClick={() => setStorePage(storePage - 1)}>上一页店铺</Button>
      <span>店铺第 {storePage} 页</span>
      <Button variant="outline" disabled={!directory?.hasNext} onClick={() => setStorePage(storePage + 1)}>下一页店铺</Button>
    </div>}
    {stores.isError && <p role="alert">店铺列表暂不可用。<Button variant="outline" onClick={() => void stores.refetch()}>重试选店</Button></p>}
    {store && !onPage && !stores.isFetching && direct.isError && <p role="alert">指定店铺暂不可用，请核对店铺状态和权限。</p>}
    </>
  );
  return (
    <ConsolePage
      layout={kind === "products" ? "overview" : undefined}
      className={kind === "products" ? styles.productsPage : undefined}
      title={kind === "products" ? "店铺商品" : "平台订单记录"}
      breadcrumbs={findConsoleRoute(kind === "products" ? "/workbench/store-products" : "/workbench/store-orders/records")?.trail}
      description={
        !caps.data
          ? "查看当前企业已保存的店铺记录。"
          : historyReadOnly
          ? kind === "products"
            ? "仅查看已保存的 SHEIN 美国站商品和库存，未开启平台同步。"
            : "仅查看已保存的 SHEIN 美国站订单，未开启平台同步和物流查询。Shopify 商品授权不包含订单读取权限。"
          : kind === "products"
          ? productDescription
          : singleStoreOrder
            ? `手动同步 ${orderPlatformName} 最近 30 天的订单，查看订单状态和下单商品。`
            : "同步最近 30 天的消费者订单，查看详情、物流和平台异常。发货与售后到 SHEIN 处理。"
      }
      actions={kind === "orders" ? syncButton : undefined}
    >
      {!singleStoreOrder ? <div
        className={styles.metrics}
        role={kind === "products" ? "region" : undefined}
        aria-label={kind === "products" ? "商品概览" : undefined}
      >
        {metrics.map(([label, value]) => (
          <Card key={label} className={styles.metric}>
            <span>{label}</span>
            <strong>{value}</strong>
          </Card>
        ))}
      </div> : null}
      {kind === "products" ? (
        <Card role="region" aria-labelledby="store-products-sync" className={styles.productSync}>
          <div>
            <h2 id="store-products-sync">{!caps.data || historyReadOnly ? "选择店铺" : "选择店铺与同步商品"}</h2>
            <p>{!historyReadOnly && caps.data?.canSync ? "页面显示已保存的记录。手动同步时会核对各店的授权和服务状态。" : "页面显示已保存的商品记录。"}</p>
          </div>
          <div className={styles.productSyncControls}>
            {storePicker}
            <p>{!caps.data || historyReadOnly ? "查看" : "同步"}范围：{productScope}</p>
            {syncButton}
          </div>
        </Card>
      ) : null}
      <ConsoleToolbar>
        <label>
          平台
          <Select aria-label="平台" disabled={historyReadOnly || kind === "orders" && (!shopifyOrders && !amazonOrders || isActive)} value={historyReadOnly ? "shein" : kind === "products" ? platform : orderPlatform}
            onChange={e => { setPlatform(e.target.value); setStorePage(1); setStore(""); setStatus(""); setSelected(null); resetPage(); }}>
            {kind === "products" && !historyReadOnly ? <><option value="">全部平台</option>{productPlatforms.map(({ value, label }) => <option key={value} value={value}>{label}</option>)}</>
              : <><option value="shein">SHEIN</option>{shopifyOrders ? <option value="shopify">Shopify</option> : null}{amazonOrders ? <option value="amazon">Amazon 美国站</option> : null}</>}
          </Select>
        </label>
        {kind === "orders" && !singleStoreOrder ? <label>
          站点
          <Select aria-label="站点" disabled value="us">
            <option value="us">美国站</option>
          </Select>
        </label> : null}
        {kind === "orders" ? storePicker : null}
        <label>
          状态
          <Select
            aria-label="状态"
            value={status}
            onChange={(e) => {
              setStatus(e.target.value);
              resetPage();
            }}
          >
            <option value="">全部状态</option>
            {(kind === "products"
              ? [
                  ["active", "在售"],
                  ["off", "已下架"],
                  ["unknown", "状态待核实"],
                ]
              : orderPlatform === "amazon" ? [...Object.entries(amazonOrderStatuses), ["unknown", "平台状态未识别或未提供"]] : singleStoreOrder ? [
                  ["unfulfilled", "未发货"],
                  ["partial", "部分发货"],
                  ["fulfilled", "已发货"],
                  ["cancelled", "已取消"],
                  ["unknown", "平台状态暂未识别"],
                ] : [
                  ["1", "待处理"],
                  ["2", "待发货"],
                  ["3", "待 SHEIN 发货"],
                  ["transit", "已发货 / 待揽收"],
                  ["5", "已签收"],
                  ["6", "已退款"],
                  ["exceptional", "平台异常"],
                  ["unknown", "未识别 / 未提供"],
                ]
            ).map(([value, label]) => (
              <option key={value} value={value}>
                {label}
              </option>
            ))}
          </Select>
        </label>
        <form
          className={styles.search}
          onSubmit={(e) => {
            e.preventDefault();
            setKeyword(search.trim());
            resetPage();
          }}
        >
          <label htmlFor={`observation-search-${kind}`}>
            {kind === "products"
              ? "标题 / SKU / 商品 ID"
              : "订单号 / 商品 / SKU"}
          </label>
          <div>
            <Input
              id={`observation-search-${kind}`}
              maxLength={200}
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
            <Button variant="outline" type="submit">
              搜索
            </Button>
          </div>
        </form>
      </ConsoleToolbar>
      {storageFailed && caps.data && !historyReadOnly ? (
        <p role="alert" className={styles.notice}>
          无法保存本次同步操作。请允许当前浏览器使用会话存储后重试。
        </p>
      ) : null}
      {intent && caps.data?.available && !historyReadOnly ? (
        <Card className={styles.progress}>
          {receipt ? (
            <>
              <h2>本次同步</h2>
              <ul>
                {receipt.syncs.map((s) => (
                  <li key={s.id}>
                    <span>
                      {names.get(s.storeId) ?? s.storeId} ·{" "}
                      {statusLabels[s.status]} · 已读取 {s.progress.pages} 页
                      {s.errorCode === "unsupported_application"
                        ? singleStoreOrder ? " · 需要店主授予订单读取权限" : " · 全托管应用不支持消费者订单"
                        : s.errorCode
                          ? " · 授权、连接或服务不可用"
                          : ""}
                    </span>
                    {!terminal(s) ? (
                      <Button
                        size="sm"
                        variant="outline"
                        disabled={ensure.isPending || !caps.data?.canSync}
                        onClick={() => ensure.mutate(s.id)}
                      >
                        继续同步
                      </Button>
                    ) : null}
                    {(s.status === "partial" || s.status === "failed") && (!shopifyOrders && !amazonOrders || names.has(s.storeId)) ? (
                      <Button
                        size="sm"
                        variant="ghost"
                        onClick={() => {
                          setStore(s.storeId);
                          setPartial(s.id);
                          setAfter("");
                          setHistory([]);
                        }}
                      >
                        查看部分结果
                      </Button>
                    ) : null}
                  </li>
                ))}
              </ul>
            </>
          ) : (
            <p role="status">
              {sync.isPending
                ? "正在提交同步…"
                : canDiscardIntent
                  ? "原同步回执不存在或当前成员无权访问。可清除此页记录后发起新同步；旧同步不会被取消。"
                  : "同步结果待核实。保留原操作，可查询回执或重试原同步。"}
            </p>
          )}
          {!receipt && !sync.isPending ? (
            <div className={styles.actions}>
              <Button
                variant="outline"
                disabled={!caps.data.canSync}
                onClick={() => sync.mutate(intent)}
              >
                重试原同步
              </Button>
              <Button variant="ghost" onClick={() => void command.refetch()}>
                查询原回执
              </Button>
              {canDiscardIntent ? (
                <Button variant="ghost" onClick={discardIntent}>
                  清除此页同步记录
                </Button>
              ) : null}
            </div>
          ) : null}
          {ensure.isError ? (
            <p role="alert">恢复暂未成功，请稍后用原同步重试。</p>
          ) : null}
        </Card>
      ) : null}
      {caps.isPending ? (
        <ConsoleState kind="loading" title="正在检查当前企业权限…" />
      ) : caps.isError ? (
        <ErrorState error={caps.error} retry={() => void caps.refetch()} />
      ) : !caps.data?.available ? (
        <ConsoleState kind="unavailable" title="平台同步暂未开放">
          当前实例尚未完成商品和订单同步接线。
        </ConsoleState>
      ) : store && !selectedShop ? (
        !stores.isFetching && direct.isError
          ? <ConsoleState kind="unavailable" title="无法读取当前店铺的记录"><Button onClick={() => void direct.refetch()}>重新核对店铺</Button></ConsoleState>
          : <ConsoleState kind="loading" title="正在核实所选店铺…" />
      ) : stores.data?.paged && !store ? (
        <ConsoleState kind="empty" title="请先选择一家店铺">店铺超过 500 家，请翻页选店后查看。当前页不会作为全部店铺同步。</ConsoleState>
      ) : singleStoreOrder && !store ? (
        <ConsoleState kind="empty" title={`请选择要查看的 ${orderPlatformName} 店铺`} />
      ) : list.isPending ? (
        <ConsoleState kind="loading" title="正在加载已保存数据…" />
      ) : list.isError ? (
        <ErrorState
          error={list.error}
          orderPlatformName={singleStoreOrder ? orderPlatformName : undefined}
          retry={() => {
            setAfter("");
            setHistory([]);
            if (canReadList) void list.refetch();
          }}
        />
      ) : data ? (
        <>
          <p className={styles.coverage} role="status">
            {historyReadOnly
              ? data.complete ? "统计基于已保存的记录。" : "已保存的记录可能不完整。"
              : kind === "products"
              ? data.complete ? "已读取所选店铺的商品。" : "当前范围的商品同步结果尚不完整。"
              : data.complete ? "已完成所选店铺的范围遍历。" : "覆盖不完整：含未同步、部分结果或当前不可用的店铺。"}
            {partial ? " 当前查看指定同步的部分结果。" : ""}
            {historyReadOnly ? "" : kind === "products" ? "统计按当前筛选条件汇总。平台商品在同步期间可能发生变化。" : !singleStoreOrder ? "统计基于全部筛选结果，平台列表不保证取得期间的原子快照。" : ""}
            {kind === "orders" && !singleStoreOrder ? "今日按 UTC+8 下单时间统计。" : ""}
          </p>
          {data.syncs.length ? (
            <div className={styles.sources}>
              {data.syncs.map((s) => (
                <span key={s.id}>
                  {names.get(s.storeId) ?? s.storeId} ·{" "}
                  {s.observedAt
                    ? `取得于 ${timestamp(s.observedAt)}`
                    : "尚未取得"}
                  {s.range
                    ? ` · 范围 ${timestamp(s.range.start)} 至 ${timestamp(s.range.end)}`
                    : ""}
                  {s.progress.notes.length
                    ? ` · ${s.progress.notes.map(coverageNote).join("、")}`
                    : ""}
                </span>
              ))}
            </div>
          ) : null}
          {data.latest.some((s) => s.errorCode || s.status === "partial") ? (
            <div className={styles.notice}>
              <p>最近同步有未完成结果，列表可能保留上次完整观察。</p>
              <ul>
                {data.latest
                  .filter((s) => s.errorCode || s.status === "partial")
                  .map((s) => (
                    <li key={s.id}>
                      {names.get(s.storeId) ?? s.storeId} ·{" "}
                      {statusLabels[s.status]}
                      {s.errorCode === "unsupported_application"
                        ? singleStoreOrder ? " · 需要店主授予订单读取权限" : " · 全托管应用不支持消费者订单"
                        : s.errorCode
                          ? " · 授权、连接或服务不可用"
                          : " · 仅取得部分结果"}
                    </li>
                  ))}
              </ul>
            </div>
          ) : null}
          {data.items.length === 0 ? (
            <ConsoleState
              kind="empty"
              title={
                data.syncs.length
                  ? "没有已取得且符合筛选的记录"
                  : data.latest.length
                    ? "最近同步未取得可显示的记录"
                    : historyReadOnly ? "暂无已保存的记录" : "尚未同步平台数据"
              }
            >
              {historyReadOnly
                ? "可调整筛选条件。这里没有记录不代表平台上没有数据。"
                : kind === "orders"
                ? "使用页面上方同步按钮取得平台数据。只有完整遍历后的空结果才表示此范围内未取得记录。"
                : data.syncs.length
                  ? "可调整店铺或商品筛选条件。"
                  : caps.data.canSync
                    ? "选择范围后，可点击上方「同步商品」获取平台记录。"
                    : "可联系企业管理员确认商品同步权限。"}
            </ConsoleState>
          ) : kind === "products" ? (
            <section aria-labelledby="store-products-list">
              <div className={styles.productListHeading}>
                <h2 id="store-products-list">商品列表</h2>
                <span>横向滚动可查看库存和状态</span>
              </div>
              <ProductTable rows={data.items} names={names} open={setSelected} historyReadOnly={historyReadOnly} />
            </section>
          ) : singleStoreOrder ? (
            <SavedOrderTable rows={data.items} names={names} open={setSelected} />
          ) : (
            <OrderTable rows={data.items} names={names} open={historyReadOnly ? undefined : setSelected} />
          )}
          <div className={styles.pagination}>
            <span>
              每页最多 20 条 · {data.complete ? "筛选结果" : "已取得的筛选结果"}{" "}
              {data.summary.total} 条
            </span>
            <div>
              <Button
                variant="outline"
                disabled={!history.length}
                onClick={() => {
                  setAfter(history.at(-1) ?? "");
                  setHistory(history.slice(0, -1));
                }}
              >
                上一页
              </Button>
              <Button
                variant="outline"
                disabled={!data.next}
                onClick={() => {
                  setHistory([...history, after]);
                  setAfter(data.next);
                }}
              >
                下一页
              </Button>
              <Button
                variant="ghost"
                onClick={() => {
                  setAfter("");
                  setHistory([]);
                  if (canReadList) void list.refetch();
                }}
              >
                <RefreshCw aria-hidden="true" />
                刷新
              </Button>
            </div>
          </div>
        </>
      ) : null}
      {selected && data?.items.some(item => item.id === selected.id && item.storeId === selected.storeId && item.syncId === selected.syncId)
          && (!historyReadOnly || (kind === "products" && data.items.includes(selected))) ? (
        <Detail
          key={`${selected.storeId}:${selected.syncId}:${selected.id}`}
          kind={kind}
          scope={scope}
          selected={selected}
          readKey={[...prefix, "detail", permissions, storePage]}
          historyReadOnly={historyReadOnly}
          close={() => setSelected(null)}
        />
      ) : null}
    </ConsolePage>
  );
}
function ProductTable({
  historyReadOnly,
  rows,
  names,
  open,
}: {
  rows: ObservationRecord[];
  names: Map<string, string>;
  historyReadOnly: boolean;
  open: (v: ObservationRecord) => void;
}) {
  return (
    <Card className={styles.table}>
      <Table>
        <TableHeader>
          <TableRow>
            {[
              "商品信息",
              "SKU",
              "平台 / 站点",
              "店铺",
              "售价",
              "库存（逐仓）",
              "状态",
              "取得时间",
              "操作",
            ].map((h) => (
              <TableHead key={h}>{h}</TableHead>
            ))}
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.map((r) => {
			if(r.walmartProduct){const p=r.walmartProduct;return <TableRow key={`${r.storeId}:${r.id}`}>
              <TableCell><strong>{p.productName||"平台未返回名称"}</strong><small>WPID {p.wpid||"平台未返回"}</small></TableCell>
              <TableCell>{p.sku}</TableCell><TableCell>Walmart<br/>美国站</TableCell><TableCell>{names.get(r.storeId)??r.storeId}</TableCell>
              <TableCell>{p.price?`${p.price.currency} ${p.price.amount}`:"平台未返回"}</TableCell><TableCell>本期未读取库存</TableCell>
              <TableCell>{p.publishedStatus||"发布状态未知"}<small>{p.lifecycleStatus||"生命周期未知"}</small></TableCell>
              <TableCell>{timestamp(r.observedAt)}</TableCell><TableCell><Button size="sm" variant="ghost" onClick={()=>open(r)}>{historyReadOnly ? "查看已保存规格" : "查看详情"}</Button></TableCell>
            </TableRow>}
            if(r.temuProduct){const p=r.temuProduct;return <TableRow key={`${r.storeId}:${r.id}`}>
			 <TableCell><div className={styles.identity}><Thumbnail src={historyReadOnly ? "" : p.imageUrl}/><div><strong>{p.title||"平台未提供标题"}</strong><small>商品 {p.productId}{p.entity==="supplier_skc"?<><br/>SKC {p.id}</>:null}</small></div></div></TableCell>
			 <TableCell>{p.skus.slice(0,3).map(s=><small key={s.id}>{s.externalCode||s.serialNumber||s.id}</small>)}{p.skus.length>3?"更多见详情":null}</TableCell>
			 <TableCell>TEMU<br/>{p.mode==="local"?"本土":p.mode==="fully_managed"?"全托管":"半托管"}</TableCell>
			 <TableCell>{names.get(r.storeId)??r.storeId}</TableCell><TableCell>该接口未提供</TableCell><TableCell>按 SKU 查看官方数量</TableCell>
			 <TableCell><span className={styles.pill}>{p.saleState==="active"?"在售":p.saleState==="off"?"已下架":`状态待核实${p.rawStatus?` (${p.rawStatus})`:""}`}</span></TableCell>
			 <TableCell>{timestamp(r.observedAt)}</TableCell><TableCell><Button size="sm" variant="ghost" onClick={()=>open(r)}>{historyReadOnly ? "查看已保存规格" : "查看详情"}</Button></TableCell>
			</TableRow>}
            const skc = r.product!.skcs[0];
            return (
              <TableRow key={`${r.storeId}:${r.id}:${skc.id}`}>
                <TableCell>
                  <div className={styles.identity}>
                    <Thumbnail src={historyReadOnly ? "" : skc.imageUrl} />
                    <div>
                      <strong>{skc.title || "平台未提供标题"}</strong>
                      <small>
                        SPU {r.id}
                        <br />
                        SKC {skc.id}
                      </small>
                    </div>
                  </div>
                </TableCell>
                <TableCell>
                  {skc.skus.slice(0, 3).map((s) => (
                    <small key={s.id}>{s.sellerSku || s.id}</small>
                  ))}
                  {skc.skus.length > 3 ? "更多见详情" : null}
                </TableCell>
                <TableCell>
                  SHEIN
                  <br />
                  {skc.site === "shein-us" ? "美国站" : "站点未提供"}
                </TableCell>
                <TableCell>{names.get(r.storeId) ?? r.storeId}</TableCell>
                <TableCell>
                  {priceList(skc.skus.flatMap((s) => s.prices))}
                </TableCell>
                <TableCell>
                  {skc.skus.some((s) => s.inventory.length)
                    ? "按 SKU / 仓库查看详情"
                    : "平台未提供"}
                </TableCell>
                <TableCell>
                  <span className={styles.pill}>
                    {skc.siteStatus === 1
                      ? "在售"
                      : skc.siteStatus === 0
                        ? "已下架"
                        : skc.siteStatus === null
                          ? "平台未提供"
                          : `未识别 (${skc.siteStatus})`}
                  </span>
                </TableCell>
                <TableCell>{timestamp(r.observedAt)}</TableCell>
                <TableCell>
                  <Button size="sm" variant="ghost" onClick={() => open(r)}>
                    {historyReadOnly ? "查看已保存规格" : "查看详情"}
                  </Button>
                </TableCell>
              </TableRow>
            );
          })}
        </TableBody>
      </Table>
    </Card>
  );
}
const amazonOrderStatuses: Record<string, string> = {
  PENDING_AVAILABILITY: "预订待供货",
  PENDING: "待处理",
  UNSHIPPED: "待发货",
  PARTIALLY_SHIPPED: "部分发货",
  SHIPPED: "已发货",
  CANCELLED: "已取消",
  UNFULFILLABLE: "无法履约",
};

function savedOrderStatus(order: ShopifyObservedOrder | AmazonObservedOrder) {
  if (!("cancelled" in order)) {
    return order.status ? amazonOrderStatuses[order.status] ?? "平台状态暂未识别" : "平台未提供";
  }
  if (order.cancelled) return "已取消";
  switch (order.status) {
    case "UNFULFILLED": return "未发货";
    case "PARTIALLY_FULFILLED": return "部分发货";
    case "FULFILLED": return "已发货";
    default: return "平台状态暂未识别";
  }
}

function SavedOrderTable({ rows, names, open }: {
  rows: ObservationRecord[];
  names: Map<string, string>;
  open: (record: ObservationRecord) => void;
}) {
  return <Card className={styles.table}>
    <Table>
      <TableHeader><TableRow>{["订单号", "店铺", "下单时间", "平台状态", "操作"].map(title =>
        <TableHead key={title}>{title}</TableHead>)}</TableRow></TableHeader>
      <TableBody>{rows.map(record => {
        const order = record.shopifyOrder ?? record.amazonOrder;
        return order ? <TableRow key={record.storeId + ":" + record.id}>
          <TableCell><strong>{record.shopifyOrder?.number ?? record.id}</strong></TableCell>
          <TableCell>{names.get(record.storeId) ?? record.storeId}</TableCell>
          <TableCell>{timestamp(order.createdAt)}</TableCell>
          <TableCell>{savedOrderStatus(order)}</TableCell>
          <TableCell><Button size="sm" variant="ghost" onClick={() => open(record)}>查看详情</Button></TableCell>
        </TableRow> : null;
      })}</TableBody>
    </Table>
  </Card>;
}

function OrderTable({
  rows,
  names,
  open,
}: {
  rows: ObservationRecord[];
  names: Map<string, string>;
  open?: (v: ObservationRecord) => void;
}) {
  return (
    <Card className={styles.table}>
      <Table>
        <TableHeader>
          <TableRow>
            {[
              "订单号",
              "商品信息",
              "店铺 / 站点",
              "订单金额",
              "下单时间",
              "平台状态",
              "物流 / 异常",
              "发货时限",
              ...(open ? ["操作"] : []),
            ].map((h) => (
              <TableHead key={h}>{h}</TableHead>
            ))}
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.map((r) => {
            const o = r.order!;
            const problems = orderProblems(o);
            return (
              <TableRow key={`${r.storeId}:${r.id}`}>
                <TableCell>
                  <strong>{r.id}</strong>
                </TableCell>
                <TableCell>
                  {o.items.slice(0, 2).map((it) => (
                    <small key={it.id}>
                      {it.title || it.sellerSku || it.sku || it.id}
                    </small>
                  ))}
                  {o.items.length > 2 ? (
                    <small>等 {o.items.length} 个单件记录</small>
                  ) : null}
                </TableCell>
                <TableCell>
                  {names.get(r.storeId) ?? r.storeId}
                  <small>SHEIN · 美国站</small>
                </TableCell>
                <TableCell>{price(o.amount)}</TableCell>
                <TableCell>{timestamp(o.createdAt)}</TableCell>
                <TableCell>
                  <span className={styles.pill}>{orderStatus(o.status)}</span>
                </TableCell>
                <TableCell>
                  {problems.length
                    ? problems.slice(0, 2).join("；")
                    : !open ? "未查询物流"
                    : o.status === 4
                      ? "已发货，轨迹见详情"
                      : o.status === 7
                        ? "待揽收，轨迹见详情"
                        : "轨迹见详情"}
                </TableCell>
                <TableCell>{timestamp(o.needDeliveryAt)}</TableCell>
                {open ? <TableCell>
                  <div className={styles.actions}>
                    <Button size="sm" variant="ghost" onClick={() => open(r)}>
                      详情 / 物流
                    </Button>
                    <PlatformLink />
                  </div>
                </TableCell> : null}
              </TableRow>
            );
          })}
        </TableBody>
      </Table>
    </Card>
  );
}
function Detail({
  kind,
  scope,
  selected,
  readKey,
  historyReadOnly,
  close,
}: {
  kind: ObservationKind;
  scope: ObservationScope;
  selected: ObservationRecord;
  readKey: readonly unknown[];
  historyReadOnly: boolean;
  close: () => void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [pkg, setPkg] = useState("");
  const [copied, setCopied] = useState(false);
  const base = `${kind}/stores/${selected.storeId}/syncs/${selected.syncId}/records/${encodeURIComponent(selected.id)}`;
  const prefix = [
    ...readKey,
    selected.storeId,
    selected.syncId,
    selected.id,
  ];
  const detail = useQuery({
    queryKey: [...prefix, historyReadOnly],
    staleTime: 0, gcTime: 0,
    enabled: !historyReadOnly,
    placeholderData: historyReadOnly ? selected : undefined,
    queryFn: ({ signal }) =>
      observationRequest(base, scope, observationRecordSchema, signal),
    retry: false,
  });
  const savedOrder = detail.data?.shopifyOrder ?? detail.data?.amazonOrder;
  const order = detail.data?.order;
  const trackable = order?.packages.filter((p) => p.id !== "") ?? [];
  const packageID = trackable.some((p) => p.id === pkg)
    ? pkg
    : (trackable[0]?.id ?? "");
  const tracks = useQuery({
    queryKey: [...prefix, "tracks", packageID],
    staleTime: 0, gcTime: 0,
    enabled:
      !historyReadOnly && kind === "orders" &&
      Boolean(packageID) &&
      !detail.isError &&
      !detail.data?.stale,
    queryFn: ({ signal }) =>
      observationRequest(
        `${base}/packages/${encodeURIComponent(packageID)}/track`,
        scope,
        observationTracksSchema,
        signal,
      ),
    retry: false,
  });
  useEffect(() => {
    const element = dialog.current,
      focus = document.activeElement as HTMLElement | null;
    if (element && !element.open) element.showModal();
    return () => {
      element?.close();
      focus?.focus();
    };
  }, []);
  return (
    <dialog
      ref={dialog}
      className={styles.dialog}
      aria-labelledby="observation-detail-title"
      onCancel={close}
      onClose={(event) => {
        // Strict Mode reopens the dialog before its cleanup's queued close event.
        if (!event.currentTarget.open) close();
      }}
    >
      <header>
        <div>
          <h2 id="observation-detail-title">
            {kind === "products" ? "商品详情" : selected.shopifyOrder || selected.amazonOrder ? "订单详情" : "订单详情与物流"}
          </h2>
          <p>{selected.shopifyOrder?.number ?? selected.id}</p>
        </div>
        <Button variant="ghost" aria-label="关闭详情" onClick={close}>
          <X aria-hidden="true" />
        </Button>
      </header>
      {detail.isPending ? (
        <ConsoleState kind="loading" title="正在读取详情…" />
      ) : detail.isError ? (
        <ErrorState
          error={detail.error}
          orderPlatformName={selected.amazonOrder ? "Amazon 美国站" : selected.shopifyOrder ? "Shopify" : undefined}
          retry={() => void detail.refetch()}
        />
      ) : detail.data ? (
        <div className={styles.detailBody}>
          <p className={styles.coverage}>
            取得于 {timestamp(detail.data.observedAt)}。
            {savedOrder ? "显示最近同步保存的订单资料。" : kind === "orders"
              ? detail.data.stale
                ? "平台详情暂不可用，以下为上次保存的陈旧观察；包裹与物流须待平台详情恢复后重新核对。"
                : "包裹来自本次平台只读查询；平台省略的状态和更新时间沿用同来源已保存观察，列表保留原同步观察。"
              : "库存和价格按平台原维度展示，不推算未提供字段。"}
          </p>
          {!historyReadOnly && detail.data.stale ? (
            <Button
              size="sm"
              variant="outline"
              disabled={detail.isFetching}
              onClick={() => void detail.refetch()}
            >
              重试平台详情
            </Button>
          ) : null}
          {savedOrder ? <section>
            <dl className={styles.facts}>
              <dt>平台状态</dt><dd>{savedOrderStatus(savedOrder)}</dd>
              <dt>下单时间</dt><dd>{timestamp(savedOrder.createdAt)}</dd>
              <dt>平台更新时间</dt><dd>{timestamp(savedOrder.updatedAt)}</dd>
            </dl>
            <Table>
              <TableHeader><TableRow><TableHead>商品</TableHead><TableHead>SKU</TableHead><TableHead>下单数量</TableHead></TableRow></TableHeader>
              <TableBody>{savedOrder.items.map(item => <TableRow key={item.id}>
                <TableCell>{item.title || "平台未提供"}</TableCell><TableCell>{item.sku || "平台未提供"}</TableCell><TableCell>{item.quantity}</TableCell>
              </TableRow>)}</TableBody>
            </Table>
          </section> : null}
          {detail.data.product?.skcs.map((skc) => (
            <section key={skc.id}>
              <h3>{skc.title || skc.id}</h3>
              <p>
                SKC {skc.id} · {skc.site || "站点未提供"}
              </p>
              {skc.skus.map((sku) => (
                <Card className={styles.sku} key={sku.id}>
                  <h4>SKU {sku.id}</h4>
                  <p>卖家 SKU：{sku.sellerSku || "平台未提供"}</p>
                  <dl>
                    <dt>售价</dt>
                    <dd>{priceList(sku.prices, false)}</dd>
                    <dt>供货价</dt>
                    <dd>{priceList(sku.costs, false)}</dd>
                    <dt>库存</dt>
                    <dd>
                      {sku.inventory.length ? (
                        <ul>
                          {sku.inventory.map((w, i) => (
                            <li key={`${w.warehouseId}:${i}`}>
                              仓库 {w.warehouseId}：
                              {w.quantity === null ? "平台未提供" : w.quantity}
                            </li>
                          ))}
                        </ul>
                      ) : (
                        "平台未提供"
                      )}
                    </dd>
                  </dl>
                </Card>
              ))}
            </section>
          ))}
          {detail.data.walmartProduct?<section><h3>Walmart 美国站平台事实</h3><dl className={styles.facts}>
            {Object.entries({SKU:detail.data.walmartProduct.sku,WPID:detail.data.walmartProduct.wpid,GTIN:detail.data.walmartProduct.gtin,名称:detail.data.walmartProduct.productName,发布状态:detail.data.walmartProduct.publishedStatus,生命周期:detail.data.walmartProduct.lifecycleStatus,可售状态:detail.data.walmartProduct.availability}).map(([k,v])=><div key={k}><dt>{k}</dt><dd>{v||"平台未返回"}</dd></div>)}
            <dt>售价</dt><dd>{detail.data.walmartProduct.price?`${detail.data.walmartProduct.price.currency} ${detail.data.walmartProduct.price.amount}`:"平台未返回"}</dd>
            <dt>库存</dt><dd>本期未读取库存；可售状态不代表库存数量。</dd></dl><p>取得时间：{timestamp(detail.data.observedAt)}。这些信息是平台观察结果。</p></section>:null}
          {detail.data.temuProduct?<TemuProductFacts product={detail.data.temuProduct}/>:null}
          {order ? (
            <>
              <div className={styles.actions}>
                <PlatformLink />
                <Button
                  variant="outline"
                  onClick={() =>
                    void navigator.clipboard
                      .writeText(order.id)
                      .then(() => setCopied(true))
                      .catch(() => setCopied(false))
                  }
                >
                  <Copy aria-hidden="true" />
                  {copied ? "已复制订单号" : "复制订单号"}
                </Button>
              </div>
              <p>发货、拆包、售后与退款请到 SHEIN 平台完成。</p>
              <dl className={styles.facts}>
                <dt>平台状态</dt>
                <dd>{orderStatus(order.status)}</dd>
                <dt>销售范围</dt>
                <dd>{orderSalesArea(order.salesArea)}</dd>
                <dt>订单金额</dt>
                <dd>{price(order.amount)}</dd>
                <dt>供货价</dt>
                <dd>{price(order.supplyCost)}</dd>
                <dt>下单时间</dt>
                <dd>{timestamp(order.createdAt)}</dd>
                <dt>列表下发时间</dt>
                <dd>{timestamp(order.issuedAt)}</dd>
                <dt>平台更新时间</dt>
                <dd>{timestamp(order.updatedAt)}</dd>
                <dt>发货时限</dt>
                <dd>{timestamp(order.needDeliveryAt)}</dd>
                <dt>交接时限</dt>
                <dd>{timestamp(order.handoverAt)}</dd>
                <dt>预计揽收</dt>
                <dd>{timestamp(order.expectedCollectAt)}</dd>
                <dt>库存模式</dt>
                <dd>
                  {order.stockMode === 1
                    ? "SHEIN 自营库存"
                    : order.stockMode === 2
                      ? "SHEIN 仓履行"
                      : order.stockMode === 3
                        ? "商家仓"
                        : order.stockMode === null
                          ? "平台未提供"
                          : `未识别 (${order.stockMode})`}
                </dd>
                <dt>订单类型</dt>
                <dd>
                  {order.type === 1
                    ? "正常订单"
                    : order.type === 2
                      ? "换货订单"
                      : order.type === 4
                        ? "认证仓转自发货"
                        : order.type === 5
                          ? "认证仓订单"
                          : order.type === null
                            ? "平台未提供"
                            : `未识别 (${order.type})`}
                </dd>
              </dl>
              <section>
                <h3>平台异常</h3>
                {orderProblems(order).length ? (
                  <ul>
                    {orderProblems(order).map((p, i) => (
                      <li key={`${p}:${i}`}>{p}</li>
                    ))}
                  </ul>
                ) : (
                  <p>当前详情没有平台异常标签。</p>
                )}
              </section>
              <section>
                <h3>商品单件记录</h3>
                {order.items.map((it) => (
                  <Card key={it.id} className={styles.sku}>
                    <strong>{it.title || "平台未提供标题"}</strong>
                    <p>
                      单件 ID {it.id} · SKU {it.sku || "未提供"} · 卖家 SKU{" "}
                      {it.sellerSku || "未提供"}
                    </p>
                    <p>
                      {orderStatus(it.status)} · 换货标识{" "}
                      {it.exchangeTag ?? "平台未提供"}
                    </p>
                  </Card>
                ))}
              </section>
              <section>
                <h3>包裹与物流</h3>
                {order.packages
                  .filter((p) => !p.id)
                  .map((p, i) => (
                    <p key={`unknown:${i}`}>
                      包裹号尚未提供，暂不能查询该包裹物流。
                      {p.carrier ? `承运商：${p.carrier}。` : ""}
                      {p.waybill ? `运单：${p.waybill}。` : ""}
                      {p.label ? `标签：${p.label}。` : ""}
                    </p>
                  ))}
                {trackable.length ? (
                  <>
                    <label>
                      选择包裹
                      <Select
                        aria-label="选择包裹"
                        value={packageID}
                        onChange={(e) => setPkg(e.target.value)}
                      >
                        {trackable.map((p) => (
                          <option key={p.id} value={p.id}>
                            {p.id} · {p.waybill || "运单尚未提供"}
                          </option>
                        ))}
                      </Select>
                    </label>
                    {detail.data.stale ? (
                      <p>平台详情恢复后可查询当前包裹物流。</p>
                    ) : tracks.isPending ? (
                      <p role="status">正在查询物流…</p>
                    ) : tracks.isError ? (
                      <ErrorState
                        error={tracks.error}
                        retry={() => void tracks.refetch()}
                      />
                    ) : tracks.data?.some((t) => t.nodes.length) ? (
                      tracks.data.map((t, i) => (
                        <div key={`${t.waybill}:${i}`}>
                          <p>
                            {t.carrier || "承运商未提供"} ·{" "}
                            {t.waybill || "运单未提供"}
                          </p>
                          <ol className={styles.timeline}>
                            {t.nodes.map((n, j) => (
                              <li key={`${n.atMillis}:${j}`}>
                                <time>
                                  {n.atMillis
                                    ? timestamp(
                                        new Date(n.atMillis).toISOString(),
                                      )
                                    : "时间未提供"}
                                </time>
                                <strong>
                                  {n.name || n.code || "平台物流节点"}
                                </strong>
                                <p>{n.description}</p>
                              </li>
                            ))}
                          </ol>
                        </div>
                      ))
                    ) : (
                      <p>平台尚未提供物流轨迹。</p>
                    )}
                  </>
                ) : !order.packages.length ? (
                  <p>平台尚未提供包裹，暂不能查询物流。</p>
                ) : null}
              </section>
            </>
          ) : null}
        </div>
      ) : null}
    </dialog>
  );
}
function PlatformLink() {
  return (
    <a
      className={styles.platformLink}
      href={platformURL}
      target="_blank"
      rel="noopener noreferrer"
    >
      <ExternalLink size={14} aria-hidden="true" />到 SHEIN 处理
    </a>
  );
}
function Thumbnail({ src }: { src: string }) {
  return src ? (
    <Image
      src={src}
      alt=""
      width={48}
      height={48}
      unoptimized
      className={styles.thumbnail}
      loading="lazy"
      referrerPolicy="no-referrer"
    />
  ) : (
    <span className={styles.thumbnail} aria-hidden="true">
      <ShoppingBag size={20} />
    </span>
  );
}
function price(p: ObservationPrice | null | undefined) {
  return p && p.value !== ""
    ? `${p.currency || "币种未提供"} ${p.value}${p.special ? `（促销 ${p.special}）` : ""}`
    : "平台未提供";
}
function priceList(prices: ObservationPrice[], compact = true) {
  const values = [...new Set(prices.map(price))];
  return values.length
    ? `${(compact ? values.slice(0, 3) : values).join(" / ")}${compact && values.length > 3 ? " · 更多见详情" : ""}`
    : "平台未提供";
}
function timestamp(value: string) {
  if (!value) return "平台未提供";
  return (
    new Intl.DateTimeFormat("zh-CN", {
      timeZone: "Asia/Shanghai",
      year: "numeric",
      month: "2-digit",
      day: "2-digit",
      hour: "2-digit",
      minute: "2-digit",
      hour12: false,
    }).format(new Date(value)) + " UTC+8"
  );
}
function coverageNote(code: string) {
  const notes: Record<string, string> = {
    product_site_unknown: "商品站点或状态未提供",
    product_count_changed: "平台计数变化",
    product_count_mismatch: "取得数量与平台计数不符",
    duplicate_platform_identity: "分页成员重复",
    order_site_missing: "部分订单未提供站点",
    order_window_saturated: "订单时间区间达到平台上限",
    duration_limit: "达到同步时长上限",
    page_limit: "达到页数上限",
    amazon_order_page_limit: "达到订单分页上限",
    amazon_order_identity_or_range: "平台返回的部分订单缺少资料或超出同步范围",
    amazon_order_identity_conflict: "平台返回的同一笔订单信息不一致",
    amazon_order_page_incomplete: "平台只返回了部分订单资料",
    amazon_order_pages_incomplete: "订单分页未完成",
  };
  return notes[code] ?? code;
}
function ErrorState({
  error,
  retry,
  orderPlatformName,
}: {
  error: unknown;
  retry: () => void;
  orderPlatformName?: string;
}) {
  const code =
    error instanceof ObservationError ? error.code : "DEPENDENCY_UNAVAILABLE";
  const storeAccessDenied =
    orderPlatformName && (code === "PERMISSION_DENIED" || code === "NOT_FOUND");
  const message = storeAccessDenied
    ? `当前无法查看这家 ${orderPlatformName} 店铺的订单，请核对店铺授权和成员权限`
    : code === "PERMISSION_DENIED"
      ? "没有查看当前企业数据的权限"
      : code === "REVISION_CONFLICT"
        ? "同步范围已变化，请从第一页刷新"
        : code === "NOT_FOUND"
          ? "当前店铺、数据来源或同步已不可访问"
          : code.includes("CONTEXT_CHANGED")
            ? "企业或身份已变化，请重新进入页面"
            : "平台数据暂时不可用";
  return (
    <ConsoleState kind="error" title={message}>
      <Button className="mt-3" variant="outline" onClick={retry}>
        <RefreshCw aria-hidden="true" />
        重试
      </Button>
    </ConsoleState>
  );
}
