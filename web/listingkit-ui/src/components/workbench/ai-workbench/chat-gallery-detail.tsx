"use client";

import Image from "next/image";
import { ZoomIn, ZoomOut } from "lucide-react";
import { useLayoutEffect, useRef, useState, type MouseEvent, type ReactNode } from "react";
import { ResourceDialog } from "../resources/resource-dialog";

type Photo = { src: string; label: string };

// Each photo has its own framing. A point on a generated image does not
// necessarily correspond to the same part of the original.
function DetailPhoto({ photo, compare }: { photo: Photo; compare: boolean }) {
  const [failed, setFailed] = useState(false);
  const [point, setPoint] = useState<{ x: number; y: number }>();
  const viewport = useRef<HTMLDivElement>(null);

  useLayoutEffect(() => {
    const box = viewport.current;
    if (!box || !point) return;
    box.scrollLeft = box.scrollWidth * point.x - box.clientWidth / 2;
    box.scrollTop = box.scrollHeight * point.y - box.clientHeight / 2;
  }, [point]);

  function toggle(event: MouseEvent<HTMLButtonElement>) {
    if (point) return setPoint(undefined);
    const rect = event.currentTarget.getBoundingClientRect();
    setPoint(event.detail && rect.width && rect.height
      ? { x: (event.clientX - rect.left) / rect.width, y: (event.clientY - rect.top) / rect.height }
      : { x: 0.5, y: 0.5 });
  }

  return <figure className="min-w-0 space-y-2">
    <figcaption className="flex items-center justify-between gap-2 text-sm">
      <strong>{photo.label}</strong>
      {!failed && <span className="inline-flex items-center gap-1 text-xs text-muted-foreground">
        {point ? <ZoomOut aria-hidden className="size-4"/> : <ZoomIn aria-hidden className="size-4"/>}
        {point ? "原始尺寸 · 点图还原" : "点选细节放大"}
      </span>}
    </figcaption>
    {failed ? <p role="alert" className="rounded-lg bg-muted p-4 text-sm">{photo.label}暂时无法显示，请关闭后重新查看。</p> :
      <div ref={viewport} className={"flex overflow-auto overscroll-contain rounded-lg bg-muted/50 " +
        (compare ? "h-[28dvh] md:h-[58dvh]" : "h-[62dvh]")}>
        <button type="button" aria-label={photo.label + " · 原始尺寸"} aria-pressed={!!point} onClick={toggle}
          className={"m-auto block shrink-0 focus-visible:outline-2 focus-visible:-outline-offset-2 " +
            (point ? "cursor-zoom-out" : "max-h-full max-w-full cursor-zoom-in")}>
          <Image unoptimized loading="eager" src={photo.src} alt={photo.label} width={1024} height={1024}
            onError={() => setFailed(true)} draggable={false}
            className={"block size-auto object-contain " + (point ? "max-w-none" :
              compare ? "max-h-[28dvh] max-w-full md:max-h-[58dvh]" : "max-h-[62dvh] max-w-full")}/>
        </button>
      </div>}
  </figure>;
}

export function GalleryDetail({ label, original, candidate, children, className }: {
  label: string; original: Photo; candidate?: Photo; children: ReactNode; className: string;
}) {
  const [open, setOpen] = useState(false);
  const trigger = useRef<HTMLButtonElement>(null);
  return <>
    <button ref={trigger} type="button" aria-label={label} aria-haspopup="dialog" className={className}
      onClick={() => setOpen(true)}>{children}</button>
    {open && <ResourceDialog title={candidate ? label : original.label + " · 查看细节"} returnFocusRef={trigger} dismissOnBackdrop
      className={candidate ? "w-[min(1100px,calc(100vw-32px))]!" : "w-[min(850px,calc(100vw-32px))]!"}
      onClose={() => setOpen(false)}>
      <div className={candidate ? "grid gap-4 md:grid-cols-2" : ""}>
        <DetailPhoto photo={original} compare={!!candidate}/>
        {candidate && <DetailPhoto photo={candidate} compare/>}
      </div>
      <p className="text-xs leading-relaxed text-muted-foreground">
        {candidate ? "分别点选两张图的同一处，核对小字、图案和纹理。实物细节以原图为准。" : "查看原图不会重绘商品。看不清的细节建议补拍。"}
      </p>
    </ResourceDialog>}
  </>;
}
