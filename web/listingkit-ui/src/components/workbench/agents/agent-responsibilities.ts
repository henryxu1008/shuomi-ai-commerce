import type { CatalogEntry } from "@/lib/contracts/agent-configuration";

export const agentCategories = ["全部", "商品", "选品", "运营", "广告", "客服", "数据"] as const;
export type AgentCategory = (typeof agentCategories)[number];
type AgentId = CatalogEntry["agent"]["agentId"];
const agentGroups: readonly {
  id: string;
  agentIds: readonly AgentId[];
  category: AgentCategory;
  name?: string;
  description?: string;
  summary: string;
}[] = [
  {
    id: "product-content", agentIds: ["product.content.agent", "product.title.agent"], category: "商品",
    name: "商品内容与本地化", description: "完善商品标题、描述、卖点与关键词，按目标语言处理内容。",
    summary: "标题优化 · 内容完善与本地化",
  },
  { id: "own-product-intake", agentIds: ["product.own.intake.agent"], category: "商品", summary: "商品资料与 SKU 候选 · 人工采纳" },
  { id: "listing-materials", agentIds: ["listing.materials.agent"], category: "商品", summary: "平台上架资料 · 可检查草稿" },
  { id: "product-image", agentIds: ["product.image.agent"], category: "商品", summary: "主图与详情图 · 人工选择批准" },
  { id: "pod-design", agentIds: ["pod.design.agent"], category: "商品", summary: "原创图案 · 保存后布局与效果图" },
  { id: "product-selection", agentIds: ["product.research.agent", "product.selection.agent"], category: "选品",
    name: "智能选品智能体", description: "分析研究项目资料，或比较已保存商品，查看有依据的建议和缺少的信息。",
    summary: "项目资料分析 · 独立商品对比 · 人工决定" },
  { id: "shop-diagnosis", agentIds: ["shop.operations-diagnosis.agent"], category: "运营", summary: "经营事实诊断 · 有引用建议" },
];

function operationsFor(ids: readonly AgentId[], entries: readonly CatalogEntry[]) {
  return ids.flatMap(id => entries.filter(entry => entry.agent.agentId === id));
}

export function canInspectFacts(entry: CatalogEntry) {
  const { agentId } = entry.agent;
  const capability = agentId === "product.research.agent" ? "product.research.inspect"
    : agentId === "product.selection.agent" ? "product.selection.inspect"
    : agentId === "shop.operations-diagnosis.agent" ? "shop.operations-diagnosis.inspect" : undefined;
  return !!capability && entry.capabilities.some(c => c.id === capability && c.readiness === "AVAILABLE");
}

export function hasDetailFlow(id: string) {
  return id === "product.selection.agent" || id === "shop.operations-diagnosis.agent" || id === "pod.design.agent";
}

export function needsGroupCatalog(entries: readonly CatalogEntry[]) {
  return agentGroups.some(group => {
    const count = operationsFor(group.agentIds, entries).length;
    return count > 0 && count < group.agentIds.length;
  });
}

export function contentOperationCopy(entry: CatalogEntry) {
  return {
    description: entry.description,
    summary: entry.agent.agentId === "product.content.agent" ? "内容完善与本地化" : "标题优化",
  };
}

export function groupAgentEntries(entries: readonly CatalogEntry[], catalog?: readonly CatalogEntry[]) {
  return agentGroups.flatMap(group => {
    const operations = operationsFor(group.agentIds, entries);
    if (!operations.length) return [];
    // Mine omits never-enabled operations. Only a complete market result can
    // distinguish those from a narrower catalog. Keep actions on this page.
    const visible = catalog && operations.every(op => catalog.some(entry => entry.agent.agentId === op.agent.agentId))
      ? operationsFor(group.agentIds, catalog) : [];
    const singleContent = group.id === "product-content" && visible.length === 1;
    const known = [...operations, ...visible.filter(entry => entry.agent.activation === "NOT_ENABLED" &&
      !operations.some(op => op.agent.agentId === entry.agent.agentId))];
    const status = groupActivation({
      agentIds:singleContent ? [operations[0].agent.agentId] : group.agentIds,
      entries:known,
    });
    return [{
      ...group, name:group.name ?? operations[0].name, entries:operations, status,
      description:group.description ?? operations[0].description,
      ...(singleContent ? contentOperationCopy(operations[0]) : {}),
    }];
  });
}

export function groupActivation(group: { agentIds: readonly AgentId[]; entries: readonly CatalogEntry[] }) {
  const enabled = group.entries.filter(entry => entry.agent.activation === "ENABLED").length;
  const complete = group.entries.length === group.agentIds.length;
  const disabled = complete && !enabled && group.entries.some(entry => entry.agent.activation === "DISABLED");
  const label = !complete ? "部分状态待核实" : enabled === group.agentIds.length ? "已启用"
    : enabled ? "部分已启用" : disabled ? "已停用" : "尚未启用";
  return {active:enabled > 0, disabled, label};
}

export const selectionOperationLinks = [
  {agentId:"product.research.agent",label:"项目资料分析",href:"/workbench/agents/mine/product.research.agent"},
  {agentId:"product.selection.agent",label:"独立商品对比",href:"/workbench/agents/mine/product.selection.agent"},
] as const;
