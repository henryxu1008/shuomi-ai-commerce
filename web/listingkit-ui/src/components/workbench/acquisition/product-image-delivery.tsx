"use client";

import Image from "next/image";
import Link from "next/link";
import { useEffect, useEffectEvent, useLayoutEffect, useRef, useState } from "react";
import { useDeliveryStart } from "./use-delivery-start";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import { ImageSetError, type ImageSetScope } from "@/lib/api/product-image-set";
import { advanceDeliveryTask, closeDelivery, confirmDelivery, confirmDeliveryTask, downloadDelivery, planReusableDelivery, previewDeliveryImage, readDelivery, readDeliveryTask } from "@/lib/api/image-delivery";
import {
  deliveryBatchMaxFiles, deliveryBatchSpec, deliveryTemplateSpec, deliveryConfirmSchema,
  type DeliveryAvailability, type DeliveryConfirm, type DeliveryReceipt, type DeliveryReuseRequest, type DeliverySlot, type DeliverySource, type DeliveryTask,
} from "@/lib/contracts/image-delivery";

type MaterialOption = {
  id: string;
  label: string;
  url: string;
  width?: number;
  height?: number;
  material: DeliverySlot["material"];
};
type SlotDraft = { id: number; material: string; operation: "direct" | "pad" | "crop"; x: string; y: string; side: string; task: string };
type Preview = { url: string; digest: string; bytes: number };
type DeliverySelectionBody = { source: DeliverySource; slots: DeliverySlot[]; spec?: typeof deliveryBatchSpec };

const slots = ["主图", "使用场景", "细节特写"];
const errors: Record<string,string> = {
  IMAGE_DELIVERY_INPUT: "请为每张图片选好素材和处理方式。",
  IMAGE_DELIVERY_FORMAT: "这张图片的格式、方向或颜色信息不受支持，请换一张图片。",
  IMAGE_DELIVERY_CROP: "裁切范围越界，或原图像素不足。请调整裁切或换一张原图。",
  IMAGE_DELIVERY_DIRECT: "直接使用只支持符合交付规格的方形 PNG，请选择裁切或补边。",
  IMAGE_DELIVERY_SIZE: "处理后文件超过单张大小限制，请调整选择。",
  IMAGE_DELIVERY_PREVIEW_CHANGED: "原素材或预览已变化，请重新预览。",
  IMAGE_DELIVERY_BATCH_DISABLED: "自选图片暂时无法确认，可以使用三图模板。",
  IMAGE_DELIVERY_POINTS_INSUFFICIENT: "可用 AI 点数不足，请补充点数或联系管理员检查成员额度。",
  IMAGE_DELIVERY_NOT_FOUND: "暂未找到这次确认，可沿用原请求再核实。",
  IMAGE_DELIVERY_PENDING: "正在核实保存结果，可继续查询这次请求。",
  IMAGE_DELIVERY_FILE_UNAVAILABLE: "无法读取这次确认的文件，请稍后重试。",
  OUTCOME_UNKNOWN: "暂未收到保存结果，可继续查询这次请求。",
  IMAGE_SELECTION_CHANGED: "原操作已变化，请核实当前任务后再继续。",
  INVALID_REQUEST: "图片要求未被接受，请调整内容后重新提交。",
  STORAGE_REQUIRED: "当前浏览器无法安全保存原任务，请使用支持跨标签页锁的浏览器。",
  IMAGE_BLOCKED: "当前无法保存新文件，请核对图片功能设置。",
  FORBIDDEN: "当前身份无法处理或读取这套图片。",
};

function blankSlot(id: number): SlotDraft {
  return { id, material: "", operation: "direct", x: "0", y: "0", side: "", task: "" };
}

function recoverMaterial(slot:DeliverySlot,materials:MaterialOption[]) {
  const found=materials.filter(({material})=>{
    const original=slot.material;
    if ("sourceId" in original) return "sourceId" in material && original.sourceId===material.sourceId;
    if ("assetId" in original) return "assetId" in material && original.assetId===material.assetId &&
      original.approvalActionId===material.approvalActionId;
    if (!("candidate" in original) || !("candidate" in material)) return false;
    const a=original.candidate,b=material.candidate;
    return a.run_id===b.run_id && a.plan_revision===b.plan_revision && a.slot_id===b.slot_id &&
      a.attempt===b.attempt && a.asset_id===b.asset_id && a.result_digest===b.result_digest;
  });
  if (found.length!==1 || materials.some(item=>item!==found[0] && item.id===found[0].id)) return;
  return found[0];
}

function originalDraft(request:DeliveryConfirm,materials:MaterialOption[]) {
  return request.slots.map((slot,index)=>{
    const edit=slot.edit;
    return {...blankSlot(index),material:recoverMaterial(slot,materials)?.id ?? "",operation:edit.operation,
      ...(edit.operation==="crop"?{x:String(edit.x),y:String(edit.y),side:String(edit.side)}:{})};
  });
}

function checkConfirmation(key:string, request:DeliveryConfirm) {
  const raw=localStorage.getItem(key);
  if (!raw || JSON.stringify(deliveryConfirmSchema.parse(JSON.parse(raw)))!==JSON.stringify(deliveryConfirmSchema.parse(request))) {
    throw new ImageSetError("IMAGE_SELECTION_CHANGED",409);
  }
}

function checkedReceipt(key:string,request:DeliveryConfirm,receipt:DeliveryReceipt) {
  checkConfirmation(key,request);
  const spec="spec" in request ? request.spec : deliveryTemplateSpec;
  if (receipt.actionId!==request.actionId || receipt.manifest.spec!==spec ||
      receipt.manifest.files.length!==request.previewDigests.length ||
      receipt.manifest.files.some((file,index)=>file.previewDigest!==request.previewDigests[index])) {
    throw new ImageSetError("OUTCOME_UNKNOWN",503);
  }
  return receipt;
}

export function ProductImageDelivery({ scope, source, spec, canWrite, materials, tasks, onGeneration, guidedReuse = false, initialImageTaskId }: {
  scope: ImageSetScope;
  source: DeliverySource;
  spec: DeliveryAvailability;
  canWrite: boolean;
  materials: MaterialOption[];
  tasks: { id: string; label: string }[];
  guidedReuse?: boolean;
  initialImageTaskId?: string;
  onGeneration: (taskIds: string[], mode?: "whole-set") => void;
}) {
  const [request, setRequest] = useState<DeliveryConfirm>();
  const [manual, setManual] = useState(false);
  const [goalCount, setGoalCount] = useState("");
  const [basis, setBasis] = useState<DeliveryReuseRequest["basis"]>("originals");
  const [requestedCount, setRequestedCount] = useState<number>();
  const [autoFill, setAutoFill] = useState(false);
  const [brief, setBrief] = useState("");
  const [singleFill, setSingleFill] = useState(false);
  const scopedSingleFill = autoFill && spec.singleFillSupported && singleFill;
  const [autonomous, setAutonomous] = useState<Pick<DeliveryTask, "progress" | "plan" | "needsAttention">>();
  const guided = guidedReuse && (Boolean(spec.batchSpec) || Boolean(initialImageTaskId)) && !manual && !request;
  const [imageTaskId, setImageTaskId] = useState(initialImageTaskId);
  const [reviewRecorded, setReviewRecorded] = useState(false);
  const [submittedReview, setSubmittedReview] = useState(false);
  const [reviewChanged, setReviewChanged] = useState(false);
  const start = useDeliveryStart(scope, source, spec, canWrite);
  const [selectBatch, setBatch] = useState(false);
  const batch = request ? "spec" in request : selectBatch;
  const [templateDraft, setTemplateDraft] = useState<SlotDraft[]>(() => slots.map((_, index) => blankSlot(index)));
  const [batchDraft, setBatchDraft] = useState<SlotDraft[]>(() => [blankSlot(3)]);
  const nextSlot = useRef(4);
  const draft = request ? originalDraft(request, materials) : batch ? batchDraft : templateDraft;
  const materialsMissing = !!request && draft.some(row=>!row.material);
  const [originals,setOriginals]=useState<Record<number,{key:string;visible:boolean}>>({});
  const originalKeys=request ? draft.map(row=>JSON.stringify([request.actionId,row.material,
    materials.find(option=>option.id===row.material)?.url])) : [];
  const visible=originalKeys.every((key,i)=>originals[i]?.key===key && originals[i].visible);
  const broken=originalKeys.some((key,i)=>originals[i]?.key===key && !originals[i].visible);
  function recordImage(index:number,loaded:boolean) {
    const key=originalKeys[index];
    if (key) setOriginals(previous=>({...previous,[index]:{key,visible:loaded}}));
  }
  const setDraft = batch ? setBatchDraft : setTemplateDraft;
  const [previews, setPreviews] = useState<Preview[]>([]);
  const previewURLs = useRef<string[]>([]);
  const pending = useRef<AbortController | null>(null);
  const [busy, setBusy] = useState(false);
  const [receipt, setReceipt] = useState<DeliveryReceipt>();
  // Keep a concurrent start saved while the user checks a manual receipt.
  const startIntent = !initialImageTaskId && !imageTaskId && !request && !receipt && !manual ? start.input : undefined;
  const [error, setError] = useState("");
  const [lookupID, setLookupID] = useState("");
  const storageKey = JSON.stringify([scope.kind === "own_product" ? "own-product-image-delivery" : "product-image-delivery", scope.userId, scope.organizationId, scope.contextId, source.publicationId, source.originalVersion, source.effectiveVersion, source.applyReceiptId]);

  const currentManual=useRef({storageKey,canWrite,materials,spec,visible,imageTaskId});
  useLayoutEffect(()=>{currentManual.current={storageKey,canWrite,materials,spec,visible,imageTaskId};});
  const restoring=useRef<AbortController | null>(null);

  useEffect(() => {
    const controller = new AbortController();
    restoring.current=controller;
    const stored = (initialImageTaskId && !manual) || currentManual.current.imageTaskId ? null : localStorage.getItem(storageKey);
    if (stored) {
      try {
        const parsed = deliveryConfirmSchema.safeParse(JSON.parse(stored));
        if (parsed.success && parsed.data.source.publicationId === source.publicationId &&
            parsed.data.source.originalVersion === source.originalVersion && parsed.data.source.effectiveVersion === source.effectiveVersion &&
            parsed.data.source.applyReceiptId === source.applyReceiptId) {
          const cached = parsed.data;
          queueMicrotask(() => { if (!controller.signal.aborted) setRequest(cached); });
          void readDelivery(scope, cached, controller.signal).then((data) => {
            if (!controller.signal.aborted) setReceipt(checkedReceipt(storageKey,cached,data));
          }).catch(() => undefined);
        }
      } catch {
        queueMicrotask(()=>{ if (!controller.signal.aborted) setError("本机记录无法读取，请按确认编号找回文件。"); });
      }
    }
    return () => {
      controller.abort();
      pending.current?.abort();
      pending.current = null;
      for (const url of previewURLs.current) URL.revokeObjectURL(url);
      previewURLs.current = [];
    };
  }, [scope, source, storageKey, initialImageTaskId, manual]);

  function clearPreview() {
    for (const url of previewURLs.current) URL.revokeObjectURL(url);
    previewURLs.current = [];
    setPreviews([]);
  }

  function update(index: number, change: Partial<SlotDraft>) {
    editDraft((current) => current.map((row, i) => i === index ? { ...row, ...change } : row));
  }

  function editDraft(edit: (current: SlotDraft[]) => SlotDraft[]) {
    clearPreview();
    setError("");
    setDraft(edit);
  }

  function changeMode() {
    clearPreview();
    setError("");
    setBatch(!batch);
  }

  function move(from: number, to: number) {
    editDraft((current) => {
      const ordered = [...current];
      [ordered[from], ordered[to]] = [ordered[to], ordered[from]];
      return ordered;
    });
  }

  async function execute(action: (signal: AbortSignal) => Promise<void>) {
    if (pending.current) return;
    // A later explicit operation supersedes an outstanding restore read.
    restoring.current?.abort();
    const controller = new AbortController();
    pending.current = controller;
    setBusy(true);
    setError("");
    try {
      await action(controller.signal);
    } catch (cause) {
      if (controller.signal.aborted) return;
      const code = cause instanceof ImageSetError ? cause.code : "";
      if (code === "IMAGE_DELIVERY_PREVIEW_CHANGED" || code === "IMAGE_DELIVERY_BATCH_DISABLED") {
        clearPreview();
      }
      setError(errors[code] ?? "暂时无法完成图片操作，请重试。");
    } finally {
      if (pending.current === controller) {
        pending.current = null;
        if (!controller.signal.aborted) setBusy(false);
      }
    }
  }

  const selection = draft.flatMap((row): DeliverySlot[] => {
    const chosen = materials.find((item) => item.id === row.material);
    if (!chosen) return [];
    const edit: DeliverySlot["edit"] = row.operation === "crop"
      ? { operation: row.operation, x: Number(row.x), y: Number(row.y), side: Number(row.side) }
      : { operation: row.operation };
    return [{ material: chosen.material, edit }];
  });
  const missing = batch ? [] : draft.filter((row) => row.material === "generate");
  const selectedTasks = missing.map((row) => row.task);
  const generationReady = selectedTasks.length > 0 && new Set(selectedTasks).size === selectedTasks.length &&
    selectedTasks.every((id) => tasks.some((task) => task.id === id));
  const editable = canWrite && (!batch || Boolean(spec.batchSpec)) && !busy && !request;
  const awaiting = imageTaskId || receipt && (receipt.actionId!==request?.actionId ||
    ["ready", "closed", "quota_rejected"].includes(receipt.state)) ? undefined : request;
  const names = batch ? draft.map((_, index) => `第 ${index + 1} 张`) : slots;
  const completeSelection = selection.length > 0 && selection.length === draft.length;
  const selectionBody: DeliverySelectionBody = { source, slots: selection, ...(batch ? { spec: deliveryBatchSpec } : {}) };
  const batchReceipt = receipt?.manifest?.spec === deliveryBatchSpec;
  const reviewedCount = previews.length;
  const reviewPending = Boolean(imageTaskId) && !reviewChanged && (reviewRecorded || submittedReview) &&
    (!receipt || receipt.state === "pending" || receipt.state === "closing");
  const recognizingTask = Boolean(initialImageTaskId) && requestedCount === undefined;
  const partialReview = requestedCount !== undefined && reviewedCount < requestedCount;
  const deliveredImages = batchReceipt ? `${receipt.manifest.files.length} 张图片` : "三张图片";

  async function previewSelection(body: DeliverySelectionBody, labels: string[], signal: AbortSignal, taskId?: string) {
    clearPreview();
    const next: Preview[] = [];
    for (let i = 0; i < body.slots.length; i++) {
      try {
        const existingTaskId = body.slots.some(({ material }) => "existingTaskId" in material) ? taskId : undefined;
        const image = await previewDeliveryImage(scope, { ...body, slot: i, ...(existingTaskId ? { existingTaskId } : {}) }, signal);
        signal.throwIfAborted();
        const url = URL.createObjectURL(image.blob);
        previewURLs.current.push(url);
        next.push({ url, digest: image.digest, bytes: image.blob.size });
      } catch (cause) {
        clearPreview();
        if (signal.aborted) throw cause;
        const detail = cause instanceof ImageSetError ? errors[cause.code] : undefined;
        setError(labels[i] + " · " + (detail ?? "图片预览暂不可用。"));
        return;
      }
    }
    setPreviews(next);
  }

  function prepare() {
    void execute((signal) => previewSelection(selectionBody, names, signal));
  }

  async function applyPlan(plan: { requested: number; slots: DeliverySlot[] }, signal: AbortSignal) {
    const matched = plan.slots.map(({ material }) => materials.find((item) =>
      "sourceId" in material
        ? "sourceId" in item.material && item.material.sourceId === material.sourceId
        : "assetId" in material && "assetId" in item.material && item.material.assetId === material.assetId &&
          item.material.approvalActionId === material.approvalActionId));
    if (matched.some((item) => item === undefined)) {
      setError("本次任务的素材无法在当前商品中读取。请核对原任务和商品资料。");
      return;
    }
    setRequestedCount(plan.requested);
    setBatch(true);
    setBatchDraft(matched.map((item) => ({ ...blankSlot(nextSlot.current++), material: item!.id, operation: "pad" })));
    if (plan.slots.length) {
      await previewSelection({ source, spec: deliveryBatchSpec, slots: plan.slots }, matched.map((_, index) => `第 ${index + 1} 张`), signal);
    }
  }

  async function showTask(task: DeliveryTask, signal: AbortSignal) {
    signal.throwIfAborted();
    setRequest(undefined);
    setImageTaskId(task.taskId);
    setReviewRecorded(task.reviewRecorded);
    setReviewChanged(Boolean(task.reviewChanged));
    setSubmittedReview(false);
    setReceipt(task.delivery);
    setAutonomous(task.progress ? { progress: task.progress, plan: task.plan, needsAttention: task.needsAttention } : undefined);
    if (task.progress) {
      setRequestedCount(task.plan.requested);
      if (task.progress === "ready" || task.progress === "attention" || task.progress === "generating" && task.plan.slots.length > 0) {
        await previewSelection({ source, spec: deliveryBatchSpec, slots: task.plan.slots }, task.plan.slots.map((_, index) => "第 " + (index + 1) + " 张"), signal, task.taskId);
      }
      return;
    }
    if (task.reviewRecorded || task.delivery) {
      setRequestedCount(task.plan.requested);
      return;
    }
    await applyPlan(task.plan, signal);
  }

  const restoreTask = useEffectEvent((taskId: string) => {
    void execute(async (signal) => showTask(await readDeliveryTask(scope, taskId, source, signal), signal));
  });
  useEffect(() => {
    if (manual || !initialImageTaskId || !spec.taskSupported) return;
    let active = true;
    queueMicrotask(() => { if (active) restoreTask(initialImageTaskId); });
    return () => { active = false; };
  }, [initialImageTaskId, manual, spec.taskSupported]);

  function advanceAutonomous(taskId: string, retryPlanning = false) {
    if (!canWrite || !spec.taskSupported || taskId !== imageTaskId) return;
    void execute(async (signal) => showTask(await advanceDeliveryTask(scope, taskId, source, signal, retryPlanning), signal));
  }
  const followAutonomous = useEffectEvent(advanceAutonomous);
  useEffect(() => {
    if (!canWrite || !spec.taskSupported || !imageTaskId || busy || error || (autonomous?.progress !== "planning" && autonomous?.progress !== "generating")) return;
    const timer = setTimeout(() => followAutonomous(imageTaskId), 2200);
    return () => clearTimeout(timer);
  }, [autonomous, busy, canWrite, error, imageTaskId, spec.taskSupported]);

  function prepareExisting(count: number) {
    void execute(async (signal) => {
      clearPreview();
      setRequestedCount(undefined);
      setBatchDraft([]);
      if (spec.taskStartSupported) {
        const withAI = autoFill && Boolean(spec.autonomousSupported);
        const consent = withAI ? {
          useAvailablePoints: true as const,
          ...(spec.planningContinuationTrial ? { reusePriorPlanning: true as const } : {}),
          ...(scopedSingleFill ? { singleFill: true as const } : {}),
          ...(brief.trim() ? { brief: brief.trim() } : {}),
        } : undefined;
        const trial = withAI && spec.fixedTrialGoal;
        const task = await start.start({
          source, basis: withAI ? "originals" : basis, count,
          taskKey: trial ? spec.fixedTrialTaskKey! : crypto.randomUUID(),
          ...(trial && spec.existingFillTrial ? {existingFillOnly:true as const} : {}),
          ...(trial ? {fixedTrial:true as const} : {}), ...(consent ? { consent } : {}),
        },signal);
        await showTask(task, signal);
      } else {
        const plan = await planReusableDelivery(scope, { source, basis, count }, signal);
        signal.throwIfAborted();
        await applyPlan(plan, signal);
      }
    });
  }

  function switchToManual() {
    clearPreview();
    setRequestedCount(undefined);
    setError("");
    setBatchDraft((current) => current.length > 0 ? current : [blankSlot(nextSlot.current++)]);
    setAutonomous(undefined);
    setImageTaskId(undefined);
    setReviewRecorded(false);
    setReviewChanged(false);
    setSubmittedReview(false);
    setManual(true);
  }

  function returnToImageTask() {
    clearPreview();
    setRequest(undefined);
    setReceipt(undefined);
    setRequestedCount(undefined);
    setError("");
    setImageTaskId(initialImageTaskId);
    setManual(false);
  }

  function confirm() {
    const previewsToReview = previews.map((preview) => preview.digest);
    if (imageTaskId) {
      void execute(async (signal) => {
        setSubmittedReview(true);
        await showTask(await confirmDeliveryTask(scope, imageTaskId, source, signal, previewsToReview), signal);
      });
      return;
    }
    const next = deliveryConfirmSchema.parse({ ...selectionBody, actionId: crypto.randomUUID(), previewDigests: previewsToReview });
    submitManual(next,"create");
  }

  function submitManual(saved:DeliveryConfirm, action:"create"|"repeat"|"close") {
    if (!canWrite || imageTaskId || (receipt && receipt.actionId!==saved.actionId) || (action==="repeat" && (materialsMissing || batch && !spec.batchSpec))) return;
    void execute(async (signal)=>{
      if (!navigator.locks) throw new ImageSetError("STORAGE_REQUIRED");
      await navigator.locks.request(storageKey,{ifAvailable:true},async lock=>{
        signal.throwIfAborted();
        const latest=currentManual.current;
        if (!lock || latest.imageTaskId || (action==="repeat" && !latest.visible) || latest.storageKey!==storageKey || !latest.canWrite || !latest.spec.writeEnabled ||
            (action!=="close" && (("spec" in saved && !latest.spec.batchSpec) ||
              saved.slots.some(slot=>!recoverMaterial(slot,latest.materials))))) {
          throw new ImageSetError("IMAGE_SELECTION_CHANGED",409);
        }
        if (action==="create") {
          if (localStorage.getItem(storageKey)!==null) throw new ImageSetError("IMAGE_SELECTION_CHANGED",409);
          localStorage.setItem(storageKey,JSON.stringify(saved));
          setRequest(saved);
        }
        checkConfirmation(storageKey,saved);
        try {
          const result=action==="close" ? await closeDelivery(scope,saved,signal) : await confirmDelivery(scope,saved,signal);
          signal.throwIfAborted();
          setReceipt(checkedReceipt(storageKey,saved,result));
        } catch (cause) {
          if (action==="create" && !signal.aborted && cause instanceof ImageSetError &&
              (cause.code==="IMAGE_DELIVERY_PREVIEW_CHANGED" || cause.code==="IMAGE_DELIVERY_BATCH_DISABLED")) {
            checkConfirmation(storageKey,saved);
            localStorage.removeItem(storageKey);
            setRequest(undefined);
          }
          throw cause;
        }
      });
    });
  }

  function findConfirmed() {
    void execute(async (signal) => setReceipt(await readDelivery(scope, { source, actionId: lookupID.trim() }, signal)));
  }

  function download() {
    if (!receipt) return;
    void execute(async (signal) => {
      const blob = await downloadDelivery(scope, source, receipt, signal);
      const url = URL.createObjectURL(blob);
      const link = document.createElement("a");
      link.href = url;
      link.download = "product-images.zip";
      document.body.appendChild(link);
      link.click();
      link.remove();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
    });
  }

  function startAgain() {
    if (request) {
      try {
        checkConfirmation(storageKey,request);
        localStorage.removeItem(storageKey);
      } catch {
        setError(errors.IMAGE_SELECTION_CHANGED);
        return;
      }
    }
    setRequest(undefined);
    setReceipt(undefined);
    setReviewRecorded(false);
    setReviewChanged(false);
    setSubmittedReview(false);
    if (!initialImageTaskId && start.input) setManual(false);
    setImageTaskId(manual ? undefined : initialImageTaskId);
    setAutonomous(undefined);
    setRequestedCount(undefined);
    clearPreview();
    setError("");
  }

  return (
    <section className="space-y-4 rounded-lg border p-4" aria-label="准备下载图片">
      <h3 className="font-semibold">准备下载图片</h3>
      <p className="text-sm text-muted-foreground">{spec.width} × {spec.height} PNG，每张最多 {spec.maxBytes / (1024 * 1024)} MiB</p>
      {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
      {request && start.input && !initialImageTaskId &&
        <p className="text-sm">已保留另一笔图片任务。处理完当前确认后，返回选材即可核实该任务。</p>}
      {startIntent && <div className="grid gap-2 text-sm">
        <p className="break-words">原任务 · {startIntent.count} 张 · {startIntent.consent
          ? (startIntent.existingFillOnly ? "检查原图，复用已有成图" : "reusePriorPlanning" in startIntent.consent && startIntent.consent.reusePriorPlanning ? "沿用上次判断，只补缺图"
            : "singleFill" in startIntent.consent && startIntent.consent.singleFill ? "只补指定的一张"
            : "检查原图并按授权处理缺图")
          : startIntent.basis === "approved" ? "使用已保存的成图" : "整理原图"}</p>
        {startIntent.consent?.brief && <p className="break-words">原图片要求 · {startIntent.consent.brief}</p>}
        <p className="break-all">原请求编号 {startIntent.taskKey}</p>
        <p role="status">{start.taskId ? "已查到原任务，尚未继续执行。" : start.missing ?
          "暂未查到原任务，仍可能已受理。已保留原请求。" : "正在等待确认启动结果。核实只查询原任务。"}</p>
        <div className="flex flex-wrap gap-2">
          <Button disabled={busy} onClick={()=>void execute(start.verify)}>核实原任务</Button>
          {start.taskId && canWrite && spec.taskSupported &&
            <Button disabled={busy} onClick={()=>void execute(async signal=>showTask(await start.open(signal),signal))}>打开并继续原任务</Button>}
          {start.retry && <Button disabled={busy}
            onClick={()=>void execute(async signal=>showTask(await start.start(startIntent,signal),signal))}>重试原启动</Button>}
        </div>
        {!canWrite && <p>当前仅可核实原任务。</p>}
        {canWrite && startIntent.consent && (start.retry || start.taskId) && <p>继续或重试会沿用原授权，可能按实际用量扣点。</p>}
      </div>}
      {start.blocked && !initialImageTaskId && <p role="status">无法核实本机记录，已暂停新任务。</p>}
      {guided && canWrite && !request && !receipt && !startIntent && !start.blocked && <>
        {requestedCount === undefined && !recognizingTask && <form className="flex flex-wrap items-end gap-3" onSubmit={(event) => {
          event.preventDefault();
          const count = Number(goalCount);
          if (!busy && !(autoFill && spec.fixedTrialGoal && !spec.fixedTrialTaskKey) && Number.isInteger(count) && count >= 1 && count <= (autoFill ? spec.autonomousMaxImages ?? deliveryBatchMaxFiles : deliveryBatchMaxFiles)) prepareExisting(count);
        }}>
          <label className="grid max-w-40 gap-1 text-sm">图片张数
            <Input type="number" required min={1} max={autoFill ? spec.autonomousMaxImages ?? deliveryBatchMaxFiles : deliveryBatchMaxFiles} step={1} value={goalCount} onChange={(event) => setGoalCount(event.target.value)} disabled={busy || Boolean(autoFill && spec.fixedTrialGoal)} />
          </label>
          {spec.autonomousSupported && <label className="flex items-center gap-2 self-center text-sm">
            <input type="checkbox" checked={autoFill} onChange={(event) => {
              setAutoFill(event.target.checked);
              if (event.target.checked && spec.fixedTrialGoal && spec.autonomousMaxImages) {
                setGoalCount(String(spec.autonomousMaxImages));
                setBrief("");
              }
            }} disabled={busy} />
            {spec.planningContinuationTrial ? "沿用上次判断，只补缺图"
              : spec.existingFillTrial ? "检查原图，复用已有成图" : "检查原图，仅补缺图"}
          </label>}
          {autoFill && spec.autonomousSupported ? <>
            {spec.fixedTrialGoal ? <p className="text-sm">{spec.planningContinuationTrial
              ? "沿用上次对这款商品原图的判断，只补已确认的一个缺位。"
              : spec.existingFillTrial ? "指定图位缺图时使用这款商品的已有成图。"
                : "本次试用按已确认的图位整理，缺图时只补一张。"}</p> : <>
              <label className="grid grow gap-1 text-sm">{scopedSingleFill ? "要补的场景" : "图片要求（选填）"}
                <Input required={Boolean(scopedSingleFill)} maxLength={500} value={brief} onChange={(event) => setBrief(event.target.value)} disabled={busy} />
              </label>
              {spec.singleFillSupported && <label className="flex items-center gap-2 self-center text-sm">
                <input type="checkbox" checked={singleFill} onChange={(event) => setSingleFill(event.target.checked)} disabled={busy} />
                只补指定的一张
              </label>}
            </>}
          </> : <label className="grid gap-1 text-sm">整理哪些图片
            <Select value={basis} disabled={busy} onChange={(event) => setBasis(event.target.value as typeof basis)}>
              <option value="originals">按商品原图顺序</option>
              <option value="approved">使用已保存的成图</option>
            </Select>
          </label>}
          <Button type="submit" disabled={busy || Boolean(autoFill && spec.fixedTrialGoal && !spec.fixedTrialTaskKey) || !goalCount || Boolean(scopedSingleFill && !brief.trim())}>{autoFill && spec.autonomousSupported ? (spec.planningContinuationTrial ? "授权补图" : "授权并准备图片") : "同意并准备已有图片"}</Button>
          <Button type="button" variant="ghost" disabled={busy}
            onClick={() => onGeneration([], "whole-set")}>整套重做图片</Button>
          <p className="w-full text-sm text-muted-foreground">{autoFill && spec.autonomousSupported
            ? spec.planningContinuationTrial
              ? "本次只按补图的实际用量扣点。原图与补图一起审核。"
              : spec.existingFillTrial ? "需要检查原图时按实际用量扣点。原图与已有成图一起审核。"
                : "优先复用符合要求的原图。需要检查或补图时按实际用量扣点，完成后一起审核。"
            : "仅整理当前商品的已有图片，沿用现有画面，不生成图片或扣 AI 点。"}</p>
        </form>}
        {requestedCount !== undefined && !autonomous && !reviewPending && !reviewChanged && <p role="status" className="text-sm">
          目标 {requestedCount} 张，{reviewedCount} 张可审核。{partialReview && (reviewedCount > 0
            ? "可以先审核并下载现有图片。其余图片尚未准备好。"
            : draft.length === 0 ? "当前没有符合这个选择的图片。" : "已有素材的预览还未完成。")}
        </p>}
        <div className="flex flex-wrap gap-2">
          {(!initialImageTaskId || autonomous?.progress === "attention" || autonomous?.progress === "generating") &&
            <Button variant="ghost" disabled={busy || reviewPending} onClick={switchToManual}>手动选图</Button>}
          {requestedCount !== undefined && !initialImageTaskId && !reviewPending && <Button variant="ghost" disabled={busy} onClick={() => {
            clearPreview();
            setImageTaskId(undefined);
            setAutonomous(undefined);
            setRequestedCount(undefined);
            setBatchDraft([]);
            setError("");
          }}>调整交付要求</Button>}
        </div>
      </>}
      {!guided && canWrite && !request && !receipt && (spec.batchSpec || batch) && (
        <div className="flex flex-wrap items-center gap-2">
          <Button variant="outline" disabled={busy} onClick={changeMode}>{batch ? "使用三图模板" : "自选图片"}</Button>
          {batch && <>
            <Button variant="outline" disabled={!editable || draft.length >= deliveryBatchMaxFiles} onClick={() => {
              const row = blankSlot(nextSlot.current++);
              editDraft((current) => [...current, row]);
            }}>添加图片</Button>
            <p className="text-sm text-muted-foreground">已选 {selection.length} 张，最多 {deliveryBatchMaxFiles} 张</p>
          </>}
        </div>
      )}
      {autonomous && !reviewRecorded && !receipt && <div className="space-y-3">
        <p role="status" className="text-sm">{autonomous.progress === "planning" ? "正在检查原图和本次用量。" :
          autonomous.progress === "generating" ? "正在准备缺少的图片。" : `目标 ${autonomous.plan.requested} 张，${reviewedCount} 张可审核。`}</p>
        {autonomous.needsAttention?.map((message, index) => <p key={message + index} className="text-sm text-muted-foreground">{message}</p>)}
        {canWrite && spec.taskSupported && imageTaskId && autonomous.progress === "retry_ready" &&
          <Button disabled={busy} onClick={() => advanceAutonomous(imageTaskId, true)}>继续检查原图</Button>}
        {canWrite && spec.taskSupported && error && imageTaskId && (autonomous.progress === "planning" || autonomous.progress === "generating") &&
          <Button variant="outline" disabled={busy} onClick={() => advanceAutonomous(imageTaskId)}>继续执行原任务</Button>}
        <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
          {previews.map((preview, index) => {
            const material = autonomous.plan.slots[index]?.material;
            const original = material && "sourceId" in material
              ? materials.find((item) => "sourceId" in item.material && item.material.sourceId === material.sourceId) : undefined;
            const label = material && "existingTaskId" in material ? "已有成图" : material && "candidate" in material ? "补图" : "原图";
            return <figure key={preview.digest} className="space-y-2 rounded-md border p-3">
              <figcaption className="text-sm font-medium">第 {index + 1} 张 · {label}</figcaption>
              <div className={original ? "grid grid-cols-2 gap-2" : ""}>
                {original && <Image src={original.url} alt={`第 ${index + 1} 张原素材`} width={160} height={160} unoptimized className="aspect-square w-full object-contain" />}
                <Image src={preview.url} alt={`第 ${index + 1} 张交付预览`} width={160} height={160} unoptimized className="aspect-square w-full object-contain" />
              </div>
            </figure>;
          })}
        </div>
        {autonomous.progress === "ready" && canWrite && reviewedCount === autonomous.plan.requested &&
          <Button disabled={busy} onClick={confirm}>审核通过并准备下载</Button>}
      </div>}
      {awaiting && broken && <p role="status" className="text-sm">原图暂时无法显示，请刷新后核实。仍可查询原保存结果。</p>}
      {awaiting && <p className="text-sm">原确认共 {draft.length} 张，按提交顺序显示。{materialsMissing && "无法核实原素材，请保留原确认并查询保存结果。"}</p>}
      {!autonomous && (awaiting || (canWrite && !receipt && (!guided || requestedCount !== undefined))) && <div className="grid gap-4 lg:grid-cols-3">
        {draft.map((row, index) => {
          const name = names[index];
          const chosen = materials.find((item) => item.id === row.material);
          return <fieldset key={row.id} disabled={!editable} className="min-w-0 space-y-2 rounded-md border p-3">
            <legend className="px-1 text-sm font-medium">{name}</legend>
            {!guided && <label className="block text-sm">素材
              <Select value={row.material} onChange={(e) => {
                const option = materials.find((item) => item.id === e.target.value);
                update(index, { material: e.target.value, operation: option?.width === spec.width && option.height === spec.height ? "direct" : "pad",
                  x: "0", y: "0", side: option?.width && option.height ? String(Math.min(option.width, option.height)) : "", task: "" });
              }}>
                <option value="">{request ? "原素材不可用" : "选择素材"}</option>
                {materials.map((item) => <option key={item.id} value={item.id}>{item.label}</option>)}
                {!batch && !initialImageTaskId && <option value="generate">生成图片</option>}
              </Select>
            </label>}
            {!guided && row.material === "generate" && <label className="block text-sm">要生成的画面
              <Select value={row.task} onChange={(e) => update(index, { task: e.target.value })}>
                <option value="">选择模板中的画面</option>
                {tasks.map((task) => <option key={task.id} value={task.id}>{task.label}</option>)}
              </Select>
            </label>}
            {chosen && <>
              {!guided && <label className="block text-sm">处理方式
                <Select value={row.operation} onChange={(e) => update(index, { operation: e.target.value as SlotDraft["operation"] })}>
                  <option value="direct">直接使用</option><option value="pad">保留整张，补边</option><option value="crop">裁切</option>
                </Select>
              </label>}
              {!guided && row.operation === "crop" && <div className="grid grid-cols-3 gap-2">
                {([["x", "左侧"], ["y", "上方"], ["side", "裁切边长"]] as const).map(([field, label]) =>
                  <label key={field} className="text-xs">{label}
                    <Input type="number" inputMode="numeric" min={field === "side" ? spec.width : 0} max={4096} value={row[field]} onChange={(e) => update(index, { [field]: e.target.value })}/>
                  </label>)}
              </div>}
              <div className={previews[index] ? "grid grid-cols-2 gap-2" : ""}>
                <figure>
                  <Image key={originalKeys[index]} src={chosen.url} alt={name + "原素材"}
                    onLoad={awaiting ? ()=>recordImage(index,true) : undefined}
                    onError={awaiting ? ()=>recordImage(index,false) : undefined} width={128} height={128} unoptimized className="aspect-square w-full max-w-36 object-contain" />
                  <figcaption className="text-xs text-muted-foreground">原素材</figcaption>
                </figure>
                {previews[index] && <figure>
                  <Image src={previews[index].url} alt={name + "交付预览"} width={128} height={128} unoptimized className="aspect-square w-full object-contain" />
                  <figcaption className="text-xs text-muted-foreground">交付预览 · {Math.ceil(previews[index].bytes / 1024)} KiB</figcaption>
                </figure>}
              </div>
            </>}
            {!guided && batch && !request && <div className="flex flex-wrap gap-1">
              <Button variant="outline" size="sm" aria-label={`上移第 ${index + 1} 张`} disabled={index === 0} onClick={() => move(index, index - 1)}>上移</Button>
              <Button variant="outline" size="sm" aria-label={`下移第 ${index + 1} 张`} disabled={index === draft.length - 1} onClick={() => move(index, index + 1)}>下移</Button>
              <Button variant="ghost" size="sm" aria-label={`移除第 ${index + 1} 张`} disabled={draft.length === 1} onClick={() => editDraft((current) => current.filter((item) => item.id !== row.id))}>移除</Button>
            </div>}
          </fieldset>;
        })}
      </div>}
      {imageTaskId && !initialImageTaskId && <Link className="text-sm text-primary underline" href={`/workbench/ai/tasks/${imageTaskId}`}>在任务中心查看</Link>}
      {recognizingTask && error && <Button variant="outline" disabled={busy} onClick={() => {
        if (imageTaskId) void execute(async (signal) => showTask(await readDeliveryTask(scope, imageTaskId, source, signal), signal));
      }}>重新读取本次任务</Button>}
      {error && autonomous && imageTaskId && autonomous.progress !== "planning" && autonomous.progress !== "generating" &&
        <Button variant="outline" disabled={busy} onClick={() => void execute(async (signal) =>
          showTask(await readDeliveryTask(scope, imageTaskId, source, signal), signal))}>重新读取审核预览</Button>}
      {reviewChanged && <p role="status" className="text-sm">原图已经变化，无法用本次审核准备文件。请回到商品资料重新准备图片。</p>}
      {reviewPending && imageTaskId && <div className="space-y-2">
        <p role="status" className="text-sm">这次审核的文件准备结果待核实。</p>
        <Button variant="outline" disabled={busy} onClick={() => void execute(async (signal) =>
          showTask(await readDeliveryTask(scope, imageTaskId, source, signal), signal))}>核实原审核</Button>
        {canWrite && reviewRecorded && <Button disabled={busy} onClick={() => void execute(async (signal) =>
          showTask(await confirmDeliveryTask(scope, imageTaskId, source, signal), signal))}>继续准备原文件</Button>}
      </div>}
      {(request || receipt) && <p className="text-sm text-muted-foreground break-all">确认编号 {receipt?.actionId ?? request?.actionId}</p>}
      {!request && !receipt && (!initialImageTaskId || manual) && <details className="text-sm">
        <summary className="cursor-pointer">按确认编号找回文件</summary>
        <div className="mt-2 flex flex-wrap items-end gap-2">
          <label className="grow">确认编号<Input autoComplete="off" value={lookupID} onChange={(event) => setLookupID(event.target.value)} /></label>
          <Button variant="outline" disabled={busy || lookupID.trim().length !== 36} onClick={findConfirmed}>查找文件</Button>
        </div>
      </details>}
      {receipt?.state === "ready" && <p role="status" className="text-sm">{deliveredImages}已保存，可以下载。</p>}
      {receipt?.state === "quota_rejected" && <p role="status" className="text-sm">企业剩余空间不足。容量足够后可重新确认。</p>}
      {receipt?.state === "closed" && <p role="status" className="text-sm">已取消这次确认。</p>}
      {(awaiting || receipt?.state === "pending" || receipt?.state === "closing") && <p role="status" className="text-sm">这次确认的结果待核实。</p>}
      <div className="flex flex-wrap gap-2">
        {!request && !receipt && canWrite && guided && !autonomous && !reviewPending && !reviewChanged && requestedCount !== undefined && completeSelection && (
          reviewedCount === draft.length
            ? <Button disabled={!editable} onClick={confirm}>{partialReview ? `确认仅交付这 ${reviewedCount} 张` : "确认并准备下载"}</Button>
            : <Button disabled={busy} onClick={prepare}>继续准备预览</Button>
        )}
        {!request && !receipt && canWrite && !guided && (missing.length
          ? <Button disabled={busy || (tasks.length > 0 && !generationReady)} onClick={() => onGeneration(generationReady ? selectedTasks : [])}>{tasks.length ? "继续准备所选画面" : "选择生成模板"}</Button>
          : completeSelection && previews.length === draft.length
            ? <Button disabled={!editable} onClick={confirm}>确认交付文件</Button>
            : <Button disabled={!editable || !completeSelection} onClick={prepare}>准备所选图片</Button>)}
        {awaiting && <>
          <Button variant="outline" disabled={busy} onClick={() => void execute(async signal => {
            const data=await readDelivery(scope,awaiting,signal);
            signal.throwIfAborted();
            setReceipt(checkedReceipt(storageKey,awaiting,data));
          })}>核实保存结果</Button>
          {canWrite && !materialsMissing && (!batch || spec.batchSpec) && <Button disabled={busy || !visible} onClick={()=>submitManual(awaiting,"repeat")}>继续原确认</Button>}
          {canWrite && receipt && <Button variant="outline" disabled={busy} onClick={()=>submitManual(awaiting,"close")}>取消这次确认</Button>}
        </>}
        {receipt?.state === "ready" && <Button disabled={busy} onClick={download}>下载{batchReceipt ? " " : ""}{deliveredImages}</Button>}
        {receipt && !awaiting && (!initialImageTaskId || manual) && <Button variant="outline" disabled={busy} onClick={startAgain}>{canWrite ? "返回选材" : "返回查找"}</Button>}
        {initialImageTaskId && manual && <Button variant="outline" disabled={busy} onClick={returnToImageTask}>返回原补图任务</Button>}
        {busy && <span role="status" className="self-center text-sm text-muted-foreground">正在处理图片…</span>}
      </div>
    </section>
  );
}
