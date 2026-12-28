import type { SupplyPreparation } from "@/lib/contracts/supply-chain";

export function productName({product,count}: Pick<SupplyPreparation,"product"|"count">) {
  const name = [product?.title.trim(), product?.sku?.trim()].filter(Boolean).join(" · ");
  return name && count > 1 ? name + " 等 " + count + " 件" : name;
}
