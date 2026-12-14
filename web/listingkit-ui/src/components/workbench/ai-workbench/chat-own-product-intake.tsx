"use client";

import Link from "next/link";
import {useEffect,useRef,useState} from "react";
import {z} from "zod";
import {Button} from "@/components/ui/button";
import {OwnProductForm} from "../collections/own-product-entry-page";
import {AIWorkbenchError,requestAIWorkbench,type AIScope} from "@/lib/api/ai-workbench";
import {ownIntakeBody} from "@/lib/contracts/ai-workbench";

type Intake = Awaited<ReturnType<typeof requestAIWorkbench<"own-intake-read">>>;
const pendingSchema=z.strictObject({key:z.uuid(),body:ownIntakeBody});
type Pending = z.infer<typeof pendingSchema>;

// The server returns editing only before Freeze. A later committed revision
// makes the exact older save impossible under the same conversation lock.
function outdatedSave(store:string,reply:Intake,prior?:Pending){
 if(!prior||!prior.body.draftRevision||reply.state!=="editing"||!reply.draft||reply.draft.revision<=prior.body.draftRevision)return false;
 const held=localStorage.getItem(store);
 if(!held||pendingSchema.parse(JSON.parse(held)).key!==prior.key)return false;
 localStorage.removeItem(store);
 return true;
}
function storageKey(scope:AIScope,member:string,conversation:string,operation:string){
  return "shuomi_chat_own_intake:"+JSON.stringify([scope.userId,scope.organizationId,member,conversation,operation]);
}

export function ChatOwnProductStart({scope,member,conversation,onOpened}:{
  scope:AIScope;member:string;conversation:string;onOpened:()=>void;
}){
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState("");
  const active=useRef<AbortController|null>(null);
  useEffect(()=>()=>active.current?.abort(),[]);
  const keyStore=storageKey(scope,member,conversation,"open");
  async function open(){
    if(active.current)return;
    const controller=new AbortController();
    active.current=controller;
    setBusy(true);
    setError("");
    try{
      const prior=localStorage.getItem(keyStore);
      const key=prior===null?crypto.randomUUID():z.uuid().parse(prior);
      localStorage.setItem(keyStore,key);
      const result=await requestAIWorkbench({route:"own-intake-open",method:"POST",
        path:`chat/conversations/${conversation}/own-product-intakes`,scope,key,expectedMember:member,signal:controller.signal});
      if(controller.signal.aborted)return;
      if(result.messageId!==key)throw new Error("unexpected intake message");
      localStorage.removeItem(keyStore);
      onOpened();
    }catch{
      if(!controller.signal.aborted)setError("暂时无法核对商品录入入口。请再点一次，系统会查找原操作。");
    }finally{
      if(active.current===controller)active.current=null;
      if(!controller.signal.aborted)setBusy(false);
    }
  }
  return <div className="space-y-2">
    <Button variant="outline" disabled={busy} onClick={()=>void open()}>{busy?"正在打开…":"添加自有商品"}</Button>
    {error?<p role="alert">{error}</p>:null}
  </div>;
}

export function ChatOwnProductIntake({scope,member,conversation,message,canSave,onListing}:{
  scope:AIScope;member:string;conversation:string;message:string;canSave:boolean;
  onListing?:(product:{id:string;title?:string})=>void;
}){
  const {organizationId,userId}=scope;
  const path=`chat/conversations/${conversation}/own-product-intakes/${message}`;
  const keyStore=storageKey(scope,member,conversation,message);
  const [view,setView]=useState<Intake>();
  const [pending,setPending]=useState<Pending>();
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState("");
  const active=useRef<AbortController|null>(null);
  useEffect(()=>{
    const controller=new AbortController();
    queueMicrotask(async()=>{
      if(controller.signal.aborted)return;
      try{
        const prior=localStorage.getItem(keyStore);
        const held=prior===null?undefined:pendingSchema.parse(JSON.parse(prior));
        setPending(held);
        const reply=await requestAIWorkbench({route:"own-intake-read",method:"GET",path,
          scope:{organizationId,userId},expectedMember:member,signal:controller.signal});
        if(controller.signal.aborted)return;
        if(reply.messageId!==message)throw new Error("unexpected intake message");
        if(outdatedSave(keyStore,reply,held)){setPending(undefined);setError("其他窗口已更新草稿，之前的保存未生效。请核对最新资料。")}
        if(reply.state==="saved"||reply.state==="recheck"){
          localStorage.removeItem(keyStore);
          setPending(undefined);
        }
        setView(reply);
      }catch{
        if(!controller.signal.aborted)setError("暂时无法读取这次商品录入，请查看最新状态。");
      }
    });
    return ()=>{controller.abort();active.current?.abort()};
  },[keyStore,member,message,organizationId,path,userId]);

  async function request(action:"read"|"save"|"continue",original?:Pending){
    if(active.current||action!=="read"&&!canSave)return;
    const controller=new AbortController();
    active.current=controller;
    setBusy(true);
    setError("");
    try{
      let reply:Intake;
      if(action==="read"){
        reply=await requestAIWorkbench({route:"own-intake-read",method:"GET",path,scope,expectedMember:member,signal:controller.signal});
      }else if(action==="save" && original){
        localStorage.setItem(keyStore,JSON.stringify(original));
        setPending(original);
        reply=await requestAIWorkbench({route:"own-intake-save",method:"POST",path,scope,key:original.key,body:original.body,expectedMember:member,signal:controller.signal});
      }else if(action==="continue"&&view?.state==="pending"){
        reply=await requestAIWorkbench({route:"own-intake-continue",method:"POST",path:path+"/continue",scope,key:view.key,expectedMember:member,signal:controller.signal});
      }else return;
      if(controller.signal.aborted)return;
      if(reply.messageId!==message)throw new Error("unexpected intake message");
      if(action==="read"&&outdatedSave(keyStore,reply,pending)){setPending(undefined);setError("其他窗口已更新草稿，之前的保存未生效。请核对最新资料。")}
      if(reply.state==="saved"||reply.state==="recheck"){
        localStorage.removeItem(keyStore);
        setPending(undefined);
      }
      setView(reply);
    }catch(error){
      if(controller.signal.aborted)return;
      if(action==="save"&&original&&error instanceof AIWorkbenchError&&error.commandAccepted===false){
        try{
          const stored=localStorage.getItem(keyStore);
          const current=stored===null?undefined:pendingSchema.parse(JSON.parse(stored));
          if(current?.key===original.key)localStorage.removeItem(keyStore);
          setPending(current?.key===original.key?undefined:current);
          setError("商品未保存。请检查商品资料和图片后再试。");
          return;
        }catch{
          // Keep the original request available if storage cannot be checked.
        }
      }
      setError("暂时无法核对商品保存结果，请查看最新状态。");
    }finally{
      if(active.current===controller)active.current=null;
      if(!controller.signal.aborted)setBusy(false);
    }
  }

  if(view?.state==="saved")return <div className="space-y-2">
    <p role="status">{view.title?`已保存「${view.title}」`:"已保存为自有商品"}</p>
    <div className="flex flex-wrap gap-2">
    <Button asChild variant="outline"><Link href={`/workbench/data/mine/own/${view.itemId}`}>查看自有商品</Link></Button>
    {onListing?<Button onClick={()=>onListing({id:view.itemId,title:view.title})}>继续刊登到 Shopify</Button>:null}
    </div>
  </div>;
  if(view?.state==="draft_unavailable")return <p role="status">这件商品有已保存的草稿。当前暂时无法读取，请核对账号权限或联系管理员后再打开。</p>;
  if(view?.state==="recheck")return <p role="status">商品已保存，原资料版本发生变化。请先在自有商品库核对。</p>;
  return <section aria-label="录入自有商品" className="space-y-3">
    {error?<p role="alert">{error}</p>:null}
    {view?.state==="editing"&&canSave?<div hidden={!!pending}><OwnProductForm key={keyStore+":"+view.draft?.revision} scope={scope} inChat={{
      proposal:view.draft?{member,path,message,draft:view.draft}:undefined,
      mediaKey:keyStore+":media",busy:busy||!!pending,save:body=>void request("save",{key:crypto.randomUUID(),body}),
    }}/></div>:null}
    {view?.state==="editing"&&!pending&&!canSave?<p>当前没有保存这件商品的权限。</p>:null}
    {view?.state==="pending"||pending?<p role="status">商品保存结果待核实。</p>:null}
    {!view||view.state==="pending"||pending?<Button variant="outline" disabled={busy} onClick={()=>void request("read")}>查看最新状态</Button>:null}
    {canSave&&view?.state==="pending"?<Button variant="outline" disabled={busy} onClick={()=>void request("continue")}>继续原保存</Button>:null}
    {canSave&&view?.state==="editing"&&pending?<Button variant="outline" disabled={busy} onClick={()=>void request("save",pending)}>继续原保存</Button>:null}
  </section>;
}
