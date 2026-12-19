import {useQuery} from "@tanstack/react-query";
import type {z} from "zod";
import {modelRouteRequest, ModelRouteError, type ModelRouteScope} from "@/lib/api/model-route-pricing";
import {managedChannels} from "@/lib/contracts/managed-model-channels";

// The server authorizes every operation. Never show a response for a former
// workspace, even during a workspace switch or a refresh of a pending receipt.
export async function readWorkspace<T extends {organizationId:string}>(
 scope:ModelRouteScope,path:string,schema:z.ZodType<T>,{signal}:{signal:AbortSignal},
) {
 const result=await modelRouteRequest(scope,path,schema,{signal});
 if(result.organizationId!==scope.organizationId)throw new ModelRouteError("ORGANIZATION_CONTEXT_CHANGED");
 return result;
}

export function useManagedChannels(scope:ModelRouteScope,enabled:boolean) {
 return useQuery({
  queryKey:["model-services",scope,"managed-channels"],
  queryFn:({signal})=>readWorkspace(scope,"/managed-channels",managedChannels,{signal}),
  enabled,retry:false,gcTime:0,refetchOnWindowFocus:false,
 });
}
