"use client";
import {useCallback,useState,useSyncExternalStore} from "react";
import {useQuery} from "@tanstack/react-query";
import {Button} from "@/components/ui/button";
import {Card} from "@/components/ui/card";
import {confirmPODShopifyPreparation,previewPODShopifyPreparation,readPODShopifyPrepared} from "@/lib/api/pod";
import {MarketAPIError,type MarketScope} from "@/lib/api/supply-market";
import {podShopifyPreparationInput} from "@/lib/contracts/pod";

const fields=[["sku","商品 SKU"],["color","颜色"],["size","尺码"],["price","售价（USD）"]] as const;

export function PODShopifyPreparationCard({id,scope}:{id:string;scope:MarketScope}){
 const [input,setInput]=useState({sku:"",color:"",size:"",price:"",currency:"USD" as const});
 const [previewHash,setPreviewHash]=useState("");
 const [busy,setBusy]=useState(false);
 const [message,setMessage]=useState("");
 const [saved,setSaved]=useState(false);
 const [uncertain,setUncertain]=useState(false);
 // Only a browser recovery hint, not a receipt or permission. Set it before
 // dispatch so a refresh, lost ACK, or stale 404 cannot reopen confirmation.
 const marker="pod-save-check:"+JSON.stringify([scope.organizationId,scope.userId,id]);
 const subscribe=useCallback((update:()=>void)=>{
  window.addEventListener("storage",update);
  return ()=>window.removeEventListener("storage",update);
 },[]);
 const readMarker=useCallback(()=>{
  try{return window.localStorage.getItem(marker)==="pending"?"pending":"clear"}catch{return "unavailable"}
 },[marker]);
 const markerState=useSyncExternalStore(subscribe,readMarker,()=>"loading");
 const readOnly=uncertain||markerState!=="clear";
 const receipt=useQuery({queryKey:["pod-prepared",scope.organizationId,scope.userId,id],queryFn:async({signal})=>{
  try{return await readPODShopifyPrepared(scope,id,signal)}catch(e){if(e instanceof MarketAPIError&&e.status===404)return null;throw e}
 },retry:false});
 const prepared=saved||!!receipt.data;
 function change(field:"sku"|"color"|"size"|"price",value:string){
  setInput(previous=>({...previous,[field]:value}));setPreviewHash("");setMessage("");
 }
 async function submit(confirm:boolean){
  if(busy||readOnly||prepared||readMarker()!=="clear")return;
  const data=podShopifyPreparationInput.safeParse(input);
  if(!data.success){setMessage("请填写 SKU、颜色、尺码与两位小数的美元售价。");return;}
  if(confirm&&!previewHash)return;
  setBusy(true);setMessage("");
  try{
   if(!confirm){const result=await previewPODShopifyPreparation(scope,id,data.data);setPreviewHash(result.previewHash)}
   else {window.localStorage.setItem(marker,"pending");await confirmPODShopifyPreparation(scope,id,{...data.data,previewHash});setSaved(true);setPreviewHash("");void receipt.refetch()}
  }catch(e){
   if(confirm&&(!(e instanceof MarketAPIError)||e.code==="OUTCOME_UNKNOWN"||e.status===404||e.status>=500)){
    setUncertain(true);setMessage("保存结果待核实。请先读取原保存结果，不要重新提交。");
   }else{
    if(confirm){try{window.localStorage.removeItem(marker)}catch{setUncertain(true)}}
    setPreviewHash("");setMessage("暂时不能保存这件商品，请核对原成品和商品资料。");
   }
  }finally{setBusy(false);}
 }
 return <Card className="space-y-3 p-5">
  <h2 className="font-semibold">保存到硕米商品</h2>
  {receipt.isPending?<p role="status">正在读取原保存结果…</p>:prepared?<p role="status">已保存到硕米商品，未发往 Shopify。</p>:<>
   <p>只保存商品资料，不会上架、下生产单或扣款。</p>
   <fieldset className="grid gap-2 sm:grid-cols-2" disabled={busy||readOnly}>
    {fields.map(([field,label])=><label className="block" key={field}>{label}<input className="block w-full rounded border bg-background p-2" value={input[field]} onChange={e=>change(field,e.target.value)}/></label>)}
   </fieldset>
   {previewHash?<p role="status">请确认 SKU、尺码、颜色和价格。接下来只保存商品资料。</p>:null}
   {readOnly&&!message&&markerState!=="loading"?<p role="status">暂不能再次提交，请先读取原保存结果。</p>:null}
   {message?<p role="status">{message}</p>:null}
   <div className="flex flex-wrap gap-2">
    {!readOnly&&<Button type="button" disabled={busy||receipt.isPending||!!receipt.error} onClick={()=>void submit(!!previewHash)}>{previewHash?"确认并保存资料":"核对商品资料"}</Button>}
    {(readOnly||receipt.error)&&<Button type="button" variant="outline" disabled={receipt.isFetching} onClick={()=>void receipt.refetch()}>读取原保存结果</Button>}
   </div>
  </>}
 </Card>;
}
