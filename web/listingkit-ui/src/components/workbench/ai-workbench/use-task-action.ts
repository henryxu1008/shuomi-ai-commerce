"use client";

import { useEffect, useRef, useState } from "react";
import { requestAIWorkbench, AIWorkbenchError, type AIScope } from "@/lib/api/ai-workbench";
import { aiResumeBody } from "@/lib/contracts/ai-workbench";
import { errorText } from "./task-presentation";

type TaskAction = "start" | "resume" | "review";
type PendingTaskAction = { key: string; revision: string; feedback: string };
type UncertainCommand = { action: TaskAction; attempt: PendingTaskAction };
const taskActionStorageKey = (scope: AIScope, taskId: string, action: TaskAction) =>
  `ai-workbench-task-action:${scope.userId}:${scope.organizationId}:${taskId}:${action}`;
function validAttempt(value: unknown, action: TaskAction): value is PendingTaskAction {
  return !!value && typeof value === "object" && "key" in value && typeof value.key === "string" &&
    /^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i.test(value.key) &&
    Object.keys(value).length === 3 && "revision" in value && "feedback" in value &&
    (action === "resume" ? aiResumeBody.safeParse({revision:value.revision, feedback:value.feedback}).success
      : value.revision === "" && value.feedback === "");
}
function savedCommand(scope: AIScope, taskId: string): UncertainCommand | undefined {
  try {
    for (const action of ["start", "resume", "review"] as const) {
      const saved = sessionStorage.getItem(taskActionStorageKey(scope, taskId, action));
      const attempt: unknown = saved ? JSON.parse(saved) : undefined;
      if (validAttempt(attempt, action)) return {action,attempt};
    }
  } catch { /* The request guard still requires storage before any dispatch. */ }
}
function savedResumeFeedback(scope: AIScope, taskId: string): string {
  try {
    const saved = sessionStorage.getItem(taskActionStorageKey(scope, taskId, "resume"));
    if (saved) {
      const attempt = JSON.parse(saved) as PendingTaskAction;
      if (validAttempt(attempt, "resume")) return attempt.feedback;
    }
  } catch { /* The request guard reports unavailable storage before dispatch. */ }
  return "";
}

export function useTaskAction(scope: AIScope, taskId: string, interactionLocked: boolean, onAccessLost?: (error: AIWorkbenchError) => void) {
  const [pending, setPending] = useState(false);
  const [uncertain, setUncertain] = useState<UncertainCommand>();
  const [missingReview, setMissingReview] = useState<string>();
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
  async function act(action: TaskAction, original?: PendingTaskAction, agentRevision?: string, refresh?: () => Promise<unknown>, retryReview = false) {
    if (!restored || pending || abort.current || interactionLocked || !original && uncertain) return;
    if (retryReview && (action !== "review" || !original || missingReview !== original.key)) return;
    setMissingReview(undefined);
    setPending(true); setError("");
    if (!original && action === "resume" && feedbackTooLarge) {
      setError("反馈不能超过 8 KiB UTF-8 字节"); setPending(false); return;
    }
    const storageKey = taskActionStorageKey(scope, taskId, action);
    const revision = original?.revision ?? (action === "resume" ? agentRevision ?? "" : "");
    const currentFeedback = original?.feedback ?? (action === "resume" ? feedback : "");
    let attempt: PendingTaskAction, encoded: string;
    const verifying = !!original;
    try {
      const saved = sessionStorage.getItem(storageKey);
      attempt = original ?? (saved ? JSON.parse(saved) as PendingTaskAction : { key: crypto.randomUUID(), revision, feedback: currentFeedback });
      if (!validAttempt(attempt, action)) {
        setError("上次操作记录不可用，暂时不能提交"); setPending(false); return;
      }
      encoded = JSON.stringify(attempt);
      if (original && (uncertain?.action !== action || saved !== encoded)) {
        setError("原操作记录已变化，请重新打开任务后核实"); setPending(false); return;
      }
      if (!original && saved !== null) {
        setUncertain({action,attempt}); setError("上次操作的输入仍待核实，请先核实上次操作"); setPending(false); return;
      }
      if (!verifying) sessionStorage.setItem(storageKey, encoded);
    } catch { setError("无法保存操作记录，暂时不能提交"); setPending(false); return; }
    function clearAttempt() {
      try {
        if (sessionStorage.getItem(storageKey) === encoded) sessionStorage.removeItem(storageKey);
      } catch { /* A storage failure cannot change a known server result. */ }
    }
    const controller = new AbortController(); abort.current = controller;
    let confirmed = false;
    try {
      const request = { method: "POST" as const, scope, key: attempt.key, signal: controller.signal };
      const result = action === "review" && verifying && !retryReview
        ? await requestAIWorkbench({ ...request, route: "task-review-receipt", path: `tasks/${taskId}/review-receipt` })
        : await requestAIWorkbench({ ...request, route: `task-${action}`, path: `tasks/${taskId}/${action}`,
            ...(action === "resume" ? { body: { revision, feedback: currentFeedback } } : {}) });
      if ("missing" in result) {
        if (result.taskId !== taskId || sessionStorage.getItem(storageKey) !== encoded) {
          throw new AIWorkbenchError("TASK_OUTCOME_UNKNOWN");
        }
        if (!controller.signal.aborted) setMissingReview(attempt.key);
        return;
      }
      if (result.task.id !== taskId) throw new AIWorkbenchError("TASK_OUTCOME_UNKNOWN");
      clearAttempt();
      if (!controller.signal.aborted) {
        setUncertain(undefined);
        confirmed = true;
        return result;
      }
    } catch (cause) {
      // NOT_FOUND can also mask an inaccessible projection after a committed action.
      // Authentication and dependency checks can fail before the original receipt is read.
      if (cause instanceof AIWorkbenchError && (cause.code === "REVISION_MISMATCH" ||
          !verifying && !["TASK_OUTCOME_UNKNOWN", "OUTCOME_UNKNOWN", "NOT_FOUND"].includes(cause.code))) {
        clearAttempt();
        if (!controller.signal.aborted) setUncertain(undefined);
      } else if (!controller.signal.aborted) {
        setUncertain({action,attempt});
        if (cause instanceof AIWorkbenchError && ["NOT_FOUND","FORBIDDEN","PERMISSION_DENIED","AUTHENTICATION_REQUIRED",
          "IDENTITY_CONTEXT_CHANGED","ORGANIZATION_CONTEXT_CHANGED","ORGANIZATION_ACCESS_DENIED","ORGANIZATION_ACCESS_REVOKED"].includes(cause.code)) {
          onAccessLost?.(cause);
        }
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

  const canRetryReview = uncertain?.action === "review" && missingReview === uncertain.attempt.key;
  function retryReview(refresh?: () => Promise<unknown>) {
    if (canRetryReview) return act("review", uncertain.attempt, undefined, refresh, true);
  }
  return { act, canRetryReview, retryReview, restored, pending, uncertain, error, feedback, feedbackTooLarge, setFeedback };
}
