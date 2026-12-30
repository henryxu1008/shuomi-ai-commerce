import {useLayoutEffect, useRef, useState, useSyncExternalStore} from "react";
import {z} from "zod";
import {readProductReviewReceipt, decideProductTitleProposal, fetchProductTitleProposal, ProductTitleReviewError} from "@/lib/api/product-title-review-client";
import {productTitleDecisionSchema, productTitleIDSchema, type ProductContentProposal, type ProductTitleDecisionInput, type ProductTitleProposal} from "@/lib/api/product-title-review";
import type {ImageSetScope} from "@/lib/api/product-image-set";
import type {ImageSetRun} from "@/lib/contracts/product-image-set";
import {reviewDraftRevoked, reviewReadProblem} from "../task-center/review-draft";
import {needsDescriptionRewrite} from "../task-center/content-review-presentation";

type ReviewContext = {
  scope: ImageSetScope;
  storage: string;
  memberId?: string;
  source: ImageSetRun["plan"]["Source"];
  language: string;
  disabled: boolean;
  permissions: readonly string[];
};
const commandSchema = z.strictObject({memberId:z.string().trim().min(1),key: productTitleIDSchema, proposalId: productTitleIDSchema, body: productTitleDecisionSchema})
  .refine(({body}) => body.action !== "edit" || "content" in body);
type Decision = z.infer<typeof commandSchema>;
const event = "image-text-review";
function subscribe(refresh: () => void) {
  window.addEventListener("storage", refresh);
  window.addEventListener(event, refresh);
  return () => {
    window.removeEventListener("storage", refresh);
    window.removeEventListener(event, refresh);
  };
}
function readLocal(key: string) {
  try { return localStorage.getItem(key); } catch { return "unreadable"; }
}
function parse(raw: string | null) {
  if (raw === null) return;
  try { return commandSchema.parse(JSON.parse(raw)); } catch { return; }
}
function matchesSource(p: ProductTitleProposal, {source, scope, language}: ReviewContext): p is ProductContentProposal {
  return p.policy === "product-content-review-v1" && p.input.product_key === source.ProductID &&
    p.input.base_version === source.EffectiveVersion && p.content.selection.targetLanguage === language &&
    p.execution?.scope.OrganizationID === scope.organizationId &&
    (source.EffectiveVersion !== source.OriginalVersion || p.execution.binding.PublicationID === source.OriginalPublicationID) &&
    p.execution_mode?.mode === "default" && !p.policy_adoption;
}
function permitted(c: ReviewContext, p: ProductTitleProposal, {memberId,proposalId,body}: Decision) {
  if (c.memberId !== memberId || c.disabled || !c.permissions.includes("local_agent.write") || !matchesSource(p,c) || p.proposal_id !== proposalId || p.revision !== body.expected_revision ||
      p.state === "applied" || p.state === "rejected") return false;
  const admin = c.permissions.includes("listingkit.admin.write");
  if (body.action === "edit") return (admin || c.permissions.includes("local_agent.write") && p.owner === c.scope.userId) &&
    "content" in body && body.content.length === p.content.after.length &&
    body.content.every((v,i) => v.field === p.content.after[i].field);
  return admin && (body.action === "reject" || p.state === "pending" && !needsDescriptionRewrite(p));
}

export function useImageTextReview(context: ReviewContext) {
  const {storage, scope} = context;
  const key = storage + ":review";
  // A pending decision owns the displayed proposal, independently of the last ID read in another tab.
  const raw = useSyncExternalStore(subscribe, () => readLocal(key), () => null);
  const saved = parse(raw);
  const pending = saved?.memberId === context.memberId ? saved : undefined;
  const blocked = raw !== null && !pending;
  const [draft, setDraft] = useState("");
  const [view, setView] = useState<{raw: string | null; proposal: ProductTitleProposal}>();
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState("");
  const [deniedId,setDeniedId] = useState<string>();
  const current = useRef<ReviewContext | null>(context);
  useLayoutEffect(() => {
    current.current = context;
    return () => { current.current = null; };
  });
  // A pending record can appear and disappear entirely in another tab.
  // Drop the pre-existing view so clearing it cannot restore obsolete approval.
  if (view && view.raw !== raw) setView(undefined);
  const id = pending?.proposalId ?? draft;
  const proposal = view?.raw === raw && view.proposal.proposal_id === id ? view.proposal : undefined;

  function check(expected: string | null) {
    if (current.current?.storage !== storage || current.current.memberId !== context.memberId || readLocal(key) !== expected) throw Error("原审核记录已变化");
  }
  function archive(command: Decision, encoded: string) {
    check(encoded);
    const history = storage + ":review-history:" + command.key;
    localStorage.setItem(history, encoded);
    if (readLocal(history) !== encoded) throw Error("无法保留原决定");
    check(encoded);
    localStorage.removeItem(key);
    window.dispatchEvent(new Event(event));
    check(null);
  }
  function select(id: string) {
    setDraft(id);
    setView(undefined);
    setNotice("");
  }
  async function lookup(command: Decision, expected: string | null) {
    check(expected);
    if (command.memberId !== context.memberId) throw Error("原成员身份已变化");
    const receipt = await readProductReviewReceipt({...scope, proposalId: command.proposalId,
      idempotencyKey: command.key, input: command.body});
    check(expected);
    return receipt.found;
  }
  async function fetchReview(target: string, expected: string | null) {
    check(expected);
    const p = await fetchProductTitleProposal({...scope, proposalId: target});
    check(expected);
    if (p.proposal_id !== target || p.policy !== "product-content-review-v1" ||
        p.execution?.scope.OrganizationID !== scope.organizationId || expected && !matchesSource(p,context)) throw Error("无法核实原审核对象");
    return p;
  }
  async function read(committed?: (key:string) => void) {
    if (busy || blocked || !productTitleIDSchema.safeParse(id).success) return;
    setBusy(true); setNotice(""); setView(undefined); setDeniedId(undefined);
    try {
      const found = pending && await lookup(pending,raw);
      const p = await fetchReview(id,raw);
      if (found && BigInt(p.revision) <= BigInt(pending.body.expected_revision)) throw Error("审核修订尚未更新");
      if (pending && raw && BigInt(p.revision) > BigInt(pending.body.expected_revision)) {
        // The owner advances revision on each decision. A later revision closes
        // this exact retry, but does not prove who sent the earlier request.
        const cleared = await navigator.locks?.request(key,{ifAvailable:true},lock => {
          if (!lock) return false;
          archive(pending,raw);
          return true;
        });
        check(cleared ? null : raw);
        if (cleared && found) committed?.(pending.key);
        setNotice(cleared && found ? "已核实原审核操作，请确认当前译文和审核状态。" : cleared ? "审核修订已变化，原决定不能再提交。请重新核对当前译文与审核状态。"
          : "审核修订已变化，原决定不能再提交。请在支持安全提交的浏览器中等待其他页面处理完成后再核实。");
        setView({raw:cleared ? null : raw, proposal:p});
      } else {
        if (pending && p.revision !== pending.body.expected_revision) throw Error("无法核实原修订");
        setView({raw, proposal:p});
      }
      setDraft(id);
      localStorage.setItem(storage+":proposal",id);
    } catch (error) {
      if (reviewDraftRevoked(error)) setDeniedId(id);
      setNotice(reviewReadProblem(error) ? reviewReadProblem(error)+"请稍后重新读取，无需重新生成译文。" : "审核记录暂不可读，请保留原编号核实当前身份、企业与权限。");
    } finally { setBusy(false); }
  }
  async function submit(body?: ProductTitleDecisionInput, committed?: (key:string) => void, edit?: {sent:(key:string)=>boolean;rejected:()=>void}) {
    if (busy || !proposal || blocked || !navigator.locks) return;
    const command = pending ?? commandSchema.safeParse({memberId:context.memberId, key:crypto.randomUUID(), proposalId:id, body}).data;
    if (!command || !permitted(context,proposal,command)) return;
    setBusy(true); setNotice(""); setView(undefined);
    try {
      await navigator.locks.request(key,{ifAvailable:true},async lock => {
        if (!lock) throw Error("其他页面正在处理原审核");
        check(raw);
        if (pending && await lookup(pending,raw)) throw Error("原审核已有回执，请重新核实");
        const fresh = pending ? await fetchReview(id,raw) : proposal;
        if (!current.current || !permitted(current.current,fresh,command) ||
            JSON.stringify(fresh) !== JSON.stringify(proposal)) throw Error("审核内容或权限已变化");
        check(raw);
        const encoded = raw ?? JSON.stringify(command);
        if (raw === null) {
          localStorage.setItem(key,encoded);
          window.dispatchEvent(new Event(event));
        }
        check(encoded);
        if (!pending && edit && !edit.sent(command.key)) {
          check(encoded);
          localStorage.removeItem(key);
          window.dispatchEvent(new Event(event));
          check(null);
          setView({raw:null,proposal});
          setNotice("浏览器无法保存审核操作，本次未提交。请检查浏览器存储空间后重试。");
          return;
        }
        let receipt: ProductTitleProposal;
        try {
          receipt = await decideProductTitleProposal({...scope, proposalId:id, idempotencyKey:command.key, input:command.body});
        } catch (err) {
          if (!pending && err instanceof ProductTitleReviewError && err.outcome === "rejected") {
            archive(command,encoded);
            edit?.rejected();
          }
          throw err;
        }
        if (receipt.proposal_id !== id || !matchesSource(receipt,context) ||
            BigInt(receipt.revision) <= BigInt(command.body.expected_revision)) throw Error("尚未取得原回执");
        archive(command,encoded);
        committed?.(command.key);
        setDraft(id);
        const p = await fetchReview(id,null);
        setView({raw:null,proposal:p});
      });
    } catch (error) {
      if (reviewDraftRevoked(error)) setDeniedId(id);
      setNotice(reviewReadProblem(error)+(readLocal(key) !== null ? "审核结果待核实，请核实原操作，不要生成新译文。" : "请重新读取审核译文，核对原编号与当前权限。"));
    } finally { setBusy(false); }
  }
  const writable = !!context.memberId && typeof navigator !== "undefined" && !!navigator.locks && context.permissions.includes("local_agent.write");
  const retryable = writable && !!pending && !!proposal && permitted(context,proposal,pending);
  return {writable, id, select, raw, pending, blocked, notice, busy, read, submit, proposal, retryable, inaccessible:deniedId===id,
    matches: !!proposal && matchesSource(proposal,context) && !proposal.apply_receipt};
}
