import Link from "next/link";
import type { ReactNode } from "react";
import { findConsoleRoute } from "@/lib/workbench/console-navigation";
import { ConsolePage, ConsoleState } from "../console/console-page";
import { WorkbenchViewNav } from "../console/workbench-view-nav";
import styles from "./report-page.module.css";

const reportRoot = "/workbench/ai/reports";
const views = ["overview", "recent", "favorites", "all"] as const;
export type ReportView = (typeof views)[number];

export const reportViewLabels = {
  overview: "我的报告",
  recent: "最近报告",
  favorites: "收藏报告",
  all: "全部报告",
};

function reportViewPath(view: ReportView) {
  return view === "overview" ? reportRoot : `${reportRoot}/${view}`;
}

export function ReportPageLayout({ view, unavailable = false, children }: {
  view: ReportView;
  unavailable?: boolean;
  children?: ReactNode;
}) {
  const description = view === "overview"
    ? "查找和整理保存在当前企业的报告。"
    : "查阅已保存的报告，收藏重要结果并下载使用。";

  return (
    <ConsolePage
      layout="overview"
      title={reportViewLabels[view]}
      description={unavailable ? undefined : description}
      breadcrumbs={findConsoleRoute(reportViewPath(view))?.trail}
    >
      {unavailable ? (
        <ConsoleState kind="unavailable" title="我的报告尚未启用">当前安装尚未启用报告服务。</ConsoleState>
      ) : (
        <>
          <WorkbenchViewNav className={styles.viewNavigation} label="报告视图">
            {views.map(item => (
              <Link key={item} href={reportViewPath(item)} prefetch={false} aria-current={item === view ? "page" : undefined}>
                {item === "overview" ? "报告概览" : reportViewLabels[item]}
              </Link>
            ))}
          </WorkbenchViewNav>
          {children}
        </>
      )}
    </ConsolePage>
  );
}
