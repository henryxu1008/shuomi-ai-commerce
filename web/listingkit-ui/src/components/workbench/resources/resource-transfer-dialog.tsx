"use client";
import { useId, useMemo, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Button } from "@/components/ui/button";
import { getCommercialResources } from "@/lib/api/commercial-billing";
import {
  getMemberDataPrices,
  quoteMemberData,
  transferMemberResource,
  MemberResourceError,
  resourceInteger,
  type MemberResourceScope,
  type MemberResourceEntry,
  type MemberTransferInput,
  type MemberDataQuote,
} from "@/lib/api/member-resources";
import { ResourceDialog } from "./resource-dialog";
import { transferPendingSchema, useResourcePending } from "./resource-pending";
import { roles, name, position, failure } from "./member-resource-view";
import styles from "./resources.module.css";
type TransferCommand = {
  memberId: string;
  input: MemberTransferInput;
  key: string;
};
export function TransferDialog({
  member,
  memberAvailable,
  action,
  scope,
  onClose,
  onChanged,
}: {
  member: MemberResourceEntry;
  memberAvailable: boolean;
  action: "allocate" | "reclaim";
  scope: MemberResourceScope;
  onClose: () => void;
  onChanged: () => Promise<void>;
}) {
  const [type, setType] = useState<MemberTransferInput["resourceType"]>(
    "store_renewal_period",
  );
  const [quantity, setQuantity] = useState("");
  const [amount, setAmount] = useState("");
  const [offerId, setOfferId] = useState("");
  const [quote, setQuote] = useState<MemberDataQuote | null>(null);
  const [message, setMessage] = useState("");
  const verificationId = useId();
  const memberCommand = useMemo(
    () => transferPendingSchema.refine((command) => command.memberId === member.memberId),
    [member.memberId],
  );
  const pending = useResourcePending(
    scope,
    ["transfer", member.memberId],
    memberCommand,
  );
  const [currentOperation, setOperation] = useState<{
    command: TransferCommand;
    unknown: boolean;
  } | null>(null);
  const operation =
    currentOperation ??
    (pending.command ? { command: pending.command, unknown: true } : null);
  const [quoting, setQuoting] = useState(false);
  const busy = useRef(false);
  const balances = useQuery({
    queryKey: [
      "workbench",
      "commercial-resources",
      scope.expectedUserId,
      scope.expectedOrganizationId,
      "allocation",
    ],
    queryFn: ({ signal }) =>
      getCommercialResources(
        scope.expectedUserId,
        scope.expectedOrganizationId,
        signal,
      ),
    retry: false,
    gcTime: 0,
    staleTime: 0,
  });
  const prices = useQuery({
    queryKey: [
      "workbench",
      scope.expectedUserId,
      scope.expectedOrganizationId,
      "member-data-prices",
    ],
    queryFn: ({ signal }) => getMemberDataPrices(scope, signal),
    enabled: type === "data_row" && action === "allocate",
    retry: false,
    gcTime: 0,
    staleTime: 0,
  });
  const selectedOffer = offerId
    ? prices.data?.offers.find((offer) => offer.offerId === offerId)
    : prices.data?.offers[0];
  const pricesAvailable = prices.isSuccess && !prices.isFetching;
  const holding = position(member, type);
  const balance =
    !balances.isPending && !balances.isFetching && !balances.isError
      ? balances.data?.resources.find((b) => b.resource_type === type)
      : undefined;
  const limit =
    action === "reclaim"
      ? holding.free
      : balance?.state === "recorded"
        ? balance.available
        : balance?.state === "not_recorded"
          ? "0"
          : null;
  const dataAmount = type === "data_row" && action === "allocate";
  const count = dataAmount ? (quote?.quantity ?? "") : quantity;
  const valid =
    memberAvailable &&
    pending.ready &&
    resourceInteger.safeParse(count).success &&
    count !== "0" &&
    limit !== null &&
    BigInt(count) <= BigInt(limit) &&
    (!dataAmount || !!quote);
  async function preview() {
    if (quoting || operation || !pricesAvailable || !selectedOffer || selectedOffer.unitPriceMinor === "0") return;
    setQuoting(true);
    setMessage("");
    setQuote(null);
    try {
      if (!/^(0|[1-9][0-9]*)(\.[0-9]{1,2})?$/.test(amount))
        throw new Error("invalid amount");
      const [whole, fraction = ""] = amount.split(".");
      const minor = (
        BigInt(whole) * BigInt(100) +
        BigInt(fraction.padEnd(2, "0"))
      ).toString();
      setQuote(
        await quoteMemberData(
          scope,
          selectedOffer.offerId,
          minor,
        ),
      );
    } catch (error) {
      setMessage(failure(error));
    } finally {
      setQuoting(false);
    }
  }
  async function write(command: TransferCommand) {
    if (busy.current) return;
    const recovering = pending.command !== null;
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
      const result = await transferMemberResource(
        scope,
        command.memberId,
        command.input,
        command.key,
      );
      pending.clear(command);
      setOperation(null);
      await onChanged();
      if (command.input.action === "reclaim" && result.debtRepaid !== "0") {
        setMessage(
          `已回收，偿还企业欠额 ${result.debtRepaid}，转入未分配余额 ${result.netCredit}。`,
        );
      } else onClose();
    } catch (error) {
      if (
        recovering ||
        (error instanceof MemberResourceError && error.outcome === "unknown")
      ) {
        setOperation({ command, unknown: true });
        // Quote validation can race a previous submission. A failed check
        // does not establish that the original transfer never committed.
        setMessage(
          error instanceof MemberResourceError && error.code === "QUOTE_EXPIRED"
            ? "原报价已失效或暂时无法读取，分配结果仍待核实。请稍后按原请求继续。"
            : "操作结果未确认。请核对原操作，期间不能创建新的分配或回收。",
        );
      } else {
        try {
          pending.clear(command);
          setOperation(null);
        } catch {
          setOperation({ command, unknown: true });
        }
        setMessage(failure(error));
      }
    } finally {
      busy.current = false;
    }
  }
  function confirm() {
    if (!valid || operation) return;
    if (dataAmount && quote && Date.parse(quote.expiresAt) <= Date.now()) {
      setQuote(null);
      setMessage("报价已失效，请重新换算。");
      return;
    }
    void write({
      memberId: member.memberId,
      input: {
        resourceType: type,
        action,
        quantity: count,
        expectedVersion: holding.version,
        ...(dataAmount && quote ? { quoteId: quote.quoteId } : {}),
      },
      key: crypto.randomUUID(),
    });
  }
  const original = operation?.command.input;
  const canDefer = operation?.unknown && pending.command?.key === operation.command.key;
  const locked = operation !== null && !canDefer;
  const allocating = (original?.action ?? action) === "allocate";
  const title = allocating ? "分配资源" : "回收资源";
  // Both entry points share a single pending transfer per member. A restored
  // command has no matching draft, so never show the new form in its place.
  const showForm = !original || (
    original.action === action && original.resourceType === type &&
    original.quantity === count && original.quoteId === quote?.quoteId
  );
  const form = (
    <>
      <label className={styles.dialogField}>
        资源类型
        <select
          value={type}
          disabled={operation !== null || quoting}
          onChange={(event) => {
            setType(event.target.value as MemberTransferInput["resourceType"]);
            setQuantity("");
            setQuote(null);
            setMessage("");
          }}
        >
          <option value="store_renewal_period">续费期数</option>
          <option value="data_row">数据额度</option>
        </select>
      </label>
      <section className={styles.allocationSection}>
        <h3>{type === "data_row" ? "数据额度" : "续费期数"}</h3>
        {memberAvailable ? (
          <p>
            成员可用 {holding.free} {type === "data_row" ? "条" : "期"} ·{" "}
            {action === "reclaim" ? `本次可回收 ${limit} · ` : null}
            预留 {holding.reserved}
          </p>
        ) : (
          <p role="alert">
            当前成员资源尚未确认，请等待读取完成；若读取失败，请关闭弹窗并刷新成员资源后重试。
          </p>
        )}
        {action === "allocate" ? (
          balances.isPending || balances.isFetching ? (
            <p role="status">正在读取管理员可用余额…</p>
          ) : balances.isError || limit === null ? (
            <div role="alert">
              <p>
                {balances.isError
                  ? "管理员可用余额读取失败，请重试。"
                  : "当前未取得管理员可用余额，请重新读取。"}
              </p>
              <Button variant="outline" onClick={() => void balances.refetch()}>
                重新读取管理员余额
              </Button>
            </div>
          ) : (
            <p>管理员可用 {limit}</p>
          )
        ) : null}
        {dataAmount ? (
          <>
            <label className={styles.dialogField}>
              数据价格
              <select
                value={selectedOffer?.offerId ?? ""}
                disabled={
                  operation !== null || quoting || !pricesAvailable || !prices.data?.offers.length
                }
                onChange={(event) => {
                  setOfferId(event.target.value);
                  setQuote(null);
                }}
              >
                {!selectedOffer ? (
                  <option value="" disabled>
                    请选择当前数据价格
                  </option>
                ) : null}
                {prices.data?.offers.map((offer) => (
                  <option key={offer.offerId} value={offer.offerId}>
                    {offer.offerId} · {offer.unitPriceMinor} 分/条
                  </option>
                ))}
              </select>
            </label>
            {prices.isPending || prices.isFetching ? (
              <p role="status">正在读取数据价格…</p>
            ) : prices.isError ? (
              <p role="alert">数据价格读取失败，请重试。</p>
            ) : !prices.data?.offers.length ? (
              <p role="alert">当前未配置可用的数据价格，不能开始新换算。</p>
            ) : null}
            {prices.isError || prices.isFetching ? (
              <Button
                variant="outline"
                disabled={operation !== null || quoting || prices.isFetching}
                onClick={() => void prices.refetch()}
              >
                重新读取数据价格
              </Button>
            ) : null}
            {selectedOffer?.unitPriceMinor === "0" ? <p role="status">当前单价为零，不能按金额换算条数。零价资源领取请使用企业资源购买的数量入口。</p> : null}
            <label className={styles.dialogField}>
              分配金额（元）
              <input
                value={amount}
                inputMode="decimal"
                maxLength={21}
                disabled={operation !== null || quoting || selectedOffer?.unitPriceMinor === "0"}
                onChange={(event) => {
                  setAmount(event.target.value);
                  setQuote(null);
                }}
              />
            </label>
            <Button
              variant="outline"
              disabled={
                operation !== null || quoting || !pricesAvailable || !selectedOffer || selectedOffer.unitPriceMinor === "0"
              }
              onClick={() => void preview()}
            >
              {quoting ? "换算中…" : "换算数据条数"}
            </Button>
            {quote ? (
              <p className={styles.conversion}>
                预计换算：{quote.quantity} 条 · 余数 {quote.remainderMinor} 分 ·
                价格版本 {quote.pricingVersion}
                <small>
                  报价有效至 {quote.expiresAt}
                  ；这里只从企业已有数据条数分配，不扣钱包。
                </small>
              </p>
            ) : null}
          </>
        ) : (
          <label className={styles.dialogField}>
            {type === "data_row" ? "本次条数" : "本次期数"}
            <input
              value={quantity}
              inputMode="numeric"
              maxLength={19}
              disabled={operation !== null}
              onChange={(event) => setQuantity(event.target.value)}
            />
            {type === "store_renewal_period" ? <small>30 天 / 期</small> : null}
          </label>
        )}
      </section>
      <p className={styles.readOnly}>
        {action === "reclaim"
          ? "仅可回收未预留、未消费的资源。企业有欠额时优先偿还，净额回到未分配余额。"
          : "换算数量不能超过管理员可用的未分配余额；成员月度 AI 点数上限在下方单独设置。"}
      </p>
    </>
  );
  return (
    <ResourceDialog title={title} onClose={onClose} locked={locked}>
      {original ? (
        <section className={styles.allocationSection} id={verificationId}>
          <h3>
            {allocating ? "向" : "从"} {name(member)} {allocating ? "分配" : "回收"}
            {original.resourceType === "data_row" ? "数据额度" : "续费期数"}{" "}
            {original.quantity} {original.resourceType === "data_row" ? "条" : "期"}
          </h3>
          <p>将沿用原请求。若此前未完成，可能继续提交这次{allocating ? "分配" : "回收"}。</p>
          {canDefer ? (
            <p>原操作待核实。关闭弹窗后，请在本标签页重新打开该成员的资源操作继续处理。</p>
          ) : null}
        </section>
      ) : (
        <p>
          {name(member)} ·{" "}
          {member.roles.map((role) => roles[role] ?? role).join("、")}
        </p>
      )}
      {showForm ? form : null}
      {message ? <p role="alert">{message}</p> : null}
      {pending.error ? (
        <p role="alert">
          原操作记录不可读取，已暂停新操作。请恢复浏览器存储后重试。
        </p>
      ) : null}
      <div className={styles.dialogFooter}>
        <Button
          variant="outline"
          disabled={locked}
          onClick={onClose}
        >
          {canDefer ? "稍后处理" : "取消"}
        </Button>
        {operation?.unknown ? (
          <Button aria-describedby={verificationId} onClick={() => void write(operation.command)}>
            {allocating ? "按原请求继续分配" : "按原请求继续回收"}
          </Button>
        ) : (
          <Button
            disabled={!valid || operation !== null || quoting}
            onClick={confirm}
          >
            {operation
              ? "提交中…"
              : action === "allocate"
                ? "确认分配"
                : "确认回收"}
          </Button>
        )}
      </div>
    </ResourceDialog>
  );
}
