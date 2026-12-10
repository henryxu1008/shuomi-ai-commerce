import {isOfflineSheinRecordsAvailable} from "@/lib/server/offline-shein-records-availability";
import { notFound } from "next/navigation";
import { ReportPage } from "@/components/workbench/reports/report-page";
import { ReportPageLayout } from "@/components/workbench/reports/report-page-layout";
import { isReportCenterAvailable, isReportTitleReviewAvailable, isReportSheinTargetAvailable } from "@/lib/server/report-center-availability";
export default async function Page({ params }: { params: Promise<{ view: string }> }) {
  const {view}=await params;
  if(view!=="recent"&&view!=="favorites"&&view!=="all") notFound();
  return isReportCenterAvailable() ? <ReportPage sheinOfflineSourcesAvailable={isOfflineSheinRecordsAvailable()} view={view} titleReviewAvailable={isReportTitleReviewAvailable()} sheinTargetSourcesAvailable={isReportSheinTargetAvailable()} /> : <ReportPageLayout view={view} unavailable />;
}
