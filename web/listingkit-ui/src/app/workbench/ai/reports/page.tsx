import { ReportPage } from "@/components/workbench/reports/report-page";
import { ReportPageLayout } from "@/components/workbench/reports/report-page-layout";
import { isReportCenterAvailable, isReportTitleReviewAvailable, isReportSheinTargetAvailable } from "@/lib/server/report-center-availability";
import {isOfflineSheinRecordsAvailable} from "@/lib/server/offline-shein-records-availability";
import { reportSourceQuery,reportID } from "@/lib/contracts/report-center";
import { notFound } from "next/navigation";
export default async function Page({ searchParams }: { searchParams?: Promise<Record<string, string | string[] | undefined>> }) {
  const query=await searchParams??{},initialSource=reportSourceQuery(query);
  const initialReport=query.reportId===undefined?undefined:reportID.safeParse(query.reportId);
  if (initialSource===null || (initialReport&&!initialReport.success)) notFound();
  return isReportCenterAvailable() ? <ReportPage initialReport={initialReport?.success?initialReport.data:undefined} titleReviewAvailable={isReportTitleReviewAvailable()} sheinTargetSourcesAvailable={isReportSheinTargetAvailable()} initialSource={initialSource} sheinOfflineSourcesAvailable={isOfflineSheinRecordsAvailable()} /> : <ReportPageLayout view="overview" unavailable />;
}
