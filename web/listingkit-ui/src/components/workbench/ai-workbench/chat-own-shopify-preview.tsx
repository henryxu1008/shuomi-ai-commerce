"use client";

import {useEffect,useState} from "react";
import {Button} from "@/components/ui/button";
import {requestAIWorkbench,type AIScope} from "@/lib/api/ai-workbench";
import {listChatShopifyStores} from "./chat-shopify-stores";
import type {WorkbenchStore} from "@/lib/api/workbench-stores";
import type {OwnIntakeBody,OwnShopifyPreview} from "@/lib/contracts/ai-workbench";
import {ShopifyDraftDetails} from "../listing/shopify-draft-details";

const stockIssue={
 choose:"这家店铺有多个可用地点，请选择本次库存地点。",
 changed:"之前选择的地点已更改或不可用，请重新选择。",
 empty:"店铺没有可用的库存地点，请在 Shopify 检查自营地点是否启用在线订单发货。",
 unavailable:"暂时无法读取库存地点，请检查店铺连接和店主授予的地点、库存读取权限。",
 incomplete:"请在聊天中补充剩余规格的库存。没有库存的规格请明确填 0。",
 invalid:"请核对各规格的 SKU 和库存，数量需为 0 到 2147483647 之间的整数。",
};
type LocationChoice={store:string;hash:string};

function matchesStock(product:OwnIntakeBody,value:OwnShopifyPreview,locationHash?:string){
 const rows=product.command.action==="create_product"?product.command.product.variants??[]:[];
 const stock=value.draft.initialInventory;
 if(!rows.some(v=>v.stock!==undefined))return !stock&&!value.inventory;
 if(!value.inventory)return false;
 if(!stock)return value.inventory.state!=="ready";
 const option=value.inventory.locations?.find(l=>l.id===stock.location.id);
 return value.inventory.state==="ready"&&!!value.draft.initialInventoryHash&&!!option&&(!locationHash||option.hash===locationHash)&&
  stock.rows.length===rows.length&&rows.every(row=>stock.rows.some(v=>v.sourceId===row.sourceId&&v.sku===row.sku&&v.quantity===row.stock));
}

export function ChatOwnShopifyPreview({scope,product,message,member,path,revision,storeId,choose,disabled,confirm,location,setLocation}:{
 location?:LocationChoice;setLocation:(choice:LocationChoice)=>void;
 scope:AIScope;product:OwnIntakeBody;message:string;member:string;path:string;revision:number;
 storeId?:string;choose:(store:string)=>void;disabled:boolean;confirm:(preview:OwnShopifyPreview)=>void;
}){
 const [stores,setStores]=useState<WorkbenchStore[]|null>();
 const [response,setResponse]=useState<{key:string;preview?:OwnShopifyPreview}>();
 const [retry,setRetry]=useState(0);
 const [skipKey,setSkipKey]=useState<string>();
 const {userId,organizationId}=scope;
 useEffect(()=>{
  const controller=new AbortController();
  const {signal}=controller;
  async function load(){
   const items=await listChatShopifyStores(organizationId,signal);
   if(signal.aborted)return;
   setStores(items.filter(s=>s.connectionStatus==="connected"));
  }
  void load().catch(()=>{if(!signal.aborted)setStores(null)});
  return ()=>controller.abort();
 },[organizationId,userId,member,retry]);
 const shop=storeId?stores?.find(s=>s.id===storeId):stores?.length===1?stores[0]:undefined;
 const selected=shop?.id,version=shop?.version;
 // The composer can re-render on every keystroke. Only the submitted copy gets a preview.
 const serialized=JSON.stringify(product);
 const locationHash=selected&&location?.store===selected?location.hash:undefined;
 const key=JSON.stringify([userId,organizationId,member,path,message,revision,selected,version,serialized,locationHash,retry]);
 useEffect(()=>{
  if(!selected)return;
  const controller=new AbortController();
  const {signal}=controller;
  const submitted:OwnIntakeBody=JSON.parse(serialized);
  void requestAIWorkbench({route:"own-intake-shopify-preview",method:"POST",path:path+"/shopify-preview",
   expectedMember:member,scope:{userId,organizationId},key:crypto.randomUUID(),signal,
   body:{storeId:selected,expected:revision,product:submitted,locationHash}})
   .then(value=>{
    if(signal.aborted)return;
    if(value.messageId!==message||value.revision!==revision||value.storeId!==selected||value.storeVersion!==version||
       !matchesStock(submitted,value,locationHash))throw Error();
    setResponse({key,preview:value});
   }).catch(()=>{if(!signal.aborted)setResponse({key})});
  return ()=>controller.abort();
 },[selected,version,serialized,locationHash,key,path,message,revision,member,userId,organizationId]);
 const current=response?.key===key?response:undefined;
 const preview=current?.preview;
 const inventory=preview?.inventory;
 const choices=inventory?.locations??[];
 const selectedLocation=choices.find(l=>l.id===preview?.draft.initialInventory?.location.id);
 const issue=inventory&&inventory.state!=="ready"?stockIssue[inventory.state]:undefined;
 const skip=!!issue&&skipKey===key;
 const pending=!!issue&&!skip;
 const refresh=<Button size="sm" variant="outline" disabled={disabled} onClick={()=>{setStores(undefined);setRetry(n=>n+1)}}>重新核对</Button>;
 return <section aria-label="Shopify 草稿预览" className="grid min-w-0 gap-3 border-t pt-3">
  <h3 className="font-medium">Shopify 草稿预览</h3>
  {stores===undefined?<p role="status">正在读取店铺…</p>:!stores?.length?
   <div role="alert">{stores===null?"暂时无法读取店铺。":"请先连接一家 Shopify 店铺。"} {refresh}</div>:
   <>
    {stores.length>1||!shop?<label>目标店铺 <select className="max-w-full rounded border bg-background p-1" value={selected??""}
     disabled={disabled} onChange={e=>choose(e.target.value)}>
     <option value="" disabled>选择 Shopify 店铺</option>
     {stores.map(s=><option key={s.id} value={s.id}>{s.name}</option>)}
    </select></label>:null}
    {shop&&(!current?<p role="status">正在核对 {shop.name} 的草稿…</p>:preview?<>
      <p className="text-muted-foreground">{shop.name} · {preview.draft.shopDomain}</p>
      {pending&&<p role="status">{issue}</p>}
      {!skip&&choices.length>0&&(choices.length>1||!selectedLocation)&&<label className="grid min-w-0 gap-1">库存地点
       <select className="w-full min-w-0 rounded border bg-background p-2" disabled={disabled} value={selectedLocation?.hash??""}
        onChange={e=>setLocation({store:shop.id,hash:e.target.value})}>
        <option value="" disabled>请选择地点</option>
        {choices.map(l=><option key={l.id} value={l.hash}>{[l.name,l.city,l.country].filter(Boolean).join(" · ")}</option>)}
       </select>
      </label>}
      {pending&&["empty","unavailable"].includes(inventory?.state??"")&&<div>{refresh}</div>}
      {issue&&<label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={skip} disabled={disabled}
        onChange={e=>setSkipKey(e.target.checked?key:undefined)}/>本次只保存商品资料中的库存，不写入 Shopify</label>}
      <ShopifyDraftDetails draft={preview.draft} stockPending={pending}/>
      {!pending&&<>
       <p className="text-xs text-muted-foreground">可直接回复修改。确认后会保存商品和所选原图，创建草稿并回查{preview.draft.initialInventory?"商品和各规格库存":""}，不会上架。</p>
       <Button className="w-fit max-w-full" disabled={disabled} onClick={()=>confirm(preview)}>确认创建 Shopify 草稿</Button>
      </>}
    </>:<div role="alert">暂时无法预览。请核对店铺授权、售价币种和规格配图，修改后请重新准备刊登。 {refresh}</div>)}
   </>}
 </section>;
}
