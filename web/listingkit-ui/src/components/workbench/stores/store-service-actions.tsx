"use client";
import { useId, useRef, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Button } from "@/components/ui/button";
import { ResourceDialog } from "../resources/resource-dialog";
import {
  servicePendingSchema,
  useResourcePending,
} from "../resources/resource-pending";
import { getCommercialResources } from "@/lib/api/commercial-billing";
import {
  getMemberResources,
  type MemberResourceScope,
} from "@/lib/api/member-resources";
import {
  activateWorkbenchStoreService,
  renewWorkbenchStoreService,
  reactivateWorkbenchStoreService,
  WorkbenchAPIError,
  type WorkbenchStore,
} from "@/lib/api/workbench-stores";
import styles from "../resources/resources.module.css";
type Command = {
  action: "activate" | "renew" | "reactivate";
  periods: number;
  version: number;
  key: string;
};
export function StoreServiceActions({
  store,
  scope,
  administrator,
  canWrite,
  connected,
  onChanged,
}: {
  store: WorkbenchStore;
  scope: MemberResourceScope;
  administrator: boolean;
  canWrite: boolean;
  connected: boolean;
  onChanged: () => Promise<unknown>;
}) {
  const client = useQueryClient();
  const [open, setOpen] = useState(false);
  const [periods, setPeriods] = useState("1");
  const verificationId = useId();
  const pending = useResourcePending(
    scope,
    ["service", store.id],
    servicePendingSchema,
  );
  const [currentOperation, setOperation] = useState<{
    command: Command;
    unknown: boolean;
  } | null>(null);
  const operation =
    currentOperation ??
    (pending.command ? { command: pending.command, unknown: true } : null);
  const [message, setMessage] = useState("");
  const busy = useRef(false);
  const balance = useQuery({
    queryKey: [
      "workbench",
      "commercial-resources",
      scope.expectedUserId,
      scope.expectedOrganizationId,
      "store-service",
    ],
    queryFn: ({ signal }) =>
      getCommercialResources(
        scope.expectedUserId,
        scope.expectedOrganizationId,
        signal,
      ),
    enabled: open && administrator,
    retry: false,
    gcTime: 0,
    staleTime: 0,
  });
  const members = useQuery({
    queryKey: [
      "workbench",
      scope.expectedUserId,
      scope.expectedOrganizationId,
      "member-resources",
      "store-service",
    ],
    queryFn: ({ signal }) => getMemberResources(scope, signal),
    enabled: open && !administrator,
    retry: false,
    gcTime: 0,
    staleTime: 0,
  });
  const resource =
    !balance.isFetching && !balance.isError
      ? balance.data?.resources.find(
          (v) => v.resource_type === "store_renewal_period",
        )
      : undefined;
  const own =
    !members.isFetching && !members.isError
      ? members.data?.members.find(
          (member) => member.userId === scope.expectedUserId,
        )
      : undefined;
  const available = administrator
    ? resource?.state === "recorded"
      ? resource.available
      : resource?.state === "not_recorded"
        ? "0"
        : null
    : (own?.periods.free ?? null);
  const fundingRead = administrator ? balance : members;
  const action =
    store.serviceStatus === "active"
      ? "renew"
      : store.serviceStatus === "expired" || store.serviceStatus === "suspended"
        ? "reactivate"
        : "activate";
  const displayedAction = operation?.command.action ?? action;
  const label =
    displayedAction === "activate"
      ? "开通服务"
      : displayedAction === "renew"
        ? "续费服务"
        : "恢复服务";
  const canStart = action !== "activate" || connected;
  const valid =
    canStart &&
    pending.ready &&
    /^[1-9][0-9]?$/.test(periods) &&
    Number(periods) <= 12 &&
    available !== null &&
    BigInt(periods) <= BigInt(available);
  async function write(command: Command) {
    if (busy.current) return;
    const recovering = pending.command !== null;
    if (!recovering && command.action === "activate" && !connected) return;
    try {
      pending.persist(command);
    } catch {
      setMessage("无法保存原操作，请先恢复浏览器存储；本次没有发送新命令。");
      return;
    }
    busy.current = true;
    setOperation({ command, unknown: false });
    setMessage("");
    try {
      const args = [
        store.id,
        command.version,
        command.key,
        scope.expectedOrganizationId,
        scope.expectedUserId,
      ] as const;
      const result =
        command.action === "activate"
          ? await activateWorkbenchStoreService(...args)
          : command.action === "renew"
            ? await renewWorkbenchStoreService(
                store.id,
                command.periods,
                ...(args.slice(1) as [number, string, string, string]),
              )
            : await reactivateWorkbenchStoreService(
                store.id,
                command.periods,
                ...(args.slice(1) as [number, string, string, string]),
              );
      pending.clear(command);
      setOperation(null);
      setMessage(
        `服务已更新：到期 ${result.serviceExpiresAt}，本次扣 ${result.quantity} 期，原资金池余额 ${result.resourceBalanceAfter} 期。`,
      );
      await Promise.all([
        onChanged(),
        client.invalidateQueries({
          queryKey: [
            "workbench",
            "commercial-resources",
            scope.expectedUserId,
            scope.expectedOrganizationId,
          ],
        }),
        client.invalidateQueries({
          queryKey: [
            "workbench",
            scope.expectedUserId,
            scope.expectedOrganizationId,
            "member-resources",
          ],
        }),
      ]);
      setOpen(false);
    } catch (error) {
      const unknown =
        error instanceof WorkbenchAPIError &&
        (error.status === 0 ||
          error.status >= 500 ||
          error.code === "INVALID_WORKBENCH_RESPONSE");
      const shopifyRejected =
        store.platform === "shopify" &&
        error instanceof WorkbenchAPIError &&
        error.code === "SHOPIFY_SERVICE_CHARGE_REJECTED";
      if (!shopifyRejected && (recovering || unknown)) {
        setOperation({ command, unknown: true });
        setMessage("服务办理结果未确认，预留保持，不能另建操作。请核对原店铺和期数。");
      } else {
        try {
          pending.clear(command);
          setOperation(null);
        } catch {
          setOperation({ command, unknown: true });
        }
        setMessage(
          shopifyRejected
            ? "原操作未扣减期数。请核对 Shopify 店铺与连接后重新确认。"
            : error instanceof WorkbenchAPIError &&
                error.code === "RESOURCE_INSUFFICIENT_BALANCE"
              ? "可用续费期数不足。"
              : error instanceof WorkbenchAPIError &&
                  error.code === "STORE_CONNECTION_NOT_CONNECTED"
                ? (store.platform === "shopify"
                  ? "无法核实 Shopify 授权。请检查店铺连接后重新确认服务操作。"
                  : "开通前必须完成平台官方连接。")
                : "服务操作未完成，请刷新店铺并确认权限后重试。",
        );
      }
    } finally {
      busy.current = false;
    }
  }
  return (
    <section className="mt-4 space-y-3" aria-label="店铺服务续费">
      <p className="text-sm text-muted-foreground">
        {administrator
          ? "管理员代续费从企业未分配期数扣减。"
          : "成员续费从本人已分配期数扣减。"}
        {store.platform === "shopify"
          ? "1 期为 30 天，办理服务时会核实 Shopify 授权。"
          : "1 期为 30 天，首次开通需要真实平台连接。"}
      </p>
      {canWrite &&
      store.recordStatus !== "deleting" ? (
        <Button
          disabled={!canStart && !(store.platform === "shopify" && operation?.unknown)}
          onClick={() => {
            setOpen(true);
            setMessage("");
          }}
        >
          {label}
        </Button>
      ) : null}
      {message && !open ? <p role="status">{message}</p> : null}
      {open ? (
        <ResourceDialog
          title={label}
          onClose={() => setOpen(false)}
          locked={operation !== null}
        >
          <p>
            {store.name} · {administrator ? "企业未分配期数" : "本人已分配期数"}
          </p>
          {fundingRead.isFetching || fundingRead.isPending ? (
            <p role="status">正在读取可用期数…</p>
          ) : fundingRead.isError || available === null ? (
            <div role="alert">
              <p>
                {fundingRead.isError
                  ? "可用期数读取失败，请重试。"
                  : "当前未取得可用期数，请重试或联系管理员。"}
              </p>
              <Button variant="outline" onClick={() => void fundingRead.refetch()}>
                重新读取期数
              </Button>
            </div>
          ) : (
            <p>可用 {available} 期</p>
          )}
          <label className={styles.dialogField}>
            本次续费期数
            <input
              value={operation?.command.periods ?? (action === "activate" ? "1" : periods)}
              disabled={action === "activate" || operation !== null}
              inputMode="numeric"
              maxLength={2}
              onChange={(e) => setPeriods(e.target.value)}
            />
            <small>30 天 / 期；单次最多 12 期。</small>
          </label>
          <p>
            已有效的服务从当前到期时间延长；到期后从本次开通时间计算。续费不会自动授权平台发布。
          </p>
          {operation ? (
            <p id={verificationId}>
              待核实的原操作是为 {store.name} {label} {operation.command.periods} 期。
              将沿用原请求。若此前未完成，可能继续提交并扣减期数。
            </p>
          ) : null}
          {message ? <p role="alert">{message}</p> : null}
          {pending.error ? (
            <p role="alert">
              原操作记录不可读取，已暂停新操作。请恢复浏览器存储后重试。
            </p>
          ) : null}
          <div className={styles.dialogFooter}>
            <Button
              variant="outline"
              disabled={operation !== null}
              onClick={() => setOpen(false)}
            >
              取消
            </Button>
            {operation?.unknown ? (
              <Button aria-describedby={verificationId} onClick={() => void write(operation.command)}>
                按原请求{label}
              </Button>
            ) : (
              <Button
                disabled={!valid || operation !== null}
                onClick={() =>
                  void write({
                    action,
                    periods: action === "activate" ? 1 : Number(periods),
                    version: store.version,
                    key: crypto.randomUUID(),
                  })
                }
              >
                确认{label}
              </Button>
            )}
          </div>
        </ResourceDialog>
      ) : null}
    </section>
  );
}
