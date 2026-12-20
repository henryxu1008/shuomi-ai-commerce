import type { z } from "zod";
import type { KnowledgeSource, resultSchema } from "@/lib/api/knowledge";
import type { Upload } from "./upload-recovery";

type Target = Pick<KnowledgeSource, "id" | "name" | "version">;
export type KnowledgeAction =
  | { kind: "create"; name: string }
  | { kind: "rename"; base: Target; name: string }
  | { kind: "disableBase"; base: Target }
  | { kind: "disableSource"; base: Target; source: Target }
  | { kind: "upload"; base: Target; input: Upload };

// Build the request once. Neither a poll nor a change to the form may supply
// a new target, precondition, multipart body or key for this intent.
export function knowledgeIntent(action: KnowledgeAction, unconfirmed = false) {
  const key = action.kind === "upload" ? action.input.key : crypto.randomUUID();
  const headers: Record<string, string> = { "Idempotency-Key": key };
  let path: string, version: number | undefined, body: BodyInit | undefined;
  switch (action.kind) {
    case "create":
    case "rename":
      path = action.kind === "create" ? "knowledge-bases" : "knowledge-bases/" + action.base.id;
      if (action.kind === "rename") version = action.base.version;
      headers["Content-Type"] = "application/json";
      body = JSON.stringify({ name: action.name });
      break;
    case "disableBase":
      path = "knowledge-bases/" + action.base.id + "/disable";
      version = action.base.version;
      break;
    case "disableSource":
      path = "knowledge-sources/" + action.source.id + "/disable";
      version = action.source.version;
      break;
    case "upload": {
      const { target, name, file } = action.input;
      path = target ? "knowledge-sources/" + target.sourceId + "/revisions" : "knowledge-bases/" + action.base.id + "/sources";
      version = target?.version;
      body = new FormData();
      body.set("name", name);
      body.set("file", file);
      break;
    }
  }
  if (version) headers["If-Match"] = '"' + version + '"';
  return { action, key, path, init: { method: action.kind === "rename" ? "PUT" : "POST", headers, body }, unconfirmed };
}

export type Intent = ReturnType<typeof knowledgeIntent>;

export function matchesKnowledgeResult(action: KnowledgeAction, result: z.infer<typeof resultSchema>) {
  const { knowledgeBase: base, source, revision } = result;
  switch (action.kind) {
    case "create":
      return base?.state === "ACTIVE" && base.version === 1 && !source && !revision && base.name === action.name.trim();
    case "rename":
      return base?.id === action.base.id && base.state === "ACTIVE" && base.version === action.base.version + 1 &&
        !source && !revision && base.name === action.name.trim();
    case "disableBase":
      return base?.id === action.base.id && !source && !revision && base.state !== "ACTIVE" && base.version === action.base.version + 1;
    case "disableSource":
      return source?.knowledgeBaseId === action.base.id && source.id === action.source.id && !base && !revision &&
        source.state !== "ACTIVE" && source.version === action.source.version + 1;
    case "upload":
      // Replaying an admitted upload returns its original revision and today's
      // source projection. The source may already have advanced again.
      return source?.knowledgeBaseId === action.base.id && !base && !!revision &&
        (!action.input.target || source.id === action.input.target.sourceId);
  }
}

export function disableDescription(action: Extract<KnowledgeAction, {kind: "disableBase" | "disableSource"}>) {
  return action.kind === "disableBase"
    ? `停用知识库“${action.base.name}”（原版本 v${action.base.version}）`
    : `停用资料“${action.source.name}”（原记录版本 v${action.source.version}）`;
}

// Only describe a write when we can still identify the original object in
// authorized metadata. Never read a preview to reconstruct a label.
export function retrySummary(action: KnowledgeAction, currentBase?: Target, sources?: KnowledgeSource[]) {
  if (action.kind === "create") return `重试可能会创建知识库“${action.name}”。`;
  if (currentBase?.id !== action.base.id) return;
  const library = `知识库“${action.base.name}”`;
  switch (action.kind) {
    case "rename":
      return `重试可能会将${library}（原版本 v${action.base.version}）改名为“${action.name}”。`;
    case "disableBase":
      return `重试可能会${disableDescription(action)}。库内所有资料正文将无法读取，且无法恢复。`;
    case "disableSource": {
      const source = sources?.find(item => item.id === action.source.id);
      if (source?.state !== "ACTIVE" || !source.name || source.name !== action.source.name) return;
      return `${library} · 重试可能会${disableDescription(action)}。此资料正文将无法读取，且无法恢复。资料编号 ${source.id}`;
    }
    case "upload": {
      const { target, name, file } = action.input;
      if (!target) return `重试可能会向${library}上传新资料“${name}”，文件为“${file.name}”。`;
      const source = sources?.find(item => item.id === target.sourceId);
      if (source?.state !== "ACTIVE" || !source.name) return;
      return `${library} · 重试可能会替换资料“${source.name}”（原记录版本 v${target.version}），上传原文件“${file.name}”。资料编号 ${source.id}`;
    }
  }
}
