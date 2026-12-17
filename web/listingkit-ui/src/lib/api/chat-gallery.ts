import { AIWorkbenchError, requestAIWorkbench, type AIScope } from "./ai-workbench";
import { galleryDigest, galleryFileLimit, galleryPhotoFrame, galleryPhotoFrameHeader, galleryZipLimit, type GallerySave, type GalleryCopy, type GalleryRole } from "@/lib/contracts/chat-gallery";
import { readBoundedStrictJSON } from "./strict-json-response";

export type GalleryBinding={scope:AIScope;member:string;conversation:string;message:string};
const path=(target:GalleryBinding)=>`chat/conversations/${target.conversation}/own-product-intakes/${target.message}/gallery`;
function args(target:GalleryBinding,signal:AbortSignal) {
  return {scope:target.scope,expectedMember:target.member,signal};
}
export function readGallery(target:GalleryBinding,signal:AbortSignal) {
  return requestAIWorkbench({route:"chat-gallery-overview",method:"GET",path:path(target),...args(target,signal)});
}
export function readGalleryOrigin(target:GalleryBinding,actionId:string,role:GalleryRole,signal:AbortSignal) {
  return requestAIWorkbench({route:"chat-gallery-origin",method:"GET",path:path(target)+"/actions/"+actionId+"/origin/"+role,...args(target,signal)});
}
export function readGalleryAction(target:GalleryBinding,actionId:string,signal:AbortSignal) {
  return requestAIWorkbench({route:"chat-gallery-status",method:"GET",path:path(target)+"/actions/"+actionId,...args(target,signal)});
}
export function recoverGalleryAction(target:GalleryBinding,actionId:string,signal:AbortSignal) {
  return requestAIWorkbench({route:"chat-gallery-recover",method:"POST",path:path(target)+"/actions/"+actionId+"/recover",
    key:actionId,...args(target,signal)});
}
export function retireGalleryOutline(target:GalleryBinding,body:GallerySave,signal:AbortSignal) {
  return requestAIWorkbench({route:"chat-gallery-retire-outline",method:"POST",path:path(target)+"/actions/"+body.actionId+"/retire-outline",
    key:body.actionId,body,...args(target,signal)});
}
export function confirmGallery(target:GalleryBinding,body:GallerySave,signal:AbortSignal) {
  if("storyboardApproval" in body)return requestAIWorkbench({route:"chat-gallery-storyboard-confirm",method:"POST",path:path(target)+"/storyboard-confirm",key:body.actionId,body,...args(target,signal)});
  return requestAIWorkbench({route:"chat-gallery-confirm",method:"POST",path:path(target)+"/confirm",key:body.actionId,body,...args(target,signal)});
}
async function file(target:GalleryBinding,end:string,signal:AbortSignal,archive:boolean,body?:object) {
  const mime=archive?"application/zip":"image/png";
  const headers=new Headers({Accept:mime,"X-Expected-User-ID":target.scope.userId,
    "X-Expected-Organization-ID":target.scope.organizationId,"X-Expected-Member-ID":target.member});
  if(body)headers.set("Content-Type","application/json");
  let response:Response;
  try {
    response=await fetch("/api/workbench/"+path(target)+end,{headers,signal,cache:"no-store",credentials:"same-origin",
      redirect:"error",method:body?"POST":"GET",body:body?JSON.stringify(body):undefined});
  }catch{throw new AIWorkbenchError("DEPENDENCY_UNAVAILABLE")}
  if(!response.ok){
    let payload:unknown;
    try{payload=await readBoundedStrictJSON(response,8192,signal)}catch{}
    throw new AIWorkbenchError(payload&&typeof payload==="object"&&"code" in payload&&typeof payload.code==="string"
      ? payload.code:"DEPENDENCY_UNAVAILABLE");
  }
  const supplied=galleryDigest.safeParse(response.headers.get("X-Chat-Gallery-SHA256"));
  const token=galleryDigest.safeParse(response.headers.get("X-Chat-Gallery-Preview"));
  const length=Number(response.headers.get("X-Chat-Gallery-Bytes")??response.headers.get("content-length"));
  if(!supplied.success || body&&!token.success || response.headers.get("content-type")!==mime ||
    !Number.isSafeInteger(length)||length<1||length>(archive?galleryZipLimit:galleryFileLimit))throw new AIWorkbenchError("DEPENDENCY_UNAVAILABLE");
  // The BFF also bounds and verifies the buffered response. Check the browser
  // bytes before turning them into a visible or downloadable object.
  // Next and intermediaries can remove the transport Content-Length. The
  // authenticated proxy still supplies the exact verified byte count.
  const reader=response.body?.getReader();
  if(!reader)throw new AIWorkbenchError("DEPENDENCY_UNAVAILABLE");
  const data=new Uint8Array(length);
  let offset=0;
  try{
    while(true){
      signal.throwIfAborted();
      const next=await reader.read();
      if(next.done)break;
      if(offset+next.value.length>length){
        void reader.cancel().catch(()=>undefined);
        throw new AIWorkbenchError("DEPENDENCY_UNAVAILABLE");
      }
      data.set(next.value,offset);offset+=next.value.length;
    }
  }finally{reader.releaseLock()}
  if(offset!==length)throw new AIWorkbenchError("DEPENDENCY_UNAVAILABLE");
  const computed=Array.from(new Uint8Array(await crypto.subtle.digest("SHA-256",data)),x=>x.toString(16).padStart(2,"0")).join("");
  if(data.byteLength!==length||computed!==supplied.data)throw new AIWorkbenchError("DEPENDENCY_UNAVAILABLE");
  return {blob:new Blob([data],{type:mime}),sha256:computed,preview:token.success?token.data:undefined,
    photoFrame:body?galleryPhotoFrame.safeParse(response.headers.get(galleryPhotoFrameHeader)).data:undefined};
}
export function previewGallery(target:GalleryBinding,basisDigest:string,parentActionId:string|undefined,
  role:GalleryRole,copy:GalleryCopy,signal:AbortSignal) {
  return file(target,"/preview",signal,false,{basisDigest,parentActionId,edit:{role,copy}});
}
export function galleryImage(target:GalleryBinding,actionId:string,role:GalleryRole,signal:AbortSignal) {
  return file(target,"/actions/"+actionId+"/image/"+role,signal,false);
}
export function galleryArchive(target:GalleryBinding,actionId:string,slots:GalleryRole[],signal:AbortSignal) {
  return file(target,"/actions/"+actionId+"/zip?"+new URLSearchParams({slots:slots.join(",")}),signal,true);
}
