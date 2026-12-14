"use client";

import { useMemo, useState } from "react";
import Link from "next/link";
import { useQuery } from "@tanstack/react-query";
import { useWorkbenchContext } from "@/components/providers/workbench-context-provider";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Card } from "@/components/ui/card";
import { listOwnProducts, readCollectionItem, type CollectionScope } from "@/lib/api/product-collection";
import { sheinDraftPreparationHref } from "@/lib/workbench/listing-navigation";
import { ConsolePage, ConsoleState } from "../console/console-page";
import { OwnProductAdoptedSheinPreview } from "../collections/own-product-adopted-shein-preview";

export function SheinDraftPreparationPage({ itemId, version }: { itemId?: string; version?: string }) {
  const context = useWorkbenchContext();
  const userId = context.user?.id;
  const organizationId = context.effectiveOrganization?.id;
  const scope = useMemo(() => userId && organizationId ? { userId, organizationId } : undefined, [userId, organizationId]);

  if (context.isLoading || context.isSwitching) return <ConsoleState kind="loading" title="正在确认当前企业" />;
  if (!scope || context.selectionRequired || context.error || context.blockingError) {
    return <ConsoleState kind="error" title="请先确认登录身份与当前企业" />;
  }
  if (!context.permissions.includes("workbench.collection.read")) {
    return <ConsoleState kind="unavailable" title="当前没有读取自有商品的权限" />;
  }

  const scopeKey = JSON.stringify([scope.userId, scope.organizationId]);
  return (
    <ConsolePage
      title="SHEIN 草稿准备"
      description="查看已采用版本的 SHEIN 美国站草稿资料。"
      breadcrumbs={[{ label: "店铺中心", href: "/workbench/store-center" }, { label: "SHEIN 草稿准备" }]}
      actions={itemId && <Button asChild variant="outline"><Link href={sheinDraftPreparationHref}>选择其他商品</Link></Button>}
    >
      {itemId
        ? <SelectedProduct key={JSON.stringify([scopeKey, itemId, version])} scope={scope} itemId={itemId} version={version} />
        : <OwnProductPicker key={scopeKey} scope={scope} />}
    </ConsolePage>
  );
}

function OwnProductPicker({ scope }: { scope: CollectionScope }) {
  const [keyword, setKeyword] = useState("");
  const [search, setSearch] = useState<{ keyword: string; after?: string }>({ keyword: "" });
  const products = useQuery({
    queryKey: ["shein-draft-own-products", scope, search],
    queryFn: ({ signal }) => listOwnProducts(scope, { ...search, limit: 20 }, signal),
    gcTime: 0,
    retry: false,
  });
  const items = products.data?.items ?? [];
  const next = products.data?.nextCursor;
  const searchTooLong = new TextEncoder().encode(keyword.trim()).length > 80;

  return (
    <Card className="space-y-4 p-4 sm:p-6">
      <form className="flex flex-wrap items-end gap-3" onSubmit={event => {
        event.preventDefault();
        if (searchTooLong) return;
        const value = keyword.trim();
        if (value === search.keyword && !search.after) void products.refetch();
        else setSearch({ keyword: value });
      }}>
        <label className="grid w-full gap-2 text-sm font-medium sm:w-72">
          搜索自有商品
          <Input value={keyword} onChange={event => setKeyword(event.target.value)} maxLength={80} aria-invalid={searchTooLong} aria-describedby={searchTooLong ? "shein-product-search-error" : undefined} />
        </label>
        <Button type="submit" variant="outline" disabled={searchTooLong}>搜索</Button>
      </form>
      {searchTooLong && <p id="shein-product-search-error" role="alert" className="text-sm text-destructive">搜索词过长，请缩短后再搜索。</p>}
      {products.isError ? (
        <ConsoleState kind="error" title="暂时无法读取自有商品">
          <Button variant="outline" onClick={() => void products.refetch()}>重试</Button>
        </ConsoleState>
      ) : products.isPending ? (
        <ConsoleState kind="loading" title="正在读取自有商品" />
      ) : items.length ? (
        <ul className="divide-y" aria-label="选择自有商品">
          {items.map(item => <li key={item.id} className="py-2">
            <Link className="block break-words rounded-sm p-2 text-sm underline-offset-4 hover:underline focus-visible:outline focus-visible:outline-2"
              href={{ pathname: sheinDraftPreparationHref, query: { item: item.id } }} prefetch={false}>
              {item.title || "未命名商品"}
            </Link>
          </li>)}
        </ul>
      ) : <p className="text-sm text-muted-foreground">{search.keyword ? "未找到匹配的自有商品。" : "当前没有可选择的自有商品。"}</p>}
      {!products.isError && (search.after || next) && (
        <div className="flex flex-wrap gap-3">
          {search.after && <Button variant="outline" onClick={() => setSearch({ keyword: search.keyword })}>返回第一页</Button>}
          {next && <Button variant="outline" onClick={() => setSearch({ keyword: search.keyword, after: next })}>下一页</Button>}
        </div>
      )}
    </Card>
  );
}

function SelectedProduct({ scope, itemId, version }: { scope: CollectionScope; itemId: string; version?: string }) {
  const product = useQuery({
    queryKey: ["shein-draft-own-product", scope, itemId],
    queryFn: ({ signal }) => readCollectionItem(scope, itemId, signal),
    gcTime: 0,
    retry: false,
  });

  if (product.isError) return (
    <ConsoleState kind="error" title="暂时无法读取所选商品">
      <Button variant="outline" onClick={() => void product.refetch()}>重试</Button>
    </ConsoleState>
  );
  if (product.isPending) return <ConsoleState kind="loading" title="正在核对所选商品" />;
  if (product.data.item.source.kind !== "own" || product.data.item.archivedAt) {
    return <ConsoleState kind="unavailable" title="请选择仍可使用的自有商品" />;
  }
  if (!product.data.adoptedSheinPreviewAvailable) {
    return <ConsoleState kind="unavailable" title="当前环境暂未开放已采用版本的 SHEIN 草稿预览" />;
  }

  return (
    <div className="space-y-4">
      <p className="break-words text-sm">所选商品 <strong>{product.data.product.title || "未命名商品"}</strong></p>
      <OwnProductAdoptedSheinPreview scope={scope} itemId={itemId} initialVersion={version} />
    </div>
  );
}
