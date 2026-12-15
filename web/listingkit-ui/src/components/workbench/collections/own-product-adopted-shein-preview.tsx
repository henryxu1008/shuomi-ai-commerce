"use client";

import {useCallback, useEffect, useRef, useState} from "react";
import {Button} from "@/components/ui/button";
import {Card} from "@/components/ui/card";
import {Input} from "@/components/ui/input";
import {accessAdoptedSheinDraft, CollectionAPIError, readAdoptedSheinPreview, type CollectionScope} from "@/lib/api/product-collection";
import {collectionVersion, type AdoptedSheinDraft, type AdoptedSheinPreview} from "@/lib/contracts/product-collection";
import {packagingFields} from "./own-product-packaging";

export function OwnProductAdoptedSheinPreview({scope, itemId, initialVersion}: {scope: CollectionScope; itemId: string; initialVersion?: string}) {
  const [version, setVersion] = useState(initialVersion ?? "");
  const [preview, setPreview] = useState<AdoptedSheinPreview>();
  const [saved, setSaved] = useState<AdoptedSheinDraft>();
  const [unknown, setUnknown] = useState(false);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(!!initialVersion);
  const request = useRef<AbortController | null>(null);
  const unresolved = useRef(new Set<string>());

  const fetchPreview = useCallback((selectedVersion: string, controller: AbortController) => {
    void readAdoptedSheinPreview(scope, itemId, selectedVersion, controller.signal).then(result => {
      if (controller.signal.aborted) return;
      setPreview(result);
      setUnknown(unresolved.current.has(result.version));
    }).catch(failure => {
      if (controller.signal.aborted) return;
      const code = failure instanceof CollectionAPIError ? failure.code : "";
      if (code === "NOT_FOUND") setError("找不到该商品的已采用版本，请核对版本号。");
      else if (code === "PERMISSION_DENIED" || code === "STALE_CONTEXT") setError("当前无法查看该商品，请确认企业和读取权限。");
      else setError("暂时无法读取该版本，请稍后重试。");
    }).finally(() => {
      if (!controller.signal.aborted) setLoading(false);
    });
  }, [scope, itemId]);

  useEffect(() => {
    if (initialVersion) {
      const controller = new AbortController();
      request.current = controller;
      fetchPreview(initialVersion, controller);
    }
    return () => request.current?.abort();
  }, [initialVersion, fetchPreview]);

  function openPreview() {
    request.current?.abort();
    setError("");
    setPreview(undefined);
    setSaved(undefined);
    setUnknown(false);
    const requested = collectionVersion.safeParse(version.trim());
    if (!requested.success) {
      setError("请输入要查看的商品版本号。");
      return;
    }
    const controller = new AbortController();
    request.current = controller;
    setLoading(true);
    fetchPreview(requested.data, controller);
  }

  async function openDraft(save: boolean) {
    if (!preview || loading || save && (!preview.saveDigest || unknown)) return;
    request.current?.abort();
    const controller = new AbortController();
    request.current = controller;
    setLoading(true);
    setError("");
    if (save) unresolved.current.add(preview.version);
    try {
      const result = await accessAdoptedSheinDraft(scope, itemId, preview.version, controller.signal, save ? preview.saveDigest : undefined);
      if (controller.signal.aborted) return;
      setSaved(result);
      unresolved.current.delete(preview.version);
      setUnknown(false);
    } catch (failure) {
      if (controller.signal.aborted) return;
      const code = failure instanceof CollectionAPIError ? failure.code : "";
      if (!save && code === "NOT_FOUND") {
        unresolved.current.delete(preview.version);
        setUnknown(false);
        setError("这个版本还没有已保存的本地草稿。");
      } else if (save && (code === "OUTCOME_UNKNOWN" || code === "DEPENDENCY_UNAVAILABLE" || code === "DEADLINE_EXCEEDED")) {
        setUnknown(true);
        setError("暂时无法确认是否保存成功，请先打开已保存草稿核对。");
      } else if (code === "REVISION_CONFLICT") {
        if (save) unresolved.current.delete(preview.version);
        setError("草稿内容已变化，请重新预览或打开已保存的草稿。");
      } else {
        if (save) unresolved.current.delete(preview.version);
        setError("暂时无法读取或保存此草稿，请确认当前企业和刊登权限。");
      }
    } finally {
      if (!controller.signal.aborted) setLoading(false);
    }
  }

  const display = saved?.preview ?? preview;
  return <Card className="min-w-0 space-y-4 p-4 sm:p-6">
    <h2 className="text-base font-semibold">SHEIN 草稿预览</h2>
    <form onSubmit={event => { event.preventDefault(); openPreview(); }} className="flex flex-wrap items-end gap-3">
      <label className="grid w-full gap-2 text-sm font-medium sm:w-48">
        已采用的商品版本号
        <Input value={version} onChange={event => {
          request.current?.abort();
          setVersion(event.target.value);
          setError("");
          setPreview(undefined);
          setSaved(undefined);
          setUnknown(false);
          setLoading(false);
        }} inputMode="numeric" maxLength={19} />
      </label>
      <Button type="submit" variant="outline" disabled={loading}>{loading ? "正在读取" : "查看预览"}</Button>
    </form>
    {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
    {preview && (preview.saveDigest || preview.canOpenDraft) && <div className="flex flex-wrap gap-2">
      {preview.saveDigest && !unknown && !saved && <Button type="button" onClick={() => void openDraft(true)} disabled={loading}>保存本地草稿</Button>}
      {(preview.canOpenDraft || unknown) && <Button type="button" variant="outline" onClick={() => void openDraft(false)} disabled={loading}>打开已保存草稿</Button>}
    </div>}
    {display && <section aria-label={saved ? "已保存 SHEIN 本地草稿" : "已采用版本预览"} className="space-y-4 border-t pt-4" aria-live="polite">
      <h3 className="font-medium">第 {display.version} 版 · 美国站</h3>
      {saved && <p className="text-sm text-muted-foreground">已保存本地草稿 · {saved.draftId}</p>}
      <div className="space-y-1">
        <h4 className="text-sm font-medium">英文标题</h4>
        <p className="break-words text-sm">{display.title || "未填写"}</p>
      </div>
      <div className="space-y-1">
        <h4 className="text-sm font-medium">商品卖点</h4>
        {display.sellingPoints.length ? <ul className="list-disc space-y-1 break-words pl-5 text-sm">
          {display.sellingPoints.map((point, index) => <li key={index}>{point}</li>)}
        </ul> : <p className="text-sm text-muted-foreground">未填写</p>}
      </div>
      <div className="space-y-2">
        <h4 className="text-sm font-medium">包装规格</h4>
        {display.skus.length ? display.skus.map((sku, index) => <div key={index} className="space-y-2 rounded-md border p-3">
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
