import { z } from "zod";

export const contentFieldLabels = { title: "标题", description: "描述", sellingPoints: "卖点", seoKeywords: "SEO关键词" } as const;
export type ContentField = keyof typeof contentFieldLabels;
export const contentSelectionSchema = z.strictObject({
  targetLanguage: z.string().min(1).max(128).refine((value) => {
    try { return value.split("-")[0] !== "und" && Intl.getCanonicalLocales(value)[0] === value; }
    catch { return false; }
  }, { message: "请输入规范语言标签，例如 en-US、zh-Hans 或 ja" }),
  title: z.boolean().optional(),
  description: z.boolean().optional(),
  sellingPoints: z.boolean().optional(),
  seoKeywords: z.boolean().optional(),
}).refine((value) => Object.keys(contentFieldLabels).some((field) => value[field as ContentField]), { message: "至少选择一个文本字段" });
export type ContentSelection = z.infer<typeof contentSelectionSchema>;
export function sameContentSelection(a: ContentSelection, b: ContentSelection) {
  return a.targetLanguage === b.targetLanguage && Object.keys(contentFieldLabels).every((field) => !!a[field as ContentField] === !!b[field as ContentField]);
}
export const contentParametersSchema = z.strictObject({ schema: z.literal("content-config-v1"), selection: contentSelectionSchema });
export function contentSelectionLabel(selection: ContentSelection) {
  return `${selection.targetLanguage} · ${Object.entries(contentFieldLabels).filter(([field]) => selection[field as ContentField]).map(([, label]) => label).join("、")}`;
}

// An explicit subset of the current receipt. Omitted fields are kept.
// This must not expand ContentSelection's model execution permissions.
export const copyTargetsSchema = z.strictObject({
  title: z.literal(true).optional(),
  description: z.literal(true).optional(),
  positions: z.array(z.number().int().min(1).max(10)).min(1).max(10)
    .refine(items=>items.every((p,i)=>i===0||p>items[i-1])).optional(),
}).refine(t=>!!(t.title || t.description || t.positions?.length));
export type CopyTargets = z.infer<typeof copyTargetsSchema>;

export function copyTargetsLabel(t:CopyTargets) {
  return [t.title&&"标题",t.description&&"描述",t.positions&&("第 "+t.positions.join("、")+" 条卖点")].filter(Boolean).join("、");
}

export function sameCopyTargets(a:CopyTargets,b:CopyTargets) {
  return a.title===b.title && a.description===b.description &&
    a.positions?.length===b.positions?.length && (a.positions??[]).every((p,i)=>p===b.positions?.[i]);
}

export function allowsCopyTargets(hint:string,targets:CopyTargets) {
  if(hint==="previous" || hint==="clarify")return true;
  if(hint==="previous-title")return !!targets.title&&!targets.description&&!targets.positions;
  if(hint==="previous-description")return !!targets.description&&!targets.title&&!targets.positions;
  return !targets.title&&!targets.description&&!!targets.positions &&
    (hint==="previous-sellingPoints" || (targets.positions.length===1 && hint==="previous-point-"+targets.positions[0]));
}
