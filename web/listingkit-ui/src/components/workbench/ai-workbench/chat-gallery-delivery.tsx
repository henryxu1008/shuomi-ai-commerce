"use client";

import {useEffect,useRef,useState} from "react";
import Image from "next/image";
import {Button} from "@/components/ui/button";
import {GalleryReviewPanel} from "./chat-gallery-review-panel";
import {GalleryOriginControl} from "./chat-gallery-origin";
import {GalleryArrowPlacement} from "./chat-gallery-arrow-placement";
import {previewCopyChange,readySingleCopy,singleCopyRequest,singleCopyStillCurrent,type GallerySubjectFamily,type SingleCopyReview} from "./chat-gallery-review";
import {AIWorkbenchError} from "@/lib/api/ai-workbench";
import {confirmGallery,galleryArchive,galleryImage,previewGallery,readGallery,readGalleryAction,recoverGalleryAction,retireGalleryOutline,type GalleryBinding} from "@/lib/api/chat-gallery";
import {galleryArchiveName,galleryFilename,galleryReceiptStoryboard,galleryRoles,gallerySave,type GalleryCopy,type GallerySave,type GalleryOverview,type GalleryPhotoFrame,type GalleryReceipt,type GalleryRole,type GalleryReviewSlot} from "@/lib/contracts/chat-gallery";

const names:Record<GalleryRole,string>={main:"主图",scene:"使用场景",benefits:"卖点说明",detail:"材质特写",specifications:"规格"};
const notes:Record<GalleryRole,string>={main:"保留干净主图，不加字",scene:"展示商品如何使用",benefits:"用简短文字说明实际卖点",detail:"让买家看清关键材质或做工",specifications:"只展示商品资料中已确认的参数"};
const defaults:Record<GalleryRole,GalleryCopy>={main:{title:""},scene:{title:""},benefits:{title:""},detail:{title:""},specifications:{title:""}};
type Shot={url:string;digest:string};
type Shots=Partial<Record<GalleryRole,Shot>>;
type Copies=Record<GalleryRole,GalleryCopy>;
type Placement={owner:string;url:string;frame:GalleryPhotoFrame;line:number};
const noAccess=new Set(["NOT_FOUND","FORBIDDEN","PERMISSION_DENIED","IDENTITY_CONTEXT_CHANGED","ORGANIZATION_CONTEXT_CHANGED","ORGANIZATION_ACCESS_REVOKED","ORGANIZATION_ACCESS_DENIED"]);
const outOfDate=new Set(["GALLERY_CHANGED","GALLERY_INCOMPLETE","GALLERY_RENDER_CHANGED"]);
const textInput="w-full rounded-md border bg-background px-2.5 py-2 text-sm placeholder:text-muted-foreground";

function withDetail(basis:GalleryOverview["basis"],digest?:string):GalleryOverview["basis"] {
  if(!basis?.detailChoices?.some(choice=>choice.digest===digest)||!digest)return basis;
  return {...basis,digest,slots:basis.slots.map(slot=>slot.role==="detail"?{...slot,available:true}:slot)};
}

function keepApprovedDetail(before:GalleryOverview["basis"],receipt:GalleryReceipt):GalleryOverview["basis"] {
  if(receipt.state!=="ready")return before;
  const picked=withDetail(before,receipt.basisDigest);
  return picked&&picked!==before?{...picked,detailChoices:undefined}:before;
}

function copyOf(receipt?:GalleryReceipt):Copies {
  const out={...defaults};
  for(const slot of receipt?.slots??[])out[slot.role]=slot.copy;
  return out;
}
function sameReviewedCopy(a:GalleryCopy,b:GalleryCopy) {
  // The server omits empty lines and zero coordinates from its JSON.
  const lines=a.lines??[],expected=b.lines??[];
  return a.title===b.title&&lines.length===expected.length&&lines.every((line,i)=>{
    const other=expected[i]!;
    return line.text===other.text&&(line.x??0)===(other.x??0)&&(line.y??0)===(other.y??0);
  });
}
function matchesReview(value:GalleryReceipt,submitted:GallerySave){
  const intended="storyboardApproval" in submitted?submitted.storyboardApproval:undefined;
  return value.actionId===submitted.actionId&&value.basisDigest===submitted.basisDigest&&
    value.parentActionId===submitted.parentActionId&&value.slots.length===submitted.slots.length&&
    JSON.stringify(galleryReceiptStoryboard(value))===JSON.stringify(intended)&&
    value.slots.every((slot,i)=>{
      const reviewed=submitted.slots[i];
      return reviewed&&slot.role===reviewed.role&&slot.digest===reviewed.digest&&sameReviewedCopy(slot.copy,reviewed.copy);
    });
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

export function ChatGalleryDelivery({binding,canEdit,family}:{binding:GalleryBinding;canEdit:boolean;family?:GallerySubjectFamily}) {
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
  const [singleEdit,setSingleEdit]=useState<SingleCopyReview>();
  const [detailDigest,setDetailDigest]=useState<string>();
  const [placement,setPlacement]=useState<Placement>();
  const [expanded,setExpanded]=useState(false);
  const [busy,setBusy]=useState(false);
  const [checking,setChecking]=useState(false);
  const [problem,setProblem]=useState("");
  const active=useRef<AbortController|null>(null);
  const initial=useRef<AbortController|null>(null);
  const titleInput=useRef<HTMLInputElement>(null);
  const positionInputs=useRef<(HTMLDetailsElement|null)[]>([]);
  const urls=useRef(new Set<string>());
  const storageKey="shuomi-chat-gallery:v1:"+JSON.stringify([organizationId,userId,member,conversation,message]);
  const receipt=overview?.receipt;
  const canRecover=receipt?.state==="pending"&&receipt.recoveryAllowed===true&&(!pending||matchesReview(receipt,pending));
  const [previousReady,setPreviousReady]=useState<GalleryReceipt>();
  const previousAction=receipt?.state==="source_changed"||receipt?.state==="quota_rejected"||receipt?.state==="closed"?receipt.parentActionId:undefined;
  const ready=receipt?.state==="ready"?receipt:previousAction&&previousReady?.actionId===previousAction?previousReady:undefined;
  const needsPrevious=Boolean(previousAction&&!ready);
  const base=overview?.basis;
  const basis=withDetail(base,detailDigest);
  const enough=Boolean(basis?.slots.every(slot=>slot.available));
  const readyRoles=ready?.manifest.entries.map(entry=>entry.slot)??[];
  const available=basis?.slots.filter(slot=>slot.available).map(slot=>slot.role)??[];
  const approval=galleryReceiptStoryboard(ready);
  const planned=Boolean(basis?.storyboardIdentity&&(!ready||approval?.identity===basis.storyboardIdentity));
  const outlineReview=ready?.actionId===basis?.outlineReviewActionId&&Boolean(ready&&basis?.outlineReviewActionId&&
    base?.digest===basis.digest&&ready.renderer==="shuomi-gallery-layout-en-v1"&&!approval);
  const editable=canEdit&&!needsPrevious&&receipt?.state!=="pending"&&(planned?available.length>0&&readyRoles.every(slot=>available.includes(slot)):
    !approval&&enough&&(!ready||ready.basisDigest===basis?.digest||outlineReview));
  const toReview=planned?available:[...galleryRoles];
  const previewed=toReview.filter(slot=>draftShots[slot]);
  const missing=galleryRoles.filter(slot=>!available.includes(slot));
  const moreReady=Boolean(planned&&ready&&available.some(slot=>!readyRoles.includes(slot)));
  const detailChoices=editable&&planned&&!singleEdit&&!readyRoles.includes("detail")?base?.detailChoices:undefined;
  const slot=basis?.slots.find(item=>item.role===role);
  const quick=editable&&!editing&&!moreReady&&!pending?readySingleCopy(overview,role):undefined;
  const textChange=!!singleEdit&&previewCopyChange(overview,singleEdit,copies[role]);
  const draftMode=!ready||editing;
  const benefitLines=copies.benefits.lines??[];
  const placementOwner=role==="benefits"&&basis&&available.includes(role)&&draftMode&&editable&&!singleEdit&&benefitLines.length
    ? JSON.stringify([storageKey,basis.digest,role]):undefined;
  const placing=placement&&placement.owner===placementOwner?placement:undefined;
  const arrowLine=Math.min(placing?.line??0,benefitLines.length-1);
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
    if(placement)references.add(placement.url);
    for(const url of urls.current){if(!references.has(url)){URL.revokeObjectURL(url);urls.current.delete(url)}}
  },[draftShots,readyShot,placement]);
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
        if(saved && chosen.receipt){
          if(!matchesReview(chosen.receipt,saved))throw new AIWorkbenchError("GALLERY_CHANGED");
          if(chosen.receipt.state!=="pending"){
            save(storageKey);setPending(undefined);
          }
        }
        setOverview(chosen);setCopies(copyOf(chosen.receipt));
      }catch{
        if(!controller.signal.aborted)setProblem("暂时无法核对套图，可以再检查一次。");
      }finally{if(initial.current===controller)initial.current=null}
    });
    return ()=>controller.abort();
  },[storageKey,member,conversation,message,organizationId,userId]);

  useEffect(()=>{
    if(singleEdit&&!checking)titleInput.current?.focus();
  },[singleEdit,checking]);

  function urlFor(blob:Blob){
    const url=URL.createObjectURL(blob);urls.current.add(url);return url;
  }
  function forget(url:string|undefined){if(url){URL.revokeObjectURL(url);urls.current.delete(url)}}
  function clearShots(){
    Object.values(draftShots).forEach(shot=>forget(shot?.url));
    forget(readyShot?.url);setReadyShot(undefined);setDraftShots({});setPlacement(undefined);setDetailDigest(undefined);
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
        clearShots();setSelected([]);setEditing(false);setSingleEdit(undefined);setOverview(undefined);
      }
      setProblem(noAccess.has(code)?"无法查看这条消息的套图，请确认当前企业和访问权限。":
        code==="GALLERY_CHANGED"?"图片或商品资料已变化，请检查当前版本后再预览。":
        code==="GALLERY_RENDER_CHANGED"?"上次预览已过期，请先核对旧保存。":
        code==="GALLERY_INCOMPLETE"?"还有图片或已确认的规格未准备好。":
        code==="GALLERY_SOURCE_FORMAT"?"有一张素材的格式暂不支持。请用标准 sRGB 的 PNG 或 JPEG，再检查图片。":
        code==="GALLERY_INPUT"?"文案超出此版式范围。请用较短的英文，并检查箭头位置。":
        code==="GALLERY_RETIREMENT_UNAVAILABLE"?"旧保存还不能结束，原操作已保留。请稍后核对。":
        code==="GALLERY_PENDING"||code==="OUTCOME_UNKNOWN"?"保存结果还不能确认，请核对这一次保存。":
        "暂时无法完成，请再检查一次。");
    }finally{
      if(active.current===controller)active.current=null;
      if(!controller.signal.aborted)setBusy(false);
    }
  }
  async function readPrevious() {
    if(!previousAction)return;
    await run(async signal=>{
      const record=await readGalleryAction(binding,previousAction,signal);
      if(signal.aborted)return;
      if(record.state!=="ready"||record.actionId!==previousAction)throw new AIWorkbenchError("GALLERY_CHANGED");
      setPreviousReady(record);setCopies(copyOf(record));
      const first=record.manifest.entries[0]?.slot;
      const priorRole=record.manifest.entries.some(entry=>entry.slot===role)?role:first;
      if(priorRole){setRole(priorRole);await readReady(priorRole,record,signal)}
    });
  }
  async function check(){
    if(busy)return;
    setExpanded(true);setChecking(true);
    await run(async signal=>{
      let next:GalleryOverview;
      try{next=await readGallery(binding,signal)}
      catch(error){
        if(!signal.aborted){clearShots();setSelected([]);setEditing(false);setSingleEdit(undefined);setOverview(undefined);setMayResume(false)}
        throw error;
      }
      if(signal.aborted)return;
      // Fail closed on changed binding: preserve no older previews.
      if(next.basis?.digest!==base?.digest || next.receipt?.actionId!==receipt?.actionId){
        clearShots();setSelected([]);setEditing(false);setSingleEdit(undefined);setCopies(copyOf(next.receipt));
      }
      setOverview(next);
      if(next.receipt?.state==="ready")await readReady(role,next.receipt,signal);
    });
    setChecking(false);
  }
  async function verifySingleEdit(expected:SingleCopyReview,signal:AbortSignal) {
    try {
      const fresh=await readGallery(binding,signal);
      if(signal.aborted)return undefined;
      if(!singleCopyStillCurrent(fresh,expected))throw new AIWorkbenchError("GALLERY_CHANGED");
      return fresh;
    }catch(error){
      if(!signal.aborted){
        clearShots();setSelected([]);setEditing(false);setSingleEdit(undefined);setOverview(undefined);
      }
      throw error;
    }
  }
  async function beginSingle() {
    if(!quick||active.current||!photo)return;
    setChecking(true);
    try {
      await run(async signal=>{
        const current=await verifySingleEdit(quick,signal);
        if(!current)return;
        clearShots();setCopies(copyOf(current.receipt));setOverview(current);
        setSingleEdit(quick);setEditing(true);
      });
    }finally{setChecking(false)}
  }
  function pick(next:GalleryRole){
    if(busy||singleEdit)return;
    if(next!==role)setPlacement(undefined);
    setRole(next);
    if(ready&&!editing)void run(signal=>readReady(next,ready,signal));
  }
  function chooseDetail(digest?:string){
    if(busy||!detailChoices?.length||digest===detailDigest||digest&&!detailChoices.some(choice=>choice.digest===digest))return;
    clearShots();
    if(ready&&!editing)setCopies(copyOf(ready));
    setDetailDigest(digest);setEditing(!!ready||editing);setRole(digest?"detail":"main");
  }
  function setCopy(next:GalleryCopy){
    setDraftShots(previous=>{const next={...previous};delete next[role];return next});
    setCopies(previous=>({...previous,[role]:next}));
    if(role==="benefits"&&!next.lines?.length)setPlacement(undefined);
  }
  async function togglePlacement(){
    if(busy||!basis||!placementOwner)return;
    if(placing){setPlacement(undefined);return}
    await run(async signal=>{
      // Request a fresh clean preview of the same current, authorized slot.
      // Never reuse an archived PNG or use this token as a reviewed preview.
      const clean=await previewGallery(binding,basis.digest,undefined,"benefits",{title:""},signal);
      if(signal.aborted)return;
      if(!clean.photoFrame){setProblem("暂时无法在图上定位，可以手动调整箭头位置。");return}
      setPlacement({owner:placementOwner,frame:clean.photoFrame,url:urlFor(clean.blob),line:0});
    });
  }
  function moveArrow(point:{x:number;y:number}){
    const line=benefitLines[arrowLine];
    if(busy||!placing||!line||line.x===point.x&&line.y===point.y)return;
    setCopy({...copies.benefits,lines:benefitLines.map((item,index)=>index===arrowLine?{...item,...point}:item)});
  }
  function focusArrowNumbers(){
    const details=positionInputs.current[arrowLine];
    if(!details)return;
    details.open=true;
    details.querySelector("input")?.focus();
  }
  function switchEditor(turnOn:boolean){
    if(!ready)return;
    clearShots();setCopies(copyOf(ready));setEditing(turnOn);setSingleEdit(undefined);
    if(turnOn&&moreReady){const newlyReady=available.find(item=>!readyRoles.includes(item));if(newlyReady)setRole(newlyReady)}
    if(!turnOn){
      setDetailDigest(undefined);
      const originalRole=readyRoles.includes(role)?role:readyRoles[0];
      if(originalRole){setRole(originalRole);void run(signal=>readReady(originalRole,ready,signal))}
    }
  }
  async function previews(roles:GalleryRole[]){
    if(!basis||!editable||roles.some(name=>!toReview.includes(name))||
      singleEdit&&(!textChange||roles.length!==1||roles[0]!==singleEdit.role))return;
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
        if(!signal.aborted){
          setDraftShots(previous=>({...previous,...staged}));
          if(roles.includes("benefits"))setPlacement(undefined);
        }
      }catch(error){Object.values(staged).forEach(shot=>forget(shot.url));throw error}
    });
  }
  function applyReceipt(value:GalleryReceipt,submitted:GallerySave){
    if(!matchesReview(value,submitted))throw new AIWorkbenchError("GALLERY_CHANGED");
    setMayResume(false);
    if(value.state!=="pending"){save(storageKey);setPending(undefined)}
    clearShots();setSelected([]);setEditing(false);setSingleEdit(undefined);setCopies(copyOf(value));
    setOverview(previous=>({...previous,basis:keepApprovedDetail(previous?.basis,value),receipt:value}));
  }
  async function saveReviewed(body:GallerySave,signal:AbortSignal) {
    try{save(storageKey,body)}catch{setProblem("无法在此浏览器保留保存状态；请检查浏览器存储后再试。");return}
    setPending(body);
    const value=await confirmGallery(binding,body,signal);
    if(signal.aborted)return;
    applyReceipt(value,body);
    if(value.state==="ready")await readReady(role,value,signal);
  }
  async function submitSingle(){
    if(!singleEdit||!editable||!textChange||pending||active.current)return;
    const draft=draftShots[singleEdit.role];
    if(!draft)return;
    setChecking(true);
    try {
      await run(async signal=>{
        const current=await verifySingleEdit(singleEdit,signal);
        if(!current)return;
        const body=singleCopyRequest(current,singleEdit,crypto.randomUUID(),copies[singleEdit.role],draft.digest);
        if(!body)throw new AIWorkbenchError("GALLERY_CHANGED");
        await saveReviewed(body,signal);
      });
    }finally{setChecking(false)}
  }
  async function submit(){
    if(singleEdit||!editable||!basis||!draftMode||previewed.length!==toReview.length||pending)return;
    const slots:GalleryReviewSlot[]=toReview.map(name=>({role:name,copy:copies[name],
      digest:draftShots[name]!.digest}));
    const base={actionId:crypto.randomUUID(),basisDigest:basis.digest,parentActionId:ready?.actionId,slots};
    const body:GallerySave=planned&&basis.storyboardIdentity?{...base,storyboardApproval:{
      mode:"product-gallery-storyboard-archive-v1",identity:basis.storyboardIdentity,missing}}:base;
    await run(signal=>saveReviewed(body,signal));
  }
  function applyKnownAction(value:GalleryReceipt, actionId:string) {
    if(value.actionId!==actionId)throw new AIWorkbenchError("GALLERY_CHANGED");
    if(pending){
      applyReceipt(value,pending);
    }else{
      setMayResume(false);
      clearShots();setSelected([]);setEditing(false);setSingleEdit(undefined);setCopies(copyOf(value));
      setOverview(previous=>({...previous,basis:keepApprovedDetail(previous?.basis,value),receipt:value}));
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
        if(last?.actionId===action){
          // The save committed between the two authorized reads. Apply the
          // same original-request checks as for an action lookup hit.
          value=last;
        }else if(!signal.aborted&&canEdit&&current.basis&&last?.state!=="pending"&&parent===pending.parentActionId){
          if(withDetail(current.basis,pending.basisDigest)?.digest===pending.basisDigest){
            setMayResume(true);setProblem("未找到这一次的保存记录。可以用原内容继续，不会新建另一条操作。");
            return;
          }
          let retired;
          try{retired=await retireGalleryOutline(binding,pending,signal)}
          catch(error){
            if(!signal.aborted&&error instanceof AIWorkbenchError&&error.code==="GALLERY_CHANGED"){
              setProblem("暂不能确认这次旧保存已结束。原操作已保留，不会重新发送。");
              return;
            }
            throw error;
          }
          if(signal.aborted)return;
          if(retired.actionId!==action||retired.basisDigest!==pending.basisDigest||retired.disposition!=="retired")
            throw new AIWorkbenchError("GALLERY_CHANGED");
          // Only the durable exact-action receipt releases the local record.
          save(storageKey);setPending(undefined);setMayResume(false);clearShots();
          setEditing(false);setSingleEdit(undefined);setOverview(undefined);
          const fresh=await readGallery(binding,signal);
          if(!signal.aborted){setOverview(fresh);setCopies(copyOf(fresh.receipt));
            setProblem("旧预览已安全结束。重新预览后再保存。");}
          return;
        }else throw error;
      }
      if(signal.aborted)return;
      applyKnownAction(value,action);
      if(value.state==="ready")await readReady(role,value,signal);
    });
  }
  async function verifyWrittenCopy(){
    if(receipt?.state!=="pending"||!canRecover)return;
    const action=receipt.actionId;
    await run(async signal=>{
      let value:GalleryReceipt;
      try { value=await recoverGalleryAction(binding,action,signal); }
      catch(error) {
        if(!signal.aborted&&error instanceof AIWorkbenchError&&(error.code==="NOT_FOUND"||error.code==="FORBIDDEN")){
          setOverview(previous=>previous?.receipt?.actionId===action?
            {...previous,receipt:{...previous.receipt,recoveryAllowed:undefined}}:previous);
        }
        throw error;
      }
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
      {needsPrevious&&!pending&&<Button size="sm" variant="outline" disabled={busy} onClick={()=>void readPrevious()}>查看上个已保存版本</Button>}
      {(pending||receipt?.state==="pending")&&<div className="flex flex-wrap items-center gap-2" role="status">
        <span>这套图的保存结果待确认。</span>
        <Button size="sm" variant="outline" disabled={busy} onClick={()=>void checkSubmission()}>核对保存结果</Button>
        {canRecover&&
          <Button size="sm" variant="outline" disabled={busy} onClick={()=>void verifyWrittenCopy()}>处理待确认</Button>}
        {mayResume&&pending&&canEdit&&<Button size="sm" variant="outline" disabled={busy} onClick={()=>void retryMissing()}>继续原保存</Button>}
      </div>}
      {basis&&!enough&&(!ready||editing)&&<p role="status" className="text-muted-foreground">已准备 {available.length} / 5 张。{planned&&available.length?"可先保存已就绪的图片，缺项不会混进包里。":basis.slots[4]?.available?"确认余图后再检查。":"本版缺少已确认的商品规格。录入商品时请补上实际规格；不会根据图片猜测。"}</p>}
      {ready&&!editing&&approval?.missing.length?<p role="status" className="text-muted-foreground">上一版未包含：{approval.missing.map(name=>names[name]).join("、")}。</p>:null}
      {!basis&&!receipt&&!problem&&<p role="status">正在核对图片。</p>}
      {checking&&<p role="status">正在核对图片。</p>}
      {!checking&&!needsPrevious&&(basis||ready)&&!pending&&receipt?.state!=="pending"&&<>
        {planned&&!readyRoles.includes("detail")&&!available.includes("detail")&&<p className="text-xs text-muted-foreground">
          {detailChoices?.length?"还没确认近拍。": "这套图没有可用的近拍。"}{ready?"可以先下载其余图片。":"可以先保存其余图片。"}
        </p>}
        {detailChoices?.length?<details className="rounded-md border p-2.5">
          <summary className="cursor-pointer text-sm">{detailDigest?"已选择近拍":"从已存原图选择近拍"}</summary>
          <p className="mt-2 text-xs text-muted-foreground">只选能看清材质或结构的实拍近照。</p>
          <ul className="mt-2 grid grid-cols-2 gap-2 sm:grid-cols-4">
            {detailChoices.map(choice=><li key={choice.digest}>
              <button type="button" disabled={busy} aria-pressed={detailDigest===choice.digest} aria-label={"确认原图 "+choice.number+" 是近拍"}
                className="grid w-full gap-1 rounded-md border p-1.5 text-xs aria-pressed:border-primary aria-pressed:bg-primary/10"
                onClick={()=>chooseDetail(choice.digest)}>
                <Image unoptimized alt="" width={112} height={112} src={"/api/image-proxy?url="+encodeURIComponent(choice.image)}
                  className="aspect-square w-full rounded bg-white object-contain"/>
                <span className="min-h-7">原图 {choice.number}</span>
              </button>
            </li>)}
          </ul>
          {detailDigest&&<Button size="sm" variant="ghost" disabled={busy} onClick={()=>chooseDetail()}>这次不加近拍</Button>}
        </details>:null}
        <ol className="grid grid-cols-2 gap-1.5 sm:grid-cols-5">
          {galleryRoles.map((name,i)=>{const enabled=draftMode?available.includes(name):readyRoles.includes(name);
            return <li key={name} className="min-w-0">
              <button type="button" aria-pressed={name===role} disabled={busy||!enabled||!!singleEdit}
                className="w-full rounded-md border px-2 py-2 text-left text-xs hover:bg-muted aria-pressed:border-foreground aria-pressed:bg-muted disabled:opacity-60"
                onClick={()=>pick(name)}>
                {i+1}. {names[name]}{!enabled?" · 待补":draftShots[name]?" · 已预览":""}
              </button>
            </li>})}
        </ol>
        <div className="grid items-start gap-3 sm:grid-cols-2">
          {placing?<GalleryArrowPlacement url={placing.url} frame={placing.frame} lines={benefitLines} active={arrowLine}
            busy={busy} onSelect={line=>setPlacement({...placing,line})} onMove={moveArrow} onKeyboard={focusArrowNumbers}/>:photo?<div className="overflow-hidden rounded-md border bg-muted">
            {/* Private, verified object URL; not a Next image or external URL. */}
            {/* eslint-disable-next-line @next/next/no-img-element */}
            <img alt={names[role]+"预览"} src={photo} className="aspect-square w-full object-contain"/>
          </div>:<div className="flex min-h-24 items-center justify-center rounded-md border border-dashed px-3 text-center text-xs text-muted-foreground">{notes[role]}</div>}
          <div className="min-w-0 space-y-2">
            <h4 className="font-medium">{names[role]}</h4>
            {singleEdit&&<p className="text-sm text-muted-foreground">只改这张的标题或已有说明，不移动箭头，不改原图。其余图片沿用已保存版本。</p>}
            {slot?.facts?.length?<dl className="grid grid-cols-[auto_1fr] gap-x-2 text-xs">
              {slot.facts.map(fact=><div key={fact.label} className="contents"><dt className="text-muted-foreground">{fact.label}</dt><dd>{fact.value}</dd></div>)}</dl>:null}
            {draftMode&&editable&&available.includes(role)&&role!=="main"&&<>
              <label className="block space-y-1 text-xs"><span>标题（英文，可留空）</span><input className={textInput}
                ref={singleEdit?titleInput:undefined} maxLength={53} value={copies[role].title} disabled={busy} onChange={event=>setCopy({...copies[role],title:event.target.value})}/></label>
              {role!=="specifications"&&(singleEdit?(copies[role].lines??[]).map((_,index)=>index):[0,1]).map(index=>{
                const lines=copies[role].lines??[],line=lines[index]??{text:""};
                return <div key={index} className="space-y-1">
                  <label className="block space-y-1 text-xs"><span>{role==="benefits"?"卖点":"说明"} {index+1}（英文{singleEdit?"":"，可留空"}）</span>
                    <input className={textInput} maxLength={41} value={line.text} disabled={busy||!singleEdit&&index>0&&!lines[0]?.text}
                    onChange={event=>{
                      const value=event.target.value,next=[...lines];
                      if(singleEdit)next[index]={...line,text:value};
                      else if(!value)next.splice(index,1);
                      else next[index]={...line,text:value,...(role==="benefits"&&!line.x?{x:index===0?320:680,y:index===0?285:655}:{})};
                      setCopy({...copies[role],lines:next.length?next:undefined});
                    }}/></label>
                  {!singleEdit&&role==="benefits"&&line.text&&<details ref={node=>{positionInputs.current[index]=node}}
                    className="text-xs text-muted-foreground">
                    <summary>调整箭头位置</summary><div className="mt-1 grid grid-cols-2 gap-2">
                      {(["x","y"] as const).map(axis=><label key={axis} className="space-y-1"><span>{axis==="x"?"横向":"纵向"}位置</span>
                        <input className={textInput} type="number" min={5} max={95} step={0.1} value={(line[axis]??50)/10} disabled={busy}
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
              <Button size="sm" variant="outline" disabled={busy||!available.includes(role)||!!draftShots[role]||!!singleEdit&&!textChange} onClick={()=>void previews([role])}>预览这张</Button>
              {placementOwner&&<Button size="sm" variant="ghost" className="min-h-11" aria-expanded={!!placing}
                disabled={busy} onClick={()=>void togglePlacement()}>{placing?"结束定位":"在图上定位箭头"}</Button>}
              {editing&&<Button size="sm" variant="ghost" disabled={busy} onClick={()=>switchEditor(false)}>取消修改</Button>}
            </div>}
            {!editing&&photo&&<GalleryReviewPanel key={(ready?.actionId??draftShots[role]?.digest??"draft")+":"+role}
              role={role} family={family} canCorrect={!!quick&&!busy} onCorrect={()=>void beginSingle()}
              origin={ready&&readyShot?.actionId===ready.actionId&&readyShot.role===role
                ?<GalleryOriginControl key={storageKey+":"+ready.actionId+":"+ready.basisDigest+":"+role}
                  binding={binding} receipt={ready} role={role}/>:undefined}/>}
            {ready&&!editing&&<div className="flex flex-wrap gap-2">
              <Button size="sm" variant="outline" disabled={busy||!readyRoles.includes(role)} onClick={()=>void exportFiles(true)}>下载这张</Button>
              {editable&&<Button size="sm" variant="ghost" disabled={busy} onClick={()=>switchEditor(true)}>{moreReady?"核对新就绪图片":"调整整套"}</Button>}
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
        </div>:singleEdit?<div className="flex flex-wrap items-center justify-between gap-2 border-t pt-3">
          <p role="status" className="text-sm text-muted-foreground">{draftShots[role]?"已预览这张；其他已保存的图片不变。":"预览后才可保存这一张的修改。"}</p>
          <Button size="sm" disabled={busy||!!pending||!textChange||!draftShots[role]} onClick={()=>void submitSingle()}>保存这张的修改</Button>
        </div>:editable?<div className="flex flex-wrap items-center justify-between gap-2 border-t pt-3">
          <p role="status" className="text-xs text-muted-foreground">已核对 {previewed.length} / {toReview.length} 张{editing?" · 保存后保留上一版":""}</p>
          {previewed.length<toReview.length?<Button size="sm" variant="outline" disabled={busy} onClick={()=>void previews(toReview)}>{planned&&missing.length?"预览已就绪图片":"预览整套"}</Button>:
            <Button size="sm" disabled={busy||!!pending} onClick={()=>void submit()}>{planned&&missing.length?"只保存已就绪图片":"确认并保存套图"}</Button>}
        </div>:null}
      </>}
    </>}
  </section>;
}
