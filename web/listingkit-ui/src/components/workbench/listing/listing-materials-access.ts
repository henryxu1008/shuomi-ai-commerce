"use client";
import type {ConfigurationScope} from "@/lib/api/agent-configuration";
import {catalogEntrySchema} from "@/lib/contracts/agent-configuration";
import {useConfigurationRead} from "../agents/agent-configuration-hooks";

export const listingMaterialsAgentId="listing.materials.agent";
const requiredCapabilities=["listing.materials.inspect","text.generate"];

// The common product-agent flag is not an assertion that this agent is usable
// for the current company. Until its own scoped catalog entry resolves, stay closed.
export function useListingMaterialsAccess(scope:ConfigurationScope,enabled=true){
 const config=useConfigurationRead(scope,listingMaterialsAgentId,catalogEntrySchema,0,enabled);
 const entry=config.data;
 const required=entry?.capabilities.filter(capability=>capability.support==="REQUIRED")??[];
 const ready=enabled&&!config.error&&entry?.agent.agentId===listingMaterialsAgentId&&entry.canUse&&entry.agent.activation==="ENABLED"&&
  required.every(capability=>capability.readiness==="AVAILABLE")&&
  requiredCapabilities.every(id=>{
   const matches=entry.capabilities.filter(capability=>capability.id===id);
   return matches.length===1&&matches[0]?.support==="REQUIRED";
  });
 return {...config,ready};
}
