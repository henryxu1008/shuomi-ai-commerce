"use client";

import {useEffect, useRef, useState, type FormEvent} from "react";
import {Button} from "@/components/ui/button";
import {Card} from "@/components/ui/card";
import {Input} from "@/components/ui/input";
import {CollectionAPIError, readAdoptedSheinPreview, type CollectionScope} from "@/lib/api/product-collection";
import {collectionVersion, type AdoptedSheinPreview} from "@/lib/contracts/product-collection";
import {packagingFields} from "./own-product-packaging";

export function OwnProductAdoptedSheinPreview({scope, itemId}: {scope: CollectionScope; itemId: string}) {
  const [version, setVersion] = useState("");
  const [preview, setPreview] = useState<AdoptedSheinPreview>();
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const request = useRef<AbortController | null>(null);

  useEffect(() => () => request.current?.abort(), []);

  async function openPreview(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    request.current?.abort();
    setError("");
    setPreview(undefined);
    const requested = collectionVersion.safeParse(version.trim());
    if (!requested.success) {
      setError("请输入要查看的商品版本号。");
      return;
    }
    const controller = new AbortController();
    request.current = controller;
    setLoading(true);
    try {
      const result = await readAdoptedSheinPreview(scope, itemId, requested.data, controller.signal);
      if (!controller.signal.aborted) setPreview(result);
    } catch (failure) {
      if (controller.signal.aborted) return;
      const code = failure instanceof CollectionAPIError ? failure.code : "";
      if (code === "NOT_FOUND") setError("找不到该商品的已采用版本，请核对版本号。");
      else if (code === "PERMISSION_DENIED" || code === "STALE_CONTEXT") setError("当前无法查看该商品，请确认企业和读取权限。");
      else setError("暂时无法读取该版本，请稍后重试。");
    } finally {
      if (!controller.signal.aborted) setLoading(false);
    }
  }

  return <Card className="min-w-0 space-y-4 p-4 sm:p-6">
    <h2 className="text-base font-semibold">SHEIN 草稿预览</h2>
    <form onSubmit={openPreview} className="flex flex-wrap items-end gap-3">
      <label className="grid w-full gap-2 text-sm font-medium sm:w-48">
        已采用的商品版本号
        <Input value={version} onChange={event => {
          request.current?.abort();
          setVersion(event.target.value);
          setError("");
          setPreview(undefined);
          setLoading(false);
        }} inputMode="numeric" maxLength={19} />
      </label>
      <Button type="submit" variant="outline" disabled={loading}>{loading ? "正在读取" : "查看预览"}</Button>
    </form>
    {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
    {preview && <section aria-label="已采用版本预览" className="space-y-4 border-t pt-4" aria-live="polite">
      <h3 className="font-medium">第 {preview.version} 版 · 美国站</h3>
      <div className="space-y-1">
        <h4 className="text-sm font-medium">英文标题</h4>
        <p className="break-words text-sm">{preview.title || "未填写"}</p>
      </div>
      <div className="space-y-1">
        <h4 className="text-sm font-medium">商品卖点</h4>
        {preview.sellingPoints.length ? <ul className="list-disc space-y-1 break-words pl-5 text-sm">
          {preview.sellingPoints.map((point, index) => <li key={index}>{point}</li>)}
        </ul> : <p className="text-sm text-muted-foreground">未填写</p>}
      </div>
      <div className="space-y-2">
        <h4 className="text-sm font-medium">包装规格</h4>
        {preview.skus.length ? preview.skus.map((sku, index) => <div key={index} className="space-y-2 rounded-md border p-3">
          <p className="break-words text-sm font-medium">{sku.label || `规格 ${index + 1}`}</p>
          <dl className="grid gap-x-4 gap-y-2 text-sm sm:grid-cols-2">
            {packagingFields.map(({key, label, unit}) => <div key={key} className="flex flex-wrap justify-between gap-x-2">
              <dt>{label}</dt>
              <dd className="text-muted-foreground">{sku.packaging?.[key] == null ? "未填写" : `${sku.packaging[key]} ${unit}`}</dd>
            </div>)}
            <div className="flex flex-wrap justify-between gap-x-2">
              <dt>包装件数</dt>
              <dd className="text-muted-foreground">未填写</dd>
            </div>
          </dl>
        </div>) : <p className="text-sm text-muted-foreground">该版本未保存商品规格。</p>}
      </div>
    </section>}
  </Card>;
}
