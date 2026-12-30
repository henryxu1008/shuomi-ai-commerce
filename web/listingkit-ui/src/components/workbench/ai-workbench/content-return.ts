import type {AIWorkbenchTask, AITaskSubject} from "@/lib/contracts/ai-workbench";
import {contentFieldLabels,type ContentField,type ContentSelection} from "@/lib/contracts/content-selection";
import type {AIScope} from "@/lib/api/ai-workbench";

// The task view and Chat must bind the one-use intent to the same access snapshot.
export function taskAuthorizationKey(context: {
  effectiveMemberId?: string;
  roles: readonly string[];
  permissions: readonly string[];
  aiWorkbenchAvailable: boolean;
  imageDeliveryTasksAvailable: boolean;
}) {
  return JSON.stringify([context.effectiveMemberId, context.roles, context.permissions,
    context.aiWorkbenchAvailable, context.imageDeliveryTasksAvailable]);
}

// This one-use navigation hint lives only in the current browser document.
// It contains neither the product nor the user's text. All data is reread.
let intent: {key:string; until:number} | undefined;

export function contentReturnKey(scope:AIScope, access:string, conversation:string, message:string, before:number, task:string, applied=false) {
  return JSON.stringify([scope.userId,scope.organizationId,access,conversation,message,before,task,applied]);
}

export function requestContentReturn(key:string) {
  intent = {key, until:Date.now()+60_000};
}

export function consumeContentReturn(key:string) {
  const pending = intent;
  intent = undefined;
  return pending?.key===key && pending.until>=Date.now();
}

export type ContentRevision = {
  subject: AITaskSubject;
  parameters: ContentSelection;
  field: Exclude<ContentField,"seoKeywords"> | "combined";
  label: string;
  applied: boolean;
  route: "planned" | "native" | "direct";
  sellingPointsCount?: number;
  revisionTaskId?: string;
  sellingPointPosition?: number;
};

// Both the task link and the landing page validate the same selection. A
// message cursor or a task's completed state alone is never a return receipt.
export function contentRevision(task: AIWorkbenchTask): ContentRevision | undefined {
  const origin = task.chatOrigin, selection = task.taskSelection;
  if (!task.projectionAvailable || !task.productDetailsAvailable || task.kind !== "product.content.localize" ||
    !origin || selection?.subject.kind !== "own_product") return;
  const {subject,parameters} = selection;
  const fields = (Object.keys(contentFieldLabels) as ContentField[]).filter(key => parameters[key]);
  const field = fields.length > 1 ? "combined" : fields[0];
  if (!field || field === "seoKeywords") return;
  const label = field === "combined" ? "组合文案" : contentFieldLabels[field];
  const planned = parameters.targetLanguage === "en-US" && (field === "title" || field === "description");
  const choice = origin.appliedContent;
  if (origin.resumeOwnTitle) {
    if (!choice && task.state === "WAITING_CONFIRMATION" && planned && field === "title")
      return {subject,parameters,field,label,applied:false,route:"planned"};
    return;
  }
  if (!choice || task.state !== "COMPLETED" || task.reviewState !== "applied" || !task.reviewId ||
      choice.subject.kind !== "own_product" || choice.subject.id !== subject.id ||
      BigInt(choice.subject.catalogVersion) <= BigInt(subject.catalogVersion)) return;
  const {route,sellingPointsCount:count} = choice;
  if (parameters.sellingPoints ? !Number.isSafeInteger(count) || !count || count <= 0 : count !== undefined) return;
  if (route === "planned" && !planned || route === "native" && field === "title" ||
    route === "native" && field === "combined") return;
  return {...choice,parameters,field,label,applied:true,...(route==="direct"&&field==="title"?{revisionTaskId:task.id}:{})};
}

export function routeAvailable(revision: ContentRevision, available: {
  planned:boolean; direct:(fields:ContentSelection)=>boolean; nativeDescription:boolean; nativePoints:boolean;
}) {
  const {field,route} = revision;
  const native = field === "description" && available.nativeDescription || field === "sellingPoints" && available.nativePoints;
  // The server always selects a configured native single-field route first.
  if (native || route === "native") return native && route === "native";
  return route === "planned" ? available.planned : available.direct(revision.parameters);
}
