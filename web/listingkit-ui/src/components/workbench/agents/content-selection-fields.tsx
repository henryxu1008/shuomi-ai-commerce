"use client";
import { Input } from "@/components/ui/input";
import { contentFieldLabels, type ContentField, type ContentSelection } from "@/lib/contracts/content-selection";

const fields = Object.keys(contentFieldLabels) as ContentField[];

export function ContentSelectionFields({ value, onChange, disabled = false }: { value: ContentSelection; onChange: (value: ContentSelection) => void; disabled?: boolean }) {
  const selected = fields.filter((field) => value[field]);
  const single = selected.length === 1 ? selected[0] : undefined;
  return <fieldset disabled={disabled} className="space-y-3">
    <legend className="font-medium">内容与语言</legend>
    <label className="block">目标语言<Input value={value.targetLanguage} maxLength={128} placeholder="例如 en-US、zh-Hans、ja" required onChange={(event) => onChange({ ...value, targetLanguage: event.target.value })} /></label>
    <p className="text-sm text-muted-foreground">使用语言标签明确指定目标语言，建议生成前仍需确认。</p>
    <fieldset className="flex flex-wrap gap-4"><legend>待处理字段</legend>
      {fields.map((field) => (
        <label key={field} className="flex items-center gap-2">
          <input type="checkbox" checked={!!value[field]} onChange={(event) => {
            const next = { ...value };
            if (event.target.checked) next[field] = true;
            else delete next[field];
            onChange(next);
          }} />
          {contentFieldLabels[field]}
        </label>
      ))}
    </fieldset>
    {selected.length > 0 && (
      <p aria-live="polite" className="text-sm text-muted-foreground">
        {single
          ? `仅生成${contentFieldLabels[single]}${single === "sellingPoints" ? "（多条卖点仍算一类）" : ""}时，单项指定优先，否则使用商品内容智能体默认模型。`
          : `同时生成 ${selected.length} 类文案时，使用商品内容智能体默认模型，不使用单项指定。`}
        智能体未指定时跟随企业文本模型。
      </p>
    )}
  </fieldset>;
}
