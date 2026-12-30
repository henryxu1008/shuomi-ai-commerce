"use client";
import {useEffect,useLayoutEffect,useRef,useState} from "react";
import {Button} from "@/components/ui/button";
import {useWorkbenchContext} from "@/components/providers/workbench-context-provider";
import {readSupplyRecord,type SupplyScope} from "@/lib/api/supply-chain";
import {fetchProductTitleProposal} from "@/lib/api/product-title-review-client";
import {parseProductTitleProposal,type ProductTitleProposal} from "@/lib/api/product-title-review";
import type {SupplyOperationItem,SupplyTarget} from "@/lib/contracts/supply-chain";
import type {ListingCommandState} from "./use-listing-command";
import {validateListingTitleReview} from "./title-review-binding";
import {TitleReviewDetail} from "../task-center/title-review-detail";
type Entry={item:SupplyOperationItem;record:SupplyTarget;proposal:ProductTitleProposal};
type BulkProps={scope:SupplyScope;storeId:string;items:SupplyOperationItem[];command:ListingCommandState;permissions:readonly string[]};
export function BulkListingReviewPanel(props:BulkProps){
 const {effectiveMemberId,roles}=useWorkbenchContext();
 if(props.command.foreign)return <p role="alert">请使用原账号和企业核实原操作。</p>;
 // Changing the reviewer or the batch invalidates both the preview and its confirmation.
 const identity=JSON.stringify([props.scope,effectiveMemberId,roles,props.permissions,props.storeId,props.items]);
 return <ScopedBulkReview key={identity} {...props}/>;
}
function ScopedBulkReview({scope,storeId,items,command,permissions}:BulkProps){
 const context=useWorkbenchContext(),[entries,setEntries]=useState<Entry[]>(),[error,setError]=useState(""),[confirmed,setConfirmed]=useState(false),[running,setRunning]=useState(false),[message,setMessage]=useState("");
 const [stopped,setStopped]=useState<number>();
 const active=useRef(false),live=useRef(true);
 useLayoutEffect(()=>{live.current=true;return()=>{live.current=false}},[]);
 useEffect(()=>context.registerOrganizationSwitchGuard(()=>!active.current),[context]);
 useEffect(()=>{if(stopped!==undefined)return;const c=new AbortController();
  void Promise.all(items.map(async item=>{if(!item.recordId||!item.resultReference||item.status!=="review")throw new Error("NOT_READY");const [record,proposal]=await Promise.all([readSupplyRecord(scope,item.recordId,c.signal),fetchProductTitleProposal({...scope,proposalId:item.resultReference,signal:c.signal})]);validateListingTitleReview(proposal,record,item,scope.userId,storeId);if(proposal.state!=="pending"&&proposal.state!=="accepted"&&proposal.state!=="applied")throw new Error("NOT_READY");return {item,record,proposal};})).then(value=>{if(live.current&&!c.signal.aborted)setEntries(value)}).catch(()=>{if(live.current&&!c.signal.aborted)setError("无法核对全部原商品与提案，请刷新后重新选择。");});
  return()=>c.abort();
 },[scope,storeId,items,stopped]);
 const blocked=running||!confirmed||!entries?.length||!permissions.includes("listingkit.admin.write")||command.busy||!!command.pending||!command.ready||!!message;
 async function approve(){if(blocked||active.current||!entries)return;active.current=true;setRunning(true);let completed=0;
  function stop(){setEntries(undefined);setConfirmed(false);setStopped(completed)}
  try{for(const entry of entries){if(!live.current)return;if(entry.proposal.state!=="pending")continue;
   const p=entry.proposal,result=await command.execute("review-decision",{proposalId:p.proposal_id,sourceId:entry.item.sourceId,recordId:entry.record.id,productKey:p.input.product_key,baseVersion:p.input.base_version,input:{action:"accept",expected_revision:p.revision}});
   if(!live.current)return;const saved=parseProductTitleProposal(result);
   if(!saved||saved.state!=="accepted"||saved.proposal_id!==p.proposal_id||saved.owner!==scope.userId||saved.input.product_key!==p.input.product_key||saved.input.base_version!==p.input.base_version||BigInt(saved.revision)!==BigInt(p.revision)+BigInt(1)){stop();return;}
   completed++;setEntries(prior=>prior?.map(value=>value.proposal.proposal_id===saved.proposal_id?{...value,proposal:saved}:value));
  }setMessage(`已批准 ${completed} 件建议；请分别确认应用并补全目标资料。`);
  }catch{if(live.current)stop();}finally{active.current=false;if(live.current)setRunning(false)}
 }
 if(stopped!==undefined){
  const denied=["AUTHENTICATION_REQUIRED","PERMISSION_DENIED","IDENTITY_CONTEXT_CHANGED","ORGANIZATION_CONTEXT_CHANGED","ORGANIZATION_SELECTION_REQUIRED"].includes(command.error??"");
  return <p role="status">已批准 {stopped} 件，处理已停止。{denied?"请核对当前身份和审核权限。":""}{command.pending?"请关闭弹窗，点击「查看审核回执」核实原操作。":"请关闭弹窗，刷新提案后重新核对。"}</p>;
 }
 return <div className="space-y-4"><p className="text-sm">本页所选 {items.length} 件。批准后，请在原审核入口单独确认应用，再保存目标资料。</p>{error?<p role="alert">{error}</p>:!entries?<p role="status">正在核对全部原提案</p>:<>{entries.map(entry=><details open key={entry.item.sourceId} className="rounded-lg border border-border p-4"><summary className="cursor-pointer text-sm font-medium">商品 {entry.record.source.source.productKey}</summary><TitleReviewDetail proposal={entry.proposal}/></details>)}<label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={confirmed} disabled={running||!!message} onChange={e=>setConfirmed(e.target.checked)}/>我已核对以上全部建议</label><Button disabled={blocked} onClick={()=>void approve()}>确认批量审核通过</Button>{!permissions.includes("listingkit.admin.write")?<p className="text-sm">当前企业需要管理员读写权限才能批准。</p>:null}</>}{message?<p role="status">{message}</p>:running?<p role="status">正在逐件批准，请保留当前页面。</p>:null}</div>;
}
