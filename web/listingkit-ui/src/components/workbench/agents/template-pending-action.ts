import { useState } from "react";
import { z } from "zod";
import { templateRefSchema, titleTemplateSchema, type configReceiptSchema } from "@/lib/contracts/agent-configuration";
import { ConfigurationError } from "@/lib/api/agent-configuration";

// Kept with the original command for presentation. Only the path, payload,
// key and precondition are submitted. Never infer a target from the current page.
export const actionTargetSchema = templateRefSchema.extend({
  name: titleTemplateSchema.shape.name.optional(),
  action: z.enum(["archive","set","clear"]),
}).refine(target => target.action === "clear" || !!target.name);
export type ActionTarget = z.infer<typeof actionTargetSchema>;
type Selection = {templateId:string;version:string;name:string};

export function archiveTemplate(agentId:string, template:Selection & {revision:string}) {
  const {templateId,version,name,revision}=template;
  return {
    path:`${agentId}/templates/${templateId}/archive`,method:"POST",operation:"archive-template",payload:{},revision,templateId,
    target:{action:"archive",templateId,revision:version,name},
  } as const;
}

export function setDefault(agentId:string, revision:string, template:Selection) {
  const ref={templateId:template.templateId,revision:template.version};
  return {
    path:`${agentId}/default-template`,method:"PUT",operation:"default",payload:ref,revision,
    target:{action:"set",...ref,name:template.name},
  } as const;
}

export function clearDefault(agentId:string, revision:string, ref:z.infer<typeof templateRefSchema>, template?:Selection) {
  const name=template?.templateId===ref.templateId && template.version===ref.revision ? template.name : undefined;
  return {
    path:`${agentId}/default-template`,method:"PUT",operation:"default",payload:{templateId:null,revision:null},revision,
    target:{action:"clear",...ref,name},
  } as const;
}

export function originalTemplateAction(target:ActionTarget, revision?:string) {
  const selected=`${target.name ? "「"+target.name+"」" : "（名称暂不可用）"} · v${target.revision} · 模板编号 ${target.templateId}`;
  switch(target.action) {
    case "archive":return `归档模板${selected} · 模板修订号 ${revision}。归档整个模板后不可恢复，新任务无法再选用它。`;
    case "set":return `设为默认模板${selected} · 配置版本 ${revision}。企业默认将指向此确切版本。`;
    case "clear":return `清除默认模板${selected} · 配置版本 ${revision}。仅取消企业默认选择，保留模板本身。`;
  }
}

// Execute replays the stored receipt even when the current default or head has moved.
export function matchesTemplateAction(
  agentId: string,
  command: { target?: ActionTarget; revision?: string },
  receipt: z.infer<typeof configReceiptSchema>,
) {
  const {target}=command;
  if (!target) return true;
  if (receipt.agentId !== agentId || receipt.beforeRevision !== command.revision ||
      receipt.operation !== (target.action === "archive" ? "archive-template" : "default")) return false;
  return target.action === "clear"
    ? receipt.templateId === undefined && receipt.version === undefined
    : receipt.templateId === target.templateId && receipt.version === target.revision;
}

export function accessChanged(error:unknown) {
  return error instanceof ConfigurationError && ([401,403].includes(error.status) ||
    ["IDENTITY_CONTEXT_CHANGED","ORGANIZATION_CONTEXT_CHANGED"].includes(error.code));
}

// Changing a cursor or version clears its read error. Only a fresh detail
// read can restore configuration authority after a subordinate read was denied.
export function useTemplateRecoveryAccess(nonce: number, ...readErrors: unknown[]) {
  const [deniedAt, setDeniedAt] = useState<number>();
  const denied = readErrors.some(accessChanged);
  if (denied && deniedAt !== nonce) setDeniedAt(nonce);
  return !denied && deniedAt !== nonce;
}
