import Image from "next/image";
import type {UploadPlanPreview} from "@/lib/contracts/upload-plan";

type ShopifyDraftConfirmation = NonNullable<UploadPlanPreview["items"][number]["facts"]["shopifyConfirmation"]>;

export function ShopifyDraftDetails({draft,stockPending=false}:{draft:ShopifyDraftConfirmation;stockPending?:boolean}){
 return <div className="space-y-3">
  <h3 className="break-words font-semibold">{draft.title}</h3>
  {draft.initialInventory?<section className="space-y-1 break-words rounded border p-3" aria-label="首次库存">
   <h4 className="font-medium">首次库存 · {[draft.initialInventory.location.name,draft.initialInventory.location.city,draft.initialInventory.location.country].filter(Boolean).join(" · ")}</h4>
   <p>将开启各规格的库存追踪，只设置这个地点的可用数量。</p>
   <ul>{draft.initialInventory.rows.map(row=><li key={row.sourceId}>{row.sku} {row.options?.map(o=>o.value).join(" · ")}　{row.quantity} 件</li>)}</ul>
  </section>:!stockPending&&<p>本次创建草稿不设置库存。</p>}
  {draft.description?<details>
    <summary className="cursor-pointer">商品描述</summary>
    <p className="mt-1 whitespace-pre-wrap break-words">{draft.description}</p>
  </details>:null}
  <div>
   <h4 className="font-medium">规格与售价（{draft.currency}）</h4>
   <ul className="mt-1 space-y-1">
    {draft.variants.map((variant,index)=>{
     const image=variant.imageIndex ? draft.images?.[variant.imageIndex-1] : undefined;
     return <li key={index} className="flex items-center gap-3 py-1">
     {image && <Image src={image.url} alt={(variant.sku||`规格 ${index+1}`)+" 配图"} width={44} height={44} unoptimized referrerPolicy="no-referrer" className="size-11 shrink-0 rounded-lg object-cover"/>}
     <span className="min-w-0 [overflow-wrap:anywhere]">
     {variant.values?.map((value,option)=>`${draft.options?.[option]?.name}：${value}`).join(" · ")||"默认规格"}
     {variant.sku?` · SKU ${variant.sku}`:""} · {variant.price}
     </span>
    </li>})}
   </ul>
  </div>
  <div>
   <h4 className="font-medium">将上传的图片</h4>
   {draft.images?.length?<ul className="mt-2 flex flex-wrap gap-2">
    {draft.images.map((asset,index)=><li key={asset.url}>
     <a href={asset.url} target="_blank" rel="noreferrer" aria-label={`查看图片 ${index+1}`}>
      <Image src={asset.url} alt={asset.alt||`商品图片 ${index+1}`} width={56} height={56} unoptimized referrerPolicy="no-referrer" className="size-14 rounded object-cover"/>
     </a>
    </li>)}
   </ul>:<p className="text-muted-foreground">本次没有图片。</p>}
  </div>
 </div>;
}
