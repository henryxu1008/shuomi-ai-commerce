
"use client";

import {useEffect,useRef,useState} from "react";
import {Button} from "@/components/ui/button";
import {readGalleryOrigin,type GalleryBinding} from "@/lib/api/chat-gallery";
import type {GalleryOrigin,GalleryReceipt,GalleryRole} from "@/lib/contracts/chat-gallery";

export function GalleryOriginControl({binding,receipt,role}:{binding:GalleryBinding;receipt:GalleryReceipt;role:GalleryRole}) {
  const [origin,setOrigin]=useState<GalleryOrigin>();
  const [busy,setBusy]=useState(false);
  const [failed,setFailed]=useState(false);
  const verify=useRef<AbortController|null>(null);
  useEffect(()=>()=>verify.current?.abort(),[]);
  async function read() {
    if(verify.current)return;
    const work=new AbortController();verify.current=work;
    setOrigin(undefined);setFailed(false);setBusy(true);
    try {
      const result=await readGalleryOrigin(binding,receipt.actionId,role,work.signal);
      if(work.signal.aborted)return;
      if(result.actionId!==receipt.actionId||result.basisDigest!==receipt.basisDigest||
        result.revision!==receipt.revision||result.role!==role){setFailed(true);return}
      setOrigin(result);
    }catch {
      if(!work.signal.aborted)setFailed(true);
    }finally{
      if(verify.current===work)verify.current=null;
      if(!work.signal.aborted)setBusy(false);
    }
  }
  return <div className="mt-2 space-y-1">
    <Button type="button" variant="ghost" className="min-h-11 px-0 text-sm" disabled={busy} onClick={()=>void read()}>
      {origin||failed?"重新核对来源":"查看图片来源"}
    </Button>
    <div role="status" className="text-sm leading-relaxed text-muted-foreground">
      {busy?"正在核对这张图的来源。":
        failed?"暂时无法核对来源。":
        origin?.kind==="unavailable"?"当前无法核对原任务；已保存版本仍可单独查看。":
        origin?.kind==="original"?("这张图用的是商品第 "+origin.sourceVersion+" 版的原图。"):
        origin?.kind==="original_crop"?("这张图裁自商品第 "+origin.sourceVersion+" 版的原图。"):
        origin?.kind==="generated_candidate"?("这张图来自原任务第 "+origin.attempt+" 次尝试。依据是商品第 "+origin.sourceVersion+" 版资料。这不是商品采用或上架回执。"):null}
    </div>
  </div>;
}
