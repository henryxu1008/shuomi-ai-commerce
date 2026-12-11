"use client";

import {useEffect,useRef} from "react";
import {useQuery} from "@tanstack/react-query";
import {Card} from "@/components/ui/card";
import {requestAIWorkbench,type AIScope} from "@/lib/api/ai-workbench";
import {isAcquisitionUUID} from "@/lib/contracts/product-acquisition";

export function ChatTaskOrigin({scope,authorizationKey,conversation,search,canRead}:{
  scope:AIScope; authorizationKey:string; conversation:string; search:string; canRead:boolean;
}) {
  const params=new URLSearchParams(search);
  const ids=params.getAll("sourceMessage"), cursors=params.getAll("beforeSource");
  const messageId=ids[0], rawBefore=cursors[0], before=Number(rawBefore);
  const valid=ids.length===1 && cursors.length===1 && isAcquisitionUUID(messageId) &&
    Number.isSafeInteger(before) && before>1 && String(before)===rawBefore;
  const origin=useQuery({
    queryKey:["ai-chat-task-origin",scope.userId,scope.organizationId,authorizationKey,conversation,messageId,before],
    queryFn:({signal})=>requestAIWorkbench({route:"conversation-read",method:"GET",scope,signal,
      path:`chat/conversations/${conversation}?limit=1&before=${before}`}),
    enabled:valid && canRead, retry:false, gcTime:0, refetchOnMount:"always", refetchOnWindowFocus:"always",
  });
  const result=canRead && valid && origin.isFetchedAfterMount && origin.isSuccess && !origin.isFetching &&
    origin.data.conversation.ID===conversation && !origin.data.scopeUnavailable ? origin.data.messages : undefined;
  const candidate=result?.length===1 ? result[0] : undefined;
  const message=candidate && candidate.ID===messageId && candidate.ConversationID===conversation &&
    candidate.Sequence===before-1 && candidate.Author==="USER" ? candidate : undefined;
  const heading=useRef<HTMLHeadingElement>(null), focused=useRef("");
  useEffect(()=>{
    if(!message){return;}
    const key=authorizationKey+":"+conversation+":"+message.ID;
    if(focused.current===key){return;}
    focused.current=key;
    heading.current?.focus();
  },[authorizationKey,conversation,message]);
  if(!ids.length && !cursors.length){return null;}
  return <Card role="region" aria-label="任务原消息">
    <h2 ref={heading} tabIndex={-1}>任务原消息</h2>
    {message ? <><time dateTime={message.CreatedAt}>{new Date(message.CreatedAt).toLocaleString("zh-CN")}</time><p className="whitespace-pre-wrap break-words">{message.Content}</p></>
      : <p role="status">{valid && (!canRead || origin.isPending || origin.isFetching)
        ? "正在核对原消息…" : "无法定位原消息，可继续查看当前会话。"}</p>}
  </Card>;
}
