"use client";

import {useCallback,useLayoutEffect,useRef,type ReactNode,type RefCallback} from "react";
import styles from "./chat-page.module.css";

type MessageActionKind="task"|"review"|"pending";
type ReviewFocusInput={enabled:boolean;opened:boolean};
type ReviewFocusControls={
 triggerRef?:RefCallback<HTMLButtonElement>;
 panelRef?:RefCallback<HTMLElement>;
 beforeOpen?:(trigger:HTMLButtonElement)=>void;
 beforeClose?:()=>void;
 panelTabIndex?:number;
};

export function ChatMessageActions({kind,available=true,children}:{
 kind:MessageActionKind;
 available?:boolean;
 children:ReactNode;
}){
 return available?<div {...actionGroupProps(kind)}>{children}</div>:null;
}

function actionGroupProps(kind:MessageActionKind){
 return {
  role:"group",
  "aria-label":{task:"消息任务操作",review:"消息审核操作",pending:"原请求操作"}[kind],
  "data-chat-action-kind":kind,
  className:styles.messageActionGroup,
 };
}

type ReturnPoint={row:HTMLElement;viewport:HTMLElement;offset:number;entered:boolean;restore:boolean};
const rowSelector="[data-chat-message-id]";

export function scrollViewport(row:HTMLElement) {
 for(let ancestor=row.parentElement;ancestor;ancestor=ancestor.parentElement) {
  if (["auto","scroll","overlay"].includes(getComputedStyle(ancestor).overflowY)) return ancestor;
 }
 const documentViewport=document.scrollingElement;
 return documentViewport instanceof HTMLElement?documentViewport:null;
}

function rowOffset(row:HTMLElement,viewport:HTMLElement) {
 return row.getBoundingClientRect().top-(viewport===document.scrollingElement?0:viewport.getBoundingClientRect().top);
}

export function useReviewActionFocus({enabled,opened}:ReviewFocusInput):ReviewFocusControls{
 const lease=useRef<ReturnPoint|undefined>(undefined);
 const frame=useRef<number|undefined>(undefined);
 useLayoutEffect(()=>()=>{if(frame.current!==undefined)cancelAnimationFrame(frame.current);lease.current=undefined},[]);
 const beforeOpen=useCallback((trigger:HTMLButtonElement)=>{
  const row=trigger.closest<HTMLElement>(rowSelector);
  const viewport=row&&scrollViewport(row);
  if(enabled&&row&&viewport){
   lease.current={row,viewport,offset:rowOffset(row,viewport),entered:false,restore:false};
  }
 },[enabled]);
 const beforeClose=useCallback(()=>{
  if(lease.current)lease.current.restore=enabled;
 },[enabled]);
 const panelRef=useCallback((panel:HTMLElement|null)=>{
  const point=lease.current;
  if(!enabled||!opened||!panel||!point||point.entered||!point.row.contains(panel))return;
  const active=document.activeElement;
  // Don't steal focus if the reader moved elsewhere while the card loaded.
  if(active&&active!==document.body&&!point.row.contains(active))return;
  point.entered=true;
  panel.dataset.chatActionPanel="";
  panel.focus({preventScroll:true});
  if(typeof panel.scrollIntoView==="function")panel.scrollIntoView({block:"nearest"});
 },[enabled,opened]);
 const triggerRef=useCallback((button:HTMLButtonElement|null)=>{
  const point=lease.current;
  if(!enabled||opened||!point?.restore||!button||!point.row.contains(button))return;
  if(frame.current!==undefined)cancelAnimationFrame(frame.current);
  frame.current=requestAnimationFrame(()=>{
   if(lease.current!==point||!button.isConnected||button.disabled||!point.row.isConnected||!point.viewport.isConnected)return;
   const focused=document.activeElement;
   if(focused&&focused!==document.body&&!point.row.contains(focused)){lease.current=undefined;return;}
   const offset=rowOffset(point.row,point.viewport);
   // Correct against the same row, not the scrollTop of a now longer list.
   point.viewport.scrollTop+=offset-point.offset;
   button.focus({preventScroll:true});
   lease.current=undefined;
  });
 },[enabled,opened]);
 return {triggerRef,panelRef,beforeOpen,beforeClose,panelTabIndex:enabled?-1:undefined};
}

export function focusReturnedTaskMessage(origin:HTMLElement,id:string){
 // Called only after ChatTaskOrigin checked conversation, message ID, sequence,
 // author and authorization with a fresh read. If not loaded, its own card is
 // the only correct return point, not a row that merely has matching text.
 const viewport=origin.closest<HTMLElement>("[data-chat-timeline]");
 const match=Array.from(viewport?.querySelectorAll<HTMLElement>(rowSelector)??[])
  .find(row=>row.dataset.chatMessageId===id);
 const trigger=match?.querySelector<HTMLAnchorElement>('[data-chat-action-kind="task"] a[href]');
 if(!trigger)return false;
 trigger.focus();
 // A link in collapsed details can exist without accepting focus.
 return trigger.ownerDocument.activeElement===trigger;
}
