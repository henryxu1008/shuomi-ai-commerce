"use client";
import { cloneElement, type ComponentProps, type ReactElement } from "react";
import { useQuery } from "@tanstack/react-query";
import type { ConsoleNavigation } from "../console/console-navigation";
import {
  fulfillmentCapabilities,
  fulfillmentRequest,
  type FulfillmentScope,
} from "@/lib/api/fulfillment";
type Props = {
  enabled: boolean;
  scope: FulfillmentScope;
  permissions: string[];
  children: ReactElement<ComponentProps<typeof ConsoleNavigation>>;
};
export function useFulfillmentEntryCapability(enabled: boolean, scope: FulfillmentScope, permissions: string[]) {
  return useQuery({
    queryKey: [
      "fulfillment",
      scope.organizationId,
      scope.userId,
      "entry",
      permissions,
    ],
    enabled,
    queryFn: ({ signal }) =>
      fulfillmentRequest(scope, "capabilities", fulfillmentCapabilities, signal),
    retry: false,
  });
}

export function FulfillmentNavigation({ enabled, scope, permissions, children }: Props) {
  const capability = useFulfillmentEntryCapability(enabled, scope, permissions);
  return cloneElement(children, {
    fulfillmentAvailable: enabled && capability.data?.available === true,
  });
}
