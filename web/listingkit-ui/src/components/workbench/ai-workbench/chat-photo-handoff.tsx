"use client";

import {createContext,useContext,useLayoutEffect,useState,type ReactNode} from "react";
import {useWorkbenchContext} from "@/components/providers/workbench-context-provider";

type Transfer = {conversation:string; request:string; authorization:string; files:File[];manualMessage?:string;notice?:string;
 reply?:import("./chat-product-reply").ReplyTarget};

// A receipt-bound, one-shot tab handoff. Never serialize product photos or put them
// in the private image-question draft. The workbench remounts on route changes.
function createTransfer(){
  let pending:Transfer|undefined;
  return {
    stage(next:Transfer){pending=next},
    clear(){pending=undefined},
    arrive(pathname:string){
      if(pending&&pathname!=="/workbench/ai/chat/"+pending.conversation)pending=undefined;
    },
    take(conversation:string,authorization:string,request:string|undefined){
      const current=pending;
      pending=undefined;
      if(!current||current.conversation!==conversation||current.authorization!==authorization)return;
      return current.request===request?current:null;
    },
  };
}
const Context=createContext<ReturnType<typeof createTransfer>|null>(null);
export const useChatPhotoHandoff=()=>useContext(Context);

export function ChatPhotoHandoffProvider({children,pathname}:{children:ReactNode;pathname:string}){
  const context=useWorkbenchContext();
  const [transfer]=useState(createTransfer);
  const owner=JSON.stringify([context.user?.id,context.effectiveOrganization?.id,context.effectiveMemberId,
    context.permissions,context.roles,context.effectiveOrganization?.capabilities?.["workbench.chat.use"]]);
  useLayoutEffect(()=>{
    transfer.arrive(pathname);
  },[transfer,pathname]);
  useLayoutEffect(()=>()=>transfer.clear(),[owner,transfer,context.isSwitching,context.selectionRequired]);
  return <Context.Provider value={transfer}>{children}</Context.Provider>;
}
