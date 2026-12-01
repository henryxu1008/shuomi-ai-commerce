"use client";

import { useQuery } from "@tanstack/react-query";
import { ArrowRight } from "lucide-react";
import Link from "next/link";
import { Card } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import type { AccountBusinessProfile, AccountOrganization, AccountProfile } from "@/lib/api/account";
import { AccountReadError } from "@/lib/api/account";
import { getReferralEarnings } from "@/lib/api/account-referral-economics";
import { formatRetailMoney } from "@/lib/api/retail-prices";
import { accountRoleLabels } from "./account-role-labels";
import styles from "./account-overview.module.css";

export function AccountOverview({ profile, business, organization }: { profile: AccountProfile; business: AccountBusinessProfile | null; organization: AccountOrganization }) {
  const contacts = [
    profile.phoneNumberVerified === true ? "手机" : "",
    profile.emailVerified === true ? "邮箱" : "",
  ].filter(Boolean);
  const identity = accountRoleLabels(organization.roles).join("、") || "未提供角色";
  const earnings = useQuery({ queryKey: ["account", "overview-earnings", profile.userId], queryFn: async ({ signal }) => {
    const result = await getReferralEarnings(profile.userId, AbortSignal.any([signal, AbortSignal.timeout(15000)]));
    if (result.referrer !== profile.userId) throw new AccountReadError(502, "INVALID_UPSTREAM_RESPONSE");
    return result;
  }, retry: false, staleTime: 0, gcTime: 0 });
  const earned = !earnings.isFetching && !earnings.error ? earnings.data : undefined;
  const available = earned ? formatRetailMoney(earned.availableMinor) : null;
  const pending = earned ? formatRetailMoney(earned.pendingMinor) : null;
  const metrics = [
    { label: "账号状态", value: contacts.length ? contacts.join("与") + "已验证" : "待完善", detail: "在账户资料中查看验证状态" },
    { label: "企业状态", value: "当前授权有效", detail: organization.name?.trim() || "当前企业" },
    { label: "推广收益", value: available ? "可用 " + available : "—", detail: pending ? "待结算 " + pending : earnings.isFetching ? "正在读取个人收益…" : "收益读取暂不可用，请进入收益页重试" },
  ];
  const entries = [
    { name: "账户资料", tone: "green", status: profile.displayName?.trim() || "当前账户", description: "维护显示名称、手机、邮箱、经营画像与认证信息。", label: "经营画像", value: business ? "已保存" : "尚未取得", action: "管理资料", href: "/workbench/account/profile" },
    { name: "企业空间", tone: "blue", status: "授权有效", description: "管理成员与权限、资源与额度以及操作记录。", label: "当前身份", value: identity, action: "进入空间", href: "/workbench/account/organization" },
    { name: "推广与收益", tone: "purple", status: "", description: "管理推广入口、收益明细、提现与推广规则。", label: "可用收益", value: available ?? "—", action: "查看收益", href: "/workbench/account/referrals" },
  ];

  return <div className={styles.stack}>
    <Card className={styles.panel} aria-labelledby="account-overview">
      <header className={styles.sectionHeader}>
        <h2 id="account-overview">账户概览</h2><p>查看当前账户、企业与收益状态</p>
      </header>
      <dl className={styles.metrics}>
        {metrics.map(({ label, value, detail }) => <div key={label}>
          <dt>{label}</dt><dd><strong>{value}</strong><small>{detail}</small></dd>
        </div>)}
      </dl>
    </Card>
    <Card className={styles.panel} aria-labelledby="account-management">
      <header className={styles.sectionHeader}>
        <h2 id="account-management">账户管理</h2><p>账户资料、企业协作与推广收益分别管理</p>
      </header>
      <div className={styles.entries}>
        {entries.map(entry => <article key={entry.href} className={styles.entry} data-tone={entry.tone}>
          <header className={styles.entryHeader}><h3>{entry.name}</h3>{entry.status ? <span>{entry.status}</span> : null}</header>
          <p>{entry.description}</p>
          <footer className={styles.entryFooter}>
            <div><span>{entry.label}</span><strong>{entry.value}</strong></div>
            <Button asChild size="sm"><Link href={entry.href} prefetch={false}>{entry.action}</Link></Button>
          </footer>
        </article>)}
      </div>
    </Card>
    <div className={styles.columns}>
      <Card className={styles.panel}>
        <header className={styles.sectionHeader}><h2>最近动态</h2><p>账户相关的重要变化</p></header>
        <p className={styles.activity}>企业操作记录可在企业空间查看。</p>
        <Link className={styles.activityLink} href="/workbench/account/organization/audit" prefetch={false}>查看企业操作记录 <ArrowRight size={14} aria-hidden="true" /></Link>
      </Card>
      <Card className={styles.panel}>
        <header className={styles.sectionHeader}><h2>待关注</h2><p>需要留意的账户事项</p></header>
        <ul className={styles.notices}>
          <li><div><strong>联系方式</strong><p>{contacts.length === 2 ? "手机与邮箱均已验证" : "在账户资料中查看手机与邮箱的验证状态"}</p></div><Link href="/workbench/account/profile/verification" prefetch={false} aria-label="查看联系方式验证">查看</Link></li>
          <li><div><strong>推广收益</strong><p>{pending ? pending + " 待结算，提现须满足实名及审核要求" : "待结算金额以收益页为准"}</p></div><Link href="/workbench/account/referrals" prefetch={false} aria-label="查看推广收益">查看</Link></li>
        </ul>
      </Card>
    </div>
    <details className={styles.provenance}><summary>资料来源与读取时间</summary><p>身份资料来自登录服务，企业角色来自当前企业的授权记录。</p><p>读取时间：<time dateTime={profile.readAt}>{profile.readAt}</time></p></details>
  </div>;
}
