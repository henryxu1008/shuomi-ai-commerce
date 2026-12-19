"use client";

import {ExpansionSummary,ShotList} from "./chat-gallery";
import Image from "next/image";
import {useMemo,useState} from "react";
import {Check,Pencil,Sparkles} from "lucide-react";
import {Button} from "@/components/ui/button";
import type {AIScope} from "@/lib/api/ai-workbench";
import {ChatOwnShopifyPreview} from "./chat-own-shopify-preview";
import type {OwnIntakeBody,OwnShopifyPreview} from "@/lib/contracts/ai-workbench";
import type {DraftCopy} from "@/lib/contracts/own-proposal";
import {openProposal,useChatProposal,type ProposalCard} from "../collections/chat-proposal";
import {mergeProposal} from "../collections/chat-proposal-model";
import {SourceImageUploader,type StagedPhotos} from "../collections/source-image-uploader";
import {specificationSignature} from "../collections/own-product-model";
import {ProductReply,type ProductReplySlot} from "./chat-product-reply";
import {ProductAnswer,variantName,withProductCodes,type Question} from "./chat-product-answer";
import {activeRows,emptyProduct,missingFields,showSummary,summaryFields,summarySave} from "./chat-product-notes";

export type ReviewedProduct={confirmation?:OwnShopifyPreview;images:string[];variants:{sku:string;price:string;currency:string;images:string[]}[];auto:boolean};
type Props={reply?:ProductReplySlot;canList?:boolean;canSubmit?:boolean;suggestedStoreId?:string;skipPics:boolean;setSkipPics:(v:boolean)=>void;recoverMedia?:boolean;scope:AIScope;message:string;proposal?:ProposalCard;busy:boolean;staged?:StagedPhotos;
 mediaKey:string;save:(body:OwnIntakeBody,reviewed?:ReviewedProduct)=>void};
type Product=DraftCopy["form"];
const reviewLabels={covered:"已有场景图",unnecessary:"无需补场景图",unsure:"场景图还需确认",photograph:"建议实拍场景图"};
const money=(v:string)=>Number(v).toLocaleString("en-US",{minimumFractionDigits:2,maximumFractionDigits:20,useGrouping:false});

// A store choice is context, never a request to read inventory or start a draft.
// This component lives only for one reviewable, unchanged card.
function ReviewActions({scope,message,member,path,revision,product,canSubmit,suggestedStoreId,proceed}:{
 scope:AIScope;message:string;member:string;path:string;revision:number;product:OwnIntakeBody;
 canSubmit:boolean;suggestedStoreId?:string;proceed:(selection:OwnShopifyPreview|"save")=>void;
}){
 const [listing,setListing]=useState(false);
 const [store,setStore]=useState(suggestedStoreId);
 const [location,setLocation]=useState<{store:string;hash:string}>();
 if(!listing||!canSubmit)return <div className="flex flex-wrap items-center gap-2">
  <Button type="button" onClick={()=>proceed("save")}>确认并保存到我的数据</Button>
  {canSubmit&&<Button type="button" variant="outline" onClick={()=>setListing(true)}>准备刊登</Button>}
 </div>;
 return <>
  <div className="flex justify-end">
   <Button type="button" size="sm" variant="ghost" onClick={()=>{
    setLocation(undefined);setStore(suggestedStoreId);setListing(false);
   }}>取消刊登预览</Button>
  </div>
  <ChatOwnShopifyPreview {...{scope,message,member,path,revision,product,location,setLocation}} storeId={store}
   choose={id=>{setLocation(undefined);setStore(id)}} disabled={false} confirm={proceed}/>
 </>;
}

export function ChatProductSummary({reply,canList,canSubmit,suggestedStoreId,skipPics,setSkipPics,scope,message,proposal,busy,recoverMedia,staged,mediaKey,save}:Props){
 const [opened]=useState(()=>openProposal(proposal,mediaKey));
 const [form,setForm]=useState(()=>opened?.copy?.form??emptyProduct());
 const [media,setMedia]=useState(()=>opened?.copy?.input.photos??[]);
 const [uploading,setUploading]=useState(false);
 const [choosing,setChoosing]=useState(false);
 const [answer,setAnswer]=useState("");
 const unsent=!!answer.trim();
 const [expanded,setExpanded]=useState(false);
 const [manual,setManual]=useState(false);
 const [edit,setEdit]=useState<Question>();
 const [error,setError]=useState("");
 const session=useChatProposal(scope,proposal,opened,form,media,uploading||busy,copy=>{
  setForm(copy.form);setMedia(copy.input.photos);setEdit(undefined);setChoosing(false);setError("");
 });
 const {draft,copy,locked,dirty,changed}=session;
 function evidence(value:{quote?:string;sources?:string[]}){
  return [value.quote,...(value.sources??[]).map(hash=>{
   const n=copy.input.photos.findIndex(p=>p.hash===hash);
   if(n>=0)return "原图 "+(n+1);
   const ref=copy.references.images?.findIndex(p=>p.sha256===hash)??-1;
   return ref>=0?"资料图 "+(ref+1):"来源待核实";
  })].filter(Boolean).join(" · ");
 }
 const result=draft.proposal?.result;
 const gallery=result?.gallery&&!changed?Object.entries(result.gallery).map(([purpose,g])=>({...g,purpose,source:copy.input.photos.findIndex(p=>p.hash===g.id)+1})):undefined;
 if(gallery){
  const info=result?.scene?{...result.scene,decision:"recommend" as const}:result?.sceneReview;
  if(info)gallery.push({...info,purpose:"usage_scene",source:copy.input.photos.findIndex(p=>p.hash===info.id)+1});
 }
 const scene=gallery?undefined:result?.scene;
 const assessment=!gallery&&!changed&&result?.sceneReview;
 const scenePhoto=scene&&copy.input.photos.find(p=>p.hash===scene.id);
 const adopted=!!draft.adopted?.length;
 const waiting=!!draft.request&&!result&&!draft.outcome;
 // Only preview the whole proposal on an untouched input. An edit made after
 // adoption can still have a proposal but no longer carries the adopted flag.
 const preview=useMemo(()=>{
  if(!draft.copy||!result||adopted||dirty||changed||!showSummary(draft))return;
  try{return mergeProposal(draft.copy,result,summaryFields(result))}catch{return null}
 },[draft,result,adopted,dirty,changed]);
 const product=preview||form;
 const suggestPictures=!gallery&&!changed&&!!(scenePhoto&&product.commonImages.includes(scenePhoto.url)||result?.gaps?.length);
 const rows=activeRows(product);
 const photos=product.images;
 const gaps=photos.filter(url=>!product.commonImages.includes(url)&&!rows.some(r=>r.images.includes(url)));
 const stale=form.mode==="multiple"&&(!form.rows.length||form.generated!==specificationSignature(form.specs));
 const entered=!!(form.title||form.brand||form.description||activeRows(form).length||form.attributes.length||form.mode==="multiple");
 const review=!!preview||adopted||entered||manual||!proposal;
 const editable=review&&!preview&&!waiting&&!session.conflict&&!session.check;
 const missing=missingFields(product);
 const question=editable&&photos.length&&!gaps.length&&!stale?(edit??missing[0]):undefined;
 const referenceCount=copy.references.images?.length??0;
 const showSources=expanded||!preview&&(!draft.copy||!!draft.referencesPending||!!staged||recoverMedia||!photos.length||uploading);
 const showNotes=showSources||!draft.copy?.input.notes&&!result&&!entered;
 const status=busy?"正在保存商品…":session.busy?unsent?"正在按你的补充更新商品…":"正在核对商品资料…":preview?"商品资料已整理，可继续修改":waiting?"正在整理商品资料":!review?photos.length?"已收到商品资料":"请先添加商品照片":
  missing.length||gaps.length||!photos.length?"再补充一点信息":"请确认商品资料";
 const generated=preview&&withProductCodes(preview,message);
 const ready=generated&&canList&&!!rows.length&&!!generated.commonImages.length&&!gaps.length&&
  !missingFields(generated).length&&!choosing&&!expanded&&!draft.referencesPending;
 const needs=[!product.title.trim()&&"商品名称",(!rows.length||rows.some(r=>!r.price||!r.currency))&&"售价和币种",
  (!rows.length||rows.some(r=>!r.stock))&&"库存（可选）"].filter(Boolean).join("、");
 const canReview=!!(ready&&proposal&&!locked&&!unsent);
 let productBody:OwnIntakeBody|undefined;
 if(canReview&&generated){
  try{productBody=summarySave({...copy,form:generated})}catch{/* Invalid values remain editable. */}
 }
 async function confirmProduct(selection:OwnShopifyPreview|"manual"|"save"){
  const confirmation=typeof selection==="string"?undefined:selection;
  if(confirmation&&(!canReview||!canSubmit||confirmation.revision!==draft.revision||confirmation.messageId!==message))return;
  if(unsent||locked||!ready||!generated||!preview||!result)return;
  setError("");
  try{
   const body=summarySave({...copy,form:generated});
   const checked=await session.adoptAndPrepare(summaryFields(result),preview,generated,body);
   if(!checked)return;
   reply?.close();
   if(selection==="save"){save(checked);return}
   setSkipPics(true);
   save(checked,{confirmation,images:checked.images.map(image=>image.url),auto:!!confirmation,variants:activeRows(generated).map(r=>({
    sku:r.sku,price:r.price,currency:r.currency,images:r.images
   }))});
  }catch(e){setError((e as Error).message)}
 }
 const label=(index:number)=>variantName(rows[index]);
 const photoLabel=(url:string)=>url===product.commonImages[0]?"主图":product.commonImages.includes(url)?"商品图":
  gaps.includes(url)?"待确认":rows.filter(r=>r.images.includes(url)).map(variantName).join("、");
 function apply(next:Product){setForm(next);setError("");setEdit(undefined)}
 function changePhoto(url:string,action:"remove"|"common"|"first"|"back"|"next",index?:number){
  if(locked||preview)return;
  const next=structuredClone(form);
  const i=next.images.indexOf(url);
  if(i<0)return;
  if(action==="remove"){
   next.images.splice(i,1);
   setMedia(prior=>prior.filter(p=>p.url!==url));
  }
  if(action==="back"||action==="next"||action==="first"){
   const to=action==="first"?0:i+(action==="back"?-1:1);
   next.images.splice(i,1);next.images.splice(to,0,url);
  }
  if(index!==undefined||action==="common"||action==="remove"||action==="first"){
   for(const r of [next.single,...next.rows])r.images=r.images.filter(u=>u!==url);
   if(index!==undefined)activeRows(next)[index].images.push(url);
   if((action==="common"&&index===undefined)||action==="first")next.commonImages.push(url);
  }
  next.commonImages=next.images.filter(u=>next.commonImages.includes(u)&&!(u===url&&index!==undefined));
  for(const r of [next.single,...next.rows])r.images=next.images.filter(u=>r.images.includes(u));
  apply(next);
 }
 async function confirm(){
  if(!editable||locked||stale||question||gaps.length||!media.length||draft.referencesPending)return;
  setError("");
  try{
   const body=summarySave(copy);
   const ready=proposal?await session.prepare(body):body;
   if(ready)save(ready);
  }catch(e){setError((e as Error).message)}
 }
 const correct=(name:Question["name"],row:number,title:string,content:React.ReactNode)=>editable?
  <button type="button" aria-label={"修改"+title} className="min-w-0 text-left hover:text-primary hover:underline disabled:opacity-60" disabled={locked||!!edit} onClick={()=>setEdit({name,row})}>{content}</button>:content;
 const sources=
  <SourceImageUploader scope={scope} storageKey={mediaKey} staged={staged} disabled={session.busy||busy||session.conflict||session.check}
    maxFiles={40-form.images.length} allowNewUpload={form.images.length<40} onBlocked={setUploading}
    onReference={proposal?file=>session.stage([file]):undefined} uploadLabel="上传图片" onImage={()=>{}}
    onMedia={({hash,bytes,url})=>{
     setMedia(prev=>prev.some(p=>p.url===url)?prev:[...prev,{hash,bytes,url}]);
     setForm(prev=>prev.images.includes(url)?prev:{...prev,images:[...prev.images,url],commonImages:[...prev.commonImages,url]});
    }}/>;
 const editActions=preview&&result&&<>
    {!choosing&&<Button variant={ready?"outline":"default"} disabled={locked||unsent} onClick={()=>{reply?.close();void session.adopt(summaryFields(result),preview)}}>{ready?"仅采用，继续编辑":"确认采用"}</Button>}
    <Button size="sm" variant="ghost" disabled={locked||unsent} onClick={()=>{reply?.close();setChoosing(!choosing)}}>{choosing?"返回整份预览":"选择部分内容"}</Button>
 </>;
 return <section aria-label="商品资料摘要" className="mx-auto grid w-full min-w-0 max-w-2xl gap-2 text-sm [overflow-wrap:anywhere]">
  <h3 className="flex items-center gap-2 font-medium text-primary" aria-live="polite">
   {adopted?<Check size={16} aria-hidden/>:<Sparkles size={16} aria-hidden/>}{status}
  </h3>
  <div role="region" aria-label="商品图片" className="grid min-w-0 gap-2">
   {!!photos.length&&<div className="flex min-w-0 gap-2 overflow-x-auto">
    {photos.map((url,i)=><figure key={url} className="relative w-16 shrink-0 sm:w-20">
     <Image unoptimized src={"/api/image-proxy?url="+encodeURIComponent(url)} alt={"商品图片 "+(i+1)} width={80} height={80} className="aspect-square rounded-lg border bg-white object-contain"/>
     {(preview||gallery)&&copy.input.photos.some(p=>p.url===url)&&<span className="absolute left-0 top-0 rounded bg-black/65 px-1 text-xs text-white">原图 {copy.input.photos.findIndex(p=>p.url===url)+1}</span>}
     {photoLabel(url)!=="商品图"&&<figcaption className="absolute inset-x-0 bottom-0 max-h-full overflow-auto rounded-b-lg bg-black/65 py-0.5 text-center text-xs text-white">{photoLabel(url)}</figcaption>}
    </figure>)}
   </div>}
   {!preview&&photos.length>0&&<details className="text-xs">
    <summary className="w-fit cursor-pointer text-muted-foreground">调整图片</summary>
    {photos.map((url,i)=><div key={url} className="flex flex-wrap items-center gap-2 border-b py-1">
      图 {i+1}
      <Button variant="ghost" size="sm" aria-label={"前移图片 "+(i+1)} disabled={locked||i===0} onClick={()=>changePhoto(url,"back")}>前移</Button>
      <Button variant="ghost" size="sm" aria-label={"后移图片 "+(i+1)} disabled={locked||i===photos.length-1} onClick={()=>changePhoto(url,"next")}>后移</Button>
      {url!==form.commonImages[0]&&<Button size="sm" variant="ghost" disabled={locked} onClick={()=>changePhoto(url,"first")}>设为主图</Button>}
      {!!rows.length&&<select className="max-w-full rounded-md border bg-background p-1" aria-label={"图片用途 "+(i+1)} disabled={locked} value={form.commonImages.includes(url)?"all":rows.findIndex(r=>r.images.includes(url))}
        onChange={e=>changePhoto(url,"common",e.target.value==="all"?undefined:Number(e.target.value))}>
        <option value="-1" disabled>待确认</option><option value="all">所有规格</option>
        {rows.map((r,n)=><option key={r.id} value={n}>仅 {label(n)}</option>)}
      </select>}
      <Button size="sm" variant="ghost" disabled={locked} onClick={()=>changePhoto(url,"remove")}>移除</Button>
    </div>)}
   </details>}

   {showSources&&sources}
  </div>
  {showNotes&&session.materials}
  {review&&<>
   {product.title&&<div className="font-semibold leading-snug">{correct("title",-1,"商品名称",<span className="text-base">{product.title}{editable&&<Pencil aria-hidden className="ml-2 inline size-3 text-muted-foreground"/>}</span>)}</div>}
   {(product.brand||product.description||product.attributes.length>0)&&<details className="text-sm">
    <summary className="w-fit cursor-pointer text-muted-foreground">描述与属性</summary>
    {product.brand&&<div>{correct("brand",-1,"品牌",product.brand)}</div>}
    {product.description&&<div className="my-2 whitespace-pre-line leading-relaxed">{product.descriptionFormat?product.description:correct("description",-1,"商品描述",product.description)}</div>}
    {!!product.attributes.length&&<dl className="flex flex-wrap gap-x-4 gap-y-1 text-xs">{product.attributes.map((a,i)=><div key={a.id} className="flex gap-1"><dt className="text-muted-foreground">{a.name}</dt><dd>{correct("attribute",i,a.name,a.value)}</dd></div>)}</dl>}
   </details>}
   {!!rows.length&&<table className="w-full table-fixed text-left text-xs tabular-nums sm:text-sm">
    <thead className="text-muted-foreground"><tr><th className="w-[23%]">规格</th><th className="w-[26%]">售价</th><th className="w-[15%]">库存</th><th>商品编码</th></tr></thead>
    <tbody>{rows.map((r,i)=><tr key={r.id} className="border-t">
     <td className="py-1.5 pr-1">{label(i)}</td>
     <td className="pr-1">{editable?<>{correct("currency",i,label(i)+"币种",r.currency||"币种")} {correct("price",i,label(i)+"售价",r.price?money(r.price):"待补")}</>:r.currency&&r.price?r.currency+" "+money(r.price):"待补充"}</td>
     <td>{correct("stock",i,label(i)+"库存",r.stock||"未知")}</td>
     <td>{correct("sku",i,label(i)+"商品编码",r.sku||(ready?activeRows(generated)[i].sku:"待补充"))}</td>
    </tr>)}</tbody>
   </table>}
   {editable&&!rows.length&&<button type="button" className="w-fit text-xs text-muted-foreground hover:underline" disabled={locked||!!edit} onClick={()=>setEdit({name:"price",row:0})}>添加售价与库存</button>}

  </>}
  {gallery&&<aside className="space-y-1 rounded-xl border bg-muted/30 px-3 py-2">
   {result?.expansion?<ExpansionSummary plan={result.expansion} sources={result.expansion.frames.map(f=>copy.input.photos.findIndex(p=>p.hash===f.id)+1)}/>:<>
   <p className="font-medium">商品套图 · {gallery.some(s=>s.decision==="recommend")?"建议补 "+gallery.filter(s=>s.decision==="recommend").length+" 张":"无需生成新图"}</p>
   {gallery.some(s=>s.decision==="recommend")&&<p className="text-xs text-muted-foreground">保存后可以先生成一张，确认效果再继续。</p>}
   <p className="text-xs text-muted-foreground">想再加图？告诉我总张数和风格，例如「扩充到 8 张，暖色家居风」。</p>
   </>}
   <ShotList shots={gallery} primary={copy.input.photos.findIndex(p=>p.url===product.commonImages[0])+1}/>
  </aside>}
  {assessment&&<p className="text-sm leading-relaxed"><strong className="font-medium">{reviewLabels[assessment.decision]}</strong> · {assessment.value} <span className="text-xs text-muted-foreground">（{evidence({sources:[assessment.id]})}）</span></p>}
  {suggestPictures&&
   <aside aria-label="补图建议" className="space-y-1.5 rounded-xl border bg-muted/30 px-3 py-2">
    {skipPics?<button type="button" className="text-xs text-muted-foreground hover:underline" onClick={()=>setSkipPics(false)}>沿用现有图片 · 查看补图建议</button>:<>
     <h4 className="font-medium">{scenePhoto&&product.commonImages.includes(scenePhoto.url)?"建议补一张使用场景图":"补图建议"}</h4>
     {scene&&scenePhoto&&product.commonImages.includes(scenePhoto.url)&&<>
      <p>{scene.value}</p>
      <p className="text-xs text-muted-foreground">保存后可以用图 {photos.indexOf(scenePhoto.url)+1} 补一张使用场景图，保留原图。由你确认后生成。</p>
     </>}
     {result?.gaps?.map((g,i)=><p key={i}>建议实拍 · {g.value}</p>)}
     <div className="flex flex-wrap gap-2">
     {proposal&&!showNotes&&<Button type="button" size="sm" variant="outline" disabled={locked||unsent} onClick={()=>{reply?.close();setExpanded(true)}}>我来补图</Button>}
     <Button type="button" size="sm" variant="ghost" onClick={()=>setSkipPics(true)}>沿用现有图片</Button>
     </div>
    </>}
   </aside>}
  {copy.input.answers&&<p className="justify-self-end whitespace-pre-wrap rounded-xl bg-muted px-3 py-2">{copy.input.answers}</p>}
  {(result||copy.input.notes||referenceCount>0)&&<details className="text-xs text-muted-foreground">
   <summary className="cursor-pointer">原始资料{result?"与整理依据":""}{result?.questions?.length?" · "+result.questions.length+" 条待核实建议":""}</summary>
   {referenceCount>0&&<span>{referenceCount} 张资料截图仅供整理，不会保存为商品图。</span>}
   <p className="my-2 whitespace-pre-wrap">{copy.input.notes}</p>
   {result?.title&&<p>商品名称 · {evidence(result.title)}</p>}
   {result?.description&&<p>商品描述 · {evidence(result.description)}</p>}
   {result?.brand&&<p>品牌 · {evidence(result.brand)}</p>}
   {Object.entries(result?.attributes??{}).map(([name,value])=><p key={name}>{name} · {evidence(value)}</p>)}
   {result?.photos.map(p=><p key={p.id}>原图 {1+(draft.copy?.input.photos.findIndex(x=>x.hash===p.id)??-1)} · {p.reason}</p>)}
   {result?.variants?.map((v,i)=><p key={i}>{Object.values(v.attributes).join(" / ")||"单规格"} · {Array.from(new Set([v.quote,v.priceSuggestion?.evidence,v.stockSuggestion?.evidence,
    ...v.sources?.map(hash=>{
     const n=draft.copy?.input.photos.findIndex(p=>p.hash===hash)??-1;
     return n>=0?"商品图 "+(n+1):"资料图 "+(1+(copy.references.images?.findIndex(p=>p.sha256===hash)??-1));
    })??[]].filter(Boolean))).join(" · ")}</p>)}
   {result?.questions?.map((q,i)=><p key={i}>待核实 · {q.value}</p>)}
  </details>}
  {preview===null&&<p role="alert">有些建议与现有资料冲突，请核对后选择要采用的内容。</p>}
  {result&&!adopted&&!preview&&<details className="text-xs" open={!review||undefined}>
    <summary className="cursor-pointer">核对原建议</summary>{session.choices}
  </details>}
  {preview&&!choosing&&!expanded&&<>
   {needs&&!ready&&<p>可直接回复{needs}。有自己的商品编码也可以一起发来。</p>}
   {result?.questions?.map((q,i)=><p key={i}>{q.value}</p>)}
   {ready&&<>
    {rows.some(r=>!r.sku)&&<p className="text-xs text-muted-foreground">已为缺少编码的规格预填商品编码。</p>}
    {canReview&&proposal&&(productBody?<ReviewActions
     key={JSON.stringify([scope.organizationId,scope.userId,proposal.member,proposal.path,message,draft.revision,draft.proposal?.digest,suggestedStoreId,!!canSubmit])}
     {...{scope,message,suggestedStoreId}} member={proposal.member} path={proposal.path} revision={draft.revision}
     product={productBody} canSubmit={!!canSubmit} proceed={selection=>void confirmProduct(selection)}/>:
     <p role="alert">请先核对商品规格、价格和配图。</p>)}
   </>}
   {unsent&&<p role="status">还有商品补充未发送，请先发送或清空内容。</p>}
  </>}
  {preview&&choosing&&session.choices}
  {session.feedback}
  {editable&&gaps.length>0&&<div className="flex flex-wrap items-center gap-2">
   图 {photos.indexOf(gaps[0])+1} 还没有用途，保留吗？
   <Button size="sm" disabled={locked} onClick={()=>changePhoto(gaps[0],"common")}>作为商品图</Button>
   <Button variant="outline" size="sm" disabled={locked} onClick={()=>changePhoto(gaps[0],"remove")}>移除这张</Button>
  </div>}
  {editable&&stale&&<p role="alert">这份草稿的规格组合尚未确认，请先核对原规格。</p>}
  {question&&<ProductAnswer key={[draft.revision,question.name,question.row,!!edit].join("/")} {...{form,question,message}} optional={!!edit} disabled={locked} done={apply} cancel={()=>setEdit(undefined)}/>}
  {error&&<p role="alert">{error}</p>}
  <div className="flex flex-wrap items-center gap-2">
   {preview&&result&&<>
    {!choosing&&!expanded&&draft.request&&draft.available!==false&&<ProductReply text={answer} setText={setAnswer} {...{reply,message,locked}} request={draft.request} title={product.title} submit={session.reply}/>}
    {ready?<details className="w-full text-xs">
     <summary className="w-fit cursor-pointer text-muted-foreground">更多编辑选项</summary>
     <div className="mt-2 flex flex-wrap gap-2">
      <Button variant="outline" size="sm" className="h-auto max-w-full whitespace-normal" disabled={locked||unsent} onClick={()=>void confirmProduct("manual")}>保存商品，手动设置 Shopify 售价、配图或首次库存</Button>
      {editActions}
     </div>
    </details>:editActions}
   </>}
   {editable&&<Button disabled={locked||!!question||!!gaps.length||!photos.length||stale||draft.referencesPending} onClick={()=>void confirm()}>保存到我的数据</Button>}
   {proposal&&(!suggestPictures||skipPics)&&!showNotes&&<Button type="button" size="sm" variant="ghost" disabled={locked||unsent} onClick={()=>{reply?.close();setExpanded(true)}}>补充原始资料或图片</Button>}
   {expanded&&preview&&<Button type="button" size="sm" variant="ghost" disabled={locked} onClick={()=>setExpanded(false)}>收起补充资料</Button>}
   {editable&&!question&&!!rows.length&&<span className="text-xs text-muted-foreground">点名称或数值可修改</span>}
   {!preview&&(!result||changed||draft.referencesPending)&&!waiting&&session.actions}
   {!review&&!waiting&&!result&&!session.conflict&&<Button variant="ghost" disabled={locked} onClick={()=>setManual(true)}>自行补充</Button>}
  </div>
 </section>;
}
