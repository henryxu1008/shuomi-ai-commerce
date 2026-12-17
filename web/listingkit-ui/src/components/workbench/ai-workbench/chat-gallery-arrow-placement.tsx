"use client";

import {useEffect,useRef} from "react";
import {galleryCanvasSide,type GalleryCopy,type GalleryPhotoFrame} from "@/lib/contracts/chat-gallery";

type Point={x:number;y:number};
type Lines=NonNullable<GalleryCopy["lines"]>;
const toAnchor=(offset:number,length:number)=>Math.max(50,Math.min(950,Math.round(offset*1000/length)));

export function galleryAnchorAt(frame:GalleryPhotoFrame,point:Point):Point|undefined {
  const x=point.x-frame.x,y=point.y-frame.y;
  if(!(x>=0&&x<frame.width&&y>=0&&y<frame.height))return undefined;
  return {x:toAnchor(x,frame.width),y:toAnchor(y,frame.height)};
}

export function galleryArrowTip(frame:GalleryPhotoFrame,anchor:Point):Point {
  // The renderer truncates positive pixel coordinates after mapping.
  return {x:frame.x+Math.floor(frame.width*anchor.x/1000),y:frame.y+Math.floor(frame.height*anchor.y/1000)};
}

export function GalleryArrowPlacement({url,frame,lines,active,busy,onSelect,onMove,onKeyboard}:{
  url:string;frame:GalleryPhotoFrame;lines:Lines;active:number;busy:boolean;
  onSelect:(line:number)=>void;onMove:(point:Point)=>void;onKeyboard:()=>void;
}) {
  const region=useRef<HTMLDivElement>(null);
  useEffect(()=>{region.current?.scrollIntoView({block:"nearest"});},[]);
  const tips=lines.map(line=>galleryArrowTip(frame,{x:line.x??500,y:line.y??500}));
  const close=tips.length===2&&Math.hypot(tips[1].x-tips[0].x,tips[1].y-tips[0].y)<42;
  return <div ref={region} className="min-w-0 space-y-2 rounded-md border bg-card p-2">
    <p className="text-sm font-medium">点照片放置箭头</p>
    <div className="flex flex-wrap gap-2">
      {lines.map((line,index)=><button key={index} type="button" aria-pressed={active===index} disabled={busy}
        className="min-h-11 max-w-full break-words rounded-md border px-3 text-left text-xs aria-pressed:border-primary aria-pressed:bg-primary/10"
        onClick={()=>onSelect(index)}>
        {index+1}. {line.text}
      </button>)}
    </div>
    <button type="button" aria-label={"点照片放置卖点 "+(active+1)+" 的箭头"} disabled={busy}
      className="relative block w-full cursor-crosshair overflow-hidden rounded border text-primary focus-visible:outline-2"
      onClick={event=>{
        if(!event.detail){onKeyboard();return}
        // Use the image itself, not the button border or the enclosing card.
        const box=event.currentTarget.querySelector("img")?.getBoundingClientRect();
        if(!box?.width||!box.height)return;
        const anchor=galleryAnchorAt(frame,{x:(event.clientX-box.left)*galleryCanvasSide/box.width,
          y:(event.clientY-box.top)*galleryCanvasSide/box.height});
        if(anchor)onMove(anchor);
      }}>
      {/* Verified, private object URL; the square PNG is displayed without cropping. */}
      {/* eslint-disable-next-line @next/next/no-img-element */}
      <img alt="" draggable={false} src={url} className="block aspect-square w-full"/>
      <span aria-hidden="true" className="pointer-events-none absolute inset-0">
        {tips.map(({x,y},index)=><span key={index}
          style={{left:x*100/galleryCanvasSide+"%",top:y*100/galleryCanvasSide+"%"}}
          className={"absolute grid size-5 -translate-x-1/2 -translate-y-1/2 place-items-center rounded-full border-2 border-foreground bg-background text-[11px] font-bold leading-none text-foreground shadow-sm"+
            (active===index?" z-10 outline-2 outline-offset-1 outline-primary":"")}>{index+1}</span>)}
      </span>
    </button>
    {close&&<p role="status" className="text-xs text-muted-foreground">两个箭头靠得很近，可以分开一点。</p>}
  </div>;
}
