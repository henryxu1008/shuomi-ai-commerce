import Link from "next/link";
import type { ReactNode } from "react";
import { findConsoleRoute } from "@/lib/workbench/console-navigation";
import { ConsolePage } from "../console/console-page";
import overviewStyles from "../console/primary-overview.module.css";
import styles from "./account.module.css";
import { accountPagePath, accountSectionPath, usesAlignedAccountChrome } from "./account-page-route";

const navigationLabels = {
  "/workbench/account/profile": ["账户资料导航", "账户概览"],
  "/workbench/account/organization": ["企业空间业务导航", "企业空间"],
  "/workbench/account/referrals": ["推广与收益业务导航", "推广与收益"],
} as const;

/** Shared presentation only. Each account leaf retains its own authorization and data reader. */
export function AccountShell({ pathname, title, description, actions, children }: {
  pathname: string;
  title: string;
  description?: ReactNode;
  actions?: ReactNode;
  children: ReactNode;
}) {
  const trail = findConsoleRoute(pathname)?.trail;
  const section = accountSectionPath(pathname);
  const labels = section ? navigationLabels[section] : undefined;
  const sectionLinks = section ? findConsoleRoute(section)?.node.children : undefined;
  const useSharedLayout = pathname === accountPagePath("overview") ||
    pathname === section ||
    sectionLinks?.some(link => link.href === pathname);
  return <ConsolePage title={title} description={description} actions={actions}
    layout={useSharedLayout ? "overview" : undefined}
    className={useSharedLayout ? undefined : usesAlignedAccountChrome(pathname) ? overviewStyles.alignedPage : styles.page}
    breadcrumbs={trail?.map(node => ({ label: node.label, href: node.href }))}>
    {section && labels ? <nav className={styles.accountNavigation} aria-label={labels[0]}>
      <Link href={section} prefetch={false} aria-current={pathname === section ? "page" : undefined}>{labels[1]}</Link>
      {sectionLinks?.map(link => <Link key={link.href} href={link.href} prefetch={false}
        aria-current={pathname === link.href ? "page" : trail?.some(node => node.href === link.href) ? "location" : undefined}>{link.label}</Link>)}
    </nav> : null}
    {children}
  </ConsolePage>;
}
