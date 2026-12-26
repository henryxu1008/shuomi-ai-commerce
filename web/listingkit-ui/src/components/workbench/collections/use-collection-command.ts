"use client";

import {useEffect,useLayoutEffect,useMemo,useRef,useState} from "react";
import {useWorkbenchContext} from "@/components/providers/workbench-context-provider";
import {collectionIntentStorageKey} from "@/lib/api/collection-intent";
import {CollectionAPIError,mutateCollection,readCollectionOperation,type CollectionIntent,type CollectionScope} from "@/lib/api/product-collection";
import {collectionCommandSchema,type CollectionCommand} from "@/lib/contracts/product-collection";

export const collectionFailureText:Record<string,string>={
  COLLECTION_BUSY:"另一页面正在处理我的数据，请稍后核实原操作。",
  COLLECTION_LOCK_UNAVAILABLE:"浏览器暂时无法保护跨页操作，本次未提交。请恢复跨页锁定功能后重试。",
  COLLECTION_LOCK_LOST:"跨页操作已中断，请保留原请求，稍后核实结果。",
  OUTCOME_UNKNOWN:"结果待核实",INTENT_STORAGE_UNAVAILABLE:"无法保存原请求，请恢复浏览器存储后重试。",REVISION_CONFLICT:"资料已发生变化，请刷新后重试。",PERMISSION_DENIED:"当前权限不足。",NOT_FOUND:"未找到当前身份下的记录。",ORGANIZATION_CONTEXT_CHANGED:"企业上下文已变化。",IDENTITY_CONTEXT_CHANGED:"登录身份已变化。",INVALID_REQUEST:"请检查填写内容。",STORAGE_LIMIT_EXCEEDED:"企业存储空间不足，请扩容后重试。",AUTHENTICATION_REQUIRED:"请重新登录后再核实原操作。",RECEIPT_MISMATCH:"无法确认回执是否属于原操作，请保留原请求并重新核实。"};
type Receipt=Awaited<ReturnType<typeof readCollectionOperation>>;
function matchesReceipt(command:CollectionCommand,receipt:Receipt){
  if("expectedRevision" in command&&receipt.revision!==command.expectedRevision+1)return false;
  switch(command.action){
    case "archive_batch":
    case "rename_batch":return !receipt.itemId&&receipt.batchId===command.batchId;
    case "move_item":return receipt.itemId===command.itemId&&receipt.batchId===command.targetBatchId;
    case "revise_product":
    case "archive_item":return receipt.itemId===command.itemId;
    case "create_batch":return !!receipt.batchId&&!receipt.itemId&&receipt.revision===1;
    case "import_products":return !!receipt.batchId&&!receipt.itemId&&receipt.revision===1+command.products.length;
    case "create_product":
    case "add_acquisition":return !!receipt.itemId&&(!command.batchId||receipt.batchId===command.batchId)&&receipt.revision===1;
  }
}

export function collectionAccessDenied(code:string){
  return ["AUTHENTICATION_REQUIRED","FORBIDDEN","PERMISSION_DENIED","IDENTITY_CONTEXT_CHANGED","ORGANIZATION_CONTEXT_CHANGED","ORGANIZATION_ACCESS_REVOKED"].includes(code);
}

export function useCollectionCommand(scope:CollectionScope,onSaved:(receipt:Receipt,intent:CollectionIntent)=>void,blocked=false,readDenied=false){
  const context=useWorkbenchContext(),pending=context.pendingCollectionIntent;
  const [busy,setBusy]=useState(false),[error,setError]=useState<string|null>(null);
  const [accessDenied,setAccessDenied]=useState(false);
  const [submitted,setSubmitted]=useState<CollectionIntent>();
  const canManage=!readDenied&&context.permissions.includes("workbench.collection.manage");
  const canRead=!readDenied&&context.permissions.includes("workbench.collection.read");
  const member=context.effectiveMemberId;
  const {userId,organizationId}=scope;
  const ready=context.collectionIntentReady&&!context.isLoading&&!context.isSwitching&&!context.selectionRequired&&
    !context.error&&!context.blockingError&&context.user?.id===userId&&context.effectiveOrganization?.id===organizationId;
  const authority=useMemo(()=>({canManage,canRead,member,userId,organizationId,ready}),[canManage,canRead,member,userId,organizationId,ready]);
  const request=useMemo(()=>({pending,authority}),[pending,authority]);
  const [missing,setMissing]=useState<typeof request>();
  const flight=useRef<{controller:AbortController;intent:CollectionIntent|null;authority:typeof authority;waitingToWrite:boolean}|null>(null);
  const saved=useRef(onSaved);
  useLayoutEffect(()=>{saved.current=onSaved},[onSaved]);
  useLayoutEffect(()=>{
    const running=flight.current;
    if(running&&(pending!==running.intent||authority!==running.authority||running.waitingToWrite&&blocked))running.controller.abort();
  },[pending,authority,blocked]);
  useLayoutEffect(()=>()=>{flight.current?.controller.abort();flight.current=null},[]);
  useEffect(()=>context.registerOrganizationSwitchGuard(()=>!flight.current),[context]);
  const foreign=!!pending&&(pending.userId!==scope.userId||pending.organizationId!==scope.organizationId);
  const available=!busy&&!foreign&&ready;
  const canCheck=available&&canRead;
  const canWrite=available&&canManage&&!blocked&&!accessDenied;
  // Only a clean by-key miss for this exact request and access can enable a replay.
  const canRetry=canCheck&&canWrite&&!!pending&&missing===request;
  async function run(input:CollectionCommand,original?:CollectionIntent,verify=false){
    if(flight.current||original&&(original!==pending||foreign))return;
    if(verify ? !original||!canCheck : original ? !canRetry : !canWrite||pending)return;
    const parsed=collectionCommandSchema.safeParse(input);
    if(!parsed.success){setError("INVALID_REQUEST");return}
    const controller=new AbortController();
    flight.current={controller,intent:original??null,authority,waitingToWrite:!verify};
    setMissing(undefined);setBusy(true);setError(null);
    let started=false;
    try{
      // All commands share this one storage slot, even across identities. A queued
      // click could otherwise become a new command after a successful clear.
      return await navigator.locks.request(collectionIntentStorageKey,{ifAvailable:true},async lock=>{
        if(controller.signal.aborted||flight.current?.controller!==controller)return;
        if(!lock){setError("COLLECTION_BUSY");return}
        const intent=original??{...scope,key:crypto.randomUUID(),command:parsed.data};
        if(!context.setPendingCollectionIntent(intent,original??null)){setError("INTENT_STORAGE_UNAVAILABLE");return}
        flight.current.intent=intent;
        flight.current.waitingToWrite=false;
        if(!original)setSubmitted(intent);
        started=true;
        return perform(intent,controller,!!original,verify);
      });
    }catch{
      // A stolen lock rejects request() but the callback may still receive a
      // response. It no longer owns either the displayed result or the slot.
      if(!controller.signal.aborted){
        controller.abort();
        setError(started?"COLLECTION_LOCK_LOST":"COLLECTION_LOCK_UNAVAILABLE");
      }
    }finally{
      if(flight.current?.controller===controller){flight.current=null;setBusy(false)}
    }
  }
  async function perform(intent:CollectionIntent,controller:AbortController,replay:boolean,verify:boolean){
    try{
      const receipt=await(verify?readCollectionOperation(intent,controller.signal):mutateCollection(intent,controller.signal));
      if(controller.signal.aborted)return;
      if(!matchesReceipt(intent.command,receipt)){setError("RECEIPT_MISMATCH");return}
      if(!context.setPendingCollectionIntent(null,intent)){setError("INTENT_STORAGE_UNAVAILABLE");return}
      setAccessDenied(false);
      saved.current(receipt,intent);
      return receipt;
    }catch(failure){
      if(controller.signal.aborted)return;
      const code=failure instanceof CollectionAPIError?failure.code:"DEPENDENCY_UNAVAILABLE";
      const denied=collectionAccessDenied(code)||failure instanceof CollectionAPIError&&(failure.status===401||failure.status===403);
      if(denied)setAccessDenied(true);
      if(verify){
        if(failure instanceof CollectionAPIError&&failure.status===404&&code==="NOT_FOUND"){
          if(!context.setPendingCollectionIntent(intent,intent)){setError("INTENT_STORAGE_UNAVAILABLE");return}
          setAccessDenied(false);setMissing(request);
        }else setError(code);
      }else if(failure instanceof CollectionAPIError&&failure.status>=400&&failure.status<500&&code!=="OUTCOME_UNKNOWN"){
        // A denied replay may never have reached the original operation owner.
        if(replay&&denied)setError(code);
        else setError(context.setPendingCollectionIntent(null,intent)?code:"INTENT_STORAGE_UNAVAILABLE");
      }else setError("OUTCOME_UNKNOWN");
    }
  }
  function dismissLockNotice(){
    if(!pending&&!flight.current&&(error==="COLLECTION_BUSY"||error==="COLLECTION_LOCK_UNAVAILABLE"))setError(null);
  }
  return {run,pending,submitted,busy,error,dismissLockNotice,foreign,canRead,canCheck,canRetry,accessDenied,missing:missing===request,locked:!canWrite||!!pending};
}
