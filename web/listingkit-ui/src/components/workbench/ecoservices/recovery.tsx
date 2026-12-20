import type { ReactNode } from "react";
import { ecoInputs, type EcoApplication, type EcoListing, type EcoRequest } from "@/lib/api/ecoservices";
import { categories, yuan } from "./service-display";
import type { EcoIntent } from "./shared";

// A pending slot spans several screens. Only the page which has read the
// matching target with its current permissions may show and retry the command.
export type RecoveryPlace =
  | { kind: "market"; listings: EcoListing[]; selected?: string }
  | { kind: "join"; application?: EcoApplication; editing?: boolean }
  | { kind: "listings"; listingId?: string }
  | { kind: "review"; application: EcoApplication }
  | { kind: "merchant"; application: EcoApplication; editing?: boolean }
  | { kind: "request"; request: EcoRequest; side: "buyer" | "provider" | "admin" };

const category = (id: string) => categories.find(item => item.id === id)?.name;
const attachments = (ids: string[]) => <p>原附件 {ids.length} 份</p>;
function upload(i: EcoIntent) {
  if (!(i.body instanceof FormData)) return;
  const file = i.body.get("file");
  if (file instanceof File) return <>上传附件「{file.name}」 · {file.size} 字节</>;
}

function requestSummary(i: EcoIntent, r: EcoRequest, side: "buyer" | "provider" | "admin", data: unknown) {
  if (!!i.admin !== (side === "admin") || (!i.admin && r.side !== side)) return;
  if (side === "buyer" && r.orderId && i.path === "orders/" + r.orderId + "/checkout") {
    return <>重新获取订单 {r.orderId} 的付款码</>;
  }
  const prefix = (side === "provider" ? "provider/requests/" : "requests/") + r.id + "/";
  if (!i.path.startsWith(prefix)) return;
  switch (i.path.slice(prefix.length)) {
    case "files": return upload(i);
    case "quote": {
      const q = ecoInputs.quote.parse(data);
      return <>提交报价 {yuan(q.amountMinor)}，交付期 {q.deliveryDays} 天<p>服务范围　{q.scope}</p><p>验收条件　{q.acceptanceCriteria}</p></>;
    }
    case "confirm-quote": {
      const q = ecoInputs.confirm.parse(data);
      return <>同意报价版本 {q.quoteVersion} 和对应规则并生成订单
        {r.quote?.version === q.quoteVersion && r.quote.policyVersion === q.policyAccepted && <> · {yuan(r.quote.amountMinor)}</>}</>;
    }
    case "start": return "开始服务";
    case "cancel": return "取消服务，已付款时申请原路退款";
    case "delivery": {
      const d = ecoInputs.delivery.parse(data);
      return <>提交交付内容<p>{d.content}</p>{attachments(d.fileIds)}</>;
    }
    case "accept": return <>验收交付版本 {ecoInputs.accept.parse(data).deliveryVersion}，确认后将触发渠道分账</>;
    case "reject": {
      const d = ecoInputs.reject.parse(data);
      return <>拒收交付版本 {d.deliveryVersion}<p>理由　{d.reason}</p></>;
    }
    case "refund-proposals": {
      const p = ecoInputs.refund.parse(data);
      return <>提交退款提案 {yuan(p.amountMinor)}<p>理由　{p.reason}</p></>;
    }
    case "refund-confirmation":
    case "refund-approve":
    case "refund-reject": {
      const p = i.admin ? ecoInputs.refundReview.parse(data) : ecoInputs.refundConfirm.parse(data);
      const action = i.admin ? (i.path.endsWith("/refund-approve") ? "批准" : "拒绝") : "同意";
      return <>{action}退款提案版本 {p.refundVersion}
        {r.refund?.version === p.refundVersion && <> · {yuan(r.refund.amountMinor)}</>}
        {"reason" in p && typeof p.reason === "string" && <p>理由　{p.reason}</p>}</>;
    }
    case "fees": return <>核对渠道手续费 · 账单日期 {(data as {date: string}).date}</>;
  }
}

// The route and input were validated by ecoPendingSchema. Render selected
// business fields only. Never serialize the full payload into a notice.
export function recoverySummary(i: EcoIntent, place?: RecoveryPlace): ReactNode {
  if (!place) return;
  const [root, id, action, tail] = i.path.split("/");
  if (place.kind === "merchant") {
    if (i.admin || root !== "applications" || id !== place.application.id) return;
    if (action === "files") return place.editing ? upload(i) : undefined;
    if (action !== "merchant") return;
    if (tail === "resume") return <>{place.application.companyName} · 继续原商户申请</>;
    const revision = typeof i.body === "string" && JSON.parse(i.body).expectedRevisionVersion;
    if (typeof revision !== "string" || !/^\d{1,19}$/.test(revision)) return;
    return <>{place.application.companyName} · {revision === "0" ? "首次提交商户资料" : "更正商户资料版本 " + revision}</>;
  }
  if (i.admin && place.kind !== "review" && place.kind !== "request") return;
  const data: unknown = typeof i.body === "string" ? JSON.parse(i.body) : null;
  switch (place.kind) {
    case "market": {
      if (i.path === "requests/files") return place.selected && place.selected === i.listingId ? upload(i) : undefined;
      if (root !== "catalog" || (place.selected && place.selected !== id)) return;
      const item = place.listings.find(v => v.id === id);
      const request = ecoInputs.request.parse(data);
      return <>提交服务需求{item && <> · 当前服务 {item.title} · {item.providerName}</>}
        <p>原服务编号　{id}</p><p>{request.description}</p>{attachments(request.fileIds)}</>;
    }
    case "join": {
      if (i.path === "applications/files") return place.editing ? upload(i) : undefined;
      if (!place.editing && root === "applications" && action === "agreement" && place.application?.id === id)
        return <>确认 {place.application.companyName} 的入驻协议 · 申请编号 {id}</>;
      if (i.path !== "applications") return;
      const a = ecoInputs.application.parse(data);
      return <>{i.version ? "修正" : "提交"}入驻资料 · {a.companyName}
        <p>原登记号尾号　{a.registrationNumber.slice(-4)}</p>
        <p>{a.categories.map(category).join("、")} · {a.regions.join("、")}</p>{attachments(a.fileIds)}</>;
    }
    case "listings": {
      if (root !== "provider" || id !== "listings" ||
          (place.listingId !== undefined && place.listingId !== (action ?? ""))) return;
      if (tail === "publish") return <>发布服务 · 原服务编号 {action}</>;
      const l = ecoInputs.listing.parse(data);
      return <>{action ? "编辑" : "新增"}服务 · {l.title} · {category(l.category)}
        {action && <p>原服务编号　{action}</p>}<p>{yuan(l.priceMinor)} · {l.deliveryDays} 天</p>
        <p>{l.description}</p><p>{l.items.join("、")}</p><p>{[...l.regions, ...l.platforms].join("、")}</p></>;
    }
    case "review":
      if (i.admin && root === "applications" && place.application.id === id)
        return <>{action === "approve" ? "批准机构资质" : "拒绝机构申请"} · 当前机构 {place.application.companyName}
          <p>申请编号　{id}</p><p>审核理由　{ecoInputs.review.parse(data).reason}</p></>;
      return;
    case "request": {
      const summary = requestSummary(i, place.request, place.side, data);
      if (summary) return <>{summary}<p>{place.request.title} · 服务单 {place.request.id}</p></>;
    }
  }
}
