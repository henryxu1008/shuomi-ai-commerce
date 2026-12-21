import {z} from "zod";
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

export function sameStart(a:unknown,b:unknown){
  return JSON.stringify(a)===JSON.stringify(b);
}
