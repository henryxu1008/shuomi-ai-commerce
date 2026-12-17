"use client";

import { useEffect, useId, useRef, useState } from "react";
import { ArrowRight, ChevronDown, History } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { previewWalmartCopy, readShopifyHistory, SupplyAPIError, type SupplyScope } from "@/lib/api/supply-chain";
import type { ShopifyHistory, WalmartTextPreview } from "@/lib/contracts/supply-chain";
import {OriginalShopifyText,WalmartDraftEditor} from "./walmart-draft-editor";

type Props = { scope: SupplyScope; itemId: string; canManage: boolean; saveDrafts?:boolean };
type Source = WalmartTextPreview["source"];

function failureMessage(error: unknown) {
  if (error instanceof SupplyAPIError) {
    if (error.status === 403 || error.code === "IDENTITY_CONTEXT_CHANGED") return "当前身份或权限已变更，请重新确认。";
    if (error.status === 409) return "商品或原稿已变更，请重新查看刊登记录。";
    if (error.status === 404) return "当前没有可读取的 Shopify 草稿。";
  }
  return "暂时无法读取刊登记录，请稍后重试。";
}



function CopyEditor({ preview, cancel }: { preview: WalmartTextPreview; cancel: () => void }) {
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => { heading.current?.focus() }, []);
  const { source, content } = preview;
  const localize = preview.state === "pending_localization";
  return <div className="space-y-5 p-5">
    <div className="flex flex-wrap items-center justify-between gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <h3 ref={heading} tabIndex={-1} className="font-semibold outline-none">Walmart 美国站</h3>
        <Badge variant="secondary">{localize ? "待本地化" : "待补全"}</Badge>
        <span className="text-sm text-muted-foreground">预览，未保存</span>
      </div>
      <Button variant="outline" size="sm" onClick={cancel}>取消预览</Button>
    </div>
    <div className="grid gap-5 md:grid-cols-[minmax(0,2fr)_minmax(0,3fr)]">
      <div className="min-w-0 space-y-3 rounded-lg bg-muted/50 p-4">
        <p className="text-sm text-muted-foreground">Shopify 草稿 · V{source.version} · {source.language}</p>
        <h4 className="break-words font-medium">{source.title}</h4>
        <OriginalShopifyText source={source}/>
        {!source.sellingPoints && <p className="text-sm text-muted-foreground">没有单独审核的卖点，不从描述中提取。</p>}
        {source.imageCount > 0 && <p className="text-sm text-muted-foreground">原稿有 {source.imageCount} 张图，需按新平台要求另选。</p>}
      </div>
      <div className="min-w-0 space-y-4">
        <p className="text-sm text-muted-foreground">{localize ? "原稿语言不同，请填写美国英语文案。" : "美国英语 · 沿用原稿文案，修改不影响原稿。"}</p>
        <label className="grid gap-2 text-sm font-medium">商品标题
          <Input defaultValue={content.productName} autoComplete="off" lang="en-US" />
        </label>
        <label className="grid gap-2 text-sm font-medium">商品描述
          <Textarea defaultValue={content.shortDescription} rows={5} autoComplete="off" lang="en-US" className="resize-y font-normal"/>
        </label>
        <p className="text-sm leading-6 text-muted-foreground">还需按目标店铺确认类目、必填属性、规格对应、价格、库存和合规要求，文案也需重新审核。</p>
      </div>
    </div>
  </div>;
}

export function OwnProductListingHistory({ scope, itemId, canManage, saveDrafts=false }: Props) {
  const regionId = useId();
  const [open, setOpen] = useState(false);
  const [page, setPage] = useState<ShopifyHistory>();
  const [cursor, setCursor] = useState<string>();
  const [preview, setPreview] = useState<WalmartTextPreview>();
  const [savedOpen,setSavedOpen]=useState(false);
  const reopen=useRef<HTMLButtonElement>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState("");
  const request = useRef<AbortController | null>(null);
  const buttons = useRef(new Map<string, HTMLButtonElement>());
  const returnTo = useRef<string | null>(null);
  useEffect(() => () => request.current?.abort(), []);
  useEffect(() => {
    if (!preview && !savedOpen && returnTo.current) {
      if(returnTo.current==="saved")reopen.current?.focus();
      else buttons.current.get(returnTo.current)?.focus();
      returnTo.current = null;
    }
  }, [preview,savedOpen]);

  async function read(source?: Source, after?: string) {
    if (request.current) return;
    const controller = new AbortController();
    request.current = controller;
    setError("");
    setLoading(source?.receiptId ?? "history");
    try {
      if (source) {
        const result = await previewWalmartCopy(scope, itemId, source.receiptId, controller.signal);
        if (controller.signal.aborted) return;
        if (JSON.stringify(result.source) !== JSON.stringify(source)) throw new SupplyAPIError("REVISION_CONFLICT",409);
        setPreview(result);
      } else {
        const result = await readShopifyHistory(scope, itemId, after, controller.signal);
        if (controller.signal.aborted) return;
        setPage(result);
        setCursor(after);
      }
    } catch (err) {
      if (!controller.signal.aborted) {
        setPage(undefined);
        setPreview(undefined);
        setError(failureMessage(err));
      }
    } finally {
      if (request.current === controller) {
        request.current = null;
        setLoading("");
      }
    }
  }

  function toggle() {
    if (open) {
      request.current?.abort();
      request.current = null;
      setPage(undefined);
      setLoading("");
      setError("");
    } else {
      void read();
    }
    setOpen(!open);
  }

  function closeEditor() {
    returnTo.current=preview?.source.receiptId??"saved";
    setPreview(undefined);
    setSavedOpen(false);
  }

  return <Card role="region" aria-label="刊登记录">
    {saveDrafts&&(preview||savedOpen)?<WalmartDraftEditor scope={scope} itemId={itemId} preview={preview} canManage={canManage} close={closeEditor}/>:
      preview ? <CopyEditor preview={preview} cancel={closeEditor}/> : <>
      <h2>
        <button type="button" className="flex w-full items-center gap-3 rounded-lg p-5 text-left font-semibold hover:bg-muted/40 focus-visible:ring-2 focus-visible:ring-ring"
          aria-expanded={open} aria-controls={regionId} onClick={toggle}>
          <History size={18} aria-hidden/>刊登记录
          <ChevronDown aria-hidden size={16} className={open ? "ml-auto rotate-180" : "ml-auto"}/>
        </button>
      </h2>
      <div hidden={!open} id={regionId} aria-busy={!!loading} className="border-t border-border">
        {error ? <div role="alert" className="flex flex-wrap items-center gap-3 p-5 text-sm">{error}
          <Button variant="outline" size="sm" onClick={()=>void read()}>重新读取</Button>
        </div> : loading === "history" ? <p role="status" className="p-5 text-sm">正在读取 Shopify 草稿…</p> :
          page && !page.drafts.length ? <p className="p-5 text-sm text-muted-foreground">还没有找到这件商品的 Shopify 草稿。</p> :
          <ul className="divide-y divide-border">
            {page?.drafts.map(d => <li key={d.receiptId} className="flex flex-wrap items-start justify-between gap-4 p-5">
              <div className="min-w-0 flex-1 basis-64 space-y-2 break-words">
                <div className="flex flex-wrap items-center gap-2 text-sm text-muted-foreground">
                  <Badge variant="outline">Shopify 草稿</Badge>
                  <span>V{d.version}</span>
                  {d.state === "available" && <span>{d.language}</span>}
                  <time dateTime={d.observedAt}>{new Date(d.observedAt).toLocaleString("zh-CN")}</time>
                </div>
                <h3 className="font-medium">{d.title}</h3>
                {d.state === "available" ? <details>
                  <summary className="cursor-pointer text-sm text-muted-foreground">查看已审文案</summary>
                  <div className="mt-2"><OriginalShopifyText source={d}/></div>
                </details> : <p className="text-sm text-muted-foreground">{d.state === "changed"
                  ? "商品资料已更新，需重新核对。" : "没有完整的已审文案，暂不能复用。"}</p>}
              </div>
              {canManage && d.state === "available" && <Button variant="outline" size="sm"
                ref={node=>{if(node)buttons.current.set(d.receiptId,node);else buttons.current.delete(d.receiptId)}}
                disabled={!!loading} onClick={()=>void read(d)}>
                {loading === d.receiptId ? "正在核对原稿…" : "用于 Walmart 美国站"}<ArrowRight size={15} aria-hidden/>
              </Button>}
            </li>)}
          </ul>}
        {saveDrafts && page && !error && !loading && <div className="border-t border-border p-4">
          <Button ref={reopen} variant="outline" size="sm" onClick={()=>setSavedOpen(true)}>打开 Walmart 草稿</Button>
        </div>}
        {page && (page.next || cursor) && <div className="flex justify-end gap-2 border-t border-border p-4">
          {cursor && <Button variant="ghost" size="sm" disabled={!!loading} onClick={()=>void read()}>返回首页</Button>}
          {page.next && <Button variant="outline" size="sm" disabled={!!loading} onClick={()=>void read(undefined,page.next)}>更早的记录</Button>}
        </div>}
      </div>
    </>}
  </Card>;
}
