import { maximumConversationReadResponseBytes, aiProductHistoryRange, aiResponseSchemas, aiSellingPointEvidenceGap, parseAIWorkbenchResponse, type AIWorkbenchRoute, type ProductHistoryRange, type SellingPointEvidenceGap } from "@/lib/contracts/ai-workbench";
import {originalSelectionRejected} from "@/lib/contracts/listing-goal-image";
import { positiveMicropoints } from "@/lib/contracts/ai-points";
import { readBoundedStrictJSON } from "./strict-json-response";
import {isPlainReplyEventStream,plainReplyEventStream,readPlainReplyEvents} from "@/lib/contracts/plain-reply-stream";

export class AIWorkbenchError extends Error {
  constructor(public code: string,public readonly messageAccepted?:false,public readonly conversationAccepted?:false,public readonly commandAccepted?:false,
    public readonly requiredMicropoints?: string, public readonly recentProductHistory?: ProductHistoryRange,
    public readonly sellingPointEvidenceGap?: SellingPointEvidenceGap) { super(code); }
}
export class OriginalSelectionRejected extends AIWorkbenchError {
  constructor(readonly requestKey:string){super("ORIGINAL_SELECTION_STALE",undefined,undefined,false);}
}
export type AIScope = { userId: string; organizationId: string };

export async function requestChatImage(scope:AIScope, conversation:string, message:string, index:number, signal:AbortSignal) {
  const response=await fetch(`/api/workbench/chat/conversations/${conversation}/messages/${message}/images/${index}`,{
    headers:{"X-Expected-User-ID":scope.userId,"X-Expected-Organization-ID":scope.organizationId},
    credentials:"same-origin",redirect:"error",cache:"no-store",signal,
  });
  const type=response.headers.get("content-type");
  if (!response.ok || type!=="image/png" && type!=="image/jpeg")throw new AIWorkbenchError("DEPENDENCY_UNAVAILABLE");
  return response.blob();
}

type AIRequest = {
  route: AIWorkbenchRoute; method: "GET" | "POST" | "PATCH"; path: string; scope: AIScope;
  signal?: AbortSignal; body?: object; key?: string; revision?: number; expectedMember?:string;
};

export async function requestAIWorkbench<R extends AIWorkbenchRoute>(input: AIRequest & { route: R }): Promise<ReturnType<(typeof aiResponseSchemas)[R]["parse"]>> {
  const headers = new Headers({ Accept: "application/json", "X-Expected-User-ID": input.scope.userId,
    "X-Expected-Organization-ID": input.scope.organizationId });
  if (input.body) headers.set("Content-Type", "application/json");
  if (input.key) headers.set("Idempotency-Key", input.key);
  if (input.expectedMember) headers.set("X-Expected-Member-ID",input.expectedMember);
  if (input.revision) headers.set("If-Match", String(input.revision));
  let response: Response;
  try {
    response = await fetch(`/api/workbench/${input.path}`, { method: input.method, headers,
      body: input.body ? JSON.stringify(input.body) : undefined, credentials: "same-origin", redirect: "error", cache: "no-store", signal: input.signal });
  } catch {
    throw new AIWorkbenchError(input.method === "GET" ? "DEPENDENCY_UNAVAILABLE" : "OUTCOME_UNKNOWN");
  }
  return decodeAIWorkbenchResponse(input,response);
}

async function decodeAIWorkbenchResponse<R extends AIWorkbenchRoute>(
  input: AIRequest & {route:R}, response:Response
):Promise<ReturnType<(typeof aiResponseSchemas)[R]["parse"]>> {
  let payload: unknown;
  try { payload = await readBoundedStrictJSON(response, input.method==="GET"&&input.route==="conversation-read"?maximumConversationReadResponseBytes:256*1024, input.signal); }
  catch { throw new AIWorkbenchError(input.method === "GET" ? "DEPENDENCY_UNAVAILABLE" : "OUTCOME_UNKNOWN"); }
  if (!response.ok) {
    const code = payload && typeof payload === "object" && "code" in payload && typeof payload.code === "string" ? payload.code : "DEPENDENCY_UNAVAILABLE";
    if(input.route==="goal-image-adopt-original"&&input.method==="POST"&&response.status===409){
      const proof=originalSelectionRejected.safeParse(payload);
      if(proof.success&&input.key===proof.data.requestKey)throw new OriginalSelectionRejected(proof.data.requestKey);
    }
    const invalidTurn=(input.route==="chat-turn-submit"||input.route==="image-question-submit")&&code==="INVALID_REQUEST"&&response.status===400;
    const imageCapacityRejected=input.route==="image-question-submit"&&["STORAGE_LIMIT_EXCEEDED","CONTENT_QUOTE_LIMIT"].includes(code)&&response.status===409;
    const notAccepted=(input.route==="message"||invalidTurn||imageCapacityRejected)&&payload&&typeof payload==="object"&&"messageAccepted" in payload&&payload.messageAccepted===false;
    const createRejected=input.route==="conversation-create"&&payload&&typeof payload==="object"&&"conversationAccepted" in payload&&payload.conversationAccepted===false;
    const scheduleRejected = input.route.startsWith("schedule-") && input.route !== "schedule-quote" && code === "SCHEDULE_COMMAND_REJECTED";
    const invalidCommandRejected = (input.route === "message-listing-target-save" || input.route === "own-intake-save" || input.route==="own-intake-proposal") &&
      response.status === 400 && code === "INVALID_REQUEST";
    const draftPreviewChanged = input.route === "message-listing-action" && input.path.endsWith("/draft") &&
      response.status === 409 && code === "PROPOSAL_STALE";
    const commandRejected = (scheduleRejected || invalidCommandRejected || draftPreviewChanged) && payload && typeof payload === "object" &&
      "commandAccepted" in payload && payload.commandAccepted === false;
    const points = input.route === "confirm" && response.status === 409 && code === "CONTENT_POINTS_INSUFFICIENT" &&
      payload && typeof payload === "object" && "requiredMicropoints" in payload
      ? positiveMicropoints.safeParse(payload.requiredMicropoints) : undefined;
    const history = input.route === "message" && response.status === 413 && code === "PRODUCT_RECENT_HISTORY_AVAILABLE" &&
      notAccepted && payload && typeof payload === "object" && "recentProductHistory" in payload
      ? aiProductHistoryRange.safeParse(payload.recentProductHistory) : undefined;
    const allowsEvidenceGap = (input.route === "message" && notAccepted) || input.route === "confirm";
    const gap = allowsEvidenceGap && response.status === 422 && code === "CONFIRMED_SELLING_POINT_EVIDENCE_MISSING" &&
      payload && typeof payload === "object" && "sellingPointEvidenceGap" in payload
      ? aiSellingPointEvidenceGap.safeParse(payload.sellingPointEvidenceGap) : undefined;

    throw new AIWorkbenchError(code,notAccepted?false:undefined,createRejected?false:undefined,commandRejected?false:undefined,
      points?.success ? points.data : undefined, history?.success ? history.data : undefined, gap?.success ? gap.data : undefined);
  }
  const checked = parseAIWorkbenchResponse(input.route, response.status, payload);
  if (!checked) throw new AIWorkbenchError(input.method === "GET" ? "DEPENDENCY_UNAVAILABLE" : "OUTCOME_UNKNOWN");
  return checked as ReturnType<(typeof aiResponseSchemas)[R]["parse"]>;
}


// One POST with the original ordinary-chat key. Returning a receipt does not
// promote a preview to conversation history; the caller reopens the same
// command/conversation via the existing read-only GET path.
export async function requestPlainReplyStream(input:{
  scope:AIScope;conversationId:string;key:string;expectedMember?:string;
  body:{content:string;plainReply:"chat-plain-reply-v2"};
  signal:AbortSignal;onPreview:(text:string)=>void;
}):Promise<ReturnType<typeof aiResponseSchemas.message.parse>> {
  const {body,key,scope,signal,onPreview,conversationId}=input;
  const path="chat/conversations/"+encodeURIComponent(conversationId)+"/messages";
  let response:Response;
  try{
    response=await fetch("/api/workbench/"+path,{
      method:"POST",credentials:"same-origin",redirect:"error",cache:"no-store",signal,
      headers:{Accept:plainReplyEventStream,"Content-Type":"application/json","Idempotency-Key":key,
        ...(input.expectedMember&&{"X-Expected-Member-ID":input.expectedMember}),
        "X-Expected-User-ID":scope.userId,"X-Expected-Organization-ID":scope.organizationId},
      body:JSON.stringify(body),
    });
  }catch{
    throw new AIWorkbenchError("OUTCOME_UNKNOWN");
  }
  if(!isPlainReplyEventStream(response)){
    return decodeAIWorkbenchResponse({route:"message",method:"POST",path,scope,key,body,signal},response);
  }
  if(response.status!==200||!response.body){
    void response.body?.cancel().catch(()=>undefined);
    throw new AIWorkbenchError("OUTCOME_UNKNOWN");
  }
  try{
    for await(const frame of readPlainReplyEvents(response.body,signal)){
      if(signal.aborted)break;
      if(frame.event==="answer_delta")onPreview(frame.data.text);
      if(frame.event==="committed")return aiResponseSchemas.message.parse(frame.data.receipt);
      if(frame.event==="outcome")throw new Error("Unconfirmed Chat response");
    }
  }catch{
    throw new AIWorkbenchError("OUTCOME_UNKNOWN");
  }
  throw new AIWorkbenchError("OUTCOME_UNKNOWN");
}
