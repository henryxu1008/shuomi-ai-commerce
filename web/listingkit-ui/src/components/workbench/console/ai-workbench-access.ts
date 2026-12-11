import type { AIWorkbenchEntryCapabilities } from "@/lib/workbench/ai-workbench-entry";
import { canDiscoverNativeRuns } from "../ai-workbench/native-run-records";

type AIWorkbenchAccess = AIWorkbenchEntryCapabilities & {
  userId?: string;
  permissions: readonly string[];
};

// The landing page and sidebar use the same visibility rules. Each destination enforces its existing authorization.
export function availableAIWorkbenchEntries(access: AIWorkbenchAccess) {
  const has = (permission: string) => access.permissions.includes(permission);
  return {
    "/workbench/ai/chat": access.aiWorkbenchAvailable && has("workbench.chat.read"),
    "/workbench/ai/tasks":
      ((access.aiWorkbenchAvailable || access.imageDeliveryTasksAvailable) && has("workbench.task.read")) ||
      (access.nativeRunsAvailable && canDiscoverNativeRuns(access.permissions)) ||
      (access.productReviewAvailable && has("local_agent.write")) ||
      (access.sheinRecordsAvailable && has("listingkit.admin.read")),
    "/workbench/ai/projects": access.projectCenterAvailable && has("workbench.project.read"),
    // The official library is accessible independently of the enterprise knowledge service.
    "/workbench/ai/knowledge": has("workbench.knowledge.read"),
    "/workbench/agents/skills": Boolean(access.userId),
    "/workbench/ai/reports": access.reportCenterAvailable && has("workbench.report.read"),
  };
}
