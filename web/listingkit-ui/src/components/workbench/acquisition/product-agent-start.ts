import {useEffect, useEffectEvent, useMemo, useState} from "react";
import {z} from "zod";
import {previewProductAgent, ProductAgentError, type ProductModelInput} from "@/lib/api/product-agent";
import type {AgentModelPreview} from "@/lib/contracts/product-agent";
import {agentStartRequestSchema,contentAgentStartRequestSchema,ownContentStartRequestSchema} from "@/lib/contracts/product-agent";
import {useResourcePending} from "../resources/resource-pending";

const retained = z.strictObject({
  key:z.uuid(),
  catalogVersion:z.string().min(1).max(64),
  productKey:z.string().min(1).max(128),
  input:z.union([agentStartRequestSchema,contentAgentStartRequestSchema,ownContentStartRequestSchema]),
}).refine(({input})=>!("manualReviewOnly" in input && input.manualReviewOnly));

export type RetainedStart = z.infer<typeof retained>;
export function useProductStart(userId:string, organizationId:string, operationId:string, source:"own"|"acquisition"|"translation") {
  // A translation already has a template-scoped request in ImageTextCopy.
  // This slot is used only for the ordinary title/content form.
  return useResourcePending({expectedUserId:userId,expectedOrganizationId:organizationId},
    ["product-agent-start",source,operationId],retained,{storage:"local"});
}

// A new opening, permission change or field change invalidates the old
// response during render, even if the previous request has not settled.
export function useProductModelPreview({
  userId, organizationId, operationId, catalogVersion, generation, nonce, input, onAccessLost,
}: {
  userId:string; organizationId:string; operationId:string; catalogVersion:string;
  generation:number; nonce:number; input?:ProductModelInput;
  onAccessLost?:(error:ProductAgentError)=>void;
}) {
  const {targetPlatform, expectedModeRevision, contentSelection, ownSource} = input ?? {};
  const ownVersion = ownSource?.catalogVersion, publicationId = ownSource?.publicationId;
  const request = useMemo(() => targetPlatform && expectedModeRevision ? {
    operationId, scope:{userId, organizationId}, catalogVersion, generation, nonce,
    input:{
      targetPlatform, expectedModeRevision,
      ...(contentSelection ? {contentSelection} : {}),
      ...(ownVersion && publicationId ? {ownSource:{catalogVersion:ownVersion, publicationId}} : {}),
    },
  } : null, [userId, organizationId, operationId, catalogVersion, generation, nonce,
    targetPlatform, expectedModeRevision, contentSelection, ownVersion, publicationId]);
  const [result,setResult] = useState<{request:typeof request; model:AgentModelPreview|null}>();
  const checkAccess = useEffectEvent((source:typeof request, error:unknown) => {
    if (request === source && error instanceof ProductAgentError && error.accessLost) onAccessLost?.(error);
  });
  useEffect(() => {
    if (!request) return;
    const controller = new AbortController();
    const finish = (model:AgentModelPreview|null) => {
      if (!controller.signal.aborted) setResult({request, model});
    };
    previewProductAgent(request.operationId, request.scope, request.input, controller.signal)
      .then(finish, error => {
        if (controller.signal.aborted) return;
        checkAccess(request, error);
        finish(null);
      });
    return () => controller.abort();
  }, [request]);
  return request && request === result?.request ? result.model : undefined;
}

export function sameStart(a:unknown,b:unknown){
  return JSON.stringify(a)===JSON.stringify(b);
}
