"use client";

import {useEffect,useLayoutEffect,useRef,useState} from "react";
import {consumeTitleReturn,titleReturnKey} from "./title-return";
import {resolveTaskSubject} from "./chat-task-selection";
import type {AITaskSubject} from "@/lib/contracts/ai-workbench";
import {useQuery} from "@tanstack/react-query";
import {Card} from "@/components/ui/card";
import {requestAIWorkbench,type AIScope} from "@/lib/api/ai-workbench";
import {isAcquisitionUUID} from "@/lib/contracts/product-acquisition";

type TitleReturn = {
  access:string;
  ready:boolean;
  isInitialSelection:()=>boolean;
  onSelect?: (value:AITaskSubject)=>void;
};

export function ChatTaskOrigin({scope,authorizationKey,conversation,search,canRead,revision}:{
  scope:AIScope; authorizationKey:string; conversation:string; search:string; canRead:boolean; revision:TitleReturn;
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
    if(revision.isInitialSelection())heading.current?.focus();
  },[authorizationKey,conversation,message,revision]);
  if(!ids.length && !cursors.length){return null;}
  const tasks=params.getAll("resumeTitle");
  return <Card role="region" aria-label="任务原消息">
    <h2 ref={heading} tabIndex={-1}>任务原消息</h2>
    {message ? <><time dateTime={message.CreatedAt}>{new Date(message.CreatedAt).toLocaleString("zh-CN")}</time><p className="whitespace-pre-wrap break-words">{message.Content}</p></>
      : <p role="status">{valid && (!canRead || origin.isPending || origin.isFetching)
        ? "正在核对原消息…" : "无法定位原消息，可继续查看当前会话。"}</p>}
    {tasks.length>0 && <ResumeTitle key={search} scope={scope} conversation={conversation} messageId={messageId} before={before}
      taskId={tasks.length===1?tasks[0]:""} verified={!!message} revision={revision}/>}
  </Card>;
}

const unavailable="无法继续修改原标题，请重新选择商品并检查权限。";
function ResumeTitle({scope,conversation,messageId,before,taskId,verified,revision}:{
  scope:AIScope; conversation:string; messageId:string; before:number; taskId:string; verified:boolean; revision:TitleReturn;
}){
  const [status,setStatus]=useState("");
  const latest=useRef(revision.onSelect);
  useLayoutEffect(()=>{latest.current=verified?revision.onSelect:undefined},[verified,revision.onSelect]);
  const request=useRef<AbortController|null>(null);
  useLayoutEffect(()=>()=>request.current?.abort(),[]);

  useEffect(()=>{
    if(!verified||!revision.ready||request.current)return;
    let active=true;
    // Run only once after the origin, local draft and store choice have loaded.
    queueMicrotask(async()=>{
      if(!active||request.current)return;
      const controller=new AbortController();
      request.current=controller;
      const key=titleReturnKey(scope,revision.access,conversation,messageId,before,taskId);
      const requested=consumeTitleReturn(key);
      const current=revision.isInitialSelection;
      if(!current())return;
      if(!requested||!isAcquisitionUUID(taskId)||!latest.current){
        setStatus(unavailable);
        return;
      }
      const {signal}=controller;
      setStatus("正在核对原任务和商品…");
      try{
        const {task}=await requestAIWorkbench({scope,route:"task-read",method:"GET",path:"tasks/"+taskId,signal});
        const source=task.chatOrigin, selection=task.taskSelection, fields=selection?.parameters;
        if(signal.aborted)return;
        if(!current()){setStatus("");return;}
        if(task.id!==taskId || task.conversationId!==conversation || !source?.resumeOwnTitle ||
          source.messageId!==messageId || source.before!==before || !task.projectionAvailable ||
          !task.productDetailsAvailable || task.kind!=="product.content.localize" || task.state!=="WAITING_CONFIRMATION" ||
          selection?.subject.kind!=="own_product" || fields?.targetLanguage!=="en-US" || !fields.title ||
          fields.description || fields.sellingPoints || fields.seoKeywords){
          setStatus(unavailable);
          return;
        }
        const subject=await resolveTaskSubject(scope,selection.subject,signal);
        if(signal.aborted)return;
        if(!current()){setStatus("");return;}
        if(!latest.current){setStatus(unavailable);return;}
        if(subject.catalogVersion!==selection.subject.catalogVersion || subject.publicationId!==selection.subject.publicationId){
          setStatus("商品资料已更新，请重新选择商品。");
          return;
        }
        setStatus("");
        latest.current(subject);
      }catch{
        if(!signal.aborted)setStatus(current()?unavailable:"");
      }
    });
    return ()=>{active=false;};
  },[scope,revision,verified,conversation,messageId,before,taskId]);
  return status?<p role="status">{status}</p>:null;
}
