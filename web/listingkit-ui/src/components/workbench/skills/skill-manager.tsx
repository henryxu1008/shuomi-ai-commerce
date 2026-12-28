"use client";
import {useCallback,useEffect,useId,useMemo,useRef,useState,type ReactNode} from "react";
import {z} from "zod";
import Link from "next/link";
import {Button} from "@/components/ui/button";
import {Checkbox} from "@/components/ui/checkbox";
import {skillRequest,skillError,SkillError,type SkillScope} from "@/lib/api/skill";
import * as s from "@/lib/contracts/skill";
import {skillLaunchHref} from "@/lib/contracts/skill-launch";
import {ResourceDialog} from "../resources/resource-dialog";
import {CreationBlocked} from "../resources/pending-creation";
import {hasPendingCreate, withSkillCreate, type SkillIntent} from "./pending-create";
import styles from "./skills.module.css";
const example="---\nname: product-title-normalization\ndescription: Normalize and translate product titles using saved product facts.\n---\n# Product title normalization\nUse only saved product facts. Keep supported brand, model, material and measurements.\nTranslate to the selected language and remove repeated promotional words.\nDo not invent brands, certifications, sales, profit or missing specifications.\nWhen required facts are missing, return unresolved questions instead of a usable title.\nReturn the original required structured candidate; change only the selected title.\n";
type RecoverySource={space:s.SkillSpace;ref:ReturnType<typeof s.skillRef>};
type Intent=SkillIntent&{source?:RecoverySource;scopeKey:string};
function originalOfficialCopy(intent:Intent,scopeKey:string){
 return intent.scopeKey===scopeKey&&intent.method==="POST"&&(intent.path==="personal/copy"||intent.path==="organization/copy")&&intent.source?.space==="official"&&intent.source.ref.ownerKind==="PLATFORM"&&intent.source.ref.ownerId==="official";
}
const sourceFor=(space:s.SkillSpace,v:s.SkillVersion):RecoverySource=>({space,ref:s.skillRef(v)});
async function checkRecoverySource(scope:SkillScope,source:RecoverySource,signal:AbortSignal){
 const {space,ref}=source;
 const current=await skillRequest(scope,`${space}/${ref.id}/versions/${ref.version}`,s.skillProjectionSchema,{signal});
 const actual=s.skillRef(current.version);
 // Read authorization and immutable identity are sufficient for an original receipt recheck.
 // Editing permission only controls visibility of an unsaved version body.
 if(actual.id!==ref.id||actual.version!==ref.version||actual.digest!==ref.digest||actual.ownerId!==ref.ownerId||actual.ownerKind!==ref.ownerKind||actual.policyVersion!==ref.policyVersion)throw new SkillError("SKILL_FORBIDDEN");
 return current.canEdit;
}
type Share=z.infer<typeof s.skillShareSchema>;
const shareStates={SUBMITTED:"待审批",WITHDRAWN:"已撤回",APPROVED:"已批准",REJECTED:"已拒绝"};
function matchesSource(share:Share,version:s.SkillVersion){
 const source=share.source,ref=s.skillRef(version);
 return version.state!=="REVOKED"&&ref.id===source.id&&ref.ownerKind===source.ownerKind&&ref.ownerId===source.ownerId&&
  ref.version===source.version&&ref.digest===source.digest&&ref.policyVersion===source.policyVersion;
}
const states:Record<string,string>={DRAFT:"草稿",READY:"已发布",ENABLED:"已启用",DISABLED:"已停用",REVOKED:"已撤销"};
const skillName=(v:s.SkillVersion)=>v.package.displayName||v.package.name;
const imageBriefMissing=(v:s.SkillVersion)=>v.package.target==="product-image"&&!(v.package.files??[]).some(f=>f.path==="references/visual-brief.md"&&f.text.trim()&&new TextEncoder().encode(f.text).length<=4096);
// Presentation order applies only to actual returned rows; it never supplies
// missing templates, state, permissions or executable package material.
const skillPurpose = (target?: string) => target === "chat-text" ? "Chat 文字处理" : target === "product-image" ? "商品图片" : target === "skill-authoring" ? "技能创作" : "商品标题";
const officialOrder=["product-title-organize","product-title-localize","product-title-shorten","product-image-standard","product-image-scene","product-image-details"];
const officialPosition=(item:s.SkillProjection)=>{const index=officialOrder.indexOf(item.version.package.name);return index<0?officialOrder.length:index};
function SkillList({values,catalog,presentation,disabled,showPurpose,onSelect}:{values:s.SkillProjection[];catalog:boolean;presentation:"page"|"dialog";disabled:boolean;showPurpose:boolean;onSelect:(item:s.SkillProjection,element:HTMLButtonElement)=>void}) {
 return <ul className={`${styles.list}${catalog?` ${styles.catalog}`:""}`}>{values.map(item=>{
  const version=item.version;
  const meta=presentation==="page" ? [showPurpose&&skillPurpose(version.package.target),version.state!=="ENABLED"&&states[version.state],!item.canCopy&&"不可复制"].filter(Boolean).join(" · ") : `v${version.version} · ${states[version.state]} · ${catalog?(item.canCopy?"可复制":"仅查看"):version.visibility==="SHARED"?"已共享":"私有"}`;
  return <li key={version.skill.id}><button aria-haspopup="dialog" disabled={disabled} onClick={e=>onSelect(item,e.currentTarget)}><strong>{skillName(version)}</strong>{presentation==="page"&&<span className={styles.versionAction} aria-hidden="true">→</span>}<small>{version.package.description}</small>{meta&&<span className={styles.versionMeta}>{meta}</span>}</button></li>;
 })}</ul>;
}
export function SkillManagerTrigger({scope,space,canConfigure=false}:{scope:SkillScope;space:"personal"|"organization";canConfigure?:boolean}){
 const [open,setOpen]=useState(false);
 return <><Button variant="outline" onClick={()=>setOpen(true)}>{space==="personal"?"我的技能":"团队技能"}</Button><SkillManager key={JSON.stringify([scope.userId,scope.organizationId,canConfigure])} scope={scope} home={space} canConfigure={canConfigure} open={open} onClose={()=>setOpen(false)}/></>;
}
export function SkillManager({scope:receivedScope,home,canConfigure=false,open=true,onClose,initialSpace=home,presentation="dialog",maintenance=false,initialSkillId,renderPage}:{scope:SkillScope;home:"personal"|"organization";canConfigure?:boolean;open?:boolean;onClose?:()=>void;initialSpace?:s.SkillSpace;presentation?:"dialog"|"page";maintenance?:boolean;initialSkillId?:string;renderPage?:(content:ReactNode, canManageOfficial:boolean)=>ReactNode}){
 const scope=useMemo(()=>({userId:receivedScope.userId,organizationId:receivedScope.organizationId}),[receivedScope.userId,receivedScope.organizationId]);
 const scopeKey=JSON.stringify([scope.userId,scope.organizationId]);
 const dialog=useRef<HTMLDialogElement>(null),request=useRef<AbortController|null>(null),active=useRef(true),cursorHistory=useRef<Set<string>>(new Set()),id=useId();
 const [space,setSpace]=useState<s.SkillSpace>(initialSpace),[items,setItems]=useState<s.SkillProjection[]>([]),[next,setNext]=useState(""),[info,setInfo]=useState<z.infer<typeof s.skillInfoSchema>|null>(null),[selected,setSelected]=useState<s.SkillProjection|null>(null),[versions,setVersions]=useState<s.SkillVersion[]>([]);
 const [purpose,setPurpose]=useState<"all"|"product-title"|"product-image"|"chat-text">("all"),[search,setSearch]=useState("");
 const [editing,setEditing]=useState(false),[files,setFiles]=useState<z.infer<typeof s.skillFileSchema>[]>([]),[allowCopy,setCopy]=useState(false),[allowExport,setExport]=useState(false),[busy,setBusy]=useState(false),[failure,setFailure]=useState(""),[message,setMessage]=useState(""),[pending,setPending]=useState<Intent|null>(null),[consent,setConsent]=useState(false);
 const [shares,setShares]=useState<Share[]>([]),[preview,setPreview]=useState<{share:Share;version:s.SkillVersion}|null>(null),[policy,setPolicy]=useState<z.infer<typeof s.skillAdmissionSchema>|null>(null);
 // The stable read callback must inspect the current intent, not the render that opened the library.
 const pendingRef=useRef<Intent|null>(null);
 const [pendingInputVisible,setPendingInputVisible]=useState(false);
 const [hiddenCopy,setHiddenCopy]=useState(false);
 function rememberPending(value:Intent|null){pendingRef.current=value;setPending(value)}
 const [organizationCanCreate,setOrganizationCanCreate]=useState(false);
 const [retainedCreate,setRetainedCreate]=useState(false);
 const headingRef=useRef<HTMLHeadingElement>(null), editorTitleRef=useRef<HTMLHeadingElement>(null), errorRef=useRef<HTMLParagraphElement>(null), versionReadFailed=useRef(false), skillTrigger=useRef<HTMLButtonElement>(null), detailWasOpen=useRef(false), closeDetailRequested=useRef(false), recoveryRef=useRef<HTMLButtonElement>(null);
 const [guided,setGuided]=useState(false),[guide,setGuide]=useState({name:"product-title-normalization",displayName:"",target:"product-title",visualBrief:"",description:"Normalize and translate product titles using saved product facts.",body:example.split("\n---\n")[1]});
 const importedBrief=useRef(false);
 const fileRead=useRef<AbortController|null>(null);
 const initialSkillRead=useRef(false);
 function updateGuide(next:typeof guide){if([...next.description].length>1024)return;setGuide(next);const metadata=maintenance&&space==="official"?`\nmetadata:\n  listingkit-method-v1: ${JSON.stringify(next.target)}\n  listingkit-display-name: ${JSON.stringify(next.displayName)}`:"";let updated=files.map(f=>f.path==="SKILL.md"?{...f,text:`---\nname: ${JSON.stringify(next.name)}\ndescription: ${JSON.stringify(next.description)}${metadata}\n---\n${next.body}`}:f);if(maintenance&&space==="official"){const briefPath="references/visual-brief.md";if(next.target==="product-image"){updated=updated.filter(f=>f.path!==briefPath);if(next.visualBrief.trim())updated.push({path:briefPath,text:next.visualBrief})}else if(!importedBrief.current)updated=updated.filter(f=>f.path!==briefPath)}setFiles(updated);setMessage("")}
 useEffect(()=>{active.current=true;return()=>{active.current=false;request.current?.abort()}},[]);
 useEffect(()=>{const element=dialog.current,previous=document.activeElement;if(open&&presentation==="dialog"){element?.showModal();return()=>{element?.close();if(previous instanceof HTMLElement&&previous.isConnected)previous.focus()}}},[open,presentation]);
 function switchSpace(next:s.SkillSpace){if(next!==space){setPurpose("all");setSearch("");setSpace(next)}}
 const readPage=useCallback(async(cursor="")=>{
  request.current?.abort();const c=new AbortController();request.current=c;setBusy(true);setFailure("");setSelected(null);setEditing(false);setPreview(null);setShares([]);setOrganizationCanCreate(false);
  setRetainedCreate(hasPendingCreate(scope,space));setHiddenCopy(false);
  try{const [configuration,page,organizationInfo]=await Promise.all([skillRequest(scope,`${space}/info`,s.skillInfoSchema,{signal:c.signal}),skillRequest(scope,`${space}?limit=20${cursor?`&cursor=${cursor}`:""}`,s.skillPageSchema,{signal:c.signal}),space==="official"&&scope.organizationId?skillRequest(scope,"organization/info",s.skillInfoSchema,{signal:c.signal}).catch(()=>null):Promise.resolve(null)]);const loaded=[...page.items],seen=cursor&&presentation==="page"?new Set(cursorHistory.current):new Set<string>();if(seen.has(cursor))throw new SkillError("SKILL_UNAVAILABLE");seen.add(cursor);let nextCursor=page.nextCursor;for(let i=1;presentation==="page"&&nextCursor&&i<5;i++){if(seen.has(nextCursor))throw new SkillError("SKILL_UNAVAILABLE");seen.add(nextCursor);const following=await skillRequest(scope,`${space}?limit=20&cursor=${encodeURIComponent(nextCursor)}`,s.skillPageSchema,{signal:c.signal});loaded.push(...following.items);nextCursor=following.nextCursor}if(nextCursor&&seen.has(nextCursor))throw new SkillError("SKILL_UNAVAILABLE");if(c.signal.aborted||!active.current)return;cursorHistory.current=seen;setInfo(configuration);setItems(previous=>presentation==="page"&&cursor?[...previous,...loaded.filter(item=>!previous.some(old=>old.version.skill.id===item.version.skill.id))]:loaded);setNext(nextCursor);setOrganizationCanCreate(organizationInfo?.available===true&&organizationInfo.canCreate);if(space==="personal"&&initialSkillId&&!initialSkillRead.current&&!cursor){
       initialSkillRead.current=true;
       const [value,history]=await Promise.all([skillRequest(scope,`personal/${initialSkillId}/versions/1`,s.skillProjectionSchema,{signal:c.signal}),skillRequest(scope,`personal/${initialSkillId}/versions`,s.skillVersionsSchema,{signal:c.signal})]);
       if(!c.signal.aborted&&active.current){setSelected(value);setVersions(history.items)}
     }
     const retained=pendingRef.current;
     if(retained&&retained.scopeKey!==scopeKey)throw new SkillError("IDENTITY_CONTEXT_CHANGED");
     let hiddenOriginalCopy=false;
     if(space==="organization"){
       const admission=await skillRequest(scope,"organization/admission",s.skillAdmissionSchema,{signal:c.signal});
       if(!c.signal.aborted&&active.current)setPolicy(admission);
       if(retained?.path==="organization/admission"&&!admission.canConfigure)throw new SkillError("SKILL_FORBIDDEN");
     }
     if(retained?.source){
       try{
         const mayDisplayInput=await checkRecoverySource(scope,retained.source,c.signal);
         if(!c.signal.aborted&&active.current)setPendingInputVisible(mayDisplayInput);
       }catch(e){
         // A revoked official source can legitimately be unreadable after its copy committed.
         // Do not display that source; only the original scoped key can recheck the command.
         if(!originalOfficialCopy(retained,scopeKey)||space!=="official"||!(e instanceof SkillError)||e.code!=="SKILL_NOT_FOUND")throw e;
         hiddenOriginalCopy=true;
       }
     }
     if(retained?.path.endsWith("/copy")||retained?.path==="organization/shares"){
       const target=retained.path.split("/")[0];
       const destination=target===space?configuration:target==="organization"&&organizationInfo?organizationInfo:await skillRequest(scope,target+"/info",s.skillInfoSchema,{signal:c.signal});
       // Share checks organization use before receipt lookup; copy checks new creation rights after it.
       if(!destination.available||retained.path==="organization/shares"&&!destination.canCreate)throw new SkillError("SKILL_FORBIDDEN");
     }
     if(hiddenOriginalCopy&&retained?.source){
       // Even a personal-copy receipt must be offered only in its original UI context.
       if(!configuration.available||scope.organizationId&&!organizationInfo?.available)throw new SkillError("SKILL_FORBIDDEN");
       if(!c.signal.aborted&&active.current){
         const sourceId=retained.source.ref.id;
         setItems(old=>old.filter(item=>item.version.skill.id!==sourceId));
         setVersions([]);setSelected(null);setPendingInputVisible(false);setHiddenCopy(true);
       }
     }
   }
  catch(e){if(!c.signal.aborted&&active.current){setInfo(null);setItems([]);setNext("");setPolicy(null);setFailure(skillError(e))}}finally{if(!c.signal.aborted&&active.current)setBusy(false)}
 },[scope,scopeKey,space,presentation,initialSkillId]);
 useEffect(()=>{
  const refresh=()=>setRetainedCreate(hasPendingCreate(scope,space));
  window.addEventListener("storage",refresh);
  return()=>window.removeEventListener("storage",refresh);
 },[scope,space]);
 useEffect(()=>{let cancelled=false;queueMicrotask(()=>{if(open&&!cancelled)void readPage()});return()=>{cancelled=true;request.current?.abort()}},[open,readPage]);
 async function readVersion(v:s.SkillVersion){
  request.current?.abort();const c=new AbortController();request.current=c;setBusy(true);setFailure("");setMessage("");setEditing(false);setPreview(null);setConsent(false);
  try{const [value,history]=await Promise.all([skillRequest(scope,`${space}/${v.skill.id}/versions/${v.version}`,s.skillProjectionSchema,{signal:c.signal}),skillRequest(scope,`${space}/${v.skill.id}/versions`,s.skillVersionsSchema,{signal:c.signal})]);if(!c.signal.aborted&&active.current){setSelected(value);setVersions(history.items)}}catch(e){if(!c.signal.aborted&&active.current){setSelected(null);setVersions([]);setItems([]);setInfo(null);versionReadFailed.current=true;setFailure(skillError(e))}}finally{if(!c.signal.aborted&&active.current)setBusy(false)}
 }
 function edit(v?:s.SkillProjection){const freshOfficial=maintenance&&space==="official"&&!v;importedBrief.current=false;setSelected(v??null);setFiles(v?.version.package.files??[{path:"SKILL.md",text:freshOfficial?'---\nname: ""\ndescription: ""\nmetadata:\n  listingkit-method-v1: "product-title"\n  listingkit-display-name: ""\n---\n':example}]);setGuided(!v);setGuide(freshOfficial?{name:"",displayName:"",target:"product-title",visualBrief:"",description:"",body:""}:{name:"product-title-normalization",displayName:"",target:"product-title",visualBrief:"",description:"Normalize and translate product titles using saved product facts.",body:example.split("\n---\n")[1]});setCopy(v?.version.allowCopy??freshOfficial);setExport(v?.version.allowExport??freshOfficial);setEditing(true);setMessage("");setFailure("");setPreview(null)}
 async function validate(){if(maintenance&&guided&&guide.target==="product-image"&&(!guide.visualBrief.trim()||new TextEncoder().encode(guide.visualBrief).length>4096)){setFailure("请填写图片生成说明，内容不能超过 4 KB。");return}setBusy(true);setFailure("");try{const p=s.skillInputSchema.parse({files,allowCopy,allowExport});const r=await skillRequest(scope,`${space}/validate`,s.skillValidationSchema,{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify(p)});if(active.current)setMessage(maintenance?(guided?"格式检查通过。":"格式检查通过。保存草稿后请确认用途及图片生成说明。"):`格式检查通过 · ${r.fileCount} 个文件；尚未测试模型质量。`)}catch(e){if(active.current)setFailure(skillError(e))}finally{if(active.current)setBusy(false)}}
 async function mutate(intent:Intent,schema:z.ZodType=s.skillReceiptSchema){
  if(busy||fileRead.current||intent.scopeKey!==scopeKey||pending&&intent!==pending)return;
  const c=new AbortController();
  request.current?.abort();request.current=c;setBusy(true);setFailure("");setMessage("");setPreview(null);
  try{
   if(hiddenCopy){
    if(!pending||!originalOfficialCopy(intent,scopeKey))throw new SkillError("SKILL_FORBIDDEN");
    if(scope.organizationId){
     const current=await skillRequest(scope,"organization/info",s.skillInfoSchema,{signal:c.signal});
     if(!current.available)throw new SkillError("SKILL_FORBIDDEN");
    }
   }
   await withSkillCreate(scope,intent,!!pending,async marker=>{
    if(c.signal.aborted||!active.current)return;
    try{
     const command=marker?{...intent,key:marker.key}:intent;
     if(!pending)setPendingInputVisible(true);
     rememberPending(command);
     await skillRequest(scope,command.path,schema,{method:command.method,headers:{"Content-Type":"application/json","Idempotency-Key":command.key,...(command.revision!==undefined?{"If-Match":`"${command.revision}"`}:{})},body:JSON.stringify(command.payload),signal:c.signal});
     if(c.signal.aborted||!active.current)return;
     marker?.clear();
     rememberPending(null);setMessage("操作已保存，请读取当前版本。");await readPage();
    }catch(e){
     if(c.signal.aborted||!active.current)return;
     setFailure(skillError(e));
     if(e instanceof SkillError&&["AUTHENTICATION_REQUIRED","IDENTITY_CONTEXT_CHANGED","ORGANIZATION_CONTEXT_CHANGED","ORGANIZATION_ACCESS_REVOKED"].includes(e.code)){
      clearSkillView();
      if(pending||marker?.replay)return;
     }
     // A denied retry is not proof that the original write failed. Hide stale data and
     // require a fresh authorized read; a first explicit refusal is still definitive.
     // Share also reports missing organization use permission as SKILL_INVALID.
     if((pending||marker?.replay)&&e instanceof SkillError&&
      (["FORBIDDEN","PERMISSION_DENIED","SKILL_FORBIDDEN"].includes(e.code)||intent.path==="organization/shares"&&e.code==="SKILL_INVALID")){clearSkillView();return}
     if(!marker?.replay&&e instanceof SkillError&&!e.unknown){
      try{marker?.clear()}catch{setFailure("暂时无法核对原请求编号，请检查浏览器存储后再试。");return}
      rememberPending(null);
     }
    }
   },c.signal);
  }catch(error){
   if(!c.signal.aborted&&active.current){
    if(hiddenCopy&&error instanceof SkillError)clearSkillView();
    setFailure(error instanceof CreationBlocked?error.message:skillError(error));
   }
  }finally{if(active.current&&request.current===c)setBusy(false)}
 }
 const command=(path:string,payload:unknown,summary:string,revision?:number|string,method:"POST"|"PUT"="POST",schema:z.ZodType=s.skillReceiptSchema,source?:RecoverySource)=>void mutate({path,payload,summary,source,scopeKey,key:crypto.randomUUID(),revision:revision===undefined?undefined:String(revision),method},schema);
 const library=(target:s.SkillSpace)=>target==="personal"?"本人技能":target==="organization"?"企业 "+scope.organizationId+" 的团队技能":"官方模板";
 const original=(v:s.SkillVersion)=>`${library(space)}「${skillName(v)}」v${v.version}（${v.skill.id}）`;
 function changeVersion(v:s.SkillVersion,action:"publish"|"disable"|"enable"|"revoke"){
  const label={publish:"发布",disable:"停用",enable:"启用",revoke:"撤销"}[action];
  command(`${space}/${v.skill.id}/versions/${v.version}/${action}`,{},label+original(v),v.skill.revision,"POST",s.skillReceiptSchema,sourceFor(space,v));
 }
 function copyVersion(v:s.SkillVersion,to:"personal"|"organization"){
  command(`${to}/copy`,{source:s.skillRef(v),allowCopy:false,allowExport:false},`复制${original(v)}到${library(to)}，副本不允许复制或导出。`,undefined,"POST",s.skillReceiptSchema,sourceFor(space,v));
 }
 function updateAdmission(current:z.infer<typeof s.skillAdmissionSchema>["policy"]){
  const allowPersonal=!current.allowPersonal;
  command("organization/admission",{allowPersonal},`企业 ${scope.organizationId} · ${allowPersonal?"允许个人技能":"关闭个人技能准入"} · 原策略版本 ${current.revision}`,current.revision,"PUT",s.skillAdmissionSchema);
 }
 async function importFiles(input:FileList|null,reference:boolean){
  if(!input?.length||busy||pending||fileRead.current)return;
  // File.text cannot be cancelled. Invalidate this read together with the editor
  // and make the lock synchronous, including for a programmatic form submit.
  const c=new AbortController();
  request.current?.abort();request.current=c;fileRead.current=c;
  c.signal.addEventListener("abort",()=>{if(fileRead.current===c)fileRead.current=null},{once:true});
  setBusy(true);setMessage("");setFailure("");
  try{
   const out:z.infer<typeof s.skillFileSchema>[]=[];
   for(const f of Array.from(input)){
    const bundle=!reference&&f.name.endsWith(".json")&&f.name!=="execution.json";
    if(f.size>(bundle?98304:16384))throw Error();
    const text=await f.text();
    if(c.signal.aborted)return;
    if(bundle){
     const pack=s.skillPackageSchema.parse(JSON.parse(text));
     if(!pack.files)throw Error();
     out.push(...pack.files);
    }else{
     const path=reference?`${f.name.endsWith(".json")?"assets":"references"}/${f.name}`:f.name.endsWith(".py")?`scripts/${f.name}`:f.name;
     out.push({path,text});
    }
   }
   const briefPath="references/visual-brief.md";
   const brief=reference&&maintenance&&guided?out.find(f=>f.path===briefPath):undefined;
   const candidate=reference?[...files.filter(f=>!brief||f.path!==briefPath),...out]:out;
   s.skillFilesSchema.parse(candidate);
   if(new Set(candidate.map(f=>f.path)).size!==candidate.length)throw Error();
   if(!active.current||c.signal.aborted)return;
   setFiles(candidate);
   if(!reference)setGuided(false);
   if(brief){importedBrief.current=true;setGuide({...guide,visualBrief:brief.text})}
   setMessage("");
  }catch{
   if(!c.signal.aborted&&active.current)setFailure("导入失败。请检查 SKILL.md、execution.json、Python 文件或完整 JSON 包的大小与路径。");
  }finally{
   if(fileRead.current===c)fileRead.current=null;
   if(!c.signal.aborted&&active.current)setBusy(false);
  }
 }
 const canReview=canConfigure&&home==="organization"&&space===home&&!!scope.organizationId&&policy?.canConfigure===true;
 async function readShares(share?:Share){
  if(share&&(!canReview||share.organizationId!==scope.organizationId||share.state!=="SUBMITTED"||!shares.includes(share)))return;
  request.current?.abort();
  const c=new AbortController();
  request.current=c;
  setBusy(true);setPreview(null);setSelected(null);setEditing(false);setFailure("");setMessage("");
  if(!share)setShares([]);
  try{
   if(share){
    // A review is valid only for this foreground read. Never abort a subsequent write.
    const leave=()=>{
     if(request.current!==c)return;
     c.abort();setPreview(null);setBusy(false);
    };
    window.addEventListener("pagehide",leave,{signal:c.signal});
    document.addEventListener("visibilitychange",()=>{if(document.hidden)leave()},{signal:c.signal});
    const version=await skillRequest(scope,`organization/shares/${share.id}`,s.skillVersionSchema,{signal:c.signal});
    if(!matchesSource(share,version))throw new SkillError("SKILL_REVISION_MISMATCH");
    if(!c.signal.aborted&&active.current)setPreview({share,version});
   }else{
    const {items}=await skillRequest(scope,`${home}/shares`,s.skillSharesSchema,{signal:c.signal});
    if(items.some(r=>home==="organization"?r.organizationId!==scope.organizationId:r.submittedBy!==scope.userId))throw new SkillError("SKILL_FORBIDDEN");
    if(!c.signal.aborted&&active.current)setShares(items);
   }
  }catch(e){if(!c.signal.aborted&&active.current)setFailure(skillError(e))}
  finally{if(!c.signal.aborted&&active.current)setBusy(false)}
 }
 async function exportPackage(v:s.SkillVersion){setBusy(true);try{const p=await skillRequest(scope,`${space}/${v.skill.id}/versions/${v.version}/export`,s.skillPackageSchema);if(!active.current)return;const url=URL.createObjectURL(new Blob([JSON.stringify(p,null,2)],{type:"application/json"}));const a=document.createElement("a");a.href=url;a.download=`${p.name}-v${v.version}.json`;a.click();URL.revokeObjectURL(url)}catch(e){if(active.current)setFailure(skillError(e))}finally{if(active.current)setBusy(false)}}
 const disabled=busy||!!pending;
 // Keep the command for its original scope, but stop rendering its data until
 // that scope is readable again. A denied write alone need not revoke read access.
 function clearSkillView(){
  fileRead.current?.abort();setPreview(null);setShares([]);setVersions([]);setNext("");
  setInfo(null);setItems([]);setPolicy(null);setSelected(null);setEditing(false);
  setOrganizationCanCreate(false);setConsent(false);setPendingInputVisible(false);setHiddenCopy(false);
 }
 function closeManager(){clearSkillView();onClose?.()}
 const showDetail=!!selected&&!editing;
 useEffect(()=>{if(detailWasOpen.current&&!showDetail){if(closeDetailRequested.current){(pending?recoveryRef.current:skillTrigger.current)?.focus();closeDetailRequested.current=false;}else if(editing)editorTitleRef.current?.focus();else headingRef.current?.focus();}detailWasOpen.current=showDetail;},[showDetail,busy,editing,pending]);
 useEffect(()=>{if(versionReadFailed.current&&!busy&&failure){errorRef.current?.focus();versionReadFailed.current=false;}},[busy,failure]);
 useEffect(()=>{if(maintenance&&editing)editorTitleRef.current?.focus()},[maintenance,editing]);
 const refreshAction=<Button variant="outline" disabled={disabled||(maintenance&&editing)} onClick={()=>void readPage()}>刷新列表</Button>;
 const createAction=info?.canCreate&&(space!=="official"||maintenance)&&!editing&&<Button disabled={disabled} onClick={()=>edit()}>{space==="official"?"新建或导入官方技能":"新建技能"}</Button>;
 const sharesAction=space===home&&<Button variant="outline" disabled={disabled||home==="organization"&&!canReview} onClick={()=>void readShares()}>{home==="personal"?"我的共享申请":"待审批的个人提交"}</Button>;
 const emptyDescription=space==="official"?"暂无可用的官方模板。":info?.canCreate?"可以自建或复制允许复制的官方模板。":"仅显示当前权限可读取的技能。";
 const availablePurposes=(["product-title","product-image","chat-text"] as const).filter(target=>items.some(item=>(item.version.package.target??"product-title")===target));
 const effectivePurpose=purpose!=="all"&&!availablePurposes.includes(purpose)?"all":purpose;
 const shown=items.filter(item=>(effectivePurpose==="all"||(item.version.package.target??"product-title")===effectivePurpose)&&skillName(item.version).toLocaleLowerCase().includes(search.trim().toLocaleLowerCase()));
 function decide(share:Share,action:"withdraw"|"approve"|"reject"){
  const target=action==="withdraw"?"personal":"organization";
  const result={withdraw:"撤回共享申请",approve:"批准并生成组织私有副本",reject:"拒绝申请"}[action];
  const summary=`${result} · 企业 ${share.organizationId} · 提交人 ${share.submittedBy} · 技能 ${share.source.id} v${share.source.version} · 申请 ${share.id}`;
  command(`${target}/shares/${share.id}/${action}`,{},summary,undefined,"POST",s.skillShareSchema);
 }
 const reviewUnavailable=pending?.path.startsWith("organization/shares/")&&!canReview;
 const savedInput=open&&pending&&pending.scopeKey===scopeKey&&!busy&&!hiddenCopy&&(!pending.source||pendingInputVisible)?s.skillInputSchema.safeParse(pending.payload):null;
 const operationStatus=<>{busy&&<p role="status">正在读取或保存技能…</p>}{failure&&<p ref={errorRef} tabIndex={-1} role="alert">{failure}</p>}{message&&<p role="status">{message}</p>}
  {!pending&&retainedCreate&&<p role="status">有新建或复制操作待核实。请在此浏览器用原内容和权限保存，或复制同一版本到原技能库，以沿用原请求编号。</p>}
  {open&&pending&&pending.scopeKey===scopeKey&&!busy&&(!info?.available||reviewUnavailable||pending.path==="organization/admission"&&!policy?.canConfigure||savedInput?.success&&!pending.source&&!info.canCreate
   ? <div className={styles.notice}><p>原操作已保留。请恢复技能访问权限后再核实。</p><Button onClick={()=>void readPage()}>重新读取技能权限</Button></div>
   : hiddenCopy ? <div className={styles.notice}><p>原复制操作结果尚未确认，源版本当前不可读取。</p><p>继续将使用原请求编号和内容；若此前未保存且权限恢复，本次可能生效。</p><Button ref={recoveryRef} onClick={()=>void mutate(pending)}>核对或继续原复制请求</Button></div>
   : <div className={styles.notice}><p>{pending.summary}</p>
   {savedInput?.success&&<details><summary>查看原提交内容和权限</summary>
    <p>{savedInput.data.allowCopy?"允许复制":"不允许复制"} · {savedInput.data.allowExport?"允许导出":"不允许导出"}</p>
    {savedInput.data.files.map(file=><section key={file.path}><h4>{file.path}</h4><pre>{file.text}</pre></section>)}
   </details>}
   <p>操作结果尚未确认。核实会重新提交原请求，若此前未保存，本次可能生效。</p><Button ref={recoveryRef} onClick={()=>void mutate(pending,pending.path.includes("shares")?s.skillShareSchema:pending.path.endsWith("admission")?s.skillAdmissionSchema:s.skillReceiptSchema)}>核实原操作</Button></div>)}</>;
 const content=<>
  {presentation==="page"?<header className={styles.pageToolbar}><div><h2 ref={headingRef} tabIndex={-1} id={`${id}-title`}>{space==="official"?(maintenance?"官方模板列表":"模板目录"):home==="personal"?"个人技能列表":"团队技能列表"}</h2></div><div className={styles.toolbarActions}>{refreshAction}{createAction}{sharesAction}</div></header>:<>
   <header className={styles.actions}><div><h2 ref={headingRef} tabIndex={-1} id={`${id}-title`}>{space==="official"?"官方模板":home==="personal"?"我的技能":"团队技能"}</h2><p>保存可复用的方法；执行使用现有智能体的权限、预算与审核。</p></div><Button variant="outline" onClick={closeManager}>关闭</Button></header>
   <div className={styles.actions}><nav className={styles.actions} aria-label="技能范围"><Button variant={space===home?"default":"outline"} disabled={disabled} onClick={()=>switchSpace(home)}>{home==="personal"?"本人技能":"当前企业技能"}</Button><Button variant={space==="official"?"default":"outline"} disabled={disabled} onClick={()=>switchSpace("official")}>官方模板</Button></nav>{refreshAction}</div>
  </>}
  {!showDetail&&operationStatus}
  {presentation==="dialog"&&<>{createAction}{sharesAction}</>}
  {space==="organization"&&policy&&<div className={presentation==="page"?styles.admission:styles.notice}><p>个人技能准入：{policy.policy.allowPersonal?"允许本人启用的版本":"未准入"} · 策略版本 {policy.policy.revision}</p>{policy.canConfigure&&<Button variant="outline" disabled={disabled} onClick={()=>updateAdmission(policy.policy)}>{policy.policy.allowPersonal?"关闭个人技能准入":"允许个人技能"}</Button>}</div>}
  {presentation==="page"&&info&&!(maintenance&&editing)&&<div className={styles.searchFilters}><div className={styles.purposeFilters} role="group" aria-label="技能用途"><Button variant={effectivePurpose==="all"?"secondary":"outline"} aria-pressed={effectivePurpose==="all"} onClick={()=>setPurpose("all")}>全部</Button>{availablePurposes.map(target=><Button key={target} variant={effectivePurpose===target?"secondary":"outline"} aria-pressed={effectivePurpose===target} onClick={()=>setPurpose(target)}>{skillPurpose(target)}</Button>)}</div><label><span className="sr-only">搜索技能名称</span><input type="search" aria-label="搜索技能名称" value={search} onChange={e=>setSearch(e.target.value)} placeholder="搜索技能名称" /></label></div>}
  {!(maintenance&&editing)&&<>
  <SkillList values={space==="official"&&presentation==="page"?[...shown].sort((a,b)=>officialPosition(a)-officialPosition(b)):presentation==="page"?shown:items} catalog={space==="official"&&presentation==="page"} presentation={presentation} disabled={disabled} showPurpose={effectivePurpose==="all"} onSelect={(item,element)=>{skillTrigger.current=element;void readVersion(item.version)}} />
  {info&&!busy&&(presentation==="page"?!shown.length:!items.length)&&(presentation==="page"?<div className={styles.empty}><h3>{items.length?"没有找到符合条件的技能":space==="official"?"当前暂无可读取的官方模板":"当前范围没有可读取的技能"}</h3><p>{items.length?"试试其他用途或技能名称。":emptyDescription}</p></div>:<p>当前范围没有可读取的技能。{emptyDescription}</p>)}{next&&<><p>{presentation==="page"?"还有更多技能，加载后可一起筛选和搜索。":""}</p><Button variant="outline" disabled={disabled} onClick={()=>void readPage(next)}>{presentation==="page"?"加载更多技能":"下一页"}</Button></>}
  </>}
  {selected&&!editing&&<ResourceDialog className={styles.skillDetailDialog} title={skillName(selected.version)} locked={busy} onClose={()=>{closeDetailRequested.current=true;setSelected(null)}}><section className={styles.detail}>
   {operationStatus}<p>{selected.version.package.description}</p><p>用途：{skillPurpose(selected.version.package.target)}</p><details><summary>更多信息</summary><p>归属：{selected.version.skill.owner.kind} · {selected.version.skill.owner.id}；创建者：{selected.version.skill.creator}</p><p className={styles.digest}>摘要：{selected.version.package.digest}</p></details>
   <label>已保存版本<select value={selected.version.version} disabled={disabled} onChange={e=>{const v=versions.find(v=>v.version===Number(e.target.value));if(v)void readVersion(v)}}>{versions.map(v=><option key={v.version} value={v.version}>v{v.version} · {states[v.state]}</option>)}</select></label>
   {selected.version.package.execution&&<section aria-label="脚本运行要求"><h4>Python 标题后处理</h4><p>执行入口：{selected.version.package.execution.entrypoint}</p><p>仅使用标准库和 JSON 输入输出，离线运行，单次脚本最多 10 秒。失败或结果未确认时停止，不自动重试。</p><p>需当前企业准入和已开放的执行环境；默认模式人工采用，只读模式仅查看。保存、检查、发布与启用均不会执行脚本。</p></section>}
   {space==="official"&&selected.version.package.target==="skill-authoring"&&<Button asChild variant="outline"><Link href="/workbench/ai/chat/new" prefetch={false}>在硕米 Chat 中使用</Link></Button>}
   {space==="official"&&selected.version.package.target!=="skill-authoring"&&selected.version.package.target!=="chat-text"&&selected.canUse&&scope.organizationId&&<Button asChild disabled={disabled}><Link prefetch={false} aria-disabled={disabled} onClick={event=>{if(disabled)event.preventDefault()}} href={skillLaunchHref("/workbench/agents/skills/official/use",{userId:scope.userId,organizationId:scope.organizationId,target:selected.version.package.target??"product-title",selection:{skillId:selected.version.skill.id,version:selected.version.version,digest:selected.version.package.digest}})}>处理已有商品</Link></Button>}
   {selected.version.package.files?.map(f=><details key={f.path}><summary>{f.path==="SKILL.md"?"技能内容":f.path}</summary><pre>{f.text}</pre></details>)}
   <div className={styles.actions}>{selected.canEdit&&(space!=="official"||maintenance)&&<Button disabled={disabled} onClick={()=>edit(selected)}>保存为新版本</Button>}{selected.canExport&&(space!=="official"||maintenance)&&<Button variant="outline" disabled={disabled} onClick={()=>void exportPackage(selected.version)}>导出准确版本</Button>}{selected.canCopy&&space==="official"&&<>{(home==="personal"||organizationCanCreate)&&<Button disabled={disabled} onClick={()=>copyVersion(selected.version,home)}>复制到{home==="personal"?"本人":"当前企业"}</Button>}{presentation==="page"&&home==="personal"&&organizationCanCreate&&<Button variant="outline" disabled={disabled} onClick={()=>copyVersion(selected.version,"organization")}>复制到当前企业</Button>}</>}
   {selected.canPublish&&(space!=="official"||maintenance)&&selected.version.state!=="REVOKED"&&<>{maintenance&&selected.version.state!=="ENABLED"&&imageBriefMissing(selected.version)&&<p>请先补充图片生成说明，再发布或启用。</p>}<Button disabled={disabled||(maintenance&&selected.version.state!=="ENABLED"&&imageBriefMissing(selected.version))} onClick={()=>changeVersion(selected.version,selected.version.state==="DRAFT"?"publish":selected.version.state==="ENABLED"?"disable":"enable")}>{selected.version.state==="DRAFT"?"发布该版本":selected.version.state==="ENABLED"?"停用该版本":"启用该版本"}</Button><Button variant="outline" disabled={disabled} onClick={()=>changeVersion(selected.version,"revoke")}>撤销该版本</Button></>}
   </div>
   {space==="personal"&&selected.canCopy&&<div className={styles.notice}><label><input type="checkbox" checked={consent} disabled={disabled} onChange={e=>setConsent(e.target.checked)}/>同意将此准确版本交给当前企业维护者审核并生成独立副本；获批后个人修改或撤销不会改变组织副本。</label><p>目标企业：{scope.organizationId??"尚未选择"}</p><Button disabled={disabled||!consent||!scope.organizationId} onClick={()=>command("organization/shares",{skillId:selected.version.skill.id,version:selected.version.version,digest:selected.version.package.digest,consent:true},`共享 ${skillName(selected.version)} v${selected.version.version}（${selected.version.skill.id}）。你已同意交给企业 ${scope.organizationId} 的维护者审核并生成独立副本。获批后个人修改或撤销不会改变组织副本。`,undefined,"POST",s.skillShareSchema,sourceFor(space,selected.version))}>提交指定版本给当前企业</Button></div>}
  </section></ResourceDialog>}
  {editing&&<form className={styles.form} onSubmit={e=>{e.preventDefault();if(disabled||fileRead.current)return;try{const payload=s.skillInputSchema.parse({files,allowCopy,allowExport});command(selected?`${space}/${selected.version.skill.id}/versions`:space,payload,selected?`保存为新版本 · 基于${original(selected.version)}`:`新建${library(space)} · ${payload.files.length} 个文件`,selected?.version.skill.revision,"POST",s.skillReceiptSchema,selected?sourceFor(space,selected.version):undefined)}catch{setFailure("文件超出格式或大小限制。")}}}>
   <h3 ref={editorTitleRef} tabIndex={-1}>{selected?"创建新版本（已保存正文不覆盖）":maintenance?"新建或导入官方技能":"新建技能"}</h3><p>{maintenance?"填写技能资料或导入已有技能文件。保存为草稿后，再发布并启用。":"编辑 SKILL.md 或导入完整 JSON 包。脚本包还须含 execution.json 和 scripts 下的 Python 入口。每个文件最多 16 KiB，最多 16 个文件；检查和保存不执行脚本或访问外部链接。"}</p>
   <label>导入 SKILL.md / 文本包<input type="file" multiple accept=".md,.json,.py" disabled={disabled} onChange={e=>void importFiles(e.target.files,false)}/></label><label>添加参考文本或模板<input type="file" multiple accept=".md,.txt,.json" disabled={disabled} onChange={e=>void importFiles(e.target.files,true)}/></label>
   {guided&&<>{maintenance&&<><label>技能名称<input value={guide.displayName} disabled={disabled} onChange={e=>updateGuide({...guide,displayName:e.target.value})}/></label><label>技能用途<select value={guide.target} disabled={disabled} onChange={e=>updateGuide({...guide,target:e.target.value})}><option value="product-title">商品标题</option><option value="product-image">商品图片</option></select></label></>}<label>技能名称（小写标识）<input value={guide.name} maxLength={64} disabled={disabled} onChange={e=>updateGuide({...guide,name:e.target.value})}/></label><label>技能简介<textarea rows={2} value={guide.description} maxLength={2048} disabled={disabled} onChange={e=>updateGuide({...guide,description:e.target.value})}/></label><label>方法内容<textarea rows={10} value={guide.body} disabled={disabled} onChange={e=>updateGuide({...guide,body:e.target.value})}/></label>{maintenance&&guide.target==="product-image"&&<label>图片生成说明<textarea rows={5} value={guide.visualBrief} disabled={disabled} onChange={e=>updateGuide({...guide,visualBrief:e.target.value})}/></label>}<Button type="button" variant="outline" disabled={disabled} onClick={()=>setGuided(false)}>编辑完整 Markdown</Button></>}
   {files.map((f,i)=>guided&&(f.path==="SKILL.md"||(maintenance&&guide.target==="product-image"&&f.path==="references/visual-brief.md"))?null:<div key={i}><label>文件路径<input value={f.path} disabled={disabled} onChange={e=>{const nextPath=e.target.value;setFiles(files.map((v,n)=>n===i?{...v,path:nextPath}:v));if(maintenance&&guided&&f.path==="references/visual-brief.md"&&nextPath!==f.path){importedBrief.current=false;setGuide({...guide,visualBrief:""})}else if(maintenance&&guided&&nextPath==="references/visual-brief.md"){importedBrief.current=true;setGuide({...guide,visualBrief:f.text})}}}/></label><label>文件内容<textarea rows={12} value={f.text} disabled={disabled} onChange={e=>{setFiles(files.map((v,n)=>n===i?{...v,text:e.target.value}:v));if(maintenance&&guided&&f.path==="references/visual-brief.md")setGuide({...guide,visualBrief:e.target.value});setMessage("")}}/></label>{f.path!=="SKILL.md"&&<Button type="button" variant="outline" disabled={disabled} onClick={()=>{setFiles(files.filter((_,n)=>n!==i));if(maintenance&&guided&&f.path==="references/visual-brief.md"){importedBrief.current=false;setGuide({...guide,visualBrief:""})}}}>移除文件</Button>}</div>)}
   <fieldset className={styles.permissionOptions}><legend>使用权限</legend><label className={styles.permissionOption}><span><strong>允许复制</strong><small id={`${id}-copy-help`}>用户可将此版本复制到自己的技能库</small></span><Checkbox aria-label="允许复制" aria-describedby={`${id}-copy-help`} checked={allowCopy} disabled={disabled} onChange={e=>setCopy(e.target.checked)}/></label><label className={styles.permissionOption}><span><strong>允许导出</strong><small id={`${id}-export-help`}>允许下载技能内容；复制和提交到团队也需要此权限</small></span><Checkbox aria-label="允许导出" aria-describedby={`${id}-export-help`} checked={allowExport} disabled={disabled} onChange={e=>setExport(e.target.checked)}/></label></fieldset>
   <div className={styles.actions}><Button type="button" variant="outline" disabled={disabled} onClick={()=>void validate()}>检查格式</Button><Button type="submit" disabled={disabled}>{maintenance?"保存草稿":"保存技能版本"}</Button><Button type="button" variant="outline" disabled={disabled} onClick={()=>{setEditing(false);setFailure("");setMessage("")}}>取消编辑</Button></div>
  </form>}
  {shares.length>0&&<section><h3>共享申请</h3><ul className={styles.list}>{shares.map(r=><li key={r.id}><p>{r.source.id} · v{r.source.version} · {shareStates[r.state]} · 提交人 {r.submittedBy} · 企业 {r.organizationId}</p>{canReview&&r.state==="SUBMITTED"&&<Button disabled={disabled} onClick={()=>void readShares(r)}>读取提交版本</Button>}{home==="personal"&&r.state==="SUBMITTED"&&<Button variant="outline" disabled={disabled} onClick={()=>decide(r,"withdraw")}>撤回申请</Button>}{r.resultSkillId&&<p>组织副本：{r.resultSkillId}</p>}</li>)}</ul></section>}
  {open&&canReview&&preview&&<section className={styles.detail}><h3>仅查看用户明确提交的 v{preview.version.version}</h3><p>{skillName(preview.version)} · 提交人 {preview.share.submittedBy} · 企业 {preview.share.organizationId} · 申请 {preview.share.id}</p>{preview.version.package.files?.map(f=><details key={f.path}><summary>{f.path==="SKILL.md"?"技能内容":f.path}</summary><pre>{f.text}</pre></details>)}<div className={styles.actions}><Button disabled={disabled} onClick={()=>decide(preview.share,"approve")}>批准并生成组织私有副本</Button><Button variant="outline" disabled={disabled} onClick={()=>decide(preview.share,"reject")}>拒绝申请</Button></div></section>}
 </>;
 const canManageOfficial=space==="official"&&info?.available===true&&info.canInstallOfficial;
 if(maintenance&&!canManageOfficial){
  const denied=<section className={`${styles.manager} ${styles.pageManager}`}>{failure?<p role="alert">{failure}</p>:info?<p>当前身份无权管理官方模板。</p>:<p role="status">正在确认管理权限…</p>}{pending&&!busy&&<Button onClick={()=>void readPage()}>重新读取技能权限</Button>}</section>;
  return renderPage?renderPage(denied,false):denied;
 }
 if(presentation==="page"){
  const page=<section className={`${styles.manager} ${styles.pageManager}`} aria-labelledby={`${id}-title`}>{content}</section>;
  return renderPage?renderPage(page,canManageOfficial):page;
 }
 return <dialog ref={dialog} className={styles.dialog} aria-labelledby={`${id}-title`} onCancel={e=>{if(e.target!==e.currentTarget)return;e.preventDefault();closeManager()}}>{content}</dialog>;
}
