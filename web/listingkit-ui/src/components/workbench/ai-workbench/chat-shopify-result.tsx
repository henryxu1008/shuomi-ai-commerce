import Image from "next/image";
import {CircleCheck, Clock3, TriangleAlert} from "lucide-react";
import type {z} from "zod";
import {Button} from "@/components/ui/button";
import type {shopifyChannelResult} from "@/lib/contracts/shopify-channel";
import type {ShopifySupplyTarget,SupplyPublication} from "@/lib/contracts/supply-chain";

type Channel = z.infer<typeof shopifyChannelResult>;
type Props = {
  resultId?:string;
  draft?: SupplyPublication;
  target?: ShopifySupplyTarget;
  channel?: Channel;
  awaitingPublish: boolean;
  loading?: boolean;
  refresh: () => void;
  busy: boolean;
};

const phaseLabels = {
  claimed: "正在处理",
  outcome_unknown: "的结果待确认",
  succeeded: "已成功",
  failed_definitive: "失败",
  cancelled: "已取消",
  not_sent: "未发送",
} satisfies Record<NonNullable<Channel["publication"]>, string>;

function originalReceipt(channel?: Channel) {
  if (!channel) return;
  if (channel.publication) {
    if (channel.published && channel.publication==="succeeded") return;
    return `原渠道发布请求${phaseLabels[channel.publication]}。`;
  }
  if (channel.activation && (channel.published || !channel.observed || channel.active !== (channel.activation==="succeeded")))
    return `原商品启用请求${phaseLabels[channel.activation]}。`;
}

function headline({channel,awaitingPublish,loading,draft}:Props) {
  if (loading) return "正在查询发布状态…";
  if (channel?.published) return "已发布到在线商店";
  if (channel && !channel.observed && (channel.publication || channel.activation==="not_sent" || channel.activation==="failed_definitive" || channel.activation==="cancelled")) return "店铺当前状态待核实";
  if (channel?.publication && channel.observed && (channel.publication==="succeeded" || !channel.active))
    return "当前未发布到在线商店";
  if (channel) {
    if (channel.observed && channel.active && !channel.publication && channel.canContinue && channel.continuation)
      return "商品已启用，待发布到在线商店";
    const phase = channel.active ? channel.publication : channel.activation;
    if (phase==="not_sent") return channel.active ? "商品已启用，尚未发布到在线商店" : "发布请求尚未发送";
    if (phase==="failed_definitive") return "发布失败";
    if (phase==="cancelled") return "发布已取消";
    if (phase==="claimed") return "正在处理发布请求";
  }
  if (awaitingPublish || channel) return "发布结果待确认";
  switch (draft?.shopifyStatus?.status) {
    case "ARCHIVED": return "商品已归档";
    case "UNLISTED": return "商品未列出";
    case "ACTIVE": return "商品已启用，在线商店状态待确认";
    default: return "已创建 Shopify 草稿";
  }
}

export function ChatShopifyResult(props:Props) {
  const {channel,draft,target,refresh,busy,loading,awaitingPublish}=props;
  const saved = target && target.id===draft?.recordId ? target.shopify : undefined;
  const productId = channel?.productId ?? draft?.shopify?.id;
  const gallery = draft?.shopifyMediaCheck;
  // Creation receipts describe the upload at creation time, not current processing.
  const media = draft?.shopifyStatus?.media ?? [];
  const failed = media.includes("FAILED");
  const incomplete = draft?.shopifyStatus?.mediaIncomplete || media.includes("UNKNOWN");
  const previousFailure = !draft?.shopifyStatus && draft?.shopify?.media?.includes("FAILED");
  const processing = gallery?.status==="processing" || (!gallery && media.some(state=>state==="PROCESSING"||state==="UPLOADED"));
  const complete = channel?.published && !loading;
  const receipt = !loading && originalReceipt(channel);
  const Icon = complete ? CircleCheck : channel?.activation==="failed_definitive" || channel?.publication==="failed_definitive" ? TriangleAlert : Clock3;
  return <section id={props.resultId} tabIndex={props.resultId?-1:undefined} aria-label="刊登结果" className="scroll-mt-24 min-w-0 space-y-3 rounded-xl border bg-card p-4 text-sm [overflow-wrap:anywhere]">
    <div className="flex items-center gap-2 font-semibold" role="status">
      <Icon className={complete?"size-5 shrink-0 text-emerald-600":"size-5 shrink-0 text-muted-foreground"} aria-hidden/>
      {headline(props)}
    </div>
    {receipt && <p>{receipt}</p>}
    {!loading && !channel && !awaitingPublish && draft?.shopifyStatus?.status==="DRAFT" &&
      <p role="status">已向 Shopify 核对，商品仍为草稿。</p>}
    {saved && <div className="space-y-2">
      <h3 className="font-medium">{saved.title}</h3>
      <p className="text-muted-foreground">刊登资料 · {saved.variants.length} 个规格 · {saved.images?.length??0} 张图片</p>
      <ul className="max-h-56 divide-y overflow-auto">
        {saved.variants.map((variant,index)=>{
          const image = variant.imageIndex ? saved.images?.[variant.imageIndex-1] : undefined;
          const name = [variant.sku,...(variant.values??[])].filter(Boolean).join(" · ") || `规格 ${index+1}`;
          return <li key={index} className="flex items-center gap-3 py-2">
            {image?.url.startsWith("https://") && <Image src={image.url} alt={name+" 配图"} unoptimized referrerPolicy="no-referrer" width={44} height={44} className="size-11 shrink-0 rounded-lg object-cover"/>}
            <span className="min-w-0 flex-1">{name}</span>{" "}
            <span className="tabular-nums">{saved.currency} {variant.price}</span>
          </li>;
        })}
      </ul>
    </div>}
    {saved?.initialInventory&&!draft?.shopifyInventory&&!loading&&(!complete||busy)&&<p role="status">
      {busy?"正在核对商品状态…":"首次库存待核实，请查看最新状态。"}
    </p>}
    {draft?.shopifyInventory && <section aria-live="polite" className="space-y-2 break-words rounded border p-3">
      <h4 className="font-medium">{draft.shopifyInventory.location.name} · {draft.shopifyInventory.verified?"各规格库存核对一致":"首次库存未通过核对"}</h4>
      <p>核对时间 {new Date(draft.shopifyInventory.checkedAt).toLocaleString()}</p>
      <ul className="divide-y">{draft.shopifyInventory.rows.map(row=><li className="py-2" key={row.sku}>
        <strong>{row.sku} {row.options?.map(o=>o.value).join(" · ")}</strong>
        <p>预期 {row.expected} 件 · 店铺 {row.available===undefined?"未核实":row.available+" 件"} · {row.tracked===undefined?"追踪待核实":row.tracked?"已追踪":"未追踪"}</p>
        {draft.shopifyInventory?.anchored && !row.matches && <p>{row.available===row.expected&&row.tracked?"请检查缺货续卖设置。":"请核实此规格的库存。"}</p>}
      </li>)}</ul>
      {!draft.shopifyInventory.anchored&&<p>无法确认是否为创建时的原规格。当前数量仅供参考，不能据此发布。</p>}
      {!complete&&draft.shopifyInventory.anchored&&!draft.shopifyInventory.verified&&<p>库存尚未核对一致，请核实原商品后重新查询。</p>}
    </section>}
    {!loading && !channel && awaitingPublish && <p>请先查询最新状态，避免重复发布。</p>}
    {failed ? <p role="alert">部分图片处理失败，请到 Shopify 后台检查图片。</p> :
      previousFailure ? <p>创建草稿时有图片处理失败，请核对最新图片状态。</p> :
      processing ? <p>图片正在处理，请稍后查看。</p> :
      incomplete ? <p>部分图片状态待确认，请在 Shopify 后台核对。</p> :
      gallery?.status==="unverified" ? <p>请核对图片顺序和规格配图。</p> :
      gallery?.status==="verified" ? <p>已核对 {gallery.imageCount} 张图片的顺序{gallery.variants ? `和 ${gallery.variants} 个规格的配图` : ""}。</p> : null}
    <div className="flex flex-wrap items-center gap-2">
      {draft?.shopifyAdminUrl && <Button asChild variant={complete?"default":"outline"} size="sm">
        <a href={draft.shopifyAdminUrl} target="_blank" rel="noopener noreferrer">查看 Shopify 后台</a>
      </Button>}
      <Button variant="outline" size="sm" disabled={busy||loading} onClick={refresh}>{busy?"请稍候…":"查看最新状态"}</Button>
    </div>
    {complete && <p className="text-muted-foreground">请在 Shopify 后台预览商品，切换到目标市场，逐一检查各规格能否加入购物车。有库存却显示售罄时，请检查库存地点到该市场的配送设置。</p>}
    {productId && <details className="scroll-my-3 text-xs text-muted-foreground"
      onToggle={event=>{
        const record=event.currentTarget;
        if(record.open)requestAnimationFrame(()=>{if(record.isConnected&&record.open)record.scrollIntoView?.({block:"nearest"});});
      }}>
      <summary className="cursor-pointer">刊登记录</summary>
      <p className="mt-2">Shopify 商品编号 {productId.split("/").at(-1)}</p>
      {draft?.observedAt && <p>草稿记录时间 {new Date(draft.observedAt).toLocaleString("zh-CN")}</p>}
    </details>}
  </section>;
}
