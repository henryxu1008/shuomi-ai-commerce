"use client";

import {copySourceLabels,copyTargetsLabel} from "@/lib/contracts/content-selection";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import type { ProductTitleProposal, ProductContentProposal, ContentValue } from "@/lib/api/product-title-review";
import { needsDescriptionRewrite, ContentComparison, ContentEditor, ContentChanges, type CopyDraft } from "./content-review-presentation";
import { TitleApplyConfirmation, TitleComparison, TitleEditor } from "./title-review-presentation";
import styles from "./title-review.module.css";
import { KnowledgeCitations, type ReadCitations } from "./knowledge-citations";
import {executionModeLabels} from "../agents/execution-mode-settings";
import {SkillMethodSummary} from "../skills/skill-method-summary";

const titleReviewStateLabel = { pending: "待审核", accepted: "已接受，待应用", rejected: "已拒绝", applied: "已应用" };

export function TitleReviewDetail({ proposal: p, readCitations }: { proposal: ProductTitleProposal; readCitations?: ReadCitations }) {
  const restore=p.policy==="product-content-review-v1"?p.restored_from:undefined;
  const mixed=restore?.history||restore?.generated;
  const heading=mixed?"组合文案":restore?"恢复上版文案":
    p.policy==="product-content-review-v1"?"完善与本地化标准商品内容":"调整标准商品标题";
  return <div className={styles.detailContent}>
    <h3>{heading}</h3>
    <p className={p.state === "pending" ? styles.pending : styles.accepted}>{titleReviewStateLabel[p.state]}</p>
    <details><summary>商品与版本</summary><dl><dt>目标商品标识</dt><dd>{p.input.product_key}</dd><dt>商品版本</dt><dd>{p.input.base_version}</dd></dl></details>
    {p.policy === "product-content-review-v1" ? <>
      <ContentComparison proposal={p} />
      {restore?<section aria-label="本次文案来源">
        {mixed&&<ul>{copySourceLabels(restore).map(label=><li key={label}>{label}</li>)}</ul>}
        <p>{mixed?"未选内容保持原样。":"本次恢复"+copyTargetsLabel(restore.targets)+"。其他内容保持原样。"}
          {restore.targets.description&&"描述仅恢复纯文本。"}</p>
      </section>:<p>本次权限：{p.execution_mode ? executionModeLabels[p.execution_mode.mode] : "无法读取本次权限，新采用不可用"}</p>}</> : <TitleComparison before={p.before} after={p.after} originalTitle={p.original_title} />}
    {p.policy==="product-content-review-v1"&&<SkillMethodSummary method={p.execution?.skillVersionRef}/>}
    <KnowledgeCitations read={readCitations} knowledge={p.knowledge} humanEdited={p.policy === "product-content-review-v1" ? (p.content.decisions??[]).some(d=>d.action==="edit") : p.after!==p.original_title || p.decisions.some(decision=>decision.action==="edit")}/>
    <section><h3>依据与来源</h3>{p.evidence.length ? <ul>{p.evidence.map((item, index) => <li key={`${item.id}-${index}`}>{item.reference_type === "user_input" ? "用户提供的资料" : item.reference_type === "captured" ? "采集的资料" : "其他已记录来源"}</li>)}</ul> : <p>未提供来源资料。</p>}</section>
    <section><h3>质量与未解决问题</h3><p>以下为提案质量指标，不代表批准或模型置信度。</p>
      <dl><dt>整体质量</dt><dd>{p.quality.overall}</dd><dt>证据覆盖</dt><dd>{p.quality.evidence_coverage}</dd><dt>必填项覆盖</dt><dd>{p.quality.required_field_coverage}</dd></dl>
      {p.unresolved.length ? <ul>{p.unresolved.map((item, index) => <li key={index}>{item}</li>)}</ul> : <p>未列出未解决问题。</p>}
    </section>
    {p.policy_adoption?<section aria-label="采用方式"><h3>采用方式</h3><p>{executionModeLabels[p.policy_adoption.mode]}</p><p>按已有设置采用，未经逐项人工审阅。</p></section>:null}
    <section><h3>审核记录</h3>{p.policy === "product-content-review-v1" ? p.content.decisions?.length ? <ol>{p.content.decisions.map(item=><li key={item.revision}><p>{{accept:"接受",edit:"编辑",reject:"拒绝"}[item.action]}</p><time dateTime={item.at}>{item.at}</time>{item.action==="edit" && <details><summary>查看本次编辑差异</summary><ContentChanges before={item.before} after={item.after}/></details>}</li>)}</ol> : <p>暂无人工审核记录。</p> : p.decisions.length ? <ol>{p.decisions.map((item) => <li key={item.revision}>
      <p>{{ accept: "接受", edit: "编辑", reject: "拒绝" }[item.action]}</p>
      <time dateTime={item.at}>{item.at}</time><details><summary>查看本次标题变化</summary><p>修改前：{item.before}</p><p>修改后：{item.after}</p></details>
    </li>)}</ol> : <p>暂无人工审核记录。</p>}</section>
    {p.apply_receipt ? <section aria-label="应用回执"><h3>已生成新版本</h3><dl>
      <dt>新商品版本</dt><dd>{p.apply_receipt.product_version}</dd><dt>应用修订</dt><dd>{p.apply_receipt.revision}</dd>
      <dt>应用时间</dt><dd><time dateTime={p.apply_receipt.at}>{p.apply_receipt.at}</time></dd>
    </dl><p>平台资料尚未同步；本次未操作平台。既有平台资料保留原商品版本。</p></section> : null}
  </div>;
}

type ReviewControlProps = {
  proposal: ProductTitleProposal; roles: readonly string[]; permissions:readonly string[]; userId: string; pending: boolean;
  allowApply?:boolean;
  copyDraft?:CopyDraft;
  decide: (action: "accept" | "edit" | "reject", title?: string, content?: ContentValue[]) => void; apply: () => void;
};
export function TitleReviewControls(props: ReviewControlProps) {
  return props.proposal.policy === "product-content-review-v1" ? <ContentReviewControls key={props.copyDraft?.recovery} {...props} proposal={props.proposal} /> : <TitleOnlyReviewControls key={props.copyDraft?.recovery} {...props} />;
}
function TitleOnlyReviewControls({ proposal, permissions, userId, pending, decide, apply, copyDraft }: ReviewControlProps) {
  const [mode, setMode] = useState<"view" | "edit" | "confirm">(copyDraft?.values ? "edit" : "view");
  // Current effective-org role hints only; every write is authorized again by Go.
  const admin = permissions.includes("listingkit.admin.write");
  const editor = admin || (permissions.includes("local_agent.write") && proposal.owner === userId);
  if (proposal.state === "applied" || proposal.state === "rejected") return null;
  if(proposal.execution&&!proposal.execution_mode)return <p role="status">无法读取本次冻结权限，采用不可用；请重新读取。</p>;
  if(proposal.execution_mode?.mode==="read_only")return <p role="status">本次为只读权限，已保存建议，不能编辑、接受或采用。</p>;
  return <section className={styles.controls} aria-label="人工审核操作"><h3>等待你确认</h3>
    <p>{admin ? "接受仅表示批准此修订，之后仍需单独应用。操作时将重新校验权限。" : "仅当前企业具备读写权限的管理员可最终接受、拒绝和应用。"}</p>
    {mode === "edit" && editor ? <TitleEditor title={copyDraft?.values?.title ?? proposal.after} pending={pending}
      onChange={title => copyDraft?.update({title})} onCancel={() => {copyDraft?.update(); setMode("view");}}
      onSave={(title) => decide("edit", title)} /> : <div className={styles.actions}>
      {admin && proposal.state === "pending" ? <Button disabled={pending} onClick={() => decide("accept")}>接受提案</Button> : null}
      {editor ? <Button variant="outline" disabled={pending} onClick={() => setMode("edit")}>编辑标题</Button> : null}
      {admin ? <Button variant="outline" disabled={pending} onClick={() => decide("reject")}>拒绝提案</Button> : null}
      {admin && proposal.state === "accepted" ? <Button disabled={pending} onClick={() => setMode("confirm")}>应用到标准商品</Button> : null}
    </div>}
    {mode === "confirm" && admin && proposal.state === "accepted" ? <TitleApplyConfirmation productKey={proposal.input.product_key} baseVersion={proposal.input.base_version} revision={proposal.revision} pending={pending} onCancel={() => setMode("view")} onConfirm={() => { setMode("view"); apply(); }} /> : null}
  </section>;
}
function ContentReviewControls({ proposal: p, permissions, userId, pending, decide, apply,allowApply=true,copyDraft }: ReviewControlProps & { proposal: ProductContentProposal }) {
  const [mode, setMode] = useState<"view"|"edit"|"confirm">(copyDraft?.values?"edit":"view");
  if (p.state === "applied" || p.state === "rejected") return null;
  if (!p.restored_from&&!p.execution_mode) return <p role="status">无法读取本次冻结权限，采用不可用；请重新读取。</p>;
  if (p.execution_mode?.mode === "read_only") return <p role="status">本次为只读权限，已保存建议，不能编辑、接受或采用。</p>;
  const admin = permissions.includes("listingkit.admin.write"), editor = admin || permissions.includes("local_agent.write") && p.owner === userId;
  if (!editor) return <p role="status">你可以查看文案和修改记录。请由有权限的成员处理审核。</p>;
  const needsRewrite = needsDescriptionRewrite(p);
  return <section className={styles.controls} aria-label="内容审核操作">
    {needsRewrite ? <p role="status">描述未改写，请先编辑描述，再确认整份文案。</p> :
      <><h3>{p.state==="accepted"?"已接受，等待应用":admin?"等待你确认":"等待管理员审核"}</h3>
        <p>{allowApply?"接受完整内容后，再确认采用到标准商品；操作时会重新检查当前权限与版本。":"接受后可将译文用于图片计划，本入口不应用商品。"}</p></>}
    {mode === "edit" ? <ContentEditor key={JSON.stringify([p.proposal_id,p.revision])} position={p.selling_point_position} targets={p.restored_from?.targets} copyDraft={copyDraft} values={p.content.after}
      history={allowApply&&p.execution?.binding.ContextKind==="own_product"&&!p.content.selection.seoKeywords?p.content:undefined} pending={pending} onCancel={()=>{copyDraft?.update();setMode("view")}} onSave={values=>decide("edit",undefined,values)} /> : <div className={styles.actions}>
      {!needsRewrite && admin && p.state === "pending" && <Button disabled={pending} onClick={()=>decide("accept")}>接受提案</Button>}
      {editor && <Button variant="outline" disabled={pending} onClick={()=>setMode("edit")}>编辑内容</Button>}
      {admin && <Button variant="outline" disabled={pending} onClick={()=>decide("reject")}>拒绝提案</Button>}
      {!needsRewrite && allowApply && admin && p.state === "accepted" && <Button disabled={pending} onClick={()=>setMode("confirm")}>应用到标准商品</Button>}
    </div>}
    {!needsRewrite && allowApply && mode === "confirm" && admin && p.state === "accepted" && <TitleApplyConfirmation productKey={p.input.product_key} baseVersion={p.input.base_version} revision={p.revision} contentSelection={p.content.selection} targets={p.restored_from?.targets} sources={p.restored_from} pending={pending} onCancel={()=>setMode("view")} onConfirm={()=>{setMode("view");apply()}} />}
  </section>;
}
