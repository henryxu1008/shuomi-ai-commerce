"use client";

import {useState} from "react";
import {createPortal} from "react-dom";
import {ArrowUp} from "lucide-react";
import {Button} from "@/components/ui/button";
import {Textarea} from "@/components/ui/textarea";

export type ReplyTarget={message:string;request:string};
export type ProductReplySlot={
 target?:ReplyTarget;slot:HTMLDivElement|null;
 select:(target:ReplyTarget)=>void;close:()=>void;
 advance:(target:ReplyTarget,next?:string)=>void;
};

// The card owns its text even when the editor is displayed in the Chat dock.
// A change of product cannot redirect an unsent answer to a different card.
export function ProductReply({reply,message,request,title,locked,submit,text,setText}:{
 text:string;setText:(value:string)=>void;
 reply?:ProductReplySlot;message:string;request:string;title:string;locked:boolean;
 submit:(text:string,accepted:(request?:string)=>void)=>Promise<unknown>;
}){
 const [inline,setInline]=useState(false);
 const active=reply?reply.target?.message===message&&reply.target.request===request:inline;
 function send(){
  if(locked||!text.trim()||!active)return;
  void submit(text,next=>{
   setText("");
   reply?.advance({message,request},next);
  });
 }
 if(!active)return <Button type="button" size="sm" variant="ghost" disabled={locked||!!reply?.target}
  onClick={()=>reply?reply.select({message,request}):setInline(true)}>补充或修改商品</Button>;
 const editor=<div className="grid w-full min-w-0 gap-1.5 text-sm">
  <span className="truncate text-xs text-muted-foreground">正在补充 · {title||"这件商品"}</span>
  <div className="flex min-w-0 items-end gap-2">
   <Textarea aria-label="补充商品资料" rows={1} className="min-h-10 resize-none" value={text} disabled={locked}
    placeholder="补充商品资料，或说「套图扩充到 8 张，暖色家居风」" onChange={e=>setText(e.target.value)}
    onKeyDown={e=>{if(e.key==="Enter"&&!e.shiftKey&&!e.nativeEvent.isComposing&&e.keyCode!==229){e.preventDefault();send()}}}/>
   <Button type="button" size="icon" aria-label="发送商品补充" disabled={locked||!text.trim()} onClick={send}><ArrowUp aria-hidden/></Button>
  </div>
  {!reply&&<Button size="sm" variant="ghost" disabled={locked} onClick={()=>setInline(false)}>收起补充</Button>}
 </div>;
 return reply?.slot?createPortal(editor,reply.slot):editor;
}
