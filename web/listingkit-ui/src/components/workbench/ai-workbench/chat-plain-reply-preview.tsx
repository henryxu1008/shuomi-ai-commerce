"use client";

import {useLayoutEffect, useRef, useState} from "react";
import {AIWorkbenchError, requestAIWorkbench, requestPlainReplyStream, type AIScope} from "@/lib/api/ai-workbench";
import {Card} from "@/components/ui/card";
import styles from "./chat-page.module.css";

type PreviewOwner = {identity:string; controller:AbortController};
type Preview = {owner:PreviewOwner; text:string; finalId?:string};
const previewLimit = 16_384;

export function PlainReplyPreview({text}:{text:string}) {
  return <Card className={styles.assistantMessage} role="group" aria-label="正在回复" data-chat-plain-preview>
    <small>硕米 · 正在回复</small>
    <p className="m-0 whitespace-pre-wrap break-words">{text}</p>
  </Card>;
}

// Only the view that submitted a newly authorized plain-text request owns its
// transient reply. It is never a message, draft, or assistant-ui runtime row.
export function usePlainReplyPreview(identity:string|null) {
  const actualIdentity = useRef<string|null>(null);
  const active = useRef<PreviewOwner|null>(null);
  const [preview,setPreview] = useState<Preview>();

  useLayoutEffect(()=>{
    actualIdentity.current=identity;
    return ()=>{
      actualIdentity.current=null;
      const owner=active.current;
      active.current=null;
      owner?.controller.abort();
    };
  },[identity]);

  function finish(controller:AbortController) {
    if (active.current?.controller===controller) active.current=null;
    setPreview(current=>current?.owner.controller===controller?undefined:current);
  }

  async function send(scope:AIScope, conversationId:string, key:string, content:string, controller:AbortController) {
    const {signal}=controller;
    signal.throwIfAborted();
    if (!identity || actualIdentity.current!==identity || active.current) throw new DOMException("Chat preview is no longer available","AbortError");
    const owner={identity,controller};
    active.current=owner;
    const owns=()=>active.current===owner&&actualIdentity.current===owner.identity&&!signal.aborted;
    const assertOwns=()=>{
      if (!owns()) throw new DOMException("Chat preview is no longer available","AbortError");
    };
    signal.addEventListener("abort",()=>finish(controller),{once:true});
    try {
      const observed=await requestPlainReplyStream({scope,conversationId,key,body:{content,plainReply:"chat-plain-reply-v2"},signal,
        onPreview:delta=>{
          if (!owns()||!delta) return;
          setPreview(current=>{
            if (!owns()) return current;
            const text=(current?.owner===owner?current.text:"")+delta;
            return {owner,text:text.slice(0,previewLimit)};
          });
        },
      });
      assertOwns();
      if (observed.scopeUnavailable) {
        finish(controller);
        return observed;
      }
    } catch (error) {
      assertOwns();
      if (error instanceof AIWorkbenchError&&(error.messageAccepted===false||
        ["FORBIDDEN","UNAUTHORIZED","NOT_FOUND","CONVERSATION_ARCHIVED"].includes(error.code))) {
        finish(controller);
        throw error;
      }
      // The connection may have dropped after the one POST was accepted.
      // Discard partial text and only look for the original receipt.
      setPreview(current=>current?.owner===owner?undefined:current);
    }

    assertOwns();
    try {
      const receipt=await requestAIWorkbench({route:"plain-reply-read",method:"GET",
        path:`chat/conversations/${conversationId}/plain-replies/${key}`,scope,signal});
      assertOwns();
      if (receipt.state==="COMPLETE"&&receipt.assistantMessageId) {
        const finalId=receipt.assistantMessageId;
        setPreview(current=>current?.owner===owner?{...current,finalId}:current);
      } else {
        setPreview(current=>current?.owner===owner?undefined:current);
      }
      return receipt;
    } catch (error) {
      finish(controller);
      throw error;
    }
  }

  function text(hasMessage?:(id:string)=>boolean) {
    if (!identity || preview?.owner.identity!==identity ||
      preview.owner.controller.signal.aborted || preview.finalId&&hasMessage?.(preview.finalId)) return "";
    return preview.text;
  }

  return {send,finish,text};
}