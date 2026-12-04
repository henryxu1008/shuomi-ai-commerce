"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import Link from "next/link";
import { Megaphone } from "lucide-react";
import { QRCodeSVG } from "qrcode.react";
import { useEffect, useRef, useState, useSyncExternalStore } from "react";

import { useWorkbenchContext } from "@/components/providers/workbench-context-provider";
import { Button } from "@/components/ui/button";
import {
  completeReferralRegistration,
  createAccountReferralCode,
  getAccountReferrals,
  ReferralRequestError,
  type ReferralReceipt,
} from "@/lib/api/referrals";
import { AccountReadError } from "@/lib/api/account";
import { cancelReferralWithdrawal, createReferralPayoutMethod, getReferralEarnings, getReferralPayoutMethods, getReferralRules, getReferralWithdrawals, requestReferralWithdrawal, type PayoutMethod, type ReferralEarnings, type ReferralRules, type ReferralWithdrawal } from "@/lib/api/account-referral-economics";
import { AccountShell } from "../account/account-shell";
import { ConsoleState } from "../console/console-page";
import styles from "./referrals.module.css";

export type ReferralView = "overview" | "complete" | "center" | "earnings" | "withdrawals" | "rules";
type PayoutMethodInput = { type: "ALIPAY" | "BANK_TRANSFER"; displayName: string; destination: string };
type UnknownReferralWrite =
  | { kind: "payout-method"; input: PayoutMethodInput; idempotencyKey: string }
  | { kind: "withdrawal"; input: { amountMinor: string; payoutMethodId: string; expectedVersion: string }; idempotencyKey: string }
  | { kind: "cancel"; withdrawalId: string; expectedVersion: string; idempotencyKey: string };
type ReferralWithdrawalState = ReferralWithdrawal | Awaited<ReturnType<typeof getReferralWithdrawals>>["withdrawals"][number];
const withdrawalStatusLabel: Record<ReferralWithdrawalState["status"], string> = {
  REQUESTED: "待审核",
  APPROVED: "审核通过，待打款",
  PAID: "已打款",
  CANCELED: "已取消",
  REJECTED: "审核未通过",
};
type EarningEntry = NonNullable<ReferralEarnings["entries"]>[number];
const earningTypeLabel: Record<EarningEntry["entryType"], string> = {
  COMMISSION: "推广佣金",
  REFUND_ADJUSTMENT: "退款调整",
  CHARGEBACK_ADJUSTMENT: "拒付调整",
  REVERSAL: "撤销收益",
};
const referralPaths: Record<ReferralView, string> = {
  overview: "/workbench/account/referrals",
  complete: "/workbench/account/referrals/complete",
  center: "/workbench/account/referrals/center",
  earnings: "/workbench/account/referrals/earnings",
  withdrawals: "/workbench/account/referrals/withdrawals",
  rules: "/workbench/account/referrals/rules",
};
const referralTitles: Record<ReferralView, string> = { overview: "推广与收益", complete: "完成注册", center: "推广中心", earnings: "收益明细", withdrawals: "提现管理", rules: "推广规则" };

function ReferralManagementLinks() {
  const links = [
    ["center", "查看推广码和邀请人数", "查看推广"],
    ["earnings", "查看近期收益和结算状态", "查看收益明细"],
    ["withdrawals", "管理收款方式和提现申请", "管理提现"],
    ["rules", "了解收益结算和提现条件", "查看推广规则"],
  ] as const;
  return (
    <nav className={styles.entryGrid} aria-label="推广管理入口">
      {links.map(([view, description, action]) => (
        <article className={styles.entryCard} key={view}>
          <div><h2>{referralTitles[view]}</h2><p>{description}</p></div>
          <Button asChild variant="outline"><Link href={referralPaths[view]} prefetch={false}>{action}</Link></Button>
        </article>
      ))}
    </nav>
  );
}

export function ReferralsPage({ mode, view = mode, expectedUserId, registrationAvailable = true }: { mode: "overview" | "complete"; view?: ReferralView; expectedUserId: string; registrationAvailable?: boolean }) {
  const context = useWorkbenchContext();
  const [leaving, setLeaving] = useState(false);
  useEffect(() => {
    const onClick = (event: MouseEvent) => {
      const link = event.target instanceof Element ? event.target.closest("a") : null;
      if (link && new URL(link.href, window.location.href).pathname === "/api/zitadel-auth/logout") setLeaving(true);
    };
    document.addEventListener("click", onClick, true);
    return () => document.removeEventListener("click", onClick, true);
  }, []);
  const pathname = referralPaths[view];
  const title = referralTitles[view];
  const description = view === "complete" ? "确认这次注册使用的邀请信息。" : view === "center" ? "查看你的推广码、邀请链接和邀请人数。" : view === "earnings" ? "查看推广收益、结算进度和每笔金额变动。" : view === "withdrawals" ? "登记收款方式，申请提现并查看进度。" : view === "rules" ? "了解如何推广、赚取佣金和申请提现。" : "查看推广码状态、邀请人数、收益和提现进度。";
  const authError = [context.error, context.blockingError].some((error) => error?.code === "AUTHENTICATION_REQUIRED");
  const identityChanged = Boolean(context.user && context.user.id !== expectedUserId);
  if (leaving || authError || identityChanged)
    return <AccountShell pathname={pathname} title={title} description={description}><IdentityError returnTo={pathname} /></AccountShell>;

  const actions = view === "earnings" || view === "withdrawals"
    ? <Button asChild variant="outline"><Link href={referralPaths.rules} prefetch={false}>查看推广规则</Link></Button>
    : undefined;
  const content = <ScopedReferrals key={`${view}:${expectedUserId}`} mode={mode} view={view} expectedUserId={expectedUserId} registrationAvailable={registrationAvailable} />;
  return (
    <AccountShell pathname={pathname} title={title} description={description} actions={actions}>
      {content}
    </AccountShell>
  );
}

function ScopedReferrals({ mode, view, expectedUserId, registrationAvailable }: { mode: "overview" | "complete"; view: ReferralView; expectedUserId: string; registrationAvailable: boolean }) {
  const queryClient = useQueryClient();
  const [receipt, setReceipt] = useState<ReferralReceipt | null>(null);
  const mutationController = useRef<AbortController | null>(null);
  useEffect(() => () => mutationController.current?.abort(), []);
  const queryKey = ["account", "referrals", expectedUserId] as const;
  const projection = useQuery({
    queryKey,
    queryFn: ({ signal }) => getAccountReferrals(expectedUserId, signal),
    gcTime: 0,
    staleTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    enabled: view !== "earnings" && view !== "rules",
  });
  const earnings = useQuery({
    queryKey: ["account", "referral-earnings", expectedUserId] as const,
    queryFn: async ({ signal }) => {
      const result = await getReferralEarnings(expectedUserId, signal);
      if (result.referrer !== expectedUserId || result.entries?.some(entry => entry.referrer !== expectedUserId)) {
        throw new AccountReadError(502, "INVALID_UPSTREAM_RESPONSE");
      }
      return result;
    },
    gcTime: 0,
    staleTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    enabled: view === "earnings" || (view === "overview" && projection.isSuccess),
  });
  const rules = useQuery({
    queryKey: ["account", "referral-rules"] as const,
    queryFn: ({ signal }) => getReferralRules(expectedUserId, signal),
    gcTime: 0,
    staleTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    enabled: view === "rules",
  });
  const payoutMethods = useQuery({
    queryKey: ["account", "referral-payout-methods", expectedUserId] as const,
    queryFn: ({ signal }) => getReferralPayoutMethods(expectedUserId, signal),
    gcTime: 0,
    staleTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    enabled: view === "withdrawals" && projection.data?.earnings.availability === "available",
  });
  const withdrawalHistory = useQuery({
    queryKey: ["account", "referral-withdrawals", expectedUserId] as const,
    queryFn: ({ signal }) => getReferralWithdrawals(expectedUserId, signal),
    gcTime: 0,
    staleTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    enabled: ["overview", "withdrawals"].includes(view),
  });
  const [amountMinor, setAmountMinor] = useState("");
  const [payoutMethodId, setPayoutMethodId] = useState("");
  const [payoutType, setPayoutType] = useState<"ALIPAY" | "BANK_TRANSFER">("ALIPAY");
  const [payoutDisplayName, setPayoutDisplayName] = useState("");
  const [payoutDestination, setPayoutDestination] = useState("");
  const [withdrawalResult, setWithdrawalResult] = useState<ReferralWithdrawalState | null>(null);
  const [unknownWrite, setUnknownWrite] = useState<UnknownReferralWrite | null>(null);
  const [reconcilingUnknownWrite, setReconcilingUnknownWrite] = useState(false);
  const payoutMethodAttempt = useRef<Extract<UnknownReferralWrite, { kind: "payout-method" }> | null>(null);
  const withdrawalAttempt = useRef<Extract<UnknownReferralWrite, { kind: "withdrawal" }> | null>(null);
  const cancelAttempt = useRef<Extract<UnknownReferralWrite, { kind: "cancel" }> | null>(null);
  const reconcileUnknownWrite = async () => {
    const pending = unknownWrite;
    if (!pending || reconcilingUnknownWrite) return;
    setReconcilingUnknownWrite(true);
    try {
      if (pending.kind === "payout-method") {
        await createReferralPayoutMethod(expectedUserId, pending.input, pending.idempotencyKey);
        await queryClient.fetchQuery({ queryKey: ["account", "referral-payout-methods", expectedUserId] as const, queryFn: ({ signal }) => getReferralPayoutMethods(expectedUserId, signal), staleTime: 0 });
        createPayoutMethod.reset();
        payoutMethodAttempt.current = null;
        setUnknownWrite(null);
        return;
      }
      if (pending.kind === "withdrawal") {
        const result = await requestReferralWithdrawal(expectedUserId, pending.input, pending.idempotencyKey);
        const [, withdrawals] = await Promise.all([
          queryClient.fetchQuery({ queryKey, queryFn: ({ signal }) => getAccountReferrals(expectedUserId, signal), staleTime: 0 }),
          queryClient.fetchQuery({ queryKey: ["account", "referral-withdrawals", expectedUserId] as const, queryFn: ({ signal }) => getReferralWithdrawals(expectedUserId, signal), staleTime: 0 }),
        ]);
        withdrawal.reset();
        withdrawalAttempt.current = null;
        setWithdrawalResult(withdrawals.withdrawals.find((item) => item.id === result.id) ?? result);
        setUnknownWrite(null);
        return;
      }
      const result = await cancelReferralWithdrawal(expectedUserId, pending.withdrawalId, pending.expectedVersion, pending.idempotencyKey);
      const [, withdrawals] = await Promise.all([
        queryClient.fetchQuery({ queryKey, queryFn: ({ signal }) => getAccountReferrals(expectedUserId, signal), staleTime: 0 }),
        queryClient.fetchQuery({ queryKey: ["account", "referral-withdrawals", expectedUserId] as const, queryFn: ({ signal }) => getReferralWithdrawals(expectedUserId, signal), staleTime: 0 }),
      ]);
      if (pending.kind === "cancel") {
        cancelWithdrawal.reset();
        cancelAttempt.current = null;
        setWithdrawalResult(withdrawals.withdrawals.find((item) => item.id === pending.withdrawalId) ?? result);
      }
      setUnknownWrite(null);
    } catch {
      // Keep the lock when reconciliation itself fails; the provider fact is still unknown.
    } finally {
      setReconcilingUnknownWrite(false);
    }
  };
  const selectedPayoutMethod = payoutMethods.data?.methods.find((item) => item.methodId === payoutMethodId) ?? payoutMethods.data?.methods[0];
  const withdrawal = useMutation({
    mutationFn: () => {
      const currentEarnings = projection.data?.earnings;
      if (!currentEarnings || currentEarnings.availability !== "available") throw new Error("earnings unavailable");
      if (!selectedPayoutMethod) throw new Error("payout method unavailable");
      const input = { amountMinor, payoutMethodId: selectedPayoutMethod.methodId, expectedVersion: currentEarnings.version };
      const idempotencyKey = crypto.randomUUID();
      withdrawalAttempt.current = { kind: "withdrawal", input, idempotencyKey };
      return requestReferralWithdrawal(expectedUserId, input, idempotencyKey);
    },
    onSuccess: (result) => { withdrawalAttempt.current = null; setUnknownWrite(null); setWithdrawalResult(result); setAmountMinor(""); void queryClient.invalidateQueries({ queryKey }); void queryClient.invalidateQueries({ queryKey: ["account", "referral-payout-methods", expectedUserId] }); void queryClient.invalidateQueries({ queryKey: ["account", "referral-withdrawals", expectedUserId] }); },
    onError: (error) => { const attempt = withdrawalAttempt.current; if (error instanceof AccountReadError && error.outcome === "unknown" && attempt) setUnknownWrite(attempt); else withdrawalAttempt.current = null; },
  });
  const cancelTarget = withdrawalResult?.status==="REQUESTED"?withdrawalResult:withdrawalHistory.data?.withdrawals.find((item) => item.status === "REQUESTED"&&item.id!==withdrawalResult?.id);
  const createPayoutMethod = useMutation({
    mutationFn: () => { const input = { type: payoutType, displayName: payoutDisplayName, destination: payoutDestination }; const idempotencyKey = crypto.randomUUID(); payoutMethodAttempt.current = { kind: "payout-method", input, idempotencyKey }; return createReferralPayoutMethod(expectedUserId, input, idempotencyKey); },
    onSuccess: () => { payoutMethodAttempt.current = null; setUnknownWrite(null); setPayoutDisplayName(""); setPayoutDestination(""); void queryClient.invalidateQueries({ queryKey: ["account", "referral-payout-methods", expectedUserId] }); },
    onError: (error) => { const attempt = payoutMethodAttempt.current; if (error instanceof AccountReadError && error.outcome === "unknown" && attempt) setUnknownWrite(attempt); else payoutMethodAttempt.current = null; },
  });
  const cancelWithdrawal = useMutation({
    mutationFn: () => {
      if (!cancelTarget || cancelTarget.status !== "REQUESTED") throw new Error("withdrawal not cancelable");
      const idempotencyKey = crypto.randomUUID();
      cancelAttempt.current = { kind: "cancel", withdrawalId: cancelTarget.id, expectedVersion: cancelTarget.version, idempotencyKey };
      return cancelReferralWithdrawal(expectedUserId, cancelTarget.id, cancelTarget.version, idempotencyKey);
    },
    onSuccess: (result) => { cancelAttempt.current = null; setUnknownWrite(null); setWithdrawalResult(result); void queryClient.invalidateQueries({ queryKey }); void queryClient.invalidateQueries({ queryKey: ["account", "referral-withdrawals", expectedUserId] }); },
    onError: (error) => { const attempt = cancelAttempt.current; if (error instanceof AccountReadError && error.outcome === "unknown" && attempt) setUnknownWrite(attempt); else cancelAttempt.current = null; },
  });
  const createCode = useMutation({
    mutationFn: async () => {
      mutationController.current?.abort();
      mutationController.current = new AbortController();
      return createAccountReferralCode(expectedUserId, mutationController.current.signal);
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey }),
  });
  const complete = useMutation({
    mutationFn: async () => {
      mutationController.current?.abort();
      mutationController.current = new AbortController();
      return completeReferralRegistration(expectedUserId, mutationController.current.signal);
    },
    onSuccess: (result) => { setReceipt(result); void queryClient.invalidateQueries({ queryKey }); },
  });

  if (view === "rules") {
    if (rules.isPending || rules.isFetching) return <ConsoleState kind="loading" title="正在加载推广规则" />;
    if (rules.isError && isIdentityError(rules.error)) return <IdentityError returnTo={referralPaths.rules} />;
    if (rules.isError || !rules.data) return <ReferralError error={rules.error} />;
    return <ReferralRulesView data={rules.data} />;
  }
  if (view === "earnings") {
    if (earnings.isPending || earnings.isFetching) return <ConsoleState kind="loading" title="正在加载收益明细" />;
    if (earnings.isError && isIdentityError(earnings.error)) return <IdentityError returnTo={referralPaths.earnings} />;
    if (earnings.isError || !earnings.data) return <ReferralError error={earnings.error} />;
    return <EarningsView data={earnings.data} />;
  }
  if (projection.isPending || projection.isFetching) return <ConsoleState kind="loading" title="正在加载推广信息">请稍候。</ConsoleState>;
  if (projection.isError && isIdentityError(projection.error)) return <IdentityError returnTo={referralPaths[view]} />;
  if (projection.isError && !receipt) return <ReferralError error={projection.error} />;
  if (projection.isError) return <div className={styles.pageBody}><section className={styles.notice} role="status"><strong>推广关系已确认</strong><p>确认时间：{formatTime(receipt!.boundAt)}</p></section><ConsoleState kind="error" title="推广汇总暂不可用"><p>本次确认已完成。请稍后再查看推广汇总。</p></ConsoleState></div>;
  const latestWithdrawalStatus = withdrawalResult?.status ?? cancelTarget?.status;
  const data = projection.data;
  const hasReferralCode = data.codeAvailability === "available";
  const effectiveAvailableMinor = data.earnings.availability === "available" ? addMinor(data.earnings.availableMinor, data.earnings.adjustmentMinor) : null;
  const showOverview = view === "overview" || view === "complete";
  const showCenter = view === "center";
  const registrationPath = showCenter && hasReferralCode ? `/referrals/register?code=${encodeURIComponent(data.code)}` : "";
  const showWithdrawals = view === "withdrawals";
  const referralCount = <article className={styles.metric}><span>已建立推广关系</span><strong>{data.count}</strong><small>通过你的推广链接或推广码成功注册的人数</small></article>;
  return <div className={styles.pageBody}>
    {mode === "complete" ? <section className={styles.notice} aria-labelledby="complete-title">
      <h2 id="complete-title">确认注册时的邀请信息</h2>
      <p>请用刚完成注册的账号确认。确认时会检查该账号是否已完成验证，确认后邀请人无法更改。</p>
      {receipt ? <div role="status"><strong>推广关系已确认</strong><p>确认时间：{formatTime(receipt.boundAt)}</p></div> : <Button type="button" onClick={() => complete.mutate()} disabled={complete.isPending}>{complete.isPending ? "正在确认…" : "确认邀请信息"}</Button>}
      {complete.isError ? <ReferralError error={complete.error} compact /> : null}
    </section> : null}
    {view === "overview" ? <section className={styles.overviewIdentity} aria-label="推广账户">
      <div className={styles.referralMark} aria-hidden="true"><Megaphone size={22} /></div>
      <div><h2>个人推广账户</h2><p>邀请、收益和提现记录按当前登录账户统计。</p></div>
    </section> : null}
    {showOverview || showCenter || showWithdrawals ? <section className={showCenter ? styles.centerMetrics : showWithdrawals ? styles.withdrawalMetrics : view === "overview" ? styles.referralSummary + " " + styles.overviewMetrics : styles.overviewMetrics} aria-label={showCenter ? "推广数据摘要" : showWithdrawals ? "提现概览" : "推广与收益概览"}>
      {showCenter ? referralCount : null}
      {showCenter ? <article className={styles.metric}><span>有效注册</span><strong className={styles.unavailable}>未提供</strong><small>暂未提供有效注册人数</small></article> : null}
      {showCenter ? <article className={styles.metric}><span>付费用户</span><strong className={styles.unavailable}>未提供</strong><small>暂未提供付费人数</small></article> : null}
      {showOverview || showWithdrawals ? <article className={styles.metric}><span>可提现收益</span><strong className={data.earnings.availability === "available" ? undefined : styles.unavailable}>{effectiveAvailableMinor === null ? "暂不可用" : formatMinor(effectiveAvailableMinor)}</strong><small>{data.earnings.availability === "available" ? "已结算，已计入退款和拒付调整" : "暂时查不到可提现金额"}</small></article> : null}
      {showOverview || showCenter ? <article className={styles.metric}><span>待结算收益</span><strong className={data.earnings.availability === "available" ? undefined : styles.unavailable}>{data.earnings.availability === "available" ? formatMinor(data.earnings.pendingMinor) : "暂不可用"}</strong><small>{data.earnings.availability === "available" ? "等待结算的推广收益" : "暂时查不到待结算金额"}</small></article> : null}
      {showOverview ? referralCount : null}
      {showOverview ? <article className={styles.metric}><span>推广码状态</span><strong className={styles.unavailable}>{data.codeAvailability === "available" ? "已创建" : data.codeAvailability === "not_created" ? "未创建" : "未提供"}</strong><small>前往推广中心查看或创建推广码</small></article> : null}
      {showWithdrawals ? <article className={styles.metric}><span>提现申请占用金额</span><strong className={data.earnings.availability === "available" ? undefined : styles.unavailable}>{data.earnings.availability === "available" ? formatMinor(data.earnings.reservedMinor) : "暂不可用"}</strong><small>{data.earnings.availability === "available" ? "已用于提现申请的收益" : "暂时查不到这笔金额"}</small></article> : null}
      {showWithdrawals ? <article className={styles.metric}><span>累计提现</span><strong className={styles.unavailable}>未提供</strong><small>暂未提供累计提现金额</small></article> : null}
    </section> : null}
    {showOverview ? <section className={styles.overviewSections} aria-label="推广与收益管理">
      {view === "complete" ? <ReferralManagementLinks /> : null}
      {view === "overview" ? <section className={styles.overviewEntry} aria-labelledby="referral-entry-title">
        <div><h2 id="referral-entry-title">推广入口与业务概览</h2><p>在推广中心查看推广码、邀请链接与推广关系。</p></div>
        <Button asChild size="sm"><Link href={referralPaths.center} prefetch={false}>进入推广中心</Link></Button>
      </section> : null}
      <div className={styles.activityGrid} aria-label="收益和提现记录">
        <article className={styles.activityTableCard}>
          <div><h2>近期收益动态</h2><p>{view === "overview" ? "显示最近五条收益记录。" : "每笔收益可在收益明细查看。"}</p></div>
          {view === "overview" ? earnings.isPending || earnings.isFetching ? <p role="status">正在读取近期收益…</p>
            : earnings.isError || !earnings.data ? <p>近期收益暂时无法读取，请稍后重试。</p>
            : <ReferralEarningsTable entries={earnings.data.entries?.slice(0, 5)} label="近期收益动态表格，可横向滚动" /> : null}
          <Button asChild size="sm" variant="outline"><Link href={referralPaths.earnings} prefetch={false}>查看全部收益明细</Link></Button>
        </article>
        {view === "overview" ? <article className={styles.withdrawalActivity}>
          <div><h2>提现状态</h2>{withdrawalHistory.isPending ? <p>正在加载提现记录…</p> : withdrawalHistory.isError ? <p role="alert">提现记录暂不可用，请稍后重试。</p> : withdrawalHistory.data?.withdrawals.length === 0 ? <p>暂无提现申请。</p> : <ul>{withdrawalHistory.data?.withdrawals.slice(0, 3).map(item => <li key={item.id}>{formatMinor(item.amountMinor)} · {withdrawalStatusLabel[item.status]} · {formatTime(item.updatedAt)}</li>)}</ul>}</div>
          <Button asChild size="sm" variant="outline"><Link href={referralPaths.withdrawals} prefetch={false}>管理提现</Link></Button>
        </article> : null}
      </div>
    </section> : null}
    {showCenter ? <>
      <section className={styles.centerWorkspace} aria-label="推广中心信息">
        <section className={styles.codeCard} aria-label="我的推广信息">
          <div>
            <h2 id="code-title">我的推广</h2>
            <p>分享推广链接或推广码，好友完成注册并通过验证后会计入你的邀请人数。</p>
            {hasReferralCode ? <>
              <label>推广链接<code>{registrationPath}</code></label>
              <label>推广码<code>{data.code}</code></label>
              {registrationAvailable && <ShareReferralLink registrationPath={registrationPath} />}
            </> : <p>尚未创建推广码。</p>}
          </div>
          {!hasReferralCode
            ? <Button type="button" onClick={() => createCode.mutate()} disabled={createCode.isPending}>{createCode.isPending ? "正在创建…" : "创建推广码"}</Button>
            : !registrationAvailable && <span className={styles.unavailable}>注册入口暂不可用</span>}
        </section>
        <section className={styles.codeCard} aria-label="推广转化"><div><h2 id="conversion-title">推广转化</h2><p>已确认的邀请人数见页面上方。下列数据暂未提供。</p><ol className={styles.conversionSteps}><li><span>访问</span><strong className={styles.unavailable}>未提供</strong></li><li><span>注册</span><strong className={styles.unavailable}>未提供</strong></li><li><span>付费</span><strong className={styles.unavailable}>未提供</strong></li><li><span>收益</span><strong className={styles.unavailable}>金额未提供</strong></li></ol></div></section>
      </section>
      <section className={styles.codeCard} aria-labelledby="center-earnings-title"><div><h2 id="center-earnings-title">收益记录</h2><p>每笔金额变动可在收益明细查看。</p><div className={styles.earningsTableWrap} role="region" aria-label="收益记录表格，可横向滚动" tabIndex={0}><table className={styles.earningsTable}><thead><tr><th>时间</th><th>事件</th><th>来源</th><th>金额</th><th>状态</th></tr></thead><tbody><tr><td colSpan={5} className={styles.emptyCell}>此处暂不显示收益记录</td></tr></tbody></table></div></div></section>
    </> : null}
    {showWithdrawals ? <>
      <section className={styles.codeCard} aria-labelledby="withdrawal-history-title"><div><h2 id="withdrawal-history-title">提现记录</h2>{withdrawalHistory.isPending ? <p>正在加载提现记录…</p> : withdrawalHistory.isError ? <p className={styles.error} role="alert">提现记录暂不可用，请稍后重试。</p> : <div className={styles.earningsTableWrap} role="region" aria-label="提现记录表格，可横向滚动" tabIndex={0}><table className={styles.earningsTable}><thead><tr><th>更新时间</th><th>申请金额</th><th>状态</th></tr></thead><tbody>{withdrawalHistory.data?.withdrawals.length ? withdrawalHistory.data.withdrawals.map(item => <tr key={item.id}><td>{formatTime(item.updatedAt)}</td><td>{formatMinor(item.amountMinor)}</td><td>{withdrawalStatusLabel[item.status]}</td></tr>) : <tr><td colSpan={3} className={styles.emptyCell}>暂无提现申请。</td></tr>}</tbody></table></div>}</div></section>
      <section className={styles.codeCard} aria-labelledby="payout-account-title"><div><h2 id="payout-account-title">收款账户</h2>{data.earnings.availability !== "available" ? <p className={styles.unavailable}>暂时查不到收益和收款账户，请稍后再试。</p> : payoutMethods.isPending ? <p>正在加载收款方式…</p> : payoutMethods.isError ? <p className={styles.error} role="alert">收款方式暂不可用，请稍后重试。</p> : payoutMethods.data?.methods.length ? <ul>{payoutMethods.data.methods.map(method => <li key={method.methodId}>{method.displayName} · {method.maskedDestination}</li>)}</ul> : <p className={styles.unavailable}>尚未登记收款账户。</p>}</div></section>
      <section className={styles.withdrawalCard} aria-labelledby="withdrawal-title"><div><h2 id="withdrawal-title">申请提现</h2><p>提现最低 ¥100，申请后由工作人员审核。结算前请完成邮箱和手机号验证。</p></div>{unknownWrite ? <div className={styles.notice} role="alert"><strong>操作结果待核实</strong><p>上一次操作可能已提交。请点击「刷新提现状态」核实结果，避免重复提交。</p><Button type="button" variant="outline" onClick={() => void reconcileUnknownWrite()} disabled={reconcilingUnknownWrite}>{reconcilingUnknownWrite ? "正在刷新提现状态…" : "刷新提现状态"}</Button></div> : null}{data.earnings.availability !== "available" ? <p className={styles.unavailable} role="status">暂时查不到收益，无法查看收款方式或申请提现。请稍后再试。</p> : payoutMethods.isPending ? <p>正在加载收款方式…</p> : payoutMethods.isError ? <p className={styles.error} role="alert">收款方式暂不可用，请稍后重试。</p> : payoutMethods.data?.methods.length === 0 ? <form className={styles.form} onSubmit={event => { event.preventDefault(); createPayoutMethod.mutate(); }}><p className={styles.unavailable}>请先登记一个收款方式。</p><label>渠道<select value={payoutType} onChange={event => setPayoutType(event.target.value as "ALIPAY" | "BANK_TRANSFER")} disabled={unknownWrite !== null}><option value="ALIPAY">支付宝</option><option value="BANK_TRANSFER">银行转账</option></select></label><label>名称<input value={payoutDisplayName} onChange={event => setPayoutDisplayName(event.target.value)} required maxLength={128} disabled={unknownWrite !== null} /></label><label>账号或收款地址<input value={payoutDestination} onChange={event => setPayoutDestination(event.target.value)} required maxLength={512} disabled={unknownWrite !== null} /></label><Button type="submit" disabled={createPayoutMethod.isPending || unknownWrite !== null}>{createPayoutMethod.isPending ? "登记中…" : "登记收款方式"}</Button>{createPayoutMethod.isError ? <ReferralError error={createPayoutMethod.error} compact /> : null}</form> : <form className={styles.form} onSubmit={event => { event.preventDefault(); withdrawal.mutate(); }}><label>金额（分）<input inputMode="numeric" pattern="[0-9]*" value={amountMinor} onChange={event => setAmountMinor(event.target.value)} placeholder="10000" disabled={data.earnings.availability !== "available" || withdrawal.isPending || unknownWrite !== null} /></label><label>收款方式<select value={selectedPayoutMethod?.methodId ?? ""} onChange={event => setPayoutMethodId(event.target.value)} disabled={withdrawal.isPending || unknownWrite !== null}>{payoutMethods.data?.methods.map((item: PayoutMethod) => <option key={item.methodId} value={item.methodId}>{item.displayName} · {item.maskedDestination}</option>)}</select></label><Button type="submit" disabled={data.earnings.availability !== "available" || withdrawal.isPending || unknownWrite !== null || amountMinor === "" || !selectedPayoutMethod}>{withdrawal.isPending ? "提交中…" : "申请提现"}</Button>{withdrawal.isError ? <ReferralError error={withdrawal.error} compact /> : null}{latestWithdrawalStatus ? <div className={styles.notice} role="status"><p>提现状态：{withdrawalStatusLabel[latestWithdrawalStatus]}。</p>{cancelTarget?<p>申请编号：{cancelTarget.id}</p>:null}{cancelTarget?.status === "REQUESTED" ? <Button type="button" variant="outline" onClick={() => cancelWithdrawal.mutate()} disabled={cancelWithdrawal.isPending || unknownWrite !== null}>{cancelWithdrawal.isPending ? "正在取消…" : "取消提现申请"}</Button> : null}{cancelWithdrawal.isError ? <ReferralError error={cancelWithdrawal.error} compact /> : null}</div> : null}</form>}</section>
    </> : null}
    {createCode.isError ? <ReferralError error={createCode.error} compact /> : null}
    <p className={styles.observed}>查询时间：{formatTime(data.generatedAt)}</p>
  </div>;
}

function ReferralRulesView({ data }: { data: ReferralRules }) {
  const personalKycRequired = data.schemaVersion === "referral-rules-v2" && data.personalKycRequired;
  return <div className={styles.pageBody}>
    <section className={styles.ruleNotice} aria-labelledby="referral-rules-current-title">
      <h2 id="referral-rules-current-title">当前推广规则</h2>
      <p>推广前请了解下方的佣金比例、结算周期、提现条件和推广规范。</p>
    </section>
    <section className={styles.ruleGrid} aria-label="规则说明">
      <article className={styles.ruleCard}><h2>推广关系如何建立</h2><p>好友通过你的推广链接或推广码注册，并通过账号验证后，会计入你的邀请人数。</p></article>
      <article className={styles.ruleCard}><h2>哪些订单产生收益</h2><p>佣金按平台已确认结算的付款计算。发生退款或拒付时，相关收益会随之调整。</p></article>
      <article className={styles.ruleCard}><h2>收益如何计算</h2><strong className={styles.ruleValue}>{formatCommissionRate(data.commissionRateBps)}</strong><p>佣金按上方比例计算，实际金额可在收益明细查看。</p></article>
      <article className={styles.ruleCard}><h2>结算与退款处理</h2><strong className={styles.ruleValue}>{data.settlementPeriodDays} 天</strong><p>新产生的佣金从付款结算确认起满 {data.settlementPeriodDays} 天后可进入结算。已有收益沿用原定的结算时间。发生退款或拒付时，相关收益会随之调整。</p></article>
      <article className={styles.ruleCard}><h2>提现规则</h2><strong className={styles.ruleValue}>{formatMinor(data.minimumWithdrawalMinor)}</strong><p>{personalKycRequired ? `最低申请金额为 ${formatMinor(data.minimumWithdrawalMinor)}。申请前还需完成个人实名认证、满足提现条件，并提供有效的收款方式。申请由工作人员审核。` : `最低申请金额为 ${formatMinor(data.minimumWithdrawalMinor)}。提交时会检查你是否满足提现条件、收款方式是否有效。申请由工作人员审核。`}</p></article>
      <article className={styles.ruleCard}>
        <h2>违规推广处理</h2>
        <p>请真实、准确地介绍平台服务，不得虚构功能、价格、优惠或收益承诺，也不得冒充平台官方。</p>
        <p>禁止批量虚假注册、刷单或伪造交易以获取推广收益；不得发送垃圾信息、反复骚扰他人，或未经授权使用他人品牌、内容及个人信息。</p>
        <p>退款或拒付会影响对应的推广收益。提现须符合申请条件，并由工作人员审核。</p>
      </article>
    </section>
  </div>;
}

function EarningsView({ data }: { data: ReferralEarnings }) {
  const effectiveAvailableMinor = addMinor(data.availableMinor, data.adjustmentMinor);
  return <div className={styles.pageBody}>
    <section className={styles.earningsGrid} aria-label="收益概览">
      <article className={styles.metric}><span>可用收益</span><strong>{formatMinor(effectiveAvailableMinor)}</strong><small>可用余额已包含退款与拒付调整</small></article>
      <article className={styles.metric}><span>待结算</span><strong>{formatMinor(data.pendingMinor)}</strong><small>等待结算周期完成</small></article>
      <article className={styles.metric}><span>冻结中</span><strong>{formatMinor(data.reservedMinor)}</strong><small>已用于提现申请</small></article>
      <article className={styles.metric}><span>退款 / 拒付调整</span><strong>{formatMinor(data.adjustmentMinor)}</strong><small>因退款或拒付而变动的金额</small></article>
    </section>
    <section className={styles.codeCard} aria-labelledby="earnings-detail-title"><div><h2 id="earnings-detail-title">收益明细</h2><p>更新时间：{data.updatedAt ? formatTime(data.updatedAt) : "未提供"}</p><div className={styles.filters} role="group" aria-label="收益筛选"><label>时间范围<select disabled><option>暂不可用</option></select></label><label>收益类型<select disabled><option>暂不可用</option></select></label><span>暂不支持按时间或收益类型筛选。</span></div><ReferralEarningsTable entries={data.entries} label="逐笔收益记录，可横向滚动" /><p>明细最多显示最近 {data.entryLimit} 条记录。上方金额按全部记录汇总。</p></div></section>
  </div>;
}

function ReferralEarningsTable({ entries, label }: { entries?: readonly EarningEntry[]; label: string }) {
  return <div className={styles.earningsTableWrap} role="region" aria-label={label} tabIndex={0}>
    <table className={styles.earningsTable}>
      <thead><tr><th>时间</th><th>收益类型</th><th>金额</th><th>关联编号</th></tr></thead>
      <tbody>{entries?.length ? entries.map(entry => <tr key={entry.entryId}>
        <td>{formatTime(entry.occurredAt)}</td><td>{earningTypeLabel[entry.entryType]}</td><td>{formatMinor(entry.amountMinor)}</td><td>{entry.referenceId}</td>
      </tr>) : <tr><td colSpan={4} className={styles.emptyCell}>暂无可显示的收益明细。</td></tr>}</tbody>
    </table>
  </div>;
}

// The origin is fixed for the lifetime of this page and only available in the browser.
const subscribeToOrigin = () => () => {};

function ShareReferralLink({ registrationPath }: { registrationPath: string }) {
  const origin = useSyncExternalStore(subscribeToOrigin, () => window.location.origin, () => "");
  const url = origin ? new URL(registrationPath, origin).href : "";
  const [copied, setCopied] = useState(false);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(url);
      setCopied(true);
    } catch {
      setCopied(false);
    }
  };
  return <div className={styles.shareActions}>
    {url && <QRCodeSVG className={styles.shareQr} value={url} size={176} marginSize={4} level="M" role="img" aria-label="扫码打开推广邀请注册页" />}
    <div className={styles.shareControls}>
      {url && <p>扫码打开邀请注册页</p>}
      <Button type="button" variant="outline" disabled={!url} onClick={() => void copy()}>{copied ? "已复制" : "复制链接"}</Button>
      <span role="status">{copied ? "推广链接已复制到剪贴板。" : ""}</span>
    </div>
  </div>;
}

function IdentityError({ returnTo = referralPaths.overview }: { returnTo?: string }) {
  return <ConsoleState kind="error" title="登录身份已变化"><p>请重新登录后查看你的推广信息。</p><Button asChild variant="outline"><Link href={`/login?returnTo=${encodeURIComponent(returnTo)}`} prefetch={false}>重新登录</Link></Button></ConsoleState>;
}

function ReferralError({ error, compact = false }: { error: unknown; compact?: boolean }) {
  const code = error instanceof ReferralRequestError || error instanceof AccountReadError ? error.code : "DEPENDENCY_UNAVAILABLE";
  const title: Record<string, string> = {
    AUTHENTICATION_REQUIRED: "登录已失效", IDENTITY_CONTEXT_CHANGED: "登录身份已变化", RESULT_UNVERIFIED: "操作结果待核实",
    referral_authentication_required: "登录已失效", referral_verification_pending: "请先完成账号验证",
    referral_expired: "注册确认期限已结束", referral_conflict: "无法确认本次邀请关系",
    referral_outcome_unknown: "暂时无法确认操作结果", REFERRALS_NOT_CONFIGURED: "推广服务暂不可用",
    CONFLICT: "提现状态已变化", PAYOUT_ELIGIBILITY_UNMET: "未满足提现条件", INVALID_TRANSITION: "提现状态不允许该操作", DEPENDENCY_UNAVAILABLE: "推广服务暂不可用", DEADLINE_EXCEEDED: "等待时间过长",
  };
  const unknownOutcome = ["referral_outcome_unknown", "RESULT_UNVERIFIED", "DEADLINE_EXCEEDED"].includes(code) || error instanceof AccountReadError && error.outcome === "unknown";
  const definiteRejection = ["CONFLICT", "PAYOUT_ELIGIBILITY_UNMET", "INVALID_TRANSITION"].includes(code);
  const message = unknownOutcome ||
    compact && ["DEPENDENCY_UNAVAILABLE", "INVALID_UPSTREAM_RESPONSE"].includes(code)
    ? "还无法确认操作结果。请先核实当前状态，避免重复提交。"
    : definiteRejection ? "本次操作未完成。请刷新提现状态，确认后再试。"
    : "请稍后重试。";
  const content = <><strong>{title[code] ?? "操作未完成"}</strong><p>{message}</p></>;
  return compact ? <div className={styles.error} role="alert">{content}</div> : <ConsoleState kind="error" title={title[code] ?? "操作未完成"}><p>{message}</p></ConsoleState>;
}

function isIdentityError(error: unknown) {
  return (error instanceof ReferralRequestError || error instanceof AccountReadError) && ["AUTHENTICATION_REQUIRED", "IDENTITY_CONTEXT_CHANGED", "referral_authentication_required"].includes(error.code);
}

function formatTime(value: string) {
  return new Intl.DateTimeFormat("zh-CN", { dateStyle: "medium", timeStyle: "short", timeZone: "Asia/Shanghai" }).format(new Date(value));
}
function formatMinor(value: string) {
  const negative = value.startsWith("-");
  const digits = negative ? value.slice(1) : value;
  const padded = digits.padStart(3, "0");
  return `${negative ? "-" : ""}¥${padded.slice(0, -2)}.${padded.slice(-2)}`;
}
function formatCommissionRate(value: number) {
  return `${new Intl.NumberFormat("zh-CN", { maximumFractionDigits: 2 }).format(value / 100)}%`;
}

function addMinor(left: string, right: string) {
  return (BigInt(left) + BigInt(right)).toString();
}
