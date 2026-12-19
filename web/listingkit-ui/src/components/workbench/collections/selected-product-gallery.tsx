"use client";

import Image from "next/image";
import {useState,useEffect} from "react";
import type {CollectionDetail} from "@/lib/contracts/product-collection";
import type {CollectionScope} from "@/lib/api/product-collection";
import {readSelectedProductGallery} from "@/lib/api/product-image-set";
import {GalleryDetail} from "../ai-workbench/chat-gallery-detail";

export function SelectedProductGallery({scope,item}:{scope:CollectionScope;item:CollectionDetail["item"]}){
 const [photos,setPhotos]=useState<{url:string;generated:boolean}[]>([]);
 useEffect(()=>{
  const controller=new AbortController();
  const {signal}=controller;
  void readSelectedProductGallery(scope,item.id,item.source,signal).then(gallery=>{
   if(!signal.aborted)setPhotos(gallery??[]);
  }).catch(()=>{if(!signal.aborted)setPhotos([])});
  return ()=>controller.abort();
 },[scope,item]);
 if(!photos.length)return null;
 return <section aria-label="已选用的商品图片" className="space-y-3 rounded-xl border p-4">
  <h2 className="font-semibold">已选用的商品图片 <span className="text-sm font-normal text-muted-foreground">· {photos.length} 张</span></h2>
  <div className="grid grid-cols-3 gap-2 sm:grid-cols-4 lg:grid-cols-6 xl:grid-cols-8">{photos.map(({url,generated},i)=>{
   const label=i?"第 "+(i+1)+" 张":"主图",src=generated?url:"/api/image-proxy?url="+encodeURIComponent(url);
   return <GalleryDetail key={i} className="relative cursor-zoom-in overflow-hidden rounded-lg border" original={{src,label}} label={"查看选用图片 · "+label}>
    <Image src={src} alt={label} width={200} height={200} unoptimized className="aspect-square w-full bg-white object-contain"/>
    <span className="absolute bottom-1 left-1 rounded bg-black/60 px-1.5 py-0.5 text-xs text-white">{label}</span>
   </GalleryDetail>;
  })}</div>
 </section>;
}
