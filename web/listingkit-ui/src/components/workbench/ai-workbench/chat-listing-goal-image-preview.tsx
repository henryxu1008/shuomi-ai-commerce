"use client";
import Image from "next/image";
import {useLayoutEffect,useRef,useState} from "react";
import {useOriginalDisplay} from "../acquisition/use-original-display";

export function ImagePreview({url,alt,onSeen}:{url:string;alt:string;onSeen?:(loaded:boolean)=>void}){
  const {imageURL,failed}=useOriginalDisplay(url);
  const [broken,setBroken]=useState(false),seen=useRef(onSeen);
  useLayoutEffect(()=>{seen.current=onSeen},[onSeen]);
  // A previous render of the same URL is not proof that the current preview loaded.
  useLayoutEffect(()=>{seen.current?.(false);return ()=>seen.current?.(false)},[imageURL]);
  if(broken||failed)return <p role="status">无法预览图片，请重新核对。不要采用看不到的结果。</p>;
  if(!imageURL)return <p role="status">正在读取图片…</p>;
  return <Image src={imageURL} width={480} height={360} unoptimized referrerPolicy="no-referrer" alt={alt}
    className="h-auto max-h-64 w-full rounded-md border object-contain" onLoad={()=>seen.current?.(true)} onError={()=>{setBroken(true);seen.current?.(false)}}/>;
}
