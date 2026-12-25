"use client";
import { cloneElement, type ComponentProps, type ReactElement } from "react";
import { useQuery } from "@tanstack/react-query";
import type { ConsoleNavigation } from "../console/console-navigation";
import {
  fulfillmentCapabilities,
  fulfillmentNeedsConfiguration,
  fulfillmentRequest,
  type FulfillmentScope,
} from "@/lib/api/fulfillment";
type Props = {
  enabled: boolean;
  scope: FulfillmentScope;
  permissions: string[];
  children: ReactElement<ComponentProps<typeof ConsoleNavigation>>;
};
export function useFulfillmentEntryCapability(scope: FulfillmentScope, permissions: string[]) {
  return useQuery({
    queryKey: [
      "fulfillment",
      scope.organizationId,
      scope.userId,
      "entry",
      permissions,
    ],
    queryFn: ({ signal }) =>
      fulfillmentRequest(scope, "capabilities", fulfillmentCapabilities, signal),
    retry: false,
    refetchOnMount: "always",
  });
}

export function FulfillmentNavigation(props: Props) {
  if (!props.enabled || !props.scope.organizationId || !props.scope.userId || !props.permissions.includes("workbench.fulfillment.read")) return props.children;
  return <ScopedNavigation {...props} />;
}

function ScopedNavigation({ scope, permissions, children }: Props) {
  const capability = useFulfillmentEntryCapability(scope, permissions);
  const current = capability.isSuccess && capability.isFetchedAfterMount && !capability.isFetching ? capability.data : undefined;
  return cloneElement(children, {
    fulfillmentAvailable: current?.available === true,
    fulfillmentPreparationAvailable: fulfillmentNeedsConfiguration(current),
  });
}
