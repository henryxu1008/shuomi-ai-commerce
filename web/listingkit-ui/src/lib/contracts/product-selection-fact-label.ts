import {selectionFactValueSchema,type SelectionInspection} from "./product-selection";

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

export const uncertainSourceNote="源资料由 AI 推断或待审核，需核实";
type Fact=Pick<SelectionInspection["products"][number]["facts"][number],"path"|"value">;
export function savedFactValue(fact: Fact | undefined) {
  if (!fact) return "未知";
  if (fact.path.endsWith(".uncertainty")) return uncertainSourceNote;
  const v = fact.value;
  if (typeof v === "boolean") return v ? "是" : "否";
  if (typeof v !== "object") return String(v) || "未知";
  if (Array.isArray(v)) {
    return v.map(item => {
      if (typeof item === "string") return item;
      if (Array.isArray(item)) return item.join("：");
      return item.message;
    }).filter(Boolean).join("；") || "未知";
  }
  if ("amount" in v) return v.amount + " " + v.currency;
  if ("Name" in v) return v.Name + "：" + v.Value;
  if ("needs_review" in v) {
    return [v.needs_review ? "需要核实" : "无需复核", ...(v.reasons ?? [])].join("；");
  }
  const parts: string[] = [];
  const dimensions = v.dimensions, weight = v.weight;
  function measures(label: string, d: typeof dimensions, mass: typeof weight) {
    if (d) {
      for (const [title, value] of [["长", d.length], ["宽", d.width], ["高", d.height]] as const) {
        if (value !== undefined) parts.push(label + title + " " + value + (d.unit ? " " + d.unit : ""));
      }
    }
    if (mass?.value !== undefined) parts.push(label + "重量 " + mass.value + (mass.unit ? " " + mass.unit : ""));
  }
  measures("商品", dimensions, weight);
  if (v.package) {
    measures("包装", v.package.dimensions, v.package.weight);
    if (v.package.quantity !== undefined) parts.push("包装数量 " + v.package.quantity);
  }
  for (const [name, value] of Object.entries(v.technical ?? {})) parts.push(name + "：" + value);
  return parts.join("；") || "未知";
}

// The listing projection preserves original strings and JSON-encodes structured
// facts. Decode only known structured paths; user text (including JSON-like text)
// must remain verbatim. Both views use the same money, attribute and unit labels.
export function listingFactValue(fact:{path:string;value:string}){
  if(fact.path.endsWith(".uncertainty"))return uncertainSourceNote;
  if(!/^(?:category_path|selling_points|specifications|review|warnings|attributes\.\d+|variants\.\d+\.(?:attributes|price|stock))$/.test(fact.path))return fact.value;
  try{
    const parsed=selectionFactValueSchema.safeParse(JSON.parse(fact.value));
    if(parsed.success&&typeof parsed.data!=="string")return savedFactValue({path:fact.path,value:parsed.data});
  }catch{/* Malformed structure is not human-readable evidence. */}
  return "请回原资料核对";
}
