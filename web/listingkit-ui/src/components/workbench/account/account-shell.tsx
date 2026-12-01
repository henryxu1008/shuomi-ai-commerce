import Link from "next/link";
import type { ReactNode } from "react";
import { findConsoleRoute } from "@/lib/workbench/console-navigation";
import { ConsolePage } from "../console/console-page";
import styles from "./account.module.css";
import { accountPagePath, isAccountProfilePath } from "./account-page-route";

const profilePath = accountPagePath("profile");
const profileSections = findConsoleRoute(profilePath)?.node.children ?? [];

/** Shared presentation only. Each account leaf retains its own authorization and data reader. */
export function AccountShell({ pathname, title, description, actions, children }: {
  pathname: string;
  title: string;
  description?: ReactNode;
  actions?: ReactNode;
  children: ReactNode;
}) {
  const trail = findConsoleRoute(pathname)?.trail;
  const isProfile = isAccountProfilePath(pathname);
  const aligned = pathname === accountPagePath("overview") || isProfile;
  return <ConsolePage title={title} description={description} actions={actions} className={aligned ? styles.alignedPage : styles.page}
    breadcrumbs={trail?.map(node => ({ label: node.label, href: node.href }))}>
    {isProfile ? <nav className={styles.profileNavigation} aria-label="账户资料导航">
      <Link href={profilePath} prefetch={false} aria-current={pathname === profilePath ? "page" : undefined}>账户概览</Link>
      {profileSections.map(section => <Link key={section.href} href={section.href} prefetch={false}
        aria-current={pathname === section.href ? "page" : undefined}>{section.label}</Link>)}
    </nav> : null}
    {children}
  </ConsolePage>;
}
