export type AIWorkbenchEntryCapabilities = {
  aiWorkbenchAvailable?: boolean;
  imageDeliveryTasksAvailable?: boolean;
  projectCenterAvailable?: boolean;
  reportCenterAvailable?: boolean;
  productReviewAvailable?: boolean;
  sheinRecordsAvailable?: boolean;
  nativeRunsAvailable?: boolean;
};

export function businessTasksEnabled(capabilities: AIWorkbenchEntryCapabilities) {
  return capabilities.aiWorkbenchAvailable === true || capabilities.imageDeliveryTasksAvailable === true;
}

export function canReadBusinessTasks(capabilities: AIWorkbenchEntryCapabilities, permissions: readonly string[]) {
  return businessTasksEnabled(capabilities) && permissions.includes("workbench.task.read");
}
