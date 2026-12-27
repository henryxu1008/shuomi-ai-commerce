"use client";

import {useCallback, useLayoutEffect, useRef, useState, type RefCallback} from "react";
import {scrollViewport} from "./chat-message-actions";
import {useReplyScrollHandoff,type ReplyPosition} from "./chat-photo-handoff";
import {AIWorkbenchError, requestAIWorkbench, requestPlainReplyStream, type AIScope} from "@/lib/api/ai-workbench";
import {Card} from "@/components/ui/card";
import styles from "./chat-page.module.css";

type PreviewOwner = {identity:string; controller:AbortController};
type Preview = {owner:PreviewOwner; text:string; finalId?:string};
const previewLimit = 16_384;

export function PlainReplyPreview({text,ref}:{text:string;ref:RefCallback<HTMLDivElement>}) {
  return <Card ref={ref} className={styles.assistantMessage} role="group" aria-label="正在回复" data-chat-plain-preview>
    <small>硕米 · 正在回复</small>
    <p className="m-0 whitespace-pre-wrap break-words">{text}</p>
  </Card>;
}

// Follow the answer itself. Older-message controls and task cards can sit below it.
function replyBounds(row:HTMLElement,box:HTMLElement) {
  const top=box===document.scrollingElement?0:box.getBoundingClientRect().top+box.clientTop;
  const rect=row.getBoundingClientRect();
  return {start:rect.top-top,height:rect.height,distance:rect.bottom-top-box.clientHeight};
}

function useReplyScroll(detailId?:string) {
  const handoff=useReplyScrollHandoff();
  const reading=useRef<ReplyPosition|null>(null);
  const previewRef=useCallback((row:HTMLDivElement|null)=>{
    const box=row&&scrollViewport(row);
    if(!row||!box)return;
    const position:ReplyPosition={};
    reading.current=position;
    let lastTop=box.scrollTop;
    const follow=()=>{
      const {start,height,distance}=replyBounds(row,box);
      if(distance<=2)position.paused=undefined;
      else if(position.paused||box.scrollTop<lastTop){
        // Markdown can be much shorter than its plain preview. Keep the
        // relative place inside this reply, or the exact offset in history.
        position.paused={top:box.scrollTop,fraction:start<0&&height>0?-start/height:undefined};
      }else box.scrollTop+=Math.ceil(distance);
      lastTop=box.scrollTop;
    };
    const onScroll=()=>{
      // A scroll event from our own write can arrive after the next chunk.
      if(box.scrollTop!==lastTop)follow();
    };
    follow();
    const observer=new ResizeObserver(follow);
    observer.observe(row);
    observer.observe(box);
    const target=box===document.scrollingElement?document:box;
    target.addEventListener("scroll",onScroll,{passive:true});
    return ()=>{
      observer.disconnect();
      target.removeEventListener("scroll",onScroll);
      reading.current=null;
    };
  },[]);
  const messageRef=useCallback((row:HTMLDivElement|null)=>{
    if(!row)return;
    const position=handoff?.take(detailId,row.dataset.chatMessageId);
    if(!position)return;
    const box=scrollViewport(row);
    if(!box)return;
    const {start,height,distance}=replyBounds(row,box);
    const {paused}=position;
    if(!paused)box.scrollTop+=Math.max(0,Math.ceil(distance));
    else if(paused.fraction===undefined)box.scrollTop=paused.top;
    else box.scrollTop+=start+height*paused.fraction;
  },[handoff,detailId]);
  function commit(conversation:string,message:string){
    if(reading.current){
      handoff?.stage(conversation,message,reading.current);
      // A focus refresh may have mounted this message before the receipt.
      if(detailId===conversation){
        const row=document.querySelector<HTMLDivElement>(`[data-chat-conversation="${CSS.escape(conversation)}"] [data-chat-assistant-id="${CSS.escape(message)}"]`);
        if(row)messageRef(row);
      }
    }
  }
  return {previewRef,messageRef,commit};
}

// Only the view that submitted a newly authorized plain-text request owns its
// transient reply. It is never a message, draft, or assistant-ui runtime row.
export function usePlainReplyPreview(identity:string|null,detailId?:string) {
  const scroll=useReplyScroll(detailId);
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

  async function send(scope:AIScope, conversationId:string, key:string, content:string, controller:AbortController, expectedMember?:string) {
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
      const observed=await requestPlainReplyStream({scope,conversationId,key,expectedMember,body:{content,plainReply:"chat-plain-reply-v2"},signal,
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
        scroll.commit(conversationId,finalId);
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

  return {send,finish,text,previewRef:scroll.previewRef,messageRef:scroll.messageRef};
}
