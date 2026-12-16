"use client";

import {useEffect,useRef,useState} from "react";
import {Button} from "@/components/ui/button";
import {AIWorkbenchError} from "@/lib/api/ai-workbench";
import {confirmGallery,galleryArchive,galleryImage,previewGallery,readGallery,readGalleryAction,recoverGalleryAction,type GalleryBinding} from "@/lib/api/chat-gallery";
import {galleryArchiveName,galleryFilename,galleryReceiptStoryboard,galleryRoles,gallerySave,type GalleryCopy,type GallerySave,type GalleryOverview,type GalleryReceipt,type GalleryRole,type GalleryReviewSlot} from "@/lib/contracts/chat-gallery";

const names:Record<GalleryRole,string>={main:"主图",scene:"使用场景",benefits:"卖点说明",detail:"材质特写",specifications:"规格"};
const notes:Record<GalleryRole,string>={main:"保留干净主图，不加字",scene:"展示商品如何使用",benefits:"用简短文字说明实际卖点",detail:"让买家看清关键材质或做工",specifications:"只展示商品资料中已确认的参数"};
const defaults:Record<GalleryRole,GalleryCopy>={main:{title:""},scene:{title:""},benefits:{title:""},detail:{title:""},specifications:{title:""}};
type Shot={url:string;digest:string};
type Shots=Partial<Record<GalleryRole,Shot>>;
type Copies=Record<GalleryRole,GalleryCopy>;
const noAccess=new Set(["NOT_FOUND","FORBIDDEN","PERMISSION_DENIED","IDENTITY_CONTEXT_CHANGED","ORGANIZATION_CONTEXT_CHANGED","ORGANIZATION_ACCESS_REVOKED","ORGANIZATION_ACCESS_DENIED"]);
const outOfDate=new Set(["GALLERY_CHANGED","GALLERY_INCOMPLETE"]);
const textInput="w-full rounded-md border bg-background px-2.5 py-2 text-sm placeholder:text-muted-foreground";

function copyOf(receipt?:GalleryReceipt):Copies {
  const out={...defaults};
  for(const slot of receipt?.slots??[])out[slot.role]=slot.copy;
  return out;
}
function restore(key:string) {
  try {
    const raw=sessionStorage.getItem(key);
    if(!raw || raw.length>16*1024)return undefined;
    const checked=gallerySave.safeParse(JSON.parse(raw));
    return checked.success?checked.data:undefined;
  }catch{return undefined}
}
function save(key:string,value?:GallerySave) {
  if(value)sessionStorage.setItem(key,JSON.stringify(value));
  else { try{sessionStorage.removeItem(key)}catch{/* The confirmed server receipt is authoritative. */} }
}
function download(blob:Blob,name:string) {
  const href=URL.createObjectURL(blob), link=document.createElement("a");
  link.href=href;link.download=name;document.body.append(link);link.click();link.remove();
  window.setTimeout(()=>URL.revokeObjectURL(href),1000);
}

export function ChatGalleryDelivery({binding,canEdit}:{binding:GalleryBinding;canEdit:boolean}) {
  const {scope:{userId,organizationId},member,conversation,message}=binding;
  const [overview,setOverview]=useState<GalleryOverview>();
  const [pending,setPending]=useState<GallerySave>();
  const [mayResume,setMayResume]=useState(false);
  const [selected,setSelected]=useState<GalleryRole[]>([]);
  const [role,setRole]=useState<GalleryRole>("main");
  const [copies,setCopies]=useState<Copies>(defaults);
  const [draftShots,setDraftShots]=useState<Shots>({});
  const [readyShot,setReadyShot]=useState<{role:GalleryRole;actionId:string;url:string}>();
  const [editing,setEditing]=useState(false);
  const [expanded,setExpanded]=useState(false);
  const [busy,setBusy]=useState(false);
  const [checking,setChecking]=useState(false);
  const [problem,setProblem]=useState("");
  const active=useRef<AbortController|null>(null);
  const initial=useRef<AbortController|null>(null);
  const urls=useRef(new Set<string>());
  const storageKey="shuomi-chat-gallery:v1:"+JSON.stringify([organizationId,userId,member,conversation,message]);
  const receipt=overview?.receipt;
  const [previousReady,setPreviousReady]=useState<GalleryReceipt>();
  const ready=receipt?.state==="ready"?receipt:previousReady?.actionId===receipt?.parentActionId?previousReady:undefined;
  const basis=overview?.basis;
  const enough=Boolean(basis?.slots.every(slot=>slot.available));
  const readyRoles=ready?.manifest.entries.map(entry=>entry.slot)??[];
  const available=basis?.slots.filter(slot=>slot.available).map(slot=>slot.role)??[];
  const approval=galleryReceiptStoryboard(ready);
  const planned=Boolean(basis?.storyboardIdentity&&(!ready||approval?.identity===basis.storyboardIdentity));
  const editable=canEdit&&(planned?available.length>0&&readyRoles.every(slot=>available.includes(slot)):
    !approval&&enough&&(!ready||ready.basisDigest===basis?.digest));
  const toReview=planned?available:[...galleryRoles];
  const previewed=toReview.filter(slot=>draftShots[slot]);
  const missing=galleryRoles.filter(slot=>!available.includes(slot));
  const moreReady=Boolean(planned&&ready&&available.some(slot=>!readyRoles.includes(slot)));
  const slot=basis?.slots.find(item=>item.role===role);
  const draftMode=!ready||editing;
  const photo=draftMode?draftShots[role]?.url:readyShot?.role===role&&readyShot.actionId===ready.actionId?readyShot.url:undefined;

  useEffect(()=>{
    const owned=urls.current;
    return ()=>{
      active.current?.abort();
      for(const url of owned)URL.revokeObjectURL(url);
      owned.clear();
    };
  },[]);
  useEffect(()=>{
    const references=new Set(Object.values(draftShots).flatMap(shot=>shot?[shot.url]:[]));
    if(readyShot)references.add(readyShot.url);
    for(const url of urls.current){if(!references.has(url)){URL.revokeObjectURL(url);urls.current.delete(url)}}
  },[draftShots,readyShot]);
  useEffect(()=>{
    const controller=new AbortController();
    initial.current=controller;
    const saved=restore(storageKey);
    const context={scope:{userId,organizationId},member,conversation,message};
    queueMicrotask(async()=>{
      if(controller.signal.aborted)return;
      if(saved){setPending(saved);setExpanded(true)}
      try{
        let chosen=await readGallery(context,controller.signal);
        if(saved && chosen.receipt?.actionId!==saved.actionId){
          try { const record=await readGalleryAction(context,saved.actionId,controller.signal); chosen={...chosen,receipt:record}; }
          catch(error){ if(!(error instanceof AIWorkbenchError)||error.code!=="NOT_FOUND")throw error; }
        }
        if(controller.signal.aborted)return;
        if(saved && chosen.receipt?.actionId===saved.actionId && chosen.receipt.state!=="pending"){
          save(storageKey);setPending(undefined);
        }
        setOverview(chosen);setCopies(copyOf(chosen.receipt));
      }catch{
        if(!controller.signal.aborted)setProblem("暂时无法核对套图，可以再检查一次。");
      }finally{if(initial.current===controller)initial.current=null}
    });
    return ()=>controller.abort();
  },[storageKey,member,conversation,message,organizationId,userId]);

  function urlFor(blob:Blob){
    const url=URL.createObjectURL(blob);urls.current.add(url);return url;
  }
  function forget(url:string|undefined){if(url){URL.revokeObjectURL(url);urls.current.delete(url)}}
  function clearShots(){
    Object.values(draftShots).forEach(shot=>forget(shot?.url));
    forget(readyShot?.url);setReadyShot(undefined);setDraftShots({});
  }
  async function readReady(role:GalleryRole,record:GalleryReceipt,signal:AbortSignal) {
    const file=record.manifest.entries.find(entry=>entry.slot===role)??record.manifest.entries[0];
    if(!file)throw new AIWorkbenchError("GALLERY_CHANGED");
    const result=await galleryImage(binding,record.actionId,file.slot,signal);
    if(signal.aborted)return;
    if(file.sha256!==result.sha256)throw new AIWorkbenchError("GALLERY_CHANGED");
    if(role!==file.slot)setRole(file.slot);
    forget(readyShot?.url);setReadyShot({role:file.slot,actionId:record.actionId,url:urlFor(result.blob)});
  }
  async function run(work:(signal:AbortSignal)=>Promise<void>){
    if(active.current)return;
    initial.current?.abort();
    const controller=new AbortController();
    active.current=controller;setBusy(true);setProblem("");
    try{await work(controller.signal)}
    catch(error){
      if(controller.signal.aborted)return;
      const code=error instanceof AIWorkbenchError?error.code:"";
      if(noAccess.has(code)||outOfDate.has(code)){
        clearShots();setSelected([]);setEditing(false);setOverview(undefined);
      }
      setProblem(noAccess.has(code)?"无法查看这条消息的套图，请确认当前企业和访问权限。":
        code==="GALLERY_CHANGED"?"图片或商品资料已变化，请检查当前版本后再预览。":
        code==="GALLERY_INCOMPLETE"?"还有图片或已确认的规格未准备好。":
        code==="GALLERY_SOURCE_FORMAT"?"有一张素材的格式暂不支持。请用标准 sRGB 的 PNG 或 JPEG，再检查图片。":
        code==="GALLERY_INPUT"?"文案超出此版式范围。请用较短的英文，并检查箭头位置。":
        code==="GALLERY_PENDING"||code==="OUTCOME_UNKNOWN"?"保存结果还不能确认，请核对这一次保存。":
        "暂时无法完成，请再检查一次。");
    }finally{
      if(active.current===controller)active.current=null;
      if(!controller.signal.aborted)setBusy(false);
    }
  }
  async function readPrevious() {
    if(!receipt?.parentActionId)return;
    await run(async signal=>{
      const record=await readGalleryAction(binding,receipt.parentActionId!,signal);
      if(signal.aborted)return;
      if(record.state!=="ready")throw new AIWorkbenchError("GALLERY_CHANGED");
      setPreviousReady(record);setCopies(copyOf(record));
      await readReady(role,record,signal);
    });
  }
  async function check(){
    if(busy)return;
    setExpanded(true);setChecking(true);
    await run(async signal=>{
      let next:GalleryOverview;
      try{next=await readGallery(binding,signal)}
      catch(error){
        if(!signal.aborted){clearShots();setSelected([]);setEditing(false);setOverview(undefined);setMayResume(false)}
        throw error;
      }
      if(signal.aborted)return;
      // Fail closed on changed binding: preserve no older previews.
      if(next.basis?.digest!==basis?.digest || next.receipt?.actionId!==receipt?.actionId){
        clearShots();setSelected([]);setEditing(false);setCopies(copyOf(next.receipt));
      }
      setOverview(next);
      if(next.receipt?.state==="ready")await readReady(role,next.receipt,signal);
    });
    setChecking(false);
  }
  function pick(next:GalleryRole){
    if(busy)return;
    setRole(next);
    if(ready&&!editing)void run(signal=>readReady(next,ready,signal));
  }
  function setCopy(next:GalleryCopy){
    setDraftShots(previous=>{const next={...previous};delete next[role];return next});
    setCopies(previous=>({...previous,[role]:next}));
  }
  function switchEditor(turnOn:boolean){
    if(!ready)return;
    clearShots();setCopies(copyOf(ready));setEditing(turnOn);
    if(turnOn&&moreReady){const newlyReady=available.find(item=>!readyRoles.includes(item));if(newlyReady)setRole(newlyReady)}
    if(!turnOn)void run(signal=>readReady(role,ready,signal));
  }
  async function previews(roles:GalleryRole[]){
    if(!basis||!editable||roles.some(name=>!toReview.includes(name)))return;
    await run(async signal=>{
      // When editing one image, every remaining slot keeps the same approved
      // bytes on the server. The preview endpoint returns their review tokens.
      const staged:Shots={};
      try{
        for(const name of roles){
          if(draftShots[name])continue;
          const p=await previewGallery(binding,basis.digest,ready?.actionId,name,copies[name],signal);
          if(signal.aborted)return;
          if(!p.preview)throw new AIWorkbenchError("DEPENDENCY_UNAVAILABLE");
          staged[name]={url:urlFor(p.blob),digest:p.preview};
        }
        if(!signal.aborted)setDraftShots(previous=>({...previous,...staged}));
      }catch(error){Object.values(staged).forEach(shot=>forget(shot.url));throw error}
    });
  }
  function applyReceipt(value:GalleryReceipt,submitted:GallerySave){
    const approved=galleryReceiptStoryboard(value);
    const intended="storyboardApproval" in submitted?submitted.storyboardApproval:undefined;
    if(value.actionId!==submitted.actionId || value.basisDigest!==submitted.basisDigest ||
      value.parentActionId!==submitted.parentActionId || value.slots.length!==submitted.slots.length ||
      JSON.stringify(approved)!==JSON.stringify(intended) ||
      !value.slots.every((slot,i)=>slot.role===submitted.slots[i]?.role&&slot.digest===submitted.slots[i]?.digest))
        throw new AIWorkbenchError("GALLERY_CHANGED");
    setMayResume(false);
    if(value.state!=="pending"){save(storageKey);setPending(undefined)}
    clearShots();setSelected([]);setEditing(false);setCopies(copyOf(value));
    setOverview(previous=>({...previous,receipt:value}));
  }
  async function submit(){
    if(!editable||!basis||!draftMode||previewed.length!==toReview.length||pending)return;
    const slots:GalleryReviewSlot[]=toReview.map(name=>({role:name,copy:copies[name],
      digest:draftShots[name]!.digest}));
    const base={actionId:crypto.randomUUID(),basisDigest:basis.digest,parentActionId:ready?.actionId,slots};
    const body:GallerySave=planned&&basis.storyboardIdentity?{...base,storyboardApproval:{
      mode:"product-gallery-storyboard-archive-v1",identity:basis.storyboardIdentity,missing}}:base;
    await run(async signal=>{
      try{save(storageKey,body)}catch{setProblem("无法在此浏览器保留保存状态；请检查浏览器存储后再试。");return}
      setPending(body);
      const value=await confirmGallery(binding,body,signal);
      if(signal.aborted)return;
      applyReceipt(value,body);
      if(value.state==="ready")await readReady(role,value,signal);
    });
  }
  function applyKnownAction(value:GalleryReceipt, actionId:string) {
    if(value.actionId!==actionId)throw new AIWorkbenchError("GALLERY_CHANGED");
    if(pending?.actionId===actionId){
      applyReceipt(value,pending);
    }else{
      setMayResume(false);
      clearShots();setSelected([]);setEditing(false);setCopies(copyOf(value));
      setOverview(previous=>({...previous,receipt:value}));
    }
  }
  async function checkSubmission(){
    const action=pending?.actionId??(receipt?.state==="pending"?receipt.actionId:undefined);
    if(!action)return;
    setMayResume(false);
    await run(async signal=>{
      let value:GalleryReceipt;
      try{value=await readGalleryAction(binding,action,signal)}
      catch(error){
        if(!(error instanceof AIWorkbenchError)||error.code!=="NOT_FOUND"||pending?.actionId!==action)throw error;
        // A 404 alone can conceal lost access. The current original message and
        // its exact reviewed basis and predecessor must still be authorized.
        const current=await readGallery(binding,signal);
        const last=current.receipt;
        const parent=last?.state==="ready"?last.actionId:last?.parentActionId;
        if(!signal.aborted && last?.state!=="pending" && last?.actionId!==action &&
          current.basis?.digest===pending.basisDigest && parent===pending.parentActionId){
          setMayResume(true);setProblem("未找到这一次的保存记录。可以用原内容继续，不会新建另一条操作。");
          return;
        }
        throw error;
      }
      if(signal.aborted)return;
      applyKnownAction(value,action);
      if(value.state==="ready")await readReady(role,value,signal);
    });
  }
  async function verifyWrittenCopy(){
    if(receipt?.state!=="pending"||!canEdit)return;
    const action=receipt.actionId;
    if(pending&&pending.actionId!==action)return;
    await run(async signal=>{
      const value=await recoverGalleryAction(binding,action,signal);
      if(signal.aborted)return;
      applyKnownAction(value,action);
      if(value.state==="ready")await readReady(role,value,signal);
    });
  }
  async function retryMissing() {
    if(!mayResume||!pending||!canEdit)return;
    const body=pending;
    setMayResume(false);
    await run(async signal=>{
      const value=await confirmGallery(binding,body,signal);
      if(signal.aborted)return;
      applyReceipt(value,body);
      if(value.state==="ready")await readReady(role,value,signal);
    });
  }
  function toggle(name:GalleryRole){
    setSelected(previous=>galleryRoles.filter(slot=>slot===name?!previous.includes(slot):previous.includes(slot)));
  }
  async function exportFiles(single:boolean){
    if(!ready||editing||single&&!readyRoles.includes(role)||!single&&(!selected.length||selected.some(name=>!readyRoles.includes(name))))return;
    await run(async signal=>{
      const result=single?await galleryImage(binding,ready.actionId,role,signal):
        await galleryArchive(binding,ready.actionId,selected,signal);
      if(signal.aborted)return;
      if(single&&ready.manifest.entries.find(entry=>entry.slot===role)?.sha256!==result.sha256)
        throw new AIWorkbenchError("GALLERY_CHANGED");
      if(!single&&selected.length===readyRoles.length&&ready.manifest.sha256!==result.sha256)throw new AIWorkbenchError("GALLERY_CHANGED");
      download(result.blob,single?galleryFilename(role):galleryArchiveName);
    });
  }
  return <section aria-label="商品套图交付" className="w-full min-w-0 space-y-3 rounded-lg border bg-card p-3 text-sm md:p-4">
    <header className="flex flex-wrap items-center justify-between gap-2">
      <div><h3 className="text-sm font-semibold">商品套图</h3>{ready&&<p className="text-xs text-muted-foreground">已保存 · 第 {ready.revision} 版{approval?.missing.length?" · 不完整 · 未上架":""}</p>}</div>
      {!expanded?<Button size="sm" variant="outline" onClick={()=>void check()}>查看套图</Button>:
        <Button size="sm" variant="ghost" disabled={busy||!!pending} onClick={()=>void check()}>检查图片</Button>}
    </header>
    {expanded&&<>
      {problem&&<p role="alert" className="text-sm text-destructive">{problem}</p>}
      {receipt?.state==="closed"&&<p role="status">这次保存没有写入文件，已结束。可以重新预览。</p>}
      {receipt?.state==="source_changed"&&<p role="alert">商品资料或图片已变化，本次没有保存新一版。</p>}
      {receipt?.state==="quota_rejected"&&<p role="alert">存储空间不足，本次没有保存新一版。</p>}
      {receipt?.parentActionId&&!ready&&(receipt.state==="source_changed"||receipt.state==="quota_rejected"||receipt.state==="closed")&&<Button size="sm" variant="outline" disabled={busy} onClick={()=>void readPrevious()}>查看上个已保存版本</Button>}
      {(pending||receipt?.state==="pending")&&<div className="flex flex-wrap items-center gap-2" role="status">
        <span>这套图的保存结果待确认。</span>
        <Button size="sm" variant="outline" disabled={busy} onClick={()=>void checkSubmission()}>核对保存结果</Button>
        {receipt?.state==="pending"&&(!pending||receipt.actionId===pending.actionId)&&canEdit&&
          <Button size="sm" variant="outline" disabled={busy} onClick={()=>void verifyWrittenCopy()}>处理待确认</Button>}
        {mayResume&&pending&&canEdit&&<Button size="sm" variant="outline" disabled={busy} onClick={()=>void retryMissing()}>继续原保存</Button>}
      </div>}
      {basis&&!enough&&(!ready||editing)&&<p role="status" className="text-muted-foreground">已准备 {available.length} / 5 张。{planned&&available.length?"可先保存已就绪的图片，缺项不会混进包里。":basis.slots[4]?.available?"确认余图后再检查。":"本版缺少已确认的商品规格。录入商品时请补上实际规格；不会根据图片猜测。"}</p>}
      {ready&&!editing&&approval?.missing.length?<p role="status" className="text-muted-foreground">上一版未包含：{approval.missing.map(name=>names[name]).join("、")}。</p>:null}
      {!basis&&!receipt&&!problem&&<p role="status">正在核对图片。</p>}
      {checking&&<p role="status">正在核对图片。</p>}
      {!checking&&(basis||ready)&&!pending&&receipt?.state!=="pending"&&<>
        <ol className="grid grid-cols-2 gap-1.5 sm:grid-cols-5">
          {galleryRoles.map((name,i)=>{const enabled=draftMode?available.includes(name):readyRoles.includes(name);
            return <li key={name} className="min-w-0">
              <button type="button" aria-pressed={name===role} disabled={busy||!enabled}
                className="w-full rounded-md border px-2 py-2 text-left text-xs hover:bg-muted aria-pressed:border-foreground aria-pressed:bg-muted disabled:opacity-60"
                onClick={()=>pick(name)}>
                {i+1}. {names[name]}{!enabled?" · 待补":draftShots[name]?" · 已预览":""}
              </button>
            </li>})}
        </ol>
        <div className="grid items-start gap-3 sm:grid-cols-2">
          {photo?<div className="overflow-hidden rounded-md border bg-muted">
            {/* Private, verified object URL; not a Next image or external URL. */}
            {/* eslint-disable-next-line @next/next/no-img-element */}
            <img alt={names[role]+"预览"} src={photo} className="aspect-square w-full object-contain"/>
          </div>:<div className="flex min-h-24 items-center justify-center rounded-md border border-dashed px-3 text-center text-xs text-muted-foreground">{notes[role]}</div>}
          <div className="min-w-0 space-y-2">
            <h4 className="font-medium">{names[role]}</h4>
            {slot?.facts?.length?<dl className="grid grid-cols-[auto_1fr] gap-x-2 text-xs">
              {slot.facts.map(fact=><div key={fact.label} className="contents"><dt className="text-muted-foreground">{fact.label}</dt><dd>{fact.value}</dd></div>)}</dl>:null}
            {draftMode&&editable&&available.includes(role)&&role!=="main"&&<>
              <label className="block space-y-1 text-xs"><span>标题（英文，可留空）</span><input className={textInput}
                maxLength={53} value={copies[role].title} disabled={busy} onChange={event=>setCopy({...copies[role],title:event.target.value})}/></label>
              {role!=="specifications"&&[0,1].map(index=>{
                const lines=copies[role].lines??[],line=lines[index]??{text:""};
                return <div key={index} className="space-y-1">
                  <label className="block space-y-1 text-xs"><span>{role==="benefits"?"卖点":"说明"} {index+1}（英文，可留空）</span>
                    <input className={textInput} maxLength={41} value={line.text} disabled={busy||index>0&&!lines[0]?.text}
                    onChange={event=>{
                      const value=event.target.value,next=[...lines];
                      if(!value)next.splice(index,1);
                      else next[index]={...line,text:value,...(role==="benefits"&&!line.x?{x:index===0?320:680,y:index===0?285:655}:{})};
                      setCopy({...copies[role],lines:next.length?next:undefined});
                    }}/></label>
                  {role==="benefits"&&line.text&&<details className="text-xs text-muted-foreground">
                    <summary>调整箭头位置</summary><div className="mt-1 grid grid-cols-2 gap-2">
                      {(["x","y"] as const).map(axis=><label key={axis} className="space-y-1"><span>{axis==="x"?"横向":"纵向"}位置</span>
                        <input className={textInput} type="number" min={5} max={95} value={(line[axis]??50)/10} disabled={busy}
                          onChange={event=>{
                            const value=event.target.valueAsNumber;
                            if(!Number.isFinite(value))return;
                            const next=[...lines];next[index]={...line,[axis]:Math.round(value*10)};
                            setCopy({...copies[role],lines:next});
                          }}/></label>)}
                    </div>
                  </details>}
                </div>;
              })}
            </>}
            {draftMode&&editable&&<div className="flex flex-wrap gap-2">
              <Button size="sm" variant="outline" disabled={busy||!available.includes(role)||!!draftShots[role]} onClick={()=>void previews([role])}>预览这张</Button>
              {editing&&<Button size="sm" variant="ghost" disabled={busy} onClick={()=>switchEditor(false)}>取消修改</Button>}
            </div>}
            {ready&&!editing&&<div className="flex flex-wrap gap-2">
              <Button size="sm" variant="outline" disabled={busy||!readyRoles.includes(role)} onClick={()=>void exportFiles(true)}>下载这张</Button>
              {editable&&<Button size="sm" variant="ghost" disabled={busy} onClick={()=>switchEditor(true)}>{moreReady?"核对新就绪图片":"修改文案"}</Button>}
            </div>}
          </div>
        </div>
        {ready&&!editing?<div className="space-y-2 border-t pt-3">
          <div className="flex flex-wrap gap-x-3 gap-y-2">
            {readyRoles.map(name=><label key={name} className="inline-flex min-h-7 items-center gap-1.5 text-xs">
              <input type="checkbox" checked={selected.includes(name)} disabled={busy} onChange={()=>toggle(name)}/>{names[name]}
            </label>)}
          </div>
          <Button size="sm" disabled={busy||!selected.length} onClick={()=>void exportFiles(false)}>下载所选{selected.length?("（"+selected.length+" 张）"):""} ZIP</Button>
        </div>:editable?<div className="flex flex-wrap items-center justify-between gap-2 border-t pt-3">
          <p role="status" className="text-xs text-muted-foreground">已核对 {previewed.length} / {toReview.length} 张{editing?" · 保存后保留上一版":""}</p>
          {previewed.length<toReview.length?<Button size="sm" variant="outline" disabled={busy} onClick={()=>void previews(toReview)}>{planned&&missing.length?"预览已就绪图片":"预览整套"}</Button>:
            <Button size="sm" disabled={busy||!!pending} onClick={()=>void submit()}>{planned&&missing.length?"只保存已就绪图片":"确认并保存套图"}</Button>}
        </div>:null}
      </>}
    </>}
  </section>;
}
