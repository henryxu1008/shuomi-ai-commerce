import { BusinessTaskPage } from "../ai-workbench/task-page";
import type {NativeRunDestinations} from "@/lib/agent-run-destination";

export function PendingTitleReviewPageContent({ available, titleReportAvailable, initialProposalId, nativeRunsAvailable = false, nativeRunDestinations }: { available: boolean; titleReportAvailable?:boolean; initialProposalId?: string; nativeRunsAvailable?:boolean; nativeRunDestinations?:NativeRunDestinations }) {
  return <BusinessTaskPage mode="pending" productReviewAvailable={available} titleReportAvailable={titleReportAvailable} nativeRunsAvailable={nativeRunsAvailable} nativeRunDestinations={nativeRunDestinations} initialProposalId={initialProposalId} />;
}
