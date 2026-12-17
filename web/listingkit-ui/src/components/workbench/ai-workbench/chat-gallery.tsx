"use client";

import Image from "next/image";
import {useState} from "react";
import type {SavedScene} from "@/lib/contracts/ai-workbench";
import type {ImageSetRun} from "@/lib/contracts/product-image-set";

type Gallery=NonNullable<SavedScene["gallery"]>;
type Decision=Gallery["shots"][number]["decision"];
const decisions:Record<Decision,string>={covered:"沿用",recommend:"建议生成",photograph:"需要实拍",unsure:"待核实",unnecessary:"可省略"};
const storyboardRole={main:"主图",scene:"使用场景",benefits:"卖点说明",detail:"材质或结构特写",specifications:"规格"};
const storyboardAction={reuse:"沿用原图",pad:"用原图调整留白",crop:"用原图裁切",offer_generation:"待确认后补图",layout_facts:"用已确认的资料排版",missing:"暂不出图"};
const families={apparel:"鞋服",storage:"家居收纳",accessory:"小配件",generic:"通用商品"};
const labels:Record<string,string>={product_identity:"白底主图",usage_scene:"使用场景",structure:"外观结构",detail_closeup:"材质微距",product_overview:"画册首屏",key_benefits:"卖点特写"};

export function ShotList({shots}:{shots:{decision:Decision;purpose:string;value:string;source?:number}[]}){
 const check=shots.filter(s=>s.decision==="photograph"||s.decision==="unsure");
 return <>
  {check.map(s=><p key={s.purpose} className="text-xs">{decisions[s.decision]} · {labels[s.purpose]}　{s.value}</p>)}
  <details className="text-xs leading-relaxed">
   <summary className="cursor-pointer text-muted-foreground">查看逐图建议与依据</summary>
   <ul className="mt-1 divide-y">{shots.map(s=><li className="space-y-0.5 py-2" key={s.purpose}>
    <span className="font-medium">{labels[s.purpose]} · {decisions[s.decision]}{s.source&&s.source>0?" · 图 "+s.source:""}</span>
    <p className="break-words text-muted-foreground">{s.value}</p>
   </li>)}</ul>
  </details>
 </>;
}

export function GalleryPlan({gallery,showOriginals=true}:{gallery:Gallery;showOriginals?:boolean}){
 const purposeFor=(url:string)=>gallery.shots.find(s=>s.decision==="covered"&&s.image===url)?.purpose;
 const missing=gallery.shots.filter(s=>s.decision==="recommend");
 return <div className="grid gap-2">
  <h4 className="font-medium">商品套图 <span className="text-xs font-normal text-muted-foreground">· 保留 {gallery.originals.length} 张原图</span></h4>
  {showOriginals&&<div className="flex flex-wrap gap-2">{gallery.originals.map((url,i)=>
   <figure key={url} className="w-[4.75rem]">
    <Image alt={"商品原图 "+(i+1)} src={"/api/image-proxy?url="+encodeURIComponent(url)} unoptimized width={120} height={120} className="aspect-square w-full rounded-lg bg-white object-contain"/>
    <figcaption className="mt-1 text-center text-xs text-muted-foreground">{labels[purposeFor(url)??""]??"原图 "+(i+1)}</figcaption>
   </figure>)}</div>}
  {gallery.storyboard?<div aria-label="按商品编排" className="space-y-2 text-xs">
   <p className="text-sm">按{families[gallery.storyboard.family]}编排。{missing.length?("建议确认后补 "+missing.length+" 张。"):"不需要生成新图。"}</p>
   <ul className="divide-y">{gallery.storyboard.slots.map(slot=><li key={slot.role} className="grid gap-1 py-2">
    <span className="font-medium">{storyboardRole[slot.role]} · {storyboardAction[slot.action]}</span>
    {slot.action==="missing"&&<p className="text-muted-foreground">{slot.role==="specifications"?"补充并确认相关商品规格。":slot.role==="detail"?"套图里可以确认已保存的近拍，没有就先省略。":"需要能看清对应细节的商品原图。"}</p>}
    {showOriginals&&slot.action==="layout_facts"&&slot.facts?.length?<p className="text-muted-foreground">{slot.facts.map(f=>f.label+" "+f.value).join(" · ")}</p>:null}
   </li>)}</ul>
  </div>:missing.length?<div><p>建议补 {missing.length} 张 · {missing.map(s=>labels[s.purpose]).join("、")}</p>
   <p className="mt-1 text-xs leading-relaxed text-muted-foreground">先看{labels[missing[0].purpose]}。{missing[0].value}</p></div>:<p>当前无需生成新图。</p>}
  {!gallery.storyboard&&<ShotList shots={gallery.shots.map(s=>({...s,source:gallery.originals.indexOf(s.image??"")+1}))}/>}
 </div>;
}


export function GalleryResults({run,gallery}:{run: ImageSetRun;gallery: Gallery}){
 const frames = run.slots.flatMap(slot => {
  const [candidate] = slot.candidates;
  const shot = gallery.shots.find(s => s.purpose === slot.slotId && s.decision === "recommend");
  const name = labels[slot.slotId];
  if (!name || slot.status !== "accepted" || !candidate || slot.candidates.length !== 1 ||
      !shot?.image || !gallery.originals.includes(shot.image)) return [];
  return [{
   key: `${run.runId}:${run.planRevision}:${slot.slotId}:${slot.attempt}:${candidate.assetId}`,
   name, source: shot.image, url: candidate.url,
  }];
 });
 if (!frames.length) return null;
 return <GalleryPreview key={run.runId} frames={frames}/>;
}

type PreviewFrame = {key: string; name: string; source: string; url: string};

function GalleryPreview({frames}:{frames: PreviewFrame[]}){
 const [selected,setSelected] = useState(frames[0].key);
 const active = frames.find(frame => frame.key === selected) ?? frames[0];
 return <div role="group" aria-label="逐张核对生成图片" className="grid min-w-0 gap-3">
  {frames.length > 1 && <ul className="grid grid-cols-3 gap-2 sm:grid-cols-4" aria-label="生成图片">
   {frames.map(frame => <li key={frame.key} className="min-w-0">
    <button type="button" aria-pressed={frame.key === active.key} aria-label={`查看${frame.name}`}
     className={"grid min-h-11 w-full min-w-0 gap-1 rounded-lg border p-1.5 text-center text-xs focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring "+
       (frame.key === active.key ? "border-primary bg-primary/5 text-primary" : "border-transparent text-muted-foreground hover:bg-muted")}
     onClick={() => setSelected(frame.key)}>
     <Image unoptimized src={frame.url} alt="" width={120} height={120} className="aspect-square w-full rounded-md bg-white object-contain"/>
     <span className="break-words">{frame.name}</span>
    </button>
   </li>)}
  </ul>}
  <div className="grid grid-cols-2 gap-2 text-center text-xs text-muted-foreground sm:gap-3" key={active.key}>
   <figure className="min-w-0">
    <Image alt="参考原图" src={"/api/image-proxy?url="+encodeURIComponent(active.source)} unoptimized width={400} height={400}
     className="mb-1 aspect-square w-full rounded-lg bg-white object-contain"/>
    <figcaption>参考原图</figcaption>
   </figure>
   <figure className="min-w-0">
    <Image unoptimized alt={`生成的${active.name}`} width={400} height={400} src={active.url}
     className="mb-1 aspect-square w-full rounded-lg bg-white object-contain"/>
    <figcaption>{active.name} · 待核对</figcaption>
   </figure>
  </div>
 </div>;
}
