import { isReportCenterAvailable, isReportTitleReviewAvailable } from "@/lib/server/report-center-availability";
import {nativeRunDestinationAvailability} from "@/lib/server/native-run-destination-availability";
import { connection } from "next/server";
import { PendingTitleReviewPageContent } from "@/components/workbench/task-center/pending-title-review-page";
import { configuredProductReviewOrigin } from "@/lib/server/product-title-review-request";
import {isAgentConfigurationAvailable} from "@/lib/server/agent-configuration-origin";
export default async function Page({ searchParams }: { searchParams: Promise<{ proposal_id?: string | string[] }> }) {
  await connection();
  const query = await searchParams;
  return <PendingTitleReviewPageContent titleReportAvailable={isReportCenterAvailable()&&isReportTitleReviewAvailable()} available={!!configuredProductReviewOrigin()} nativeRunDestinations={nativeRunDestinationAvailability()} nativeRunsAvailable={isAgentConfigurationAvailable()} initialProposalId={typeof query.proposal_id === "string" ? query.proposal_id : undefined} />;
}
