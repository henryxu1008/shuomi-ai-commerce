import { z } from "zod";
import { aiResponseSchemas } from "./ai-workbench";

export const plainReplyEventStream = "text/event-stream";
export const plainReplyEventHeaders = {
  "Content-Type": plainReplyEventStream + "; charset=utf-8",
  "Cache-Control": "private, no-store, no-transform",
  "X-Content-Type-Options": "nosniff",
  "X-Accel-Buffering": "no",
};
const seq = z.number().int().min(1).max(2049);
const outcome = z.strictObject({seq,code:z.literal("OUTCOME_UNKNOWN")});
const committed = z.strictObject({
  seq, receipt: aiResponseSchemas["plain-reply-read"].refine(value=>
    value.state==="COMPLETE" && Boolean(value.assistantMessageId)),
});
const answer = z.strictObject({seq,text:z.string().min(1).max(8192).refine(value=>
  !/[\u0000-\u0008\u000b-\u001f\u007f-\u009f]/.test(value))});
export type PlainReplyEvent =
  | {event:"answer_delta";data:z.infer<typeof answer>}
  | {event:"committed";data:z.infer<typeof committed>}
  | {event:"outcome";data:z.infer<typeof outcome>};

export function isPlainReplyEventStream(response:Response) {
  const type=response.headers.get("content-type");
  return type===plainReplyEventStream || type===plainReplyEventHeaders["Content-Type"];
}

function parsePlainFrame(frame:string, expected:number):PlainReplyEvent {
  const separator=frame.indexOf("\ndata: ");
  if(separator<0||!frame.startsWith("event: "))throw new Error("Invalid Chat event");
  const event=frame.slice(7,separator);
  const json:unknown=JSON.parse(frame.slice(separator+7));
  const data=event==="answer_delta"?answer.parse(json):event==="committed"?committed.parse(json):event==="outcome"?outcome.parse(json):undefined;
  if(!data||data.seq!==expected)throw new Error("Unexpected Chat event");
  if(event==="answer_delta")return {event,data:answer.parse(data)};
  if(event==="committed")return {event,data:committed.parse(data)};
  return {event:"outcome",data:outcome.parse(data)};
}

// The app-to-browser protocol is deliberately smaller than upstream SSE:
// one bounded event and a data line, no framing fields, no automatic replay.
export async function* readPlainReplyEvents(source:ReadableStream<Uint8Array>, signal?:AbortSignal):AsyncGenerator<PlainReplyEvent> {
  const decoder=new TextDecoder("utf-8",{fatal:true});
  const encoder=new TextEncoder();
  const reader=source.getReader();
  const abort=()=>void reader.cancel().catch(()=>undefined);
  signal?.addEventListener("abort",abort,{once:true});
  let pending="", wireBytes=0, shownBytes=0, seq=0, terminal:PlainReplyEvent|undefined;
  try {
    while(!signal?.aborted){
      const next=await reader.read();
      if(signal?.aborted)break;
      if(next.done){
        if(decoder.decode()||pending||!terminal)throw new Error("Incomplete Chat stream");
        yield terminal;
        return;
      }
      wireBytes+=next.value.byteLength;
      if(wireBytes>256*1024)throw new Error("Chat stream too large");
      pending+=decoder.decode(next.value,{stream:true});
      let cut=pending.indexOf("\n\n");
      while(cut>=0&&!signal?.aborted){
        if(cut>32768||terminal)throw new Error("Unexpected Chat frame");
        const frame=parsePlainFrame(pending.slice(0,cut),++seq);
        pending=pending.slice(cut+2);
        if(frame.event==="answer_delta"){
          shownBytes+=encoder.encode(frame.data.text).byteLength;
          if(shownBytes>8192)throw new Error("Chat preview too large");
          yield frame;
        }else terminal=frame;
        cut=pending.indexOf("\n\n");
      }
      if(pending.length>32768)throw new Error("Chat frame too large");
    }
    throw new Error("Chat observer canceled");
  }finally{
    signal?.removeEventListener("abort",abort);
    await reader.cancel().catch(()=>undefined);
    reader.releaseLock();
  }
}

export function validatePlainReplyStream(source:ReadableStream<Uint8Array>, signal:AbortSignal|undefined, finish:(abortUpstream:boolean)=>void) {
  const observer=new AbortController();
  const frames=readPlainReplyEvents(source,observer.signal);
  const encoder=new TextEncoder();
  let started=false, cancelled=false, finished=false;
  function end(abortUpstream=false){
    if(finished)return;
    finished=true;
    signal?.removeEventListener("abort",onAbort);
    finish(abortUpstream);
  }
  function stop(abortUpstream:boolean){
    if(finished)return;
    // Returning an async iterator does not interrupt its pending read.
    observer.abort();
    // Before the first pull, the iterator has not acquired a reader yet.
    if(!started)void source.cancel().catch(()=>undefined);
    void frames.return(undefined).catch(()=>undefined);
    end(abortUpstream);
  }
  const onAbort=()=>stop(false);
  signal?.addEventListener("abort",onAbort,{once:true});
  if(signal?.aborted)onAbort();

  return new ReadableStream<Uint8Array>({
    async pull(controller){
      started=true;
      try{
        const next=await frames.next();
        if(cancelled)return;
        observer.signal.throwIfAborted();
        if(next.done){controller.close();end();return;}
        const {event,data}=next.value;
        controller.enqueue(encoder.encode("event: "+event+"\ndata: "+JSON.stringify(data)+"\n\n"));
      }catch(error){
        if(!cancelled)controller.error(error);
        end();
      }
    },
    cancel(){
      cancelled=true;
      stop(true);
    },
  },{highWaterMark:0});
}
