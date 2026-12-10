"use client";

import Link from "next/link";
import type {ReactNode} from "react";
import {useWorkbenchContext} from "@/components/providers/workbench-context-provider";
import {Button} from "@/components/ui/button";
import {cn} from "@/lib/utils/cn";
import {findConsoleRoute} from "@/lib/workbench/console-navigation";
import {ConsolePage, ConsoleState} from "../console/console-page";
import {SkillManager} from "./skill-manager";
import {WorkbenchViewNav,workbenchViewPage} from "../console/workbench-view-nav";
import styles from "./skills.module.css";
import introStyles from "../data-services/data-services-overview.module.css";
import homeStyles from "../console/primary-introduction.module.css";

export type SkillCategory = "official" | "mine" | "team";
const root = "/workbench/agents/skills";
const officialPath = `${root}/official`;
const managementPath = `${officialPath}/manage`;
const categories = [
  {id: "official", label: "官方模板", path: `${root}/official`, description: "查找平台提供的技能模板。"},
  {id: "mine", label: "我的技能", path: `${root}/mine`, description: "管理个人技能，或提交团队审核。"},
  {id: "team", label: "团队技能", path: `${root}/team`, description: "查看和管理当前企业的技能。"},
] as const;

export function SkillLibraryPage({expectedUserId, category, maintenance=false, initialSkillId}: {expectedUserId: string; category: SkillCategory; maintenance?: boolean; initialSkillId?: string}) {
  const ctx = useWorkbenchContext();
  const current = categories.find(item => item.id === category)!;
  const authenticationFailed = [ctx.error, ctx.blockingError].some(error => error?.code === "AUTHENTICATION_REQUIRED");
  const identityChanged = !!ctx.user && ctx.user.id !== expectedUserId;
  const organizationReady = !ctx.error && !ctx.blockingError && !ctx.isLoading && !ctx.isSwitching && !ctx.selectionRequired && !!ctx.user && !!ctx.effectiveOrganization;
  const organization = organizationReady ? ctx.effectiveOrganization : null;
  const breadcrumbs = findConsoleRoute(maintenance ? managementPath : current.path)?.trail;
  const renderPage = (content: ReactNode, canManageOfficial = false) => <ConsolePage
    layout={maintenance ? undefined : "overview"}
    className={cn(introStyles.page, homeStyles.page, styles.libraryPage, maintenance && styles.managementPage, maintenance && workbenchViewPage)}
    title={maintenance ? "管理官方模板" : current.label}
    description={category === "official" ? undefined : <>{current.description}{category === "team" && organization && <span className={styles.organization}>当前企业：{organization.name}</span>}</>}
    breadcrumbs={breadcrumbs}
    actions={maintenance
      ? <Button asChild variant="outline"><Link href={officialPath} prefetch={false}>返回官方模板</Link></Button>
      : canManageOfficial && <Button asChild variant="outline"><Link href={managementPath} prefetch={false}>管理官方模板</Link></Button>}>
    {!maintenance && <WorkbenchViewNav label="技能库分类">{categories.map(item => <Link key={item.id} href={item.path} prefetch={false} aria-label={item.label} aria-current={item.id === category ? "page" : undefined}>{item.label}</Link>)}</WorkbenchViewNav>}
    {content}
  </ConsolePage>;

  if (authenticationFailed || identityChanged) {
    return renderPage(<ConsoleState kind="error" title={identityChanged ? "登录身份已变化" : "登录已失效"}><Button asChild variant="outline"><Link href={`/login?returnTo=${encodeURIComponent(maintenance ? managementPath : current.path)}`} prefetch={false}>重新登录</Link></Button></ConsoleState>);
  }
  if (ctx.isSwitching || category === "team" && ctx.isLoading) {
    return renderPage(<ConsoleState kind="loading" title="正在确认当前企业"/>);
  }
  if (category === "team" && (ctx.error || ctx.blockingError)) {
    return renderPage(<ConsoleState kind="error" title="企业上下文不可用"><Button onClick={() => void ctx.retry()}>重新确认</Button></ConsoleState>);
  }
  if (category === "team" && !organization) {
    return renderPage(<ConsoleState kind="unavailable" title="请先选择企业">团队技能属于当前企业，选择企业后按已有权限管理。</ConsoleState>);
  }
  return <SkillManager key={JSON.stringify([expectedUserId, ctx.user?.id, organization?.id, ctx.permissions, category, maintenance, initialSkillId])}
    scope={{userId: expectedUserId, organizationId: organization?.id}}
    home={category === "team" ? "organization" : "personal"}
    initialSpace={category === "official" ? "official" : category === "team" ? "organization" : "personal"}
    canConfigure={organizationReady && ctx.permissions.includes("workbench.agent.configure")}
    presentation="page" maintenance={maintenance} initialSkillId={initialSkillId} renderPage={renderPage}/>;
}
