import Link from "next/link";
import type { z } from "zod";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { demandInput, progressInput, type marketSchema, type toolReceipt, type ToolRequest } from "@/lib/contracts/tool-market";
import type { ToolIntent } from "./pending";
import styles from "./tools.module.css";

export const stageNames: Record<string, string> = {
  SUBMITTED: "待评估",
  EVALUATING: "需求评估",
  PLAN_CONFIRMED: "方案确认",
  DEVELOPING: "开发联调",
  DELIVERED: "专员已记录交付",
  CLOSED: "已关闭",
};
export const kindNames: Record<string, string> = {
  DATA: "数据采集",
  CONNECTION: "系统连接",
  AUTOMATION: "自动化流程",
  OUTPUT: "输出与权限",
};

type Target =
  | { kind: "market"; mode: string; organization: string; market?: z.infer<typeof marketSchema>; viewSaved: (id: string) => void }
  | { kind: "specialist"; selected: string; ready: boolean; open: (id: string) => void }
  | { kind: "detail"; request: ToolRequest; resetUpdate: () => void };

// restoreToolIntent has already checked the route, request body and original
// precondition. A current list or form cannot tell us which action was sent.
export function ToolNotice({ intent, message, execute, target }: {
  intent: ToolIntent | null;
  message: string;
  execute: (command: ToolIntent) => Promise<z.infer<typeof toolReceipt>>;
  target: Target;
}) {
  if (!message) return null;
  const status = (content: React.ReactNode) => (
    <Card role="status" className={styles.notice}>
      <div className={styles.original}><p>{message}</p>{content}</div>
    </Card>
  );
  if (!intent) return target.kind === "detail" ? null : status(null);
  const retry = (saved?: (id: string) => void) => (
    <Button variant="outline" onClick={() => void execute(intent).then(receipt => saved?.(receipt.id)).catch(() => undefined)}>
      重试原操作
    </Button>
  );
  if (target.kind === "specialist") {
    const id = intent.path.split("/")[2];
    if (!target.ready || !intent.path.startsWith("admin/")) return status(null);
    if (id === target.selected) return null;
    return status(<Button variant="outline" onClick={() => target.open(id)}>查看原需求</Button>);
  }
  if (target.kind === "detail") {
    const r = target.request;
    if (intent.path !== "admin/requests/" + r.id + "/progress") return null;
    const change = progressInput.parse(JSON.parse(intent.body));
    return status(<>
      <h2>原跟进记录 · {r.title}</h2>
      <p>企业 {r.organizationId} · 需求编号 {r.id} · 原版本 {intent.revision}</p>
      <p className={styles.multiline}>{change.note}</p>
      <p>若此前未保存，重试可能写入以上记录，目标阶段为「{stageNames[change.stage]}」。</p>
      {retry(target.resetUpdate)}
    </>);
  }
  const { mode, market, organization } = target;
  if (!market) return status(null);
  if (intent.path === "requests" && market.canCustomize) {
    if (mode !== "submit") return status(<Link href="/workbench/tools/custom/new">返回提交需求页面</Link>);
    const demand = demandInput.parse(JSON.parse(intent.body));
    return status(<>
      <h2>原工具定制需求 · {demand.title}</h2>
      <p>{organization} · {demand.kind === "OUTPUT" ? "其他" : kindNames[demand.kind]} · {demand.scenario}</p>
      <p>原申请已同意平台专员按原联系方式联系评估。需求、联系方式和 {demand.files?.length ?? 0} 份参考资料将对当前企业有权限的成员可见。</p>
      <p>若此前未收到申请，重试可能提交原需求。下方表单不会参与本次重试。</p>
      {retry(target.viewSaved)}
    </>);
  }
  if (intent.path === "activations/product-acquisition" && market.canManage) {
    if (mode !== "official" && mode !== "mine") return status(<Link href="/workbench/tools/official">返回官方工具核实</Link>);
    const { enabled } = JSON.parse(intent.body) as { enabled: boolean };
    const unavailable = market.tools.some(tool => tool.id === "product-acquisition" && tool.status === "UNAVAILABLE");
    return status(<>
      <h2>{enabled ? "启用" : "停用"}商品采集插件</h2>
      <p>{organization} · 企业工具清单 · {intent.absent ? "原先无启用记录" : "原版本 " + intent.revision}</p>
      <p>{enabled
        ? unavailable
          ? "工具当前不可用，无法首次启用。仍可核实原操作，恢复可用后重试可能为当前企业启用此工具。不会安装插件或发起采集。"
          : "重试可能为当前企业启用此工具，不会安装插件或发起采集。"
        : "重试可能从当前企业清单停用此工具，不会卸载插件或停止已开始的采集。"}</p>
      {retry()}
    </>);
  }
  return status(<p>当前身份无法核实这项操作。请恢复原权限后再试。</p>);
}
