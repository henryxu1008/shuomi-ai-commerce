// A local input affordance only, never an intent/route decision. Match a single
// labelled positive integer at the end of an unambiguous description + points
// list. The user still has to choose it and confirm the generated proposal.
export function pointCountHint(text: string): string | undefined {
  const value = text.trim();
  if (/[?？]/u.test(value) || value.match(/\p{Decimal_Number}+/gu)?.length !== 1 || value.split("卖点").length !== 2) return;
  const [request, ...rest] = value.split(/[。！？\n]/u);
  // A separate no-publish / review instruction is not a change to the count.
  // Other follow-up clauses may qualify or cancel it; leave those to the user.
  const extra = rest.join("，").split(/[，,、；;]/u).map(s => s.trim()).filter(Boolean);
  const reviewOnly = /^(?:仅|只)(?:生成|输出|提供|提交)(?:待审核|待审|供审核)?(?:草稿|建议|文案)$/u;
  const noWrite = /^也?不要?(?:采用|发布|应用|修改其他字段)$/u;
  if (extra.some(part => !reviewOnly.test(part) && !noWrite.test(part))) return;
  const pair = /描述\s*(?:[和及与、，,]|以及)\s*([1-9][0-9]*)\s*[条个]\s*(?:英文)?卖点$/u.exec(request);
  if (!pair || !Number.isSafeInteger(Number(pair[1]))) return;
  const lead = request.slice(0, pair.index);
  if (/[不无非别勿未否除再增追加或约条另各每多减二两三四五六七八九十]|额外|补充|之外|原有|分别|如下/u.test(lead)) return;
  // An explicit generation verb or a bare field list, not a request to keep,
  // cancel, or remove the pair. "保留原标题，…补一份英文描述" is still clear.
  const action = lead.trim().replace(/(?:一份)?(?:简短的?)?(?:英文)?(?:商品|产品)?$/u, "");
  if (action && !/(?:写|生成|补|输出|整理|拟)$/u.test(action)) return;
  if (/取消|撤销|撤回|删掉|删除|拒绝|禁止|暂停|停止|暂缓|避免|终止/u.test(lead)) return;
  return pair[1];
}
