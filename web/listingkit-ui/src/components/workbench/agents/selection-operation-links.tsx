import Link from "next/link";
import type { CatalogEntry } from "@/lib/contracts/agent-configuration";
import { selectionOperationLinks } from "./agent-responsibilities";

export function ConfigurationOperationLinks({className, entry, catalog}: {
  className: string;
  entry: CatalogEntry;
  catalog: readonly CatalogEntry[];
}) {
  const id = entry.agent.agentId;
  const ids = catalog.map(item => item.agent.agentId);
  if (!ids.includes(id)) return null;
  if (id === "product.research.agent" || id === "product.selection.agent") {
    return <SelectionOperationLinks className={className} agentIds={ids}/>;
  }
  if (id !== "product.title.agent" && id !== "product.content.agent") return null;
  if (!ids.includes("product.title.agent") || !ids.includes("product.content.agent")) return null;
  return <nav aria-label="商品内容操作配置" className={className}>
    <Link href="/workbench/agents/mine/product.title.agent" prefetch={false}>标题优化配置与历史</Link>
    <Link href="/workbench/agents/mine/product.content.agent" prefetch={false}>内容本地化配置与历史</Link>
  </nav>;
}

export function SelectionOperationLinks({className, agentIds, configuration = true}: {
  className?: string;
  agentIds: readonly string[];
  configuration?: boolean;
}) {
  return <nav aria-label={configuration ? "智能选品操作配置" : "智能选品业务操作"} className={className}>
    {selectionOperationLinks.filter(operation => agentIds.includes(operation.agentId)).map(operation =>
      <Link key={operation.agentId} href={operation.href} prefetch={false}>{operation.label}{configuration ? "配置与历史" : ""}</Link>)}
  </nav>;
}
