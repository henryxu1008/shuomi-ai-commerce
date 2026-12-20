import { researchRequest } from "@/lib/api/market-research";
import { readCollectionItem } from "@/lib/api/product-collection";
import type { ProjectScope } from "@/lib/api/project-center";
import { researchPage, selectionOf, supplierReviewPage, type ResearchCommand } from "@/lib/contracts/market-research";
import { assessmentView } from "@/lib/contracts/research-assessment";
import { AssessmentConditions } from "./research-assessments";

// An absent receipt says nothing about access to the original evidence.
// Read its owner again before revealing any user-entered amounts or reasons.
export async function readResearchTargets(
  scope: ProjectScope, projectId: string, body: ResearchCommand, after: string, signal: AbortSignal,
): Promise<string[] | undefined> {
  if (body.action === "link") {
    const titles: string[] = [];
    for (const selection of body.selections) {
      const { item, product } = await readCollectionItem(scope, selection.itemId, signal);
      if (item.archivedAt || JSON.stringify(selectionOf(item)) !== JSON.stringify(selection)) return;
      titles.push(`${item.title || product.title || item.source.productKey} · 资料版本 ${item.revision} · 原始记录版本 ${item.source.version}`);
    }
    return titles;
  }
  // Supplier reviews use their own key-only recovery panel.
  if (body.action === "record_supplier_review") return;
  const page = await researchRequest(scope, projectId, researchPage, signal, { after });
  const candidate = page.items.find(row => row.id === body.candidateId);
  if (!candidate || candidate.revision !== body.expectedRevision) return;
  if ("evidenceDigest" in body && candidate.evidenceDigest !== body.evidenceDigest) return;
  if (body.action === "save_assessment" && candidate.selectedLinkId !== body.linkId) return;
  const original = "linkId" in body && body.linkId !== candidate.selectedLinkId
    ? candidate.evidence.find(row => row.id === body.linkId)?.observation
    : candidate.observation;
  if (!original) return;
  const titles = [`${original.title} · 商品版本 ${candidate.revision} · 资料版本 ${original.item.revision} · 原始记录版本 ${original.item.source.version}`];
  if (body.action === "save_assessment" && body.assessment.supplierReview) {
    const ref = body.assessment.supplierReview;
    const reviews = await researchRequest(scope, projectId, supplierReviewPage, signal, {
      supplier: { candidate: candidate.id, before: ref.candidateRevision + 1 },
    });
    const match = reviews.items.find(row => row.reference?.requestKey === ref.requestKey &&
      row.reference.candidateRevision === ref.candidateRevision);
    if (!match?.detail || !match.current) return;
    titles.push(`引用货源核对 · ${match.detail.supplierTitle} · ${match.detail.skuLabel} · ${match.detail.quantity} 件 · 版本 ${ref.candidateRevision}`);
  }
  if (body.action === "decide" && body.assessmentRef) {
    const exact = await researchRequest(scope, projectId, assessmentView, signal, {
      assessment: { candidate: candidate.id, id: body.assessmentRef.assessmentId },
    });
    if (exact.applicability !== "CURRENT" || JSON.stringify(exact.detail?.ref) !== JSON.stringify(body.assessmentRef)) return;
  }
  return titles;
}

const actions = {
  save_assessment: "保存本次评估", review: "开始评估", reset: "重新了解这件商品",
  select: "使用这份资料", unlink: "从项目移除资料", link: "添加已有商品资料",
  decide: "记录选品决定", record_supplier_review: "保存货源核对",
};

export function ResearchCommandReview({ body, targets }: { body: ResearchCommand; targets: string[] }) {
  const cost = body.action === "save_assessment" ? body.assessment.cost : undefined;
  return <section aria-label="核对原操作" className="grid min-w-0 gap-2 wrap-anywhere">
    <h4>核对原操作 · {actions[body.action]}</h4>
    {targets.map((title, index) => <p key={index}>{title}</p>)}
    {cost && <>
      <p>假设售价 {cost.price ? cost.price + " USD/件" : "待补"} · 采购币种 {cost.purchaseCurrency} · 全额退款概率 {cost.refundRate ? cost.refundRate + "%" : "待补"}</p>
      <p>计划销售渠道 {cost.channel || "待补"} · 履约方式 {cost.fulfillment || "待补"} · 商品规格 {cost.specification || "待补"} · 采购数量 {cost.quantity ? cost.quantity + " 件" : "待补"}</p>
      <p>费用规则 · {cost.rule === "fixed_percent" ? "单件固定费用与按售价比例费用" : "含阶梯、最低收费或其他规则"}</p>
      {targets.length === 1 && <p>未引用货源核对</p>}
      <AssessmentConditions input={cost} />
    </>}
    {body.action === "decide" && <>
      <p>{body.state === "APPROVED_FOR_TEST" ? "批准测试" : "放弃该商品"} · 选择理由 {body.reason}</p>
      <p>{body.assessmentRef ? "引用经营评估 " + body.assessmentRef.assessmentId : "未引用经营评估"}</p>
    </>}
    <p>尚未查到原操作记录。重试会按以上内容再次提交，可能使操作生效。</p>
  </section>;
}
