"use client";

import {useEffect,useRef,useState} from "react";
import type {z} from "zod";
import {CheckCircle2,MapPin,Truck} from "lucide-react";
import {Button} from "@/components/ui/button";
import {Select} from "@/components/ui/select";
import {readShopifyDelivery,type SupplyScope} from "@/lib/api/supply-chain";
import type {deliveryProof,messageDeliveryView,deliveryAddition,shopifyChannelBase} from "@/lib/contracts/shopify-channel";

export type DeliveryProof=z.infer<typeof deliveryProof>;
type View=z.infer<typeof messageDeliveryView>;
type Destination=Pick<DeliveryProof,"marketId"|"country">;

const guidance:Record<string,string>={
  delivery_access:"请店主在连接店铺时授权配送检查，并确认店铺服务有效。",
  delivery_source_changed:"原配送系列的授权或商品来源已变化。请核对此商品的原配送系列后重新检查。",
  market_model:"当前店铺的配送设置暂不支持自动核对。请在 Shopify 后台查看配送方式。",
  market_unclear:"无法确定买家适用的唯一市场，请在 Shopify 核对销售区域和市场继承设置。",
  shipping_off:"该市场没有启用配送，请先在 Shopify 后台设置。",
  rules_incomplete:"未能读全配送规则。请稍后重查，或在 Shopify 核对运费选项。",
  rate_incomplete:"运费条件未能覆盖所有金额，请核对运费币种、分段和计价方式。",
  other_shipping:"其他应用的配送规则尚未核实，请核对店铺的配送设置。",
  stock_unverified:"缺少原发货地点或规格的库存凭据，暂时无法核实。",
  membership_unverified:"无法确认商品所属系列，请核对系列的商品范围。",
  location_unavailable:"该地点暂不能处理在线订单，请核对地点状态。",
  no_stock:"该地点没有可售库存。",
  stock_changed:"库存或追踪设置已变化，请重新核对。",
  origin_missing:"未找到从此地点发往目标市场的规则。请在 Shopify 核对发货地点。",
  collection_missing:"此规格还未纳入适用运费的商品系列。",
  collection_sources:"运费系列的商品来源不唯一或未设置。请在 Shopify 核对该系列包含的商品。",
  collection_channels:"该系列已有渠道关联或发布安排。请先在 Shopify 核对加入后会影响哪些渠道。",
  collection_visibility:"未能确认该系列是否已公开，请先在 Shopify 核对系列的发布渠道。",
  collection_type:"该系列的来源不支持直接添加整件商品。请在 Shopify 核对系列收录的商品或规格。",
  collection_identity:"未能识别系列的商品来源。请在 Shopify 核对该系列，暂时无法从这里添加。",
  collection_owner:"未能确认该系列由谁管理或是否共享。请联系店主核对系列来源。",
  collection_shared:"该系列的来源可共享，加入商品可能影响其他系列。请在 Shopify 核对共享范围。",
  collection_app:"该系列的商品来源关联了应用。请在 Shopify 核对该应用和系列的商品范围。",
  collection_rules_unverified:"未能读全该系列的筛选或排除条件，请在 Shopify 核对商品范围。",
  collection_automatic:"该系列按条件收录商品。请在 Shopify 查看商品需要满足哪些条件。",
  collection_excluded:"该系列有排除设置。请在 Shopify 核对排除范围，再决定是否加入。",
  collection_choice:"该地点涉及多个运费系列，无法确定应加入哪一个。请在 Shopify 核对适用的系列。",
  collection_partial:"商品已在系列中，但部分规格未覆盖。请在 Shopify 检查系列包含的规格。",
  collection_read_only:"此处只能核对配送。请查看原刊登记录，若仍无法加入，请在 Shopify 核对该系列。",
  collection_history:"暂时无法确认这件商品是否已提交过加入系列或发布请求。请先查看原刊登记录。",
  collection_access:"未能确认加入系列的权限。请核对店铺授权和服务期限后重新检查。",
  draft_channel:"未能确认草稿的销售渠道。请在 Shopify 核对渠道关联和自动发布设置。",
  draft_product:"草稿内容未通过核对。请在 Shopify 检查标题、描述、图片和各规格售价。",
  draft_access:"未能重新核实店铺授权或各规格库存。请查看最新状态后重新检查。",
  draft_unverified:"暂时无法复核原草稿。请核对商品资料、图片、库存和店铺授权后重新检查。",
  draft_changed:"草稿状态或授权时段已变化。请查看商品最新状态后重新检查。",
  collection_expired:"本次核对已过期。请重新检查配送。",
  collection_details:"未能确认商品与系列的对应关系。请核对原草稿和系列后重新检查。",
};
function explain(reason?:string){return guidance[reason??""]??"暂时无法核实，请重新检查。"}
const region=new Intl.DisplayNames(["zh-Hans"],{type:"region"});
type DeliveryGroup=NonNullable<NonNullable<View["check"]>["groups"]>[number];

function DeliveryRateSummary({group}:{group:DeliveryGroup}){
  return <p>{group.option} · {group.rates.map(rate=>(rate.max||rate.min!=="0"?rate.min+"–"+(rate.max??"以上")+" 订单金额，":"")+rate.currency+" "+rate.price).join(" / ")}{group.freeOver?"，满 "+group.freeOver+" 免邮":""}</p>;
}

export function DeliverySummary({proof,check}:{proof?:DeliveryProof;check?:View["check"]}){
  if(!proof)return null;
  return <div className="space-y-1 text-sm">
    <p className="flex items-center gap-2"><CheckCircle2 size={16} aria-hidden/>{region.of(proof.country)} · 各规格已匹配配送规则，结账运费以店面为准。</p>
    {check?.groups?.map(group=><DeliveryRateSummary key={group.id} group={group}/>)}
  </div>;
}

export function useDeliveryChoice(key:string){
  const [choice,setChoice]=useState<{key:string;destination:Destination}>();
  return {initial:choice?.key===key?choice.destination:undefined,onChoose:(destination:Destination)=>setChoice({key,destination})};
}

export function ShopifyDelivery({scope,draft,disabled,onReady,messagePath,onRepair,initial,onChoose}:{
  scope:SupplyScope; draft:z.infer<typeof shopifyChannelBase>;disabled:boolean;
  onReady:(proof?:DeliveryProof)=>void;
  initial?:Destination;onChoose?:(d:Destination)=>void;
  messagePath?:string;onRepair?:(input:z.infer<typeof deliveryAddition>)=>void;
}){
  const [view,setView]=useState<View>();
  const [selection,setSelection]=useState<Destination|undefined>(initial);
  const [busy,setBusy]=useState(false);
  const [failed,setFailed]=useState(false);
  const current=useRef<AbortController|null>(null);
  useEffect(()=>()=>{current.current?.abort();current.current=null},[]);
  async function read(destination?:Destination){
    if(disabled||current.current)return;
    const controller=new AbortController();
    current.current=controller;
    if(destination)onChoose?.(destination);
    setSelection(destination);setBusy(true);setFailed(false);
    try{
      const result=await readShopifyDelivery(scope,{...draft,destination},controller.signal,messagePath);
      if(controller.signal.aborted)return;
      if(!result.enabled){setView(undefined);onReady();return}
      setView(result);
    }catch{if(!controller.signal.aborted)setFailed(true)}
    finally{if(!controller.signal.aborted){setBusy(false);current.current=null}}
  }
  if(!view&&!failed)return <Button disabled={disabled||busy} onClick={()=>void read(selection)}>{busy?"正在读取配送设置…":selection?`重新核对${region.of(selection.country)}配送`:"核对发布信息"}</Button>;
  const choices=view?.markets?.flatMap(m=>m.countries.map(country=>({marketId:m.id,name:m.name,country})))??[];
  const index=choices.findIndex(v=>v.marketId===selection?.marketId&&v.country===selection?.country);
  const check=!failed&&!busy&&index>=0&&view?.check?.destination.marketId===selection?.marketId&&view?.check?.destination.country===selection?.country?view?.check:undefined;
  const proposal=check&&!view?.reason&&check.status==="blocked"&&messagePath&&onRepair?view?.proposal:undefined;
  const ready=check?.status==="matched"&&check.rows.every(r=>r.status==="matched")&&!view?.reason;
  const publication=ready?check.publicationProof:undefined;
  return <section aria-label="目标市场与配送检查" className="min-w-0 space-y-3 rounded-xl border bg-muted/20 p-4 text-sm [overflow-wrap:anywhere]">
    <div className="flex flex-wrap items-center justify-between gap-2">
      <strong className="flex items-center gap-2"><Truck size={18} aria-hidden/>配送检查</strong>
      {view?.location?<span className="flex items-center gap-1 text-muted-foreground"><MapPin size={14} aria-hidden/>从 {view.location} 发货</span>:null}
    </div>
    {choices.length?<label className="grid gap-1.5">目标市场和收货地区
      <Select disabled={disabled||busy} value={index<0?"":String(index)} onChange={e=>{
        const choice=choices[Number(e.target.value)];
        if(choice)void read({marketId:choice.marketId,country:choice.country});
      }}>
        <option value="" disabled>选择买家的收货地区</option>
        {choices.map((c,i)=><option key={i} value={String(i)}>{c.name} · {region.of(c.country)}</option>)}
      </Select>
    </label>:null}
    {failed?<p role="alert">未能完成配送检查。请确认店铺授权、服务期和发布时段后重查。</p>:null}
    <div role="status" aria-live="polite" className="space-y-2">
      {busy?"正在逐项核对库存与运费…":check?<><p className="font-medium">{ready?"所有规格均已匹配配送规则":check.status==="blocked"?"需要先处理以下问题":"尚不能确认配送条件"}</p>
        {check.reason?<p>{explain(check.reason)}</p>:null}
        <ul className="divide-y rounded-lg border bg-background px-3">
          {check.rows.map(row=>{
            const group=check.groups?.find(g=>g.id===row.groupId);
            return <li key={row.sku} className="flex flex-wrap items-center justify-between gap-x-4 gap-y-1 py-2">
              <span className="font-medium">{row.sku}</span>
              <span>{row.available===null?"库存待核实":"可售 "+row.available}</span>
              <span className="basis-full text-muted-foreground">{row.status==="matched"?group?.option??"规则匹配":row.reason===check.reason?"待核实":explain(row.reason)}</span>
            </li>;
          })}
        </ul>
        {check.groups?.map(group=><DeliveryRateSummary key={group.id} group={group}/>)}
        <p className="text-xs text-muted-foreground">{view?.checkedAt?new Date(view.checkedAt).toLocaleTimeString("zh-CN")+" 核对 · ":""}仅核对配送设置，尚未测试加购和结账。</p>
      </>:!failed&&view?.reason?explain(view.reason):null}
    </div>
    {proposal&&onRepair?<div className="space-y-2 rounded-lg border bg-background p-3">
      <strong>将「{proposal.title}」加入「{proposal.collection}」</strong>
      <p>{proposal.domain} · {view?.location} → {region.of(proposal.input.delivery.country)}</p>
      <p>只加入这件商品，所有规格都将适用这个系列的既有规则。加入后仍需单独确认发布。</p>
      <Button disabled={disabled||busy} onClick={()=>onRepair(proposal.input)}>确认加入此系列</Button>
    </div>:check&&!check.reason&&check.rows.some(r=>r.reason==="collection_missing")?<p>请在 Shopify 核对商品系列和发货地点，确认配送规则覆盖这些规格后再检查。</p>:null}
    <div className="flex flex-wrap gap-2">
      {publication?<Button disabled={disabled||busy} onClick={()=>onReady(publication)}>继续核对发布信息</Button>:null}
      <Button variant="outline" disabled={disabled||busy} onClick={()=>void read(selection)}>重新检查</Button>
    </div>
  </section>
}
