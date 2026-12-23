"use client";
import {useEffect,useState} from "react";
import {useWorkbenchContext} from "@/components/providers/workbench-context-provider";
import {managedImageSetOriginalPath} from "@/lib/contracts/product-image-set";

export function useOriginalDisplay(url:string){
 const {user,effectiveOrganization}=useWorkbenchContext();
 const userId=user?.id,organizationId=effectiveOrganization?.id;
 const managed=managedImageSetOriginalPath(url);
 const [loaded,setLoaded]=useState<{key:string;url?:string}>();
 const key=JSON.stringify([url,userId,organizationId]);
 useEffect(()=>{
  if(!managed||!userId||!organizationId)return;
  const abort=new AbortController();
  let objectURL:string|undefined;
  void (async()=>{
   try{
    const response=await fetch(url,{headers:{"X-Expected-User-ID":userId,"X-Expected-Organization-ID":organizationId},
     credentials:"same-origin",cache:"no-store",redirect:"error",signal:abort.signal});
    if(!response.ok||!['image/jpeg','image/png'].includes(response.headers.get("content-type")??""))throw new Error("Original image unavailable");
    const data=await response.blob();
    if(abort.signal.aborted)return;
    if(!data.size||data.size>3*1024*1024)throw new Error("Original image unavailable");
    objectURL=URL.createObjectURL(data);
    setLoaded({key,url:objectURL});
   }catch{if(!abort.signal.aborted)setLoaded({key});}
  })();
  return ()=>{abort.abort();if(objectURL)URL.revokeObjectURL(objectURL);};
 },[managed,url,userId,organizationId,key]);
 return {imageURL:managed?(loaded?.key===key?loaded.url:undefined):url,failed:loaded?.key===key&&!loaded.url};
}
