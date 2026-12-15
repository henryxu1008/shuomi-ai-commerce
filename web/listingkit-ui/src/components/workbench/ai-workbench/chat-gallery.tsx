import Image from "next/image";
import type {SavedScene} from "@/lib/contracts/ai-workbench";
import type {ImageSetRun} from "@/lib/contracts/product-image-set";

type Gallery=NonNullable<SavedScene["gallery"]>;
type Decision=Gallery["shots"][number]["decision"];
const decisions:Record<Decision,string>={covered:"沿用",recommend:"建议生成",photograph:"需要实拍",unsure:"待核实",unnecessary:"可省略"};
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

export function GalleryPlan({gallery}:{gallery:Gallery}){
 const purposeFor=(url:string)=>gallery.shots.find(s=>s.decision==="covered"&&s.image===url)?.purpose;
 const missing=gallery.shots.filter(s=>s.decision==="recommend");
 return <div className="grid gap-2">
  <h4 className="font-medium">商品套图 <span className="text-xs font-normal text-muted-foreground">· 保留 {gallery.originals.length} 张原图</span></h4>
  <div className="flex flex-wrap gap-2">{gallery.originals.map((url,i)=>
   <figure key={url} className="w-[4.75rem]">
    <Image alt={"商品原图 "+(i+1)} src={"/api/image-proxy?url="+encodeURIComponent(url)} unoptimized width={120} height={120} className="aspect-square w-full rounded-lg bg-white object-contain"/>
    <figcaption className="mt-1 text-center text-xs text-muted-foreground">{labels[purposeFor(url)??""]??"原图 "+(i+1)}</figcaption>
   </figure>)}</div>
  {missing.length?<div><p>建议补 {missing.length} 张 · {missing.map(s=>labels[s.purpose]).join("、")}</p>
   <p className="mt-1 text-xs leading-relaxed text-muted-foreground">先看{labels[missing[0].purpose]}。{missing[0].value}</p></div>:<p>当前无需生成新图。</p>}
  <ShotList shots={gallery.shots.map(s=>({...s,source:gallery.originals.indexOf(s.image??"")+1}))}/>
 </div>;
}

export function GalleryResults({run,gallery}:{run:ImageSetRun;gallery:Gallery}){
 return <>{run.slots.map(slot=>{
  const asset=slot.candidates[0],reference=gallery.shots.find(s=>s.purpose===slot.slotId)?.image;
  if(!asset||!reference||slot.status!=="accepted")return null;
  return <div className="grid grid-cols-2 gap-3 text-center text-xs text-muted-foreground" key={slot.slotId}>
    <figure><Image alt="参考原图" src={"/api/image-proxy?url="+encodeURIComponent(reference)} unoptimized width={400} height={400} className="mb-1 aspect-square w-full rounded-lg bg-white object-contain"/><figcaption>参考原图</figcaption></figure>
    <figure><Image unoptimized alt={"生成的"+labels[slot.slotId]} width={400} height={400} src={asset.url} className="mb-1 aspect-square w-full rounded-lg object-contain"/><figcaption>{labels[slot.slotId]} · 待核对</figcaption></figure>
   </div>;
 })}</>;
}
