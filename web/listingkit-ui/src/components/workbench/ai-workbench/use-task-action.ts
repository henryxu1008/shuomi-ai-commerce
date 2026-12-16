"use client";

import { useEffect, useRef, useState } from "react";
import { requestAIWorkbench, AIWorkbenchError, type AIScope } from "@/lib/api/ai-workbench";
import { errorText } from "./task-presentation";

type TaskAction = "start" | "resume" | "review";
type PendingTaskAction = { key: string; revision: string; feedback: string };
type UncertainCommand = { action: TaskAction; attempt: PendingTaskAction };
const taskActionStorageKey = (scope: AIScope, taskId: string, action: TaskAction) =>
  `ai-workbench-task-action:${scope.userId}:${scope.organizationId}:${taskId}:${action}`;
function validAttempt(value: unknown): value is PendingTaskAction {
  return !!value && typeof value === "object" && "key" in value && typeof value.key === "string" &&
    /^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i.test(value.key) &&
    "revision" in value && typeof value.revision === "string" && "feedback" in value && typeof value.feedback === "string";
}
function savedCommand(scope: AIScope, taskId: string): UncertainCommand | undefined {
  try {
    for (const action of ["start", "resume", "review"] as const) {
      const saved = sessionStorage.getItem(taskActionStorageKey(scope, taskId, action));
      const attempt: unknown = saved ? JSON.parse(saved) : undefined;
      if (validAttempt(attempt)) return {action,attempt};
    }
  } catch { /* The request guard still requires storage before any dispatch. */ }
}
function savedResumeFeedback(scope: AIScope, taskId: string): string {
  try {
    const saved = sessionStorage.getItem(taskActionStorageKey(scope, taskId, "resume"));
    if (saved) {
      const attempt = JSON.parse(saved) as PendingTaskAction;
      if (typeof attempt.feedback === "string") return attempt.feedback;
    }
  } catch { /* The request guard reports unavailable storage before dispatch. */ }
  return "";
}

export function useTaskAction(scope: AIScope, taskId: string, interactionLocked: boolean) {
  const [pending, setPending] = useState(false);
  const [uncertain, setUncertain] = useState<UncertainCommand>();
  const [restored, setRestored] = useState(false);
  const [feedback, setFeedback] = useState(() => savedResumeFeedback(scope, taskId));
  const [error, setError] = useState("");
  const abort = useRef<AbortController | null>(null);
  const {userId, organizationId} = scope;
  useEffect(() => () => abort.current?.abort(), []);
  useEffect(() => {
    let active = true;
    // Match Chat's browser-storage restoration: hydrate before opening controls.
    queueMicrotask(() => { if (active) { setUncertain(savedCommand({userId,organizationId}, taskId)); setRestored(true); } });
    return () => { active = false; };
  }, [userId, organizationId, taskId]);
  const feedbackTooLarge = new TextEncoder().encode(feedback).byteLength > 8 * 1024;
  async function act(action: TaskAction, original?: PendingTaskAction, agentRevision?: string, refresh?: () => Promise<unknown>) {
    if (!restored || pending || abort.current || interactionLocked || !original && uncertain) return;
    setPending(true); setError("");
    if (!original && action === "resume" && feedbackTooLarge) {
      setError("反馈不能超过 8 KiB UTF-8 字节"); setPending(false); return;
    }
    const storageKey = taskActionStorageKey(scope, taskId, action);
    const revision = original?.revision ?? (action === "resume" ? agentRevision ?? "" : "");
    const currentFeedback = original?.feedback ?? (action === "resume" ? feedback : "");
    let attempt: PendingTaskAction;
    try {
      const saved = sessionStorage.getItem(storageKey);
      attempt = original ?? (saved ? JSON.parse(saved) as PendingTaskAction : { key: crypto.randomUUID(), revision, feedback: currentFeedback });
      if (!validAttempt(attempt)) {
        setError("上次操作记录不可用，暂时不能提交"); setPending(false); return;
      }
      if (attempt.revision !== revision || attempt.feedback !== currentFeedback) {
        setUncertain({action,attempt}); setError("上次操作的输入仍待核实，请先核实上次操作"); setPending(false); return;
      }
      sessionStorage.setItem(storageKey, JSON.stringify(attempt));
    } catch { setError("无法保存操作记录，暂时不能提交"); setPending(false); return; }
    const controller = new AbortController(); abort.current = controller;
    let confirmed = false;
    try {
      const result = await requestAIWorkbench({ route: `task-${action}`, method: "POST", path: `tasks/${taskId}/${action}`, scope,
        key: attempt.key, signal: controller.signal, ...(action === "resume" ? { body: { revision, feedback: currentFeedback } } : {}) });
      try { sessionStorage.removeItem(storageKey); } catch { /* The server receipt is terminal. */ }
      if (!controller.signal.aborted) {
        setUncertain(undefined);
        confirmed = true;
        return result;
      }
    } catch (cause) {
      if (cause instanceof AIWorkbenchError && cause.code !== "TASK_OUTCOME_UNKNOWN" && cause.code !== "OUTCOME_UNKNOWN") {
        try { sessionStorage.removeItem(storageKey); } catch { /* The next request may replay the known result. */ }
        if (!controller.signal.aborted) setUncertain(undefined);
      } else if (!controller.signal.aborted) {
        setUncertain({action,attempt});
      }
      if (!controller.signal.aborted) setError(errorText(cause));
    }
    finally {
      // A confirmed write is final. Keep the old task's actions locked
      // through its refresh, without treating a failed read as a lost POST.
      try { if (confirmed && refresh) await refresh(); }
      finally { if (!controller.signal.aborted) setPending(false); abort.current = null; }
    }
  }

  return { act, restored, pending, uncertain, error, feedback, feedbackTooLarge, setFeedback };
}
