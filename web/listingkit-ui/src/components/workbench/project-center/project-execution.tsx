"use client";

import { useEffect, useRef, useState } from "react";
import Link from "next/link";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { executionReceipt, executionStatusLabel, type Project, type ProjectExecutionControl } from "@/lib/contracts/project-center";
import { projectRequest, ProjectError, type ProjectScope } from "@/lib/api/project-center";
import { taskState } from "../ai-workbench/task-presentation";
import styles from "./project-page.module.css";

type Props = {
  project: Project;
  scope: ProjectScope;
  manage: boolean;
  disabled: boolean;
  onControl: (control: ProjectExecutionControl) => void;
};

export function ProjectExecution({ project, scope, manage, disabled, onControl }: Props) {
  const execution = project.execution!;
  const [selected, setSelected] = useState<number[]>([]);
  const [evaluated, setEvaluated] = useState(false);
  const [evaluating, setEvaluating] = useState(false);
  const [preparing, setPreparing] = useState(false);
  const [confirmingStop, setConfirmingStop] = useState(false);
  const [error, setError] = useState("");
  const [edit, setEdit] = useState<NonNullable<ProjectExecutionControl["edits"]>[number]>();
  const request = useRef<AbortController | null>(null);
  useEffect(() => () => request.current?.abort(), []);
  const send = (action: ProjectExecutionControl["action"], extra: Partial<ProjectExecutionControl> = {}) =>
    onControl({ action, roundId: execution.roundId, ...extra });

  async function evaluate() {
    const controller = new AbortController();
    request.current = controller;
    const path = `/${project.id}/execution`;
    setError("");
    setEvaluating(true);
    try {
      await projectRequest(scope, path, executionReceipt, controller.signal, {
        path, method: "POST", key: crypto.randomUUID(), revision: project.revision,
        body: { action: "evaluate", roundId: execution.roundId, stageIndexes: selected },
      });
      if (!controller.signal.aborted) setEvaluated(true);
    } catch (cause) {
      if (!controller.signal.aborted) setError(cause instanceof ProjectError && cause.code === "PROJECT_EXECUTION_ORDER"
        ? "上一轮的任务结果或费用仍待核实，暂不能再次执行。"
        : "暂时无法确认执行条件，请刷新项目后重试。");
    } finally {
      if (!controller.signal.aborted) setEvaluating(false);
    }
  }

  const current = execution.steps.find(step => step.id === execution.currentStepId);
  const canPrepare = manage && !!project.plan && (execution.status === "READY" || execution.canRestart);
  const canPause = execution.roundId && ["ACTIVE", "WAITING_CONFIRMATION", "ISSUE"].includes(execution.status);
  return <section aria-labelledby="project-execution-title" className={styles.execution}>
    <header className={styles.cardHead}>
      <h3 id="project-execution-title">{execution.historical ? "历史轮次" : "执行计划"}</h3>
      <span className={styles.badge} data-execution-status={execution.status}>{executionStatusLabel[execution.status]}</span>
    </header>
    {execution.startedAt && <p>开始于 <time dateTime={execution.startedAt}>{new Date(execution.startedAt).toLocaleString("zh-CN")}</time></p>}
    {execution.steps.length > 0 && <div className={styles.executionProgress}>
      <label htmlFor="project-execution-progress">{execution.completed} / {execution.steps.length} 个步骤已完成</label>
      <progress id="project-execution-progress" value={execution.completed} max={execution.steps.length} />
    </div>}
    {preparing && canPrepare && <div className={styles.executionPreparation}>
      <fieldset disabled={disabled || evaluating}>
        <legend>选择要通过商品内容任务处理的步骤</legend>
        <p>所选步骤按计划顺序执行。每步在硕米 Chat 单独确认商品、内容和费用。</p>
        {project.plan!.stages.map((stage, index) => <label key={index}>
          <input type="checkbox" checked={selected.includes(index)} onChange={event => {
            setSelected(values => (event.target.checked ? [...values, index].sort((a, b) => a - b) : values.filter(value => value !== index)));
            setEvaluated(false);
            setError("");
          }} />{stage.title}
        </label>)}
      </fieldset>
      {error && <p role="alert">{error}</p>}
      {evaluated && <p role="status">项目条件已核对。确认后可以进入第一个步骤。</p>}
      <div className={styles.actions}>
        {evaluated ? <Button disabled={disabled} onClick={() => send("start", { stageIndexes: selected })}>确认执行方案</Button>
          : <Button disabled={disabled || evaluating || selected.length === 0} onClick={() => void evaluate()}>{evaluating ? "正在评估" : "评估执行条件"}</Button>}
        <Button variant="outline" disabled={disabled || evaluating} onClick={() => { setPreparing(false); setEvaluated(false); setError(""); }}>取消</Button>
      </div>
    </div>}
    {execution.steps.length > 0 && <ol className={styles.executionSteps}>
      {execution.steps.map(step => <li key={step.id}>
        <div><strong>{step.title}</strong><p>{step.description}</p></div>
        <span>{step.state === "COMPLETE" ? "已完成" : step.state === "UNAVAILABLE" ? "任务状态暂不可用" : step.state === "SUBMITTED" ? "已提交，等待启动" :
          step.taskState ? taskState[step.taskState] ?? "状态暂不可用" : step.state === "CURRENT" ? "当前步骤" :
            execution.status === "STOPPED" ? "本轮已停止" : execution.status === "PAUSED" ? "项目已暂停" : "等待前序步骤"}</span>
        {step.resultHref ? <Link href={step.resultHref} prefetch={false}>查看成果</Link> : step.taskHref ? <Link href={step.taskHref} prefetch={false}>查看任务</Link> : null}
        {manage && step.canEdit && <Button variant="outline" size="sm" disabled={disabled} onClick={() => setEdit({ id: step.id, title: step.title, description: step.description, outcome: step.outcome })}>调整步骤</Button>}
      </li>)}
    </ol>}
    {edit && <form className={styles.executionPreparation} aria-label="调整步骤" onSubmit={event => {
      event.preventDefault();
      send("edit", { edits: [{ ...edit, outcome: edit.outcome?.trim() || undefined }] });
    }}>
      <label>步骤名称<Input required value={edit.title} maxLength={256} onChange={event => setEdit({...edit,title:event.target.value})}/></label>
      <label>步骤说明<textarea required value={edit.description} maxLength={1024} onChange={event => setEdit({...edit,description:event.target.value})}/></label>
      <label>预期成果<textarea value={edit.outcome ?? ""} maxLength={1024} onChange={event => setEdit({...edit,outcome:event.target.value})}/></label>
      <div className={styles.actions}>
        <Button type="submit" disabled={disabled}>保存调整</Button>
        <Button type="button" variant="outline" disabled={disabled} onClick={() => setEdit(undefined)}>取消</Button>
      </div>
    </form>}
    {execution.needsConfirmation && <p role="status">项目或待执行步骤有更新。确认当前条件后继续本轮。</p>}
    {execution.status === "STOPPING" && <p role="status">正在核对本轮已经提交的任务。</p>}
    {manage && <div className={styles.actions}>
      {canPrepare && !preparing && <Button disabled={disabled} onClick={() => { setSelected([]); setPreparing(true); }}>{execution.canRestart ? "再次执行" : "准备执行"}</Button>}
      {current?.canRetry && !execution.historical && <Button disabled={disabled} onClick={() => send("retry", { stepId: current.id })}>重新发起此步骤</Button>}
      {current && !current.taskHref && current.state !== "UNAVAILABLE" && <Button disabled={disabled} onClick={() => send("open", { stepId: current.id })}>进入当前步骤</Button>}
      {execution.needsConfirmation && <Button disabled={disabled} onClick={() => send("reconfirm")}>核对条件并继续</Button>}
      {canPause && !confirmingStop && <Button variant="outline" disabled={disabled} onClick={() => send("pause")}>暂停项目</Button>}
      {execution.status === "PAUSED" && !confirmingStop && <Button disabled={disabled} onClick={() => send("resume")}>恢复本轮</Button>}
      {(canPause || execution.status === "PAUSED") && !confirmingStop && <Button variant="outline" disabled={disabled} onClick={() => setConfirmingStop(true)}>停止项目</Button>}
      {execution.status === "STOPPING" && <Button variant="outline" disabled={disabled} onClick={() => send("stop")}>核对停止结果</Button>}
    </div>}
    {confirmingStop && <div role="group" aria-label="确认停止项目" className={styles.executionPreparation}>
      <p>本轮结束后，尚未启动或已中断的原任务无法继续。正在执行的任务会保留真实进展和结果。</p>
      <div className={styles.actions}>
        <Button variant="destructive" disabled={disabled} onClick={() => { send("stop"); setConfirmingStop(false); }}>确认停止</Button>
        <Button variant="outline" disabled={disabled} onClick={() => setConfirmingStop(false)}>取消</Button>
      </div>
    </div>}
    {(execution.priorRoundId || execution.historical) && <nav className={styles.actions} aria-label="执行轮次">
      {execution.priorRoundId && <Button asChild variant="outline"><Link href={`/workbench/ai/projects/${project.id}?roundId=${execution.priorRoundId}`} prefetch={false}>查看上一轮</Link></Button>}
      {execution.historical && <Button asChild variant="outline"><Link href={`/workbench/ai/projects/${project.id}`} prefetch={false}>返回当前轮</Link></Button>}
    </nav>}
  </section>;
}
