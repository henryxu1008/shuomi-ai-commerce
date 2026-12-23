const missingNames: Record<string, string> = {
  title: "名称",
  brand: "品牌",
  category_path: "类目",
  description: "描述",
  selling_points: "卖点",
  specifications: "规格",
  review: "源资料审核提示",
  warnings: "源资料提醒",
  variants: "SKU",
  additional_attributes: "其他属性未展示",
  additional_variants: "其他 SKU 未展示",
  additional_facts_omitted: "更多完整字段因展示预算省略",
  sales: "销量",
  market_demand: "市场需求",
  shipping: "运费",
  commission: "佣金",
  tax: "税费",
  landed_cost: "完整到岸成本",
};
export function factLabel(path: string): string {
  if (Object.hasOwn(missingNames,path)) return missingNames[path];
  const sku = /^variants\.(\d+)\.(.+)$/.exec(path);
  const skuNames: Record<string, string> = {
    sku: "编号",
    attributes: "属性",
    price: "原币价格",
    stock: "已保存库存",
    uncertainty: "待核实",
  };
  if (sku) return `SKU ${Number(sku[1]) + 1} · ${skuNames[sku[2]] ?? sku[2]}`;
  const attr = /^attributes\.(\d+)(\.uncertainty)?$/.exec(path);
  return attr
    ? `属性 ${Number(attr[1]) + 1}${attr[2] ? " · 待核实" : ""}`
    : path;
}
