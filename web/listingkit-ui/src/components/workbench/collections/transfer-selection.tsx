"use client";
import {useEffect,useRef,useState} from "react";
import {Button} from "@/components/ui/button";
import {listCollectionItems,readCollectionItem,readCollectionBatch,type CollectionScope} from "@/lib/api/product-collection";
import {canTransferItem,isResearchFixtureProduct,type CollectionBatch,type CollectionItem} from "@/lib/contracts/product-collection";
import {selectionOf,type ResearchSelection} from "@/lib/contracts/market-research";
import {HandoffChanged} from "@/lib/api/research-handoff";

async function readOriginals(scope:CollectionScope,batch:CollectionBatch,original:ResearchSelection[],signal:AbortSignal) {
 if(!original.length)throw new HandoffChanged();
 const details=await Promise.all(original.map(choice=>readCollectionItem(scope,choice.itemId,signal)));
 signal.throwIfAborted();
 if(details.some(({item},i)=>!canTransferItem(batch,item)||JSON.stringify(selectionOf(item))!==JSON.stringify(original[i])))
  throw new HandoffChanged();
 return details;
}

export function TransferSelection({scope,batch,blocked,initialSelections,submit,fixedResearch=false,onOriginalError}:{fixedResearch?:boolean;onOriginalError?:(error:unknown)=>void;scope:CollectionScope;batch:CollectionBatch;blocked:boolean;initialSelections?:ResearchSelection[];submit:(input:{batchId:string;expectedRevision:number;itemIds?:string[]})=>void|Promise<void>}){
 const [subset,setSubset]=useState(!batch.supplyTransferSupported||!!initialSelections),[items,setItems]=useState<CollectionItem[]>([]),[selected,setSelected]=useState<CollectionItem[]>([]),[after,setAfter]=useState<string>(),[next,setNext]=useState<string>(),[loading,setLoading]=useState(false),[error,setError]=useState(""),[stale,setStale]=useState(false);
 const lifetime=useRef<AbortController|null>(null),flight=useRef(false);
 useEffect(()=>{const controller=new AbortController();lifetime.current=controller;return()=>controller.abort();},[]);
 useEffect(()=>{if(!subset||fixedResearch)return;const controller=new AbortController();void Promise.resolve().then(async()=>{if(controller.signal.aborted)return;setLoading(true);try{const page=await listCollectionItems(scope,batch.id,{limit:50,after},controller.signal);if(!controller.signal.aborted){setItems(page.items);setNext(page.nextCursor);}}catch{if(!controller.signal.aborted)setError("无法读取本批商品，请重新打开弹窗。");}finally{if(!controller.signal.aborted)setLoading(false);}});return()=>controller.abort();},[scope,batch.id,subset,after,fixedResearch]);
 useEffect(()=>{
  if(!initialSelections)return;
  const controller=new AbortController();
  const signal=fixedResearch?AbortSignal.any([controller.signal,AbortSignal.timeout(10_000)]):controller.signal;
  void readOriginals(scope,batch,initialSelections,signal).then(details=>{
   if(!controller.signal.aborted)setSelected(details.map(({item,product})=>fixedResearch?{...item,title:product.title?.trim()||item.title?.trim()}:item));
  }).catch(error=>{
   if(controller.signal.aborted)return;
   setStale(true);
   setError(fixedResearch?"研究原始版本已变化或不可读取，请返回研究页重新核对。":"研究预填的原始版本已变化或不可读取，请返回研究页重新核对；也可清除预填后进行新的商品选择。");
   onOriginalError?.(error);
  });
  return()=>controller.abort();
 },[scope,batch,initialSelections,fixedResearch,onOriginalError]);
 async function confirm(){
  if(blocked||loading||stale||flight.current||subset&&!selected.length||fixedResearch&&(!subset||selected.length!==1))return;
  if(!subset){if(!batch.supplyTransferSupported||initialSelections||batch.archivedAt||batch.count===0)return;submit({batchId:batch.id,expectedRevision:batch.revision});return}
  const controller=lifetime.current;
  if(!controller)return;
  flight.current=true;setLoading(true);setError("");
  try{
   const signal=fixedResearch?AbortSignal.any([controller.signal,AbortSignal.timeout(10_000)]):controller.signal;
   const current=await readCollectionBatch(scope,batch.id,signal);
   signal.throwIfAborted();
   if(current.id!==batch.id||current.revision!==batch.revision||current.archivedAt)throw new HandoffChanged();
   const originals=await readOriginals(scope,current,initialSelections??selected.map(selectionOf),signal);
   if(originals.length!==selected.length||originals.some(({item},i)=>item.id!==selected[i].id||item.source.kind!==selected[i].source.kind))
    throw new HandoffChanged();
   signal.throwIfAborted();
   await submit({batchId:batch.id,expectedRevision:batch.revision,itemIds:selected.map(i=>i.id)});
  }catch(error){
   if(!controller.signal.aborted){
    setStale(true);setError("批次或所选商品已变化，请重新打开并确认，未提交转入。");
    onOriginalError?.(error);
   }
  }finally{flight.current=false;if(!controller.signal.aborted)setLoading(false)}
 }
 const disabled=blocked||loading||stale;
 return <div className="space-y-4"><p>批次：{batch.name} · 共 {batch.count} 件商品</p>{!fixedResearch?<fieldset disabled={blocked||loading||!!initialSelections&&!stale} className="flex flex-wrap gap-4"><legend className="mb-2 font-medium">转入范围</legend><label><input type="radio" name="transfer-scope" disabled={!batch.supplyTransferSupported} checked={!subset} onChange={()=>{setSubset(false);setError("");}}/> 整批转入（全部 {batch.count} 件）</label><label><input type="radio" name="transfer-scope" checked={subset} onChange={()=>setSubset(true)}/> 选择本批商品</label></fieldset>:null}
 {!batch.supplyTransferSupported&&!fixedResearch?<p className="text-sm text-muted-foreground">本批包含暂不能转入的商品，请勾选可转入的商品。</p>:null}
 {subset?<><p className="text-sm text-muted-foreground">{fixedResearch?`已选 ${selected.length} 件。`:`已选 ${selected.length} 件。仅转入下列勾选商品；空选择不能提交。`}</p>
 {fixedResearch?selected.map(item=><div key={item.id}>
  <p className="break-words">已选：{item.title||"未命名商品"}</p>
  <p className="text-sm text-muted-foreground">{isResearchFixtureProduct(item.source.productKey)?"合成原件 · ":""}原件版本 {item.source.version}</p>
 </div>):<><div className="max-h-72 space-y-2 overflow-y-auto">{items.map(i=><label key={i.id} className="flex items-start gap-3 rounded-lg border border-border p-3"><input aria-label={"选择"+(i.title||i.source.productKey)} type="checkbox" disabled={disabled||!!initialSelections||!canTransferItem(batch,i)} checked={selected.some(v=>v.id===i.id)} onChange={()=>setSelected(old=>old.some(v=>v.id===i.id)?old.filter(v=>v.id!==i.id):old.length<1000?[...old,i]:old)}/><span className="min-w-0 break-words">{i.title||i.source.productKey}<small className="block text-muted-foreground">原件版本 {i.source.version}{canTransferItem(batch,i)?"":i.source.kind==="sds_template"?" · SDS 模板须先定制成品":" · 暂不能转入"}</small></span></label>)}</div>{selected.filter(i=>!items.some(v=>v.id===i.id)).map(i=><p key={i.id}>已选：{i.title||i.source.productKey}（其他页）</p>)}<div className="flex gap-2">{after?<Button variant="outline" disabled={loading} onClick={()=>setAfter(undefined)}>商品首页</Button>:null}{next?<Button variant="outline" disabled={loading} onClick={()=>setAfter(next)}>下一页商品</Button>:null}</div></>}</>:<p>将“{batch.name}”的全部 {batch.count} 件商品转入待上传。</p>}
 {initialSelections?<p className="text-sm text-muted-foreground">{fixedResearch?"仅转入本次批准的一件商品。确认时会重新核对项目与原件。":"研究预填仅是建议。此处核对原始版本后再次确认，不代表商品已经转入。"}</p>:null}{error?<p role="alert">{error}</p>:null}
 {!fixedResearch&&(initialSelections||stale)?<Button variant="outline" disabled={blocked} onClick={()=>{location.href="/workbench/data/mine?batchId="+batch.id;}}>清除预填并重新选择</Button>:null}
 <p className="text-sm text-muted-foreground">确认后保留原始资料来源，进入待上传；转入结果未知时沿原操作核实。</p><Button disabled={disabled||subset&&!selected.length} onClick={()=>void confirm()}>{subset?"确认加入所选商品":"确认加入"}</Button></div>;
}
