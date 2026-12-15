import {base64} from "./chat-image-draft";
import {z} from "zod";
import {requestAIWorkbench,type AIScope} from "@/lib/api/ai-workbench";
import {maximumChatImageBytes,type OwnIntakeBody} from "@/lib/contracts/ai-workbench";
import {proposalProtocol,type DraftView,type DraftCopy,type Proposal} from "@/lib/contracts/own-proposal";
import {newVariantRow,prepareOwnProduct,hasVariant} from "../collections/own-product-model";
import {photoSelectionError,preparePhoto,uploadPhoto} from "../collections/source-image-uploader";

export function storageKey(scope:AIScope,member:string,conversation:string,operation:string){
 return "shuomi_chat_own_intake:"+JSON.stringify([scope.userId,scope.organizationId,member,conversation,operation]);
}

export function notesError(files:File[],notes:string,references:File[]=[]){
 if(!files.length)return "请添加商品图片。";
 if(new TextEncoder().encode(notes.trim()).length>4096)return "商品资料较长，请精简到 4096 字节以内。";
 const all=[...files,...references];
 if(all.length>4||all.some(f=>f.size>maximumChatImageBytes)||all.reduce((n,f)=>n+f.size,0)>2*1024*1024)
  return "智能整理最多用 4 张图，每张不超过 768 KB，合计不超过 2 MB。";
 return photoSelectionError(all);
}

export function readyToAnalyze(draft:DraftView){
 return draft.available===true&&draft.canAnalyze===true&&!!draft.copy&&!draft.request&&!draft.outcome&&
  !draft.proposal&&!draft.referencesPending&&!draft.photosPending;
}

type Sender={scope:AIScope;member:string;conversation:string;signal:AbortSignal};
export type Card=Sender&{message:string};
export function cardPath(conversation:string,message:string){
 return "chat/conversations/"+conversation+"/own-product-intakes/"+message;
}
export async function postNotes(card:Card,draft:DraftView,action:object){
 const {scope,member:expectedMember,signal,message,conversation}=card;
 signal.throwIfAborted();
 const key=crypto.randomUUID();
 const reply=await requestAIWorkbench({route:"own-intake-proposal",method:"POST",path:cardPath(conversation,message)+"/proposal",
  scope,expectedMember,signal,key,body:{...action,expected:draft.revision}});
 signal.throwIfAborted();
 if(reply.messageId!==message||reply.state!=="editing"||!reply.draft?.copy||reply.draft.lastAction!==key||
  reply.draft.revision!==draft.revision+1)throw Error();
 return reply.draft;
}

export function claimNotes(card:Card,draft:DraftView){
 if(!readyToAnalyze(draft))throw Error();
 return postNotes(card,draft,{kind:"claim",protocol:proposalProtocol});
}

// Runs only inside the user's send. A replayed open is not a fresh upload
// destination, even if the service projects it as editing.
export async function sendProductNotes({files,notes,references=[],onProgress,onManual,onOpened,...sender}:Sender&{
 onOpened?:(message:string)=>void;
 onManual?:(message:string)=>void;
 files:File[];notes:string;references?:File[];onProgress?:(stage:"opened"|"uploading"|"syncing"|"synced"|"recovered")=>void;
}){
 const {scope,member:expectedMember,conversation,signal}=sender;
 const issue=notesError(files,notes,references);
 if(issue)throw Error(issue);
 const store=storageKey(scope,expectedMember,conversation,"open");
 const prior=localStorage.getItem(store);
 const message=prior===null?crypto.randomUUID():z.uuid().parse(prior);
 const card={...sender,message};
 const common={scope,expectedMember,signal};
 if(prior!==null){
  const receipt=await requestAIWorkbench({...common,route:"own-intake-read",method:"GET",path:cardPath(conversation,message)});
  signal.throwIfAborted();
  if(receipt.messageId!==message||localStorage.getItem(store)!==prior)throw Error();
  localStorage.removeItem(store);
  onProgress?.("recovered");
  return;
 }
 const prepared=await Promise.all(files.map(file=>preparePhoto(scope,file)));
 const privateInputs=await Promise.all(references.map(file=>preparePhoto(scope,file)));
 if(new Set([...prepared,...privateInputs].map(p=>p.intent.hash)).size!==files.length+references.length)throw Error("duplicate");
 const privateImages=await Promise.all(references.map(base64));
 signal.throwIfAborted();
 if(localStorage.getItem(store)!==prior)throw Error();
 localStorage.setItem(store,message);
 const path=cardPath(conversation,message);
 const opened=await requestAIWorkbench({...common,route:"own-intake-open",method:"POST",key:message,
  path:"chat/conversations/"+conversation+"/own-product-intakes"});
 signal.throwIfAborted();
 if(opened.messageId!==message||localStorage.getItem(store)!==message)throw Error();
 localStorage.removeItem(store);
 if(opened.state!=="editing"){onProgress?.("recovered");return}
 onOpened?.(message);
 onProgress?.("opened");
 const original=await requestAIWorkbench({...common,route:"own-intake-read",method:"GET",path});
 signal.throwIfAborted();
 if(original.messageId!==message||original.state!=="editing")throw Error();
 if(original.draft&&(original.draft.revision!==0||original.draft.copy||original.draft.request||original.draft.lastAction||
  original.draft.referencesPending||original.draft.photosPending||original.draft.proposal||original.draft.outcome))throw Error();
 if(!original.draft){
  if(!onManual)throw Error();
  onManual(message);
  return;
 }
 const media=storageKey(scope,expectedMember,conversation,message)+":media";
 const photos:DraftCopy["input"]["photos"]=[];
 onProgress?.("uploading");
 for(const file of prepared){
  const {hash,bytes,url}=await uploadPhoto(media,file,signal,()=>!signal.aborted,null,()=>{});
  signal.throwIfAborted();
  if(hash!==file.intent.hash||bytes!==file.intent.bytes)throw Error();
  photos.push({hash,bytes,url});
 }
 const input={notes:notes.trim(),answers:"",goal:"",style:"",photos};
 const images=photos.map(p=>p.url);
 const form=emptyProduct(images);
 onProgress?.("syncing");
 const draft=await postNotes(card,original.draft,privateImages.length?
  {kind:"reference",files:privateImages,form,input}:{kind:"edit",form,input});
 const receipt=draft.copy!;
 const actual=receipt.input;
 if(!showSummary(draft)||actual.notes!==input.notes||actual.answers||actual.style||actual.goal||
  (privateInputs.length?receipt.references.key!==draft.lastAction:!!receipt.references.key)||
  (receipt.references.images?.length??0)!==privateInputs.length||
  privateInputs.some(({intent:p},i)=>receipt.references.images?.[i]?.sha256!==p.hash||receipt.references.images?.[i]?.bytes!==p.bytes)||
  actual.photos.length!==photos.length||photos.some(({hash,url,bytes},i)=>actual.photos[i].hash!==hash||actual.photos[i].url!==url||
   actual.photos[i].bytes!==bytes||receipt.form.images[i]!==url||receipt.form.commonImages[i]!==url))throw Error();
 onProgress?.("synced");
 if(readyToAnalyze(draft)){
  const claimed=await claimNotes(card,draft);
  if(claimed.request&&claimed.proposal&&showSummary(claimed))return {message,request:claimed.request};
 }
}

export function emptyProduct(images:string[]=[]):DraftCopy["form"]{
 return {title:"",description:"",brand:"",mode:"single",single:newVariantRow(),rows:[],images,commonImages:images,
  attributes:[],specs:[],generated:"",removed:[],bulk:{prefix:"",currency:"",price:"",stock:""}};
}

// A manual draft can contain commercial data even with no title or SKU.
// Never replace it by selecting every suggestion.
export function showSummary(draft:DraftView){
 const copy=draft.copy;
 if(!copy||draft.referencesPending||!copy.input.photos.length||
    copy.input.style||copy.input.goal)return false;
 if(draft.adopted?.length)return !!draft.proposal;
 const f=copy.form;
 return f.mode==="single"&&!f.title&&!f.brand&&!f.description&&!f.descriptionFormat&&!hasVariant(f.single)&&
  !f.rows.length&&!f.specs.length&&!f.generated&&!f.attributes.length&&!f.removed.length&&
  !Object.values(f.bulk).some(Boolean)&&f.images.length===copy.input.photos.length&&f.commonImages.length===f.images.length&&
  copy.input.photos.every(({url},i)=>f.images[i]===url&&f.commonImages[i]===url);
}

export function summaryFields(result:Proposal){
 const fields=["title","description","brand"].filter(k=>!!result[k as "title"|"description"|"brand"]);
 for(const name of Object.keys(result.attributes??{}))fields.push("attribute:"+name);
 if(result.photos.length)fields.push("photos");
 if(result.variants?.length)fields.push("variants");
 result.variants?.forEach((v,i)=>{
  if(v.sku)fields.push("sku:"+(i+1));
  if(v.priceSuggestion?.currency)fields.push("price:"+(i+1));
  if(v.stockSuggestion)fields.push("stock:"+(i+1));
 });
 return fields;
}
type Form=DraftCopy["form"];
export function activeRows(form:Form){
 return form.mode==="multiple"?form.rows:hasVariant(form.single)?[form.single]:[];
}
export function missingFields(form:Form){
 const missing:{name:"sku"|"price"|"currency"|"title";row:number}[]=[];
 if(!form.title.trim())missing.push({name:"title",row:-1});
 activeRows(form).forEach((row,index)=>{
  for(const name of ["sku","price","currency"] as const)if(!row[name].trim())missing.push({name,row:index});
 });
 return missing;
}

export function summarySave({form,input}:DraftCopy):OwnIntakeBody{
 const rows=activeRows(form);
 const product=prepareOwnProduct({...form,rows,images:form.commonImages,imagePool:form.images});
 const urls=new Set([...form.commonImages,...rows.flatMap(r=>r.images)]);
 const images=Array.from(urls,url=>input.photos.find(p=>p.url===url));
 if(!images.length||images.some(p=>!p))throw Error("请先核对本次商品照片。");
 return {command:{action:"create_product",product},images:images.filter(p=>p!==undefined)};
}
