"use client";

import {useState} from "react";
import {useWorkbenchContext} from "@/components/providers/workbench-context-provider";
import {Button} from "@/components/ui/button";
import type {SupplyIntent, SupplyScope} from "@/lib/api/supply-chain";
import {listingInventorySelectionSchema, type SupplySourceDetail} from "@/lib/contracts/supply-chain";
import {SourceImageSelection, type SourceImageRole} from "./source-image-selection";
import {useListingCommand} from "./use-listing-command";

const uploadedImageRoles = ["main", "gallery"] as const;

export function UploadedOriginalsControl({scope, source, version, applyReceiptId, available, disabled, onAdopted}: {
  scope: SupplyScope;
  source: SupplySourceDetail;
  version: string;
  applyReceiptId?: string;
  available: boolean;
  disabled: boolean;
  onAdopted: () => void;
}) {
  const context = useWorkbenchContext();
  const [selected, setSelected] = useState<Record<string, SourceImageRole>>({});
  const original = source.source.source;
  const selection = listingInventorySelectionSchema.safeParse({
    itemId: source.source.id,
    originalPublicationId: original.publicationId,
    originalSnapshotVersion: original.version,
    effectiveCatalogVersion: version,
    ...(applyReceiptId ? {applyReceiptId} : {}),
    targetPlatform: "product",
  });
  const images = source.images.filter(image => image.uploaded);
  const canManage = !context.isLoading && !context.isSwitching && !context.error && !context.blockingError &&
    !context.selectionRequired && context.user?.id === scope.userId && context.effectiveOrganization?.id === scope.organizationId &&
    context.permissions.includes("workbench.supply.manage");

  function matches(intent: SupplyIntent | undefined) {
    if (intent?.route !== "approve" || intent.userId !== scope.userId || intent.organizationId !== scope.organizationId) return false;
    const body = intent.command as {uploadedOriginals?: boolean; selection?: unknown};
    const stored = listingInventorySelectionSchema.safeParse(body.selection);
    return body.uploadedOriginals === true && stored.success && stored.data.targetPlatform === "product" &&
      stored.data.itemId === source.source.id && stored.data.originalPublicationId === original.publicationId &&
      stored.data.originalSnapshotVersion === original.version;
  }

  function refreshSelection(intent: SupplyIntent) {
    if (matches(intent)) {
      setSelected({});
      onAdopted();
    }
  }
  const command = useListingCommand(scope, (_receipt, intent) => refreshSelection(intent), refreshSelection);
  const pending = command.pending ?? undefined;
  const ownPending = matches(pending);
  if (!canManage) return null;
  if (!ownPending && command.error === "UPLOADED_ORIGINALS_CHANGED") {
    return <p role="alert" className="text-sm text-destructive">
      这次确认未采用图片。请重新打开刊登资料查看最新版本和图库。
    </p>;
  }
  if (!selection.success || (!ownPending && (!available || images.length === 0))) return null;
  const locked = disabled || command.busy || !!pending || !command.ready;
  const choices = images.flatMap(image => selected[image.id] ? [{id: image.id, role: selected[image.id]}] : []);
  const pendingChoices = ownPending
    ? Object.fromEntries((pending!.command as {images: {id: string; role: SourceImageRole}[]}).images.map(image => [image.id, image.role]))
    : selected;

  return <section aria-label="采用已上传原图" className="space-y-3">
    <h3 className="font-medium">采用已上传原图</h3>
    <p className="text-sm text-muted-foreground">确认后，可在下方选择刊登图片和规格配图。</p>
    <SourceImageSelection images={images} selected={pendingChoices} disabled={locked} onChange={setSelected} allowedRoles={uploadedImageRoles}/>
    {ownPending ? <div className="space-y-2" role="status">
      <p>图片采用结果待核实。</p>
      <Button type="button" variant="outline" disabled={command.busy || command.foreign || !command.ready} onClick={command.verify}>核实原确认</Button>
    </div> : <Button type="button" variant="outline" disabled={locked || choices.length === 0 || choices.length > 40}
      onClick={() => command.execute("approve", {selection: selection.data, images: choices, approved: [], uploadedOriginals: true})}>
      确认采用所选图片
    </Button>}
    {command.error ? <p role="alert" className="text-sm text-destructive">{
      ownPending ? "暂时无法核实。请保留原确认。" : "未能采用所选图片，请核对图片后再试。"
    }</p> : null}
  </section>;
}
