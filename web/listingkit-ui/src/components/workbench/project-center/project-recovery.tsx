import Link from "next/link";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import type { Intent } from "@/lib/api/project-center";
import { kinds, type Project, type ProjectBody, type ProjectExecutionControl } from "@/lib/contracts/project-center";
import { projectCenterPath } from "@/lib/workbench/project-navigation";
import styles from "./project-page.module.css";

const executionActions: Record<ProjectExecutionControl["action"], string> = {
  evaluate: "评估执行条件", start: "确认执行方案", open: "进入当前步骤", pause: "暂停项目",
  resume: "恢复本轮", stop: "停止项目", edit: "调整步骤", reconfirm: "核对条件并继续", retry: "重新发起步骤",
};

// The endpoint and its body are validated before a saved request is restored.
export function projectOperation(intent: Intent): {id: string; action: string; impact?: string} | undefined {
  const [, id, operation, slot] = intent.path.split("/");
  if (intent.path === "/templates") return { id: (intent.body as {projectId: string}).projectId, action: "保存为个人模板" };
  if (!id || id === "templates" || id === "from-chat") return;
  if (operation === "execution") return { id, action: executionActions[(intent.body as ProjectExecutionControl).action] };
  if (operation === "references") return { id, action: slot ? "移除关联" : "添加关联" };
  if (operation === "archive") return { id, action: "归档", impact: "归档后项目移至已归档列表，不会取消关联任务。" };
  if (operation === "restore") return { id, action: "恢复项目" };
  if (operation === "copy") return { id, action: "复制项目" };
  return { id, action: "编辑项目" };
}

function OriginalProject({body}: {body: ProjectBody}) {
  return <>
    <p>新建项目「{body.title}」 · {kinds[body.kind]}{body.dueDate && " · 截止 " + body.dueDate}</p>
    <p className="whitespace-pre-wrap">{body.goal}</p>
    {body.storeId && <p>关联店铺 {body.storeId}</p>}
  </>;
}

export function ProjectRecovery({ intent, projectId, detail, manage, busy, reload, retry }: {
  intent: Intent; projectId?: string; detail: Project | null; manage: boolean;
  busy: boolean; reload: () => void; retry: () => void;
}) {
  const operation = projectOperation(intent);
  if (busy) return <p role="status">正在提交请求…</p>;
  return <Card className={styles.notice + " grid gap-3 wrap-anywhere"} role="status">
    {!operation && !manage ? <p>已保留原请求。请恢复项目管理权限后再核实。</p> : !operation ? <>
      {intent.path === "" && <OriginalProject body={intent.body as ProjectBody}/>}
      <p>原操作结果待核实。重试会重新提交原请求，之前未生效的操作可能在这次生效。</p>
      <Button onClick={retry}>重试原操作</Button>
    </> : projectId !== operation.id || detail?.execution?.historical ? <>
      <p>有一项操作结果待核实，请回到原项目查看。</p>
      <Button asChild variant="outline"><Link href={projectCenterPath + "/" + operation.id} prefetch={false}>返回原项目</Link></Button>
    </> : detail?.id !== operation.id || !manage ? (
      <p>已保留原请求。{!manage ? "请恢复项目管理权限后再核实。" : "读取原项目后才能核实。"}</p>
    ) : <>
      <p>「{detail.title}」的{operation.action}请求结果待核实。<br/>原版本 {intent.revision}，当前版本 {detail.revision}。</p>
      {intent.path === "/templates" && <p>原模板名称「{(intent.body as { name: string }).name}」</p>}
      <p>若上次未生效且条件仍满足，按原版本重新提交可能会{operation.action}。{operation.impact}</p>
      <div className={styles.actions}>
        <Button variant="outline" onClick={reload}>仅刷新项目</Button>
        <Button onClick={retry}>重新提交{operation.action}请求</Button>
      </div>
    </>}
  </Card>;
}
