"use client";

import {useState,type ReactNode} from "react";
import {Button} from "@/components/ui/button";
import type {GalleryRole} from "@/lib/contracts/chat-gallery";
import {galleryReviewGuide,type GallerySubjectFamily} from "./chat-gallery-review";

export function GalleryReviewPanel({role,family,canCorrect,onCorrect,origin}:{role:GalleryRole;family?:GallerySubjectFamily;canCorrect:boolean;onCorrect:()=>void;origin?:ReactNode}) {
  const [key,setKey]=useState("");
  const guide=galleryReviewGuide(family,role);
  const problem=guide.reasons.find(r=>r.key===key);
  return <details className="border-t pt-2">
    <summary className="min-h-11 cursor-pointer py-2 font-medium focus-visible:outline-ring">核对这张图</summary>
    <ul className="space-y-1 text-sm text-muted-foreground">
      <li>{guide.subject}</li>
      <li>{guide.purpose}</li>
    </ul>
    <label className="mt-3 block space-y-1 text-sm">
      <span>发现了什么问题？</span>
      <select className="min-h-11 w-full rounded-md border bg-background px-2 text-foreground" value={key} onChange={event=>setKey(event.target.value)}>
        <option value="">选择问题</option>
        <optgroup label="影响交付">{guide.reasons.filter(r=>r.level==="blocking").map(r=><option value={r.key} key={r.key}>{r.label}</option>)}</optgroup>
        <optgroup label="建议修改">{guide.reasons.filter(r=>r.level==="improvement").map(r=><option value={r.key} key={r.key}>{r.label}</option>)}</optgroup>
      </select>
    </label>
    {problem&&<p role="status" className="mt-2 text-sm leading-relaxed">{problem.next}</p>}
    {problem?.correction==="copy"&&canCorrect&&<Button type="button" variant="outline" className="mt-2 min-h-11" onClick={onCorrect}>只改这张的文字</Button>}
    {origin}
  </details>;
}
